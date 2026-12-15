package storage_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Aditya190803/openhex/internal/fake"
	_ "github.com/Aditya190803/openhex/internal/features/storage"
	"github.com/Aditya190803/openhex/internal/testkit"
)

type verdict struct {
	Level   string   `json:"level"`
	Title   string   `json:"title"`
	Reasons []string `json:"reasons"`
	Replace bool     `json:"replace"`
}

type member struct {
	Disk    string  `json:"disk"`
	Label   string  `json:"label"`
	Status  string  `json:"status"`
	Verdict verdict `json:"verdict"`
}

type group struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Type    string   `json:"type"`
	CanFail int      `json:"can_fail"`
	Members []member `json:"disks"`
}

type pool struct {
	ID        int      `json:"id"`
	Name      string   `json:"name"`
	Status    string   `json:"status"`
	Health    verdict  `json:"health"`
	Size      int64    `json:"size"`
	Groups    []group  `json:"groups"`
	Spares    []member `json:"spares"`
	LastCheck *string  `json:"last_check"`
	AppsPool  bool     `json:"apps_pool"`
	CanLose   int      `json:"can_lose"`
	Scan      *struct {
		Running bool `json:"running"`
	} `json:"scan"`
	Schedule *struct {
		ID        int    `json:"id"`
		Enabled   bool   `json:"enabled"`
		EveryDays int    `json:"every_days"`
		Day       string `json:"day"`
		Hour      string `json:"hour"`
	} `json:"schedule"`
}

type disk struct {
	Name    string   `json:"name"`
	Pool    string   `json:"pool"`
	Role    string   `json:"role"`
	Unused  bool     `json:"unused"`
	Boot    bool     `json:"boot"`
	Temp    *float64 `json:"temp"`
	Status  string   `json:"status"`
	Verdict verdict  `json:"verdict"`
}

func failCode(t *testing.T, app *testkit.App, method, path string, body any, want int, says string) {
	t.Helper()
	var out struct {
		Error string `json:"error"`
	}
	if code := app.Do(method, path, body, &out); code != want {
		t.Fatalf("%s %s: status %d (%s), want %d", method, path, code, out.Error, want)
	}
	if says != "" && !strings.Contains(out.Error, says) {
		t.Fatalf("%s %s: error %q should mention %q", method, path, out.Error, says)
	}
}

func makePool(t *testing.T, app *testkit.App, name, layout string, disks ...string) pool {
	t.Helper()
	var job map[string]any
	app.Post("/api/storage/pools", map[string]any{"name": name, "layout": layout, "disks": disks}, &job)
	app.WaitJob(job)
	return getPool(t, app, name)
}

func getPool(t *testing.T, app *testkit.App, name string) pool {
	t.Helper()
	var out struct {
		Pool pool `json:"pool"`
	}
	app.Get("/api/storage/pools/"+name, &out)
	return out.Pool
}

func diskByName(t *testing.T, app *testkit.App, name string) disk {
	t.Helper()
	var out struct {
		Disk disk `json:"disk"`
	}
	app.Get("/api/storage/disks/"+name, &out)
	return out.Disk
}

func withFake(app *testkit.App, fn func(s *fake.Server)) {
	app.Fake.Mu.Lock()
	defer app.Fake.Mu.Unlock()
	fn(app.Fake)
}

func TestSetupWizardFlow(t *testing.T) {
	app := testkit.Start(t)
	var setup struct {
		HasPools bool     `json:"has_pools"`
		Selected []string `json:"selected"`
		Name     string   `json:"suggested_name"`
		Disks    []disk   `json:"disks"`
		Advice   struct {
			Options []struct {
				ID          string `json:"id"`
				Recommended bool   `json:"recommended"`
				CanFail     int    `json:"can_fail"`
				Usable      int64  `json:"usable"`
			} `json:"options"`
		} `json:"advice"`
	}
	app.Get("/api/storage/setup", &setup)
	if setup.HasPools || len(setup.Selected) != 6 || setup.Name != "storage" || len(setup.Disks) != 6 {
		t.Fatalf("setup: %+v", setup)
	}
	best := setup.Advice.Options[0]
	if best.ID != "raidz2" || !best.Recommended || best.CanFail != 2 || best.Usable != 16*fake.TiB {
		t.Fatalf("six 4 TB disks should suggest RAIDZ2: %+v", best)
	}

	var adv struct {
		Options []struct {
			ID string `json:"id"`
		} `json:"options"`
		Warnings []string `json:"warnings"`
	}
	app.Post("/api/storage/layouts", map[string]any{"disks": []string{"sda", "sdb"}}, &adv)
	if adv.Options[0].ID != "mirror" {
		t.Fatalf("two disks: %+v", adv)
	}
	app.Post("/api/storage/layouts", map[string]any{"disks": []string{}}, &adv)
	if len(adv.Options) != 0 {
		t.Fatalf("no disks: %+v", adv)
	}
	failCode(t, app, "POST", "/api/storage/layouts", map[string]any{"disks": []string{"nvme0n1"}}, 400, "in use")
	failCode(t, app, "POST", "/api/storage/layouts", map[string]any{"disks": []string{"sdx"}}, 400, "no disk")

	// Bad input is refused before TrueNAS sees it.
	failCode(t, app, "POST", "/api/storage/pools", map[string]any{"name": "my pool", "layout": "mirror", "disks": []string{"sda", "sdb"}}, 400, "no spaces")
	failCode(t, app, "POST", "/api/storage/pools", map[string]any{"name": "mirror", "layout": "mirror", "disks": []string{"sda", "sdb"}}, 400, "reserved")
	failCode(t, app, "POST", "/api/storage/pools", map[string]any{"name": "tank", "layout": "raidz2", "disks": []string{"sda", "sdb"}}, 400, "layout")
	failCode(t, app, "POST", "/api/storage/pools", map[string]any{"name": "tank", "layout": "mirror", "disks": []string{"sda", "sda"}}, 400, "twice")
	failCode(t, app, "POST", "/api/storage/pools", map[string]any{"name": "tank", "layout": "mirror", "disks": []string{}}, 400, "at least one")

	p := makePool(t, app, "storage", "raidz2", setup.Selected...)
	// The demo's warm disk (sdf) is in it, so the pool asks for attention.
	if p.Status != "ONLINE" || p.Health.Level != "attention" || !strings.Contains(strings.Join(p.Health.Reasons, " "), "sdf: Running warm") || len(p.Groups) != 1 || p.Groups[0].Type != "RAIDZ2" || p.CanLose != 2 {
		t.Fatalf("new pool: %+v", p)
	}
	failCode(t, app, "POST", "/api/storage/pools", map[string]any{"name": "storage", "layout": "stripe", "disks": []string{"sda"}}, 400, "already")

	// Apps pool: set once, then left alone.
	var job map[string]any
	app.Post("/api/storage/apps-pool", map[string]any{"pool": "storage"}, &job)
	app.WaitJob(job)
	var again map[string]any
	app.Post("/api/storage/apps-pool", map[string]any{"pool": "storage"}, &again)
	if again["skipped"] != true {
		t.Fatalf("second apps pool call should be skipped: %v", again)
	}
	failCode(t, app, "POST", "/api/storage/apps-pool", map[string]any{"pool": "nope"}, 404, "no pool")
	if p := getPool(t, app, "storage"); !p.AppsPool {
		t.Fatal("apps pool not marked")
	}
	app.Get("/api/storage/setup", &setup)
	if !setup.HasPools || len(setup.Disks) != 0 || len(setup.Advice.Options) != 0 || setup.Name != "storage2" {
		t.Fatalf("after setup: %+v", setup)
	}
}

func TestPoolsAndDisks(t *testing.T) {
	app := testkit.Start(t)
	var pools []pool
	app.Get("/api/storage/pools", &pools)
	if len(pools) != 0 {
		t.Fatalf("want no pools, got %v", pools)
	}
	makePool(t, app, "tank", "raidz1", "sda", "sdb", "sdc", "sdd")
	app.Get("/api/storage/pools", &pools)
	if len(pools) != 1 || pools[0].Schedule == nil || pools[0].Schedule.EveryDays != 35 || !pools[0].Schedule.Enabled {
		t.Fatalf("pools: %+v", pools)
	}
	if !strings.Contains(strings.Join(pools[0].Health.Reasons, " "), "No integrity check") {
		t.Errorf("new pool should say it was never checked: %v", pools[0].Health.Reasons)
	}

	var disks []disk
	app.Get("/api/storage/disks", &disks)
	byName := map[string]disk{}
	for _, d := range disks {
		byName[d.Name] = d
	}
	if d := byName["sda"]; d.Pool != "tank" || d.Role != "data" || d.Unused || d.Status != "ONLINE" || d.Verdict.Level != "good" {
		t.Errorf("sda: %+v", d)
	}
	if d := byName["sdf"]; !d.Unused || d.Verdict.Level != "attention" || d.Temp == nil || *d.Temp != 52 {
		t.Errorf("sdf is the warm demo disk: %+v", d)
	}
	if d := byName["nvme0n1"]; !d.Boot || d.Unused || d.Role != "boot" {
		t.Errorf("boot disk: %+v", d)
	}

	var detail struct {
		Disk   disk           `json:"disk"`
		Member member         `json:"member"`
		Pool   pool           `json:"pool"`
		Smart  map[string]any `json:"smart"`
	}
	app.Get("/api/storage/disks/sdb", &detail)
	if detail.Disk.Pool != "tank" || detail.Member.Disk != "sdb" || detail.Pool.Name != "tank" || detail.Smart["supported"] != false {
		t.Fatalf("disk detail: %+v", detail)
	}
	failCode(t, app, "GET", "/api/storage/disks/sdzz", nil, 404, "no disk")
	failCode(t, app, "GET", "/api/storage/pools/nope", nil, 404, "no pool")
	// TrueNAS 25.10 and 27 have no SMART API: the route says so plainly.
	failCode(t, app, "POST", "/api/storage/disks/sda/smart-test", map[string]any{}, 501, "self-tests")
	failCode(t, app, "POST", "/api/storage/disks/sdzz/smart-test", map[string]any{}, 404, "")

	// A hot disk inside a pool makes the pool need attention.
	withFake(app, func(s *fake.Server) { s.FindDisk("sdb").Temp = 60 })
	p := getPool(t, app, "tank")
	if p.Health.Level != "attention" || !strings.Contains(strings.Join(p.Health.Reasons, " "), "sdb") {
		t.Fatalf("hot disk in pool: %+v", p.Health)
	}

	var boot pool
	app.Get("/api/storage/boot", &boot)
	if boot.Name != "boot-pool" || boot.Status != "ONLINE" || len(boot.Groups) != 1 || boot.Groups[0].Members[0].Disk != "nvme0n1" || boot.LastCheck == nil {
		t.Fatalf("boot: %+v", boot)
	}
}

func TestIntegrityCheck(t *testing.T) {
	app := testkit.Start(t)
	makePool(t, app, "tank", "mirror", "sda", "sdb")
	var out map[string]any

	// TrueNAS 25.10: zpool.scrub.run does not exist, pool.scrub is used.
	app.Post("/api/storage/pools/tank/scrub", map[string]any{"action": "start"}, &out)
	if out["started"] != true {
		t.Fatalf("start: %v", out)
	}
	waitFor(t, func() bool { return getPool(t, app, "tank").LastCheck != nil })
	if !usedMethod(app, "pool.scrub") {
		t.Fatal("25.10 should fall back to pool.scrub")
	}

	// TrueNAS 27: zpool.scrub.run.
	withFake(app, func(s *fake.Server) { s.Version = "TrueNAS-27.0.1"; s.JobDelay = 300 * time.Millisecond })
	app.Post("/api/storage/pools/tank/scrub", map[string]any{}, &out)
	if !usedMethod(app, "zpool.scrub.run") {
		t.Fatal("27 should use zpool.scrub.run")
	}
	if p := getPool(t, app, "tank"); p.Scan == nil || !p.Scan.Running {
		t.Fatalf("check should be running: %+v", p.Scan)
	}
	failCode(t, app, "POST", "/api/storage/pools/tank/scrub", map[string]any{"action": "start"}, 409, "already running")
	app.Post("/api/storage/pools/tank/scrub", map[string]any{"action": "stop"}, &out)
	if out["stopped"] != true {
		t.Fatalf("stop: %v", out)
	}
	if p := getPool(t, app, "tank"); p.Scan != nil && p.Scan.Running {
		t.Fatal("check should have stopped")
	}
	failCode(t, app, "POST", "/api/storage/pools/tank/scrub", map[string]any{"action": "dance"}, 400, "Unknown")
	failCode(t, app, "POST", "/api/storage/pools/nope/scrub", map[string]any{}, 404, "")

	// Schedule.
	var sched map[string]any
	app.Put("/api/storage/pools/tank/schedule", map[string]any{"enabled": true, "every_days": 7, "day": "3", "hour": "2"}, &sched)
	p := getPool(t, app, "tank")
	if p.Schedule == nil || p.Schedule.EveryDays != 7 || p.Schedule.Day != "3" || p.Schedule.Hour != "02" {
		t.Fatalf("schedule: %+v", p.Schedule)
	}
	app.Put("/api/storage/pools/tank/schedule", map[string]any{"enabled": false, "every_days": 35, "day": "*", "hour": "0"}, nil)
	if p := getPool(t, app, "tank"); p.Schedule.Enabled || p.Schedule.Day != "*" {
		t.Fatalf("schedule off: %+v", p.Schedule)
	}
	failCode(t, app, "PUT", "/api/storage/pools/tank/schedule", map[string]any{"enabled": true, "every_days": 0, "day": "7", "hour": "0"}, 400, "how often")
	failCode(t, app, "PUT", "/api/storage/pools/tank/schedule", map[string]any{"enabled": true, "every_days": 7, "day": "9", "hour": "0"}, 400, "day")
	failCode(t, app, "PUT", "/api/storage/pools/tank/schedule", map[string]any{"enabled": true, "every_days": 7, "day": "1", "hour": "25"}, 400, "hour")
	// A pool without a schedule gets one created.
	if _, err := app.Fake.Call(&fake.Session{User: "x"}, "pool.scrub.delete", []json.RawMessage{json.RawMessage(fmt.Sprint(p.Schedule.ID))}); err != nil {
		t.Fatal(err)
	}
	if p := getPool(t, app, "tank"); p.Schedule != nil {
		t.Fatalf("schedule should be gone: %+v", p.Schedule)
	}
	app.Put("/api/storage/pools/tank/schedule", map[string]any{"enabled": true, "every_days": 14, "day": "7", "hour": "3"}, nil)
	if p := getPool(t, app, "tank"); p.Schedule == nil || p.Schedule.EveryDays != 14 {
		t.Fatalf("schedule recreated: %+v", p.Schedule)
	}
}

func TestReplaceFailedDisk(t *testing.T) {
	app := testkit.Start(t)
	makePool(t, app, "tank", "raidz1", "sda", "sdb", "sdc")
	withFake(app, func(s *fake.Server) { s.FindDisk("sdb").Faulted = true })

	p := getPool(t, app, "tank")
	if p.Status != "DEGRADED" || p.Health.Level != "attention" || p.CanLose != 0 || !strings.Contains(strings.Join(p.Health.Reasons, " "), "Replace the disk soon") {
		t.Fatalf("degraded pool: %+v", p)
	}
	var bad member
	for _, m := range p.Groups[0].Members {
		if m.Disk == "sdb" {
			bad = m
		}
	}
	if !bad.Verdict.Replace || bad.Verdict.Level != "failing" {
		t.Fatalf("faulted member: %+v", bad)
	}
	if d := diskByName(t, app, "sdb"); d.Verdict.Level != "failing" {
		t.Fatalf("faulted disk: %+v", d)
	}

	failCode(t, app, "POST", "/api/storage/pools/tank/replace", map[string]any{"member": "sdz", "disk": "sdd"}, 400, "not part")
	failCode(t, app, "POST", "/api/storage/pools/tank/replace", map[string]any{"member": bad.Label, "disk": "sda"}, 400, "in use")
	withFake(app, func(s *fake.Server) { s.FindDisk("sdd").Size = 1 << 40 })
	failCode(t, app, "POST", "/api/storage/pools/tank/replace", map[string]any{"member": bad.Label, "disk": "sdd"}, 400, "too small")

	var job map[string]any
	app.Post("/api/storage/pools/tank/replace", map[string]any{"member": bad.Label, "disk": "sde"}, &job)
	app.WaitJob(job)
	p = getPool(t, app, "tank")
	if p.Status != "ONLINE" || p.Health.Level != "good" {
		t.Fatalf("after replace: %+v", p)
	}
	var disks []disk
	app.Get("/api/storage/disks", &disks)
	for _, d := range disks {
		if d.Name == "sdb" {
			t.Fatal("the broken disk should have been pulled out")
		}
		if d.Name == "sde" && d.Pool != "tank" {
			t.Fatalf("sde should be in tank: %+v", d)
		}
	}
}

func TestGrowAndSpares(t *testing.T) {
	app := testkit.Start(t)
	makePool(t, app, "tank", "raidz1", "sda", "sdb", "sdc")
	var grow struct {
		Options []struct {
			ID     string   `json:"id"`
			Disks  []string `json:"disks"`
			Target string   `json:"target"`
			Gain   int64    `json:"gain"`
		} `json:"options"`
	}
	app.Get("/api/storage/pools/tank/grow", &grow)
	if len(grow.Options) != 2 || grow.Options[0].ID != "add-group" || grow.Options[1].ID != "expand" {
		t.Fatalf("grow options: %+v", grow)
	}

	// Widen the RAIDZ group by one disk (RAIDZ expansion).
	before := getPool(t, app, "tank").Size
	var job map[string]any
	app.Post("/api/storage/pools/tank/grow", map[string]any{"id": "expand", "disks": []string{"sdd"}, "target": grow.Options[1].Target}, &job)
	app.WaitJob(job)
	p := getPool(t, app, "tank")
	if len(p.Groups[0].Members) != 4 || p.Size <= before {
		t.Fatalf("after expand: %+v", p)
	}

	// Now a new group needs 4 disks; only 2 are left.
	failCode(t, app, "POST", "/api/storage/pools/tank/grow", map[string]any{"id": "add-group", "disks": []string{"sde", "sdf"}}, 400, "exactly 4")
	failCode(t, app, "POST", "/api/storage/pools/tank/grow", map[string]any{"id": "expand", "disks": []string{"sde"}, "target": "nope"}, 400, "not part")
	failCode(t, app, "POST", "/api/storage/pools/tank/grow", map[string]any{"id": "expand", "disks": []string{"sda"}, "target": p.Groups[0].Label}, 400, "in use")
	failCode(t, app, "POST", "/api/storage/pools/tank/grow", map[string]any{"id": "mirror", "disks": []string{"sde"}, "target": p.Groups[0].Label}, 400, "Only single disks")
	failCode(t, app, "POST", "/api/storage/pools/tank/grow", map[string]any{"id": "magic", "disks": []string{"sde"}}, 400, "how to grow")

	// Hot spare: add, refuse duplicates, remove.
	app.Post("/api/storage/pools/tank/spares", map[string]any{"disk": "sde"}, &job)
	app.WaitJob(job)
	if p := getPool(t, app, "tank"); len(p.Spares) != 1 || p.Spares[0].Disk != "sde" || p.Spares[0].Verdict.Level != "good" {
		t.Fatalf("spares: %+v", p.Spares)
	}
	if d := diskByName(t, app, "sde"); d.Role != "spare" || d.Pool != "tank" {
		t.Fatalf("spare disk: %+v", d)
	}
	failCode(t, app, "POST", "/api/storage/pools/tank/spares", map[string]any{"disk": "sde"}, 400, "in use")
	app.Delete("/api/storage/pools/tank/spares/sde", nil, &job)
	app.WaitJob(job)
	if p := getPool(t, app, "tank"); len(p.Spares) != 0 {
		t.Fatalf("spare not removed: %+v", p.Spares)
	}
	failCode(t, app, "DELETE", "/api/storage/pools/tank/spares/sda", nil, 404, "not a spare")

	// Add a whole disk group to a mirror pool, and protect a single disk.
	app2 := testkit.Start(t)
	makePool(t, app2, "pair", "mirror", "sda", "sdb")
	app2.Post("/api/storage/pools/pair/grow", map[string]any{"id": "add-group", "disks": []string{"sdc", "sdd"}}, &job)
	app2.WaitJob(job)
	if p := getPool(t, app2, "pair"); len(p.Groups) != 2 || p.Groups[1].Type != "MIRROR" {
		t.Fatalf("pair after add-group: %+v", p.Groups)
	}
	single := makePool(t, app2, "single", "stripe", "sde")
	if single.Health.Level != "good" || single.CanLose != 0 {
		t.Fatalf("single: %+v", single)
	}
	app2.Post("/api/storage/pools/single/grow", map[string]any{"id": "mirror", "disks": []string{"sdf"}, "target": single.Groups[0].Label}, &job)
	app2.WaitJob(job)
	if p := getPool(t, app2, "single"); len(p.Groups) != 1 || p.Groups[0].Type != "MIRROR" || p.CanLose != 1 {
		t.Fatalf("single after mirror: %+v", p.Groups)
	}

	// A degraded pool is not grown.
	withFake(app2, func(s *fake.Server) { s.FindDisk("sda").Faulted = true })
	failCode(t, app2, "POST", "/api/storage/pools/pair/grow", map[string]any{"id": "add-group", "disks": []string{"sdc", "sdd"}}, 409, "Fix")
}

func TestExportImportDestroy(t *testing.T) {
	app := testkit.Start(t)
	makePool(t, app, "tank", "mirror", "sda", "sdb")
	var job map[string]any
	app.Post("/api/storage/apps-pool", map[string]any{"pool": "tank"}, &job)
	app.WaitJob(job)

	failCode(t, app, "POST", "/api/storage/pools/tank/export", map[string]any{"confirm": "tan"}, 400, "Type the pool name")
	app.Post("/api/storage/pools/tank/export", map[string]any{"confirm": "tank"}, &job)
	app.WaitJob(job)
	var pools []pool
	app.Get("/api/storage/pools", &pools)
	if len(pools) != 0 {
		t.Fatalf("pool still there: %v", pools)
	}

	app.Post("/api/storage/import/find", map[string]any{}, &job)
	found := app.WaitJob(job)
	list, _ := found["result"].([]any)
	if len(list) != 1 {
		t.Fatalf("import_find: %v", found)
	}
	guid, _ := list[0].(map[string]any)["guid"].(string)
	failCode(t, app, "POST", "/api/storage/import", map[string]any{"guid": ""}, 400, "Pick a pool")
	failCode(t, app, "POST", "/api/storage/import", map[string]any{"guid": guid, "name": "bad name"}, 400, "no spaces")
	app.Post("/api/storage/import", map[string]any{"guid": guid, "name": "back"}, &job)
	app.WaitJob(job)
	p := getPool(t, app, "back")
	if p.Status != "ONLINE" || len(p.Groups) != 1 {
		t.Fatalf("imported: %+v", p)
	}

	failCode(t, app, "POST", "/api/storage/pools/back/export", map[string]any{"destroy": true, "confirm": "tank"}, 400, "back")
	app.Post("/api/storage/pools/back/export", map[string]any{"destroy": true, "confirm": "back"}, &job)
	app.WaitJob(job)
	app.Post("/api/storage/import/find", map[string]any{}, &job)
	found = app.WaitJob(job)
	if list, _ := found["result"].([]any); len(list) != 0 {
		t.Fatalf("destroyed pool should not be importable: %v", found)
	}
	if d := diskByName(t, app, "sda"); !d.Unused {
		t.Fatalf("disk should be free after destroy: %+v", d)
	}
}

func TestWipeDisk(t *testing.T) {
	app := testkit.Start(t)
	makePool(t, app, "tank", "mirror", "sda", "sdb")
	failCode(t, app, "POST", "/api/storage/disks/sda/wipe", map[string]any{"confirm": "sda"}, 409, "part of pool tank")
	failCode(t, app, "POST", "/api/storage/disks/nvme0n1/wipe", map[string]any{"confirm": "nvme0n1"}, 409, "boot-pool")
	failCode(t, app, "POST", "/api/storage/disks/sdc/wipe", map[string]any{"confirm": "sdd"}, 400, "Type the disk name")
	failCode(t, app, "POST", "/api/storage/disks/sdc/wipe", map[string]any{"confirm": "sdc", "mode": "SHRED"}, 400, "mode")
	failCode(t, app, "POST", "/api/storage/disks/sdzz/wipe", map[string]any{"confirm": "sdzz"}, 404, "")
	var job map[string]any
	app.Post("/api/storage/disks/sdc/wipe", map[string]any{"confirm": "sdc", "mode": "QUICK"}, &job)
	app.WaitJob(job)

	// Wiping a disk of a disconnected pool means it can't come back.
	app.Post("/api/storage/pools/tank/export", map[string]any{"confirm": "tank"}, &job)
	app.WaitJob(job)
	app.Post("/api/storage/disks/sda/wipe", map[string]any{"confirm": "sda"}, &job)
	app.WaitJob(job)
	app.Post("/api/storage/import/find", map[string]any{}, &job)
	if list, _ := app.WaitJob(job)["result"].([]any); len(list) != 0 {
		t.Fatalf("wiped pool still importable: %v", list)
	}
}

func usedMethod(app *testkit.App, method string) bool {
	app.Fake.Mu.Lock()
	defer app.Fake.Mu.Unlock()
	for _, j := range app.Fake.Jobs {
		if j.Method == method {
			return true
		}
	}
	return false
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("timed out")
}
