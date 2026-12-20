package shares

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Aditya190803/openhex/internal/web"
)

// The file browser reads folders with filesystem.listdir / filesystem.stat
// and is locked to the shared folder's own path: relative paths with ".."
// are refused, and anything whose real path (after links) lies outside the
// shared folder is hidden or refused.

const (
	maxEntries    = 2000
	maxStat       = 300
	previewLimit  = 10 << 20  // pictures shown in the browser
	textLimit     = 512 << 10 // the start of a text file shown in the browser
	downloadLimit = 25 << 20  // files handed to the browser as one reply
)

// downloader is what a TrueNAS client needs to fetch the bytes of a
// core.download URL (/_download/<job>?auth_token=...) from the TrueNAS host.
type downloader interface {
	Download(ctx context.Context, urlPath string) (io.ReadCloser, error)
}

// openFile returns a function that streams one file from TrueNAS, and false
// when this connection cannot read file contents. TrueNAS only hands out
// file contents through core.download + an HTTP GET on its own web server
// (filesystem.get is a job with an output pipe), so the TrueNAS client must
// offer Download. Tests replace openFile.
var openFile = func(c *web.Ctx) (func(full, name string) (io.ReadCloser, error), bool) {
	d, ok := any(c.TN).(downloader)
	if !ok {
		return nil, false
	}
	return func(full, name string) (io.ReadCloser, error) {
		var res []json.RawMessage
		if err := c.Call("core.download", &res, "filesystem.get", []any{full}, name, false); err != nil {
			return nil, err
		}
		var url string
		if len(res) != 2 || json.Unmarshal(res[1], &url) != nil || !strings.HasPrefix(url, "/_download/") {
			return nil, errors.New("TrueNAS sent an unexpected download address")
		}
		return d.Download(c.Context, url)
	}, true
}

type tnEntry struct {
	Name         string  `json:"name"`
	Path         string  `json:"path"`
	Realpath     string  `json:"realpath"`
	Type         string  `json:"type"`
	Size         int64   `json:"size"`
	IsMountpoint bool    `json:"is_mountpoint"`
	IsCtldir     bool    `json:"is_ctldir"`
	Mtime        float64 `json:"mtime"`
}

type tnStat struct {
	Realpath string  `json:"realpath"`
	Type     string  `json:"type"`
	Size     int64   `json:"size"`
	Mtime    float64 `json:"mtime"`
}

// Entry is one file or folder in the browser.
type Entry struct {
	Name     string     `json:"name"`
	Path     string     `json:"path"` // relative to the shared folder
	Folder   bool       `json:"folder"`
	Kind     string     `json:"kind"`
	Size     int64      `json:"size"`
	Modified *time.Time `json:"modified"`
	Preview  bool       `json:"preview"` // a picture the browser can show
	Text     bool       `json:"text"`    // a text file the browser can show
}

// place is a resolved path inside a shared folder.
type place struct {
	share tnShare
	root  string // the share's path
	rel   string // clean relative path ("" for the top)
	full  string
	st    tnStat
}

// resolve checks a path inside a shared folder and that it really is inside.
func resolve(c *web.Ctx, name, rel string) (*place, error) {
	s, err := findShare(c, name)
	if err != nil {
		return nil, err
	}
	if s.Path == "" || s.Path == "EXTERNAL" {
		return nil, web.Fail(http.StatusBadRequest, "This shared folder points to another server, so its files cannot be shown here.")
	}
	clean, ok := cleanRel(rel)
	if !ok {
		return nil, web.Fail(http.StatusForbidden, "That path is outside this shared folder.")
	}
	root := path.Clean(s.Path)
	full := root
	if clean != "" {
		full = root + "/" + clean
	}
	if !within(full, root) {
		return nil, web.Fail(http.StatusForbidden, "That path is outside this shared folder.")
	}
	var rootSt, st tnStat
	if err := c.Call("filesystem.stat", &rootSt, root); err != nil {
		return nil, web.Fail(http.StatusNotFound, "The shared folder's files cannot be reached right now: "+reason(err))
	}
	rootReal := root
	if rootSt.Realpath != "" {
		rootReal = path.Clean(rootSt.Realpath)
	}
	if full == root {
		st = rootSt
	} else if err := c.Call("filesystem.stat", &st, full); err != nil {
		return nil, web.Fail(http.StatusNotFound, "That file or folder is not there any more.")
	}
	if st.Realpath != "" && !within(st.Realpath, rootReal) {
		return nil, web.Fail(http.StatusForbidden, "That path is outside this shared folder.")
	}
	return &place{share: s, root: root, rel: clean, full: full, st: st}, nil
}

func listFiles(c *web.Ctx) (any, error) {
	pl, err := resolve(c, c.Path("name"), c.R.URL.Query().Get("path"))
	if err != nil {
		return nil, err
	}
	if pl.st.Type != "DIRECTORY" {
		return nil, web.Fail(http.StatusBadRequest, "That is a file, not a folder.")
	}
	var raw []tnEntry
	if err := c.Call("filesystem.listdir", &raw, pl.full, []any{},
		map[string]any{"select": []string{"name", "path", "realpath", "type", "size", "is_mountpoint", "is_ctldir"}, "limit": maxEntries + 1}); err != nil {
		return nil, err
	}
	truncated := len(raw) > maxEntries
	if truncated {
		raw = raw[:maxEntries]
	}
	rootReal := pl.root
	var rs tnStat
	if c.Call("filesystem.stat", &rs, pl.root) == nil && rs.Realpath != "" {
		rootReal = path.Clean(rs.Realpath)
	}
	_, canRead := openFile(c)
	hidden := 0
	entries := []Entry{}
	keep := []tnEntry{}
	for _, e := range raw {
		if e.IsCtldir || e.Name == ".zfs" {
			continue
		}
		if strings.HasPrefix(e.Name, ".") {
			hidden++
			continue
		}
		if e.Realpath != "" && !within(e.Realpath, rootReal) {
			hidden++ // a link that points outside the shared folder
			continue
		}
		keep = append(keep, e)
	}
	// listdir does not report when files changed; stat the first few.
	mtimes := make([]float64, len(keep))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, e := range keep {
		mtimes[i] = e.Mtime
		if e.Mtime != 0 || i >= maxStat {
			continue
		}
		wg.Add(1)
		go func(i int, p string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			var st tnStat
			if c.Call("filesystem.stat", &st, p) == nil {
				mtimes[i] = st.Mtime
			}
		}(i, e.Path)
	}
	wg.Wait()
	for i, e := range keep {
		rel := e.Name
		if pl.rel != "" {
			rel = pl.rel + "/" + e.Name
		}
		en := Entry{Name: e.Name, Path: rel, Folder: e.Type == "DIRECTORY", Size: e.Size}
		if en.Folder {
			en.Kind = "folder"
		} else if e.Type == "SYMLINK" {
			en.Kind = "link"
		} else {
			en.Kind = kindOf(e.Name)
			en.Preview = canRead && en.Kind == "image" && e.Size <= previewLimit
			en.Text = canRead && en.Kind == "text"
		}
		if mtimes[i] > 0 {
			t := time.UnixMilli(int64(mtimes[i] * 1000)).UTC()
			en.Modified = &t
		}
		entries = append(entries, en)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Folder != entries[j].Folder {
			return entries[i].Folder
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	crumbs := []map[string]string{{"name": pl.share.Name, "path": ""}}
	if pl.rel != "" {
		acc := ""
		for _, p := range strings.Split(pl.rel, "/") {
			if acc != "" {
				acc += "/"
			}
			acc += p
			crumbs = append(crumbs, map[string]string{"name": p, "path": acc})
		}
	}
	var parent any
	if pl.rel != "" {
		if i := strings.LastIndex(pl.rel, "/"); i >= 0 {
			parent = pl.rel[:i]
		} else {
			parent = ""
		}
	}
	return map[string]any{
		"share": pl.share.Name, "path": pl.rel, "parent": parent, "crumbs": crumbs, "entries": entries,
		"hidden": hidden, "truncated": truncated, "previews": canRead, "readonly": pl.share.Readonly,
		"root": pl.root, "uploads": true, "upload_limit": uploadLimit,
	}, nil
}

func makeFolder(c *web.Ctx) (any, error) {
	var in struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	if msg := validFolderName(in.Name); msg != "" {
		return nil, web.Fail(http.StatusBadRequest, msg)
	}
	pl, err := resolve(c, c.Path("name"), in.Path)
	if err != nil {
		return nil, err
	}
	if pl.st.Type != "DIRECTORY" {
		return nil, web.Fail(http.StatusBadRequest, "New folders go inside a folder.")
	}
	full := pl.full + "/" + in.Name
	if err := c.Call("filesystem.mkdir", nil, map[string]any{"path": full, "options": map[string]any{"mode": "775", "raise_chmod_error": false}}); err != nil {
		if strings.Contains(err.Error(), "exists") {
			return nil, fail(http.StatusConflict, "There is already something called %s here.", in.Name)
		}
		return nil, err
	}
	rel := in.Name
	if pl.rel != "" {
		rel = pl.rel + "/" + in.Name
	}
	return map[string]any{"ok": true, "path": rel}, nil
}

// getFile hands one file to the browser as a data: URL (the page's security
// policy allows data: pictures), for a picture preview or a download.
func getFile(c *web.Ctx) (any, error) {
	q := c.R.URL.Query()
	pl, err := resolve(c, c.Path("name"), q.Get("path"))
	if err != nil {
		return nil, err
	}
	if pl.st.Type != "FILE" {
		return nil, web.Fail(http.StatusBadRequest, "Only files can be opened.")
	}
	open, ok := openFile(c)
	if !ok {
		return nil, web.Fail(http.StatusNotImplemented, "Opening files from the browser is not available with this TrueNAS connection. Open the shared folder from your computer instead.")
	}
	name := path.Base(pl.full)
	if q.Get("mode") == "text" {
		return textFile(c, open, pl, name)
	}
	preview := q.Get("mode") != "download"
	limit := int64(downloadLimit)
	if preview {
		if kindOf(name) != "image" {
			return nil, web.Fail(http.StatusBadRequest, "Only pictures can be shown here. Download the file to open it.")
		}
		limit = previewLimit
	}
	if pl.st.Size > limit {
		return nil, fail(http.StatusRequestEntityTooLarge, "%s is too big to open in the browser. Open the shared folder from your computer instead.", name)
	}
	r, err := open(pl.full, name)
	if err != nil {
		return nil, fail(http.StatusBadGateway, "TrueNAS did not hand over the file: %s.", reason(err))
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fail(http.StatusBadGateway, "Reading the file failed: %s.", err.Error())
	}
	if int64(len(data)) > limit {
		return nil, fail(http.StatusRequestEntityTooLarge, "%s is too big to open in the browser. Open the shared folder from your computer instead.", name)
	}
	mime := mimeOf(name)
	if !preview {
		mime = "application/octet-stream"
	}
	return map[string]any{
		"name": name, "size": len(data), "mime": mime,
		"data": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data),
	}, nil
}

// textFile hands the start of a text file to the browser as a string, which
// the page shows as plain text (never as HTML).
func textFile(c *web.Ctx, open func(full, name string) (io.ReadCloser, error), pl *place, name string) (any, error) {
	if kindOf(name) != "text" {
		return nil, web.Fail(http.StatusBadRequest, "Only text files can be shown as text. Download the file to open it.")
	}
	r, err := open(pl.full, name)
	if err != nil {
		return nil, fail(http.StatusBadGateway, "TrueNAS did not hand over the file: %s.", reason(err))
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, textLimit+1))
	if err != nil {
		return nil, fail(http.StatusBadGateway, "Reading the file failed: %s.", err.Error())
	}
	cut := len(data) > textLimit
	if cut {
		data = data[:textLimit]
		// Do not end in the middle of a character.
		for i := 0; i < utf8.UTFMax && len(data) > 0 && !utf8.Valid(data); i++ {
			data = data[:len(data)-1]
		}
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, fail(http.StatusUnsupportedMediaType, "%s does not look like plain text. Download it to open it.", name)
	}
	return map[string]any{"name": name, "size": pl.st.Size, "text": string(data), "truncated": cut}, nil
}
