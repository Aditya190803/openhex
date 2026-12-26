// Package web serves the OpenHex interface and its JSON API.
//
// Each signed-in browser session holds its own connection to TrueNAS,
// authenticated with that person's TrueNAS account. OpenHex stores no
// passwords. See SECURITY.md for what it does contact.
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
	"net/netip"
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
	// SecureCookies marks the session cookie Secure (with the __Host-
	// prefix) even on plain-HTTP requests. Turn on behind a reverse proxy
	// that serves HTTPS. Requests that arrive over TLS always get a secure
	// cookie.
	SecureCookies bool
	// IdleTimeout signs people out after this long without activity
	// (default 12 hours).
	IdleTimeout time.Duration
	// MaxSessionAge signs people out this long after they signed in, however
	// active they are (default 7 days).
	MaxSessionAge time.Duration
	// TrustedProxies are reverse proxies whose X-Forwarded-For and
	// X-Forwarded-Proto headers OpenHex believes.
	TrustedProxies []netip.Prefix
	// TLS describes the certificate OpenHex serves, for Settings > About.
	TLS *TLSInfo
	// Allowlist is TrueNAS's "Allowed IP addresses" (ui_allowlist) for the
	// first box, as read at start. OpenHex re-reads it at each sign-in.
	Allowlist []string
	Version   string
}

// pendingOTPTimeout is how long a half-finished two-step sign-in waits for
// its code.
const pendingOTPTimeout = 5 * time.Minute

// maxPendingOTP is how many half-finished two-step sign-ins one account may
// have open at once; older ones are dropped.
const maxPendingOTP = 3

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
	// Sign-in limits: by client address, and (more leniently) by account,
	// so guessing from many addresses is slowed too.
	ipLimit, userLimit *Limiter
	allow              allowlists
}

type session struct {
	client  *truenas.Client
	server  string // NAS name
	user    string
	created time.Time
	// mu guards the fields below; the client is safe for concurrent use.
	mu         sync.Mutex
	pendingOTP bool
	lastSeen   time.Time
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

	srv    *Server
	sess   *session
	ip     string
	server string
}

// EndOtherSessions signs the same account out on every other browser on
// this NAS, keeping the one making this request (for example after the
// person changed their own password).
func (c *Ctx) EndOtherSessions() {
	if c.srv != nil && c.sess != nil {
		c.srv.endSessions(func(s *session) bool { return s != c.sess && s.server == c.sess.server && s.user == c.User })
	}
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
	if cfg.MaxSessionAge == 0 {
		cfg.MaxSessionAge = 7 * 24 * time.Hour
	}
	if len(cfg.Servers) == 0 {
		cfg.Servers = []NAS{{Name: "", Options: cfg.TrueNAS}}
	}
	userLimit := NewLimiter()
	userLimit.Free = 10
	s := &Server{cfg: cfg, mux: http.NewServeMux(), sessions: map[string]*session{}, ipLimit: NewLimiter(), userLimit: userLimit}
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
	files := http.FileServer(http.FS(noDirs{sub}))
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
	if len(cfg.Allowlist) > 0 {
		s.allow.set(cfg.Servers[0].Name, cfg.Allowlist)
	}
	go s.reap()
	register(s)
	return s
}

// noDirs hides directories from the file server, so a folder such as
// /img/apps/ is a 404 instead of a listing. The top folder stays, for
// index.html at /.
type noDirs struct{ fs.FS }

func (n noDirs) Open(name string) (fs.File, error) {
	f, err := n.FS.Open(name)
	if err != nil || name == "." {
		return f, err
	}
	if st, err := f.Stat(); err != nil || st.IsDir() {
		f.Close()
		return nil, fs.ErrNotExist
	}
	return f, nil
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
	// No Strict-Transport-Security: HSTS covers every port of the host, so
	// it would force the NAS's plain-HTTP apps onto HTTPS too, and with a
	// self-signed certificate it removes the browser's "continue anyway".
	s.mux.ServeHTTP(w, r)
}

// The session cookie. Over HTTPS it carries the __Host- prefix, which makes
// browsers insist on Secure, Path=/ and no Domain, so no other site or
// subdomain can set or overwrite it.
const (
	cookieName       = "openhex_session"
	secureCookieName = "__Host-openhex_session"
)

func (s *Server) api(h HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-OpenHex") != "1" {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "Missing request header"})
			return
		}
		sess, token, pending := s.sessionFor(r)
		if sess == nil || pending {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Please sign in"})
			return
		}
		ip := s.clientIP(r)
		if !s.allow.allowed(sess.server, ip) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": notAllowedMsg, "reason": "not_allowed"})
			return
		}
		if sess.client.Closed() {
			s.drop(token)
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "The connection to TrueNAS dropped. Please sign in again.", "reason": "nas_dropped"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		c := &Ctx{R: r.WithContext(ctx), W: w, TN: sess.client, User: sess.user, Context: ctx, Demo: s.cfg.Demo,
			srv: s, sess: sess, ip: ip, server: sess.server}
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
		msg := redactTokens(err.Error())
		log.Printf("api error: %s", msg)
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": Friendly(msg)})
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

// secureRequest reports whether the browser reached OpenHex over HTTPS
// (directly, or through a trusted proxy that says so).
func (s *Server) secureRequest(r *http.Request) bool {
	if r.TLS != nil || s.cfg.SecureCookies {
		return true
	}
	return s.fromTrustedProxy(r) && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func (s *Server) cookieNameFor(r *http.Request) string {
	if s.secureRequest(r) {
		return secureCookieName
	}
	return cookieName
}

// sessionFor finds the request's session. It also reports whether the
// session still waits for a two-step code (read under the session's lock).
func (s *Server) sessionFor(r *http.Request) (*session, string, bool) {
	ck, err := r.Cookie(s.cookieNameFor(r))
	if err != nil || ck.Value == "" {
		return nil, "", false
	}
	s.mu.Lock()
	sess := s.sessions[ck.Value]
	s.mu.Unlock()
	if sess == nil {
		return nil, "", false
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if s.expiredLocked(sess, time.Now()) {
		go s.drop(ck.Value)
		return nil, "", false
	}
	sess.lastSeen = time.Now()
	return sess, ck.Value, sess.pendingOTP
}

// expiredLocked reports whether a session has run out: idle too long,
// signed in too long ago, or a two-step sign-in left unfinished.
func (s *Server) expiredLocked(sess *session, now time.Time) bool {
	if sess.pendingOTP {
		return now.Sub(sess.created) > pendingOTPTimeout
	}
	return now.Sub(sess.lastSeen) > s.cfg.IdleTimeout || now.Sub(sess.created) > s.cfg.MaxSessionAge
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

// endSessions drops every session the test picks.
func (s *Server) endSessions(pick func(*session) bool) int {
	s.mu.Lock()
	var gone []*session
	for t, sess := range s.sessions {
		if pick(sess) {
			gone = append(gone, sess)
			delete(s.sessions, t)
		}
	}
	s.mu.Unlock()
	for _, sess := range gone {
		_ = sess.client.Close()
	}
	return len(gone)
}

var (
	serversMu sync.Mutex
	servers   []*Server
)

func register(s *Server) {
	serversMu.Lock()
	servers = append(servers, s)
	serversMu.Unlock()
}

// EndSessionsFor signs a TrueNAS account out everywhere: every OpenHex
// session of that username, in every browser and on every box OpenHex
// manages, ends now (the browsers are asked to sign in again). Call it after
// the account's password changes or the account is locked or removed. To
// keep the browser making the request signed in, use Ctx.EndOtherSessions
// instead. It returns how many sessions ended.
func EndSessionsFor(username string) int {
	serversMu.Lock()
	all := append([]*Server{}, servers...)
	serversMu.Unlock()
	n := 0
	for _, s := range all {
		n += s.endSessions(func(sess *session) bool { return sess.user == username })
	}
	return n
}

func (s *Server) reap() {
	for range time.Tick(time.Minute) {
		now := time.Now()
		s.mu.Lock()
		var stale []string
		for t, sess := range s.sessions {
			sess.mu.Lock()
			if s.expiredLocked(sess, now) || sess.client.Closed() {
				stale = append(stale, t)
			}
			sess.mu.Unlock()
		}
		s.mu.Unlock()
		for _, t := range stale {
			s.drop(t)
		}
		s.ipLimit.prune()
		s.userLimit.prune()
		sharedLimiter.prune()
	}
}

func newToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Server) setCookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	secure := s.secureRequest(r)
	name := cookieName
	if secure {
		name = secureCookieName
	}
	http.SetCookie(w, &http.Cookie{Name: name, Value: token, Path: "/", HttpOnly: true,
		Secure: secure, SameSite: http.SameSiteStrictMode, MaxAge: maxAge})
}

// fromTrustedProxy reports whether the request came straight from one of
// the configured reverse proxies.
func (s *Server) fromTrustedProxy(r *http.Request) bool {
	if len(s.cfg.TrustedProxies) == 0 {
		return false
	}
	a, err := netip.ParseAddr(remoteHost(r.RemoteAddr))
	return err == nil && inPrefixes(a.Unmap(), s.cfg.TrustedProxies)
}

func remoteHost(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return host
}

func inPrefixes(a netip.Addr, list []netip.Prefix) bool {
	for _, p := range list {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// clientIP is the browser's address. Behind a trusted reverse proxy it is
// the last address in X-Forwarded-For that is not itself a trusted proxy.
func (s *Server) clientIP(r *http.Request) string {
	ip := remoteHost(r.RemoteAddr)
	if !s.fromTrustedProxy(r) {
		return ip
	}
	var hops []string
	for _, v := range r.Header.Values("X-Forwarded-For") {
		hops = append(hops, strings.Split(v, ",")...)
	}
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		a = a.Unmap()
		ip = a.String()
		if !inPrefixes(a, s.cfg.TrustedProxies) {
			break
		}
	}
	return ip
}

// loginTry is one reserved sign-in try, counted against both the client's
// address and the account.
type loginTry struct{ ip, user *Attempt }

func (t loginTry) Fail()    { t.ip.Fail(); t.user.Fail() }
func (t loginTry) Success() { t.ip.Success(); t.user.Success() }
func (t loginTry) Done()    { t.ip.Done(); t.user.Done() }

// beginLogin reserves a sign-in try before anything is sent to TrueNAS.
func (s *Server) beginLogin(ip, nas, user string) (loginTry, time.Duration) {
	a1, wait := s.ipLimit.Begin("ip|" + ip)
	if a1 == nil {
		return loginTry{}, wait
	}
	a2, wait := s.userLimit.Begin("user|" + nas + "/" + strings.ToLower(user))
	if a2 == nil {
		a1.Done()
		return loginTry{}, wait
	}
	return loginTry{ip: a1, user: a2}, 0
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-OpenHex") != "1" {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "Missing request header"})
		return
	}
	ip := s.clientIP(r)
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Server   string `json:"server"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil || in.Username == "" || in.Password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Enter your TrueNAS username and password."})
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	nas, ok := s.findNAS(in.Server)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Pick which NAS to sign in to."})
		return
	}
	if !s.allow.allowed(nas.Name, ip) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": notAllowedMsg, "reason": "not_allowed"})
		return
	}
	try, wait := s.beginLogin(ip, nas.Name, in.Username)
	if try.ip == nil {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": tooMany(wait)})
		return
	}
	defer try.Done()
	// Signing in again replaces this browser's earlier session.
	if ck, err := r.Cookie(s.cookieNameFor(r)); err == nil && ck.Value != "" {
		s.drop(ck.Value)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	client, err := truenas.Dial(ctx, nas.Options)
	if err != nil {
		log.Printf("login: %v", err)
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": "OpenHex could not reach your TrueNAS box. Check that it is on, and that the TrueNAS address OpenHex was started with (OPENHEX_TRUENAS_URL) is right."})
		return
	}
	res, err := client.Login(ctx, in.Username, in.Password)
	if err != nil && ctx.Err() != nil {
		// No answer is not a wrong password: right after a start TrueNAS can
		// need longer than this. Do not count it as a failed try.
		_ = client.Close()
		log.Printf("sign-in for %q from %s: %v", in.Username, ip, err)
		writeJSON(w, http.StatusGatewayTimeout, map[string]any{"error": "TrueNAS is still starting up or very busy. Wait a minute, then sign in again."})
		return
	}
	if err != nil {
		_ = client.Close()
		try.Fail()
		// TrueNAS's audit log sees OpenHex's address, not the browser's.
		log.Printf("sign-in failed for %q from %s", in.Username, ip)
		var te *truenas.Error
		msg := err.Error()
		if errors.As(err, &te) {
			msg = Friendly(te.Error())
		}
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": msg})
		return
	}
	now := time.Now()
	sess := &session{client: client, server: nas.Name, user: in.Username, created: now, lastSeen: now}
	if res == truenas.LoginOTPRequired {
		// The password was right, but the sign-in is not done: keep the
		// failure count until the code is right too.
		sess.pendingOTP = true
		s.limitPending(nas.Name, in.Username)
	} else {
		if !s.allow.check(ctx, nas.Name, client, ip) {
			_ = client.Close()
			writeJSON(w, http.StatusForbidden, map[string]any{"error": notAllowedMsg, "reason": "not_allowed"})
			return
		}
		try.Success()
	}
	token := newToken()
	s.mu.Lock()
	s.sessions[token] = sess
	s.mu.Unlock()
	s.setCookie(w, r, token, 0)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "otp_required": sess.pendingOTP, "user": in.Username})
}

// limitPending keeps at most maxPendingOTP-1 unfinished two-step sign-ins of
// one account, dropping the oldest, to make room for a new one.
func (s *Server) limitPending(nas, user string) {
	type pend struct {
		token   string
		created time.Time
	}
	var list []pend
	s.mu.Lock()
	for t, sess := range s.sessions {
		if sess.server != nas || sess.user != user {
			continue
		}
		sess.mu.Lock()
		if sess.pendingOTP {
			list = append(list, pend{t, sess.created})
		}
		sess.mu.Unlock()
	}
	s.mu.Unlock()
	for len(list) >= maxPendingOTP {
		oldest := 0
		for i, p := range list {
			if p.created.Before(list[oldest].created) {
				oldest = i
			}
		}
		s.drop(list[oldest].token)
		list = append(list[:oldest], list[oldest+1:]...)
	}
}

func (s *Server) loginOTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-OpenHex") != "1" {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "Missing request header"})
		return
	}
	sess, token, pending := s.sessionFor(r)
	if sess == nil || !pending {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Please sign in"})
		return
	}
	ip := s.clientIP(r)
	try, wait := s.beginLogin(ip, sess.server, sess.user)
	if try.ip == nil {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": tooMany(wait)})
		return
	}
	defer try.Done()
	var in struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&in)
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := sess.client.LoginOTP(ctx, strings.TrimSpace(in.Code)); err != nil {
		try.Fail()
		log.Printf("two-step code failed for %q from %s", sess.user, ip)
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "That code did not work. Try the newest one from your authenticator app."})
		return
	}
	if !s.allow.check(ctx, sess.server, sess.client, ip) {
		s.drop(token)
		writeJSON(w, http.StatusForbidden, map[string]any{"error": notAllowedMsg, "reason": "not_allowed"})
		return
	}
	try.Success()
	// A fresh token for the finished sign-in.
	fresh := newToken()
	s.mu.Lock()
	delete(s.sessions, token)
	s.sessions[fresh] = sess
	s.mu.Unlock()
	sess.mu.Lock()
	sess.pendingOTP = false
	sess.created = time.Now()
	sess.lastSeen = sess.created
	sess.mu.Unlock()
	s.setCookie(w, r, fresh, 0)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "user": sess.user})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	// Like every other change, signing out needs the header a plain form or
	// link on another site cannot send.
	if r.Header.Get("X-OpenHex") != "1" {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "Missing request header"})
		return
	}
	if ck, err := r.Cookie(s.cookieNameFor(r)); err == nil {
		s.drop(ck.Value)
	}
	s.setCookie(w, r, "", -1)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) meta(w http.ResponseWriter, r *http.Request) {
	sess, _, pending := s.sessionFor(r)
	user, server := "", ""
	if sess != nil && !pending && !sess.client.Closed() {
		user, server = sess.user, sess.server
	}
	names := []string{}
	if len(s.cfg.Servers) > 1 {
		for _, n := range s.cfg.Servers {
			names = append(names, n.Name)
		}
	}
	out := map[string]any{"demo": s.cfg.Demo, "version": s.cfg.Version, "user": user,
		"servers": names, "server": server, "https": s.secureRequest(r)}
	if s.cfg.TLS != nil {
		out["tls"] = s.cfg.TLS
	}
	writeJSON(w, http.StatusOK, out)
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

// redactTokens hides one-time download tokens (auth_token=...) in a message
// that may be logged or shown.
func redactTokens(msg string) string {
	const key = "auth_token="
	for i := 0; ; {
		j := strings.Index(msg[i:], key)
		if j < 0 {
			return msg
		}
		start := i + j + len(key)
		end := start
		for end < len(msg) && !strings.ContainsRune("&\" '\n", rune(msg[end])) {
			end++
		}
		msg = msg[:start] + "REDACTED" + msg[end:]
		i = start + len("REDACTED")
	}
}
