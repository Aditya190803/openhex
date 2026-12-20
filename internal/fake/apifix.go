package fake

// Stand-in TrueNAS methods added with the API review fixes: boot
// environments (older TrueNAS versions on the boot drive), settings restore
// (config.upload) and a counter for private methods that OpenHex must not
// call. Shapes follow api/v25_10_5/boot_environments.py and
// plugins/config.py.

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"time"
)

// ---- wrapping methods registered elsewhere ----

var wrapOnce = struct {
	sync.Mutex
	done map[string]bool
}{done: map[string]bool{}}

// wrapMethod replaces a registered method with wrap(base), once per process
// and key. Call it from a Seed, so every init() has registered its methods.
func wrapMethod(key, name string, wrap func(base Method) Method) {
	wrapOnce.Lock()
	defer wrapOnce.Unlock()
	if wrapOnce.done[key] {
		return
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	base := registry[name]
	if base == nil {
		return
	}
	registry[name] = wrap(base)
	wrapOnce.done[key] = true
}

// PrivateCalls counts calls of TrueNAS-private methods (zfs.resource.mount).
// Call with Mu held.
func (s *Server) PrivateCalls() int {
	n, _ := s.Ext["apifix.private_calls"].(int)
	return n
}

// ---- boot environments ----

// BootEnv is one TrueNAS version on the boot drive.
type BootEnv struct {
	ID        string    `json:"id"`
	Dataset   string    `json:"dataset"`
	Active    bool      `json:"active"`
	Activated bool      `json:"activated"`
	Created   time.Time `json:"-"`
	UsedBytes int64     `json:"used_bytes"`
	Keep      bool      `json:"keep"`
}

// BootEnvs returns the boot environments. Call with Mu held.
func (s *Server) BootEnvs() *[]*BootEnv {
	if l, ok := s.Ext["bootenv.list"].(*[]*BootEnv); ok {
		return l
	}
	l := &[]*BootEnv{}
	s.Ext["bootenv.list"] = l
	return l
}

func (b *BootEnv) entry() map[string]any {
	return map[string]any{
		"id": b.ID, "dataset": b.Dataset, "active": b.Active, "activated": b.Activated,
		"created":    map[string]any{"$date": b.Created.UnixMilli()},
		"used_bytes": b.UsedBytes, "used": humanBytes(b.UsedBytes), "keep": b.Keep, "can_activate": true,
	}
}

// bootEnvInstalled records an installed update: a new boot environment
// that starts next time. Call with Mu held.
func (s *Server) bootEnvInstalled(version string) {
	l := s.BootEnvs()
	for _, b := range *l {
		b.Activated = false
	}
	for _, b := range *l {
		if b.ID == version {
			b.Activated = true
			return
		}
	}
	*l = append(*l, &BootEnv{ID: version, Dataset: "boot-pool/ROOT/" + version, Activated: true, Created: time.Now(), UsedBytes: 3_100_000_000})
}

// bootEnvStarted records that the NAS started a newly installed version.
// After a TrueNAS update, ZFS may offer features the pools do not use yet.
// Call with Mu held.
func (s *Server) bootEnvStarted(version string) {
	s.bootEnvInstalled(version)
	for _, b := range *s.BootEnvs() {
		b.Active = b.ID == version
	}
	for _, p := range s.Pools {
		s.storage().NotUpgraded[p.Name] = true
	}
}

// ---- settings restore ----

// ConfigFileKind says what an uploaded settings file is: "db", "tar" or "".
func ConfigFileKind(data []byte) string {
	if bytes.HasPrefix(data, []byte("SQLite format 3\x00")) {
		return "db"
	}
	if len(data) >= 262 && string(data[257:262]) == "ustar" {
		tr := tar.NewReader(bytes.NewReader(data))
		for {
			h, err := tr.Next()
			if err != nil {
				return ""
			}
			if h.Name == "freenas-v1.db" || strings.HasSuffix(h.Name, ".db") {
				head := make([]byte, 16)
				if _, err := io.ReadFull(tr, head); err == nil && bytes.HasPrefix(head, []byte("SQLite format 3\x00")) {
					return "tar"
				}
				return ""
			}
		}
	}
	return ""
}

// ConfigUpload stands in for config.upload's job: it checks the file the
// way TrueNAS does, "replaces" the settings and restarts the NAS. It returns
// the job id. Call with Mu held.
func (s *Server) ConfigUpload(data []byte) int {
	kind := ConfigFileKind(data)
	size := len(data)
	return s.StartJob("config.upload", func() (any, error) {
		if size > 10485760 {
			return nil, Errorf("[EFAULT] Uploaded config is greater than maximum allowed size (10485760 Bytes)")
		}
		if kind == "" {
			return nil, Errorf("[EFAULT] Neither a valid tar or TrueNAS database file was provided.")
		}
		s.Mu.Lock()
		s.Sys().Reboots++
		s.Ext["config.restored"] = kind
		s.Mu.Unlock()
		return nil, nil
	})
}

// demoSettingsFile is what the stand-in hands out for config.save: a file
// that starts like the settings database, or a tar of it with the secret
// seed, as TrueNAS writes them.
func demoSettingsFile(withSecrets bool) []byte {
	db := append([]byte("SQLite format 3\x00"), []byte("\n# OpenHex stand-in TrueNAS settings (demo)\n")...)
	if !withSecrets {
		return db
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, f := range []struct {
		name string
		data []byte
	}{{"freenas-v1.db", db}, {"pwenc_secret", []byte("demo-secret-seed")}} {
		_ = tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o600, Size: int64(len(f.data)), ModTime: time.Now()})
		_, _ = tw.Write(f.data)
	}
	_ = tw.Close()
	return buf.Bytes()
}

func init() {
	Seed(func(s *Server) {
		now := time.Now()
		cur := shortVersion(s.Version)
		l := s.BootEnvs()
		*l = []*BootEnv{
			{ID: cur, Active: true, Activated: true, Created: now.Add(-9 * 24 * time.Hour), UsedBytes: 3_221_225_472},
			{ID: "25.10.1", Created: now.Add(-96 * 24 * time.Hour), UsedBytes: 2_791_728_742},
			{ID: "25.04.2.6", Created: now.Add(-201 * 24 * time.Hour), UsedBytes: 2_684_354_560},
			{ID: "24.10.2.4", Created: now.Add(-372 * 24 * time.Hour), UsedBytes: 2_469_606_195, Keep: true},
		}
		for _, b := range *l {
			b.Dataset = "boot-pool/ROOT/" + b.ID
		}

		// zfs.resource.mount is private in TrueNAS: count calls so tests
		// can check that OpenHex never makes them.
		wrapMethod("apifix.mount", "zfs.resource.mount", func(base Method) Method {
			return func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
				s.Ext["apifix.private_calls"] = s.PrivateCalls() + 1
				return base(s, sess, p)
			}
		})
	})

	Register("boot.environment.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		rows := []map[string]any{}
		for _, b := range *s.BootEnvs() {
			rows = append(rows, b.entry())
		}
		return Query(rows, filters, opts)
	})
	Register("boot.environment.destroy", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			ID string `json:"id"`
		}
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		l := s.BootEnvs()
		for i, b := range *l {
			if b.ID != a.ID {
				continue
			}
			if b.Active {
				return nil, Errorf("[EINVAL] boot.environment.destroy: Deleting the active boot environment is not allowed")
			}
			*l = append((*l)[:i], (*l)[i+1:]...)
			return nil, nil
		}
		return nil, Errorf("[EINVAL] boot.environment.destroy: %q not found", a.ID)
	})
	// config.upload reads the file from a job pipe, so a plain call fails
	// as on TrueNAS; the file goes through /_upload/.
	Register("config.upload", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		return nil, Errorf("[EINVAL] config.upload: This method needs a file sent through /_upload/")
	})
}
