package web_test

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/testkit"
	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

func TestLoginAndSession(t *testing.T) {
	app := testkit.Start(t)
	var me map[string]any
	app.Get("/api/me", &me)
	if me["user"] != "truenas_admin" {
		t.Fatalf("me = %v", me)
	}
	// Mutating requests without the header are refused.
	req, _ := http.NewRequest("POST", app.URL+"/api/logout", strings.NewReader("{}"))
	resp, err := app.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	var out map[string]any
	if code := app.Do("POST", "/api/logout", nil, &out); code != 200 {
		t.Fatalf("logout: %d", code)
	}
	if code := app.Do("GET", "/api/me", nil, &out); code != 401 {
		t.Fatalf("after logout: %d", code)
	}
	if code := app.Do("POST", "/api/login", map[string]string{"username": "truenas_admin", "password": "nope"}, &out); code != 401 {
		t.Fatalf("bad password: %d %v", code, out)
	}
}

func TestOTPLogin(t *testing.T) {
	app := testkit.Start(t)
	app.Fake.Mu.Lock()
	app.Fake.OTP["truenas_admin"] = "123456"
	app.Fake.Mu.Unlock()
	var out map[string]any
	app.Do("POST", "/api/logout", nil, nil)
	app.Post("/api/login", map[string]string{"username": "truenas_admin", "password": "demo"}, &out)
	if out["otp_required"] != true {
		t.Fatalf("want otp_required, got %v", out)
	}
	if code := app.Do("GET", "/api/me", nil, nil); code != 401 {
		t.Fatalf("half-signed-in session must not reach the API, got %d", code)
	}
	if code := app.Do("POST", "/api/login/otp", map[string]string{"code": "000000"}, nil); code != 401 {
		t.Fatalf("wrong code accepted: %d", code)
	}
	app.Post("/api/login/otp", map[string]string{"code": "123456"}, nil)
	app.Get("/api/me", nil)
}

func TestStaticAndSPA(t *testing.T) {
	app := testkit.Start(t)
	for _, p := range []string{"/", "/storage/disks/sda", "/js/app.js", "/css/app.css"} {
		resp, err := app.Client.Get(app.URL + p)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("GET %s: %v %v", p, err, resp)
		}
		if resp.Header.Get("Content-Security-Policy") == "" {
			t.Fatalf("no CSP on %s", p)
		}
		resp.Body.Close()
	}
}

func TestSeveralNAS(t *testing.T) {
	var urls []string
	for _, host := range []string{"home", "office"} {
		fs := fake.New()
		fs.Hostname = host
		tn := httptest.NewServer(fs)
		t.Cleanup(tn.Close)
		urls = append(urls, "ws"+strings.TrimPrefix(tn.URL, "http")+"/api/current")
	}
	srv := httptest.NewServer(web.New(web.Config{Servers: []web.NAS{
		{Name: "Home", Options: truenas.Options{URL: urls[0]}},
		{Name: "Office", Options: truenas.Options{URL: urls[1]}},
	}}))
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	app := &testkit.App{T: t, URL: srv.URL, Client: &http.Client{Jar: jar}}

	var meta map[string]any
	app.Get("/api/meta", &meta)
	if s, _ := meta["servers"].([]any); len(s) != 2 {
		t.Fatalf("servers: %v", meta)
	}
	var out map[string]any
	if code := app.Do("POST", "/api/login", map[string]string{"username": "truenas_admin", "password": "demo", "server": "Nope"}, &out); code != 400 {
		t.Fatalf("unknown NAS: %d", code)
	}
	app.Post("/api/login", map[string]string{"username": "truenas_admin", "password": "demo", "server": "Office"}, nil)
	app.Get("/api/meta", &meta)
	if meta["server"] != "Office" || meta["user"] != "truenas_admin" {
		t.Fatalf("meta after sign-in: %v", meta)
	}
}
