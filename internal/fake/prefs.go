package fake

import (
	"encoding/json"
	"sync"
)

// Per-user UI attributes, as TrueNAS keeps them: auth.set_attribute(key, value)
// stores a value in the signed-in user's attributes, and auth.me returns them
// under "attributes". OpenHex keeps its preferences there.

func (s *Server) userAttributes(user string) map[string]any {
	key := "attributes:" + user
	m, ok := s.Ext[key].(map[string]any)
	if !ok {
		m = map[string]any{}
		s.Ext[key] = m
	}
	return m
}

var wrapMeOnce sync.Once

func init() {
	Register("auth.set_attribute", func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
		if sess.User == "" {
			return nil, Errorf("Not authenticated")
		}
		var key string
		var value any
		if err := Arg(p, 0, &key); err != nil {
			return nil, err
		}
		if key == "" {
			return nil, Errorf("key: this field is required")
		}
		if err := Arg(p, 1, &value); err != nil {
			return nil, err
		}
		s.userAttributes(sess.User)[key] = value
		return nil, nil
	})
	Register("auth.unset_attribute", func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
		if sess.User == "" {
			return nil, Errorf("Not authenticated")
		}
		var key string
		if err := Arg(p, 0, &key); err != nil {
			return nil, err
		}
		delete(s.userAttributes(sess.User), key)
		return nil, nil
	})
	// auth.me is registered with the base methods; add "attributes" to its
	// reply once every init() has run (seeds run when a server starts).
	Seed(func(*Server) {
		wrapMeOnce.Do(func() {
			registryMu.Lock()
			defer registryMu.Unlock()
			base := registry["auth.me"]
			if base == nil {
				return
			}
			registry["auth.me"] = func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
				res, err := base(s, sess, p)
				if err != nil {
					return res, err
				}
				if m, ok := res.(map[string]any); ok {
					attrs := map[string]any{}
					for k, v := range s.userAttributes(sess.User) {
						attrs[k] = v
					}
					m["attributes"] = attrs
				}
				return res, nil
			}
		})
	})
}
