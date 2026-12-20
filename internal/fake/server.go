// Package fake is a stand-in TrueNAS: a JSON-RPC 2.0 over WebSocket server
// that keeps everything in memory. It backs `openhex --demo` and the tests, so
// the whole app can be tried without a real NAS.
//
// It mimics the TrueNAS 25.10 / 27 middleware closely enough for OpenHex, not
// completely. Each feature adds its own methods in its own file through
// Register, so features can grow without touching this file.
package fake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Method handles one middleware call. params is the raw JSON params array.
// Return a JSON-encodable result, or an error (use Errorf for a clean message).
type Method func(s *Server, sess *Session, params []json.RawMessage) (any, error)

var (
	registryMu sync.Mutex
	registry   = map[string]Method{}
	seeds      []func(*Server)
)

// Register adds a middleware method to every fake server. Call it from init().
func Register(name string, m Method) {
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, dup := registry[name]; dup {
		panic("fake: method registered twice: " + name)
	}
	registry[name] = m
}

// Seed adds a function that fills in demo data when a server starts.
// Call it from init(). Seeds run in registration order after the base data.
func Seed(fn func(*Server)) {
	registryMu.Lock()
	defer registryMu.Unlock()
	seeds = append(seeds, fn)
}

// Errorf returns an error shaped like a TrueNAS validation error.
func Errorf(format string, a ...any) error { return &RPCError{Reason: fmt.Sprintf(format, a...)} }

// RPCError is sent back as a JSON-RPC error.
type RPCError struct{ Reason string }

func (e *RPCError) Error() string { return e.Reason }

// Session is one websocket connection.
type Session struct {
	User string
	otp  string // pending username waiting for a second factor

	// push sends a notification (a message without an id) on this
	// connection, for subscriptions (apps_events.go). Nil in tests that call
	// methods directly. gone is closed when the connection ends.
	push func(msg []byte)
	gone chan struct{}
}

// Server is an in-memory TrueNAS.
type Server struct {
	// Mu guards all state below and Ext. Methods are called with Mu held,
	// so they must not lock it themselves.
	Mu sync.Mutex

	Hostname string
	Version  string
	Started  time.Time
	TimeZone string

	Disks    []*Disk
	Pools    []*Pool
	Datasets []*Dataset
	Users    []*User
	Groups   []*Group
	Alerts   []*Alert
	Jobs     []*Job

	// Passwords by username, for auth.login_ex.
	Passwords map[string]string
	// OTP secrets: usernames that need a second factor, and their code.
	OTP map[string]string

	// Ext holds state owned by feature files, keyed by feature name.
	Ext map[string]any

	nextID map[string]int
	// JobDelay is how long a fake job takes. Tests set it to 0.
	JobDelay time.Duration
}

// New returns a server filled with demo data.
func New() *Server {
	s := &Server{
		Hostname:  "truenas",
		Version:   "TrueNAS-25.10.9",
		Started:   time.Now().Add(-73 * time.Hour),
		TimeZone:  "Etc/UTC",
		Passwords: map[string]string{"truenas_admin": "demo"},
		OTP:       map[string]string{},
		Ext:       map[string]any{},
		nextID:    map[string]int{},
		JobDelay:  600 * time.Millisecond,
	}
	s.seedBase()
	registryMu.Lock()
	fns := append([]func(*Server){}, seeds...)
	registryMu.Unlock()
	for _, fn := range fns {
		fn(s)
	}
	return s
}

// NextID hands out ids per kind ("pool", "user", ...). Call with Mu held.
func (s *Server) NextID(kind string) int {
	s.nextID[kind]++
	return s.nextID[kind]
}

// ServeHTTP accepts websocket connections on any path.
// Download is a file handed out by the fake core.download, served once at
// /_download/<id>?auth_token=<token>.
type Download struct {
	Token string
	Name  string
	Body  []byte
}

func (s *Server) serveDownload(w http.ResponseWriter, r *http.Request) {
	key := "download:" + strings.TrimPrefix(r.URL.Path, "/_download/")
	s.Mu.Lock()
	d, ok := s.Ext[key].(Download)
	if ok && d.Token == r.URL.Query().Get("auth_token") {
		delete(s.Ext, key)
	} else {
		ok = false
	}
	s.Mu.Unlock()
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(d.Body)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/_download/") {
		s.serveDownload(w, r)
		return
	}
	if r.URL.Path == "/_upload" || strings.HasPrefix(r.URL.Path, "/_upload/") {
		s.serveUpload(w, r)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(64 << 20)
	sess := &Session{gone: make(chan struct{})}
	defer close(sess.gone)
	ctx := r.Context()
	var wmu sync.Mutex
	sess.push = func(out []byte) {
		wmu.Lock()
		defer wmu.Unlock()
		wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		_ = conn.Write(wctx, websocket.MessageText, out)
	}
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		go func(data []byte) {
			out := s.handle(sess, data)
			if out == nil {
				return
			}
			wmu.Lock()
			defer wmu.Unlock()
			wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			_ = conn.Write(wctx, websocket.MessageText, out)
		}(data)
	}
}

type request struct {
	ID     json.RawMessage   `json:"id"`
	Method string            `json:"method"`
	Params []json.RawMessage `json:"params"`
}

func (s *Server) handle(sess *Session, data []byte) []byte {
	var req request
	if err := json.Unmarshal(data, &req); err != nil {
		return nil
	}
	result, err := s.Call(sess, req.Method, req.Params)
	resp := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	if err != nil {
		reason := err.Error()
		resp["error"] = map[string]any{
			"code": -32001, "message": "Method call error",
			"data": map[string]any{"error": 22, "errname": "EINVAL", "reason": reason, "extra": nil},
		}
	} else {
		resp["result"] = result
	}
	out, _ := json.Marshal(resp)
	return out
}

// Call runs a method as if it came over the wire. Useful in tests.
func (s *Server) Call(sess *Session, method string, params []json.RawMessage) (any, error) {
	registryMu.Lock()
	m, ok := registry[method]
	registryMu.Unlock()
	if !ok {
		return nil, Errorf("Method does not exist: %s", method)
	}
	if sess.User == "" && !strings.HasPrefix(method, "auth.") && method != "core.ping" {
		return nil, Errorf("Not authenticated")
	}
	s.Mu.Lock()
	defer s.Mu.Unlock()
	res, err := m(s, sess, params)
	if id, ok := res.(int); ok && err == nil {
		// A job method: record its arguments as real TrueNAS does.
		for _, j := range s.Jobs {
			if j.ID == id && j.Method == method && j.Arguments == nil {
				args := make([]any, len(params))
				for i, p := range params {
					_ = json.Unmarshal(p, &args[i])
				}
				j.Arguments = args
			}
		}
	}
	return res, err
}

// Arg decodes params[i] into out. A missing param leaves out unchanged.
func Arg(params []json.RawMessage, i int, out any) error {
	if i >= len(params) || len(params[i]) == 0 || string(params[i]) == "null" {
		return nil
	}
	if err := json.Unmarshal(params[i], out); err != nil {
		return Errorf("bad argument %d: %v", i+1, err)
	}
	return nil
}

// ---- jobs ----

// Job is a fake long-running task.
type Job struct {
	ID       int            `json:"id"`
	Method   string         `json:"method"`
	State    string         `json:"state"`
	Error    *string        `json:"error"`
	Result   any            `json:"result"`
	Progress map[string]any `json:"progress"`
	// Arguments and LogsExcerpt mirror the fields real TrueNAS jobs carry.
	Arguments   []any     `json:"arguments"`
	LogsExcerpt *string   `json:"logs_excerpt"`
	TimeAt      time.Time `json:"-"`
}

// StartJob records a job and runs fn after JobDelay without Mu held;
// fn itself must lock s.Mu if it touches state. Call StartJob with Mu held.
// It returns the job id, which is what TrueNAS returns for job methods.
func (s *Server) StartJob(method string, fn func() (any, error)) int {
	j := &Job{ID: s.NextID("job"), Method: method, State: "RUNNING",
		Progress: map[string]any{"percent": 0, "description": "Working"}, TimeAt: time.Now()}
	s.Jobs = append(s.Jobs, j)
	run := func() {
		res, err := fn()
		s.Mu.Lock()
		defer s.Mu.Unlock()
		j.Progress = map[string]any{"percent": 100, "description": "Done"}
		if err != nil {
			msg := err.Error()
			j.State, j.Error = "FAILED", &msg
		} else {
			j.State, j.Result = "SUCCESS", res
		}
	}
	if s.JobDelay == 0 {
		// Run after the caller releases Mu.
		go run()
	} else {
		go func() { time.Sleep(s.JobDelay); run() }()
	}
	return j.ID
}

// ---- base data and methods ----

// Disk is a physical disk.
type Disk struct {
	Identifier  string  `json:"identifier"`
	Name        string  `json:"name"`
	Devname     string  `json:"devname"`
	Serial      string  `json:"serial"`
	Size        int64   `json:"size"`
	Model       string  `json:"model"`
	Type        string  `json:"type"` // HDD or SSD
	Rotation    *int    `json:"rotationrate"`
	Description string  `json:"description"`
	Pool        *string `json:"pool"`
	Bus         string  `json:"bus"`
	// Not part of disk.query, used by the fake for health.
	Temp      float64 `json:"-"`
	ReadErrs  int     `json:"-"`
	WriteErrs int     `json:"-"`
	CksumErrs int     `json:"-"`
	Faulted   bool    `json:"-"`
}

// Vdev is one group of disks in a pool.
type Vdev struct {
	Type  string   `json:"type"` // MIRROR, RAIDZ1, RAIDZ2, RAIDZ3, STRIPE
	Disks []string `json:"disks"`
}

// Pool is a storage pool.
type Pool struct {
	ID           int       `json:"id"`
	Name         string    `json:"name"`
	Data         []Vdev    `json:"-"`
	Spares       []string  `json:"-"`
	Used         int64     `json:"-"`
	Scrubbed     time.Time `json:"-"`
	ScrubRunning bool      `json:"-"`
}

// Dataset is a ZFS filesystem.
type Dataset struct {
	ID        string            `json:"id"`
	Pool      string            `json:"pool"`
	ShareType string            `json:"share_type"`
	Used      int64             `json:"-"`
	Quota     int64             `json:"-"`
	Comments  string            `json:"-"`
	Props     map[string]string `json:"-"`
}

// User is a local account.
type User struct {
	ID       int      `json:"id"`
	UID      int      `json:"uid"`
	Username string   `json:"username"`
	FullName string   `json:"full_name"`
	Email    *string  `json:"email"`
	Builtin  bool     `json:"builtin"`
	Local    bool     `json:"local"`
	SMB      bool     `json:"smb"`
	Locked   bool     `json:"locked"`
	Home     string   `json:"home"`
	Group    int      `json:"-"` // primary group id
	Groups   []int    `json:"groups"`
	Roles    []string `json:"roles"`
}

// Group is a local group.
type Group struct {
	ID      int    `json:"id"`
	GID     int    `json:"gid"`
	Name    string `json:"name"`
	Builtin bool   `json:"builtin"`
	Local   bool   `json:"local"`
	SMB     bool   `json:"smb"`
	Users   []int  `json:"users"`
}

// Alert is a system alert.
type Alert struct {
	UUID      string    `json:"uuid"`
	Klass     string    `json:"klass"`
	Level     string    `json:"level"`
	Text      string    `json:"formatted"`
	Dismissed bool      `json:"dismissed"`
	Time      time.Time `json:"-"`
}

// TiB is 2^40 bytes.
const TiB = int64(1) << 40

func ptr[T any](v T) *T { return &v }

func (s *Server) seedBase() {
	rot := 7200
	for i, l := range []string{"a", "b", "c", "d", "e", "f"} {
		d := &Disk{Identifier: "{serial}WD-DEMO" + l, Name: "sd" + l, Devname: "/dev/sd" + l,
			Serial: fmt.Sprintf("WD-DEMO%03d", i+1), Size: 4 * TiB, Model: "WDC WD40EFPX-68C6CN0",
			Type: "HDD", Rotation: &rot, Bus: "ATA", Temp: 34 + float64(i)}
		s.Disks = append(s.Disks, d)
	}
	s.Disks[5].Temp = 52 // one warm disk, to show the health wording
	boot := "boot-pool"
	s.Disks = append(s.Disks, &Disk{Identifier: "{serial}NVME-BOOT", Name: "nvme0n1", Devname: "/dev/nvme0n1",
		Serial: "S5GXNX0R", Size: 256 << 30, Model: "Samsung SSD 980", Type: "SSD", Bus: "NVME", Pool: &boot, Temp: 41})

	s.Groups = []*Group{
		{ID: s.NextID("group"), GID: 545, Name: "builtin_users", Builtin: true, Local: true, SMB: true},
		{ID: s.NextID("group"), GID: 544, Name: "builtin_administrators", Builtin: true, Local: true, SMB: true},
		{ID: s.NextID("group"), GID: 950, Name: "truenas_admin", Builtin: false, Local: true},
	}
	admin := &User{ID: s.NextID("user"), UID: 950, Username: "truenas_admin", FullName: "Local Administrator",
		Local: true, Home: "/home/truenas_admin", Group: 3, Groups: []int{2}, Roles: []string{"FULL_ADMIN"}}
	s.Users = []*User{
		{ID: s.NextID("user"), UID: 0, Username: "root", FullName: "root", Builtin: true, Local: true, Home: "/root", Locked: true},
		admin,
	}
	s.Alerts = []*Alert{{UUID: "a1", Klass: "NoPools", Level: "INFO", Text: "No storage pools are set up yet.", Time: time.Now()}}
}

// FindPool returns the pool with that name, or nil. Call with Mu held.
func (s *Server) FindPool(name string) *Pool {
	for _, p := range s.Pools {
		if p.Name == name {
			return p
		}
	}
	return nil
}

// FindDisk returns the disk with that name, or nil. Call with Mu held.
func (s *Server) FindDisk(name string) *Disk {
	for _, d := range s.Disks {
		if d.Name == name {
			return d
		}
	}
	return nil
}

// FindDataset returns the dataset with that id, or nil. Call with Mu held.
func (s *Server) FindDataset(id string) *Dataset {
	for _, d := range s.Datasets {
		if d.ID == id {
			return d
		}
	}
	return nil
}

// FindUser returns the user with that username, or nil. Call with Mu held.
func (s *Server) FindUser(name string) *User {
	for _, u := range s.Users {
		if u.Username == name {
			return u
		}
	}
	return nil
}

// AddAlert adds or replaces an alert by class. Call with Mu held.
func (s *Server) AddAlert(klass, level, text string) {
	for _, a := range s.Alerts {
		if a.Klass == klass {
			a.Level, a.Text, a.Time = level, text, time.Now()
			return
		}
	}
	s.Alerts = append(s.Alerts, &Alert{UUID: fmt.Sprintf("%s-%d", strings.ToLower(klass), s.NextID("alert")),
		Klass: klass, Level: level, Text: text, Time: time.Now()})
}

// ClearAlert removes alerts of a class. Call with Mu held.
func (s *Server) ClearAlert(klass string) {
	out := s.Alerts[:0]
	for _, a := range s.Alerts {
		if a.Klass != klass {
			out = append(out, a)
		}
	}
	s.Alerts = out
}

func init() {
	Register("core.ping", func(*Server, *Session, []json.RawMessage) (any, error) { return "pong", nil })

	Register("auth.login_ex", func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
		var a struct {
			Mechanism, Username, Password, APIKey string `json:"-"`
		}
		var raw map[string]any
		if err := Arg(p, 0, &raw); err != nil {
			return nil, err
		}
		a.Mechanism, _ = raw["mechanism"].(string)
		a.Username, _ = raw["username"].(string)
		a.Password, _ = raw["password"].(string)
		a.APIKey, _ = raw["api_key"].(string)
		secret := a.Password
		if a.Mechanism == "API_KEY_PLAIN" {
			secret = a.APIKey
		} else if a.Mechanism != "PASSWORD_PLAIN" {
			return nil, Errorf("unsupported mechanism %s", a.Mechanism)
		}
		if want, ok := s.Passwords[a.Username]; !ok || want != secret || secret == "" {
			return map[string]any{"response_type": "AUTH_ERR"}, nil
		}
		if _, need := s.OTP[a.Username]; need && a.Mechanism == "PASSWORD_PLAIN" {
			sess.otp = a.Username
			return map[string]any{"response_type": "OTP_REQUIRED", "username": a.Username}, nil
		}
		sess.User = a.Username
		return map[string]any{"response_type": "SUCCESS"}, nil
	})
	Register("auth.login_ex_continue", func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
		var raw map[string]any
		_ = Arg(p, 0, &raw)
		code, _ := raw["otp_token"].(string)
		if sess.otp == "" || s.OTP[sess.otp] != code {
			return map[string]any{"response_type": "OTP_REQUIRED"}, nil
		}
		sess.User, sess.otp = sess.otp, ""
		return map[string]any{"response_type": "SUCCESS"}, nil
	})
	Register("auth.me", func(s *Server, sess *Session, _ []json.RawMessage) (any, error) {
		u := s.FindUser(sess.User)
		if u == nil {
			return nil, Errorf("Not authenticated")
		}
		return map[string]any{"pw_name": u.Username, "pw_gecos": u.FullName, "privilege": map[string]any{"roles": map[string]any{"$set": u.Roles}}}, nil
	})

	Register("core.get_jobs", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		_ = Arg(p, 0, &filters)
		return Query(s.Jobs, filters, nil)
	})

	Register("system.info", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		up := time.Since(s.Started)
		return map[string]any{
			"version": s.Version, "hostname": s.Hostname, "physmem": int64(32) << 30,
			"model": "AMD Ryzen 5 5600G with Radeon Graphics", "cores": 12, "physical_cores": 6,
			"loadavg": []float64{0.21, 0.30, 0.28}, "uptime_seconds": up.Seconds(),
			"uptime": up.Truncate(time.Minute).String(), "system_product": "Demo NAS", "timezone": s.TimeZone,
			"ecc_memory": false, "datetime": time.Now().UTC(),
		}, nil
	})

	Register("alert.list", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		out := []map[string]any{}
		for _, a := range s.Alerts {
			out = append(out, map[string]any{"uuid": a.UUID, "id": a.UUID, "klass": a.Klass, "level": a.Level,
				"formatted": a.Text, "text": a.Text, "dismissed": a.Dismissed, "datetime": a.Time.UTC(),
				"last_occurrence": a.Time.UTC(), "source": "", "node": "A", "key": a.UUID, "one_shot": false})
		}
		return out, nil
	})
	Register("alert.dismiss", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id string
		_ = Arg(p, 0, &id)
		for _, a := range s.Alerts {
			if a.UUID == id {
				a.Dismissed = true
			}
		}
		return nil, nil
	})
	Register("alert.restore", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id string
		_ = Arg(p, 0, &id)
		for _, a := range s.Alerts {
			if a.UUID == id {
				a.Dismissed = false
			}
		}
		return nil, nil
	})

	Register("disk.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		return Query(s.Disks, filters, opts)
	})
	Register("disk.details", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var o struct {
			Type string `json:"type"`
		}
		o.Type = "BOTH"
		_ = Arg(p, 0, &o)
		used, unused := []map[string]any{}, []map[string]any{}
		for _, d := range s.Disks {
			raw, _ := json.Marshal(d)
			var e map[string]any
			_ = json.Unmarshal(raw, &e)
			e["imported_zpool"] = d.Pool
			e["exported_zpool"] = s.ExportedPoolOf(d.Name)
			if d.Pool != nil {
				used = append(used, e)
			} else {
				unused = append(unused, e)
			}
		}
		switch o.Type {
		case "USED":
			return used, nil
		case "UNUSED":
			return unused, nil
		}
		return map[string]any{"used": used, "unused": unused}, nil
	})
	Register("disk.temperatures", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var names []string
		_ = Arg(p, 0, &names)
		out := map[string]any{}
		for _, d := range s.Disks {
			if len(names) == 0 || contains(names, d.Name) {
				if d.Temp > 0 {
					out[d.Name] = d.Temp
				} else {
					out[d.Name] = nil // the disk reports no temperature (USB enclosures, some SAS disks)
				}
			}
		}
		return out, nil
	})

	Register("user.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		for _, u := range s.Users {
			u.Groups = groupsOf(s, u)
		}
		return Query(s.Users, filters, opts)
	})
	Register("group.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		return Query(s.Groups, filters, opts)
	})
}

func groupsOf(s *Server, u *User) []int {
	out := []int{}
	for _, g := range s.Groups {
		for _, id := range g.Users {
			if id == u.ID {
				out = append(out, g.ID)
			}
		}
	}
	if u.Username == "truenas_admin" && !containsInt(out, 2) {
		out = append(out, 2)
	}
	sort.Ints(out)
	return out
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// ErrNotFound is a convenience error.
var ErrNotFound = errors.New("not found")
