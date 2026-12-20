package system

import (
	"strings"
	"testing"
	"time"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/testkit"
)

func TestPlainAlertWording(t *testing.T) {
	cases := []struct {
		klass, text, want, link, kind string
	}{
		{"NTPHealthCheck", "NTP health check failed - No Active NTP peers: [{'pool.ntp.org': 'No route to host'}]",
			"The NAS can't reach the time server pool.ntp.org, so its clock may drift.", "/system/network", "alert"},
		{"SMART", "Device: /dev/sda [SAT], Temperature 58 Celsius reached critical limit of 55 Celsius (Min/Max 25/58)",
			"Disk sda is too hot (58 °C).", "/storage/disks/sda", "storage"},
		{"SMART", "Device: /dev/sde [SAT], 8 Currently unreadable (pending) sectors.",
			"Disk sde has areas it can't read: it may be starting to fail.", "/storage/disks/sde", "storage"},
		{"VolumeStatus", "Pool tank state is DEGRADED: One or more devices has experienced an unrecoverable error.",
			"Pool tank is degraded: one of its disks has a problem.", "/storage/pools/tank", "storage"},
		{"VolumeStatus", "Pool tank state is FAULTED: One or more devices could not be opened.",
			"Pool tank is offline (faulted), so its files can't be reached.", "/storage/pools/tank", "storage"},
		{"VolumeStatus", "Pool tank state is ONLINE: One or more devices has experienced an error resulting in data corruption. The following devices are affected: sdb (3 errors)",
			"Pool tank found errors in its data.", "/storage/pools/tank", "storage"},
		{"ZpoolCapacityWarning", `Space usage for pool "tank" is 85%. Optimal pool performance requires used space remain below 80%.`,
			"Pool tank is 85% full.", "/storage/pools/tank", "storage"},
		{"ScrubPaused", `Scrub for pool "tank" is paused for more than 8 hours.`, "The health check of pool tank is paused.", "/storage/pools/tank", "storage"},
		{"QuotaWarning", "Quota exceeded on dataset tank/Photos. Used 91.40% (914 GiB of 1000 GiB).",
			"The folder Photos has used 91% of its size limit.", "/shares", "storage"},
		{"CertificateIsExpiring", `Certificate "truenas_default" is expiring within 10 days.`,
			"The certificate truenas_default expires in 10 days.", "/system", "alert"},
		{"CertificateExpired", `Certificate "web" has expired.`, "The certificate web has expired, so browsers will warn when you connect.", "/system", "alert"},
		{"HasUpdate", "A system update is available. Go to System → Update to download and apply the update.",
			"A TrueNAS update is available.", "/system/updates", "update"},
		{"AppUpdate", `An update is available for "jellyfin" application.`, "An update is available for the app jellyfin.", "/apps/installed/jellyfin", "update"},
		{"UPSOnBattery", "UPS ups is on battery power.", "The power is out: the NAS is running on its battery backup (UPS).", "/system/ups", "alert"},
		{"ReplicationFailed", `Replication "Photos to office NAS" failed: ssh: connect to host 192.168.1.80 port 22: No route to host`,
			"The backup plan Photos to office NAS failed.", "/backup", "backup"},
		{"SnapshotFailed", `Snapshot Task For Dataset "tank/Photos" failed: out of space`,
			"Undo points (snapshots) for tank/Photos could not be made.", "/backup", "backup"},
		{"BootPoolStatus", "Boot pool status is DEGRADED: One or more devices are faulted.", "The system disk (boot pool) is degraded.", "/storage", "storage"},
		{"CloudSyncTaskFailed", `Cloud sync task "Offsite" failed.`, "The cloud backup Offsite failed.", "/backup", "backup"},
	}
	for _, c := range cases {
		w := PlainAlert(c.klass, c.text)
		if w.Title != c.want || w.Link != c.link || w.Kind != c.kind {
			t.Errorf("%s:\n got %q %s %s\nwant %q %s %s", c.klass, w.Title, w.Link, w.Kind, c.want, c.link, c.kind)
		}
	}
	// Unknown classes never show raw program output as the headline.
	w := PlainAlert("SomethingNew", "Thing failed: [{'a': 'b'}] and {'c': 1}")
	if strings.ContainsAny(w.Title, "[{'") {
		t.Errorf("raw repr in headline: %q", w.Title)
	}
	if !SameWords("No storage pool is set up yet.", "No storage pools are set up yet.") || SameWords("A TrueNAS update is available.", "NTP health check failed") {
		t.Error("SameWords")
	}
}

func TestJobAndAuditWording(t *testing.T) {
	at := []byte(`{"$date": 1797000000000}`)
	it, ok := JobItem(tnJob{ID: 4, Method: "app.create", State: "SUCCESS", Arguments: []any{map[string]any{"app_name": "jellyfin"}}, TimeFinished: at}, nil)
	if !ok || it.Title != "App jellyfin was installed." || it.Tone != "ok" || it.Link == nil || *it.Link != "/apps/installed/jellyfin" || it.Kind != "app" {
		t.Fatalf("app job: %+v", it)
	}
	msg := "[EFAULT] ssh: connect to host 10.0.0.2 port 22: No route to host"
	it, ok = JobItem(tnJob{ID: 5, Method: "replication.run", State: "FAILED", Arguments: []any{3.0}, Error: &msg, TimeFinished: at}, map[string]string{"replication.run:3": "Offsite"})
	if !ok || it.Title != "Backup plan Offsite failed." || it.Tone != "bad" || !strings.HasPrefix(it.Text, "ssh: connect") {
		t.Fatalf("replication job: %+v", it)
	}
	it, _ = JobItem(tnJob{ID: 6, Method: "replication.run", State: "SUCCESS", Arguments: []any{9.0}, TimeFinished: at}, nil)
	if it.Title != "A backup plan ran." {
		t.Fatalf("unnamed plan: %q", it.Title)
	}
	it, _ = JobItem(tnJob{ID: 7, Method: "app.create", State: "FAILED", TimeFinished: at}, nil)
	if it.Title != "Installing an app failed." || *it.Link != "/apps" {
		t.Fatalf("unnamed app: %q %v", it.Title, *it.Link)
	}
	if _, ok := JobItem(tnJob{ID: 8, Method: "catalog.sync", State: "SUCCESS", TimeFinished: at}, nil); ok {
		t.Fatal("internal jobs are not activity")
	}
	if _, ok := JobItem(tnJob{ID: 9, Method: "pool.create", State: "RUNNING", TimeStarted: at}, nil); ok {
		t.Fatal("running jobs are not activity yet")
	}

	base := float64(1797000000)
	items := AuditItems([]tnAudit{
		{AuditID: "a", MsgTime: base, Username: "pat", Address: "10.0.0.5", Event: "AUTHENTICATION", Success: true},
		{AuditID: "b", MsgTime: base + 600, Username: "pat", Address: "10.0.0.5", Event: "AUTHENTICATION", Success: true},
		{AuditID: "c", MsgTime: base + 700, Username: "root", Address: "10.0.0.9", Event: "AUTHENTICATION", Success: false},
		{AuditID: "d", MsgTime: base + 800, Username: "pat", Event: "METHOD_CALL", Success: true, EventData: map[string]any{"method": "user.create", "description": "Create user sam"}},
		{AuditID: "e", MsgTime: base + 900, Username: "pat", Event: "METHOD_CALL", Success: true, EventData: map[string]any{"method": "app.create", "description": "App: Creating jellyfin"}},
		{AuditID: "f", MsgTime: base + 950, Username: "pat", Event: "METHOD_CALL", Success: true, EventData: map[string]any{"method": "user.query"}},
		{AuditID: "g", MsgTime: base + 1000, Username: "pat", Event: "REBOOT", Success: true},
	})
	var titles []string
	for _, i := range items {
		titles = append(titles, i.Title)
	}
	want := []string{"The NAS restarted.", "Added user sam.", "Someone tried to sign in as root with the wrong details.", "pat signed in."}
	if strings.Join(titles, "|") != strings.Join(want, "|") {
		t.Fatalf("audit items:\n got %q\nwant %q", titles, want)
	}
	if items[2].Tone != "warn" || items[2].Kind != "login" || items[1].Kind != "change" || *items[1].Link != "/people" {
		t.Fatalf("audit tones: %+v", items)
	}
}

func TestMergeActivity(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	alerts := []AlertView{
		{ID: "open-1", Text: "Backup plan X failed.", Kind: "backup", Tone: "bad", When: now.Add(-time.Hour), Details: "Replication \"X\" failed: boom"},
		{ID: "gone-1", Text: "Disk sde has areas it can't read.", Kind: "storage", Tone: "bad", When: now.Add(-48 * time.Hour), Dismissed: true},
		{ID: "gone-2", Text: "The backup plan Y failed.", Kind: "backup", Tone: "bad", When: now.Add(-30 * time.Hour), Dismissed: true},
	}
	failed := func(id string, when time.Time) ActivityItem {
		return ActivityItem{ID: itemID(when, "job", id), Time: when, Kind: "backup", Tone: "bad", Title: "A backup plan failed.", Source: "job"}
	}
	jobs := []ActivityItem{
		failed("1", now.Add(-time.Hour+3*time.Minute)), // the same event as the open alert
		failed("2", now.Add(-30*time.Hour)),            // named by the dismissed alert
		{ID: itemID(now.Add(-2*time.Hour), "job", "3"), Time: now.Add(-2 * time.Hour), Kind: "app", Tone: "ok", Title: "App a was installed.", Source: "job"},
	}
	audit := []ActivityItem{{ID: itemID(now.Add(-10*time.Minute), "audit", "x"), Time: now.Add(-10 * time.Minute), Kind: "login", Tone: "info", Title: "pat signed in.", Source: "audit"}}
	mark := idPrefix(now.Add(-90 * time.Minute))
	items, archived := MergeActivity(alerts, jobs, audit, mark)

	var got []string
	for _, i := range items {
		got = append(got, i.Title)
	}
	want := []string{"pat signed in.", "Backup plan X failed.", "App a was installed.", "The backup plan Y failed."}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("merged:\n got %q\nwant %q", got, want)
	}
	if !items[0].Unread || !items[1].Unread || items[2].Unread || items[3].Unread {
		t.Fatalf("unread marks: %+v", items)
	}
	if !items[1].Open || items[1].AlertID != "open-1" || items[1].Details == "" {
		t.Fatalf("open alert item: %+v", items[1])
	}
	if len(archived) != 2 || archived[0].AlertID != "gone-2" || !archived[0].Archived || archived[0].Unread {
		t.Fatalf("archive: %+v", archived)
	}
	for i := 1; i < len(items); i++ {
		if items[i-1].ID < items[i].ID {
			t.Fatal("not newest first")
		}
	}
}

func TestActivityAPI(t *testing.T) {
	app := testkit.Start(t)
	var a Activity
	app.Get("/api/activity", &a)
	if len(a.Items) < 12 || len(a.Archived) != 2 || len(a.Problems) != 0 {
		t.Fatalf("demo history: %d items, %d archived, problems %v", len(a.Items), len(a.Archived), a.Problems)
	}
	kinds := map[string]bool{}
	for _, i := range a.Items {
		kinds[i.Kind] = true
		if strings.Contains(i.Title, "[{") || strings.Contains(i.Title, ".run") || strings.Contains(i.Title, "pool.create") {
			t.Errorf("not plain: %q", i.Title)
		}
	}
	for _, k := range []string{"alert", "update", "login", "change", "app", "storage", "backup"} {
		if !kinds[k] {
			t.Errorf("no %s items in the demo history", k)
		}
	}
	if a.Unread == 0 || a.Unread == len(a.Items) {
		t.Fatalf("older items start read, recent ones unread: %d of %d", a.Unread, len(a.Items))
	}

	// Paging.
	var p1, p2 Activity
	app.Get("/api/activity?limit=5", &p1)
	if len(p1.Items) != 5 || !p1.More {
		t.Fatalf("page 1: %+v", p1)
	}
	app.Get("/api/activity?limit=5&before="+p1.Items[4].ID, &p2)
	if len(p2.Items) == 0 || p2.Items[0].ID >= p1.Items[4].ID || len(p2.Archived) != 0 {
		t.Fatalf("page 2: %+v", p2)
	}

	// A new event shows as unread; marking read clears it.
	var s ActivitySummary
	app.Post("/api/activity/read", map[string]string{"upto": a.Items[0].ID}, &s)
	if s.Unread != 0 || s.Latest == nil || s.Latest.ID != a.Items[0].ID {
		t.Fatalf("after read: %+v", s)
	}
	withFakeIn(app, func(f *fake.Server) { f.AddAlert("UPSOnBattery", "CRITICAL", "UPS ups is on battery power.") })
	app.Get("/api/activity/summary", &s)
	if s.Unread != 1 || s.Latest == nil || !strings.Contains(s.Latest.Title, "battery backup") || s.Latest.Tone != "bad" {
		t.Fatalf("new alert: %+v", s.Latest)
	}
	// Dismissed alerts move to the archive and back.
	app.Post("/api/system/alerts/"+s.Latest.AlertID+"/dismiss", nil, nil)
	app.Get("/api/activity", &a)
	if len(a.Archived) != 3 || a.Archived[0].AlertID != s.Latest.AlertID {
		t.Fatalf("archive after dismiss: %+v", a.Archived)
	}
	if code := app.Do("POST", "/api/activity/read", map[string]string{"upto": "x"}, nil); code != 400 {
		t.Fatalf("bad id: %d", code)
	}
}

func TestHomeHistoryAndNoDuplicates(t *testing.T) {
	app := testkit.Start(t)
	var hi History
	app.Get("/api/home/history?minutes=60", &hi)
	if hi.Source != "live" || len(hi.CPU) < 60 || len(hi.Mem) < 60 || len(hi.NetIn) < 60 || hi.MemTotal != 32<<30 {
		t.Fatalf("history: %s cpu %d mem %d net %d", hi.Source, len(hi.CPU), len(hi.Mem), len(hi.NetIn))
	}
	span := hi.CPU[len(hi.CPU)-1][0] - hi.CPU[0][0]
	if span < 50*60 || span > 61*60 {
		t.Fatalf("history spans %v seconds", span)
	}
	for _, p := range hi.CPU {
		if p[1] < 0 || p[1] > 100 {
			t.Fatalf("cpu point %v", p)
		}
	}
	withFakeIn(app, func(f *fake.Server) { f.Sys().Fail["reporting.netdata_get_data"] = true })
	app.Get("/api/home/history", &hi)
	if hi.Source != "unavailable" || len(hi.CPU) != 0 {
		t.Fatalf("history without reporting: %+v", hi)
	}

	var h Home
	app.Get("/api/home", &h)
	seen := map[string]bool{}
	for _, a := range h.Attention {
		seen[a.Text] = true
		if strings.Contains(a.Text, "[{") {
			t.Errorf("raw text in attention: %q", a.Text)
		}
	}
	for _, n := range h.Notes {
		if seen[n.Text] {
			t.Errorf("%q shows twice", n.Text)
		}
	}
	if len(h.Notes) == 0 {
		t.Fatal("info alerts go to notes")
	}
	var ntp *Attention
	for i := range h.Attention {
		if h.Attention[i].AlertID != "" {
			ntp = &h.Attention[i]
		}
	}
	if ntp == nil || ntp.Link != "/system/network" || !strings.Contains(ntp.Details, "NTP health check failed") {
		t.Fatalf("NTP attention: %+v", ntp)
	}
	// A SMART temperature alert about the disk already listed as warm shows once.
	withFakeIn(app, func(f *fake.Server) {
		f.AddAlert("SMART", "CRITICAL", "Device: /dev/sdf [SAT], Temperature 52 Celsius reached critical limit of 50 Celsius")
	})
	app.Get("/api/home", &h)
	n := 0
	for _, a := range h.Attention {
		if a.Link == "/storage/disks/sdf" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("disk sdf listed %d times: %+v", n, h.Attention)
	}
}

func withFakeIn(app *testkit.App, fn func(s *fake.Server)) {
	app.Fake.Mu.Lock()
	defer app.Fake.Mu.Unlock()
	fn(app.Fake)
}

func TestQuotaAlertKeepsSpacesInQuotedName(t *testing.T) {
	w := PlainAlert("QuotaWarning", `Quota exceeded on dataset "tank/Time Machine". Used 91.20% (910 GiB of 1 TiB).`)
	if !strings.Contains(w.Title, "Time Machine") {
		t.Fatalf("title lost the name: %q", w.Title)
	}
}
