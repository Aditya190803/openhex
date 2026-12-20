package apps

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Aditya190803/openhex/internal/web"
)

// GET /api/apps/icon/{name} answers with an app's picture:
//
//  1. the logo OpenHex bundles for that catalog app (static/img/apps), else
//  2. the picture the TrueNAS catalog names for it (icon_url), fetched once
//     from TrueNAS's own media host and kept in a cache folder on this
//     machine, else
//  3. 404, and the page shows the app's first letter.
//
// The demo never fetches anything. Only https addresses on the catalog's
// media host are fetched, with a size cap, a short timeout and a check that
// the reply is a picture; a fetched SVG is served with a policy that lets it
// draw and do nothing else.

var iconName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// Picture types OpenHex accepts and serves, with the file extension each is kept under.
var iconTypes = map[string]string{
	"image/png":     ".png",
	"image/svg+xml": ".svg",
	"image/webp":    ".webp",
	"image/jpeg":    ".jpg",
}

// iconExts lists the extensions in the order a cached or bundled picture is looked for.
var iconExts = []string{".svg", ".webp", ".png", ".jpg"}

// svgPolicy lets an SVG draw (with its own styles) and nothing else: no
// scripts, no loads, no links, even when opened on its own.
const svgPolicy = "default-src 'none'; style-src 'unsafe-inline'; sandbox"

// iconFetcher fetches catalog pictures and keeps them on disk.
type iconFetcher struct {
	host   string // the only host (and port, if any) pictures are fetched from
	client *http.Client
	max    int64         // bytes
	dir    func() string // the cache folder ("" when there is none)
	// bundled is OpenHex's own files; a logo there wins over the network.
	bundled fs.FS
	// lookup gives the catalog's icon_url for an app ("" when it has none).
	lookup func(c *web.Ctx, name string) (string, error)

	mu     sync.Mutex
	misses map[string]time.Time // name -> when it last had no picture
	locks  map[string]*sync.Mutex
}

const (
	iconMaxBytes = 512 << 10
	iconTimeout  = 8 * time.Second
	iconMissFor  = 30 * time.Minute
	iconMaxAge   = 24 * time.Hour
)

var icons = newIconFetcher("media.sys.truenas.net", nil)

func newIconFetcher(host string, transport http.RoundTripper) *iconFetcher {
	f := &iconFetcher{host: host, max: iconMaxBytes, dir: iconCacheDir, bundled: web.Static(), lookup: catalogIconURL,
		misses: map[string]time.Time{}, locks: map[string]*sync.Mutex{}}
	f.client = &http.Client{
		Timeout:   iconTimeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 || !f.allowed(req.URL) {
				return errors.New("the picture moved somewhere OpenHex does not fetch from")
			}
			return nil
		},
	}
	return f
}

// iconCacheDir is the folder fetched pictures are kept in: the system's
// cache folder for this user (for example ~/.cache/openhex/app-icons).
func iconCacheDir() string {
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		return ""
	}
	return filepath.Join(base, "openhex", "app-icons")
}

// catalogIconURL asks TrueNAS for an app's icon_url, preferring the stable train.
func catalogIconURL(c *web.Ctx, name string) (string, error) {
	var rows []struct {
		Train   string `json:"train"`
		IconURL string `json:"icon_url"`
	}
	err := c.Call("app.available", &rows, []any{[]any{"name", "=", name}},
		map[string]any{"select": []any{"name", "train", "icon_url"}})
	if err != nil {
		return "", err
	}
	sort.SliceStable(rows, func(i, j int) bool { return trainOrder(rows[i].Train) < trainOrder(rows[j].Train) })
	for _, r := range rows {
		if r.IconURL != "" {
			return r.IconURL, nil
		}
	}
	return "", nil
}

func (f *iconFetcher) allowed(u *url.URL) bool {
	return u != nil && u.Scheme == "https" && strings.EqualFold(u.Host, f.host) && u.User == nil
}

func appIconRoute(c *web.Ctx) (any, error) {
	icons.serve(c)
	return web.Written, nil
}

func (f *iconFetcher) serve(c *web.Ctx) {
	name := c.Path("name")
	if !iconName.MatchString(name) {
		noIcon(c.W)
		return
	}
	// 1. bundled
	for _, ext := range []string{".svg", ".webp", ".png"} {
		if data, err := fs.ReadFile(f.bundled, "img/apps/"+name+ext); err == nil {
			writeIcon(c.W, typeOfExt(ext), data)
			return
		}
	}
	if c.Demo {
		noIcon(c.W)
		return
	}
	// 2. cached or fetched
	data, ctype := f.get(c, name)
	if data == nil {
		noIcon(c.W)
		return
	}
	writeIcon(c.W, ctype, data)
}

// get returns an app's picture from the cache folder, or fetches and keeps it.
func (f *iconFetcher) get(c *web.Ctx, name string) ([]byte, string) {
	l := f.lock(name)
	l.Lock()
	defer l.Unlock()
	dir := f.dir()
	if dir != "" {
		for _, ext := range iconExts {
			if data, err := os.ReadFile(filepath.Join(dir, name+ext)); err == nil {
				return data, typeOfExt(ext)
			}
		}
	}
	f.mu.Lock()
	missed, ok := f.misses[name]
	f.mu.Unlock()
	if ok && time.Since(missed) < iconMissFor {
		return nil, ""
	}
	miss := func(why error) ([]byte, string) {
		if why != nil {
			log.Printf("app picture for %s: %v", name, why)
		}
		f.mu.Lock()
		f.misses[name] = time.Now()
		f.mu.Unlock()
		return nil, ""
	}
	raw, err := f.lookup(c, name)
	if err != nil {
		return miss(err)
	}
	if raw == "" {
		return miss(nil)
	}
	data, ctype, err := f.fetch(c.Context, raw)
	if err != nil {
		return miss(err)
	}
	if dir != "" {
		if err := keepFile(dir, name+iconTypes[ctype], data); err != nil {
			log.Printf("app picture for %s: could not keep it: %v", name, err)
		}
	}
	return data, ctype
}

func (f *iconFetcher) lock(name string) *sync.Mutex {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.locks[name]
	if !ok {
		l = &sync.Mutex{}
		f.locks[name] = l
	}
	return l
}

// fetch downloads one picture, checking where it comes from, its size and its type.
func (f *iconFetcher) fetch(ctx context.Context, raw string) ([]byte, string, error) {
	u, err := url.Parse(raw)
	if err != nil || !f.allowed(u) {
		return nil, "", fmt.Errorf("not fetching %q: only https://%s is allowed", raw, f.host)
	}
	ctx, cancel := context.WithTimeout(ctx, iconTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Accept", "image/svg+xml, image/webp, image/png, image/jpeg")
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("%s answered %s", f.host, resp.Status)
	}
	if resp.ContentLength > f.max {
		return nil, "", fmt.Errorf("picture too big (%d bytes)", resp.ContentLength)
	}
	ctype, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if _, ok := iconTypes[ctype]; !ok {
		return nil, "", fmt.Errorf("not a picture (%q)", resp.Header.Get("Content-Type"))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, f.max+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > f.max {
		return nil, "", fmt.Errorf("picture too big (over %d bytes)", f.max)
	}
	if !looksLike(ctype, data) {
		return nil, "", fmt.Errorf("the reply is not the %s it says it is", ctype)
	}
	return data, ctype, nil
}

// looksLike checks a picture's first bytes against its stated type.
func looksLike(ctype string, data []byte) bool {
	if ctype == "image/svg+xml" {
		head := data
		if len(head) > 4096 {
			head = head[:4096]
		}
		return bytes.Contains(bytes.ToLower(head), []byte("<svg"))
	}
	return http.DetectContentType(data) == ctype
}

func typeOfExt(ext string) string {
	for t, e := range iconTypes {
		if e == ext {
			return t
		}
	}
	return "application/octet-stream"
}

// keepFile writes a file in one step, so a half-written picture is never served.
func keepFile(dir, name string, data []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

func writeIcon(w http.ResponseWriter, ctype string, data []byte) {
	h := w.Header()
	if i := strings.IndexByte(ctype, ';'); i > 0 {
		ctype = ctype[:i]
	}
	h.Set("Content-Type", ctype)
	h.Set("Content-Length", fmt.Sprint(len(data)))
	h.Set("Cache-Control", fmt.Sprintf("private, max-age=%d", int(iconMaxAge.Seconds())))
	h.Set("X-Content-Type-Options", "nosniff")
	if ctype == "image/svg+xml" {
		h.Set("Content-Security-Policy", svgPolicy)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func noIcon(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "private, max-age=600")
	w.WriteHeader(http.StatusNotFound)
	_, _ = io.WriteString(w, "This app has no picture.\n")
}
