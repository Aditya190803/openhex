package fake

import (
	"encoding/json"
	"path"
	"strconv"
	"strings"
)

// Helpers for account-security tests (backup buddy sign-ins, two-step
// sign-in, file browser roles).

// UserEntry returns an account as user.query shows it, or nil. Call with Mu held.
func (s *Server) UserEntry(name string) map[string]any {
	u := s.FindUser(name)
	if u == nil {
		return nil
	}
	return s.peopleEntry(u)
}

// UserTwoFactorURI is the provisioning URI of a user's current two-step
// secret, or nil. Call with Mu held.
func (s *Server) UserTwoFactorURI(name string) any {
	u := s.FindUser(name)
	if u == nil {
		return nil
	}
	return s.peopleTwoFactorConfig(u)["provisioning_uri"]
}

// SetRealpath makes filesystem.stat report real as the real path of p, as
// if a folder on the way had been swapped for a link. An empty real undoes
// it. Call with Mu held.
func (s *Server) SetRealpath(p, real string) {
	m, _ := s.Ext["acctsec.realpath"].(map[string]string)
	if m == nil {
		m = map[string]string{}
		s.Ext["acctsec.realpath"] = m
	}
	if real == "" {
		delete(m, path.Clean(p))
	} else {
		m[path.Clean(p)] = real
	}
}

func init() {
	Seed(func(*Server) {
		// filesystem.statfs opens the path with RESOLVE_NO_SYMLINKS and
		// reports the mount's flags (RO or RW among them); see
		// plugins/filesystem.py statfs and api/v25_10_5/filesystem.py
		// StatfsFlags. A dataset whose Props["readonly"] is "on" is mounted
		// read-only.
		wrapMethod("acctsec.statfs", "filesystem.statfs", func(base Method) Method {
			return func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
				var target string
				_ = Arg(p, 0, &target)
				target = path.Clean(target)
				s.shares()
				for q := target; q != "/" && q != "." && strings.HasPrefix(q, "/mnt/"); q = path.Dir(q) {
					if n, _ := s.fsLookup(q); n != nil && n.Type == "SYMLINK" {
						return nil, Errorf("[ELOOP] Symlinks are not permitted.")
					}
				}
				out, err := base(s, sess, p)
				m, ok := out.(map[string]any)
				if err != nil || !ok {
					return out, err
				}
				flag := "RW"
				if src, _ := m["source"].(string); src != "" {
					if d := s.FindDataset(src); d != nil && strings.EqualFold(d.Props["readonly"], "on") {
						flag = "RO"
					}
				}
				m["flags"] = []string{flag, "XATTR", "NFS4ACL", "CASESENSITIVE", "NOATIME"}
				return m, nil
			}
		})
		wrapMethod("acctsec.stat", "filesystem.stat", func(base Method) Method {
			return func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
				out, err := base(s, sess, p)
				if m, ok := out.(map[string]any); ok && err == nil {
					var target string
					_ = Arg(p, 0, &target)
					over, _ := s.Ext["acctsec.realpath"].(map[string]string)
					if real, ok := over[path.Clean(target)]; ok {
						m["realpath"] = real
					}
				}
				return out, err
			}
		})
	})
}

// SetShareReadonly marks an SMB share read-only or not. Call with Mu held.
func (s *Server) SetShareReadonly(name string, ro bool) {
	for _, sh := range s.shares().SMB {
		if strings.EqualFold(sh.Name, name) {
			sh.Readonly = ro
		}
	}
}

// SetShareACL replaces an SMB share's access list (sharing.smb.setacl
// entries). Call with Mu held.
func (s *Server) SetShareACL(name string, acl []map[string]any) {
	s.shares().ACL[strings.ToLower(name)] = acl
}

// UserSID is the SID the stand-in gives a local account in share access lists.
func UserSID(uid int) string { return fakeSIDPrefix + "20" + strconv.Itoa(uid) }
