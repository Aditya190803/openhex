package truenas_test

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/truenas"
)

// pathLog records which API paths were asked for, optionally answering 404
// for the pinned version like a TrueNAS 25.04 box.
type pathLog struct {
	next    http.Handler
	missing bool
	mu      sync.Mutex
	paths   []string
}

func (p *pathLog) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	p.paths = append(p.paths, r.URL.Path)
	p.mu.Unlock()
	if p.missing && r.URL.Path != "/api/current" {
		http.NotFound(w, r)
		return
	}
	p.next.ServeHTTP(w, r)
}

func dialAndLogin(t *testing.T, url string) {
	t.Helper()
	ctx := context.Background()
	c, err := truenas.Dial(ctx, truenas.Options{URL: url})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Login(ctx, "truenas_admin", "demo"); err != nil {
		t.Fatal(err)
	}
}

func TestPinnedAPIVersion(t *testing.T) {
	pl := &pathLog{next: fake.New()}
	ts := httptest.NewServer(pl)
	defer ts.Close()
	url := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/current"
	dialAndLogin(t, url)
	if len(pl.paths) != 1 || pl.paths[0] != "/api/"+truenas.PinnedAPIVersion {
		t.Fatalf("paths: %v", pl.paths)
	}
}

func TestPinnedAPIVersionFallsBack(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	pl := &pathLog{next: fake.New(), missing: true}
	ts := httptest.NewServer(pl)
	defer ts.Close()
	url := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/current"
	dialAndLogin(t, url)
	dialAndLogin(t, url) // remembered: no second try of the missing path
	want := []string{"/api/" + truenas.PinnedAPIVersion, "/api/current", "/api/current"}
	if strings.Join(pl.paths, " ") != strings.Join(want, " ") {
		t.Fatalf("paths: %v", pl.paths)
	}
	if !strings.Contains(buf.String(), "using /api/current") {
		t.Fatalf("no log line: %q", buf.String())
	}
	// An explicit address is used as given.
	pl.paths, pl.missing = nil, false
	dialAndLogin(t, strings.Replace(url, "/api/current", "/api/v25.04.2", 1))
	if pl.paths[0] != "/api/v25.04.2" {
		t.Fatalf("explicit path: %v", pl.paths)
	}
}

func TestFetchErrorHidesToken(t *testing.T) {
	ts := httptest.NewServer(fake.New())
	url := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/current"
	c, err := truenas.Dial(context.Background(), truenas.Options{URL: url})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ts.Close() // the download now fails at the network level
	_, err = c.Fetch(context.Background(), "/_download/7?auth_token=s3cret-token")
	if err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("error: %v", err)
	}
}
