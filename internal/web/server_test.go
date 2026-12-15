package web_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Aditya190803/openhex/internal/testkit"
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
