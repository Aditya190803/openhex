package apps

import (
	"encoding/base64"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// q is a question in the shape of the real catalog's questions.yaml.
func q(variable, label, desc string, schema map[string]any) map[string]any {
	return map[string]any{"variable": variable, "label": label, "description": desc, "schema": schema}
}

func str(extra map[string]any) map[string]any {
	s := map[string]any{"type": "string", "required": true, "default": ""}
	for k, v := range extra {
		s[k] = v
	}
	return s
}

func port(name string, n int) map[string]any {
	return q(name, name, "", map[string]any{"type": "dict", "attrs": []any{
		q("port_number", "Port Number", "", map[string]any{"type": "int", "default": n, "required": true, "min": 1, "max": 65535})}})
}

// formOf builds an app's form from its own settings plus network ports.
func formOf(t *testing.T, app string, attrs []any, ports ...any) Form {
	t.Helper()
	sch := map[string]any{"questions": []any{
		q(app, "", "", map[string]any{"type": "dict", "attrs": attrs}),
		q("network", "", "", map[string]any{"type": "dict", "attrs": ports}),
	}}
	b, _ := json.Marshal(sch)
	var s Schema
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return BuildForm(s)
}

func autoOf(f Form, p string) string {
	if fl := f.FieldByPath(p); fl != nil {
		return fl.Auto
	}
	return "missing"
}

func TestSecretFormats(t *testing.T) {
	priv := func(extra map[string]any) map[string]any {
		m := map[string]any{"private": true}
		for k, v := range extra {
			m[k] = v
		}
		return str(m)
	}
	f := formOf(t, "app", []any{
		q("app_key", "App Key", "Must be exactly 32 characters long.</br>Use `openssl rand -hex 16` to generate a valid key", priv(map[string]any{"min_length": 32, "max_length": 32})),
		q("files_key", "Files Key", "32 random bytes in base64 (openssl rand -base64 32). Keep a copy off the server.", priv(map[string]any{"valid_chars": "^[A-Za-z0-9+/]{43}=$"})),
		q("master_key", "Master Key", "Generate a strong key beginning with sk-.", priv(map[string]any{"min_length": 32, "valid_chars": "^sk-.+$"})),
		q("laravel_key", "App Key", "Must be either exactly 32 characters long,</br>or a base64 encoded 32 byte key prefixed with [base64:]", priv(map[string]any{"valid_chars": `^base64:[A-Za-z0-9+/]{43}=$`})),
		q("encryption_key", "Encryption Key", "", priv(map[string]any{"min_length": 64, "max_length": 64, "valid_chars": "^[a-f0-9]+$"})),
		q("small_b64", "Application Key", "The app key must be a 16, 24 or 32 byte long Base64 encoded string: `openssl rand -base64 32`", priv(map[string]any{"min_length": 16, "max_length": 32})),
		q("auth_secret", "Auth Secret", "Generate a random 32-byte key using `openssl rand -base64 32` and remove any trailing `=` characters", priv(nil)),
		q("admin_password", "Admin Password", "At least 12 characters, one of them neither a letter nor a digit.", priv(map[string]any{"min_length": 12})),
		q("tmdb_api_key", "TMDB API Key", "Your TMDB key.", priv(nil)),
		q("api_key", "API Key", "The API key for the Recyclarr server.", priv(nil)),
		q("token", "Token", "Generate it in Dockhand under Settings.", priv(map[string]any{"min_length": 24})),
		q("password_hash", "Password hash", "Argon2id PHC string.", priv(nil)),
	})
	checks := map[string]*regexp.Regexp{
		"app.app_key":        regexp.MustCompile(`^[0-9a-f]{32}$`),
		"app.files_key":      regexp.MustCompile(`^[A-Za-z0-9+/]{43}=$`),
		"app.master_key":     regexp.MustCompile(`^sk-[A-Za-z0-9]{29,}$`),
		"app.laravel_key":    regexp.MustCompile(`^base64:[A-Za-z0-9+/]{43}=$`),
		"app.encryption_key": regexp.MustCompile(`^[a-f0-9]{64}$`),
		"app.small_b64":      regexp.MustCompile(`^[A-Za-z0-9+/]{32}$`),
		"app.auth_secret":    regexp.MustCompile(`^[A-Za-z0-9+/]{43}$`),
		"app.admin_password": regexp.MustCompile(`^[A-Za-z0-9]{8,}Kq7-$`),
	}
	for p, re := range checks {
		fl := f.FieldByPath(p)
		if fl == nil || fl.Auto != AutoSecret || !fl.AutoSecret {
			t.Errorf("%s should be made up: %+v", p, fl)
			continue
		}
		if v := generateSecret(*fl); !re.MatchString(v) {
			t.Errorf("%s: %q does not match %s", p, v, re)
		}
	}
	if b, err := base64.StdEncoding.DecodeString(generateSecret(*f.FieldByPath("app.small_b64"))); err != nil || len(b) != 24 {
		t.Errorf("a 24-byte key fits in 32 characters: %v %d", err, len(b))
	}
	for _, p := range []string{"app.tmdb_api_key", "app.api_key", "app.token", "app.password_hash"} {
		if fl := f.FieldByPath(p); fl == nil || fl.Auto != "" || fl.AutoSecret {
			t.Errorf("%s comes from elsewhere and must be asked: %+v", p, fl)
		}
	}
	ask := map[string]bool{}
	for _, a := range Ask(f) {
		ask[a.Path] = true
	}
	if len(ask) != 4 || !ask["app.tmdb_api_key"] || !ask["app.password_hash"] {
		t.Errorf("ask: %v", ask)
	}
	// Generated values pass BuildValues; only the ones people need later are returned.
	vals, secrets, errs := BuildValues(f, map[string]any{"app.tmdb_api_key": "k", "app.api_key": "k", "app.token": strings.Repeat("t", 24), "app.password_hash": "h"})
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	shown := []string{}
	for _, s := range secrets {
		shown = append(shown, s.Path)
		if GetPath(vals, s.Path) != s.Value {
			t.Errorf("%s not used", s.Path)
		}
	}
	if strings.Join(shown, ",") != "app.files_key,app.master_key,app.admin_password" {
		t.Errorf("shown after install: %v", shown)
	}
}

func TestAddressesAndNames(t *testing.T) {
	f := formOf(t, "lens", []any{
		q("frontend_url", "Frontend URL", "Full URL where the frontend will be accessible.", str(nil)),
		q("api_url", "API URL", "Backend API URL for frontend.", str(nil)),
		q("hostname", "Hostname", "The hostname or IP address where the backend will be accessible.", str(nil)),
		q("server_name", "Server Name", "Only host:port, without http(s):// prefix.", str(nil)),
		q("host", "Host", "The host you use to access it.</br>Do NOT include the protocol or the port.", str(nil)),
		q("site_url", "Site URL", "The URL users open it at, with a trailing slash.", str(map[string]any{"type": "uri"})),
		q("public_url", "Public URL", "The URL users open it at. Must be HTTPS.", str(nil)),
		q("immich_url", "Immich URL", "The URL of the Immich instance to connect to.", str(nil)),
		q("server_ip", "Server IP", "The IP address of the Tdarr server.", str(nil)),
		q("admin_username", "Admin Username", "", str(nil)),
		q("admin_email", "Admin Email", "", str(nil)),
		q("database", "Database", "The database name.", str(nil)),
		q("soulseek_username", "Soulseek Username", "Your Soulseek network username.", str(nil)),
		q("mqtt", "MQTT", "", map[string]any{"type": "dict", "attrs": []any{
			q("user", "User", "The MQTT user.", str(nil)),
			q("password", "Password", "The MQTT password.", str(map[string]any{"private": true}))}}),
	}, port("frontend_port", 30306), port("backend_port", 30305))
	moved := ApplyContext(&f, installContext{UsedPorts: map[int]bool{30306: true}, Auto: AutoContext{Host: "192.168.1.10", AppName: "my-lens"}})
	if !moved {
		t.Error("the taken frontend port should move")
	}
	want := map[string]any{
		"lens.frontend_url":   "http://192.168.1.10:30307",
		"lens.api_url":        "http://192.168.1.10:30305",
		"lens.hostname":       "192.168.1.10",
		"lens.server_name":    "192.168.1.10:30307",
		"lens.host":           "192.168.1.10",
		"lens.site_url":       "http://192.168.1.10:30307/",
		"lens.admin_username": "admin",
		"lens.database":       "my_lens",
	}
	for p, v := range want {
		if fl := f.FieldByPath(p); fl == nil || fl.Default != v || !fl.Filled {
			t.Errorf("%s: want %v, got %+v", p, v, fl)
		}
	}
	ask := []string{}
	for _, a := range Ask(f) {
		ask = append(ask, lastSeg(a.Path))
	}
	// No email known: the person is asked for it, in plain words.
	if strings.Join(ask, ",") != "public_url,immich_url,server_ip,admin_email,soulseek_username,user,password" {
		t.Errorf("asked: %v", ask)
	}
	for _, a := range Ask(f) {
		if a.Path == "lens.admin_email" && a.Label != "Your email address" {
			t.Errorf("email label: %q", a.Label)
		}
	}
	ApplyContext(&f, installContext{UsedPorts: map[int]bool{30306: true}, Auto: AutoContext{Host: "nas.local", AppName: "lens", Email: "sam@example.com"}})
	if fl := f.FieldByPath("lens.admin_email"); fl.Default != "sam@example.com" {
		t.Errorf("email: %+v", fl)
	}

	// A port the person changed moves the address with it; an address they typed stays.
	answers := map[string]any{"network.frontend_port.port_number": 31000, "lens.frontend_url": "http://nas.local:30307",
		"lens.api_url": "https://api.example.com"}
	KeepUntouched(f, answers)
	UsePorts(&f, answers)
	Autofill(&f, AutoContext{Host: "nas.local", AppName: "lens", Email: "sam@example.com"})
	vals, _, _ := BuildValues(f, answers)
	if GetPath(vals, "lens.frontend_url") != "http://nas.local:31000" || GetPath(vals, "lens.api_url") != "https://api.example.com" {
		t.Errorf("addresses: %v %v", GetPath(vals, "lens.frontend_url"), GetPath(vals, "lens.api_url"))
	}
}

func TestSignInDetails(t *testing.T) {
	f := formOf(t, "paperless", []any{
		q("admin_user", "Admin User", "", str(nil)),
		q("admin_password", "Admin Password", "", str(map[string]any{"private": true})),
		q("db_password", "Database Password", "", str(map[string]any{"private": true})),
		q("secret_key", "Secret Key", "", str(map[string]any{"private": true})),
	}, port("web_port", 30070))
	ApplyContext(&f, installContext{UsedPorts: map[int]bool{}, Auto: AutoContext{Host: "10.0.0.2", AppName: "paperless"}})
	if a := Ask(f); len(a) != 0 {
		t.Fatalf("nothing to ask: %+v", a)
	}
	_, secrets, errs := BuildValues(f, map[string]any{})
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	if len(secrets) != 2 || secrets[0].Kind != "user" || secrets[0].Value != "admin" || secrets[1].Path != "paperless.admin_password" {
		t.Errorf("sign-in details: %+v", secrets)
	}
}

func TestPlan(t *testing.T) {
	f := formOf(t, "jellyfin", []any{}, port("web_port", 30013))
	f.ExtraStorage = "storage.additional_storage"
	f.Storage = []StorageSlot{{Path: "storage.config", Key: "config", Label: "Config", DefaultMode: "new"}}
	shared := []SharedFolder{{Name: "tank/Movies", Path: "/mnt/tank/Movies", Leaf: "Movies"},
		{Name: "tank/Documents", Path: "/mnt/tank/Documents", Leaf: "Documents"}, {Name: "tank/Music", Path: "/mnt/tank/Music", Leaf: "Music"}}
	p := MakePlan(f, PlanInput{CatalogApp: "jellyfin", Categories: []string{"media"}, AppName: "jellyfin", Pool: "tank",
		Host: "192.168.1.10", Shared: shared, TimeZone: "Europe/Berlin"})
	if p.Folder != "tank/jellyfin" || p.Address != "http://192.168.1.10:30013" || !p.Media || !p.ReadOnly {
		t.Errorf("plan: %+v", p)
	}
	sel := []string{}
	for _, s := range p.Shared {
		if s.Selected {
			sel = append(sel, s.Leaf+"="+s.MountPath)
		}
	}
	if strings.Join(sel, ",") != "Movies=/media/Movies,Music=/media/Music" {
		t.Errorf("likely folders: %v", sel)
	}
	text := strings.Join(p.Lines, " ")
	for _, w := range []string{"Installs on the tank pool, with its files in tank/jellyfin.", "Opens at http://192.168.1.10:30013.",
		"Can see your Movies and Music folders, read only."} {
		if !strings.Contains(text, w) {
			t.Errorf("plan should say %q: %v", w, p.Lines)
		}
	}
	// Apps not set up and one pool: that pool, set up first.
	p = MakePlan(f, PlanInput{CatalogApp: "vaultwarden", AppName: "vaultwarden", Pools: []PlanPool{{Name: "tank", Healthy: true}}, Host: "nas"})
	if p.Pool != "tank" || !p.NeedsPool || p.Media || p.Why != "" || !strings.Contains(strings.Join(p.Lines, " "), "sets them up on tank first") {
		t.Errorf("one pool: %+v", p)
	}
	// Two pools: the SSD one is recommended for apps, and the sheet says why.
	two := []PlanPool{{Name: "tank", Free: 10 << 40, Kind: "HDD", Healthy: true}, {Name: "fast", Free: 800 << 30, Kind: "SSD", Healthy: true}}
	p = MakePlan(f, PlanInput{CatalogApp: "vaultwarden", AppName: "vaultwarden", Pools: two})
	if p.Pool != "fast" || !p.NeedsPool || len(p.Pools) != 2 || p.Pools[0].Name != "fast" || !strings.Contains(p.Why, "SSD") {
		t.Errorf("two pools: %+v", p)
	}
	// A degraded SSD pool is not recommended; the roomiest healthy one is.
	two[1].Healthy = false
	if name, why := RecommendAppsPool(two); name != "tank" || !strings.Contains(why, "most free space") {
		t.Errorf("degraded SSD: %s %q", name, why)
	}
}

func TestBulkAndResources(t *testing.T) {
	f := formOf(t, "immich", []any{}, port("web_port", 30041))
	f.Storage = []StorageSlot{
		{Path: "storage.data", Key: "data", Label: "Data Storage (aka Upload Location)", DefaultMode: "new"},
		{Path: "storage.ml_cache", Key: "ml_cache", Label: "Machine Learning Cache", DefaultMode: "keep"},
		{Path: "storage.postgres_data", Key: "postgres_data", Label: "Postgres Data Storage", DefaultMode: "new"},
	}
	f.Advanced = append(f.Advanced, FieldGroup{Title: "Resources", Fields: []Field{
		{Path: "resources.limits.cpus", Kind: "number", Default: float64(2)},
		{Path: "resources.limits.memory", Kind: "number", Default: float64(4096)}}})
	MarkBulk(&f, "immich", "Immich")
	if !f.Storage[0].Bulk || f.Storage[0].What != "photos" || f.Storage[1].Bulk || f.Storage[2].Bulk {
		t.Fatalf("immich slots: %+v", f.Storage)
	}
	pools := []PlanPool{{Name: "fast", Free: 800 << 30, Kind: "SSD", Healthy: true}, {Name: "tank", Free: 10 << 40, Kind: "HDD", Healthy: true}}
	p := MakePlan(f, PlanInput{CatalogApp: "immich", Title: "Immich", AppName: "immich", Pool: "fast", Pools: pools,
		NAS: NASSize{Cores: 12, Memory: 32768}})
	if p.Bulk == nil || p.Bulk.Question != "Where should Immich keep your photos?" || p.Bulk.Pool != "tank" ||
		strings.Join(p.Bulk.Slots, ",") != "storage.data" {
		t.Errorf("bulk: %+v", p.Bulk)
	}
	if p.Folder != "fast/immich" || p.Resources == nil || p.Resources.CPUs != 2 || p.Resources.Memory != 4096 || p.Resources.NASCores != 12 {
		t.Errorf("folder and resources: %+v %+v", p, p.Resources)
	}
	text := strings.Join(p.Lines, " ")
	for _, w := range []string{"Keeps your photos in a new folder, tank/immich/data.", "Uses up to 2 cores and 4 GB of memory."} {
		if !strings.Contains(text, w) {
			t.Errorf("plan should say %q: %v", w, p.Lines)
		}
	}
	// Small data on fast, photos on tank: one parent folder on each pool.
	vals := map[string]any{}
	plan, errs := PlanStorage(f, vals, "fast", "immich", map[string]StorageChoice{"storage.data": {Mode: "new", Pool: "tank"}}, nil, nil)
	if len(errs) != 0 || strings.Join(plan.Datasets, ",") != "tank/immich,tank/immich/data,fast/immich,fast/immich/postgres_data" {
		t.Errorf("datasets: %v %v", plan.Datasets, errs)
	}
	if GetPath(vals, "storage.data.host_path_config.path") != "/mnt/tank/immich/data" {
		t.Errorf("photos path: %v", GetPath(vals, "storage.data"))
	}
	for _, c := range []struct {
		cpus, mem int
		ok        bool
	}{{2, 4096, true}, {0, 4096, false}, {13, 4096, false}, {12, 32768, true}, {2, 40000, false}, {2, 100, false}} {
		if msg := CheckResources(c.cpus, c.mem, NASSize{Cores: 12, Memory: 32768}); (msg == "") != c.ok {
			t.Errorf("CheckResources(%d, %d) = %q", c.cpus, c.mem, msg)
		}
	}
	if memText(4096) != "4 GB" || memText(512) != "512 MB" || memText(1536) != "1.5 GB" {
		t.Error("memText")
	}
}

func TestBulkKind(t *testing.T) {
	for _, c := range []struct {
		app, key, label, want string
	}{
		{"immich", "data", "Data Storage (aka Upload Location)", "photos"},
		{"nextcloud", "data", "Nextcloud User Data Storage", "files"},
		{"paperless-ngx", "media", "Paperless-ngx Media Storage", "documents"},
		{"paperless-ngx", "consume", "Paperless-ngx Consume Storage", "documents"},
		{"paperless-ngx", "data", "Paperless-ngx Data Storage", ""},
		{"paperless-ngx", "postgres_data", "Paperless-ngx Postgres Data Storage", ""},
		{"photoprism", "originals", "Photoprism Originals Storage", "photos"},
		{"photoprism", "storage", "Photoprism Storage", ""},
		{"qbittorrent", "downloads", "qBittorrent Downloads Storage", "downloads"},
		{"qbittorrent", "config", "qBittorrent Config Storage", ""},
		{"navidrome", "music", "Navidrome Music Storage", "music"},
		{"vaultwarden", "data", "Vaultwarden Data Storage", ""},
		{"jellyfin", "cache", "Jellyfin Cache Storage", ""},
		{"photoview", "media_cache", "Media Cache Storage", ""},
		{"localai", "models", "Models Storage", "models"},
		{"crafty-4", "backups", "Crafty 4 Backups Storage", "backups"},
		{"audiobookshelf", "metadata", "Audiobookshelf Metadata Storage", ""},
	} {
		ok, what := BulkKind(c.app, "", StorageSlot{Key: c.key, Label: c.label})
		if ok != (c.want != "") || what != c.want {
			t.Errorf("%s %s: %v %q, want %q", c.app, c.key, ok, what, c.want)
		}
	}
}

func TestFieldLinkAndHelp(t *testing.T) {
	desc := "Your private Debrid-Link API key.\nCreate one at https://debrid-link.com/webapp/apikey (Premium is required)."
	if l := fieldLink(desc); l != "https://debrid-link.com/webapp/apikey" {
		t.Errorf("link: %q", l)
	}
	if l := fieldLink("Example: http://192.168.1.10:30000 or https://app.example.com"); l != "" {
		t.Errorf("examples are not links: %q", l)
	}
	h := plainHelp(Field{Help: "The key.\nGenerate with openssl rand -hex 32\nExamples:\n- foo"})
	if h != "The key." {
		t.Errorf("help: %q", h)
	}
}
