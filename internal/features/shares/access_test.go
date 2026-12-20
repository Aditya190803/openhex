package shares_test

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/features/shares"
	"github.com/Aditya190803/openhex/internal/testkit"
	"github.com/Aditya190803/openhex/internal/web"
)

type browserFlags struct {
	FullAdmin bool   `json:"full_admin"`
	Writable  bool   `json:"writable"`
	Reason    string `json:"readonly_reason"`
	Uploads   bool   `json:"uploads"`
	Previews  bool   `json:"previews"`
}

func TestWritesRefusedWhenReadOnly(t *testing.T) {
	app := ready(t)
	getList(t, app)
	mk := func(name string) map[string]any { return map[string]any{"path": "", "name": name} }
	var f browserFlags

	// Media's access list lets everyone only read it.
	app.Get("/api/shares/Media/files", &f)
	if f.Writable || f.Uploads || !strings.Contains(f.Reason, "only read") {
		t.Fatalf("Media flags: %+v", f)
	}
	if msg := errMsg(t, app, "POST", "/api/shares/Media/files/folder", mk("New"), 403); !strings.Contains(msg, "only read") {
		t.Errorf("folder in Media: %q", msg)
	}
	if code, out := upload(t, app, "Media", "", "a.txt", []byte("x"), false); code != 403 {
		t.Errorf("upload into Media: %d %v", code, out)
	}

	// A share marked read-only.
	app.Fake.Mu.Lock()
	app.Fake.SetShareReadonly("Family", true)
	app.Fake.Mu.Unlock()
	app.Get("/api/shares/Family/files", &f)
	if f.Writable || f.Uploads || !strings.Contains(f.Reason, "read-only") {
		t.Fatalf("read-only share flags: %+v", f)
	}
	errMsg(t, app, "POST", "/api/shares/Family/files/folder", mk("New"), 403)
	if code, _ := upload(t, app, "Family", "", "a.txt", []byte("x"), false); code != 403 {
		t.Errorf("upload into a read-only share: %d", code)
	}
	app.Fake.Mu.Lock()
	app.Fake.SetShareReadonly("Family", false)
	// Only this person is limited to reading.
	app.Fake.SetShareACL("Family", []map[string]any{
		{"ae_who_sid": fake.UserSID(950), "ae_perm": "READ", "ae_type": "ALLOWED"},
		{"ae_who_sid": fake.UserSID(3001), "ae_perm": "CHANGE", "ae_type": "ALLOWED"},
	})
	app.Fake.Mu.Unlock()
	errMsg(t, app, "POST", "/api/shares/Family/files/folder", mk("New"), 403)
	// Blocked outright.
	app.Fake.Mu.Lock()
	app.Fake.SetShareACL("Family", []map[string]any{
		{"ae_who_sid": "S-1-1-0", "ae_perm": "FULL", "ae_type": "ALLOWED"},
		{"ae_who_sid": fake.UserSID(950), "ae_perm": "FULL", "ae_type": "DENIED"},
	})
	app.Fake.Mu.Unlock()
	if msg := errMsg(t, app, "POST", "/api/shares/Family/files/folder", mk("New"), 403); !strings.Contains(msg, "blocks you") {
		t.Errorf("denied: %q", msg)
	}
	// Not named in the list at all: the list says nothing about the admin.
	app.Fake.Mu.Lock()
	app.Fake.SetShareACL("Family", []map[string]any{{"ae_who_sid": fake.UserSID(3001), "ae_perm": "READ", "ae_type": "ALLOWED"}})
	app.Fake.Mu.Unlock()
	app.Post("/api/shares/Family/files/folder", mk("Fine"), nil)

	// The dataset is read-only.
	app.Fake.Mu.Lock()
	app.Fake.FindDataset("tank/Family").Props["readonly"] = "on"
	app.Fake.Mu.Unlock()
	if msg := errMsg(t, app, "POST", "/api/shares/Family/files/folder", mk("New"), 403); !strings.Contains(msg, "dataset is read-only") {
		t.Errorf("read-only dataset: %q", msg)
	}
	if code, out := upload(t, app, "Family", "", "a.txt", []byte("x"), false); code != 403 {
		t.Errorf("upload into a read-only dataset: %d %v", code, out)
	}
	app.Fake.Mu.Lock()
	app.Fake.FindDataset("tank/Family").Props["readonly"] = "off"
	app.Fake.Mu.Unlock()
	app.Get("/api/shares/Family/files", &f)
	if !f.Writable || !f.Uploads || f.Reason != "" {
		t.Errorf("writable again: %+v", f)
	}
}

func TestFolderNames(t *testing.T) {
	app := ready(t)
	getList(t, app)
	for _, bad := range []string{".hidden", "tab\tname", "bell\a", "line\nbreak", " lead"} {
		errMsg(t, app, "POST", "/api/shares/Family/files/folder", map[string]any{"path": "", "name": bad}, 400)
	}
}

// A folder on the way swapped for a link while TrueNAS writes is noticed.
func TestWriteThroughSwappedFolder(t *testing.T) {
	app := ready(t)
	getList(t, app)
	// New folder: what was made turns out to live somewhere else.
	app.Fake.Mu.Lock()
	app.Fake.SetRealpath("/mnt/tank/Family/Documents/Taxes", "/mnt/tank/Media/Taxes")
	app.Fake.Mu.Unlock()
	if msg := errMsg(t, app, "POST", "/api/shares/Family/files/folder", map[string]any{"path": "Documents", "name": "Taxes"}, 409); !strings.Contains(msg, "changed while") {
		t.Errorf("swapped folder: %q", msg)
	}
	// Upload: the folder is swapped between the checks and the write.
	restore := shares.SetSendFile(func(c *web.Ctx, ctx context.Context, dest string, body io.Reader, size int64) error {
		_, _ = io.Copy(io.Discard, body)
		app.Fake.Mu.Lock()
		app.Fake.SetRealpath(dest, "/etc/"+dest[strings.LastIndex(dest, "/")+1:])
		app.Fake.Mu.Unlock()
		return nil
	})
	defer restore()
	if code, out := upload(t, app, "Family", "Documents", "a.txt", []byte("x"), false); code != 409 {
		t.Errorf("swapped during upload: %d %v", code, out)
	}
	// A folder that is itself reached through a link (even one inside the
	// share) takes no writes.
	app.Fake.Mu.Lock()
	app.Fake.SetRealpath("/mnt/tank/Family/Photos", "/mnt/tank/Family/Documents")
	app.Fake.Mu.Unlock()
	if msg := errMsg(t, app, "POST", "/api/shares/Family/files/folder", map[string]any{"path": "Photos", "name": "X"}, 403); !strings.Contains(msg, "link") {
		t.Errorf("linked folder: %q", msg)
	}
	// The link outside the share is still refused.
	errMsg(t, app, "POST", "/api/shares/Family/files/folder", map[string]any{"path": "Link to system", "name": "X"}, 403)
}

// TrueNAS lets only FULL_ADMIN open, download and upload files.
func TestFilesNeedFullAdmin(t *testing.T) {
	app := ready(t)
	getList(t, app)
	app.Fake.Mu.Lock()
	app.Fake.Users = append(app.Fake.Users, &fake.User{ID: app.Fake.NextID("user"), UID: 3010, Username: "viewer", FullName: "Viewer",
		Local: true, Home: "/var/empty", Groups: []int{}, Roles: []string{"READONLY_ADMIN"}})
	app.Fake.Passwords["viewer"] = "pw"
	app.Fake.Mu.Unlock()
	jar, _ := cookiejar.New(nil)
	v := &testkit.App{T: t, Fake: app.Fake, URL: app.URL, Client: &http.Client{Jar: jar, Timeout: 30 * time.Second}}
	if code := v.Do("POST", "/api/login", map[string]string{"username": "viewer", "password": "pw"}, nil); code != 200 {
		t.Fatal("viewer sign-in")
	}
	var l map[string]any
	v.Get("/api/shares", &l)
	if l["full_admin"] != false || l["previews"] != false {
		t.Errorf("share list for a read-only admin: full_admin %v previews %v", l["full_admin"], l["previews"])
	}
	var f browserFlags
	v.Get("/api/shares/Family/files", &f)
	if f.FullAdmin || f.Uploads || f.Previews {
		t.Errorf("browser flags for a read-only admin: %+v", f)
	}
	if msg := errMsg(t, v, "GET", "/api/shares/Family/file?path=beach.jpg", nil, 403); msg != "Only a full administrator can open or upload files here." {
		t.Errorf("open: %q", msg)
	}
	if code, _ := upload(t, v, "Family", "", "a.txt", []byte("x"), false); code != 403 {
		t.Errorf("upload by a read-only admin: %d", code)
	}
	app.Get("/api/shares", &l)
	if l["full_admin"] != true {
		t.Errorf("admin: %v", l["full_admin"])
	}
	app.Get("/api/shares/Family/files", &f)
	if !f.FullAdmin || !f.Uploads || !f.Previews {
		t.Errorf("browser flags for the admin: %+v", f)
	}
}
