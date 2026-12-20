package shares_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/Aditya190803/openhex/internal/features/shares"
	"github.com/Aditya190803/openhex/internal/testkit"
	"github.com/Aditya190803/openhex/internal/web"
)

// upload sends body as one file and returns the status and the reply.
func upload(t *testing.T, app *testkit.App, share, dir, name string, body []byte, replace bool) (int, map[string]any) {
	t.Helper()
	q := url.Values{"path": {dir}, "name": {name}}
	if replace {
		q.Set("replace", "1")
	}
	req, _ := http.NewRequest("POST", app.URL+"/api/shares/"+url.PathEscape(share)+"/files/upload?"+q.Encode(), bytes.NewReader(body))
	req.Header.Set("X-OpenHex", "1")
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := app.Client.Do(req)
	if err != nil {
		t.Fatalf("upload %s: %v", name, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func names(t *testing.T, app *testkit.App, dir string) map[string]shares.Entry {
	t.Helper()
	var l struct {
		Entries []shares.Entry `json:"entries"`
	}
	app.Get("/api/shares/Family/files?path="+url.QueryEscape(dir), &l)
	out := map[string]shares.Entry{}
	for _, e := range l.Entries {
		out[e.Name] = e
	}
	return out
}

func TestUpload(t *testing.T) {
	app := ready(t)
	getList(t, app)

	// End to end: OpenHex streams the file to the stand-in TrueNAS's /_upload.
	text := []byte("Hello from the upload test.\nSecond line <b>not html</b>\n")
	code, out := upload(t, app, "Family", "Documents", "hello.txt", text, false)
	if code != 200 || out["path"] != "Documents/hello.txt" || out["size"] != float64(len(text)) {
		t.Fatalf("upload: %d %v", code, out)
	}
	got := names(t, app, "Documents")
	if e, ok := got["hello.txt"]; !ok || e.Size != int64(len(text)) || !e.Text || e.Kind != "text" {
		t.Fatalf("uploaded file not listed right: %+v", got["hello.txt"])
	}
	var f map[string]any
	app.Get("/api/shares/Family/file?mode=text&path="+url.QueryEscape("Documents/hello.txt"), &f)
	if f["text"] != string(text) || f["truncated"] != false {
		t.Fatalf("text preview: %v", f)
	}
	app.Get("/api/shares/Family/file?mode=download&path="+url.QueryEscape("Documents/hello.txt"), &f)
	if f["data"] != "data:application/octet-stream;base64,"+base64.StdEncoding.EncodeToString(text) {
		t.Fatalf("download of the uploaded file: %v", f)
	}

	// A file that is already there is kept unless replace is asked for.
	code, out = upload(t, app, "Family", "Documents", "hello.txt", []byte("other"), false)
	if code != 409 || !strings.Contains(out["error"].(string), "already a file called hello.txt") {
		t.Fatalf("existing file: %d %v", code, out)
	}
	if code, out = upload(t, app, "Family", "Documents", "hello.txt", []byte("v2"), true); code != 200 {
		t.Fatalf("replace: %d %v", code, out)
	}
	if got := names(t, app, "Documents"); got["hello.txt"].Size != 2 {
		t.Fatalf("replaced file size: %+v", got["hello.txt"])
	}
	if code, out = upload(t, app, "Family", "", "Photos", []byte("x"), true); code != 409 || !strings.Contains(out["error"].(string), "folder called Photos") {
		t.Fatalf("a folder must not be replaced: %d %v", code, out)
	}
	// An empty file is fine.
	if code, out = upload(t, app, "Family", "", "empty.txt", nil, false); code != 200 {
		t.Fatalf("empty file: %d %v", code, out)
	}

	// Paths and names outside the shared folder are refused before anything is sent.
	var sent []string
	restore := shares.SetSendFile(func(c *web.Ctx, ctx context.Context, dest string, body io.Reader, size int64) error {
		sent = append(sent, dest)
		return nil
	})
	for _, bad := range []struct{ dir, name string }{
		{"..", "x.txt"}, {"../Media", "x.txt"}, {"Photos/../../Media", "x.txt"}, {"Link to system", "x.txt"}, {"a\\b", "x.txt"},
	} {
		if code, out = upload(t, app, "Family", bad.dir, bad.name, []byte("x"), false); code != 403 {
			t.Fatalf("folder %q: want 403, got %d %v", bad.dir, code, out)
		}
	}
	for _, bad := range []string{"", ".", "..", "../x.txt", "a/b.txt", "a\\b.txt", ".hidden", " space.txt", "tab\t.txt", strings.Repeat("a", 256)} {
		if code, out = upload(t, app, "Family", "", bad, []byte("x"), false); code != 400 {
			t.Fatalf("name %q: want 400, got %d %v", bad, code, out)
		}
	}
	if code, _ = upload(t, app, "Family", "notes.txt", "x.txt", []byte("x"), false); code != 400 {
		t.Fatalf("into a file: %d", code)
	}
	if code, _ = upload(t, app, "Family", "nothing-here", "x.txt", []byte("x"), false); code != 404 {
		t.Fatalf("into a missing folder: %d", code)
	}
	if code, _ = upload(t, app, "Nope", "", "x.txt", []byte("x"), false); code != 404 {
		t.Fatalf("unknown share: %d", code)
	}
	// Size limit and free space.
	undo := shares.SetUploadLimit(10)
	code, out = upload(t, app, "Family", "", "big.bin", make([]byte, 11), false)
	undo()
	if code != 413 || !strings.Contains(out["error"].(string), "too big") {
		t.Fatalf("size limit: %d %v", code, out)
	}
	app.Fake.Mu.Lock()
	family := app.Fake.FindDataset("tank/Family")
	family.Quota, family.Used = 1<<30, 1<<30-5
	app.Fake.Mu.Unlock()
	code, out = upload(t, app, "Family", "", "big.bin", make([]byte, 6), false)
	app.Fake.Mu.Lock()
	family.Quota = 0
	app.Fake.Mu.Unlock()
	if code != 507 || !strings.Contains(out["error"].(string), "not enough free space") {
		restore()
		t.Fatalf("free space: %d %v", code, out)
	}
	if len(sent) != 0 {
		t.Fatalf("refused uploads must not reach TrueNAS: %v", sent)
	}
	// A refusal from TrueNAS is passed on.
	restore()
	restore = shares.SetSendFile(func(c *web.Ctx, ctx context.Context, dest string, body io.Reader, size int64) error {
		return fmt.Errorf("[EINVAL] Unable to put contents at %q as the path exists on a locked dataset", dest)
	})
	code, out = upload(t, app, "Family", "", "x.txt", []byte("x"), false)
	restore()
	if code != 502 || !strings.Contains(out["error"].(string), "locked dataset") {
		t.Fatalf("TrueNAS error: %d %v", code, out)
	}
	if _, ok := names(t, app, "")["x.txt"]; ok {
		t.Fatal("a failed upload must not be listed")
	}
}

// A browser that stops sending halfway leaves no file behind.
func TestUploadCutOff(t *testing.T) {
	app := ready(t)
	getList(t, app)
	u, _ := url.Parse(app.URL)
	cookies := app.Client.Jar.Cookies(u)
	conn, err := net.Dial("tcp", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(conn, "POST /api/shares/Family/files/upload?path=&name=cut.bin HTTP/1.1\r\nHost: %s\r\nX-OpenHex: 1\r\nCookie: %s=%s\r\nContent-Type: application/octet-stream\r\nContent-Length: 100000\r\n\r\n",
		u.Host, cookies[0].Name, cookies[0].Value)
	conn.Write(bytes.Repeat([]byte("x"), 5000))
	conn.(*net.TCPConn).CloseWrite()
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err == nil {
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode == 200 {
			t.Fatalf("a cut-off upload must not succeed: %s", body)
		}
	}
	conn.Close()
	if _, ok := names(t, app, "")["cut.bin"]; ok {
		t.Fatal("a cut-off upload must not leave a file")
	}
}

func TestTextPreviewRules(t *testing.T) {
	app := ready(t)
	getList(t, app)
	if code, out := upload(t, app, "Family", "", "binary.txt", []byte{'a', 0, 'b'}, false); code != 200 {
		t.Fatalf("upload: %d %v", code, out)
	}
	errMsg(t, app, "GET", "/api/shares/Family/file?mode=text&path=binary.txt", nil, 415)
	errMsg(t, app, "GET", "/api/shares/Family/file?mode=text&path=beach.jpg", nil, 400)
	errMsg(t, app, "GET", "/api/shares/Family/file?mode=text&path=../Media/x.txt", nil, 403)
	big := bytes.Repeat([]byte("é"), 300_000) // 600 KB, more than is shown
	if code, out := upload(t, app, "Family", "", "long.txt", big, false); code != 200 {
		t.Fatalf("upload: %d %v", code, out)
	}
	var f map[string]any
	app.Get("/api/shares/Family/file?mode=text&path=long.txt", &f)
	if f["truncated"] != true || len(f["text"].(string)) != 512<<10 || f["size"] != float64(len(big)) {
		t.Fatalf("long text: truncated=%v len=%d size=%v", f["truncated"], len(f["text"].(string)), f["size"])
	}
	var l struct {
		Uploads bool  `json:"uploads"`
		Limit   int64 `json:"upload_limit"`
	}
	app.Get("/api/shares/Family/files", &l)
	if !l.Uploads || l.Limit != 10_000_000_000 {
		t.Fatalf("listing upload fields: %+v", l)
	}
}
