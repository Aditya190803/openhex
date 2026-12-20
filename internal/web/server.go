// Package web serves the OpenHex interface and its JSON API.
//
// Each signed-in browser session holds its own connection to TrueNAS,
// authenticated with that person's TrueNAS account. OpenHex stores no
// passwords and talks to no service outside your network.
package web

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Aditya190803/openhex/internal/truenas"
)

//go:embed static
var staticFiles embed.FS

func init() {
	// Phones read the web app manifest to add OpenHex to the home screen.
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
}

// Config sets up the server.
type Config struct {
	// TrueNAS is the box to manage. With more than one box, list them all in
	// Servers instead; people then pick one when they sign in.
	TrueNAS truenas.Options
	Servers []NAS
	// Demo shows a banner and the demo login hint.
	Demo bool
	// SecureCookies marks the session cookie Secure. Turn on behind HTTPS.
	SecureCookies bool
	// IdleTimeout signs people out after this long without activity.
	IdleTimeout time.Duration
	Version     string
}

// NAS is one TrueNAS box OpenHex can manage.
type NAS struct {
	Name    string
	Options truenas.Options
}

// Server is the HTTP server.
type Server struct {
	cfg      Config
	mux      *http.ServeMux
	mu       sync.Mutex
	sessions map[string]*session
	limiter  *limiter
}

type session struct {
	client     *truenas.Client
	server     string // NAS name
	user       string
	pendingOTP bool
	lastSeen   time.Time
	// mu serialises nothing on the client (it is safe for concurrent use);
	// it guards the fields above.
	mu sync.Mutex
}

// Ctx is passed to API handlers.
type Ctx struct {
	R    *http.Request
	W    http.ResponseWriter
	TN   *truenas.Client
	User string
	// Context is the request context.
	Context context.Context
	// Demo is true when OpenHex runs against the built-in stand-in TrueNAS.
	Demo bool
}

// Decode reads the JSON request body into v.
func (c *Ctx) Decode(v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(c.W, c.R.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return Fail(http.StatusBadRequest, "The request was not understood: "+err.Error())
	}
	return nil
}

// Path returns a path value from the route pattern, e.g. {name}.
func (c *Ctx) Path(name string) string { return c.R.PathValue(name) }

// Call is a shortcut for c.TN.Call with the request context.
func (c *Ctx) Call(method string, out any, params ...any) error {
	return c.TN.Call(c.Context, method, out, params...)
}

// StartJob is a shortcut for c.TN.StartJob. Return Job{ID} to the browser so it can follow progress.
func (c *Ctx) StartJob(method string, params ...any) (Job, error) {
	id, err := c.TN.StartJob(c.Context, method, params...)
	return Job{ID: id}, err
}

// Job is what a handler returns when it started a long TrueNAS task.
// The browser follows it at GET /api/jobs/{id}.
type Job struct {
	ID int64 `json:"job"`
}

// HandlerFunc handles one API route. Return a JSON-encodable value or an error.
type HandlerFunc func(c *Ctx) (any, error)

// HTTPError is an error with a status code and a message meant for people.
type HTTPError struct {
	Status  int
	Message string
}

func (e *HTTPError) Error() string { return e.Message }

// Fail returns an HTTPError.
func Fail(status int, msg string) error { return &HTTPError{Status: status, Message: msg} }

type route struct {
	pattern string
	h       HandlerFunc
	public  bool
}

var (
	routesMu sync.Mutex
	routes   []route
)

// Handle registers an API route for signed-in users, such as
// Handle("GET /api/storage/pools", h). Call it from init() in a feature package.
func Handle(pattern string, h HandlerFunc) {
	routesMu.Lock()
	defer routesMu.Unlock()
	routes = append(routes, route{pattern: pattern, h: h})
}

// New builds the server.
func New(cfg Config) *Server {
	if cfg.IdleTimeout == 0 {
		cfg.IdleTimeout = 12 * time.Hour
	}
	if len(cfg.Servers) == 0 {
		cfg.Servers = []NAS{{Name: "", Options: cfg.TrueNAS}}
	}
	s := &Server{cfg: cfg, mux: http.NewServeMux(), sessions: map[string]*session{}, limiter: newLimiter()}
	s.mux.HandleFunc("POST /api/login", s.login)
	s.mux.HandleFunc("POST /api/login/otp", s.loginOTP)
	s.mux.HandleFunc("POST /api/logout", s.logout)
	s.mux.HandleFunc("GET /api/meta", s.meta)
	routesMu.Lock()
	all := append([]route{}, routes...)
	routesMu.Unlock()
	all = append(all,
		route{pattern: "GET /api/me", h: func(c *Ctx) (any, error) { return map[string]any{"user": c.User}, nil }},
		route{pattern: "GET /api/jobs/{id}", h: getJob},
	)
	// The shell's bell asks for this on every page; until the activity
	// feature provides it, answer that nothing is unread.
	if !hasRoute(all, "GET /api/activity/summary") {
		all = append(all, route{pattern: "GET /api/activity/summary", h: func(*Ctx) (any, error) {
			return map[string]any{"unread": 0, "latest": nil}, nil
		}})
	}
	for _, r := range all {
		s.mux.Handle(r.pattern, s.api(r.h))
	}
	s.mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "No such API route"})
	})
	sub, _ := fs.Sub(staticFiles, "static")
	files := http.FileServer(http.FS(sub))
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// Single-page app: unknown paths without a file extension get index.html.
		if r.URL.Path == "/favicon.ico" || r.URL.Path == "/apple-touch-icon.png" {
			// Browsers and phones ask for these at the top level by habit.
			r = r.Clone(r.Context())
			r.URL.Path = "/img" + r.URL.Path
		} else if r.URL.Path != "/" && !staticExists(sub, r.URL.Path) && !assetPath(r.URL.Path) {
			// A page address (even one with a dot, like /people/person/maria.silva).
			r = r.Clone(r.Context())
			r.URL.Path = "/"
		}
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
	go s.reap()
	return s
}

// staticExists reports whether a path names a real file among the static files.
func staticExists(sub fs.FS, p string) bool {
	st, err := fs.Stat(sub, strings.TrimPrefix(path.Clean(p), "/"))
	return err == nil && !st.IsDir()
}

// assetPath reports whether a path points into the static file folders, where
// a missing file should stay a 404 instead of becoming the app's page.
func assetPath(p string) bool {
	for _, dir := range []string{"/js/", "/css/", "/img/", "/fonts/"} {
		if strings.HasPrefix(p, dir) {
			return true
		}
	}
	return false
}

func hasRoute(all []route, pattern string) bool {
	for _, r := range all {
		if r.pattern == pattern {
			return true
		}
	}
	return false
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	s.mux.ServeHTTP(w, r)
}

const cookieName = "openhex_session"

func (s *Server) api(h HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-OpenHex") != "1" {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "Missing request header"})
			return
		}
		sess, token := s.sessionFor(r)
		if sess == nil || sess.pendingOTP {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Please sign in"})
			return
		}
		if sess.client.Closed() {
			s.drop(token)
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "The connection to TrueNAS dropped. Please sign in again.", "reason": "nas_dropped"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		c := &Ctx{R: r.WithContext(ctx), W: w, TN: sess.client, User: sess.user, Context: ctx, Demo: s.cfg.Demo}
		out, err := h(c)
		if err != nil {
			writeError(w, err)
			return
		}
		if out == Written {
			return // the handler wrote its own reply (a picture, a file)
		}
		if out == nil {
			out = map[string]any{"ok": true}
		}
		writeJSON(w, http.StatusOK, out)
	})
}

func writeError(w http.ResponseWriter, err error) {
	var he *HTTPError
	var te *truenas.Error
	switch {
	case errors.As(err, &he):
		writeJSON(w, he.Status, map[string]any{"error": he.Message})
	case errors.As(err, &te):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": Friendly(te.Error())})
	case errors.Is(err, truenas.ErrClosed):
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "The connection to TrueNAS dropped. Please sign in again.", "reason": "nas_dropped"})
	default:
		log.Printf("api error: %v", err)
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": Friendly(err.Error())})
	}
}

// Friendly trims TrueNAS validation prefixes such as "pool_create.name: ".
func Friendly(msg string) string {
	msg = strings.TrimSpace(msg)
	if strings.HasPrefix(msg, "[") {
		if i := strings.Index(msg, "]"); i > 0 {
			msg = strings.TrimSpace(msg[i+1:])
		}
	}
	if i := strings.Index(msg, ": "); i > 0 && !strings.Contains(msg[:i], " ") && strings.Contains(msg[:i], ".") {
		msg = msg[i+2:]
	}
	return msg
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func getJob(c *Ctx) (any, error) {
	id, err := strconv.ParseInt(c.Path("id"), 10, 64)
	if err != nil {
		return nil, Fail(http.StatusBadRequest, "Bad job id")
	}
	j, err := c.TN.GetJob(c.Context, id)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"id": j.ID, "state": j.State, "done": j.Done(), "percent": j.Progress.Percent,
		"description": j.Progress.Description, "result": j.Result}
	if j.State == "FAILED" || j.State == "ABORTED" {
		msg := Friendly(j.Error)
		if msg == "" {
			msg = "The task did not finish."
		}
		out["error"] = msg
	}
	return out, nil
}

// ---- sessions ----

func (s *Server) sessionFor(r *http.Request) (*session, string) {
	ck, err := r.Cookie(cookieName)
	if err != nil {
		return nil, ""
	}
	s.mu.Lock()
	sess := s.sessions[ck.Value]
	s.mu.Unlock()
	if sess == nil {
		return nil, ""
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if time.Since(sess.lastSeen) > s.cfg.IdleTimeout {
		go s.drop(ck.Value)
		return nil, ""
	}
	sess.lastSeen = time.Now()
	return sess, ck.Value
}

func (s *Server) drop(token string) {
	s.mu.Lock()
	sess := s.sessions[token]
	delete(s.sessions, token)
	s.mu.Unlock()
	if sess != nil {
		_ = sess.client.Close()
	}
}

func (s *Server) reap() {
	for range time.Tick(time.Minute) {
		s.mu.Lock()
		var stale []string
		for t, sess := range s.sessions {
			sess.mu.Lock()
			if time.Since(sess.lastSeen) > s.cfg.IdleTimeout || sess.client.Closed() {
				stale = append(stale, t)
			}
			sess.mu.Unlock()
		}
		s.mu.Unlock()
		for _, t := range stale {
			s.drop(t)
		}
	}
}

func newToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Server) setCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true,
		Secure: s.cfg.SecureCookies, SameSite: http.SameSiteStrictMode, MaxAge: maxAge})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-OpenHex") != "1" {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "Missing request header"})
		return
	}
	ip := clientIP(r)
	if wait := s.limiter.wait(ip); wait > 0 {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "Too many tries. Wait " + wait.Round(time.Second).String() + " and try again."})
		return
	}
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Server   string `json:"server"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil || in.Username == "" || in.Password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Enter your TrueNAS username and password."})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	nas, ok := s.findNAS(in.Server)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Pick which NAS to sign in to."})
		return
	}
	client, err := truenas.Dial(ctx, nas.Options)
	if err != nil {
		log.Printf("login: %v", err)
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": "OpenHex could not reach your TrueNAS box. Check that it is on and that the address in OpenHex's settings is right."})
		return
	}
	res, err := client.Login(ctx, in.Username, in.Password)
	if err != nil {
		_ = client.Close()
		s.limiter.fail(ip)
		var te *truenas.Error
		msg := err.Error()
		if errors.As(err, &te) {
			msg = Friendly(te.Error())
		}
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": msg})
		return
	}
	s.limiter.ok(ip)
	token := newToken()
	sess := &session{client: client, server: nas.Name, user: in.Username, pendingOTP: res == truenas.LoginOTPRequired, lastSeen: time.Now()}
	s.mu.Lock()
	s.sessions[token] = sess
	s.mu.Unlock()
	s.setCookie(w, token, 0)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "otp_required": sess.pendingOTP, "user": in.Username})
}

func (s *Server) loginOTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-OpenHex") != "1" {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "Missing request header"})
		return
	}
	ck, err := r.Cookie(cookieName)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Please sign in"})
		return
	}
	s.mu.Lock()
	sess := s.sessions[ck.Value]
	s.mu.Unlock()
	if sess == nil || !sess.pendingOTP {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Please sign in"})
		return
	}
	ip := clientIP(r)
	if wait := s.limiter.wait(ip); wait > 0 {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "Too many tries. Wait " + wait.Round(time.Second).String() + " and try again."})
		return
	}
	var in struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&in)
	if err := sess.client.LoginOTP(r.Context(), strings.TrimSpace(in.Code)); err != nil {
		s.limiter.fail(ip)
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "That code did not work. Try the newest one from your authenticator app."})
		return
	}
	s.limiter.ok(ip)
	sess.mu.Lock()
	sess.pendingOTP = false
	sess.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "user": sess.user})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if ck, err := r.Cookie(cookieName); err == nil {
		s.drop(ck.Value)
	}
	s.setCookie(w, "", -1)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) meta(w http.ResponseWriter, r *http.Request) {
	sess, _ := s.sessionFor(r)
	user, server := "", ""
	if sess != nil && !sess.pendingOTP && !sess.client.Closed() {
		user, server = sess.user, sess.server
	}
	names := []string{}
	if len(s.cfg.Servers) > 1 {
		for _, n := range s.cfg.Servers {
			names = append(names, n.Name)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"demo": s.cfg.Demo, "version": s.cfg.Version, "user": user,
		"servers": names, "server": server})
}

// findNAS picks the box a sign-in is for. An empty name means the first box.
func (s *Server) findNAS(name string) (NAS, bool) {
	if name == "" {
		return s.cfg.Servers[0], true
	}
	for _, n := range s.cfg.Servers {
		if n.Name == name {
			return n, true
		}
	}
	return NAS{}, false
}

// ---- login rate limiting ----

type limiter struct {
	mu    sync.Mutex
	fails map[string][]time.Time
}

func newLimiter() *limiter { return &limiter{fails: map[string][]time.Time{}} }

// After 5 failures in 10 minutes, wait 30s per extra failure (max 10 min).
func (l *limiter) wait(ip string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	recent := l.fails[ip][:0]
	for _, t := range l.fails[ip] {
		if time.Since(t) < 10*time.Minute {
			recent = append(recent, t)
		}
	}
	l.fails[ip] = recent
	if len(recent) < 5 {
		return 0
	}
	d := time.Duration(len(recent)-4) * 30 * time.Second
	if d > 10*time.Minute {
		d = 10 * time.Minute
	}
	if left := d - time.Since(recent[len(recent)-1]); left > 0 {
		return left
	}
	return 0
}

func (l *limiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fails[ip] = append(l.fails[ip], time.Now())
}

func (l *limiter) ok(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, ip)
}
