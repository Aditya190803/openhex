package fake

// Encryption of pools and datasets: pool.create's encryption options,
// pool.dataset.create's own encryption root, and the pool.dataset lock,
// unlock, encryption_summary, export_key(s) and change_key jobs, shaped like
// TrueNAS 25.10's (plugins/pool_/dataset_encryption_*.py).
//
// Only encryption roots are recorded; a dataset under one inherits it.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"path"
	"sort"
	"strings"
)

// CryptRoot is one encryption root.
type CryptRoot struct {
	Format string // PASSPHRASE or HEX
	Secret string // the passphrase or the hex key
	InDB   bool   // TrueNAS keeps the key (key-based roots only)
	Locked bool
}

// stopped remembers the apps a lock stopped, by root, so an unlock starts them again.
type cryptState struct {
	Roots   map[string]*CryptRoot
	Stopped map[string][]string
}

func (s *Server) crypt() *cryptState {
	st, ok := s.Ext["crypt"].(*cryptState)
	if !ok {
		st = &cryptState{Roots: map[string]*CryptRoot{}, Stopped: map[string][]string{}}
		s.Ext["crypt"] = st
	}
	return st
}

// CryptRootOf returns the encryption root of a dataset id ("" when not
// encrypted) and its record. Call with Mu held.
func (s *Server) CryptRootOf(id string) (string, *CryptRoot) {
	roots := s.crypt().Roots
	for cur := id; cur != ""; {
		if r, ok := roots[cur]; ok {
			return cur, r
		}
		i := strings.LastIndex(cur, "/")
		if i < 0 {
			break
		}
		cur = cur[:i]
	}
	return "", nil
}

// SetCrypt makes id an encryption root (tests and seeds). Call with Mu held.
func (s *Server) SetCrypt(id string, r CryptRoot) { s.crypt().Roots[id] = &r }

// DatasetLocked reports whether a dataset's key is not loaded. Call with Mu held.
func (s *Server) DatasetLocked(id string) bool {
	_, r := s.CryptRootOf(id)
	return r != nil && r.Locked
}

// cryptFields are the encryption fields of a pool.dataset.query row.
func (s *Server) cryptFields(id string) map[string]any {
	root, r := s.CryptRootOf(id)
	if r == nil {
		return map[string]any{"encrypted": false, "encryption_root": nil, "key_loaded": false, "locked": false,
			"key_format":           map[string]any{"parsed": "none", "rawvalue": "none", "value": nil, "source": "DEFAULT"},
			"encryption_algorithm": map[string]any{"parsed": "off", "rawvalue": "off", "value": nil, "source": "DEFAULT"}}
	}
	src := "LOCAL"
	if root != id {
		src = "INHERITED"
	}
	low := strings.ToLower(r.Format)
	return map[string]any{"encrypted": true, "encryption_root": root, "key_loaded": !r.Locked, "locked": r.Locked,
		"key_format":           map[string]any{"parsed": low, "rawvalue": low, "value": r.Format, "source": src},
		"encryption_algorithm": map[string]any{"parsed": "aes-256-gcm", "rawvalue": "aes-256-gcm", "value": "AES-256-GCM", "source": src}}
}

// cryptOptions are pool.create's and pool.dataset.create's encryption_options.
type cryptOptions struct {
	GenerateKey bool    `json:"generate_key"`
	Passphrase  *string `json:"passphrase"`
	Key         *string `json:"key"`
	Algorithm   string  `json:"algorithm"`
	Pbkdf2iters int     `json:"pbkdf2iters"`
}

var hexKeyRE = func(k string) bool {
	if len(k) != 64 {
		return false
	}
	_, err := hex.DecodeString(k)
	return err == nil
}

// newCryptRoot checks encryption options the way validate_encryption_data does.
func newCryptRoot(schema string, o cryptOptions) (*CryptRoot, error) {
	given := 0
	if o.GenerateKey {
		given++
	}
	if o.Passphrase != nil && *o.Passphrase != "" {
		given++
	}
	if o.Key != nil && *o.Key != "" {
		given++
	}
	switch {
	case given == 0:
		return nil, Errorf("%s.encryption_options: Please provide a key, a passphrase or select generate_key.", schema)
	case given > 1:
		return nil, Errorf("%s.encryption_options: Only one of key, passphrase or generate_key can be specified.", schema)
	case o.Passphrase != nil && *o.Passphrase != "":
		if len(*o.Passphrase) < 8 {
			return nil, Errorf("%s.encryption_options.passphrase: Should be at least 8 characters", schema)
		}
		return &CryptRoot{Format: "PASSPHRASE", Secret: *o.Passphrase}, nil
	case o.Key != nil && *o.Key != "":
		if !hexKeyRE(*o.Key) {
			return nil, Errorf("%s.encryption_options.key: Please specify a valid key", schema)
		}
		return &CryptRoot{Format: "HEX", Secret: strings.ToLower(*o.Key), InDB: true}, nil
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return &CryptRoot{Format: "HEX", Secret: hex.EncodeToString(b), InDB: true}, nil
}

// forgetCrypt drops the records of a dataset and everything under it.
func (s *Server) forgetCrypt(id string) {
	for name := range s.crypt().Roots {
		if name == id || strings.HasPrefix(name, id+"/") {
			delete(s.crypt().Roots, name)
		}
	}
}

// cryptRootsUnder lists the encryption roots at or under id, parents first.
func (s *Server) cryptRootsUnder(id string) []string {
	out := []string{}
	for name := range s.crypt().Roots {
		if name == id || strings.HasPrefix(name, id+"/") {
			out = append(out, name)
		}
	}
	sort.Slice(out, func(a, b int) bool {
		if ca, cb := strings.Count(out[a], "/"), strings.Count(out[b], "/"); ca != cb {
			return ca < cb
		}
		return out[a] < out[b]
	})
	return out
}

// setSharesLocked marks the shares under a dataset's folder, as TrueNAS does.
func (s *Server) setSharesLocked() {
	sh := s.shares()
	for _, x := range sh.SMB {
		x.Locked = s.pathLocked(x.Path)
	}
	for _, x := range sh.NFS {
		x.Locked = s.pathLocked(x.Path)
	}
}

// pathLocked tells whether a path under /mnt sits in a locked dataset.
func (s *Server) pathLocked(p string) bool {
	rel := strings.TrimPrefix(path.Clean(p), "/mnt/")
	best := ""
	for _, d := range s.Datasets {
		if (rel == d.ID || strings.HasPrefix(rel, d.ID+"/")) && len(d.ID) > len(best) {
			best = d.ID
		}
	}
	return best != "" && s.DatasetLocked(best)
}

// appsUnder reports whether the apps' own folder (ix-apps) is in root.
func (s *Server) appsUnder(root string) bool {
	pool, _ := s.Ext["docker.pool"].(string)
	if pool == "" {
		return false
	}
	ds := pool + "/ix-apps"
	return ds == root || strings.HasPrefix(ds, root+"/")
}

type unlockDataset struct {
	Name       string `json:"name"`
	Key        string `json:"key"`
	Passphrase string `json:"passphrase"`
	Force      bool   `json:"force"`
	Recursive  bool   `json:"recursive"`
}

type unlockOptions struct {
	Force     bool            `json:"force"`
	KeyFile   bool            `json:"key_file"`
	Recursive bool            `json:"recursive"`
	Datasets  []unlockDataset `json:"datasets"`
}

func init() {
	Register("pool.dataset.encryption_summary", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id string
		var o unlockOptions
		_ = Arg(p, 0, &id)
		_ = Arg(p, 1, &o)
		if s.FindDataset(id) == nil {
			return nil, Errorf("[ENOENT] %s dataset does not exist", id)
		}
		supplied := map[string]string{}
		for _, d := range o.Datasets {
			if d.Key != "" && d.Passphrase != "" {
				return nil, Errorf("unlock_options.datasets.dataset.key: Must not be specified when passphrase for %s is supplied", d.Name)
			}
			supplied[d.Name] = d.Key + d.Passphrase
		}
		rows := []map[string]any{}
		failed := map[string]bool{}
		for _, name := range s.cryptRootsUnder(id) {
			r := s.crypt().Roots[name]
			key, given := supplied[name]
			if !given && r.InDB {
				key = r.Secret
			}
			valid := key != "" && strings.EqualFold(key, r.Secret)
			row := map[string]any{"name": name, "key_format": r.Format, "key_present_in_database": r.InDB,
				"valid_key": valid, "locked": r.Locked, "unlock_error": nil, "unlock_successful": false}
			var errText string
			for parent := path.Dir(name); parent != "." && parent != "/"; parent = path.Dir(parent) {
				if failed[parent] {
					failed[name] = true
					errText = `Child cannot be unlocked when parent "` + parent + `" is locked`
					break
				}
			}
			switch {
			case valid:
			case !r.Locked:
			case given || r.InDB:
				if errText != "" {
					errText += " and provided key is invalid"
				} else {
					errText = "Provided key is invalid"
				}
				failed[name] = true
			case errText == "":
				errText = "Key not provided"
				failed[name] = true
			default:
				failed[name] = true
			}
			if errText != "" {
				row["unlock_error"] = errText
			}
			row["unlock_successful"] = errText == "" && (valid || !r.Locked)
			rows = append(rows, row)
		}
		return s.StartJob("pool.dataset.encryption_summary", func() (any, error) { return rows, nil }), nil
	})

	Register("pool.dataset.unlock", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id string
		var o unlockOptions
		_ = Arg(p, 0, &id)
		_ = Arg(p, 1, &o)
		if s.FindDataset(id) == nil {
			return nil, Errorf("[ENOENT] %s dataset does not exist", id)
		}
		supplied := map[string]string{}
		recursive := map[string]bool{}
		for i, d := range o.Datasets {
			if d.Key != "" && d.Passphrase != "" {
				return nil, Errorf("unlock_options.datasets.%d.dataset.key: Must not be specified when passphrase for %s is supplied", i, d.Name)
			}
			if d.Key == "" && d.Passphrase == "" {
				return nil, Errorf("unlock_options.datasets.%d.dataset: Passphrase or key must be specified for %s", i, d.Name)
			}
			supplied[d.Name] = d.Key + d.Passphrase
			recursive[d.Name] = d.Recursive
		}
		root, r := s.CryptRootOf(id)
		if strings.Contains(id, "/") || !o.Recursive {
			switch {
			case r == nil || !r.Locked:
				return nil, Errorf("id: %s dataset is not locked", id)
			case root != id:
				return nil, Errorf("id: Only encryption roots can be unlocked")
			case !r.InDB && supplied[id] == "":
				return nil, Errorf("unlock_options.datasets: Please specify key for %s", id)
			}
		}
		for parent := path.Dir(id); parent != "." && parent != "/"; parent = path.Dir(parent) {
			if pr, ok := s.crypt().Roots[parent]; ok && pr.Locked {
				return nil, Errorf("%s has locked parents %s which must be unlocked first", id, parent)
			}
		}
		// Keys given with recursive apply to the encryption roots under them.
		names := []string{}
		for _, name := range s.cryptRootsUnder(id) {
			if !o.Recursive && name != id {
				continue
			}
			if !s.crypt().Roots[name].Locked {
				continue
			}
			if _, ok := supplied[name]; !ok {
				for parent := path.Dir(name); parent != "." && parent != "/"; parent = path.Dir(parent) {
					if recursive[parent] && supplied[parent] != "" {
						supplied[name] = supplied[parent]
						break
					}
				}
			}
			names = append(names, name)
		}
		return s.StartJob("pool.dataset.unlock", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			type fail struct {
				Error   *string  `json:"error"`
				Skipped []string `json:"skipped"`
			}
			failed := map[string]*fail{}
			unlocked := []string{}
		next:
			for _, name := range names {
				for parent := name; ; parent = path.Dir(parent) {
					if f, ok := failed[parent]; ok {
						f.Skipped = append(f.Skipped, name)
						continue next
					}
					if !strings.Contains(parent, "/") {
						break
					}
				}
				r := s.crypt().Roots[name]
				key, ok := supplied[name]
				if !ok && r.InDB {
					key = r.Secret
				}
				if key == "" {
					msg := "Missing key"
					failed[name] = &fail{Error: &msg, Skipped: []string{}}
					continue
				}
				if !strings.EqualFold(key, r.Secret) {
					msg := "Invalid Key"
					failed[name] = &fail{Error: &msg, Skipped: []string{}}
					continue
				}
				r.Locked = false
				for _, d := range s.Datasets {
					if r2, _ := s.CryptRootOf(d.ID); r2 == name {
						unlocked = append(unlocked, d.ID)
					}
				}
				for _, app := range s.crypt().Stopped[name] {
					if a := s.Installed()[app]; a != nil {
						a.State = "RUNNING"
					}
				}
				delete(s.crypt().Stopped, name)
			}
			s.setSharesLocked()
			sort.Strings(unlocked)
			return map[string]any{"unlocked": unlocked, "failed": failed}, nil
		}), nil
	})

	Register("pool.dataset.lock", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id string
		_ = Arg(p, 0, &id)
		if s.FindDataset(id) == nil {
			return nil, Errorf("[ENOENT] %s dataset does not exist", id)
		}
		root, r := s.CryptRootOf(id)
		switch {
		case r == nil:
			return nil, Errorf("%s is not encrypted", id)
		case r.Locked:
			return nil, Errorf("Dataset %s is already locked", id)
		case r.Format != "PASSPHRASE":
			return nil, Errorf("Only datasets which are encrypted with passphrase can be locked")
		case root != id:
			return nil, Errorf("Please lock %s. Only encryption roots can be locked.", root)
		}
		return s.StartJob("pool.dataset.lock", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			for _, name := range s.cryptRootsUnder(id) {
				s.crypt().Roots[name].Locked = true
			}
			if s.appsUnder(id) {
				stopped := []string{}
				for name, a := range s.Installed() {
					if a.State != "STOPPED" {
						a.State = "STOPPED"
						stopped = append(stopped, name)
					}
				}
				sort.Strings(stopped)
				s.crypt().Stopped[id] = stopped
			}
			s.setSharesLocked()
			return true, nil
		}), nil
	})

	Register("pool.dataset.export_key", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id string
		var download bool
		_ = Arg(p, 0, &id)
		_ = Arg(p, 1, &download)
		if s.FindDataset(id) == nil {
			return nil, Errorf("[ENOENT] %s dataset does not exist", id)
		}
		r, ok := s.crypt().Roots[id]
		if !ok || !r.InDB {
			return nil, Errorf("[EINVAL] Specified dataset does not have its own encryption key.")
		}
		key := r.Secret
		if download {
			// Real TrueNAS writes {"<id>": "<key>"} to the output pipe for core.download.
			return s.StartJob("pool.dataset.export_key", func() (any, error) { return nil, nil }), nil
		}
		return s.StartJob("pool.dataset.export_key", func() (any, error) { return key, nil }), nil
	})

	Register("pool.dataset.export_keys", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id string
		_ = Arg(p, 0, &id)
		if s.FindDataset(id) == nil {
			return nil, Errorf("[ENOENT] %s dataset does not exist", id)
		}
		return s.StartJob("pool.dataset.export_keys", func() (any, error) { return nil, nil }), nil
	})

	Register("pool.dataset.change_key", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id string
		var o struct {
			GenerateKey bool    `json:"generate_key"`
			KeyFile     bool    `json:"key_file"`
			Pbkdf2iters int     `json:"pbkdf2iters"`
			Passphrase  *string `json:"passphrase"`
			Key         *string `json:"key"`
		}
		_ = Arg(p, 0, &id)
		_ = Arg(p, 1, &o)
		if s.FindDataset(id) == nil {
			return nil, Errorf("[ENOENT] %s dataset does not exist", id)
		}
		r, ok := s.crypt().Roots[id]
		switch {
		case !ok:
			if root, _ := s.CryptRootOf(id); root != "" {
				return nil, Errorf("id: Only encryption roots can have their key changed. Change the key of %s.", root)
			}
			return nil, Errorf("id: Dataset %s is not encrypted", id)
		case r.Locked:
			return nil, Errorf("id: Dataset %s is locked", id)
		case o.Pbkdf2iters != 0 && o.Pbkdf2iters < 100000:
			return nil, Errorf("change_key_options.pbkdf2iters: Should be greater or equal than 100000")
		}
		nr, err := newCryptRoot("change_key_options", cryptOptions{GenerateKey: o.GenerateKey, Passphrase: o.Passphrase, Key: o.Key})
		if err != nil {
			return nil, err
		}
		if nr.Format == "HEX" {
			for parent := path.Dir(id); parent != "." && parent != "/"; parent = path.Dir(parent) {
				if pr, ok := s.crypt().Roots[parent]; ok && pr.Format == "PASSPHRASE" {
					return nil, Errorf("change_key_options.key: %s has parent(s) which are encrypted with a passphrase. It is not allowed to have encrypted roots which are encrypted with a key as children for passphrase encrypted datasets.", id)
				}
			}
		}
		return s.StartJob("pool.dataset.change_key", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			if cur, ok := s.crypt().Roots[id]; ok {
				cur.Format, cur.Secret, cur.InDB = nr.Format, nr.Secret, nr.InDB
			}
			return nil, nil
		}), nil
	})
}
