package fake

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"path"
	"strings"
	"time"
)

// File uploads in the stand-in TrueNAS, shaped like the real ones:
// auth.generate_token hands out a token, then POST /_upload/ takes a
// multipart form with a "data" part {"method": "filesystem.put", "params":
// [path, options]} and a "file" part, authorised by "Authorization: Token
// <token>", and answers {"job_id": n}. Uploaded files land in the fake file
// tree, so they show up in filesystem.listdir and can be downloaded again.

// uploadKeep is the most of an uploaded file the stand-in keeps in memory;
// bigger files keep their size but read back as demo text.
const uploadKeep = 32 << 20

type uploadToken struct {
	User    string
	Expires time.Time
}

func (s *Server) uploadTokens() map[string]uploadToken {
	m, ok := s.Ext["upload.tokens"].(map[string]uploadToken)
	if !ok {
		m = map[string]uploadToken{}
		s.Ext["upload.tokens"] = m
	}
	return m
}

func init() {
	Register("auth.generate_token", func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
		if sess.User == "" {
			return nil, Errorf("Not authenticated")
		}
		ttl := 600
		_ = Arg(p, 0, &ttl)
		b := make([]byte, 24)
		_, _ = rand.Read(b)
		tok := hex.EncodeToString(b)
		s.uploadTokens()[tok] = uploadToken{User: sess.User, Expires: time.Now().Add(time.Duration(ttl) * time.Second)}
		return tok, nil
	})
	Register("filesystem.statfs", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var target string
		_ = Arg(p, 0, &target)
		s.shares()
		target = path.Clean(target)
		if n, _ := s.fsLookup(target); n == nil {
			return nil, Errorf("[ENOENT] %s: path not found", target)
		}
		// The nearest dataset above the path decides the space.
		var ds *Dataset
		for p := strings.TrimPrefix(target, "/mnt/"); p != "." && p != "/" && p != ""; p = path.Dir(p) {
			if ds = s.FindDataset(p); ds != nil {
				break
			}
		}
		if ds == nil {
			return nil, Errorf("[ENOENT] %s: not on a pool", target)
		}
		total := 12 * TiB
		avail := total - ds.Used
		if ds.Quota > 0 {
			total = ds.Quota
			avail = ds.Quota - ds.Used
		}
		if avail < 0 {
			avail = 0
		}
		return map[string]any{
			"flags": []string{}, "fstype": "zfs", "source": ds.ID, "dest": "/mnt/" + ds.ID, "blocksize": 131072,
			"total_bytes": total, "free_bytes": avail, "avail_bytes": avail, "name_max": 255,
		}, nil
	})
}

// serveUpload stands in for TrueNAS's /_upload endpoint (filesystem.put).
func (s *Server) serveUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Token ")
	s.Mu.Lock()
	t, known := s.uploadTokens()[tok]
	delete(s.uploadTokens(), tok) // single use
	s.Mu.Unlock()
	if !ok || !known || time.Now().After(t.Expires) {
		http.Error(w, "Authentication failed", http.StatusUnauthorized)
		return
	}
	mr, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "Expected a multipart form", http.StatusBadRequest)
		return
	}
	part, err := mr.NextPart()
	if err != nil || part.FormName() != "data" {
		http.Error(w, "The data part must come first", http.StatusBadRequest)
		return
	}
	var data struct {
		Method string            `json:"method"`
		Params []json.RawMessage `json:"params"`
	}
	if err := json.NewDecoder(io.LimitReader(part, 1<<20)).Decode(&data); err != nil {
		http.Error(w, "The data part is not JSON", http.StatusBadRequest)
		return
	}
	if data.Method == "config.upload" {
		s.serveConfigUpload(w, mr)
		return
	}
	if data.Method != "filesystem.put" {
		http.Error(w, "Only filesystem.put and config.upload take uploads here", http.StatusBadRequest)
		return
	}
	var dest string
	var opts struct {
		Append bool `json:"append"`
	}
	_ = Arg(data.Params, 0, &dest)
	_ = Arg(data.Params, 1, &opts)
	part, err = mr.NextPart()
	if err != nil || part.FormName() != "file" {
		http.Error(w, "No file part", http.StatusBadRequest)
		return
	}
	// Read the whole file before storing it, keeping at most uploadKeep bytes.
	var kept []byte
	var size int64
	buf := make([]byte, 64<<10)
	for {
		n, err := part.Read(buf)
		if n > 0 {
			if size+int64(n) <= uploadKeep {
				kept = append(kept, buf[:n]...)
			}
			size += int64(n)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			http.Error(w, "The upload was cut off", http.StatusBadRequest)
			return
		}
	}
	if size > uploadKeep {
		kept = nil
	}

	s.Mu.Lock()
	defer s.Mu.Unlock()
	s.shares()
	dest = path.Clean(dest)
	dir, name := path.Split(dest)
	dir = path.Clean(dir)
	var fail string
	switch {
	case !strings.HasPrefix(dest, "/mnt/") || name == "":
		fail = dest + ": path not permitted"
	case !s.fsIsDir(dir):
		fail = "[ENOENT] " + dir + ": No such file or directory"
	}
	if fail == "" {
		if n, _ := s.fsLookup(dest); n != nil && n.Type != "FILE" {
			fail = "[EISDIR] " + dest + ": not a regular file"
		}
	}
	id := s.StartJob("filesystem.put", func() (any, error) {
		if fail != "" {
			return nil, Errorf("%s", fail)
		}
		return true, nil
	})
	if fail == "" {
		s.fsFill(dir)
		st := s.shares()
		old := st.Tree[dir][name]
		n := &fsNode{Type: "FILE", Size: size, Mtime: time.Now(), Data: kept, Stored: true}
		if opts.Append && old != nil && old.Stored && old.Data != nil && kept != nil {
			n.Data = append(append([]byte{}, old.Data...), kept...)
			n.Size = old.Size + size
		}
		st.Tree[dir][name] = n
	}
	for _, j := range s.Jobs {
		if j.ID == id {
			j.Arguments = []any{dest, map[string]any{"append": opts.Append}}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"job_id": id})
}

// serveConfigUpload takes a settings file for config.upload (apifix.go).
func (s *Server) serveConfigUpload(w http.ResponseWriter, mr *multipart.Reader) {
	part, err := mr.NextPart()
	if err != nil || part.FormName() != "file" {
		http.Error(w, "No file part", http.StatusBadRequest)
		return
	}
	data, err := io.ReadAll(io.LimitReader(part, 10<<20+1))
	if err != nil {
		http.Error(w, "The upload was cut off", http.StatusBadRequest)
		return
	}
	s.Mu.Lock()
	id := s.ConfigUpload(data)
	s.Mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"job_id": id})
}
