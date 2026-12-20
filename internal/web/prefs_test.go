package web_test

import (
	"testing"

	"github.com/Aditya190803/openhex/internal/testkit"
)

func TestPrefsKeptOnTheNAS(t *testing.T) {
	app := testkit.Start(t)
	var out struct {
		Prefs map[string]any `json:"prefs"`
	}
	app.Get("/api/prefs", &out)
	if len(out.Prefs) != 0 {
		t.Fatalf("fresh prefs: %v", out.Prefs)
	}
	app.Do("PUT", "/api/prefs", map[string]any{"key": "theme", "value": "dark"}, &out)
	app.Do("PUT", "/api/prefs", map[string]any{"key": "home.hidden", "value": []string{"alerts"}}, &out)
	if out.Prefs["theme"] != "dark" {
		t.Fatalf("after put: %v", out.Prefs)
	}
	// A new sign-in (another browser) sees the same prefs.
	app.Do("POST", "/api/logout", nil, nil)
	app.Post("/api/login", map[string]string{"username": "truenas_admin", "password": "demo"}, nil)
	out.Prefs = nil
	app.Get("/api/prefs", &out)
	if out.Prefs["theme"] != "dark" || len(out.Prefs["home.hidden"].([]any)) != 1 {
		t.Fatalf("prefs after a new sign-in: %v", out.Prefs)
	}
	out.Prefs = nil
	app.Do("PUT", "/api/prefs", map[string]any{"key": "theme", "value": nil}, &out)
	if _, ok := out.Prefs["theme"]; ok {
		t.Fatalf("null should remove: %v", out.Prefs)
	}
	if code := app.Do("PUT", "/api/prefs", map[string]any{"key": "Bad Key!", "value": 1}, nil); code != 400 {
		t.Fatalf("bad key: %d", code)
	}
}
