package truenas_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/truenas"
)

func uploadSetup(t *testing.T) (*fake.Server, *httptest.Server, *truenas.Client) {
	t.Helper()
	fs := fake.New()
	fs.JobDelay = 0
	ts := httptest.NewServer(fs)
	t.Cleanup(ts.Close)
	ctx := context.Background()
	c, err := truenas.Dial(ctx, truenas.Options{URL: "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/current"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	if _, err := c.Login(ctx, "truenas_admin", "demo"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.RunJob(ctx, "pool.create", map[string]any{"name": "tank",
		"topology": map[string]any{"data": []any{map[string]any{"type": "MIRROR", "disks": []string{"sda", "sdb"}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := c.Call(ctx, "sharing.smb.query", nil); err != nil { // adds the demo folders
		t.Fatal(err)
	}
	return fs, ts, c
}

func TestPut(t *testing.T) {
	fs, _, c := uploadSetup(t)
	ctx := context.Background()
	body := bytes.Repeat([]byte("0123456789"), 100_000) // 1 MB
	id, err := c.Put(ctx, "/mnt/tank/Family/data.bin", truenas.PutOptions{}, bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	if j, err := c.WaitJob(ctx, id); err != nil || j.Method != "filesystem.put" {
		t.Fatalf("job: %v %+v", err, j)
	}
	var st struct {
		Type string `json:"type"`
		Size int64  `json:"size"`
	}
	if err := c.Call(ctx, "filesystem.stat", &st, "/mnt/tank/Family/data.bin"); err != nil || st.Type != "FILE" || st.Size != int64(len(body)) {
		t.Fatalf("stat: %v %+v", err, st)
	}
	fs.Mu.Lock()
	got, _ := fs.DemoFile("/mnt/tank/Family/data.bin")
	fs.Mu.Unlock()
	if !bytes.Equal(got, body) {
		t.Fatal("stored contents differ")
	}

	// Writing over a folder fails in the job.
	id, err = c.Put(ctx, "/mnt/tank/Family/Photos", truenas.PutOptions{}, strings.NewReader("x"), 1)
	if err == nil {
		_, err = c.WaitJob(ctx, id)
	}
	if err == nil {
		t.Fatal("putting over a folder should fail")
	}
	// Relative or unclean paths are refused before anything is sent.
	for _, bad := range []string{"tank/x", "/mnt/tank/../etc/x", "/mnt/tank/Family/"} {
		if _, err := c.Put(ctx, bad, truenas.PutOptions{}, strings.NewReader("x"), 1); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
	// A body shorter than promised is reported and stores nothing.
	_, err = c.Put(ctx, "/mnt/tank/Family/short.bin", truenas.PutOptions{}, strings.NewReader("abc"), 10)
	if !errors.Is(err, truenas.ErrShortUpload) {
		t.Fatalf("short body: %v", err)
	}
	if err := c.Call(ctx, "filesystem.stat", nil, "/mnt/tank/Family/short.bin"); err == nil {
		t.Fatal("a short upload must not leave a file")
	}
}

// The stand-in's /_upload wants a valid single-use token and filesystem.put.
func TestUploadEndpointChecks(t *testing.T) {
	_, ts, c := uploadSetup(t)
	ctx := context.Background()
	form := func(method string) (io.Reader, string) {
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		mw.WriteField("data", `{"method":"`+method+`","params":["/mnt/tank/Family/t.txt",{}]}`)
		w, _ := mw.CreateFormFile("file", "t.txt")
		w.Write([]byte("hi"))
		mw.Close()
		return &b, mw.FormDataContentType()
	}
	post := func(token, method string) int {
		body, ct := form(method)
		req, _ := http.NewRequest("POST", ts.URL+"/_upload/", body)
		req.Header.Set("Content-Type", ct)
		if token != "" {
			req.Header.Set("Authorization", "Token "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := post("", "filesystem.put"); code != 401 {
		t.Fatalf("no token: %d", code)
	}
	var tok string
	if err := c.Call(ctx, "auth.generate_token", &tok, 300, map[string]any{}, true, true); err != nil {
		t.Fatal(err)
	}
	if code := post(tok, "system.reboot"); code != 400 {
		t.Fatalf("other method: %d", code)
	}
	if code := post(tok, "filesystem.put"); code != 401 {
		t.Fatalf("a used token must not work again: %d", code)
	}
	c.Call(ctx, "auth.generate_token", &tok, 300, map[string]any{}, true, true)
	if code := post(tok, "filesystem.put"); code != 200 {
		t.Fatalf("good upload: %d", code)
	}
}
