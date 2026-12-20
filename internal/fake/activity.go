package fake

// Stand-in history for the activity centre: a few days of finished and
// failed jobs, audit log entries (audit.query) and dismissed alerts, so the
// demo's timeline looks like a NAS that has been in use. The story: an old
// pool "backup-old" held an app that was removed and the pool disconnected,
// TrueNAS was updated and restarted, a second person was added, a backup to
// another NAS failed while that NAS was off, and a newer update is waiting.
//
// Real core.get_jobs entries carry time_started and time_finished; the shared
// Job type does not, so this file wraps core.get_jobs to add them.

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// AuditEntry is one audit log record, shaped like audit.query's result.
type AuditEntry struct {
	AuditID   string         `json:"audit_id"`
	MsgTime   int64          `json:"message_timestamp"`
	Timestamp map[string]any `json:"timestamp"`
	Address   string         `json:"address"`
	Username  string         `json:"username"`
	Session   string         `json:"session"`
	Service   string         `json:"service"`
	Event     string         `json:"event"`
	EventData map[string]any `json:"event_data"`
	Success   bool           `json:"success"`
}

// activityState holds the stand-in's history.
type activityState struct {
	Audit []AuditEntry
	// Finished records when jobs ended, by job id.
	Finished map[int]time.Time
}

func (s *Server) activitySt() *activityState {
	if st, ok := s.Ext["activity.state"].(*activityState); ok {
		return st
	}
	st := &activityState{Finished: map[int]time.Time{}}
	s.Ext["activity.state"] = st
	return st
}

// AddAudit records an audit log entry. Call with Mu held.
func (s *Server) AddAudit(at time.Time, user, address, event string, data map[string]any, success bool) {
	st := s.activitySt()
	n := len(st.Audit) + 1
	st.Audit = append(st.Audit, AuditEntry{
		AuditID: fmt.Sprintf("6f1d2c3a-0000-4000-8000-%012d", n), MsgTime: at.Unix(),
		Timestamp: map[string]any{"$date": at.UnixMilli()}, Address: address, Username: user,
		Session: fmt.Sprintf("2b7e9c10-0000-4000-8000-%012d", n), Service: "MIDDLEWARE", Event: event,
		EventData: data, Success: success,
	})
}

// addPastJob records a job that ended at the given time. Call with Mu held.
func (s *Server) addPastJob(method string, args []any, ended time.Time, took time.Duration, errText string) {
	j := &Job{ID: s.NextID("job"), Method: method, Arguments: args, TimeAt: ended.Add(-took),
		Progress: map[string]any{"percent": 100, "description": "Done"}, State: "SUCCESS"}
	if errText != "" {
		j.State, j.Error = "FAILED", &errText
	}
	s.Jobs = append(s.Jobs, j)
	s.activitySt().Finished[j.ID] = ended
}

var wrapJobsOnce sync.Once

func init() {
	Seed(func(s *Server) {
		now := time.Now()
		ago := func(d time.Duration) time.Time { return now.Add(-d) }
		h := time.Hour
		day := 24 * h

		s.AddAudit(ago(6*day+3*h), "truenas_admin", "192.168.1.23", "AUTHENTICATION",
			map[string]any{"credentials": map[string]any{"type": "LOGIN_PASSWORD", "data": map[string]any{"username": "truenas_admin"}}, "error": nil}, true)
		s.addPastJob("update.download", []any{}, ago(6*day+2*h+40*time.Minute), 9*time.Minute, "")
		s.addPastJob("app.delete", []any{"plex", map[string]any{"remove_images": true}}, ago(4*day+5*h), 2*time.Minute, "")
		s.AddAudit(ago(4*day+4*h+50*time.Minute), "truenas_admin", "192.168.1.23", "METHOD_CALL",
			map[string]any{"method": "user.create", "description": "Create user jamie", "params": []any{}, "authenticated": true, "authorized": true}, true)
		s.AddAudit(ago(4*day+4*h+48*time.Minute), "truenas_admin", "192.168.1.23", "METHOD_CALL",
			map[string]any{"method": "group.create", "description": "Create group family", "params": []any{}, "authenticated": true, "authorized": true}, true)
		s.addPastJob("update.run", []any{map[string]any{"reboot": true}}, ago(73*h+4*time.Minute), 6*time.Minute, "")
		s.AddAudit(ago(73*h+2*time.Minute), "truenas_admin", "192.168.1.23", "REBOOT", map[string]any{"reason": "System update"}, true)
		s.AddAudit(ago(72*h+40*time.Minute), "truenas_admin", "192.168.1.23", "AUTHENTICATION",
			map[string]any{"credentials": map[string]any{"type": "LOGIN_PASSWORD", "data": map[string]any{"username": "truenas_admin"}}, "error": nil}, true)
		s.addPastJob("disk.wipe", []any{"sde", "QUICK"}, ago(2*day+6*h), 40*time.Second, "")
		s.addPastJob("pool.export", []any{"backup-old", map[string]any{"cascade": true, "destroy": false}}, ago(2*day+5*h+30*time.Minute), 30*time.Second, "")
		s.addPastJob("replication.run", []any{91}, ago(2*day+1*h), 3*time.Minute,
			"[EFAULT] ssh: connect to host 192.168.1.80 port 22: No route to host")
		s.addPastJob("catalog.sync", []any{}, ago(36*h), time.Minute, "")
		s.AddAudit(ago(27*h), "admin", "192.168.1.77", "AUTHENTICATION",
			map[string]any{"credentials": nil, "error": "Invalid username or password"}, false)
		s.addPastJob("update.download", []any{}, ago(25*h), 11*time.Minute, "")
		s.AddAudit(ago(2*h+15*time.Minute), "truenas_admin", "192.168.1.23", "AUTHENTICATION",
			map[string]any{"credentials": map[string]any{"type": "LOGIN_PASSWORD", "data": map[string]any{"username": "truenas_admin"}}, "error": nil}, true)

		// Dismissed alerts: the archive.
		s.Alerts = append(s.Alerts,
			&Alert{UUID: "replicationfailed-91", Klass: "ReplicationFailed", Level: "ERROR", Dismissed: true, Time: ago(2*day + 1*h),
				Text: `Replication "Photos to office NAS" failed: ssh: connect to host 192.168.1.80 port 22: No route to host`},
			&Alert{UUID: "smart-sde", Klass: "SMART", Level: "CRITICAL", Dismissed: true, Time: ago(2*day + 9*h),
				Text: "Device: /dev/sde [SAT], 8 Currently unreadable (pending) sectors."},
		)

		// Add real jobs' times to core.get_jobs, once for all servers.
		wrapJobsOnce.Do(func() {
			registryMu.Lock()
			defer registryMu.Unlock()
			orig := registry["core.get_jobs"]
			registry["core.get_jobs"] = func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
				res, err := orig(s, sess, p)
				if err != nil {
					return nil, err
				}
				return s.withJobTimes(res), nil
			}
		})
	})

	Register("audit.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var q struct {
			Services []string       `json:"services"`
			Filters  []any          `json:"query-filters"`
			Options  map[string]any `json:"query-options"`
		}
		_ = Arg(p, 0, &q)
		if len(q.Services) > 1 {
			return nil, Errorf("[EINVAL] audit.query.services: Querying more than one audit database in a single request is not supported")
		}
		if q.Options == nil {
			q.Options = map[string]any{}
		}
		if q.Options["limit"] == nil && q.Options["count"] == nil && q.Options["get"] == nil {
			return nil, Errorf("[EINVAL] audit.query.query-options: query-options must be set to either gather row count or contain a limit on the rows returned.")
		}
		if len(q.Services) == 1 && q.Services[0] != "MIDDLEWARE" {
			return []any{}, nil
		}
		// order_by on numbers sorts as text in Query, so sort here first.
		rows := append([]AuditEntry{}, s.activitySt().Audit...)
		for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
			rows[i], rows[j] = rows[j], rows[i]
		}
		opts := map[string]any{}
		for k, v := range q.Options {
			if k != "order_by" {
				opts[k] = v
			}
		}
		return Query(rows, q.Filters, opts)
	})
}

// withJobTimes adds time_started and time_finished to core.get_jobs rows.
func (s *Server) withJobTimes(res any) any {
	add := func(row map[string]any) {
		id, _ := row["id"].(float64)
		for _, j := range s.Jobs {
			if j.ID != int(id) {
				continue
			}
			row["time_started"] = map[string]any{"$date": j.TimeAt.UnixMilli()}
			row["time_finished"] = nil
			if j.State != "RUNNING" && j.State != "WAITING" {
				end, ok := s.activitySt().Finished[j.ID]
				if !ok {
					end = j.TimeAt.Add(s.JobDelay)
				}
				row["time_finished"] = map[string]any{"$date": end.UnixMilli()}
			}
		}
	}
	switch v := res.(type) {
	case []map[string]any:
		for _, r := range v {
			add(r)
		}
	case map[string]any:
		add(v)
	}
	return res
}
