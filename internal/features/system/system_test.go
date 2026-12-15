package system_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/features/system"
	"github.com/Aditya190803/openhex/internal/testkit"
	"github.com/Aditya190803/openhex/internal/web"
)

func withFake(app *testkit.App, fn func(s *fake.Server)) {
	app.Fake.Mu.Lock()
	defer app.Fake.Mu.Unlock()
	fn(app.Fake)
}

func addPool(app *testkit.App) {
	withFake(app, func(s *fake.Server) {
		p := &fake.Pool{ID: s.NextID("pool"), Name: "tank", Data: []fake.Vdev{{Type: "MIRROR", Disks: []string{"sda", "sdb"}}}, Scrubbed: time.Now().Add(-48 * time.Hour)}
		s.Pools = append(s.Pools, p)
		for _, n := range []string{"sda", "sdb"} {
			name := "tank"
			s.FindDisk(n).Pool = &name
		}
	})
}

func TestHome(t *testing.T) {
	app := testkit.Start(t)
	var h system.Home
	app.Get("/api/home", &h)
	if !h.SetupNeeded || len(h.Pools) != 0 {
		t.Fatalf("demo has no pools, so setup is needed: %+v", h)
	}
	if h.Facts.Hostname != "truenas" || h.Facts.Version != "25.10.9" || h.Facts.Address != "192.168.1.50" {
		t.Fatalf("facts: %+v", h.Facts)
	}
	// The warm disk (sdf, 52 °C) and the NTP warning.
	if h.Headline != "2 things need your attention" || len(h.Attention) != 2 {
		t.Fatalf("headline %q attention %+v", h.Headline, h.Attention)
	}
	if h.Disks == nil || h.Disks.Warmest != "sdf" || len(h.Disks.Warm) != 1 {
		t.Fatalf("disks: %+v", h.Disks)
	}
	if h.Apps == nil || h.VMs == nil {
		t.Fatalf("apps and VMs should count (as zero if TrueNAS lacks them): %+v %+v", h.Apps, h.VMs)
	}
	if h.Stats == nil || h.Stats.CPU == nil || h.Stats.Source != "live" {
		t.Fatalf("stats: %+v", h.Stats)
	}
	if len(h.Network) != 2 || !h.Network[0].Link || h.Network[0].Speed != "1 Gb/s" || h.Network[1].Link {
		t.Fatalf("network: %+v", h.Network)
	}
	if len(h.Problems) != 0 {
		t.Fatalf("problems: %v", h.Problems)
	}
	if h.UPS != nil {
		t.Fatalf("no UPS is set up: %+v", h.UPS)
	}
}

func TestHomePools(t *testing.T) {
	app := testkit.Start(t)
	addPool(app)
	var h system.Home
	app.Get("/api/home", &h)
	if h.SetupNeeded || len(h.Pools) != 1 || h.Pools[0].Size <= 0 || h.Pools[0].Health.Level != "good" {
		t.Fatalf("pools: %+v", h.Pools)
	}
	withFake(app, func(s *fake.Server) { s.FindDisk("sda").Faulted = true })
	app.Get("/api/home", &h)
	if h.Pools[0].Status != "DEGRADED" || h.Pools[0].Health.Level != "attention" {
		t.Fatalf("degraded pool: %+v", h.Pools[0])
	}
	found := false
	for _, a := range h.Attention {
		if a.Link == "/storage/pools/tank" && strings.Contains(a.Text, "one more failure") {
			found = true
		}
	}
	if !found || h.Headline != "3 things need your attention" {
		t.Fatalf("attention %q %+v", h.Headline, h.Attention)
	}
}

func TestHomePartialFailure(t *testing.T) {
	app := testkit.Start(t)
	withFake(app, func(s *fake.Server) {
		s.Sys().Fail["interface.query"] = true
		s.Sys().Fail["reporting.netdata_get_data"] = true
	})
	var h system.Home
	app.Get("/api/home", &h)
	if len(h.Problems) != 1 || h.Problems[0] != "Network" {
		t.Fatalf("problems: %v", h.Problems)
	}
	if h.Facts.Hostname != "truenas" || !h.SetupNeeded || len(h.Alerts) == 0 {
		t.Fatalf("the rest should still be there: %+v", h)
	}
	if h.Stats == nil || h.Stats.Source != "estimate" || h.Stats.CPU == nil {
		t.Fatalf("stats should fall back to an estimate: %+v", h.Stats)
	}
	var st system.Stats
	app.Get("/api/home/stats", &st)
	if st.Source != "estimate" {
		t.Fatalf("stats: %+v", st)
	}
}

func TestStats(t *testing.T) {
	app := testkit.Start(t)
	var st system.Stats
	app.Get("/api/home/stats", &st)
	if st.CPU == nil || *st.CPU <= 0 || st.MemUsed == nil || *st.MemUsed <= 0 || st.MemTotal != 32<<30 {
		t.Fatalf("stats: %+v", st)
	}
	if st.NetIn == nil || *st.NetIn <= 0 || st.NetOut == nil || st.Source != "live" {
		t.Fatalf("network stats: %+v", st)
	}
}

func TestGeneral(t *testing.T) {
	app := testkit.Start(t)
	var g struct {
		Hostname  string `json:"hostname"`
		Timezone  string `json:"timezone"`
		Timezones []struct {
			ID string `json:"id"`
		} `json:"timezones"`
	}
	app.Get("/api/system/general", &g)
	if g.Hostname != "truenas" || g.Timezone != "Etc/UTC" || len(g.Timezones) < 10 {
		t.Fatalf("general: %+v", g)
	}
	app.Put("/api/system/general", map[string]string{"hostname": "home-nas", "timezone": "Europe/Berlin"}, &g)
	if g.Hostname != "home-nas" || g.Timezone != "Europe/Berlin" {
		t.Fatalf("after update: %+v", g)
	}
	for _, bad := range []map[string]string{{"hostname": "my nas"}, {"hostname": "nas.local"}, {"hostname": "-nas"}, {"hostname": ""}, {"timezone": "Mars/Base"}} {
		var e map[string]string
		if code := app.Do("PUT", "/api/system/general", bad, &e); code != 400 || e["error"] == "" {
			t.Fatalf("%v: want 400, got %d %v", bad, code, e)
		}
	}
	if msg := system.ValidateHostname("123"); msg == "" {
		t.Fatal("all-digit names should be refused")
	}
}

type netView struct {
	Ports []struct {
		Name      string   `json:"name"`
		DHCP      bool     `json:"dhcp"`
		Fixed     []string `json:"fixed"`
		Addresses []string `json:"addresses"`
		OpenHex   bool     `json:"openhex"`
	} `json:"ports"`
	Gateway   string          `json:"gateway"`
	DNS       []string        `json:"dns"`
	OpenHexIP string          `json:"openhex_ip"`
	Pending   *map[string]int `json:"pending"`
}

func (n netView) port(name string) (dhcp bool, fixed []string) {
	for _, p := range n.Ports {
		if p.Name == name {
			return p.DHCP, p.Fixed
		}
	}
	return false, nil
}

func TestNetworkFixedAndKeep(t *testing.T) {
	app := testkit.Start(t)
	var n netView
	app.Get("/api/system/network", &n)
	if n.OpenHexIP != "192.168.1.50" || len(n.Ports) != 2 || !n.Ports[0].OpenHex || n.Gateway != "192.168.1.1" || n.Pending != nil {
		t.Fatalf("network: %+v", n)
	}
	// Moving the address OpenHex uses would always be undone: refuse it.
	var e map[string]string
	if code := app.Do("PUT", "/api/system/network/interfaces/eno1", map[string]any{"mode": "fixed", "address": "192.168.1.60/24", "gateway": "192.168.1.1"}, &e); code != 400 || !strings.Contains(e["error"], "loses contact") {
		t.Fatalf("want refusal, got %d %v", code, e)
	}
	var r map[string]any
	app.Put("/api/system/network/interfaces/eno1", map[string]any{"mode": "fixed", "address": "192.168.1.50", "prefix": 24, "gateway": "192.168.1.1", "dns": []string{"1.1.1.1", ""}}, &r)
	if r["pending"] != true {
		t.Fatalf("reply: %v", r)
	}
	app.Get("/api/system/network", &n)
	if n.Pending == nil || (*n.Pending)["seconds"] <= 0 {
		t.Fatalf("change should wait for a check-in: %+v", n.Pending)
	}
	if dhcp, fixed := n.port("eno1"); dhcp || len(fixed) != 1 || fixed[0] != "192.168.1.50/24" {
		t.Fatalf("eno1: dhcp=%v fixed=%v", dhcp, fixed)
	}
	if n.Gateway != "192.168.1.1" || len(n.DNS) != 1 || n.DNS[0] != "1.1.1.1" {
		t.Fatalf("gateway/dns: %+v", n)
	}
	// A second change while one is being tested is refused.
	if code := app.Do("PUT", "/api/system/network/interfaces/eno2", map[string]any{"mode": "dhcp"}, &e); code != 409 {
		t.Fatalf("want 409, got %d", code)
	}
	app.Post("/api/system/network/keep", nil, &r)
	app.Get("/api/system/network", &n)
	if n.Pending != nil {
		t.Fatalf("kept change should no longer wait: %+v", n.Pending)
	}
	if code := app.Do("POST", "/api/system/network/keep", nil, &e); code != 409 {
		t.Fatalf("keep with nothing waiting: %d", code)
	}
	// Back to DHCP.
	app.Put("/api/system/network/interfaces/eno1", map[string]any{"mode": "dhcp"}, &r)
	app.Post("/api/system/network/keep", nil, &r)
	app.Get("/api/system/network", &n)
	if dhcp, fixed := n.port("eno1"); !dhcp || len(fixed) != 0 {
		t.Fatalf("eno1 back on DHCP: dhcp=%v fixed=%v", dhcp, fixed)
	}
}

func TestNetworkUndoAndRollback(t *testing.T) {
	app := testkit.Start(t)
	body := map[string]any{"mode": "fixed", "address": "10.0.0.5/24", "gateway": "10.0.0.1"}
	var r map[string]any
	var n netView
	app.Put("/api/system/network/interfaces/eno2", body, &r)
	if _, fixed := func() (bool, []string) { app.Get("/api/system/network", &n); return n.port("eno2") }(); len(fixed) != 1 {
		t.Fatalf("eno2 should have the new address while testing: %v", fixed)
	}
	app.Post("/api/system/network/undo", nil, &r)
	app.Get("/api/system/network", &n)
	if _, fixed := n.port("eno2"); len(fixed) != 0 || n.Pending != nil {
		t.Fatalf("undo: fixed=%v pending=%v", fixed, n.Pending)
	}

	// Nobody checks in: TrueNAS puts the old settings back by itself.
	old := system.CheckinSeconds
	system.CheckinSeconds = 1
	defer func() { system.CheckinSeconds = old }()
	app.Put("/api/system/network/interfaces/eno2", body, &r)
	time.Sleep(1500 * time.Millisecond)
	app.Get("/api/system/network", &n)
	if _, fixed := n.port("eno2"); len(fixed) != 0 || n.Pending != nil {
		t.Fatalf("automatic rollback: fixed=%v pending=%v", fixed, n.Pending)
	}
	var e map[string]string
	if code := app.Do("PUT", "/api/system/network/interfaces/eth9", map[string]any{"mode": "dhcp"}, &e); code != 404 {
		t.Fatalf("unknown port: %d", code)
	}
}

func TestParseFixed(t *testing.T) {
	ok := []struct {
		addr   string
		prefix int
		gw     string
	}{{"192.168.1.20", 24, "192.168.1.1"}, {"10.1.2.3/16", 0, "10.1.0.1"}}
	for _, c := range ok {
		if _, err := system.ParseFixed(c.addr, c.prefix, c.gw, nil); err != nil {
			t.Errorf("%v: %v", c, err)
		}
	}
	bad := []struct {
		addr   string
		prefix int
		gw     string
		dns    []string
	}{
		{"192.168.1.20", 24, "192.168.2.1", nil}, // gateway elsewhere
		{"192.168.1.0", 24, "192.168.1.1", nil},  // network address
		{"192.168.1.255", 24, "192.168.1.1", nil},
		{"192.168.1.20", 31, "192.168.1.21", nil},
		{"fe80::1", 64, "fe80::2", nil},
		{"192.168.1.20", 24, "192.168.1.20", nil},
		{"192.168.1.20", 24, "192.168.1.1", []string{"dns.google"}},
		{"192.168.1.20", 24, "192.168.1.1", []string{"1.1.1.1", "1.0.0.1", "8.8.8.8", "8.8.4.4"}},
		{"banana", 24, "192.168.1.1", nil},
	}
	for _, c := range bad {
		if _, err := system.ParseFixed(c.addr, c.prefix, c.gw, c.dns); err == nil {
			t.Errorf("%v should be refused", c)
		}
	}
}

func TestUpdates(t *testing.T) {
	app := testkit.Start(t)
	var u map[string]any
	app.Get("/api/system/update", &u)
	if u["current"] != "25.10.9" {
		t.Fatalf("update: %v", u)
	}
	var chk system.UpdateCheck
	app.Post("/api/system/update/check", nil, &chk)
	if chk.State != "available" || chk.Version != "25.10.10" || !strings.HasPrefix(chk.NotesURL, "https://") {
		t.Fatalf("check: %+v", chk)
	}
	withFake(app, func(s *fake.Server) { s.Sys().UpdateOffline = true })
	app.Post("/api/system/update/check", nil, &chk)
	if chk.State != "offline" || !strings.Contains(chk.Message, "could not reach") {
		t.Fatalf("offline: %+v", chk)
	}
	withFake(app, func(s *fake.Server) { s.Sys().UpdateOffline = false })
	var job map[string]any
	app.Post("/api/system/update/install", map[string]bool{"restart": false}, &job)
	app.WaitJob(job)
	app.Post("/api/system/update/check", nil, &chk)
	if chk.State != "restart" {
		t.Fatalf("after install without restart: %+v", chk)
	}
	app.Post("/api/system/power", map[string]string{"action": "restart"}, nil)
	waitFor(t, func() bool {
		app.Post("/api/system/update/check", nil, &chk)
		return chk.State == "current" && chk.Current == "25.10.10"
	})
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}

func TestServices(t *testing.T) {
	app := testkit.Start(t)
	var list []map[string]any
	app.Get("/api/system/services", &list)
	if len(list) != 4 || list[0]["name"] != "cifs" || list[0]["about"] == "" {
		t.Fatalf("services: %v", list)
	}
	var job map[string]any
	app.Put("/api/system/services/cifs", map[string]bool{"on": true}, &job)
	app.WaitJob(job)
	app.Get("/api/system/services", &list)
	if list[0]["enabled"] != true || list[0]["running"] != true {
		t.Fatalf("cifs: %v", list[0])
	}
	var e map[string]string
	if code := app.Do("PUT", "/api/system/services/ups", map[string]bool{"on": true}, &e); code != 400 {
		t.Fatalf("UPS without setup: %d %v", code, e)
	}
	if code := app.Do("PUT", "/api/system/services/ftp", map[string]bool{"on": true}, &e); code != 404 {
		t.Fatalf("unmanaged service: %d", code)
	}
}

func TestUPS(t *testing.T) {
	app := testkit.Start(t)
	var v system.UPSView
	app.Get("/api/system/ups", &v)
	if v.Configured || v.Enabled || v.Status != nil || v.USBDriver == "" || len(v.Ports) == 0 {
		t.Fatalf("ups: %+v", v)
	}
	var d struct {
		Drivers []struct{ ID, Label string } `json:"drivers"`
	}
	app.Get("/api/system/ups/drivers?q=cyberpower", &d)
	if len(d.Drivers) != 2 {
		t.Fatalf("drivers: %+v", d)
	}
	var e map[string]string
	for _, b := range []map[string]any{
		{"driver": v.USBDriver, "when": "battery", "minutes": 0},
		{"driver": "nonsense$x", "when": "battery", "minutes": 5},
		{"driver": v.USBDriver, "port": "/dev/nothing", "when": "battery", "minutes": 5},
		{"driver": "", "when": "battery", "minutes": 5},
	} {
		if code := app.Do("PUT", "/api/system/ups", b, &e); code != 400 {
			t.Fatalf("%v: want 400, got %d", b, code)
		}
	}
	var job map[string]any
	app.Put("/api/system/ups", map[string]any{"driver": v.USBDriver, "when": "battery", "minutes": 5, "on": true}, &job)
	app.WaitJob(job)
	app.Get("/api/system/ups", &v)
	if !v.Configured || !v.Enabled || !v.Running || v.Minutes != 5 || v.Port != "auto" || v.When != "battery" {
		t.Fatalf("after setup: %+v", v)
	}
	if v.Status == nil || v.Status.Charge == nil || *v.Status.Charge != 100 || !strings.HasPrefix(v.Status.Text, "On mains power") {
		t.Fatalf("status: %+v", v.Status)
	}
	withFake(app, func(s *fake.Server) { s.AddAlert("UPSOnBattery", "CRITICAL", "UPS ups is on battery power.") })
	var h system.Home
	app.Get("/api/home", &h)
	if h.UPS == nil || !h.UPS.OnBattery || h.UPS.Tone != "warn" {
		t.Fatalf("home UPS: %+v", h.UPS)
	}
}

func TestAlerts(t *testing.T) {
	app := testkit.Start(t)
	var list []system.AlertView
	app.Get("/api/system/alerts", &list)
	if len(list) < 3 || list[0].Level != "WARNING" || list[0].Tone != "warn" || strings.Contains(list[0].Text, "<") {
		t.Fatalf("alerts: %+v", list)
	}
	id := list[0].ID
	app.Post("/api/system/alerts/"+id+"/dismiss", nil, nil)
	app.Get("/api/system/alerts", &list)
	if !list[len(list)-1].Dismissed || list[len(list)-1].ID != id {
		t.Fatalf("dismissed alerts sort last: %+v", list)
	}
	var h system.Home
	app.Get("/api/home", &h)
	if h.Headline != "1 thing needs your attention" {
		t.Fatalf("dismissed alert still counted: %q", h.Headline)
	}
	app.Post("/api/system/alerts/"+id+"/restore", nil, nil)
	app.Get("/api/system/alerts", &list)
	if list[0].ID != id || list[0].Dismissed {
		t.Fatalf("restore: %+v", list[0])
	}
}

func TestEmail(t *testing.T) {
	app := testkit.Start(t)
	var v system.EmailView
	app.Get("/api/system/email", &v)
	if v.Configured || v.Provider != "smtp" {
		t.Fatalf("email: %+v", v)
	}
	var e map[string]string
	for _, b := range []map[string]any{
		{"from": "not-an-address", "server": "smtp.example.com", "port": 587, "security": "TLS"},
		{"from": "nas@example.com", "server": "smtp example", "port": 587, "security": "TLS"},
		{"from": "nas@example.com", "server": "smtp.example.com", "port": 70000, "security": "TLS"},
		{"from": "nas@example.com", "server": "smtp.example.com", "port": 587, "security": "TLS", "auth": true, "user": "me"},
		{"from": "nas@example.com", "server": "smtp.example.com", "port": 587, "security": "TLS", "send_to": "Bob <bob@example.com>"},
	} {
		if code := app.Do("PUT", "/api/system/email", b, &e); code != 400 {
			t.Fatalf("%v: want 400, got %d %v", b, code, e)
		}
	}
	secret := "s3cret-Pa55"
	app.Put("/api/system/email", map[string]any{"from": "nas@example.com", "from_name": "My NAS", "server": "smtp.example.com",
		"port": 587, "security": "TLS", "auth": true, "user": "nas@example.com", "password": secret, "send_to": "me@example.com"}, &v)
	if !v.Configured || !v.HasPassword || v.SendTo != "me@example.com" || !v.AlertsOn || v.Level != "WARNING" {
		t.Fatalf("after save: %+v", v)
	}
	// The password never comes back to the browser.
	var raw json.RawMessage
	app.Get("/api/system/email", &raw)
	if bytes.Contains(raw, []byte(secret)) {
		t.Fatal("password leaked to the browser")
	}
	// Saving again with an empty password keeps the old one.
	app.Put("/api/system/email", map[string]any{"from": "nas@example.com", "server": "smtp.example.com",
		"port": 465, "security": "SSL", "auth": true, "user": "nas@example.com", "send_to": "me@example.com", "level": "CRITICAL"}, &v)
	withFake(app, func(s *fake.Server) {
		if s.Sys().Mail["pass"] != secret || len(s.Sys().AlertServices) != 1 || s.Sys().AlertServices[0]["level"] != "CRITICAL" {
			t.Errorf("mail state: %v %v", s.Sys().Mail["pass"] == secret, s.Sys().AlertServices)
		}
	})
	var job map[string]any
	app.Post("/api/system/email/test", map[string]string{}, &job)
	app.WaitJob(job)
	withFake(app, func(s *fake.Server) {
		if len(s.Sys().MailSent) != 1 || fmt.Sprint(s.Sys().MailSent[0]["to"]) != "[me@example.com]" {
			t.Errorf("sent: %v", s.Sys().MailSent)
		}
		s.Sys().Mail["outgoingserver"] = "fail.example.com"
	})
	app.Post("/api/system/email/test", map[string]string{"to": "other@example.com"}, &job)
	var st map[string]any
	waitFor(t, func() bool {
		app.Get(fmt.Sprintf("/api/jobs/%v", job["job"]), &st)
		return st["done"] == true
	})
	if st["state"] != "FAILED" || !strings.Contains(fmt.Sprint(st["error"]), "refused") {
		t.Fatalf("failing server: %v", st)
	}
}

func TestPowerAndAbout(t *testing.T) {
	app := testkit.Start(t)
	var e map[string]string
	if code := app.Do("POST", "/api/system/power", map[string]string{"action": "explode"}, &e); code != 400 {
		t.Fatalf("bad action: %d", code)
	}
	var r map[string]any
	app.Post("/api/system/power", map[string]string{"action": "shutdown"}, &r)
	if !strings.Contains(fmt.Sprint(r["message"]), "shutting down") {
		t.Fatalf("reply: %v", r)
	}
	waitFor(t, func() bool {
		app.Fake.Mu.Lock()
		defer app.Fake.Mu.Unlock()
		return app.Fake.Sys().Shutdowns == 1
	})
	var about map[string]any
	app.Get("/api/system/about", &about)
	if about["truenas_version"] != "25.10.9" || about["source"] != system.SourceURL || about["product"] != "Demo NAS" {
		t.Fatalf("about: %v", about)
	}
}

type fakeFetcher struct{ paths []string }

func (f *fakeFetcher) Fetch(_ context.Context, path string) (*http.Response, error) {
	f.paths = append(f.paths, path)
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("SQLite format 3\x00demo"))}, nil
}

func TestConfigBackup(t *testing.T) {
	app := testkit.Start(t)
	var info map[string]bool
	app.Get("/api/system/config-backup", &info)
	if !info["supported"] {
		t.Fatal("the TrueNAS client can fetch files, so config backup should be supported")
	}
	// End to end against the stand-in TrueNAS's /_download/ endpoint.
	var real struct {
		Filename string `json:"filename"`
		Data     string `json:"data"`
	}
	app.Post("/api/system/config-backup", map[string]bool{"include_secrets": false}, &real)
	if body, _ := base64.StdEncoding.DecodeString(real.Data); !strings.Contains(string(body), "config.save") {
		t.Fatalf("real download: %q", body)
	}
	ff := &fakeFetcher{}
	defer system.SetFetcher(func(*web.Ctx) (system.Fetcher, bool) { return ff, true })()
	app.Get("/api/system/config-backup", &info)
	if !info["supported"] {
		t.Fatal("supported with a fetcher")
	}
	var out struct {
		Filename string `json:"filename"`
		Data     string `json:"data"`
		Size     int    `json:"size"`
	}
	app.Post("/api/system/config-backup", map[string]bool{"include_secrets": true}, &out)
	data, _ := base64.StdEncoding.DecodeString(out.Data)
	if !strings.HasPrefix(out.Filename, "truenas-settings-") || !strings.HasSuffix(out.Filename, ".tar") || !bytes.HasPrefix(data, []byte("SQLite")) || out.Size != len(data) {
		t.Fatalf("backup: %+v", out)
	}
	if len(ff.paths) != 1 || !strings.HasPrefix(ff.paths[0], "/_download/") {
		t.Fatalf("fetched: %v", ff.paths)
	}
}
