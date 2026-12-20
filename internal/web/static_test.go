package web_test

import (
	"strings"
	"testing"

	"github.com/Aditya190803/openhex/internal/testkit"
)

// The pieces a phone needs to add OpenHex to its home screen.
func TestHomeScreenFiles(t *testing.T) {
	app := testkit.Start(t)
	for path, want := range map[string]string{
		"/img/manifest.webmanifest": "application/manifest+json",
		"/img/icon-192.png":         "image/png",
		"/img/icon-512.png":         "image/png",
		"/img/apple-touch-icon.png": "image/png",
		"/favicon.ico":              "image/",
		"/apple-touch-icon.png":     "image/png",
	} {
		resp, err := app.Client.Get(app.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), want) {
			t.Errorf("%s: %d %s", path, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
	}
}
