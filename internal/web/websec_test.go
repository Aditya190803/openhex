package web

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/truenas"
)

func TestLimiterReservesBeforeTheSlowCheck(t *testing.T) {
	l := NewLimiter()
	// 20 tries at once, all of them wrong: only the free ones get through.
	var got atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			a, _ := l.Begin("ip|1.2.3.4")
			if a == nil {
				return
			}
			got.Add(1)
			time.Sleep(20 * time.Millisecond) // the TrueNAS call
			a.Fail()
		}()
	}
	close(start)
	wg.Wait()
	if n := got.Load(); n != int32(l.Free) {
		t.Fatalf("%d tries got through at once, want %d", n, l.Free)
	}
}

func TestLimiterGrowingWait(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := NewLimiter()
	l.now = func() time.Time { return now }
	fail := func() {
		t.Helper()
		a, w := l.Begin("k")
		if a == nil {
			t.Fatalf("refused, wait %v", w)
		}
		a.Fail()
	}
	for i := 0; i < l.Free; i++ {
		fail()
	}
	waits := []time.Duration{}
	for i := 0; i < 4; i++ {
		_, w := l.Begin("k")
		if w <= 0 {
			t.Fatal("no wait after the free tries")
		}
		waits = append(waits, w)
		now = now.Add(w)
		fail()
	}
	for i := 1; i < len(waits); i++ {
		if waits[i] != 2*waits[i-1] {
			t.Fatalf("waits should double: %v", waits)
		}
	}
	// Success clears the count; Done leaves it as it was.
	now = now.Add(time.Hour)
	a, _ := l.Begin("k")
	a.Success()
	a.Fail() // a second finish does nothing
	if _, w := l.Begin("k"); w != 0 {
		t.Fatalf("wait after success: %v", w)
	}
}

func TestLimiterDoneIsNeutral(t *testing.T) {
	l := NewLimiter()
	for i := 0; i < l.Free-1; i++ {
		a, _ := l.Begin("k")
		a.Fail()
	}
	for i := 0; i < 10; i++ {
		a, w := l.Begin("k")
		if a == nil {
			t.Fatalf("Done counted as a failure (wait %v)", w)
		}
		a.Done()
	}
	a, _ := l.Begin("k")
	a.Fail()
	if a, _ := l.Begin("k"); a != nil {
		t.Fatal("the last free failure did not count")
	}
}

func TestAllowlistParsing(t *testing.T) {
	var a allowlists
	if !a.allowed("", "10.9.8.7") {
		t.Fatal("no list must allow everyone")
	}
	a.set("", []string{"192.168.1.0/24", "10.0.0.5", "fd00::/8", "::ffff:172.16.0.0/108"})
	for ip, want := range map[string]bool{
		"192.168.1.77": true, "192.168.2.1": false, "10.0.0.5": true, "10.0.0.6": false,
		"fd12::1": true, "2001:db8::1": false, "::ffff:192.168.1.3": true, "172.16.4.4": true,
		"127.0.0.1": false, "not-an-ip": false,
	} {
		if got := a.allowed("", ip); got != want {
			t.Errorf("%s: got %v, want %v", ip, got, want)
		}
	}
	a.set("", nil)
	if !a.allowed("", "8.8.8.8") {
		t.Fatal("an emptied list must allow everyone again")
	}
}

// testServer runs a stand-in TrueNAS and OpenHex (plain HTTP).
func testServer(t *testing.T, cfg Config) (*Server, *fake.Server, string) {
	t.Helper()
	fs := fake.New()
	tn := httptest.NewServer(fs)
	t.Cleanup(tn.Close)
	cfg.TrueNAS = truenas.Options{URL: "ws" + strings.TrimPrefix(tn.URL, "http") + "/api/current"}
	s := New(cfg)
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return s, fs, srv.URL
}

func do(t *testing.T, c *http.Client, method, url string, body any) (int, map[string]any) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, url, r)
	req.Header.Set("X-OpenHex", "1")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func newClient() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, Timeout: 20 * time.Second}
}

var demoLogin = map[string]string{"username": "truenas_admin", "password": "demo"}

func TestAllowlistIsEnforced(t *testing.T) {
	// The box's list does not include 127.0.0.1, where the test browser is.
	s, _, url := testServer(t, Config{Allowlist: []string{"192.168.1.0/24"}})
	c := newClient()
	if code, out := do(t, c, "POST", url+"/api/login", demoLogin); code != 403 || out["reason"] != "not_allowed" {
		t.Fatalf("login from outside the list: %d %v", code, out)
	}
	// A sign-in reads the list again from TrueNAS (the stand-in has none),
	// so an emptied list lets people in again.
	s.allow.set("", nil)
	if code, _ := do(t, c, "POST", url+"/api/login", demoLogin); code != 200 {
		t.Fatalf("login: %d", code)
	}
	if code, _ := do(t, c, "GET", url+"/api/me", nil); code != 200 {
		t.Fatalf("me: %d", code)
	}
	// Signed-in browsers are checked on every request too.
	s.allow.set("", []string{"10.0.0.0/8"})
	if code, _ := do(t, c, "GET", url+"/api/me", nil); code != 403 {
		t.Fatalf("API from outside the list: %d", code)
	}
}

func TestLoginRateLimitAndOTPCounter(t *testing.T) {
	_, fs, url := testServer(t, Config{})
	fs.Mu.Lock()
	fs.OTP["truenas_admin"] = "123456"
	fs.Mu.Unlock()
	c := newClient()
	// Right password, then wrong codes: a right password again must not
	// clear the count.
	for i := 0; i < 5; i++ {
		if i%2 == 0 {
			if code, out := do(t, c, "POST", url+"/api/login", demoLogin); code != 200 || out["otp_required"] != true {
				t.Fatalf("password step %d: %d %v", i, code, out)
			}
		}
		if code, _ := do(t, c, "POST", url+"/api/login/otp", map[string]string{"code": "000000"}); code != 401 {
			t.Fatalf("wrong code %d: %d", i, code)
		}
	}
	if code, _ := do(t, c, "POST", url+"/api/login", demoLogin); code != 429 {
		t.Fatalf("sign-in after 5 wrong codes: %d, want 429", code)
	}
	if code, _ := do(t, c, "POST", url+"/api/login/otp", map[string]string{"code": "123456"}); code != 429 && code != 401 {
		t.Fatalf("code after 5 wrong codes: %d", code)
	}
}

func TestOTPRotatesTokenAndPendingLimit(t *testing.T) {
	s, fs, url := testServer(t, Config{})
	fs.Mu.Lock()
	fs.OTP["truenas_admin"] = "123456"
	fs.Mu.Unlock()
	// Several browsers start a two-step sign-in; only the newest few stay.
	for i := 0; i < maxPendingOTP+2; i++ {
		do(t, newClient(), "POST", url+"/api/login", demoLogin)
	}
	s.mu.Lock()
	n := len(s.sessions)
	s.mu.Unlock()
	if n != maxPendingOTP {
		t.Fatalf("%d half-finished sign-ins kept, want %d", n, maxPendingOTP)
	}
	c := newClient()
	do(t, c, "POST", url+"/api/login", demoLogin)
	before := cookieValue(c, url)
	if code, _ := do(t, c, "POST", url+"/api/login/otp", map[string]string{"code": "123456"}); code != 200 {
		t.Fatalf("otp: %d", code)
	}
	if after := cookieValue(c, url); after == before || after == "" {
		t.Fatal("the session token must change after the code step")
	}
	if code, _ := do(t, c, "GET", url+"/api/me", nil); code != 200 {
		t.Fatalf("me: %d", code)
	}
}

func cookieValue(c *http.Client, raw string) string {
	req, _ := http.NewRequest("GET", raw, nil)
	for _, ck := range c.Jar.Cookies(req.URL) {
		if strings.HasSuffix(ck.Name, cookieName) {
			return ck.Value
		}
	}
	return ""
}

func TestSessionLifetimeAndEndSessions(t *testing.T) {
	s, _, url := testServer(t, Config{MaxSessionAge: time.Hour})
	a, b := newClient(), newClient()
	for _, c := range []*http.Client{a, b} {
		if code, _ := do(t, c, "POST", url+"/api/login", demoLogin); code != 200 {
			t.Fatal("login")
		}
	}
	// Signed in too long ago: out, however active.
	s.mu.Lock()
	for _, sess := range s.sessions {
		sess.mu.Lock()
		if sess.client != nil {
			sess.created = sess.created.Add(-2 * time.Hour)
		}
		sess.mu.Unlock()
		break
	}
	s.mu.Unlock()
	codes := []int{}
	for _, c := range []*http.Client{a, b} {
		code, _ := do(t, c, "GET", url+"/api/me", nil)
		codes = append(codes, code)
	}
	if (codes[0] == 401) == (codes[1] == 401) {
		t.Fatalf("exactly one session should have run out: %v", codes)
	}
	// Signing in again on both, then ending the account everywhere.
	for _, c := range []*http.Client{a, b} {
		do(t, c, "POST", url+"/api/login", demoLogin)
	}
	if n := EndSessionsFor("truenas_admin"); n < 2 {
		t.Fatalf("ended %d sessions", n)
	}
	for _, c := range []*http.Client{a, b} {
		if code, _ := do(t, c, "GET", url+"/api/me", nil); code != 401 {
			t.Fatalf("after EndSessionsFor: %d", code)
		}
	}
}

func TestEndOtherSessionsKeepsThisOne(t *testing.T) {
	routesMu.Lock()
	routes = append(routes, route{pattern: "POST /api/test/end-others", h: func(c *Ctx) (any, error) {
		c.EndOtherSessions()
		return nil, nil
	}})
	routesMu.Unlock()
	_, _, url := testServer(t, Config{})
	a, b := newClient(), newClient()
	do(t, a, "POST", url+"/api/login", demoLogin)
	do(t, b, "POST", url+"/api/login", demoLogin)
	if code, _ := do(t, a, "POST", url+"/api/test/end-others", nil); code != 200 {
		t.Fatalf("end others: %d", code)
	}
	if code, _ := do(t, a, "GET", url+"/api/me", nil); code != 200 {
		t.Fatalf("this browser: %d", code)
	}
	if code, _ := do(t, b, "GET", url+"/api/me", nil); code != 401 {
		t.Fatalf("other browser: %d", code)
	}
}

func TestRateLimitHelper(t *testing.T) {
	routesMu.Lock()
	routes = append(routes, route{pattern: "POST /api/test/guess", h: func(c *Ctx) (any, error) {
		a, err := RateLimit(c, "test-guess")
		if err != nil {
			return nil, err
		}
		defer a.Done()
		a.Fail()
		return nil, Fail(400, "wrong")
	}})
	routesMu.Unlock()
	_, _, url := testServer(t, Config{})
	c := newClient()
	do(t, c, "POST", url+"/api/login", demoLogin)
	codes := []int{}
	for i := 0; i < 7; i++ {
		code, _ := do(t, c, "POST", url+"/api/test/guess", nil)
		codes = append(codes, code)
	}
	if codes[4] != 400 || codes[5] != 429 {
		t.Fatalf("codes: %v", codes)
	}
}

func TestClientIPBehindTrustedProxy(t *testing.T) {
	s := &Server{cfg: Config{TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.1/32")}}}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.1:5555"
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 192.168.1.20")
	r.Header.Set("X-Forwarded-Proto", "https")
	if ip := s.clientIP(r); ip != "192.168.1.20" {
		t.Fatalf("ip = %s", ip)
	}
	if !s.secureRequest(r) {
		t.Fatal("X-Forwarded-Proto from a trusted proxy should count")
	}
	r.RemoteAddr = "192.168.1.99:5555" // not the proxy: headers ignored
	if ip := s.clientIP(r); ip != "192.168.1.99" || s.secureRequest(r) {
		t.Fatalf("untrusted headers believed: %s", ip)
	}
}

func TestRedactTokens(t *testing.T) {
	in := `Get "https://nas/_download/12?auth_token=abc.DEF-123&x=1": dial tcp: refused`
	out := redactTokens(in)
	if strings.Contains(out, "abc.DEF-123") || !strings.Contains(out, "auth_token=REDACTED&x=1") {
		t.Fatal(out)
	}
}

func TestSelfSignedCertificate(t *testing.T) {
	dir := t.TempDir()
	c1, info, warn, err := SelfSignedCertificate(dir)
	if err != nil || warn != "" {
		t.Fatal(err, warn)
	}
	if !info.SelfSigned || len(info.Fingerprint) != 95 || c1.Leaf == nil {
		t.Fatalf("info: %+v", info)
	}
	if c1.Leaf.VerifyHostname("localhost") != nil || c1.Leaf.VerifyHostname("127.0.0.1") != nil {
		t.Fatalf("names: %v %v", c1.Leaf.DNSNames, c1.Leaf.IPAddresses)
	}
	// Kept: the second start serves the same certificate.
	_, info2, _, err := SelfSignedCertificate(dir)
	if err != nil || info2.Fingerprint != info.Fingerprint {
		t.Fatalf("certificate changed between starts: %v", err)
	}
	// In memory only when there is nowhere to keep it.
	if _, _, warn, err := SelfSignedCertificate(""); err != nil || warn == "" {
		t.Fatalf("no dir: %v %q", err, warn)
	}
}

func TestHTTPSAndRedirectOnOnePort(t *testing.T) {
	s, _, _ := testServer(t, Config{})
	cert, info, _, err := SelfSignedCertificate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.TLS = info
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tlsL, plainL := SplitListener(ln)
	conf := TLSConfig(cert)
	mainSrv := &http.Server{Handler: s, TLSConfig: conf}
	redir := &http.Server{Handler: RedirectToHTTPS("")}
	go mainSrv.Serve(tls.NewListener(tlsL, conf))
	go redir.Serve(plainL)
	t.Cleanup(func() { mainSrv.Close(); redir.Close() })
	addr := ln.Addr().String()

	// Plain HTTP on the same port: a redirect to https on that port.
	plain := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := plain.Get("http://" + addr + "/storage?x=1")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 301 || resp.Header.Get("Location") != "https://"+addr+"/storage?x=1" {
		t.Fatalf("redirect: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}

	// HTTPS with the certificate pinned the way a careful person would.
	pool := x509.NewCertPool()
	pool.AddCert(cert.Leaf)
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Jar: jar, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "localhost"}}}
	code, _ := do(t, hc, "POST", "https://"+addr+"/api/login", demoLogin)
	if code != 200 {
		t.Fatalf("login over https: %d", code)
	}
	req, _ := http.NewRequest("POST", "https://"+addr+"/api/login", strings.NewReader(`{"username":"truenas_admin","password":"demo"}`))
	req.Header.Set("X-OpenHex", "1")
	resp, err = hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	sc := resp.Header.Get("Set-Cookie")
	if !strings.HasPrefix(sc, secureCookieName+"=") || !strings.Contains(sc, "Secure") || !strings.Contains(sc, "HttpOnly") || !strings.Contains(sc, "SameSite=Strict") {
		t.Fatalf("cookie over https: %s", sc)
	}
	if code, out := do(t, hc, "GET", "https://"+addr+"/api/meta", nil); code != 200 || out["https"] != true || out["tls"] == nil {
		t.Fatalf("meta: %d %v", code, out)
	}
	if code, _ := do(t, hc, "GET", "https://"+addr+"/api/me", nil); code != 200 {
		t.Fatalf("me over https: %d", code)
	}
}

func TestRedirectToOtherPort(t *testing.T) {
	h := RedirectToHTTPS("8443")
	for host, want := range map[string]string{
		"nas.local":      "https://nas.local:8443/x",
		"nas.local:80":   "https://nas.local:8443/x",
		"[fd00::1]:80":   "https://[fd00::1]:8443/x",
		"192.168.1.5:80": "https://192.168.1.5:8443/x",
	} {
		r := httptest.NewRequest("GET", "http://"+host+"/x", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if got := w.Header().Get("Location"); got != want {
			t.Errorf("%s: %s, want %s", host, got, want)
		}
	}
	r := httptest.NewRequest("GET", "/x", nil)
	r.Host = "nas:80"
	w := httptest.NewRecorder()
	RedirectToHTTPS("443").ServeHTTP(w, r)
	if got := w.Header().Get("Location"); got != "https://nas/x" {
		t.Errorf("443: %s", got)
	}
}

// A browser polling while its two-step sign-in finishes (run with -race).
func TestOTPWhilePolling(t *testing.T) {
	_, fs, url := testServer(t, Config{})
	fs.Mu.Lock()
	fs.OTP["truenas_admin"] = "123456"
	fs.Mu.Unlock()
	c := newClient()
	do(t, c, "POST", url+"/api/login", demoLogin)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 20; i++ {
			do(t, c, "GET", url+"/api/meta", nil)
			do(t, c, "GET", url+"/api/me", nil)
		}
	}()
	do(t, c, "POST", url+"/api/login/otp", map[string]string{"code": "123456"})
	<-done
}

func TestNoDirectoryListings(t *testing.T) {
	_, _, url := testServer(t, Config{})
	c := &http.Client{}
	for _, p := range []string{"/img/apps/", "/img/apps", "/js/", "/css/", "/img/"} {
		resp, err := c.Get(url + p)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 404 || strings.Contains(string(body), "<a href") {
			t.Errorf("%s: %d %.80s", p, resp.StatusCode, body)
		}
	}
	if resp, err := c.Get(url + "/"); err != nil || resp.StatusCode != 200 {
		t.Fatalf("/: %v", err)
	}
}

func TestLogoutNeedsHeader(t *testing.T) {
	_, _, url := testServer(t, Config{})
	c := newClient()
	do(t, c, "POST", url+"/api/login", demoLogin)
	resp, err := c.Post(url+"/api/logout", "application/x-www-form-urlencoded", strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatalf("logout without header: %d", resp.StatusCode)
	}
	if code, _ := do(t, c, "GET", url+"/api/me", nil); code != 200 {
		t.Fatal("a form post must not sign the person out")
	}
	if code, _ := do(t, c, "POST", url+"/api/logout", nil); code != 200 {
		t.Fatal("logout")
	}
	if code, _ := do(t, c, "GET", url+"/api/me", nil); code != 401 {
		t.Fatal("still signed in")
	}
}

func TestPlainHTTPCookie(t *testing.T) {
	_, _, url := testServer(t, Config{})
	b, _ := json.Marshal(demoLogin)
	req, _ := http.NewRequest("POST", url+"/api/login", bytes.NewReader(b))
	req.Header.Set("X-OpenHex", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	sc := resp.Header.Get("Set-Cookie")
	if !strings.HasPrefix(sc, cookieName+"=") || strings.Contains(sc, "Secure") {
		t.Fatalf("plain-HTTP cookie: %s", sc)
	}
	// Behind an HTTPS proxy (--secure-cookies) it is the __Host- cookie.
	_, _, url2 := testServer(t, Config{SecureCookies: true})
	req, _ = http.NewRequest("POST", url2+"/api/login", bytes.NewReader(b))
	req.Header.Set("X-OpenHex", "1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if sc := resp.Header.Get("Set-Cookie"); !strings.HasPrefix(sc, secureCookieName+"=") || !strings.Contains(sc, "Secure") {
		t.Fatalf("secure cookie: %s", sc)
	}
}
