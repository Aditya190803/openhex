package shares_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/features/shares"
	"github.com/Aditya190803/openhex/internal/testkit"
	"github.com/Aditya190803/openhex/internal/web"
)

// ---- setup helpers ----

func call(t *testing.T, app *testkit.App, method string, params ...any) any {
	t.Helper()
	raw := []json.RawMessage{}
	for _, p := range params {
		b, _ := json.Marshal(p)
		raw = append(raw, b)
	}
	out, err := app.Fake.Call(&fake.Session{User: "truenas_admin"}, method, raw)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	return out
}

// addPool makes a pool through pool.create and waits for it.
func addPool(t *testing.T, app *testkit.App, name string, disks ...string) {
	t.Helper()
	call(t, app, "pool.create", map[string]any{"name": name, "topology": map[string]any{"data": []any{map[string]any{"type": "MIRROR", "disks": disks}}}})
	for i := 0; i < 200; i++ {
		app.Fake.Mu.Lock()
		ok := app.Fake.FindPool(name) != nil
		app.Fake.Mu.Unlock()
		if ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("pool %s was not created", name)
}

func addUser(app *testkit.App, name string, uid int, smb bool) {
	s := app.Fake
	s.Mu.Lock()
	defer s.Mu.Unlock()
	s.Users = append(s.Users, &fake.User{ID: s.NextID("user"), UID: uid, Username: name, FullName: strings.ToUpper(name[:1]) + name[1:],
		Local: true, SMB: smb, Home: "/var/empty", Groups: []int{}, Roles: []string{}})
	s.Passwords[name] = "pw"
}

func setFail(app *testkit.App, m map[string]string) {
	app.Fake.Mu.Lock()
	defer app.Fake.Mu.Unlock()
	if m == nil {
		delete(app.Fake.Ext, "shares.fail")
	} else {
		app.Fake.Ext["shares.fail"] = m
	}
}

func hasDataset(app *testkit.App, id string) bool {
	app.Fake.Mu.Lock()
	defer app.Fake.Mu.Unlock()
	return app.Fake.FindDataset(id) != nil
}

func ready(t *testing.T) *testkit.App {
	app := testkit.Start(t)
	addPool(t, app, "tank", "sda", "sdb")
	addUser(app, "alice", 3001, true)
	addUser(app, "bob", 3002, false)
	return app
}

type list struct {
	Shares   []shares.ShareView `json:"shares"`
	Unshared []shares.Folder    `json:"unshared"`
	Pools    []map[string]any   `json:"pools"`
	People   []map[string]any   `json:"people"`
	Host     shares.Host        `json:"host"`
	Service  map[string]bool    `json:"service"`
	Previews bool               `json:"previews"`
}

func getList(t *testing.T, app *testkit.App) list {
	t.Helper()
	var l list
	app.Get("/api/shares", &l)
	return l
}

func find(l list, name string) *shares.ShareView {
	for i := range l.Shares {
		if l.Shares[i].Name == name {
			return &l.Shares[i]
		}
	}
	return nil
}

func errMsg(t *testing.T, app *testkit.App, method, path string, body any, want int) string {
	t.Helper()
	var out map[string]any
	if code := app.Do(method, path, body, &out); code != want {
		t.Fatalf("%s %s: want %d, got %d: %v", method, path, want, code, out)
	}
	s, _ := out["error"].(string)
	return s
}

// ---- tests ----

func TestNoStorageYet(t *testing.T) {
	app := testkit.Start(t)
	l := getList(t, app)
	if len(l.Shares) != 0 || len(l.Pools) != 0 {
		t.Fatalf("demo without pool should have no shares: %+v", l)
	}
	if l.Host.Hostname != "truenas" {
		t.Fatalf("hostname: %+v", l.Host)
	}
	msg := errMsg(t, app, "POST", "/api/shares", map[string]any{"name": "Photos", "access": map[string]any{"mode": "everyone", "write": true}}, 400)
	if !strings.Contains(msg, "Set up storage first") {
		t.Fatal(msg)
	}
}

func TestListShowsSeededShares(t *testing.T) {
	app := ready(t)
	l := getList(t, app)
	fam, media := find(l, "Family"), find(l, "Media")
	if fam == nil || media == nil {
		t.Fatalf("demo shares missing: %+v", l.Shares)
	}
	if fam.Access.Mode != "everyone" || !fam.Access.Write {
		t.Fatalf("Family access: %+v", fam.Access)
	}
	if media.Access.Mode != "everyone" || media.Access.Write {
		t.Fatalf("Media should be read-only for everyone: %+v", media.Access)
	}
	if media.Limit != 2<<40 || media.Used == 0 || !media.OwnFolder || media.Pool != "tank" || media.Dataset != "tank/Media" {
		t.Fatalf("Media space: %+v", media)
	}
	ways := map[string][]string{}
	for _, w := range fam.Connect {
		ways[w.Device] = w.Address
	}
	if ways["windows"][0] != `\\TRUENAS\Family` || ways["mac"][0] != "smb://truenas.local/Family" || len(ways["iphone"]) == 0 || len(ways["android"]) == 0 || len(ways["linux"]) == 0 {
		t.Fatalf("connect ways: %+v", ways)
	}
	if !l.Previews {
		t.Fatal("the TrueNAS client can download files, so previews should be on")
	}
	people := map[string]bool{}
	for _, p := range l.People {
		people[p["name"].(string)] = p["smb"].(bool)
	}
	if !people["alice"] || people["bob"] {
		t.Fatalf("people: %v", l.People)
	}
	if _, root := people["root"]; root {
		t.Fatal("root should not be offered")
	}
}

func TestCreateShare(t *testing.T) {
	app := ready(t)
	addUser(app, "carol", 3003, true)
	var v shares.ShareView
	app.Post("/api/shares", map[string]any{"name": "Photos", "description": "Our pictures", "limit": 5 << 30,
		"access": map[string]any{"mode": "people", "people": []any{map[string]any{"name": "alice", "write": true}, map[string]any{"name": "carol", "write": false}}}}, &v)
	if v.Name != "Photos" || v.Path != "/mnt/tank/Photos" || v.Limit != 5<<30 || v.Description != "Our pictures" {
		t.Fatalf("created: %+v", v)
	}
	if v.Access.Mode != "people" || len(v.Access.People) != 2 || v.Access.People[0].Name != "alice" || v.Access.People[1].Name != "carol" || !v.Access.People[0].Write || v.Access.People[1].Write {
		t.Fatalf("access: %+v", v.Access)
	}
	if !hasDataset(app, "tank/Photos") {
		t.Fatal("dataset not created")
	}
	app.Fake.Mu.Lock()
	svc := app.Fake.FindService("cifs")
	running, enabled := svc.State == "RUNNING", svc.Enable
	app.Fake.Mu.Unlock()
	if !running || !enabled {
		t.Fatal("SMB service should be enabled and running")
	}
	var one struct {
		Share shares.ShareView `json:"share"`
	}
	app.Get("/api/shares/Photos", &one)
	if one.Share.Name != "Photos" || one.Share.Access.Mode != "people" {
		t.Fatalf("get: %+v", one)
	}
	app.Get("/api/shares/photos", &one) // names are case-insensitive, like SMB
	errMsg(t, app, "GET", "/api/shares/Nope", nil, 404)

	if msg := errMsg(t, app, "POST", "/api/shares", map[string]any{"name": "photos", "access": map[string]any{"mode": "everyone"}}, 409); !strings.Contains(msg, "already a shared folder") {
		t.Fatal(msg)
	}
	for _, bad := range []string{"", "a/b", "../x", "homes", " lead", "dot.", "ix-thing", strings.Repeat("x", 61)} {
		errMsg(t, app, "POST", "/api/shares", map[string]any{"name": bad, "access": map[string]any{"mode": "everyone"}}, 400)
	}
	if msg := errMsg(t, app, "POST", "/api/shares", map[string]any{"name": "Bob", "access": map[string]any{"mode": "people", "people": []any{map[string]any{"name": "bob"}}}}, 400); !strings.Contains(msg, "not allowed to use shared folders") {
		t.Fatal(msg)
	}
	errMsg(t, app, "POST", "/api/shares", map[string]any{"name": "Nobody", "access": map[string]any{"mode": "people", "people": []any{}}}, 400)
	errMsg(t, app, "POST", "/api/shares", map[string]any{"name": "Tiny", "limit": 1000, "access": map[string]any{"mode": "everyone"}}, 400)
	errMsg(t, app, "POST", "/api/shares", map[string]any{"name": "Multi", "description": "two\nlines", "access": map[string]any{"mode": "everyone"}}, 400)
	errMsg(t, app, "POST", "/api/shares", map[string]any{"name": "Elsewhere", "pool": "nope", "access": map[string]any{"mode": "everyone"}}, 400)
	if hasDataset(app, "tank/Bob") || hasDataset(app, "tank/Tiny") {
		t.Fatal("refused requests must not create anything")
	}
	// A folder with the name already on the pool needs "existing".
	call(t, app, "pool.dataset.create", map[string]any{"name": "tank/Old", "type": "FILESYSTEM"})
	if msg := errMsg(t, app, "POST", "/api/shares", map[string]any{"name": "Old", "access": map[string]any{"mode": "everyone"}}, 409); !strings.Contains(msg, "Share that folder again") {
		t.Fatal(msg)
	}
	l := getList(t, app)
	found := false
	for _, f := range l.Unshared {
		found = found || f.Dataset == "tank/Old"
	}
	if !found {
		t.Fatalf("unshared folders: %+v", l.Unshared)
	}
	app.Post("/api/shares", map[string]any{"name": "Old", "existing": true, "access": map[string]any{"mode": "everyone", "write": true}}, &v)
	if v.Path != "/mnt/tank/Old" {
		t.Fatalf("existing share: %+v", v)
	}
	errMsg(t, app, "POST", "/api/shares", map[string]any{"name": "Ghost", "existing": true, "access": map[string]any{"mode": "everyone"}}, 404)
}

func TestCreateNeedsPoolChoiceWithTwoPools(t *testing.T) {
	app := ready(t)
	addPool(t, app, "backup", "sdc", "sdd")
	if msg := errMsg(t, app, "POST", "/api/shares", map[string]any{"name": "Docs", "access": map[string]any{"mode": "everyone"}}, 400); !strings.Contains(msg, "Choose which pool") {
		t.Fatal(msg)
	}
	var v shares.ShareView
	app.Post("/api/shares", map[string]any{"name": "Docs", "pool": "backup", "access": map[string]any{"mode": "everyone"}}, &v)
	if v.Pool != "backup" || !hasDataset(app, "backup/Docs") {
		t.Fatalf("%+v", v)
	}
}

func TestCreateRollsBack(t *testing.T) {
	app := ready(t)
	setFail(app, map[string]string{"sharing.smb.setacl": "share ACL store is busy"})
	msg := errMsg(t, app, "POST", "/api/shares", map[string]any{"name": "Backups", "time_machine": true, "access": map[string]any{"mode": "everyone", "write": true}}, 400)
	if !strings.Contains(msg, "setting who can use it failed") || !strings.Contains(msg, "share ACL store is busy") || !strings.Contains(msg, "Nothing was left behind") {
		t.Fatal(msg)
	}
	if hasDataset(app, "tank/Backups") || find(getList(t, app), "Backups") != nil {
		t.Fatal("rollback left pieces behind")
	}
	var cfg map[string]any
	app.Get("/api/shares/settings", &cfg)
	if cfg["mac_support"] != false {
		t.Fatal("Mac support should be switched back off after a failed Time Machine create")
	}

	// A failure while sharing removes the new folder again.
	setFail(app, map[string]string{"sharing.smb.create": "boom"})
	errMsg(t, app, "POST", "/api/shares", map[string]any{"name": "Backups", "access": map[string]any{"mode": "everyone"}}, 400)
	if hasDataset(app, "tank/Backups") {
		t.Fatal("dataset left behind")
	}

	// When cleanup also fails, the message says what is left.
	setFail(app, map[string]string{"sharing.smb.setacl": "boom", "sharing.smb.delete": "busy"})
	msg = errMsg(t, app, "POST", "/api/shares", map[string]any{"name": "Backups", "access": map[string]any{"mode": "everyone"}}, 400)
	if !strings.Contains(msg, "could not clean up: the share Backups") {
		t.Fatal(msg)
	}
	setFail(app, nil)
}

func TestCreateTimeMachine(t *testing.T) {
	app := ready(t)
	var v shares.ShareView
	app.Post("/api/shares", map[string]any{"name": "Mac Backups", "time_machine": true, "access": map[string]any{"mode": "people", "people": []any{map[string]any{"name": "alice", "write": true}}}}, &v)
	if !v.TimeMachine || v.Purpose != "TIMEMACHINE_SHARE" {
		t.Fatalf("%+v", v)
	}
	var cfg map[string]any
	app.Get("/api/shares/settings", &cfg)
	if cfg["mac_support"] != true {
		t.Fatal("Time Machine needs Mac support turned on")
	}
	for _, w := range v.Connect {
		if w.Device == "mac" && w.Address[0] != "smb://truenas.local/Mac%20Backups" {
			t.Fatalf("spaces must be escaped in smb:// addresses: %v", w.Address)
		}
		if w.Device == "windows" && w.Address[0] != `\\TRUENAS\Mac Backups` {
			t.Fatalf("windows: %v", w.Address)
		}
	}
}

func TestUpdateShare(t *testing.T) {
	app := ready(t)
	app.Post("/api/shares", map[string]any{"name": "Work", "access": map[string]any{"mode": "people", "people": []any{map[string]any{"name": "alice", "write": true}}}}, nil)
	var v shares.ShareView
	app.Put("/api/shares/Work", map[string]any{"description": "Office files", "readonly": true, "limit": 10 << 30,
		"access": map[string]any{"mode": "everyone", "write": false}}, &v)
	if v.Description != "Office files" || !v.Readonly || v.Limit != 10<<30 || v.Access.Mode != "everyone" || v.Access.Write {
		t.Fatalf("%+v", v)
	}
	app.Put("/api/shares/Work", map[string]any{"limit": 0}, &v)
	if v.Limit != 0 {
		t.Fatal("limit should be removed")
	}
	errMsg(t, app, "PUT", "/api/shares/Work", map[string]any{"limit": 100}, 400)
	errMsg(t, app, "PUT", "/api/shares/Work", map[string]any{"limit": 2 << 30, "bogus": 1}, 400)
	if msg := errMsg(t, app, "PUT", "/api/shares/Media", map[string]any{"limit": 300 << 30}, 400); !strings.Contains(msg, "already holds more") {
		t.Fatal(msg)
	}
	errMsg(t, app, "PUT", "/api/shares/Work", map[string]any{"name": "family"}, 409)
	errMsg(t, app, "PUT", "/api/shares/Work", map[string]any{"name": "bad/name"}, 400)

	// Rename: the folder on the pool follows, and so do access and the Linux export.
	app.Put("/api/shares/Work", map[string]any{"access": map[string]any{"mode": "people", "people": []any{map[string]any{"name": "alice", "write": false}}}}, nil)
	app.Put("/api/shares/Work/nfs", map[string]any{"enabled": true, "networks": []string{"192.168.1.0/24"}}, nil)
	app.Put("/api/shares/Work", map[string]any{"name": "Office"}, &v)
	if v.Name != "Office" || v.Path != "/mnt/tank/Office" || v.Dataset != "tank/Office" || !hasDataset(app, "tank/Office") || hasDataset(app, "tank/Work") {
		t.Fatalf("rename: %+v", v)
	}
	if v.Access.Mode != "people" || len(v.Access.People) != 1 || v.Access.People[0].Write {
		t.Fatalf("access lost in rename: %+v", v.Access)
	}
	if v.NFS == nil || v.NFS.Networks[0] != "192.168.1.0/24" {
		t.Fatalf("NFS export should follow the rename: %+v", v.NFS)
	}
	// If the folder cannot be renamed, only the share name changes.
	setFail(app, map[string]string{"pool.dataset.rename": "dataset is busy"})
	app.Put("/api/shares/Office", map[string]any{"name": "Office2"}, &v)
	if v.Name != "Office2" || v.Path != "/mnt/tank/Office" {
		t.Fatalf("%+v", v)
	}
	// A failed share update is reported with what was saved before it.
	setFail(app, map[string]string{"sharing.smb.update": "nope"})
	msg := errMsg(t, app, "PUT", "/api/shares/Office2", map[string]any{"limit": 3 << 30, "description": "x"}, 400)
	if !strings.Contains(msg, "These changes were saved: size limit") {
		t.Fatal(msg)
	}
	setFail(app, nil)
}

func TestDeleteShare(t *testing.T) {
	app := ready(t)
	app.Post("/api/shares", map[string]any{"name": "Temp", "access": map[string]any{"mode": "everyone", "write": true}}, nil)
	app.Put("/api/shares/Temp/nfs", map[string]any{"enabled": true, "networks": []string{"10.0.0.0/8"}}, nil)
	// Stop sharing keeps the files.
	var out map[string]any
	app.Delete("/api/shares/Temp", map[string]any{"delete_files": false}, &out)
	if !hasDataset(app, "tank/Temp") || find(getList(t, app), "Temp") != nil {
		t.Fatal("stop sharing must keep the folder and remove the share")
	}
	var nfs []any
	call(t, app, "sharing.nfs.query")
	b, _ := json.Marshal(call(t, app, "sharing.nfs.query"))
	_ = json.Unmarshal(b, &nfs)
	if len(nfs) != 0 {
		t.Fatal("NFS export should go with the share")
	}
	// Share again, then delete with files: needs the exact name.
	app.Post("/api/shares", map[string]any{"name": "Temp", "existing": true, "access": map[string]any{"mode": "everyone"}}, nil)
	if msg := errMsg(t, app, "DELETE", "/api/shares/Temp", map[string]any{"delete_files": true, "confirm": "temp"}, 400); !strings.Contains(msg, "Type the folder name") {
		t.Fatal(msg)
	}
	if !hasDataset(app, "tank/Temp") {
		t.Fatal("refused delete removed data")
	}
	app.Delete("/api/shares/Temp", map[string]any{"delete_files": true, "confirm": "Temp"}, &out)
	if hasDataset(app, "tank/Temp") {
		t.Fatal("files not deleted")
	}
	// A folder that holds another dataset is not deleted.
	call(t, app, "pool.dataset.create", map[string]any{"name": "tank/Family/Kids", "type": "FILESYSTEM"})
	if msg := errMsg(t, app, "DELETE", "/api/shares/Family", map[string]any{"delete_files": true, "confirm": "Family"}, 400); !strings.Contains(msg, "tank/Family/Kids") {
		t.Fatal(msg)
	}
	// Stop sharing without a body works too.
	app.Delete("/api/shares/Media", nil, nil)
	errMsg(t, app, "DELETE", "/api/shares/Media", nil, 404)
}

func TestFileBrowser(t *testing.T) {
	app := ready(t)
	type listing struct {
		Path    string         `json:"path"`
		Parent  *string        `json:"parent"`
		Crumbs  []any          `json:"crumbs"`
		Entries []shares.Entry `json:"entries"`
		Hidden  int            `json:"hidden"`
	}
	var l listing
	getList(t, app) // seeds the demo shares
	app.Get("/api/shares/Family/files", &l)
	names := []string{}
	for _, e := range l.Entries {
		names = append(names, e.Name)
	}
	if strings.Join(names, ",") != "Documents,Photos,beach.jpg,holiday.mp4,notes.txt,sunset.png" {
		t.Fatalf("entries: %v", names)
	}
	if l.Hidden != 2 || l.Parent != nil {
		t.Fatalf("hidden files and the link outside should be hidden: %+v", l)
	}
	if !l.Entries[0].Folder || l.Entries[2].Kind != "image" || l.Entries[3].Kind != "video" || l.Entries[2].Modified == nil || !l.Entries[2].Preview || l.Entries[4].Preview {
		t.Fatalf("entry details: %+v", l.Entries)
	}
	app.Get("/api/shares/Family/files?path="+url.QueryEscape("Photos/2024"), &l)
	if l.Path != "Photos/2024" || *l.Parent != "Photos" || len(l.Crumbs) != 3 || l.Entries[0].Name != "snow.jpg" || l.Entries[0].Path != "Photos/2024/snow.jpg" {
		t.Fatalf("sub folder: %+v", l)
	}
	app.Get("/api/shares/Family/files?path="+url.QueryEscape("Photos"), &l)
	kinds := map[string]string{}
	for _, e := range l.Entries {
		kinds[e.Name] = e.Kind
	}
	if kinds["IMG_0042.HEIC"] != "photo" || kinds["cat.webp"] != "image" || kinds["2024"] != "folder" {
		t.Fatalf("kinds: %v", kinds)
	}
	for _, bad := range []string{"..", "../Media", "Photos/../../Media", "Photos/..", "a\\b"} {
		errMsg(t, app, "GET", "/api/shares/Family/files?path="+url.QueryEscape(bad), nil, 403)
	}
	// A link that leads outside the shared folder is refused.
	errMsg(t, app, "GET", "/api/shares/Family/files?path="+url.QueryEscape("Link to system"), nil, 403)
	errMsg(t, app, "GET", "/api/shares/Family/files?path=nothing-here", nil, 404)
	errMsg(t, app, "GET", "/api/shares/Family/files?path=/etc", nil, 404) // read as etc inside the folder
	errMsg(t, app, "GET", "/api/shares/Family/files?path=notes.txt", nil, 400)
	errMsg(t, app, "GET", "/api/shares/Nope/files", nil, 404)

	// New folder.
	var made map[string]any
	app.Post("/api/shares/Family/files/folder", map[string]any{"path": "Photos", "name": "Summer"}, &made)
	if made["path"] != "Photos/Summer" {
		t.Fatal(made)
	}
	app.Get("/api/shares/Family/files?path=Photos/Summer", &l)
	if len(l.Entries) != 0 {
		t.Fatal("new folder should be empty")
	}
	errMsg(t, app, "POST", "/api/shares/Family/files/folder", map[string]any{"path": "Photos", "name": "Summer"}, 409)
	errMsg(t, app, "POST", "/api/shares/Family/files/folder", map[string]any{"path": "", "name": "a/b"}, 400)
	errMsg(t, app, "POST", "/api/shares/Family/files/folder", map[string]any{"path": "", "name": ".."}, 400)
	errMsg(t, app, "POST", "/api/shares/Family/files/folder", map[string]any{"path": "../Media", "name": "x"}, 403)

	// End to end: the real client downloads the picture from the stand-in
	// TrueNAS's /_download/ endpoint.
	var pic map[string]any
	app.Get("/api/shares/Family/file?path=beach.jpg", &pic)
	if d, _ := pic["data"].(string); !strings.HasPrefix(d, "data:image/jpeg;base64,") {
		t.Fatalf("picture: %.80v", pic)
	}
	errMsg(t, app, "GET", "/api/shares/Family/file?path=../Media/x.jpg", nil, 403)
}

func TestPreviewAndDownload(t *testing.T) {
	app := ready(t)
	getList(t, app)
	var asked []string
	restore := shares.SetOpenFile(func(c *web.Ctx) (func(full, name string) (io.ReadCloser, error), bool) {
		return func(full, name string) (io.ReadCloser, error) {
			asked = append(asked, full)
			return io.NopCloser(bytes.NewReader([]byte("PNGDATA"))), nil
		}, true
	})
	defer restore()
	var l struct {
		Previews bool           `json:"previews"`
		Entries  []shares.Entry `json:"entries"`
	}
	app.Get("/api/shares/Family/files", &l)
	prev := map[string]bool{}
	for _, e := range l.Entries {
		prev[e.Name] = e.Preview
	}
	if !l.Previews || !prev["sunset.png"] || prev["notes.txt"] || prev["holiday.mp4"] {
		t.Fatalf("preview flags: %v", prev)
	}
	var f map[string]any
	app.Get("/api/shares/Family/file?path=sunset.png", &f)
	if f["data"] != "data:image/png;base64,UE5HREFUQQ==" || f["mime"] != "image/png" || asked[0] != "/mnt/tank/Family/sunset.png" {
		t.Fatalf("preview: %v %v", f, asked)
	}
	app.Get("/api/shares/Family/file?mode=download&path=notes.txt", &f)
	if !strings.HasPrefix(f["data"].(string), "data:application/octet-stream;base64,") || f["name"] != "notes.txt" {
		t.Fatal(f)
	}
	errMsg(t, app, "GET", "/api/shares/Family/file?path=notes.txt", nil, 400)                 // not a picture
	errMsg(t, app, "GET", "/api/shares/Family/file?mode=download&path=holiday.mp4", nil, 413) // too big
	errMsg(t, app, "GET", "/api/shares/Family/file?path=Photos", nil, 400)                    // a folder
	errMsg(t, app, "GET", "/api/shares/Family/file?path=../Media/x.jpg", nil, 403)
	if len(asked) != 2 {
		t.Fatalf("refused requests must not read files: %v", asked)
	}
}

func TestNFSExport(t *testing.T) {
	app := ready(t)
	getList(t, app)
	if msg := errMsg(t, app, "PUT", "/api/shares/Family/nfs", map[string]any{"enabled": true, "networks": []string{}}, 400); !strings.Contains(msg, "Add the network") {
		t.Fatal(msg)
	}
	errMsg(t, app, "PUT", "/api/shares/Family/nfs", map[string]any{"enabled": true, "networks": []string{"0.0.0.0/0"}}, 400)
	errMsg(t, app, "PUT", "/api/shares/Family/nfs", map[string]any{"enabled": true, "networks": []string{"my house"}}, 400)
	errMsg(t, app, "PUT", "/api/shares/Family/nfs", map[string]any{"enabled": true, "networks": []string{"10.0.0.0/8"}, "as_user": "nobody-here"}, 400)
	app.Put("/api/shares/Family/nfs", map[string]any{"enabled": true, "networks": []string{"192.168.1.20", "192.168.1.77/24"}, "readonly": true, "as_user": "alice"}, nil)
	var one struct {
		Share shares.ShareView `json:"share"`
	}
	app.Get("/api/shares/Family", &one)
	n := one.Share.NFS
	if n == nil || !n.Readonly || strings.Join(n.Networks, ",") != "192.168.1.20/32,192.168.1.0/24" {
		t.Fatalf("nfs: %+v", n)
	}
	app.Fake.Mu.Lock()
	running := app.Fake.FindService("nfs").State == "RUNNING"
	app.Fake.Mu.Unlock()
	if !running {
		t.Fatal("NFS service should run")
	}
	linux := false
	for _, w := range one.Share.Connect {
		if w.Device == "linux" {
			linux = len(w.Address) == 2 && strings.HasSuffix(w.Address[1], ":/mnt/tank/Family")
		}
	}
	if !linux {
		t.Fatalf("Linux ways should include the NFS address: %+v", one.Share.Connect)
	}
	app.Put("/api/shares/Family/nfs", map[string]any{"enabled": true, "networks": []string{"10.1.0.0/16"}}, nil)
	app.Get("/api/shares/Family", &one)
	if one.Share.NFS.Readonly || one.Share.NFS.Networks[0] != "10.1.0.0/16" {
		t.Fatalf("update: %+v", one.Share.NFS)
	}
	app.Put("/api/shares/Family/nfs", map[string]any{"enabled": false}, nil)
	app.Get("/api/shares/Family", &one)
	if one.Share.NFS != nil {
		t.Fatal("export should be gone")
	}
}

func TestSettingsAndService(t *testing.T) {
	app := ready(t)
	var cfg map[string]any
	app.Get("/api/shares/settings", &cfg)
	if cfg["workgroup"] != "WORKGROUP" || cfg["netbios"] != "TRUENAS" {
		t.Fatal(cfg)
	}
	app.Put("/api/shares/settings", map[string]any{"workgroup": "HOME", "description": "Family NAS"}, &cfg)
	if cfg["workgroup"] != "HOME" || cfg["description"] != "Family NAS" {
		t.Fatal(cfg)
	}
	errMsg(t, app, "PUT", "/api/shares/settings", map[string]any{"workgroup": "has space"}, 400)
	errMsg(t, app, "PUT", "/api/shares/settings", map[string]any{"workgroup": "WAYTOOLONGWORKGROUP"}, 400)
	errMsg(t, app, "PUT", "/api/shares/settings", map[string]any{"description": "a\nb"}, 400)

	l := getList(t, app)
	if l.Service["running"] {
		t.Fatal("SMB should start stopped in the demo")
	}
	app.Post("/api/shares/service", nil, nil)
	if l = getList(t, app); !l.Service["running"] || !l.Service["enabled"] {
		t.Fatalf("service: %v", l.Service)
	}
}

func TestRules(t *testing.T) {
	for name, ok := range map[string]bool{"Photos": true, "My Files": true, "a.b-c_d": true, "2024": true,
		"": false, "x/y": false, "global": false, "-x": false, "x ": false, "Ünïcode": false} {
		if (shares.ValidateShareName(name) == "") != ok {
			t.Errorf("ValidateShareName(%q) ok=%v", name, !ok)
		}
	}
}

func TestDemoFile(t *testing.T) {
	app := ready(t)
	getList(t, app)
	app.Fake.Mu.Lock()
	defer app.Fake.Mu.Unlock()
	if b, ok := app.Fake.DemoFile("/mnt/tank/Family/beach.jpg"); !ok || len(b) < 100 || b[0] != 0xFF {
		t.Fatal("demo jpeg")
	}
	if b, ok := app.Fake.DemoFile("/mnt/tank/Family/Photos/cat.webp"); !ok || string(b[1:4]) != "PNG" {
		t.Fatal("demo picture")
	}
	if _, ok := app.Fake.DemoFile("/mnt/tank/Family/Photos"); ok {
		t.Fatal("folders have no contents")
	}
}
