package system

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/testkit"
	"github.com/Aditya190803/openhex/internal/web"
)

func withFakeAF(app *testkit.App, fn func(s *fake.Server)) {
	app.Fake.Mu.Lock()
	defer app.Fake.Mu.Unlock()
	fn(app.Fake)
}

func wantCode(t *testing.T, app *testkit.App, method, path string, body any, want int, says string) {
	t.Helper()
	var out struct {
		Error string `json:"error"`
	}
	if code := app.Do(method, path, body, &out); code != want || !strings.Contains(out.Error, says) {
		t.Fatalf("%s %s: %d %q, want %d mentioning %q", method, path, code, out.Error, want, says)
	}
}

func notFullAdmin(app *testkit.App) {
	withFakeAF(app, func(s *fake.Server) { s.FindUser("truenas_admin").Roles = []string{"READONLY_ADMIN"} })
}

// ---- activity: 25.10 manual integrity checks ----

func TestScrubJobsInActivity(t *testing.T) {
	at := []byte(`{"$date": 1797000000000}`)
	names := map[string]string{"pool.scrub:1": "tank"}
	it, ok := JobItem(tnJob{ID: 1, Method: "pool.scrub", State: "SUCCESS", Arguments: []any{1.0, "START"}, TimeFinished: at}, names)
	if !ok || it.Title != "Pool tank finished its health check." || it.Link == nil || *it.Link != "/storage/pools/tank" || it.Kind != "storage" {
		t.Fatalf("25.10 manual check: %+v", it)
	}
	it, _ = JobItem(tnJob{ID: 2, Method: "pool.scrub", State: "SUCCESS", Arguments: []any{1.0, "STOP"}, TimeFinished: at}, names)
	if it.Title != "The health check of pool tank was stopped." {
		t.Fatalf("stopped check: %q", it.Title)
	}
	it, _ = JobItem(tnJob{ID: 3, Method: "pool.scrub", State: "FAILED", Arguments: []any{7.0, "START"}, TimeFinished: at}, names)
	if it.Title != "The health check of a storage pool failed." || *it.Link != "/storage" {
		t.Fatalf("unknown pool: %+v", it)
	}
	if _, ok := jobWords["pool.scrub.run"]; ok {
		t.Fatal("pool.scrub.run is not a job")
	}

	// Through the API: the pool's name comes from pool.query.
	app := testkit.Start(t)
	withFakeAF(app, func(s *fake.Server) {
		p := &fake.Pool{ID: s.NextID("pool"), Name: "tank", Data: []fake.Vdev{{Type: "MIRROR", Disks: []string{"sda", "sdb"}}}}
		s.Pools = append(s.Pools, p)
		s.Jobs = append(s.Jobs, &fake.Job{ID: s.NextID("job"), Method: "pool.scrub", State: "SUCCESS", Arguments: []any{float64(p.ID), "START"},
			TimeAt: time.Now().Add(-time.Minute)})
	})
	var a Activity
	app.Get("/api/activity", &a)
	found := false
	for _, i := range a.Items {
		if i.Title == "Pool tank finished its health check." {
			found = true
		}
	}
	if !found {
		t.Fatal("a 25.10 manual check should show in the activity list")
	}
}

// ---- settings backup: full admin only, and restore ----

type stubUploader struct {
	mu     sync.Mutex
	app    *testkit.App
	method string
	name   string
	got    []byte
}

func (u *stubUploader) Upload(_ context.Context, method string, params []any, name string, body io.Reader, size int64) (int64, error) {
	data, err := io.ReadAll(body)
	if err != nil || int64(len(data)) != size || len(params) != 0 {
		return 0, fmt.Errorf("bad upload: %v %d/%d %v", err, len(data), size, params)
	}
	u.mu.Lock()
	u.method, u.name, u.got = method, name, data
	u.mu.Unlock()
	u.app.Fake.Mu.Lock()
	defer u.app.Fake.Mu.Unlock()
	return int64(u.app.Fake.ConfigUpload(data)), nil
}

func useUploader(t *testing.T, u *stubUploader) {
	old := uploaderFor
	uploaderFor = func(*web.Ctx) (Uploader, bool) {
		if u == nil {
			return nil, false
		}
		return u, true
	}
	t.Cleanup(func() { uploaderFor = old })
}

func TestSettingsBackupNeedsFullAdmin(t *testing.T) {
	app := testkit.Start(t)
	var info map[string]bool
	app.Get("/api/system/config-backup", &info)
	if !info["full_admin"] {
		t.Fatalf("truenas_admin is a full admin: %v", info)
	}
	notFullAdmin(app)
	app.Get("/api/system/config-backup", &info)
	if info["full_admin"] {
		t.Fatal("a read-only admin is not a full admin")
	}
	wantCode(t, app, "POST", "/api/system/config-backup", map[string]bool{"include_secrets": false}, 403, "Only a full administrator")
}

func restore(app *testkit.App, query string, body []byte) (int, map[string]any) {
	req := app.Client
	r, _ := newRawPost(app.URL+"/api/system/config-backup/restore?"+query, body)
	resp, err := req.Do(r)
	if err != nil {
		return 0, nil
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = decodeJSON(resp.Body, &out)
	return resp.StatusCode, out
}

func TestSettingsRestore(t *testing.T) {
	app := testkit.Start(t)
	db := []byte("SQLite format 3\x00 settings")
	var info map[string]bool
	app.Get("/api/system/config-backup", &info)
	if info["restore_supported"] {
		// The TrueNAS client can send files to config.upload: end to end
		// through the stand-in's /_upload/.
		code, out := restore(app, "name=a.db&confirm=truenas", db)
		if code != 200 || out["job"] == nil {
			t.Fatalf("real restore: %d %v", code, out)
		}
		app.WaitJob(out)
		withFakeAF(app, func(s *fake.Server) {
			if s.Ext["config.restored"] != "db" {
				t.Fatalf("restored: %v", s.Ext["config.restored"])
			}
		})
	}
	useUploader(t, nil)
	if code, out := restore(app, "name=a.db&confirm=truenas", db); code != 501 {
		t.Fatalf("no uploader: %d %v", code, out)
	}
	u := &stubUploader{app: app}
	useUploader(t, u)
	app.Get("/api/system/config-backup", &info)
	if !info["restore_supported"] {
		t.Fatal("restore should be offered with an uploader")
	}
	if code, out := restore(app, "name=a.db&confirm=nas", db); code != 400 || !strings.Contains(fmt.Sprint(out["error"]), "truenas") {
		t.Fatalf("wrong name typed: %d %v", code, out)
	}
	if code, out := restore(app, "name=a.txt&confirm=truenas", []byte("hello, not a settings file")); code != 400 || !strings.Contains(fmt.Sprint(out["error"]), "not a TrueNAS settings file") {
		t.Fatalf("not a settings file: %d %v", code, out)
	}
	if code, out := restore(app, "name=a.db&confirm=truenas", make([]byte, 10<<20+1)); code != 400 || !strings.Contains(fmt.Sprint(out["error"]), "too big") {
		t.Fatalf("too big: %d %v", code, out)
	}

	// The file Download settings file saved goes back as it is.
	var dl struct {
		Filename string `json:"filename"`
		Data     string `json:"data"`
	}
	app.Post("/api/system/config-backup", map[string]bool{"include_secrets": true}, &dl)
	file, _ := base64.StdEncoding.DecodeString(dl.Data)
	if SettingsFileKind(file) != "tar" {
		t.Fatalf("the download with secrets is a tar: %q", file[:20])
	}
	code, out := restore(app, "name="+dl.Filename+"&confirm=truenas", file)
	if code != 200 || out["job"] == nil {
		t.Fatalf("restore: %d %v", code, out)
	}
	app.WaitJob(out)
	if u.method != "config.upload" || u.name != dl.Filename || len(u.got) != len(file) {
		t.Fatalf("uploaded %q %q %d bytes", u.method, u.name, len(u.got))
	}
	withFakeAF(app, func(s *fake.Server) {
		if s.Sys().Reboots == 0 || s.Ext["config.restored"] != "tar" {
			t.Fatalf("restore should restart the NAS: %d %v", s.Sys().Reboots, s.Ext["config.restored"])
		}
	})

	notFullAdmin(app)
	if code, out := restore(app, "name=a.db&confirm=truenas", db); code != 403 {
		t.Fatalf("read-only admin: %d %v", code, out)
	}
}

// ---- older TrueNAS versions (boot environments) ----

type bootEnvsOut struct {
	Supported bool      `json:"supported"`
	Versions  []BootEnv `json:"versions"`
	Removable int64     `json:"removable_bytes"`
}

func TestBootEnvironments(t *testing.T) {
	app := testkit.Start(t)
	var out bootEnvsOut
	app.Get("/api/system/update/versions", &out)
	if !out.Supported || len(out.Versions) != 4 || !out.Versions[0].Active || !out.Versions[0].Next || out.Versions[0].CanDrop {
		t.Fatalf("versions: %+v", out)
	}
	if out.Versions[1].ID != "25.10.1" || !out.Versions[1].CanDrop || out.Versions[1].Created == nil || out.Removable <= 0 {
		t.Fatalf("older versions, newest first: %+v", out.Versions)
	}
	wantCode(t, app, "DELETE", "/api/system/update/versions/25.10.9", map[string]string{"confirm": "25.10.9"}, 409, "running now")
	wantCode(t, app, "DELETE", "/api/system/update/versions/25.10.1", map[string]string{"confirm": "25.10"}, 400, "Type the version")
	wantCode(t, app, "DELETE", "/api/system/update/versions/9.9", map[string]string{"confirm": "9.9"}, 404, "")
	app.Delete("/api/system/update/versions/25.10.1", map[string]string{"confirm": "25.10.1"}, nil)
	app.Get("/api/system/update/versions", &out)
	if len(out.Versions) != 3 {
		t.Fatalf("after delete: %+v", out.Versions)
	}

	// An installed update starts next time; it cannot be removed either.
	app.Post("/api/system/update/install", map[string]bool{"restart": false}, nil)
	waitUntil(t, func() bool {
		app.Get("/api/system/update/versions", &out)
		return len(out.Versions) == 4
	})
	if !out.Versions[0].Active || out.Versions[0].Next || !out.Versions[1].Next || out.Versions[1].ID != "25.10.10" {
		t.Fatalf("after installing: %+v", out.Versions)
	}
	wantCode(t, app, "DELETE", "/api/system/update/versions/25.10.10", map[string]string{"confirm": "25.10.10"}, 409, "next time")
}

func waitUntil(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("timed out")
}

// ---- bridge for virtual machines ----

type bridgeNet struct {
	Ports []struct {
		Name      string   `json:"name"`
		Type      string   `json:"type"`
		DHCP      bool     `json:"dhcp"`
		Addresses []string `json:"addresses"`
		OpenHex   bool     `json:"openhex"`
	} `json:"ports"`
	OpenHexIP string     `json:"openhex_ip"`
	Bridge    BridgeInfo `json:"vm_bridge"`
	Pending   any        `json:"pending"`
}

func TestBridgeForVMs(t *testing.T) {
	app := testkit.Start(t)
	var n bridgeNet
	app.Get("/api/system/network", &n)
	if n.Bridge.Name != "" || n.Bridge.Port != "eno1" || !n.Bridge.DHCP || n.Bridge.Problem != "" {
		t.Fatalf("no bridge yet, made on eno1: %+v", n.Bridge)
	}
	wantCode(t, app, "POST", "/api/system/network/bridge", map[string]string{"port": "eno2"}, 409, "changed")

	var r map[string]any
	app.Post("/api/system/network/bridge", map[string]string{"port": "eno1"}, &r)
	if r["bridge"] != "br0" || r["pending"] != true {
		t.Fatalf("create: %v", r)
	}
	app.Get("/api/system/network", &n)
	if n.Pending == nil || n.Bridge.Name != "br0" {
		t.Fatalf("testing the bridge: %+v", n)
	}
	var br, eno1 bool
	for _, p := range n.Ports {
		if p.Name == "br0" && p.Type == "BRIDGE" && p.DHCP && p.OpenHex && len(p.Addresses) == 1 {
			br = true
		}
		if p.Name == "eno1" && !p.DHCP && len(p.Addresses) == 0 {
			eno1 = true
		}
	}
	if !br || !eno1 {
		t.Fatalf("the address moves to the bridge: %+v", n.Ports)
	}
	wantCode(t, app, "POST", "/api/system/network/bridge", map[string]string{}, 409, "still being tested")
	app.Post("/api/system/network/keep", nil, nil)
	app.Get("/api/system/network", &n)
	if n.Pending != nil || n.Bridge.Name != "br0" {
		t.Fatalf("kept: %+v", n)
	}
	wantCode(t, app, "POST", "/api/system/network/bridge", map[string]string{}, 409, "already reach the NAS through bridge br0")
}

func TestBridgeUndoneWithoutCheckin(t *testing.T) {
	app := testkit.Start(t)
	old := CheckinSeconds
	CheckinSeconds = 1
	defer func() { CheckinSeconds = old }()
	app.Post("/api/system/network/bridge", map[string]string{}, nil)
	time.Sleep(1500 * time.Millisecond)
	var n bridgeNet
	app.Get("/api/system/network", &n)
	if n.Bridge.Name != "" || n.Pending != nil || len(n.Ports) != 2 {
		t.Fatalf("TrueNAS should put the old settings back: %+v", n)
	}
	for _, p := range n.Ports {
		if p.Name == "eno1" && !p.DHCP {
			t.Fatalf("eno1 gets its automatic address back: %+v", p)
		}
	}
}

func TestVMBridgeInfo(t *testing.T) {
	port := func(name string, up, dhcp bool, addr string) tnIface {
		i := tnIface{Name: name, Type: "PHYSICAL", DHCP: dhcp}
		if up {
			i.State.LinkState = "LINK_STATE_UP"
		}
		if addr != "" {
			i.State.Aliases = append(i.State.Aliases, struct {
				Type    string `json:"type"`
				Address string `json:"address"`
				Netmask any    `json:"netmask"`
			}{"INET", addr, 24.0})
		}
		return i
	}
	// OpenHex's own port wins over the first connected one.
	b := vmBridge([]tnIface{port("eno1", true, true, "192.168.1.9"), port("eno2", true, true, "192.168.1.50")}, "192.168.1.50")
	if b.Port != "eno2" || b.Problem != "" {
		t.Fatalf("pick OpenHex's port: %+v", b)
	}
	b = vmBridge([]tnIface{port("eno1", true, false, "")}, "")
	if b.Port != "eno1" || !strings.Contains(b.Problem, "no address settings") {
		t.Fatalf("a port without settings: %+v", b)
	}
	if b = vmBridge([]tnIface{port("eno1", false, true, "")}, ""); b.Problem == "" {
		t.Fatalf("nothing connected: %+v", b)
	}
	lag := tnIface{Name: "bond0", Type: "LINK_AGGREGATION", Lag: []string{"eno1"}}
	if b = vmBridge([]tnIface{port("eno1", true, true, "10.0.0.2"), lag}, "10.0.0.2"); b.Port == "eno1" {
		t.Fatalf("a port in combined ports is not used: %+v", b)
	}
	br := tnIface{Name: "br3", Type: "BRIDGE", Bridge: []string{"eno1"}}
	if b = vmBridge([]tnIface{port("eno1", true, false, ""), br}, ""); b.Name != "br3" {
		t.Fatalf("existing bridge: %+v", b)
	}
	if n := bridgeName([]tnIface{{Name: "br0"}, {Name: "br1"}}); n != "br2" {
		t.Fatalf("bridge name: %s", n)
	}
}
