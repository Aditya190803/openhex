package apps_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Aditya190803/openhex/internal/testkit"
)

type settingsReply struct {
	Form struct {
		Main     []settingsField `json:"main"`
		Advanced []struct {
			Fields []settingsField `json:"fields"`
		} `json:"advanced"`
		ExtraStorage string `json:"extra_storage"`
		GPUs         string `json:"gpus"`
	} `json:"form"`
	UsedPorts []int `json:"used_ports"`
	GPU       *struct {
		On       bool   `json:"on"`
		Text     string `json:"text"`
		NVIDIA   bool   `json:"nvidia"`
		DriverOn bool   `json:"driver_on"`
	} `json:"gpu"`
}

type settingsField struct {
	Path      string `json:"path"`
	Kind      string `json:"kind"`
	Default   any    `json:"default"`
	Immutable bool   `json:"immutable"`
	Set       bool   `json:"set"`
}

func (s settingsReply) field(p string) *settingsField {
	for i := range s.Form.Main {
		if s.Form.Main[i].Path == p {
			return &s.Form.Main[i]
		}
	}
	for _, g := range s.Form.Advanced {
		for i := range g.Fields {
			if g.Fields[i].Path == p {
				return &g.Fields[i]
			}
		}
	}
	return nil
}

func install(t *testing.T, a *testkit.App, body map[string]any) installReply {
	t.Helper()
	var res installReply
	a.Post("/api/apps/install", body, &res)
	a.WaitJob(res)
	return res
}

func TestChangeSettings(t *testing.T) {
	a := testkit.Start(t)
	withPool(t, a)
	install(t, a, map[string]any{"catalog_app": "jellyfin", "app_name": "jellyfin"})
	install(t, a, map[string]any{"catalog_app": "navidrome", "app_name": "navidrome"})

	var s settingsReply
	a.Get("/api/apps/installed/jellyfin/settings", &s)
	port := s.field("network.web_port.port_number")
	if port == nil || port.Default == nil {
		t.Fatalf("jellyfin settings should have its port filled in: %+v", s)
	}
	cur := int(port.Default.(float64))
	navPort := int(appValues(a, "navidrome")["network"].(map[string]any)["web_port"].(map[string]any)["port_number"].(float64))
	found := false
	for _, p := range s.UsedPorts {
		found = found || p == navPort
		if p == cur {
			t.Errorf("its own port is not taken: %v", s.UsedPorts)
		}
	}
	if !found {
		t.Errorf("navidrome's port %d should be listed as used: %v", navPort, s.UsedPorts)
	}
	if s.Form.ExtraStorage == "" || s.Form.GPUs != "resources.gpus" || s.GPU == nil || s.GPU.On || !strings.Contains(s.GPU.Text, "Intel") {
		t.Errorf("jellyfin can get folders and the graphics card: %+v %+v", s.Form, s.GPU)
	}

	// Another app's port is refused, with a free one suggested.
	var fail map[string]any
	if code := a.Do("PUT", "/api/apps/installed/jellyfin/settings", map[string]any{"values": map[string]any{"network.web_port.port_number": navPort}}, &fail); code != 400 ||
		!strings.Contains(fmt.Sprint(fail), "already used by another app") {
		t.Errorf("taken port: %d %v", code, fail)
	}
	// Nothing changed: nothing to do.
	var r map[string]any
	a.Put("/api/apps/installed/jellyfin/settings", map[string]any{"values": map[string]any{"network.web_port.port_number": cur}}, &r)
	if r["unchanged"] != true {
		t.Errorf("same port: %v", r)
	}
	// A new port and the graphics card: the whole network and resources
	// settings go to TrueNAS; the limits stay.
	before := appValues(a, "jellyfin")
	a.Put("/api/apps/installed/jellyfin/settings", map[string]any{"values": map[string]any{"network.web_port.port_number": 31999}, "gpu": true}, &r)
	if r["job"] == nil {
		t.Fatalf("change: %v", r)
	}
	a.WaitJob(r)
	after := appValues(a, "jellyfin")
	if get(after, "network.web_port.port_number") != float64(31999) || get(after, "resources.gpus.use_all_gpus") != true ||
		get(after, "resources.limits.cpus") != get(before, "resources.limits.cpus") || get(after, "storage") == nil {
		t.Errorf("after the change: %v", after)
	}
	var det struct {
		App struct {
			Ports []string `json:"ports"`
		} `json:"app"`
		GPU struct {
			On bool `json:"on"`
		} `json:"gpu"`
		CanEdit bool `json:"can_edit"`
	}
	for i := 0; i < 50; i++ {
		a.Get("/api/apps/installed/jellyfin", &det)
		if len(det.App.Ports) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !det.CanEdit || !det.GPU.On || len(det.App.Ports) == 0 || det.App.Ports[0] != "31999/tcp" {
		t.Errorf("the app page shows the new port and the card: %+v", det)
	}

	// The NVIDIA card needs its driver: turning it on adds the card.
	var g struct {
		Cards []struct {
			Name   string `json:"name"`
			NVIDIA bool   `json:"nvidia"`
		} `json:"cards"`
		NVIDIA   bool `json:"nvidia"`
		DriverOn bool `json:"driver_on"`
	}
	a.Get("/api/apps/gpus", &g)
	if len(g.Cards) != 1 || !g.NVIDIA || g.DriverOn {
		t.Fatalf("before the driver: %+v", g)
	}
	a.Post("/api/apps/gpus/nvidia", map[string]any{"on": true}, &r)
	a.WaitJob(r)
	a.Get("/api/apps/gpus", &g)
	if len(g.Cards) != 2 || !g.DriverOn {
		t.Fatalf("after the driver: %+v", g)
	}
	var ov overviewReply
	a.Get("/api/apps", &ov)
	if ov.Docker.Pool != "tank" {
		t.Errorf("turning the driver on keeps apps where they are: %+v", ov.Docker)
	}
	install(t, a, map[string]any{"catalog_app": "plex", "app_name": "plex", "gpu": true})
	sel, _ := get(appValues(a, "plex"), "resources.gpus.nvidia_gpu_selection").(map[string]any)
	if len(sel) != 1 || get(appValues(a, "plex"), "resources.gpus.use_all_gpus") != true {
		t.Errorf("plex with both cards: %v", get(appValues(a, "plex"), "resources"))
	}
	if code := a.Do("POST", "/api/apps/install", map[string]any{"catalog_app": "navidrome", "app_name": "nav2", "gpu": true}, nil); code != 400 {
		t.Errorf("an app without graphics card settings: %d", code)
	}
}

func TestChangeImmutableAndSecrets(t *testing.T) {
	a := testkit.Start(t)
	withPool(t, a)
	install(t, a, map[string]any{"catalog_app": "paperless-ngx", "app_name": "paperless",
		"values": map[string]any{"paperless.admin_mail": "me@example.com"}})
	var s settingsReply
	a.Get("/api/apps/installed/paperless/settings", &s)
	user := s.field("paperless.admin_user")
	pw := s.field("paperless.admin_password")
	if user == nil || !user.Immutable || pw == nil || pw.Default != nil || !pw.Set || pw.Kind != "password" {
		t.Fatalf("paperless settings: user %+v password %+v", user, pw)
	}
	before := get(appValues(a, "paperless"), "paperless.admin_password")
	if code := a.Do("PUT", "/api/apps/installed/paperless/settings", map[string]any{"values": map[string]any{"paperless.admin_user": "someone"}}, nil); code != 400 {
		t.Errorf("an immutable setting: %d", code)
	}
	var tz *settingsField
	for _, g := range s.Form.Advanced {
		for i := range g.Fields {
			if g.Fields[i].Path == "TZ" {
				tz = &g.Fields[i]
			}
		}
	}
	if tz == nil {
		t.Fatalf("paperless has a time zone setting: %+v", s.Form.Advanced)
	}
	var r map[string]any
	a.Put("/api/apps/installed/paperless/settings", map[string]any{"values": map[string]any{"TZ": "Europe/Paris", "paperless.admin_password": "",
		"paperless.admin_user": user.Default}}, &r)
	a.WaitJob(r)
	vals := appValues(a, "paperless")
	if vals["TZ"] != "Europe/Paris" || get(vals, "paperless.admin_password") != before {
		t.Errorf("time zone changed, password kept: %v %v", vals["TZ"], get(vals, "paperless.admin_password"))
	}
}

func TestSharedFoldersAfterInstall(t *testing.T) {
	a := testkit.Start(t)
	withPool(t, a)
	install(t, a, map[string]any{"catalog_app": "jellyfin", "app_name": "jellyfin"})
	var det struct {
		Folders []struct {
			Label string `json:"label"`
			Path  string `json:"path"`
			Extra bool   `json:"extra"`
			Key   string `json:"key"`
		} `json:"folders"`
		CanAdd bool `json:"can_add_folders"`
		Shared []struct {
			Path string `json:"path"`
		} `json:"shared_folders"`
	}
	a.Get("/api/apps/installed/jellyfin", &det)
	if !det.CanAdd || len(det.Shared) == 0 {
		t.Fatalf("jellyfin can be given folders: %+v", det)
	}
	var r map[string]any
	a.Put("/api/apps/installed/jellyfin/folders", map[string]any{"folders": []any{
		map[string]any{"path": "/mnt/tank/Movies", "mount_path": "/media/Movies", "read_only": true}}}, &r)
	a.WaitJob(r)
	det.Folders = nil
	a.Get("/api/apps/installed/jellyfin", &det)
	n := 0
	for _, f := range det.Folders {
		if f.Extra && f.Path == "/mnt/tank/Movies" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("Movies should be given: %+v", det.Folders)
	}
	if code := a.Do("PUT", "/api/apps/installed/jellyfin/folders", map[string]any{"folders": []any{
		map[string]any{"path": "/mnt/tank/ix-apps", "mount_path": "/x"}}}, nil); code != 400 {
		t.Errorf("not a shared folder: %d", code)
	}
	// Taking it away again leaves the app's own folders alone.
	a.Put("/api/apps/installed/jellyfin/folders", map[string]any{"folders": []any{}}, &r)
	a.WaitJob(r)
	det.Folders = nil
	a.Get("/api/apps/installed/jellyfin", &det)
	for _, f := range det.Folders {
		if f.Extra {
			t.Errorf("no shared folders left: %+v", det.Folders)
		}
	}
	if len(det.Folders) == 0 {
		t.Error("its own folders stay")
	}
}

func TestLogsAndRollback(t *testing.T) {
	a := testkit.Start(t)
	withPool(t, a)
	// Install the version before the latest, so there is an update.
	var pkg struct {
		App struct {
			Package string `json:"package_version"`
		} `json:"app"`
	}
	a.Get("/api/apps/catalog/jellyfin", &pkg)
	latest := pkg.App.Package
	parts := strings.Split(latest, ".")
	var last int
	fmt.Sscan(parts[len(parts)-1], &last)
	if last == 0 {
		t.Skip("the catalog has no earlier version of jellyfin")
	}
	parts[len(parts)-1] = fmt.Sprint(last - 1)
	prev := strings.Join(parts, ".")
	install(t, a, map[string]any{"catalog_app": "jellyfin", "app_name": "jellyfin", "version": prev})

	type versions struct {
		Current struct {
			Package string `json:"package"`
		} `json:"current"`
		Update *struct {
			Package string `json:"package"`
			Notes   string `json:"notes"`
		} `json:"update"`
		Rollback []struct {
			Package string `json:"package"`
		} `json:"rollback"`
	}
	var v versions
	a.Get("/api/apps/installed/jellyfin/versions", &v)
	if v.Current.Package != prev || v.Update == nil || v.Update.Package != latest || !strings.Contains(v.Update.Notes, "Security fixes") || len(v.Rollback) != 0 {
		t.Fatalf("before the update: %+v", v)
	}
	var r map[string]any
	a.Post("/api/apps/installed/jellyfin/update", nil, &r)
	a.WaitJob(r)
	a.Get("/api/apps/installed/jellyfin/versions", &v)
	if v.Current.Package != latest || v.Update != nil || len(v.Rollback) != 1 || v.Rollback[0].Package != prev {
		t.Fatalf("after the update: %+v", v)
	}
	if code := a.Do("POST", "/api/apps/installed/jellyfin/rollback", map[string]any{"version": "0.0.1"}, nil); code != 400 {
		t.Errorf("a version it never had: %d", code)
	}
	a.Post("/api/apps/installed/jellyfin/rollback", map[string]any{"version": prev}, &r)
	a.WaitJob(r)
	a.Get("/api/apps/installed/jellyfin/versions", &v)
	if v.Current.Package != prev || v.Update == nil || len(v.Rollback) != 0 {
		t.Fatalf("after going back: %+v", v)
	}

	// Logs: the last lines first, then new ones after the last number.
	type logsReply struct {
		Containers []struct {
			ID      string `json:"id"`
			Service string `json:"service"`
		} `json:"containers"`
		Running bool `json:"running"`
		Lines   []struct {
			N    int64  `json:"n"`
			Time string `json:"time"`
			Text string `json:"text"`
		} `json:"lines"`
		Next  int64  `json:"next"`
		Ended bool   `json:"ended"`
		Error string `json:"error"`
	}
	var lg logsReply
	for i := 0; i < 50; i++ {
		a.Get("/api/apps/installed/jellyfin/logs", &lg)
		if len(lg.Lines) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !lg.Running || len(lg.Containers) == 0 || len(lg.Lines) < 10 || !strings.Contains(lg.Lines[0].Text, "Starting jellyfin") || lg.Lines[0].Time == "" {
		t.Fatalf("first logs: %+v", lg)
	}
	next := lg.Next
	var more logsReply
	for i := 0; i < 60; i++ {
		a.Get(fmt.Sprintf("/api/apps/installed/jellyfin/logs?container=%s&after=%d", lg.Containers[0].ID, next), &more)
		if len(more.Lines) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(more.Lines) == 0 || more.Lines[0].N != next+1 {
		t.Errorf("new lines after %d: %+v", next, more)
	}
	if code := a.Do("GET", "/api/apps/installed/jellyfin/logs?container=nope", nil, nil); code != 404 {
		t.Errorf("a container it does not have: %d", code)
	}
	// Stopped: no logs, and going back a version is refused.
	a.Post("/api/apps/installed/jellyfin/stop", nil, &r)
	a.WaitJob(r)
	a.Get("/api/apps/installed/jellyfin/logs", &lg)
	if lg.Running || len(lg.Lines) != 0 {
		t.Errorf("stopped app logs: %+v", lg)
	}
}
