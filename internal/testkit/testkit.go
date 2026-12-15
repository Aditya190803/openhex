// Package testkit starts a stand-in TrueNAS plus the OpenHex web server in
// one process, for tests of feature packages.
//
//	app := testkit.Start(t)          // signed in as truenas_admin
//	var pools []any
//	app.Get("/api/storage/pools", &pools)
//	app.Post("/api/storage/pool", body, &out)
//	app.WaitJob(out)                 // when a handler returned web.Job
package testkit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

// App is a running OpenHex wired to a fake TrueNAS.
type App struct {
	T      testing.TB
	Fake   *fake.Server
	URL    string
	Client *http.Client
}

// Start runs everything and signs in as truenas_admin. Import the feature
// packages under test (blank import is enough) so their routes register.
func Start(t testing.TB) *App {
	t.Helper()
	fs := fake.New()
	fs.JobDelay = 0
	tn := httptest.NewServer(fs)
	t.Cleanup(tn.Close)
	ws := "ws" + strings.TrimPrefix(tn.URL, "http") + "/api/current"
	srv := httptest.NewServer(web.New(web.Config{TrueNAS: truenas.Options{URL: ws}, Version: "test"}))
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	a := &App{T: t, Fake: fs, URL: srv.URL, Client: &http.Client{Jar: jar, Timeout: 30 * time.Second}}
	if code := a.Do("POST", "/api/login", map[string]string{"username": "truenas_admin", "password": "demo"}, nil); code != 200 {
		t.Fatalf("login failed: %d", code)
	}
	return a
}

// Do sends a request and decodes the JSON reply into out (if not nil). It returns the status code.
func (a *App) Do(method, path string, body, out any) int {
	a.T.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, a.URL+path, r)
	req.Header.Set("X-OpenHex", "1")
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.Client.Do(req)
	if err != nil {
		a.T.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			a.T.Fatalf("%s %s: bad JSON %q: %v", method, path, data, err)
		}
	}
	return resp.StatusCode
}

// Get fails the test unless the GET returns 200.
func (a *App) Get(path string, out any) {
	a.T.Helper()
	a.must("GET", path, nil, out)
}

// Post fails the test unless the POST returns 200.
func (a *App) Post(path string, body, out any) {
	a.T.Helper()
	a.must("POST", path, body, out)
}

// Put fails the test unless the PUT returns 200.
func (a *App) Put(path string, body, out any) {
	a.T.Helper()
	a.must("PUT", path, body, out)
}

// Delete fails the test unless the DELETE returns 200.
func (a *App) Delete(path string, body, out any) {
	a.T.Helper()
	a.must("DELETE", path, body, out)
}

func (a *App) must(method, path string, body, out any) {
	a.T.Helper()
	var raw json.RawMessage
	code := a.Do(method, path, body, &raw)
	if code != 200 {
		a.T.Fatalf("%s %s: status %d: %s", method, path, code, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			a.T.Fatalf("%s %s: %v", method, path, err)
		}
	}
}

// WaitJob follows a job started by a handler (a reply like {"job": 12})
// until it finishes, and fails the test if it failed. It returns the job reply.
func (a *App) WaitJob(reply any) map[string]any {
	a.T.Helper()
	b, _ := json.Marshal(reply)
	var j struct {
		Job int64 `json:"job"`
	}
	_ = json.Unmarshal(b, &j)
	if j.Job == 0 {
		a.T.Fatalf("reply has no job id: %s", b)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var st map[string]any
		a.Get(fmt.Sprintf("/api/jobs/%d", j.Job), &st)
		if st["done"] == true {
			if st["state"] != "SUCCESS" {
				a.T.Fatalf("job %d failed: %v", j.Job, st["error"])
			}
			return st
		}
		time.Sleep(20 * time.Millisecond)
	}
	a.T.Fatalf("job %d did not finish", j.Job)
	return nil
}
