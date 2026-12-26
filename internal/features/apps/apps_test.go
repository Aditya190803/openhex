package apps_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Aditya190803/openhex/internal/fake"
	_ "github.com/Aditya190803/openhex/internal/features/apps"
	"github.com/Aditya190803/openhex/internal/testkit"
)

type appView struct {
	Name             string `json:"name"`
	Title            string `json:"title"`
	CatalogApp       string `json:"catalog_app"`
	Custom           bool   `json:"custom"`
	State            string `json:"state"`
	Version          string `json:"version"`
	UpgradeAvailable bool   `json:"upgrade_available"`
	LatestVersion    string `json:"latest_version"`
	Status           struct {
		Text string `json:"text"`
		Tone string `json:"tone"`
	} `json:"status"`
	Portals []struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	} `json:"portals"`
	Containers []struct {
		Service string `json:"service"`
		State   string `json:"state"`
	} `json:"containers"`
	Notes string `json:"notes"`
}

type overviewReply struct {
	Docker struct {
		Pool  string `json:"pool"`
		Ready bool   `json:"ready"`
		Text  string `json:"text"`
	} `json:"docker"`
	Pools []struct {
		Name string `json:"name"`
	} `json:"pools"`
	Apps []appView `json:"apps"`
}

type field struct {
	Path       string `json:"path"`
	Label      string `json:"label"`
	Kind       string `json:"kind"`
	AutoSecret bool   `json:"auto_secret"`
	Default    any    `json:"default"`
}

type detailReply struct {
	App struct {
		Name    string `json:"name"`
		Train   string `json:"train"`
		Title   string `json:"title"`
		Version string `json:"version"`
		Readme  string `json:"readme"`
	} `json:"app"`
	Form struct {
		Main     []field `json:"main"`
		Advanced []struct {
			Title  string  `json:"title"`
			Fields []field `json:"fields"`
		} `json:"advanced"`
		Storage []struct {
			Path        string `json:"path"`
			Key         string `json:"key"`
			DefaultMode string `json:"default_mode"`
		} `json:"storage"`
		ExtraStorage string `json:"extra_storage"`
	} `json:"form"`
	SharedFolders []struct {
		Name string `json:"name"`
		Path string `json:"path"`
	} `json:"shared_folders"`
	SuggestedName string `json:"suggested_name"`
	Similar       []struct {
		Name string `json:"name"`
	} `json:"similar"`
}

func (d detailReply) field(path string) *field {
	for i := range d.Form.Main {
		if d.Form.Main[i].Path == path {
			return &d.Form.Main[i]
		}
	}
	for _, g := range d.Form.Advanced {
		for i := range g.Fields {
			if g.Fields[i].Path == path {
				return &g.Fields[i]
			}
		}
	}
	return nil
}

type installReply struct {
	Job     int64  `json:"job"`
	AppName string `json:"app_name"`
	Secrets []struct {
		Path  string `json:"path"`
		Label string `json:"label"`
		Value string `json:"value"`
	} `json:"secrets"`
	Folders []struct {
		Label string `json:"label"`
		Path  string `json:"path"`
		New   bool   `json:"new"`
	} `json:"folders"`
}

// withPool gives the fake a pool "tank" with a few shared folders and makes it the apps pool.
func withPool(t *testing.T, a *testkit.App) {
	t.Helper()
	f := a.Fake
	f.Mu.Lock()
	tank := "tank"
	f.Pools = append(f.Pools, &fake.Pool{ID: f.NextID("pool"), Name: tank, Data: []fake.Vdev{{Type: "MIRROR", Disks: []string{"sda", "sdb"}}}})
	f.FindDisk("sda").Pool, f.FindDisk("sdb").Pool = &tank, &tank
	for _, d := range []string{"tank", "tank/Movies", "tank/Music", "tank/photos"} {
		f.Datasets = append(f.Datasets, &fake.Dataset{ID: d, Pool: tank, ShareType: "SMB", Props: map[string]string{}})
	}
	f.Mu.Unlock()

	var ov overviewReply
	a.Get("/api/apps", &ov)
	if ov.Docker.Ready || ov.Docker.Pool != "" || len(ov.Apps) != 0 || len(ov.Pools) != 1 {
		t.Fatalf("before choosing a pool: %+v", ov)
	}
	var job map[string]any
	a.Post("/api/apps/pool", map[string]any{"pool": "tank"}, &job)
	a.WaitJob(job)
	a.Get("/api/apps", &ov)
	if !ov.Docker.Ready || ov.Docker.Pool != "tank" {
		t.Fatalf("after choosing a pool: %+v", ov.Docker)
	}
	if code := a.Do("POST", "/api/apps/pool", map[string]any{"pool": "tank"}, nil); code != 409 {
		t.Errorf("choosing a pool twice: %d", code)
	}
}

func overview(t *testing.T, a *testkit.App) map[string]appView {
	t.Helper()
	var ov overviewReply
	a.Get("/api/apps", &ov)
	out := map[string]appView{}
	for _, v := range ov.Apps {
		out[v.Name] = v
	}
	return out
}

func dataset(a *testkit.App, id string) *fake.Dataset {
	a.Fake.Mu.Lock()
	defer a.Fake.Mu.Unlock()
	return a.Fake.FindDataset(id)
}

func appValues(a *testkit.App, name string) map[string]any {
	a.Fake.Mu.Lock()
	defer a.Fake.Mu.Unlock()
	if app := a.Fake.Installed()[name]; app != nil {
		return app.Values
	}
	return nil
}

func get(m map[string]any, path string) any {
	var cur any = m
	for _, k := range strings.Split(path, ".") {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = mm[k]
	}
	return cur
}

func TestNoPool(t *testing.T) {
	a := testkit.Start(t)
	var ov overviewReply
	a.Get("/api/apps", &ov)
	if ov.Docker.Ready || ov.Docker.Text == "" || len(ov.Pools) != 0 {
		t.Errorf("no pool: %+v", ov)
	}
	if code := a.Do("POST", "/api/apps/pool", map[string]any{"pool": "nope"}, nil); code != 400 {
		t.Errorf("unknown pool: %d", code)
	}
	// The catalog can be browsed, but nothing can be installed yet.
	var d detailReply
	a.Get("/api/apps/catalog/jellyfin", &d)
	if d.App.Title != "Jellyfin" {
		t.Errorf("detail without pool: %+v", d.App)
	}
	var out map[string]any
	if code := a.Do("POST", "/api/apps/install", map[string]any{"catalog_app": "jellyfin", "app_name": "jellyfin"}, &out); code != 409 {
		t.Errorf("install without pool: %d %v", code, out)
	}
	if code := a.Do("POST", "/api/apps/custom", map[string]any{"app_name": "x", "compose": "services:\n  x:\n    image: nginx\n"}, nil); code != 409 {
		t.Errorf("custom without pool: %d", code)
	}
	var rs map[string]any
	a.Get("/api/apps/remote", &rs)
	if ts := rs["tailscale"].(map[string]any); ts["available"] != true || ts["installed"] == true {
		t.Errorf("remote without pool: %v", rs)
	}
	if code := a.Do("GET", "/api/apps/installed/jellyfin", nil, nil); code != 404 {
		t.Errorf("installed app without pool: %d", code)
	}
}

func TestCatalog(t *testing.T) {
	a := testkit.Start(t)
	var cat struct {
		Apps []struct {
			Name      string `json:"name"`
			Train     string `json:"train"`
			Popular   int    `json:"popular"`
			Installed bool   `json:"installed"`
		} `json:"apps"`
		Categories []string `json:"categories"`
		NeedsPool  bool     `json:"needs_pool"`
	}
	a.Get("/api/apps/catalog", &cat)
	if len(cat.Apps) < 400 || len(cat.Categories) < 5 || !cat.NeedsPool {
		t.Fatalf("catalog: %d apps, %d categories, needs_pool %v", len(cat.Apps), len(cat.Categories), cat.NeedsPool)
	}
	if cat.Apps[0].Name != "jellyfin" || cat.Apps[1].Name != "plex" || cat.Apps[0].Popular != 1 {
		t.Errorf("popular apps should come first: %+v %+v", cat.Apps[0], cat.Apps[1])
	}
	seen := map[string]int{}
	for _, x := range cat.Apps {
		seen[x.Name]++
		if x.Name == "nextcloud" && x.Train != "stable" {
			t.Errorf("nextcloud should come from the stable train, got %s", x.Train)
		}
	}
	if seen["nextcloud"] != 1 {
		t.Errorf("one entry per app: %d", seen["nextcloud"])
	}
	var job map[string]any
	a.Post("/api/apps/catalog/refresh", nil, &job)
	a.WaitJob(job)

	var d detailReply
	a.Get("/api/apps/catalog/jellyfin", &d)
	if d.App.Train != "community" || d.App.Version != "12.4" || !strings.Contains(d.App.Readme, "Jellyfin") {
		t.Errorf("detail: %+v", d.App)
	}
	keys := []string{}
	for _, s := range d.Form.Storage {
		keys = append(keys, s.Key+":"+s.DefaultMode)
	}
	if strings.Join(keys, ",") != "config:new,cache:new,transcodes:keep" || d.Form.ExtraStorage != "storage.additional_storage" {
		t.Errorf("storage slots: %v extra %q", keys, d.Form.ExtraStorage)
	}
	if len(d.Form.Main) != 0 {
		t.Errorf("jellyfin needs no answers: %+v", d.Form.Main)
	}
	if f := d.field("TZ"); f == nil || f.Default != "Etc/UTC" {
		t.Errorf("time zone field: %+v", f)
	}
	if f := d.field("network.web_port.port_number"); f == nil || f.Default != float64(30013) {
		t.Errorf("port field: %+v", f)
	}
	if d.SuggestedName != "jellyfin" || len(d.Similar) == 0 {
		t.Errorf("suggested %q similar %d", d.SuggestedName, len(d.Similar))
	}

	d = detailReply{}
	a.Get("/api/apps/catalog/immich", &d)
	if f := d.field("immich.db_password"); f == nil || !f.AutoSecret {
		t.Errorf("immich db password should be made automatically: %+v", f)
	}
	d = detailReply{}
	a.Get("/api/apps/catalog/tailscale", &d)
	if f := d.field("tailscale.auth_key"); f == nil || f.AutoSecret || f.Kind != "password" {
		t.Errorf("tailscale auth key must be asked for: %+v", f)
	}
	// An app without a bundled schema still gets a working form.
	d = detailReply{}
	a.Get("/api/apps/catalog/homepage", &d)
	if len(d.Form.Storage) != 1 {
		t.Errorf("generic schema: %+v", d.Form)
	}
	if code := a.Do("GET", "/api/apps/catalog/no-such-app", nil, nil); code != 404 {
		t.Errorf("missing app: %d", code)
	}
}

func TestInstallAndManage(t *testing.T) {
	a := testkit.Start(t)
	withPool(t, a)

	var d detailReply
	a.Get("/api/apps/catalog/jellyfin", &d)
	names := []string{}
	for _, f := range d.SharedFolders {
		names = append(names, f.Name)
	}
	if strings.Join(names, ",") != "tank/Movies,tank/Music,tank/photos" {
		t.Errorf("shared folders (no pool root, no ix-apps): %v", names)
	}

	// Bad requests.
	for _, body := range []map[string]any{
		{"catalog_app": "jellyfin", "app_name": "Jelly Fin"},
		{"catalog_app": "jellyfin", "app_name": "jellyfin", "storage": map[string]any{"storage.config": map[string]any{"mode": "existing", "path": "/mnt/tank/ix-apps"}}},
		{"catalog_app": "jellyfin", "app_name": "jellyfin", "extra_storage": []any{map[string]any{"path": "/etc", "mount_path": "/etc"}}},
		{"catalog_app": "jellyfin", "app_name": "jellyfin", "values": map[string]any{"network.web_port.port_number": 99999}},
		{"catalog_app": "tailscale", "app_name": "tailscale"},
	} {
		var out map[string]any
		if code := a.Do("POST", "/api/apps/install", body, &out); code != 400 {
			t.Errorf("%v: want 400, got %d %v", body, code, out)
		}
	}
	// A shared folder with the app's name that OpenHex did not make stops the install.
	var out map[string]any
	if code := a.Do("POST", "/api/apps/install", map[string]any{"catalog_app": "photoprism", "app_name": "photos"}, &out); code != 409 {
		t.Errorf("name clash with a shared folder: %d %v", code, out)
	}
	if ds := dataset(a, "tank/photos/storage"); ds != nil {
		t.Error("no folders should be made when the install is refused")
	}

	// Jellyfin with automatic folders and the Movies share, read only.
	var res installReply
	a.Post("/api/apps/install", map[string]any{"catalog_app": "jellyfin", "app_name": "jellyfin",
		"extra_storage": []any{map[string]any{"path": "/mnt/tank/Movies", "mount_path": "/media/Movies", "read_only": true}}}, &res)
	a.WaitJob(res)
	if len(res.Secrets) != 0 || len(res.Folders) != 4 {
		t.Errorf("install reply: %+v", res)
	}
	for _, id := range []string{"tank/jellyfin", "tank/jellyfin/config", "tank/jellyfin/cache"} {
		ds := dataset(a, id)
		if ds == nil || ds.ShareType != "APPS" || !strings.Contains(ds.Comments, "OpenHex") {
			t.Errorf("dataset %s: %+v", id, ds)
		}
	}
	vals := appValues(a, "jellyfin")
	if get(vals, "storage.config.type") != "host_path" || get(vals, "storage.config.host_path_config.path") != "/mnt/tank/jellyfin/config" {
		t.Errorf("config storage: %v", get(vals, "storage.config"))
	}
	if get(vals, "storage.transcodes.type") != "temporary" {
		t.Errorf("transcodes should keep the default: %v", get(vals, "storage.transcodes"))
	}
	if extra, _ := get(vals, "storage.additional_storage").([]any); len(extra) != 1 {
		t.Errorf("extra storage: %v", extra)
	}
	apps := overview(t, a)
	j := apps["jellyfin"]
	if j.State != "RUNNING" || j.Status.Tone != "ok" || j.Title != "Jellyfin" || j.Version != "12.4" {
		t.Errorf("jellyfin: %+v", j)
	}
	if len(j.Portals) != 1 || strings.Contains(j.Portals[0].URL, "0.0.0.0") || !strings.Contains(j.Portals[0].URL, "127.0.0.1:30013") {
		t.Errorf("portal should use the host the browser used: %+v", j.Portals)
	}

	// Detail page.
	var det struct {
		App     appView `json:"app"`
		Folders []struct {
			Label     string `json:"label"`
			Path      string `json:"path"`
			Kind      string `json:"kind"`
			MountPath string `json:"mount_path"`
			ReadOnly  bool   `json:"read_only"`
		} `json:"folders"`
		OwnFolders string `json:"own_folders"`
		Problems   []any  `json:"problems"`
	}
	a.Get("/api/apps/installed/jellyfin", &det)
	if det.OwnFolders != "tank/jellyfin" || len(det.Folders) != 4 || len(det.App.Containers) == 0 {
		t.Errorf("detail: %+v", det)
	}
	if code := a.Do("GET", "/api/apps/installed/nope", nil, nil); code != 404 {
		t.Errorf("missing app: %d", code)
	}

	// A second copy gets a free port and its own folders.
	d = detailReply{}
	a.Get("/api/apps/catalog/jellyfin", &d)
	if d.SuggestedName != "jellyfin-2" {
		t.Errorf("suggested name: %s", d.SuggestedName)
	}
	if f := d.field("network.web_port.port_number"); f == nil || f.Default == float64(30013) {
		t.Errorf("port should move off the used one: %+v", f)
	}
	a.Post("/api/apps/install", map[string]any{"catalog_app": "jellyfin", "app_name": "jellyfin-2"}, &res)
	a.WaitJob(res)
	if code := a.Do("POST", "/api/apps/install", map[string]any{"catalog_app": "jellyfin", "app_name": "jellyfin"}, &out); code != 409 {
		t.Errorf("duplicate name: %d", code)
	}

	// Immich: database passwords are made up and kept in the app's settings;
	// nobody needs them to sign in, so none is shown.
	a.Post("/api/apps/install", map[string]any{"catalog_app": "immich", "app_name": "photos-app"}, &res)
	a.WaitJob(res)
	if len(res.Secrets) != 0 {
		t.Fatalf("immich secrets: %+v", res.Secrets)
	}
	vals = appValues(a, "photos-app")
	for _, p := range []string{"immich.db_password", "immich.redis_password"} {
		if s, _ := get(vals, p).(string); len(s) < 20 {
			t.Errorf("%s not made up: %v", p, get(vals, p))
		}
	}
	if get(vals, "storage.postgres_data.host_path_config.auto_permissions") != true {
		t.Errorf("postgres folder should get automatic permissions: %v", get(vals, "storage.postgres_data"))
	}

	// Stop, start, restart.
	for _, step := range []struct{ action, want string }{{"stop", "STOPPED"}, {"start", "RUNNING"}, {"restart", "RUNNING"}} {
		var job map[string]any
		a.Post("/api/apps/installed/jellyfin/"+step.action, nil, &job)
		a.WaitJob(job)
		if st := overview(t, a)["jellyfin"].State; st != step.want {
			t.Errorf("after %s: %s", step.action, st)
		}
	}
	if code := a.Do("POST", "/api/apps/installed/jellyfin/update", nil, &out); code != 400 {
		t.Errorf("update when up to date: %d", code)
	}
	if code := a.Do("POST", "/api/apps/installed/jellyfin/explode", nil, &out); code != 404 {
		t.Errorf("unknown action: %d", code)
	}

	// An older version can be updated.
	a.Post("/api/apps/install", map[string]any{"catalog_app": "navidrome", "app_name": "music", "version": "1.3.26",
		"storage": map[string]any{"storage.music": map[string]any{"mode": "existing", "path": "/mnt/tank/Music"}}}, &res)
	a.WaitJob(res)
	if get(appValues(a, "music"), "storage.music.host_path_config.path") != "/mnt/tank/Music" {
		t.Errorf("existing folder: %v", get(appValues(a, "music"), "storage.music"))
	}
	if m := overview(t, a)["music"]; !m.UpgradeAvailable {
		t.Errorf("older version should offer an update: %+v", m)
	}
	// TrueNAS refuses to update a stopped app.
	var job map[string]any
	a.Post("/api/apps/installed/music/stop", nil, &job)
	a.WaitJob(job)
	if code := a.Do("POST", "/api/apps/installed/music/update", nil, &out); code != 409 {
		t.Errorf("update while stopped: %d", code)
	}
	a.Post("/api/apps/installed/music/start", nil, &job)
	a.WaitJob(job)
	a.Post("/api/apps/installed/music/update", nil, &job)
	a.WaitJob(job)
	if m := overview(t, a)["music"]; m.UpgradeAvailable {
		t.Errorf("after update: %+v", m)
	}

	// Remove without data keeps the folders; then remove them.
	a.Delete("/api/apps/installed/jellyfin-2", map[string]any{}, &job)
	a.WaitJob(job)
	if dataset(a, "tank/jellyfin-2/config") == nil {
		t.Error("folders should stay when keeping data")
	}
	if code := a.Do("DELETE", "/api/apps/folders/jellyfin-2", map[string]any{"confirm": "wrong"}, nil); code != 400 {
		t.Errorf("folder delete without confirm: %d", code)
	}
	if code := a.Do("DELETE", "/api/apps/folders/jellyfin", map[string]any{"confirm": "jellyfin"}, nil); code != 409 {
		t.Errorf("folder delete of an installed app: %d", code)
	}
	a.Delete("/api/apps/folders/jellyfin-2", map[string]any{"confirm": "jellyfin-2"}, nil)
	if dataset(a, "tank/jellyfin-2") != nil {
		t.Error("folders not removed")
	}
	if code := a.Do("DELETE", "/api/apps/folders/photos", map[string]any{"confirm": "photos"}, nil); code != 404 {
		t.Errorf("a shared folder OpenHex did not make must never be removed: %d", code)
	}

	// Remove with data needs the name typed.
	if code := a.Do("DELETE", "/api/apps/installed/jellyfin", map[string]any{"delete_data": true, "confirm": "nope"}, nil); code != 400 {
		t.Errorf("delete data without confirm: %d", code)
	}
	var del struct {
		Job     int64  `json:"job"`
		Folders string `json:"folders"`
	}
	a.Delete("/api/apps/installed/jellyfin", map[string]any{"delete_data": true, "confirm": "jellyfin"}, &del)
	a.WaitJob(map[string]any{"job": del.Job})
	if del.Folders != "tank/jellyfin" {
		t.Errorf("delete reply: %+v", del)
	}
	a.Delete("/api/apps/folders/jellyfin", map[string]any{"confirm": "jellyfin"}, nil)
	if dataset(a, "tank/jellyfin") != nil || dataset(a, "tank/Movies") == nil {
		t.Error("only the app's own folders should be removed")
	}
	if _, ok := overview(t, a)["jellyfin"]; ok {
		t.Error("jellyfin still installed")
	}
}

func TestCustomApp(t *testing.T) {
	a := testkit.Start(t)
	withPool(t, a)
	for _, body := range []map[string]any{
		{"app_name": "web", "compose": ""},
		{"app_name": "web", "compose": "version: '3'\n"},
		{"app_name": "Web", "compose": "services:\n  web:\n    image: nginx\n"},
	} {
		if code := a.Do("POST", "/api/apps/custom", body, nil); code != 400 {
			t.Errorf("%v: %d", body, code)
		}
	}
	var res map[string]any
	a.Post("/api/apps/custom", map[string]any{"app_name": "web", "compose": "services:\n  web:\n    image: nginx:1.27\n    ports:\n      - \"8088:80\"\n"}, &res)
	a.WaitJob(res)
	w := overview(t, a)["web"]
	if !w.Custom || w.State != "RUNNING" || len(w.Portals) != 1 || !strings.Contains(w.Portals[0].URL, ":8088") {
		t.Errorf("custom app: %+v", w)
	}
	a.Post("/api/apps/custom", map[string]any{"app_name": "broken", "compose": "services:\n  crash:\n    image: example/crash\n"}, &res)
	a.WaitJob(res)
	b := overview(t, a)["broken"]
	if b.State != "CRASHED" || b.Status.Tone != "bad" || b.Status.Text != "Stopped working" {
		t.Errorf("crashed app: %+v", b)
	}
	var det struct {
		App appView `json:"app"`
	}
	a.Get("/api/apps/installed/broken", &det)
	if len(det.App.Containers) != 1 || det.App.Containers[0].State != "crashed" {
		t.Errorf("crashed container: %+v", det.App.Containers)
	}
	var del map[string]any
	a.Delete("/api/apps/installed/web", map[string]any{}, &del)
	a.WaitJob(del)
}

func TestRemoteAccess(t *testing.T) {
	a := testkit.Start(t)
	withPool(t, a)
	var res map[string]any
	a.Post("/api/apps/install", map[string]any{"catalog_app": "syncthing", "app_name": "syncthing"}, &res)
	a.WaitJob(res)

	for _, body := range []map[string]any{
		{"auth_key": "", "hostname": "nas"},
		{"auth_key": "not-a-key", "hostname": "nas"},
		{"auth_key": "tskey-auth-k1", "hostname": "My NAS"},
	} {
		if code := a.Do("POST", "/api/apps/remote/tailscale", body, nil); code != 400 {
			t.Errorf("%v: %d", body, code)
		}
	}
	a.Post("/api/apps/remote/tailscale", map[string]any{"auth_key": "tskey-auth-k123", "hostname": "home-nas"}, &res)
	a.WaitJob(res)
	vals := appValues(a, "tailscale")
	if get(vals, "tailscale.auth_key") != "tskey-auth-k123" || get(vals, "tailscale.hostname") != "home-nas" ||
		get(vals, "tailscale.advertise_exit_node") != false {
		t.Errorf("tailscale values: %v", vals["tailscale"])
	}
	if dataset(a, "tank/tailscale/state") == nil {
		t.Error("tailscale state folder not made")
	}
	var st struct {
		Tailscale struct {
			Installed bool   `json:"installed"`
			Hostname  string `json:"hostname"`
			State     string `json:"state"`
		} `json:"tailscale"`
		Wireguard struct {
			Available bool `json:"available"`
			Installed bool `json:"installed"`
			UDPPort   int  `json:"udp_port"`
		} `json:"wireguard"`
		Links []struct {
			App string `json:"app"`
			URL string `json:"url"`
		} `json:"links"`
	}
	a.Get("/api/apps/remote", &st)
	if !st.Tailscale.Installed || st.Tailscale.Hostname != "home-nas" || st.Tailscale.State != "RUNNING" {
		t.Errorf("tailscale status: %+v", st.Tailscale)
	}
	if len(st.Links) != 1 || st.Links[0].App != "syncthing" || !strings.HasPrefix(st.Links[0].URL, "http://home-nas:") {
		t.Errorf("links: %+v", st.Links)
	}
	if !st.Wireguard.Available || st.Wireguard.Installed {
		t.Errorf("wireguard: %+v", st.Wireguard)
	}
	a.Post("/api/apps/remote/wireguard", map[string]any{}, &res)
	a.WaitJob(res)
	a.Get("/api/apps/remote", &st)
	if !st.Wireguard.Installed || st.Wireguard.UDPPort == 0 {
		t.Errorf("wireguard after install: %+v", st.Wireguard)
	}
	// The auth key never comes back to the browser.
	var raw map[string]any
	a.Get("/api/apps/remote", &raw)
	if strings.Contains(fmt.Sprint(raw), "tskey-auth-k123") {
		t.Error("auth key leaked in the remote status")
	}
	a.Get("/api/apps/installed/tailscale", &raw)
	if strings.Contains(fmt.Sprint(raw), "tskey-auth-k123") {
		t.Error("auth key leaked in the app detail")
	}
}

// The install sheet: what the person must answer, and the plan in words.
type sheetReply struct {
	Ask []struct {
		Path  string `json:"path"`
		Label string `json:"label"`
		Link  string `json:"link"`
	} `json:"ask"`
	Plan struct {
		Pool      string   `json:"pool"`
		NeedsPool bool     `json:"needs_pool"`
		Folder    string   `json:"folder"`
		Address   string   `json:"address"`
		Media     bool     `json:"media"`
		ReadOnly  bool     `json:"read_only"`
		Filled    []string `json:"filled"`
		Lines     []string `json:"lines"`
		Shared    []struct {
			Leaf      string `json:"leaf"`
			MountPath string `json:"mount_path"`
			Selected  bool   `json:"selected"`
		} `json:"shared"`
	} `json:"plan"`
	Form struct {
		Main []field `json:"main"`
	} `json:"form"`
}

func TestInstallSheet(t *testing.T) {
	a := testkit.Start(t)
	// Before apps are set up, the one pool is used and set up on the way.
	f := a.Fake
	f.Mu.Lock()
	tank := "tank"
	f.Pools = append(f.Pools, &fake.Pool{ID: f.NextID("pool"), Name: tank, Data: []fake.Vdev{{Type: "MIRROR", Disks: []string{"sda", "sdb"}}}})
	for _, d := range []string{"tank", "tank/Movies", "tank/Music", "tank/Documents"} {
		f.Datasets = append(f.Datasets, &fake.Dataset{ID: d, Pool: tank, ShareType: "SMB", Props: map[string]string{}})
	}
	f.Mu.Unlock()
	var s sheetReply
	a.Get("/api/apps/catalog/jellyfin", &s)
	if len(s.Ask) != 0 || s.Plan.Pool != "tank" || !s.Plan.NeedsPool || !s.Plan.Media || !s.Plan.ReadOnly {
		t.Fatalf("jellyfin sheet: %+v", s)
	}
	if !strings.HasPrefix(s.Plan.Address, "http://127.0.0.1:30013") || s.Plan.Folder != "tank/jellyfin" {
		t.Errorf("address and folder: %+v", s.Plan)
	}
	sel := []string{}
	for _, x := range s.Plan.Shared {
		if x.Selected {
			sel = append(sel, x.Leaf)
		}
	}
	if strings.Join(sel, ",") != "Movies,Music" {
		t.Errorf("likely folders: %v", s.Plan.Shared)
	}
	if len(s.Plan.Lines) < 2 || !strings.Contains(strings.Join(s.Plan.Lines, " "), "Opens at") {
		t.Errorf("plan lines: %v", s.Plan.Lines)
	}

	// Tailscale asks for its auth key and says where to get one.
	s = sheetReply{}
	a.Get("/api/apps/catalog/tailscale", &s)
	if len(s.Ask) != 1 || s.Ask[0].Path != "tailscale.auth_key" || !strings.Contains(s.Ask[0].Link, "tailscale.com") {
		t.Errorf("tailscale asks: %+v", s.Ask)
	}

	// Paperless-ngx: everything but the person's email is filled in.
	s = sheetReply{}
	a.Get("/api/apps/catalog/paperless-ngx", &s)
	if len(s.Ask) != 1 || s.Ask[0].Path != "paperless.admin_mail" || s.Ask[0].Label != "Your email address" {
		t.Errorf("paperless asks: %+v", s.Ask)
	}
	// Mealie's own address is filled in from the NAS address and its port.
	s = sheetReply{}
	a.Get("/api/apps/catalog/mealie", &s)
	var base *field
	for i := range s.Form.Main {
		if s.Form.Main[i].Path == "mealie.base_url" {
			base = &s.Form.Main[i]
		}
	}
	if len(s.Ask) != 0 || base == nil || base.Default != "http://127.0.0.1:30111" {
		t.Errorf("mealie: ask %+v base_url %+v", s.Ask, base)
	}

	// Set up apps on tank, then install Paperless with only the email: the
	// admin's user name and password come back to show once.
	var job map[string]any
	a.Post("/api/apps/pool", map[string]any{"pool": "tank"}, &job)
	a.WaitJob(job)
	var out map[string]any
	if code := a.Do("POST", "/api/apps/install", map[string]any{"catalog_app": "paperless-ngx", "app_name": "paperless-ngx"}, &out); code != 400 {
		t.Errorf("paperless without an email: %d %v", code, out)
	}
	var res installReply
	a.Post("/api/apps/install", map[string]any{"catalog_app": "paperless-ngx", "app_name": "paperless-ngx",
		"values": map[string]any{"paperless.admin_mail": "sam@example.com"}}, &res)
	a.WaitJob(res)
	got := []string{}
	for _, x := range res.Secrets {
		got = append(got, x.Path)
	}
	if strings.Join(got, ",") != "paperless.admin_user,paperless.admin_password" {
		t.Errorf("sign-in details: %+v", res.Secrets)
	}
	vals := appValues(a, "paperless-ngx")
	for _, p := range []string{"paperless.db_password", "paperless.redis_password", "paperless.secret_key", "paperless.admin_password"} {
		if v, _ := get(vals, p).(string); len(v) < 20 {
			t.Errorf("%s should be made up: %v", p, get(vals, p))
		}
	}
	if get(vals, "paperless.admin_mail") != "sam@example.com" {
		t.Errorf("email: %v", get(vals, "paperless.admin_mail"))
	}

	// Mealie installed with a moved port: its address follows the port.
	a.Post("/api/apps/install", map[string]any{"catalog_app": "mealie", "app_name": "mealie",
		"values": map[string]any{"network.web_port.port_number": 31111}}, &res)
	a.WaitJob(res)
	if v := get(appValues(a, "mealie"), "mealie.base_url"); v != "http://127.0.0.1:31111" {
		t.Errorf("mealie base url should follow the port: %v", v)
	}
}

func TestDrivesAndLimits(t *testing.T) {
	a := testkit.Start(t)
	f := a.Fake
	// Two pools: tank (big disks) and fast (two SSDs), apps not set up yet.
	f.Mu.Lock()
	tank, fast := "tank", "fast"
	f.Disks = append(f.Disks,
		&fake.Disk{Identifier: "{serial}SSD1", Name: "nvme1n1", Devname: "/dev/nvme1n1", Serial: "SSD1", Size: 1 << 40, Type: "SSD", Bus: "NVME"},
		&fake.Disk{Identifier: "{serial}SSD2", Name: "nvme2n1", Devname: "/dev/nvme2n1", Serial: "SSD2", Size: 1 << 40, Type: "SSD", Bus: "NVME"})
	f.Pools = append(f.Pools,
		&fake.Pool{ID: f.NextID("pool"), Name: tank, Data: []fake.Vdev{{Type: "RAIDZ1", Disks: []string{"sda", "sdb", "sdc"}}}},
		&fake.Pool{ID: f.NextID("pool"), Name: fast, Data: []fake.Vdev{{Type: "MIRROR", Disks: []string{"nvme1n1", "nvme2n1"}}}})
	for _, d := range []string{"sda", "sdb", "sdc"} {
		f.FindDisk(d).Pool = &tank
	}
	f.FindDisk("nvme1n1").Pool, f.FindDisk("nvme2n1").Pool = &fast, &fast
	for _, d := range []string{"tank", "fast", "tank/Photos"} {
		f.Datasets = append(f.Datasets, &fake.Dataset{ID: d, Pool: d[:4], ShareType: "SMB", Props: map[string]string{}})
	}
	f.Mu.Unlock()

	type planReply struct {
		Plan struct {
			Pool      string `json:"pool"`
			NeedsPool bool   `json:"needs_pool"`
			Why       string `json:"why"`
			Pools     []struct {
				Name string `json:"name"`
				Kind string `json:"kind"`
				Free int64  `json:"free"`
			} `json:"pools"`
			Bulk *struct {
				Slots    []string `json:"slots"`
				Question string   `json:"question"`
				Pool     string   `json:"pool"`
			} `json:"bulk"`
			Resources *struct {
				CPUs      int `json:"cpus"`
				Memory    int `json:"memory"`
				NASCores  int `json:"nas_cores"`
				NASMemory int `json:"nas_memory"`
			} `json:"resources"`
		} `json:"plan"`
	}
	var s planReply
	a.Get("/api/apps/catalog/immich", &s)
	p := s.Plan
	if !p.NeedsPool || p.Pool != "fast" || !strings.Contains(p.Why, "SSD") || len(p.Pools) != 2 || p.Pools[0].Kind != "SSD" || p.Pools[1].Kind != "HDD" {
		t.Fatalf("immich plan before apps are set up: %+v", p)
	}
	if p.Bulk == nil || p.Bulk.Question != "Where should Immich keep your photos?" || p.Bulk.Pool != "tank" || p.Bulk.Slots[0] != "storage.data" {
		t.Fatalf("immich photos question: %+v", p.Bulk)
	}
	if p.Resources == nil || p.Resources.CPUs != 2 || p.Resources.Memory != 4096 || p.Resources.NASCores != 12 || p.Resources.NASMemory != 32768 {
		t.Fatalf("immich limits: %+v", p.Resources)
	}

	// Set apps up on fast, install Immich with its photos on tank and 4 cores.
	var job map[string]any
	a.Post("/api/apps/pool", map[string]any{"pool": "fast"}, &job)
	a.WaitJob(job)
	if code := a.Do("POST", "/api/apps/install", map[string]any{"catalog_app": "immich", "app_name": "immich",
		"values": map[string]any{"resources.limits.cpus": 13}}, nil); code != 400 {
		t.Errorf("13 cores on a 12-core NAS: %d", code)
	}
	if code := a.Do("POST", "/api/apps/install", map[string]any{"catalog_app": "immich", "app_name": "immich",
		"storage": map[string]any{"storage.data": map[string]any{"mode": "new", "pool": "nope"}}}, nil); code != 400 {
		t.Errorf("a pool that does not exist: %d", code)
	}
	var res installReply
	a.Post("/api/apps/install", map[string]any{"catalog_app": "immich", "app_name": "immich", "pool": "fast",
		"values":  map[string]any{"resources.limits.cpus": 4, "resources.limits.memory": 8192},
		"storage": map[string]any{"storage.data": map[string]any{"mode": "new", "pool": "tank"}}}, &res)
	a.WaitJob(res)
	vals := appValues(a, "immich")
	if get(vals, "storage.data.host_path_config.path") != "/mnt/tank/immich/data" {
		t.Errorf("photos should be on tank: %v", get(vals, "storage.data"))
	}
	if v, _ := get(vals, "storage.postgres_data.host_path_config.path").(string); !strings.HasPrefix(v, "/mnt/fast/immich/") {
		t.Errorf("the database should be on fast: %v", get(vals, "storage.postgres_data"))
	}
	if get(vals, "resources.limits.cpus") != float64(4) || get(vals, "resources.limits.memory") != float64(8192) {
		t.Errorf("limits: %v", get(vals, "resources"))
	}
	for _, d := range []string{"tank/immich", "tank/immich/data", "fast/immich"} {
		if dataset(a, d) == nil {
			t.Errorf("missing folder %s", d)
		}
	}
	var det struct {
		OwnFolders string   `json:"own_folders"`
		List       []string `json:"own_folder_list"`
		Resources  struct {
			CPUs     int `json:"cpus"`
			Memory   int `json:"memory"`
			NASCores int `json:"nas_cores"`
		} `json:"resources"`
	}
	a.Get("/api/apps/installed/immich", &det)
	if strings.Join(det.List, ",") != "fast/immich,tank/immich" || det.OwnFolders != "fast/immich and tank/immich" || det.Resources.CPUs != 4 || det.Resources.NASCores != 12 {
		t.Errorf("installed immich: %+v", det)
	}

	// Change its memory: the rest of resources (GPU choices) stays.
	if code := a.Do("POST", "/api/apps/installed/immich/resources", map[string]any{"cpus": 2, "memory": 64 << 10}, nil); code != 400 {
		t.Errorf("more memory than the NAS has: %d", code)
	}
	a.Post("/api/apps/installed/immich/resources", map[string]any{"cpus": 2, "memory": 2048}, &job)
	a.WaitJob(job)
	vals = appValues(a, "immich")
	if get(vals, "resources.limits.memory") != float64(2048) || get(vals, "resources.limits.cpus") != float64(2) || get(vals, "resources.gpus") == nil {
		t.Errorf("after the change: %v", get(vals, "resources"))
	}

	// Move apps to tank with their data: Immich comes along.
	if code := a.Do("PUT", "/api/apps/pool", map[string]any{"pool": "fast", "move": true}, nil); code != 409 {
		t.Errorf("moving to the same pool: %d", code)
	}
	a.Put("/api/apps/pool", map[string]any{"pool": "tank", "move": true}, &job)
	a.WaitJob(job)
	if ov := overview(t, a); ov["immich"].Name == "" {
		t.Errorf("immich should move along: %+v", ov)
	}
	// Without moving them, apps stay behind on tank and come back with it.
	a.Put("/api/apps/pool", map[string]any{"pool": "fast", "move": false}, &job)
	a.WaitJob(job)
	if ov := overview(t, a); len(ov) != 0 {
		t.Errorf("apps left on tank should not be listed: %+v", ov)
	}
	a.Put("/api/apps/pool", map[string]any{"pool": "tank"}, &job)
	a.WaitJob(job)
	if ov := overview(t, a); ov["immich"].Name == "" {
		t.Errorf("immich should be back: %+v", ov)
	}
}
