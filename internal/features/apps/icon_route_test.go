package apps_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Aditya190803/openhex/internal/testkit"
)

func TestIconRoute(t *testing.T) {
	app := testkit.Start(t)
	fetch := func(c *http.Client, name string) (*http.Response, []byte) {
		t.Helper()
		resp, err := c.Get(app.URL + "/api/apps/icon/" + name)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp, body
	}
	resp, body := fetch(app.Client, "jellyfin")
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/svg+xml" || !strings.Contains(string(body), "<svg") {
		t.Fatalf("jellyfin: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if strings.Contains(string(body), `{"ok":true}`) {
		t.Fatal("the JSON reply was added to the picture")
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("policy: %q", resp.Header.Get("Content-Security-Policy"))
	}
	// The stand-in catalog has no icon_url, so an app without a bundled logo has no picture.
	if resp, _ := fetch(app.Client, "ablago"); resp.StatusCode != 404 {
		t.Fatalf("ablago: %d, want 404", resp.StatusCode)
	}
	// Signed out: no pictures.
	if resp, _ := fetch(&http.Client{}, "jellyfin"); resp.StatusCode != 401 {
		t.Fatalf("signed out: %d, want 401", resp.StatusCode)
	}
}
