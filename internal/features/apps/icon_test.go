package apps

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Aditya190803/openhex/internal/web"
)

// A tiny real PNG (1x1), so the sniffing check sees a PNG.
var onePNG = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\rIDATx\x9cc\xf8\x0f\x00\x00\x01\x01\x00\x05\x18\xd8N\x00\x00\x00\x00IEND\xaeB`\x82")

const oneSVG = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><rect width="1" height="1" fill="#0b6e6a"/></svg>`

// iconHost stands in for media.sys.truenas.net: each path is one reply.
type iconHost struct {
	srv   *httptest.Server
	hits  atomic.Int32
	reply map[string]func(w http.ResponseWriter)
}

func newIconHost(t *testing.T) *iconHost {
	h := &iconHost{reply: map[string]func(w http.ResponseWriter){}}
	h.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.hits.Add(1)
		if f, ok := h.reply[r.URL.Path]; ok {
			f(w)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *iconHost) url(p string) string { return h.srv.URL + p }

func serveBytes(ctype string, data []byte) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", ctype)
		_, _ = w.Write(data)
	}
}

// fetcherFor makes a fetcher that may only reach the stand-in host, keeps
// pictures in a test folder and finds icon URLs in urls.
func fetcherFor(t *testing.T, h *iconHost, urls map[string]string) (*iconFetcher, string) {
	u, _ := url.Parse(h.srv.URL)
	f := newIconFetcher(u.Host, h.srv.Client().Transport)
	dir := t.TempDir()
	f.dir = func() string { return dir }
	f.lookup = func(_ *web.Ctx, name string) (string, error) { return urls[name], nil }
	return f, dir
}

func get(f *iconFetcher, name string, demo bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "/api/apps/icon/"+name, nil)
	req.SetPathValue("name", name)
	rec := httptest.NewRecorder()
	f.serve(&web.Ctx{R: req, W: rec, Context: context.Background(), Demo: demo})
	return rec
}

func TestIconBundledLogo(t *testing.T) {
	h := newIconHost(t)
	f, _ := fetcherFor(t, h, nil)
	f.lookup = func(*web.Ctx, string) (string, error) {
		t.Fatal("a bundled logo must not ask the catalog")
		return "", nil
	}
	for _, demo := range []bool{false, true} {
		rec := get(f, "jellyfin", demo)
		if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/svg+xml" {
			t.Fatalf("jellyfin: %d %q", rec.Code, rec.Header().Get("Content-Type"))
		}
		if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "default-src 'none'") {
			t.Fatalf("an SVG needs its own policy, got %q", rec.Header().Get("Content-Security-Policy"))
		}
	}
	if rec := get(f, "minecraft", false); rec.Code != 200 || rec.Header().Get("Content-Type") != "image/webp" {
		t.Fatalf("minecraft: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if h.hits.Load() != 0 {
		t.Fatal("bundled logos must not touch the network")
	}
}

func TestIconFetchAndCacheHit(t *testing.T) {
	h := newIconHost(t)
	h.reply["/apps/foo/icons/icon.png"] = serveBytes("image/png", onePNG)
	f, dir := fetcherFor(t, h, map[string]string{"foo": h.url("/apps/foo/icons/icon.png")})

	rec := get(f, "foo", false)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || !bytes.Equal(rec.Body.Bytes(), onePNG) {
		t.Fatalf("first: %d %q %d bytes", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}
	if _, err := os.Stat(filepath.Join(dir, "foo.png")); err != nil {
		t.Fatalf("the picture was not kept: %v", err)
	}
	// Again, and from a fresh start (a restarted OpenHex): the kept file answers.
	f2, _ := fetcherFor(t, h, nil)
	f2.dir = f.dir
	f2.lookup = func(*web.Ctx, string) (string, error) {
		t.Fatal("a kept picture must not ask the catalog")
		return "", nil
	}
	for _, ff := range []*iconFetcher{f, f2} {
		if rec := get(ff, "foo", false); rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), onePNG) {
			t.Fatalf("cache hit: %d", rec.Code)
		}
	}
	if n := h.hits.Load(); n != 1 {
		t.Fatalf("the host was asked %d times, want 1", n)
	}
}

func TestIconSizeCap(t *testing.T) {
	h := newIconHost(t)
	big := append(append([]byte{}, onePNG...), bytes.Repeat([]byte{0}, iconMaxBytes)...)
	h.reply["/big.png"] = serveBytes("image/png", big)         // with a Content-Length
	h.reply["/big-stream.png"] = func(w http.ResponseWriter) { // without one
		w.Header().Set("Content-Type", "image/png")
		for i := 0; i < len(big); i += 32 << 10 {
			_, _ = w.Write(big[i:min(i+32<<10, len(big))])
			w.(http.Flusher).Flush()
		}
	}
	h.reply["/fits.png"] = serveBytes("image/png", big[:iconMaxBytes])
	f, dir := fetcherFor(t, h, map[string]string{"big": h.url("/big.png"), "stream": h.url("/big-stream.png"), "fits": h.url("/fits.png")})
	for _, n := range []string{"big", "stream"} {
		if rec := get(f, n, false); rec.Code != 404 {
			t.Fatalf("%s: %d, want 404 for a picture over the cap", n, rec.Code)
		}
		if _, err := os.Stat(filepath.Join(dir, n+".png")); err == nil {
			t.Fatalf("%s: an oversized picture was kept", n)
		}
	}
	if rec := get(f, "fits", false); rec.Code != 200 || rec.Body.Len() != iconMaxBytes {
		t.Fatalf("fits: %d, %d bytes", rec.Code, rec.Body.Len())
	}
}

func TestIconTypeCheck(t *testing.T) {
	h := newIconHost(t)
	h.reply["/page"] = serveBytes("text/html", []byte("<html><script>alert(1)</script></html>"))
	h.reply["/fake.png"] = serveBytes("image/png", []byte("<html>not a png</html>"))
	h.reply["/fake.svg"] = serveBytes("image/svg+xml", []byte("<html>not an svg</html>"))
	h.reply["/gif"] = serveBytes("image/gif", []byte("GIF89a....."))
	h.reply["/logo.svg"] = serveBytes("image/svg+xml; charset=utf-8", []byte(oneSVG))
	f, _ := fetcherFor(t, h, map[string]string{"page": h.url("/page"), "fakepng": h.url("/fake.png"),
		"fakesvg": h.url("/fake.svg"), "gif": h.url("/gif"), "svg": h.url("/logo.svg")})
	for _, n := range []string{"page", "fakepng", "fakesvg", "gif"} {
		if rec := get(f, n, false); rec.Code != 404 {
			t.Fatalf("%s: %d, want 404", n, rec.Code)
		}
	}
	rec := get(f, "svg", false)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("svg: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.HasPrefix(csp, "default-src 'none'; style-src 'unsafe-inline'") {
		t.Fatalf("svg policy: %q", csp)
	}
}

func TestIconOnlyMediaHost(t *testing.T) {
	h := newIconHost(t)
	h.reply["/x.png"] = serveBytes("image/png", onePNG)
	other := newIconHost(t)
	other.reply["/x.png"] = serveBytes("image/png", onePNG)
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("plain http must not be fetched")
	}))
	defer plain.Close()
	h.reply["/moved.png"] = func(w http.ResponseWriter) {
		w.Header().Set("Location", other.url("/x.png"))
		w.WriteHeader(http.StatusFound)
	}
	f, _ := fetcherFor(t, h, map[string]string{
		"other":  other.url("/x.png"),
		"plain":  plain.URL + "/x.png",
		"moved":  h.url("/moved.png"),
		"userpw": strings.Replace(h.url("/x.png"), "https://", "https://a:b@", 1),
	})
	for _, n := range []string{"other", "plain", "moved", "userpw"} {
		if rec := get(f, n, false); rec.Code != 404 {
			t.Fatalf("%s: %d, want 404", n, rec.Code)
		}
	}
	if other.hits.Load() != 0 {
		t.Fatal("another host was fetched from")
	}
	if !icons.allowed(mustURL("https://media.sys.truenas.net/apps/x/icons/icon.png")) ||
		icons.allowed(mustURL("http://media.sys.truenas.net/apps/x/icons/icon.png")) ||
		icons.allowed(mustURL("https://media.sys.truenas.net.evil.example/x.png")) {
		t.Fatal("the real fetcher's host check is wrong")
	}
}

func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}

func TestIconDemoNeverFetches(t *testing.T) {
	h := newIconHost(t)
	h.reply["/x.png"] = serveBytes("image/png", onePNG)
	f, _ := fetcherFor(t, h, nil)
	f.lookup = func(*web.Ctx, string) (string, error) {
		t.Fatal("the demo must not ask for an icon URL")
		return "", nil
	}
	if rec := get(f, "notbundled", true); rec.Code != 404 {
		t.Fatalf("demo: %d, want 404", rec.Code)
	}
	if h.hits.Load() != 0 {
		t.Fatal("the demo fetched a picture")
	}
}

func TestIconMissIsRemembered(t *testing.T) {
	h := newIconHost(t)
	f, _ := fetcherFor(t, h, map[string]string{"gone": h.url("/gone.png")})
	for i := 0; i < 3; i++ {
		if rec := get(f, "gone", false); rec.Code != 404 {
			t.Fatalf("gone: %d", rec.Code)
		}
	}
	if n := h.hits.Load(); n != 1 {
		t.Fatalf("a missing picture was asked for %d times, want 1", n)
	}
}

func TestIconBadNames(t *testing.T) {
	h := newIconHost(t)
	f, _ := fetcherFor(t, h, nil)
	f.lookup = func(*web.Ctx, string) (string, error) { t.Fatal("a bad name must not ask the catalog"); return "", nil }
	for _, n := range []string{"", "..", "../etc", "Jellyfin", "a/b", ".hidden", strings.Repeat("a", 70)} {
		if rec := get(f, n, false); rec.Code != 404 {
			t.Fatalf("%q: %d", n, rec.Code)
		}
	}
}
