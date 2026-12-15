package fake

import "encoding/json"

// Service is a system service such as SMB (cifs), NFS or SSH.
type Service struct {
	ID      int    `json:"id"`
	Service string `json:"service"`
	Enable  bool   `json:"enable"`
	State   string `json:"state"` // RUNNING or STOPPED
	Pids    []int  `json:"pids"`
}

func init() {
	Seed(func(s *Server) {
		for _, name := range []string{"cifs", "nfs", "ssh", "ups", "snmp", "ftp", "iscsitarget", "nvmet"} {
			s.Ext["service:"+name] = &Service{ID: s.NextID("service"), Service: name, State: "STOPPED", Pids: []int{}}
		}
	})
	Register("service.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		return Query(s.services(), filters, opts)
	})
	Register("service.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id any
		var a struct {
			Enable *bool `json:"enable"`
		}
		_ = Arg(p, 0, &id)
		_ = Arg(p, 1, &a)
		svc := s.findService(id)
		if svc == nil {
			return nil, Errorf("Service not found")
		}
		if a.Enable != nil {
			svc.Enable = *a.Enable
		}
		return svc.ID, nil
	})
	control := func(state string) Method {
		return func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
			var name string
			_ = Arg(p, 0, &name)
			svc := s.findService(name)
			if svc == nil {
				return nil, Errorf("Service %s not found", name)
			}
			return s.StartJob("service.control", func() (any, error) {
				s.Mu.Lock()
				defer s.Mu.Unlock()
				svc.State = state
				return state == "RUNNING", nil
			}), nil
		}
	}
	// TrueNAS 25.10+ runs service changes as jobs through service.control.
	Register("service.control", func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
		var verb string
		_ = Arg(p, 0, &verb)
		rest := p
		if len(p) > 0 {
			rest = p[1:]
		}
		switch verb {
		case "START", "RESTART", "RELOAD":
			return control("RUNNING")(s, sess, rest)
		case "STOP":
			return control("STOPPED")(s, sess, rest)
		}
		return nil, Errorf("unknown service verb %s", verb)
	})
}

// Services lists services. Call with Mu held.
func (s *Server) services() []*Service {
	out := []*Service{}
	for _, name := range []string{"cifs", "nfs", "ssh", "ups", "snmp", "ftp", "iscsitarget", "nvmet"} {
		if svc, ok := s.Ext["service:"+name].(*Service); ok {
			out = append(out, svc)
		}
	}
	return out
}

// FindService finds a service by name. Call with Mu held.
func (s *Server) FindService(name string) *Service { return s.findService(name) }

func (s *Server) findService(id any) *Service {
	for _, svc := range s.services() {
		switch v := id.(type) {
		case string:
			if svc.Service == v {
				return svc
			}
		case float64:
			if svc.ID == int(v) {
				return svc
			}
		}
	}
	return nil
}
