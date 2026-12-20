package backup_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/features/backup"
	"github.com/Aditya190803/openhex/internal/testkit"
)

// ---- pure functions ----

func TestPresetTasks(t *testing.T) {
	tasks, err := backup.PresetTasks("standard", "tank/Photos")
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 {
		t.Fatalf("standard should be two schedules, got %d", len(tasks))
	}
	hourly, daily := tasks[0], tasks[1]
	if hourly["dataset"] != "tank/Photos" || hourly["recursive"] != true {
		t.Errorf("bad hourly task: %v", hourly)
	}
	if hourly["lifetime_value"] != 2 || hourly["lifetime_unit"] != "DAY" || hourly["schedule"].(map[string]any)["hour"] != "*" {
		t.Errorf("hourly should be kept 2 days: %v", hourly)
	}
	if daily["lifetime_value"] != 4 || daily["lifetime_unit"] != "WEEK" || daily["schedule"].(map[string]any)["hour"] != "0" {
		t.Errorf("daily should be kept 4 weeks at midnight: %v", daily)
	}
	if hourly["naming_schema"] == daily["naming_schema"] {
		t.Error("each schedule needs its own naming schema so retention does not mix them up")
	}
	for _, task := range tasks {
		if !strings.HasPrefix(task["naming_schema"].(string), backup.ManagedPrefix) {
			t.Errorf("schema %v should be marked as OpenHex's", task["naming_schema"])
		}
	}
	if off, _ := backup.PresetTasks("off", "tank"); len(off) != 0 {
		t.Error("off should have no schedules")
	}
	if _, err := backup.PresetTasks("nope", "tank"); err == nil {
		t.Error("unknown preset should fail")
	}
	light, _ := backup.PresetTasks("light", "tank")
	if len(light) != 1 || light[0]["lifetime_value"] != 2 || light[0]["lifetime_unit"] != "WEEK" {
		t.Errorf("light should be daily kept 2 weeks: %v", light)
	}
}

func TestMatchPresetRoundTrip(t *testing.T) {
	for _, p := range backup.Presets() {
		specs, _ := backup.PresetTasks(p.ID, "tank/A")
		var tasks []backup.SnapTask
		for i, s := range specs {
			sch := s["schedule"].(map[string]any)
			tasks = append(tasks, backup.SnapTask{ID: i + 1, Dataset: "tank/A", Recursive: true, Enabled: true,
				NamingSchema: s["naming_schema"].(string), LifetimeValue: s["lifetime_value"].(int), LifetimeUnit: s["lifetime_unit"].(string),
				Schedule: backup.Cron{Minute: sch["minute"].(string), Hour: sch["hour"].(string), Dom: sch["dom"].(string), Month: sch["month"].(string), Dow: sch["dow"].(string)}})
		}
		// Order should not matter.
		for i, j := 0, len(tasks)-1; i < j; i, j = i+1, j-1 {
			tasks[i], tasks[j] = tasks[j], tasks[i]
		}
		if got := backup.MatchPreset(tasks); got != p.ID {
			t.Errorf("preset %s matched as %s", p.ID, got)
		}
	}
	odd := []backup.SnapTask{{NamingSchema: "openhex-daily-%Y-%m-%d_%H-%M", LifetimeValue: 9, LifetimeUnit: "DAY",
		Schedule: backup.Cron{Minute: "00", Hour: "0", Dom: "*", Month: "*", Dow: "*"}}}
	if got := backup.MatchPreset(odd); got != "custom" {
		t.Errorf("odd schedule should be custom, got %s", got)
	}
	if d := (backup.SnapTask{LifetimeValue: 2, LifetimeUnit: "DAY", Schedule: backup.Cron{Minute: "00", Hour: "*", Dom: "*", Month: "*", Dow: "*"}}).Describe(); d != "Hourly, kept 2 days" {
		t.Errorf("describe: %q", d)
	}
}

func TestCovers(t *testing.T) {
	task := backup.SnapTask{Dataset: "tank", Recursive: true, Exclude: []string{"tank/ix-apps"}}
	if !task.Covers("tank/Photos") || !task.Covers("tank") || task.Covers("tank/ix-apps/x") || task.Covers("tank2/x") {
		t.Error("covers is wrong")
	}
	if (backup.SnapTask{Dataset: "tank"}).Covers("tank/Photos") {
		t.Error("non-recursive task must not cover children")
	}
}

func TestPlanHealth(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	h := backup.PlanHealth(now, "buddy", true, "FINISHED", "", now.Add(-4*24*time.Hour))
	if !h.Stale || h.Level != "bad" || !strings.Contains(h.Warning, "Your buddy's box may be off") || !strings.Contains(h.Warning, "4 days") {
		t.Errorf("4-day-old buddy backup should warn: %+v", h)
	}
	if h := backup.PlanHealth(now, "buddy", true, "FINISHED", "", now.Add(-71*time.Hour)); h.Stale || h.Level != "ok" {
		t.Errorf("a backup under 3 days old is fine: %+v", h)
	}
	if h := backup.PlanHealth(now, "local", true, "ERROR", "no route", now.Add(-5*24*time.Hour)); !h.Stale || !strings.Contains(h.Warning, "disk may be disconnected") || !strings.Contains(h.Warning, "no route") {
		t.Errorf("stale local copy: %+v", h)
	}
	if h := backup.PlanHealth(now, "buddy", true, "ERROR", "Connection refused", now.Add(-2*time.Hour)); h.Level != "warn" || h.Stale {
		t.Errorf("recent failure is a warning: %+v", h)
	}
	if h := backup.PlanHealth(now, "buddy", false, "FINISHED", "", now.Add(-30*24*time.Hour)); h.Level != "off" {
		t.Errorf("paused plan: %+v", h)
	}
	if h := backup.PlanHealth(now, "buddy", true, "RUNNING", "", time.Time{}); h.Level != "running" {
		t.Errorf("running plan: %+v", h)
	}
	if h := backup.PlanHealth(now, "buddy", true, "ERROR", "bad", time.Time{}); h.Level != "bad" || h.Title != "Has not worked yet" {
		t.Errorf("never worked: %+v", h)
	}
	if h := backup.PlanHealth(now, "buddy", true, "PENDING", "", time.Time{}); h.Level != "new" {
		t.Errorf("new plan: %+v", h)
	}
	if h := backup.PlanHealth(now, "restore", false, "FINISHED", "", now.Add(-60*24*time.Hour)); h.Level != "ok" || h.Stale {
		t.Errorf("an old restore is not stale: %+v", h)
	}
}

func TestSnapshotTimeAndNames(t *testing.T) {
	got := backup.SnapshotTime("tank/Photos@openhex-daily-2026-12-14_00-05")
	if want := time.Date(2026, 12, 14, 0, 5, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("got %v", got)
	}
	if !backup.SnapshotTime("manual-2026-01-02_03-04-05").Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Error("manual name with seconds")
	}
	if !backup.SnapshotTime("tank@nothing").IsZero() {
		t.Error("no stamp should be zero")
	}
	if backup.SafeName("My NAS!") != "My-NAS" || backup.SafeName("") != "nas" {
		t.Error("safe name")
	}
	if backup.FolderNameOK("a/b") == "" || backup.FolderNameOK("") == "" || backup.FolderNameOK("Photos 2") != "" {
		t.Error("folder name rules")
	}
	if u, host, err := backup.NormalizeURL("192.168.1.20"); err != nil || u != "https://192.168.1.20" || host != "192.168.1.20" {
		t.Errorf("normalize: %s %s %v", u, host, err)
	}
	if _, _, err := backup.NormalizeURL("bad host name"); err == nil {
		t.Error("bad url should fail")
	}
}

// ---- API ----

func start(t *testing.T) *testkit.App {
	app := testkit.Start(t)
	s := app.Fake
	s.Mu.Lock()
	defer s.Mu.Unlock()
	tank := "tank"
	usb := "usb"
	s.Pools = append(s.Pools, &fake.Pool{ID: s.NextID("pool"), Name: "tank", Data: []fake.Vdev{{Type: "MIRROR", Disks: []string{"sda", "sdb"}}}},
		&fake.Pool{ID: s.NextID("pool"), Name: "usb", Data: []fake.Vdev{{Type: "STRIPE", Disks: []string{"sdc"}}}})
	s.FindDisk("sda").Pool, s.FindDisk("sdb").Pool, s.FindDisk("sdc").Pool = &tank, &tank, &usb
	for _, d := range []*fake.Dataset{{ID: "tank", Pool: "tank"}, {ID: "tank/Photos", Pool: "tank", Used: 50 << 30},
		{ID: "tank/Documents", Pool: "tank", Used: 2 << 30}, {ID: "tank/ix-apps", Pool: "tank"}, {ID: "usb", Pool: "usb"}} {
		d.ShareType, d.Props = "GENERIC", map[string]string{}
		s.Datasets = append(s.Datasets, d)
	}
	return app
}

func status(app *testkit.App, method, path string, body any) (int, map[string]any) {
	var out map[string]any
	code := app.Do(method, path, body, &out)
	return code, out
}

func TestNoPools(t *testing.T) {
	app := testkit.Start(t)
	var ov map[string]any
	app.Get("/api/backup/overview", &ov)
	if ov["has_pools"] != false {
		t.Fatalf("demo without pools: %v", ov)
	}
	var f map[string]any
	app.Get("/api/backup/folders", &f)
	if f["has_pools"] != false {
		t.Error("folders should say there is no pool")
	}
	var presets []map[string]any
	app.Get("/api/backup/presets", &presets)
	if len(presets) != 4 {
		t.Errorf("presets: %v", presets)
	}
	var usb map[string]any
	app.Get("/api/backup/imports/usb", &usb)
	if usb["supported"] != false || usb["message"] == "" {
		t.Errorf("usb: %v", usb)
	}
}

type folderList struct {
	Folders []struct {
		ID         string `json:"id"`
		Protection struct {
			Preset    string `json:"preset"`
			Protected bool   `json:"protected"`
			Summary   string `json:"summary"`
		} `json:"protection"`
	} `json:"folders"`
}

type snapList struct {
	Snapshots []struct {
		ID      string    `json:"id"`
		Name    string    `json:"name"`
		Created time.Time `json:"created"`
		Used    int64     `json:"used"`
	} `json:"snapshots"`
}

func snaps(app *testkit.App, folder string) snapList {
	var s snapList
	app.Get("/api/backup/snapshots?folder="+url.QueryEscape(folder), &s)
	return s
}

func TestUndoPoints(t *testing.T) {
	app := start(t)
	var fl folderList
	app.Get("/api/backup/folders", &fl)
	for _, f := range fl.Folders {
		if f.ID == "tank/ix-apps" {
			t.Error("app data should be hidden")
		}
		if f.Protection.Preset != "off" || f.Protection.Protected {
			t.Errorf("nothing is protected yet: %+v", f)
		}
	}
	if code, _ := status(app, "PUT", "/api/backup/protection", map[string]any{"folder": "tank/Photos", "preset": "bogus"}); code != 400 {
		t.Errorf("bad preset: %d", code)
	}
	if code, _ := status(app, "PUT", "/api/backup/protection", map[string]any{"folder": "tank/Nope", "preset": "light"}); code != 404 {
		t.Errorf("missing folder: %d", code)
	}
	var prot map[string]any
	app.Put("/api/backup/protection", map[string]any{"folder": "tank/Photos", "preset": "standard"}, &prot)
	if prot["preset"] != "standard" || prot["protected"] != true {
		t.Fatalf("protection: %v", prot)
	}
	// Pool-wide protection shows up as inherited on its folders.
	app.Put("/api/backup/protection", map[string]any{"folder": "tank", "preset": "light"}, nil)
	app.Get("/api/backup/folders", &fl)
	for _, f := range fl.Folders {
		if f.ID == "tank/Documents" && (!f.Protection.Protected || !strings.Contains(f.Protection.Summary, "set on tank")) {
			t.Errorf("documents should inherit the pool's schedule: %+v", f.Protection)
		}
		if f.ID == "tank/Photos" && f.Protection.Preset != "standard" {
			t.Errorf("photos keeps its own preset: %+v", f.Protection)
		}
	}
	// Switching to the same preset changes nothing; switching changes tasks.
	app.Put("/api/backup/protection", map[string]any{"folder": "tank/Photos", "preset": "careful"}, &prot)
	if prot["preset"] != "careful" {
		t.Errorf("careful: %v", prot)
	}

	list := snaps(app, "tank/Photos")
	if len(list.Snapshots) < 3 {
		t.Fatalf("schedules should have made undo points: %+v", list)
	}
	for i := 1; i < len(list.Snapshots); i++ {
		if list.Snapshots[i].Created.After(list.Snapshots[i-1].Created) {
			t.Fatal("undo points must be newest first")
		}
	}
	if code, _ := status(app, "GET", "/api/backup/snapshots?folder=tank/Nope", nil); code != 404 {
		t.Errorf("missing folder: %d", code)
	}

	// Take one now.
	var took map[string]any
	app.Post("/api/backup/snapshots", map[string]any{"folder": "tank/Photos"}, &took)
	id := took["id"].(string)
	if !strings.HasPrefix(id, "tank/Photos@manual-") {
		t.Fatalf("manual id: %s", id)
	}
	if list := snaps(app, "tank/Photos"); list.Snapshots[0].ID != id {
		t.Errorf("new undo point should come first, got %s", list.Snapshots[0].ID)
	}

	// Restore as a copy, next to the original.
	var cp map[string]any
	app.Post("/api/backup/snapshots/restore-copy", map[string]any{"id": id}, &cp)
	if !strings.HasPrefix(cp["folder"].(string), "tank/Photos-restored-") {
		t.Errorf("copy: %v", cp)
	}
	if code, _ := status(app, "POST", "/api/backup/snapshots/restore-copy", map[string]any{"id": id, "name": "bad/name"}); code != 400 {
		t.Errorf("bad name: %d", code)
	}
	if code, _ := status(app, "POST", "/api/backup/snapshots/restore-copy", map[string]any{"id": id, "name": "Documents"}); code != 409 {
		t.Errorf("existing name: %d", code)
	}

	// Browsing an undo point never shows an error box, even when the API cannot list it.
	var br map[string]any
	app.Get("/api/backup/snapshots/browse?id="+url.QueryEscape(id), &br)
	if _, ok := br["supported"]; !ok {
		t.Errorf("browse: %v", br)
	}
	if code, _ := status(app, "GET", "/api/backup/snapshots/browse?id="+url.QueryEscape(id)+"&path=../../etc", nil); code != 400 {
		t.Errorf("path escape: %d", code)
	}

	// Roll back: needs the folder name typed, removes newer undo points.
	list = snaps(app, "tank/Photos")
	older := list.Snapshots[len(list.Snapshots)-1].ID
	if code, _ := status(app, "POST", "/api/backup/snapshots/rollback", map[string]any{"id": older, "confirm": "nope"}); code != 400 {
		t.Errorf("rollback without confirm: %d", code)
	}
	// The clone of the newest undo point blocks a rollback past it.
	if code, out := status(app, "POST", "/api/backup/snapshots/rollback", map[string]any{"id": older, "confirm": "Photos"}); code != 409 {
		t.Errorf("rollback past a clone should be refused: %d %v", code, out)
	}
	app.Fake.Mu.Lock()
	for _, d := range app.Fake.Datasets {
		if strings.HasPrefix(d.ID, "tank/Photos-restored") {
			d.ID = "gone/x"
		}
	}
	app.Fake.Mu.Unlock()
	mid := list.Snapshots[1].ID
	app.Post("/api/backup/snapshots/rollback", map[string]any{"id": mid, "confirm": "Photos"}, nil)
	if after := snaps(app, "tank/Photos"); after.Snapshots[0].ID != mid {
		t.Errorf("after rollback the chosen undo point is newest, got %s", after.Snapshots[0].ID)
	}

	// An undo point with a restored copy cannot go until the copy does.
	if code, out := status(app, "DELETE", "/api/backup/snapshots", map[string]any{"id": id}); code != 409 && code != 404 {
		t.Errorf("deleting the origin of a copy: %d %v", code, out)
	}
	// Delete.
	app.Delete("/api/backup/snapshots", map[string]any{"id": mid}, nil)
	for _, s := range snaps(app, "tank/Photos").Snapshots {
		if s.ID == mid {
			t.Error("deleted undo point still listed")
		}
	}
	if code, _ := status(app, "DELETE", "/api/backup/snapshots", map[string]any{"id": mid}); code != 404 {
		t.Errorf("deleting twice: %d", code)
	}
	if code, _ := status(app, "DELETE", "/api/backup/snapshots", map[string]any{"id": "no-at-sign"}); code != 400 {
		t.Errorf("bad id: %d", code)
	}

	// Off removes OpenHex's schedules.
	app.Put("/api/backup/protection", map[string]any{"folder": "tank/Photos", "preset": "off"}, &prot)
	if prot["preset"] != "off" {
		t.Errorf("off: %v", prot)
	}
}

func TestUndoPointsOnNewerAPI(t *testing.T) {
	app := start(t)
	app.Fake.Mu.Lock()
	app.Fake.Ext["backup.hide_pool_snapshot"] = true
	app.Fake.Mu.Unlock()
	app.Put("/api/backup/protection", map[string]any{"folder": "tank/Documents", "preset": "light"}, nil)
	list := snaps(app, "tank/Documents")
	if len(list.Snapshots) == 0 || list.Snapshots[0].Created.IsZero() || list.Snapshots[0].Used == 0 {
		t.Fatalf("zfs.resource.snapshot fallback: %+v", list)
	}
	if len(list.Snapshots) < 3 {
		t.Fatalf("want a few undo points: %+v", list)
	}
	var took map[string]any
	app.Post("/api/backup/snapshots", map[string]any{"folder": "tank/Documents"}, &took)
	oldest := list.Snapshots[len(list.Snapshots)-1].ID
	app.Post("/api/backup/snapshots/restore-copy", map[string]any{"id": oldest, "name": "Docs copy"}, nil)
	app.Delete("/api/backup/snapshots", map[string]any{"id": took["id"]}, nil)
	app.Post("/api/backup/snapshots/rollback", map[string]any{"id": list.Snapshots[1].ID, "confirm": "Documents"}, nil)
	if after := snaps(app, "tank/Documents"); after.Snapshots[0].ID != list.Snapshots[1].ID {
		t.Errorf("rollback on the newer API: %+v", after.Snapshots[0])
	}
}

type plansReply struct {
	Plans []struct {
		ID        int        `json:"id"`
		Name      string     `json:"name"`
		Kind      string     `json:"kind"`
		Enabled   bool       `json:"enabled"`
		Target    string     `json:"target"`
		Encrypted bool       `json:"encrypted"`
		When      string     `json:"when"`
		LastGood  *time.Time `json:"last_good"`
		Size      int64      `json:"size"`
		Health    struct {
			Level   string `json:"level"`
			Warning string `json:"warning"`
			Stale   bool   `json:"stale"`
		} `json:"health"`
	} `json:"plans"`
	Connections []struct {
		ID     int      `json:"id"`
		Name   string   `json:"name"`
		Host   string   `json:"host"`
		UsedBy []string `json:"used_by"`
	} `json:"connections"`
}

func pair(t *testing.T, app *testkit.App, host string) int {
	t.Helper()
	var conn map[string]any
	app.Post("/api/backup/connections/pair", map[string]any{"url": host, "admin_username": "truenas_admin", "password": "demo", "name": "Sam's NAS"}, &conn)
	return int(conn["id"].(float64))
}

func TestBuddyBackup(t *testing.T) {
	app := start(t)
	// Pairing checks its fields and says plainly what went wrong.
	if code, out := status(app, "POST", "/api/backup/connections/pair", map[string]any{"url": "", "password": "x"}); code != 400 || out["error"] == "" {
		t.Errorf("empty url: %d", code)
	}
	if code, _ := status(app, "POST", "/api/backup/connections/pair", map[string]any{"url": "nas2.local", "admin_username": "truenas_admin"}); code != 400 {
		t.Errorf("missing password: %d", code)
	}
	code, out := status(app, "POST", "/api/backup/connections/pair", map[string]any{"url": "nas2.local", "admin_username": "truenas_admin", "password": "wrong"})
	if code != 400 || !strings.Contains(out["error"].(string), "did not accept") {
		t.Errorf("wrong password: %d %v", code, out)
	}
	code, out = status(app, "POST", "/api/backup/connections/pair", map[string]any{"url": "offline.local", "admin_username": "a", "password": "demo"})
	if code != 400 || !strings.Contains(out["error"].(string), "could not reach") {
		t.Errorf("offline box: %d %v", code, out)
	}
	// A failed pairing leaves no key behind.
	if r, _ := app.Fake.Call(&fake.Session{User: "truenas_admin"}, "keychaincredential.query", nil); fmt.Sprint(r) != "[]" {
		t.Errorf("failed pairings left keys behind: %v", r)
	}

	connID := pair(t, app, "192.168.1.20")
	var ds map[string]any
	app.Get(fmt.Sprintf("/api/backup/connections/%d/datasets", connID), &ds)
	if pools, _ := ds["pools"].([]any); len(pools) == 0 {
		t.Fatalf("remote pools: %v", ds)
	}

	// Plan checks.
	bad := []map[string]any{
		{"kind": "buddy", "folders": []string{}, "connection": connID, "target_pool": "tank"},
		{"kind": "buddy", "folders": []string{"tank/Photos"}, "connection": connID, "target_pool": "tank", "passphrase": "short"},
		{"kind": "buddy", "folders": []string{"tank"}, "connection": connID, "target_pool": "tank"},
		{"kind": "buddy", "folders": []string{"tank/Photos"}, "connection": 999, "target_pool": "tank"},
		{"kind": "buddy", "folders": []string{"tank/Photos", "tank/Photos"}, "connection": connID, "target_pool": "tank"},
		{"kind": "weird"},
	}
	for i, b := range bad {
		if code, _ := status(app, "POST", "/api/backup/plans", b); code == 200 {
			t.Errorf("bad plan %d accepted", i)
		}
	}
	var created map[string]any
	app.Post("/api/backup/plans", map[string]any{"kind": "buddy", "folders": []string{"tank/Photos", "tank/Documents"},
		"connection": connID, "target_pool": "tank", "passphrase": "correct horse battery", "hour": 2}, &created)
	if p := created["protected_now"].([]any); len(p) != 2 {
		t.Errorf("unprotected folders should get daily undo points: %v", created)
	}
	plan := created["plan"].(map[string]any)
	id := int(plan["id"].(float64))
	if plan["target"] != "tank/openhex-backups/truenas" || plan["encrypted"] != true || plan["when"] != "Every night at 02:00" {
		t.Errorf("plan: %v", plan)
	}
	// The passphrase never comes back.
	var raw string
	app.Do("GET", "/api/backup/plans", nil, &struct{}{})
	{
		var any map[string]any
		app.Get("/api/backup/plans", &any)
		raw = fmt.Sprint(any)
		if strings.Contains(raw, "correct horse") {
			t.Fatal("passphrase leaked to the browser")
		}
	}

	var pl plansReply
	app.Get("/api/backup/plans", &pl)
	if len(pl.Plans) != 1 || pl.Plans[0].Health.Level != "new" || pl.Plans[0].Kind != "buddy" || pl.Plans[0].Size != 52<<30 {
		t.Fatalf("plans: %+v", pl.Plans)
	}
	if len(pl.Connections) != 1 || len(pl.Connections[0].UsedBy) != 1 {
		t.Errorf("connections: %+v", pl.Connections)
	}

	// Back up now.
	var job map[string]any
	app.Post(fmt.Sprintf("/api/backup/plans/%d/run", id), map[string]any{}, &job)
	app.WaitJob(job)
	app.Get("/api/backup/plans", &pl)
	if pl.Plans[0].Health.Level != "ok" || pl.Plans[0].LastGood == nil {
		t.Errorf("after a run: %+v", pl.Plans[0])
	}
	// Stale: pretend the last good run was 5 days ago.
	app.Fake.Mu.Lock()
	app.Fake.BackupSetReplicationState(id, "FINISHED", time.Now().Add(-5*24*time.Hour), "")
	app.Fake.Mu.Unlock()
	app.Get("/api/backup/plans", &pl)
	if !pl.Plans[0].Health.Stale || !strings.Contains(pl.Plans[0].Health.Warning, "buddy's box may be off") {
		t.Errorf("stale warning: %+v", pl.Plans[0].Health)
	}
	var ov map[string]any
	app.Get("/api/backup/overview", &ov)
	if ps, _ := ov["plans"].([]any); len(ps) != 1 {
		t.Errorf("overview plans: %v", ov["plans"])
	}

	// Pause and resume.
	app.Put(fmt.Sprintf("/api/backup/plans/%d", id), map[string]any{"enabled": false}, nil)
	app.Get("/api/backup/plans", &pl)
	if pl.Plans[0].Enabled || pl.Plans[0].Health.Level != "off" {
		t.Errorf("paused: %+v", pl.Plans[0])
	}
	if code, _ := status(app, "POST", fmt.Sprintf("/api/backup/plans/%d/run", id), map[string]any{}); code != 409 {
		t.Errorf("running a paused plan: %d", code)
	}
	app.Put(fmt.Sprintf("/api/backup/plans/%d", id), map[string]any{"enabled": true, "hour": 4}, nil)
	app.Get("/api/backup/plans", &pl)
	if !pl.Plans[0].Enabled || pl.Plans[0].When != "Every night at 04:00" {
		t.Errorf("resumed: %+v", pl.Plans[0])
	}
	if code, _ := status(app, "PUT", fmt.Sprintf("/api/backup/plans/%d", id), map[string]any{}); code != 400 {
		t.Errorf("empty update: %d", code)
	}

	// Plans hold on to their undo points.
	if code, _ := status(app, "PUT", "/api/backup/protection", map[string]any{"folder": "tank/Photos", "preset": "off"}); code != 409 {
		t.Errorf("turning off undo points a plan uses: %d", code)
	}
	// Changing the schedule re-binds the plan.
	app.Put("/api/backup/protection", map[string]any{"folder": "tank/Photos", "preset": "standard"}, nil)
	app.Post(fmt.Sprintf("/api/backup/plans/%d/run", id), map[string]any{}, &job)
	app.WaitJob(job)
	if code, _ := status(app, "DELETE", fmt.Sprintf("/api/backup/connections/%d", connID), nil); code != 409 {
		t.Errorf("deleting a connection in use: %d", code)
	}

	// Restore from the buddy into a new folder.
	app.Get(fmt.Sprintf("/api/backup/connections/%d/datasets", connID), &ds)
	backups, _ := ds["backups"].([]any)
	if len(backups) != 2 {
		t.Fatalf("buddy should hold both folders: %v", ds)
	}
	var rest map[string]any
	if code, _ := status(app, "POST", "/api/backup/plans", map[string]any{"kind": "restore", "connection": connID, "remote_dataset": "tank/nothing", "pool": "tank", "folder_name": "Back"}); code != 400 {
		t.Errorf("restore of a missing folder: %d", code)
	}
	if code, _ := status(app, "POST", "/api/backup/plans", map[string]any{"kind": "restore", "connection": connID, "remote_dataset": backups[0], "pool": "tank", "folder_name": "Documents"}); code != 409 {
		t.Errorf("restore over an existing folder: %d", code)
	}
	app.Post("/api/backup/plans", map[string]any{"kind": "restore", "connection": connID, "remote_dataset": backups[0], "pool": "tank", "folder_name": "Restored"}, &rest)
	app.WaitJob(rest)
	var fl folderList
	app.Get("/api/backup/folders", &fl)
	found := false
	for _, f := range fl.Folders {
		found = found || f.ID == "tank/Restored"
	}
	if !found {
		t.Error("restore did not make the folder")
	}

	// Delete the plans, then the connection.
	app.Get("/api/backup/plans", &pl)
	for _, p := range pl.Plans {
		app.Delete(fmt.Sprintf("/api/backup/plans/%d", p.ID), nil, nil)
	}
	if code, _ := status(app, "DELETE", fmt.Sprintf("/api/backup/plans/%d", id), nil); code != 404 {
		t.Errorf("deleting twice: %d", code)
	}
	app.Delete(fmt.Sprintf("/api/backup/connections/%d", connID), nil, nil)
	var conns []any
	app.Get("/api/backup/connections", &conns)
	if len(conns) != 0 {
		t.Errorf("connections left: %v", conns)
	}
}

func TestBuddyOffline(t *testing.T) {
	app := start(t)
	// Pair manually with a key: works for any box with SSH.
	var kp map[string]any
	app.Post("/api/backup/connections/keypair", map[string]any{"name": "spare"}, &kp)
	if !strings.HasPrefix(kp["public_key"].(string), "ssh-") {
		t.Fatalf("public key: %v", kp)
	}
	key := int(kp["id"].(float64))
	if code, _ := status(app, "POST", "/api/backup/connections/manual", map[string]any{"keypair_id": key, "host": "offline-box", "username": "root"}); code != 400 {
		t.Errorf("unreachable host: %d", code)
	}
	if code, _ := status(app, "POST", "/api/backup/connections/manual", map[string]any{"keypair_id": 0, "host": "nas3", "username": "root"}); code != 400 {
		t.Errorf("no key: %d", code)
	}
	var conn map[string]any
	app.Post("/api/backup/connections/manual", map[string]any{"keypair_id": key, "host": "nas3", "username": "root", "port": 22}, &conn)
	if conn["host"] != "nas3" {
		t.Fatalf("manual conn: %v", conn)
	}
	var created map[string]any
	app.Post("/api/backup/plans", map[string]any{"kind": "buddy", "folders": []string{"tank/Photos"}, "connection": conn["id"], "target_pool": "backup"}, &created)
	id := int(created["plan"].(map[string]any)["id"].(float64))
	var job map[string]any
	app.Post(fmt.Sprintf("/api/backup/plans/%d/run", id), map[string]any{}, &job)
	// nas3 was never paired semi-automatically, so it has no "backup" pool: the run fails.
	var st map[string]any
	for i := 0; i < 200; i++ {
		app.Get(fmt.Sprintf("/api/jobs/%d", int(job["job"].(float64))), &st)
		if st["done"] == true {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	var pl plansReply
	app.Get("/api/backup/plans", &pl)
	if pl.Plans[0].Health.Level == "ok" {
		t.Errorf("a plan that never worked is not ok: %+v", pl.Plans[0].Health)
	}
}

func TestLocalCopy(t *testing.T) {
	app := start(t)
	if code, out := status(app, "POST", "/api/backup/plans", map[string]any{"kind": "local", "folders": []string{"tank/Photos"}, "target_pool": "tank"}); code != 400 || !strings.Contains(out["error"].(string), "different pool") {
		t.Errorf("same pool: %d %v", code, out)
	}
	if code, _ := status(app, "POST", "/api/backup/plans", map[string]any{"kind": "local", "folders": []string{"tank/Photos"}, "target_pool": "nope"}); code != 400 {
		t.Errorf("missing pool: %d", code)
	}
	var created map[string]any
	app.Post("/api/backup/plans", map[string]any{"kind": "local", "folders": []string{"tank/Photos"}, "target_pool": "usb"}, &created)
	plan := created["plan"].(map[string]any)
	if plan["kind"] != "local" || plan["target"] != "usb/openhex-copies/Photos" {
		t.Fatalf("local plan: %v", plan)
	}
	var job map[string]any
	app.Post(fmt.Sprintf("/api/backup/plans/%d/run", int(plan["id"].(float64))), map[string]any{}, &job)
	app.WaitJob(job)
	var fl folderList
	app.Get("/api/backup/folders", &fl)
	found := false
	for _, f := range fl.Folders {
		found = found || f.ID == "usb/openhex-copies/Photos"
	}
	if !found {
		t.Error("local copy did not appear")
	}
}

func TestBringOver(t *testing.T) {
	app := start(t)
	var list map[string]any
	app.Get("/api/backup/imports", &list)
	if imps := list["imports"].([]any); len(imps) != 0 {
		t.Fatalf("no imports yet: %v", imps)
	}
	bad := []map[string]any{
		{"source": "rsync-module", "host": "", "module": "photos", "pool": "tank", "folder_name": "Old"},
		{"source": "rsync-module", "host": "nas-old", "module": "", "pool": "tank", "folder_name": "Old"},
		{"source": "rsync-module", "host": "nas-old", "module": "photos", "pool": "tank", "folder_name": "Photos"},
		{"source": "rsync-module", "host": "nas-old", "module": "photos", "pool": "nope", "folder_name": "Old"},
		{"source": "rsync-ssh", "connection": 0, "remote_path": "/x", "pool": "tank", "folder_name": "Old"},
		{"source": "nfs"},
	}
	for i, b := range bad {
		if code, _ := status(app, "POST", "/api/backup/imports", b); code == 200 {
			t.Errorf("bad import %d accepted", i)
		}
	}
	// rsync module from an old NAS.
	var started map[string]any
	app.Post("/api/backup/imports", map[string]any{"source": "rsync-module", "host": "192.168.1.30", "module": "photos", "pool": "tank", "folder_name": "Old photos"}, &started)
	app.WaitJob(started)
	app.Get("/api/backup/imports", &list)
	imps := list["imports"].([]any)
	if len(imps) != 1 {
		t.Fatalf("imports: %v", imps)
	}
	first := imps[0].(map[string]any)
	if first["state"] != "done" || first["folder"] != "tank/Old photos" || first["size"].(float64) <= 0 {
		t.Errorf("import after run: %v", first)
	}
	// Run again, and delete (files stay).
	var again map[string]any
	app.Post(fmt.Sprintf("/api/backup/imports/rsync/%d/run", int(first["id"].(float64))), map[string]any{}, &again)
	app.WaitJob(again)
	app.Delete(fmt.Sprintf("/api/backup/imports/rsync/%d", int(first["id"].(float64))), nil, nil)
	if code, _ := status(app, "DELETE", fmt.Sprintf("/api/backup/imports/rsync/%d", int(first["id"].(float64))), nil); code != 404 {
		t.Errorf("deleting twice: %d", code)
	}
	if code, _ := status(app, "POST", "/api/backup/imports/zip/1/run", map[string]any{}); code != 404 {
		t.Errorf("unknown kind: %d", code)
	}

	// An unreachable NAS fails with a readable error.
	var failing map[string]any
	app.Post("/api/backup/imports", map[string]any{"source": "rsync-module", "host": "offline-nas", "module": "m", "pool": "tank", "folder_name": "Will fail"}, &failing)
	for i := 0; i < 200; i++ {
		var st map[string]any
		app.Get(fmt.Sprintf("/api/jobs/%d", int(failing["job"].(float64))), &st)
		if st["done"] == true {
			if st["state"] != "FAILED" {
				t.Errorf("should fail: %v", st)
			}
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	app.Get("/api/backup/imports", &list)
	if imp := list["imports"].([]any)[0].(map[string]any); imp["state"] != "failed" || imp["error"] == "" {
		t.Errorf("failed import: %v", imp)
	}

	// rsync over SSH from a computer, with a manual key.
	var kp, conn map[string]any
	app.Post("/api/backup/connections/keypair", map[string]any{}, &kp)
	app.Post("/api/backup/connections/manual", map[string]any{"keypair_id": kp["id"], "host": "laptop.local", "username": "sam"}, &conn)
	if code, _ := status(app, "POST", "/api/backup/imports", map[string]any{"source": "rsync-ssh", "connection": conn["id"], "remote_path": "relative", "pool": "tank", "folder_name": "Laptop"}); code != 400 {
		t.Errorf("relative path: %d", code)
	}
	app.Post("/api/backup/imports", map[string]any{"source": "rsync-ssh", "connection": conn["id"], "remote_path": "/Users/sam/Pictures", "pool": "tank", "folder_name": "Laptop"}, &started)
	app.WaitJob(started)

	// Another TrueNAS: replication pull.
	connID := pair(t, app, "nas-old.local")
	app.Post("/api/backup/imports", map[string]any{"source": "truenas", "connection": connID, "remote_dataset": "tank/Family Photos", "pool": "tank", "folder_name": "Family Photos"}, &started)
	app.WaitJob(started)
	app.Get("/api/backup/imports", &list)
	kinds := map[string]bool{}
	for _, i := range list["imports"].([]any) {
		kinds[i.(map[string]any)["kind"].(string)] = true
	}
	if !kinds["rsync"] || !kinds["truenas"] {
		t.Errorf("imports: %v", list["imports"])
	}
	// Imports are not shown as backup plans.
	var pl plansReply
	app.Get("/api/backup/plans", &pl)
	if len(pl.Plans) != 0 {
		t.Errorf("an import is not a backup plan: %+v", pl.Plans)
	}
	app.Delete(fmt.Sprintf("/api/backup/imports/truenas/%d", int(started["id"].(float64))), nil, nil)
}

func TestBeABuddy(t *testing.T) {
	app := start(t)
	var host map[string]any
	app.Get("/api/backup/host", &host)
	if host["has_pools"] != true || host["ssh"].(map[string]any)["running"] != false {
		t.Fatalf("host: %v", host)
	}
	if code, _ := status(app, "POST", "/api/backup/host/folder", map[string]any{"pool": "nope"}); code != 400 {
		t.Errorf("missing pool: %d", code)
	}
	var out map[string]any
	app.Post("/api/backup/host/folder", map[string]any{"pool": "tank"}, &out)
	if out["folder"] != "tank/openhex-backups" || out["ssh"].(map[string]any)["running"] != true {
		t.Errorf("receiving folder: %v", out)
	}
	app.Get("/api/backup/host", &host)
	if rec := host["receiving"].([]any); len(rec) != 1 {
		t.Errorf("receiving: %v", host)
	}
	if code, _ := status(app, "POST", "/api/backup/host/user", map[string]any{"pool": "tank", "username": "Bad Name", "public_key": "ssh-ed25519 AAAA"}); code != 400 {
		t.Errorf("bad username: %d", code)
	}
	if code, _ := status(app, "POST", "/api/backup/host/user", map[string]any{"pool": "tank", "username": "sam_backup", "public_key": "hello"}); code != 400 {
		t.Errorf("bad key: %d", code)
	}
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGq sam@laptop"
	// The person must say they trust the friend: the sign-in can run zfs as root.
	if code, res := status(app, "POST", "/api/backup/host/user", map[string]any{"pool": "tank", "username": "sam_backup", "name": "Sam",
		"public_key": key}); code != 400 || !strings.Contains(res["error"].(string), "trust") {
		t.Errorf("untrusted buddy: %d %v", code, res)
	}
	code, res := status(app, "POST", "/api/backup/host/user", map[string]any{"pool": "tank", "username": "sam_backup", "name": "Sam",
		"public_key": key, "trusted": true})
	if code != 200 {
		t.Fatalf("buddy user: %d %v", code, res)
	}
	app.Fake.Mu.Lock()
	u := app.Fake.UserEntry("sam_backup")
	app.Fake.Mu.Unlock()
	if u == nil {
		t.Fatal("no buddy account")
	}
	sudo, _ := u["sudo_commands_nopasswd"].([]string)
	if fmt.Sprint(sudo) != "[/usr/sbin/zfs]" || u["password_disabled"] != true || u["smb"] != false {
		t.Errorf("buddy rights: sudo %v, password_disabled %v, smb %v", u["sudo_commands_nopasswd"], u["password_disabled"], u["smb"])
	}
	if k, _ := u["sshpubkey"].(*string); k == nil || *k != "restrict "+key {
		t.Errorf("key not restricted: %v", u["sshpubkey"])
	}
	if u["home"] != "/mnt/tank/openhex-backups/sam_backup" || u["shell"] != "/usr/bin/bash" {
		t.Errorf("home %v shell %v", u["home"], u["shell"])
	}
	app.Get("/api/backup/host", &host)
	if b := host["buddies"].([]any); len(b) != 1 || b[0].(map[string]any)["name"] != "Sam" {
		t.Errorf("buddies: %v", host["buddies"])
	}
	if code, _ := status(app, "POST", "/api/backup/host/user", map[string]any{"pool": "tank", "username": "sam_backup",
		"public_key": key, "trusted": true}); code != 409 {
		t.Errorf("same name twice: %d", code)
	}
}

func TestBuddyPayloadHasNoMoreThanZFS(t *testing.T) {
	p := backup.BuddyUserPayload("sam", "Sam", "tank/openhex-backups", "ssh-ed25519 AAAA x")
	if fmt.Sprint(p["sudo_commands_nopasswd"]) != "[/usr/sbin/zfs]" || len(p["sudo_commands"].([]string)) != 0 {
		t.Errorf("sudo: %v %v", p["sudo_commands_nopasswd"], p["sudo_commands"])
	}
	if p["password_disabled"] != true || p["ssh_password_enabled"] != false || p["smb"] != false || p["home_mode"] != "700" {
		t.Errorf("payload: %v", p)
	}
	if !strings.HasPrefix(p["sshpubkey"].(string), "restrict ssh-ed25519 ") {
		t.Errorf("key options: %v", p["sshpubkey"])
	}
}

func TestBuddySSHMustReallyStart(t *testing.T) {
	app := start(t)
	// TrueNAS answers a failed silent start with a job result of false.
	restore := backup.SetSSHStartResult("false")
	defer restore()
	code, res := status(app, "POST", "/api/backup/host/folder", map[string]any{"pool": "tank"})
	if code != 502 || !strings.Contains(res["error"].(string), "SSH did not start") {
		t.Errorf("failed start not reported: %d %v", code, res)
	}
	restore()
	var out map[string]any
	app.Post("/api/backup/host/folder", map[string]any{"pool": "tank"}, &out)
	if out["ssh"].(map[string]any)["running"] != true {
		t.Errorf("ssh: %v", out)
	}
}

func TestRoutesNeedValidIDs(t *testing.T) {
	app := start(t)
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/backup/plans/abc/run"}, {"PUT", "/api/backup/plans/0"}, {"DELETE", "/api/backup/plans/77"},
		{"DELETE", "/api/backup/connections/77"}, {"GET", "/api/backup/connections/77/datasets"},
	} {
		code, _ := status(app, c.method, c.path, map[string]any{"enabled": true})
		if code == 200 || code >= 500 {
			t.Errorf("%s %s: %d", c.method, c.path, code)
		}
	}
}
