package apps

import (
	"encoding/json"
	"strings"
	"testing"
)

// A trimmed copy of the real Tailscale and Immich questions.yaml shapes.
const testSchema = `{
 "groups": [{"name": "Demo Configuration"}, {"name": "Network Configuration"}, {"name": "Storage Configuration"}],
 "questions": [
  {"variable": "TZ", "label": "Timezone", "group": "Demo Configuration",
   "schema": {"type": "string", "default": "Etc/UTC", "required": true, "$ref": ["definitions/timezone"]}},
  {"variable": "demo", "label": "", "group": "Demo Configuration", "schema": {"type": "dict", "attrs": [
    {"variable": "hostname", "label": "Hostname", "description": "The hostname.</br>Lowercase only.",
     "schema": {"type": "string", "default": "truenas-scale", "valid_chars": "^[a-z0-9-]+$", "valid_chars_error": "Only lowercase letters.", "required": true}},
    {"variable": "auth_key", "label": "Auth Key", "schema": {"type": "string", "default": "", "required": true, "private": true}},
    {"variable": "db_password", "label": "Database Password", "schema": {"type": "string", "default": "", "required": true, "private": true}},
    {"variable": "claim_token", "label": "Claim Token", "schema": {"type": "string", "default": "", "private": true}},
    {"variable": "public", "label": "Public", "schema": {"type": "boolean", "default": false}},
    {"variable": "admin_password", "label": "Admin Password", "schema": {"type": "string", "required": true, "private": true, "show_if": [["public", "=", false]]}},
    {"variable": "mode", "label": "Mode", "schema": {"type": "string", "default": "a", "enum": [{"value": "a", "description": "Mode A"}, {"value": "b", "description": "Mode B"}]}},
    {"variable": "routes", "label": "Routes", "schema": {"type": "list", "default": [], "items": [{"variable": "route", "label": "Route", "schema": {"type": "string"}}]}},
    {"variable": "envs", "label": "Envs", "schema": {"type": "list", "default": [], "items": [{"variable": "env", "label": "Env", "schema": {"type": "dict", "attrs": []}}]}},
    {"variable": "secret_id", "label": "Hidden", "schema": {"type": "string", "default": "x", "hidden": true}}
  ]}},
  {"variable": "network", "label": "", "group": "Network Configuration", "schema": {"type": "dict", "attrs": [
    {"variable": "web_port", "label": "WebUI Port", "schema": {"type": "dict", "attrs": [
      {"variable": "port_number", "label": "Port Number", "schema": {"type": "int", "default": 30013, "min": 1, "max": 65535, "required": true}}]}},
    {"variable": "dhcp_enabled", "label": "DHCP", "schema": {"type": "boolean", "default": false}},
    {"variable": "dhcp_start", "label": "Start", "schema": {"type": "ipaddr", "required": true, "default": "", "show_if": [["dhcp_enabled", "=", true]]}}
  ]}},
  {"variable": "storage", "label": "", "group": "Storage Configuration", "schema": {"type": "dict", "attrs": [
    {"variable": "data", "label": "Data Storage", "schema": {"type": "dict", "attrs": [
      {"variable": "type", "label": "Type", "schema": {"type": "string", "default": "ix_volume", "required": true,
        "enum": [{"value": "host_path", "description": "Host Path"}, {"value": "ix_volume", "description": "ixVolume"}]}},
      {"variable": "ix_volume_config", "label": "ixVolume", "schema": {"type": "dict", "show_if": [["type", "=", "ix_volume"]], "attrs": []}},
      {"variable": "host_path_config", "label": "Host Path", "schema": {"type": "dict", "show_if": [["type", "=", "host_path"]], "attrs": [
        {"variable": "acl_enable", "label": "ACL", "schema": {"type": "boolean", "default": false}},
        {"variable": "auto_permissions", "label": "Auto", "schema": {"type": "boolean", "default": false}},
        {"variable": "path", "label": "Path", "schema": {"type": "hostpath", "required": true}}]}}]}},
    {"variable": "cache", "label": "Cache", "schema": {"type": "dict", "attrs": [
      {"variable": "type", "label": "Type", "schema": {"type": "string", "default": "temporary", "required": true,
        "enum": [{"value": "host_path", "description": "Host Path"}, {"value": "ix_volume", "description": "ixVolume"}, {"value": "temporary", "description": "Temporary"}]}},
      {"variable": "host_path_config", "label": "Host Path", "schema": {"type": "dict", "attrs": []}}]}},
    {"variable": "additional_storage", "label": "Additional Storage", "schema": {"type": "list", "default": [], "items": []}}
  ]}}
 ]}`

func testForm(t *testing.T) Form {
	t.Helper()
	var s Schema
	if err := json.Unmarshal([]byte(testSchema), &s); err != nil {
		t.Fatal(err)
	}
	return BuildForm(s)
}

func paths(fs []Field) []string {
	out := []string{}
	for _, f := range fs {
		out = append(out, f.Path)
	}
	return out
}

func TestBuildForm(t *testing.T) {
	f := testForm(t)
	main := strings.Join(paths(f.Main), ",")
	if main != "demo.auth_key,demo.db_password,demo.claim_token,demo.admin_password" {
		t.Fatalf("main fields: %s", main)
	}
	if f.FieldByPath("demo.secret_id") != nil {
		t.Error("hidden field should be skipped")
	}
	if f.FieldByPath("demo.envs") != nil {
		t.Error("list of dicts should be skipped")
	}
	if fl := f.FieldByPath("demo.routes"); fl == nil || fl.Kind != "list" {
		t.Errorf("simple list should be a list field: %+v", fl)
	}
	if fl := f.FieldByPath("demo.mode"); fl == nil || fl.Kind != "select" || len(fl.Options) != 2 || fl.Options[1].Label != "Mode B" {
		t.Errorf("enum: %+v", fl)
	}
	if fl := f.FieldByPath("demo.hostname"); fl == nil || fl.Help != "The hostname.\nLowercase only." || fl.Pattern == "" {
		t.Errorf("hostname: %+v", fl)
	}
	if fl := f.FieldByPath("network.web_port.port_number"); fl == nil || fl.Label != "WebUI Port: Port Number" || fl.Kind != "number" {
		t.Errorf("port label: %+v", fl)
	}
	if fl := f.FieldByPath("network.dhcp_start"); fl == nil || len(fl.ShowIf) != 1 || fl.ShowIf[0].Path != "network.dhcp_enabled" {
		t.Errorf("show_if path: %+v", fl)
	}
	if fl := f.FieldByPath("TZ"); fl == nil || fl.Ref != "timezone" {
		t.Errorf("timezone ref: %+v", fl)
	}
	auth, db := f.FieldByPath("demo.auth_key"), f.FieldByPath("demo.db_password")
	if auth.AutoSecret || !db.AutoSecret || auth.Kind != "password" {
		t.Errorf("auto secret: auth=%v db=%v", auth.AutoSecret, db.AutoSecret)
	}
	if len(f.Storage) != 2 || f.Storage[0].Path != "storage.data" || f.Storage[0].DefaultMode != "new" || !f.Storage[0].AutoPermissions {
		t.Fatalf("storage: %+v", f.Storage)
	}
	if f.Storage[1].DefaultMode != "keep" || !strings.Contains(f.Storage[1].KeepLabel, "Temporary") {
		t.Errorf("temp storage: %+v", f.Storage[1])
	}
	if f.ExtraStorage != "storage.additional_storage" {
		t.Errorf("extra storage: %q", f.ExtraStorage)
	}
	if f.FieldByPath("storage.data.host_path_config.path") != nil {
		t.Error("storage internals must not be form fields")
	}
	if len(f.Advanced) == 0 || f.Advanced[0].Title != "Demo" {
		t.Errorf("groups: %+v", f.Advanced)
	}
}

func TestBuildValues(t *testing.T) {
	f := testForm(t)
	f.SetDefault("TZ", "Europe/Berlin")
	vals, secrets, errs := BuildValues(f, map[string]any{
		"demo.auth_key": "tskey-abc", "demo.hostname": "mynas", "network.web_port.port_number": "30100",
		"demo.routes": "10.0.0.0/24\n\n192.168.1.0/24", "demo.mode": "a", "unknown.key": "ignored",
	})
	if len(errs) != 0 {
		t.Fatalf("errors: %+v", errs)
	}
	if GetPath(vals, "demo.auth_key") != "tskey-abc" || GetPath(vals, "demo.hostname") != "mynas" {
		t.Errorf("values: %v", vals)
	}
	if GetPath(vals, "network.web_port.port_number") != int64(30100) {
		t.Errorf("port: %#v", GetPath(vals, "network.web_port.port_number"))
	}
	if GetPath(vals, "TZ") != "Europe/Berlin" {
		t.Errorf("time zone default should be sent: %v", vals["TZ"])
	}
	if GetPath(vals, "demo.mode") != nil {
		t.Error("unchanged defaults should be left to TrueNAS")
	}
	if r, _ := GetPath(vals, "demo.routes").([]any); len(r) != 2 {
		t.Errorf("routes: %v", GetPath(vals, "demo.routes"))
	}
	if GetPath(vals, "unknown") != nil || GetPath(vals, "network.dhcp_start") != nil {
		t.Errorf("unexpected values: %v", vals)
	}
	// Both passwords are made up; only the admin's is shown (the database's
	// stays in the app's settings).
	if len(secrets) != 1 || secrets[0].Path != "demo.admin_password" || secrets[0].Kind != "secret" {
		t.Fatalf("want the admin password as the one sign-in detail, got %+v", secrets)
	}
	if len(secrets[0].Value) < 24 || GetPath(vals, secrets[0].Path) != secrets[0].Value {
		t.Errorf("secret %+v not in values", secrets[0])
	}
	db, _ := GetPath(vals, "demo.db_password").(string)
	if len(db) < 24 || db == secrets[0].Value {
		t.Errorf("database password should be made up too, and differ: %q", db)
	}

	// Missing required key, bad pattern, out of range, show_if field required.
	_, _, errs = BuildValues(f, map[string]any{"demo.hostname": "My NAS", "network.web_port.port_number": 70000,
		"network.dhcp_enabled": true, "demo.mode": "zzz"})
	got := map[string]string{}
	for _, e := range errs {
		got[e.Path] = e.Message
	}
	for _, p := range []string{"demo.auth_key", "demo.hostname", "network.web_port.port_number", "network.dhcp_start", "demo.mode"} {
		if got[p] == "" {
			t.Errorf("want an error for %s, got %v", p, got)
		}
	}
	if !strings.Contains(got["demo.hostname"], "Only lowercase letters.") {
		t.Errorf("pattern error should use the schema's message: %q", got["demo.hostname"])
	}
	// Admin password hidden when public is on: no secret made for it.
	vals, secrets, _ = BuildValues(f, map[string]any{"demo.auth_key": "k", "demo.public": true})
	if len(secrets) != 0 || GetPath(vals, "demo.admin_password") != nil || GetPath(vals, "demo.db_password") == nil {
		t.Errorf("hidden password should not be generated: %+v %v", secrets, vals)
	}
}

func TestPlanStorage(t *testing.T) {
	f := testForm(t)
	vals := map[string]any{}
	shared := []string{"/mnt/tank/Movies", "/mnt/tank/Photos"}
	plan, errs := PlanStorage(f, vals, "tank", "demo", nil,
		[]ExtraFolder{{Path: "/mnt/tank/Movies", MountPath: "/media/Movies", ReadOnly: true}}, shared)
	if len(errs) != 0 {
		t.Fatalf("errors: %+v", errs)
	}
	if strings.Join(plan.Datasets, ",") != "tank/demo,tank/demo/data" {
		t.Errorf("datasets: %v", plan.Datasets)
	}
	if GetPath(vals, "storage.data.type") != "host_path" || GetPath(vals, "storage.data.host_path_config.path") != "/mnt/tank/demo/data" ||
		GetPath(vals, "storage.data.host_path_config.auto_permissions") != true {
		t.Errorf("data slot: %v", vals["storage"])
	}
	if GetPath(vals, "storage.cache") != nil {
		t.Error("temporary slot should keep the app's default")
	}
	extra, _ := GetPath(vals, "storage.additional_storage").([]any)
	if len(extra) != 1 || extra[0].(map[string]any)["mount_path"] != "/media/Movies" || extra[0].(map[string]any)["read_only"] != true {
		t.Errorf("extra: %v", extra)
	}

	vals = map[string]any{}
	plan, errs = PlanStorage(f, vals, "tank", "demo", map[string]StorageChoice{
		"storage.data": {Mode: "existing", Path: "/mnt/tank/Photos/"}, "storage.cache": {Mode: "new"}}, nil, shared)
	if len(errs) != 0 || GetPath(vals, "storage.data.host_path_config.path") != "/mnt/tank/Photos" ||
		strings.Join(plan.Datasets, ",") != "tank/demo,tank/demo/cache" {
		t.Errorf("existing: %v %v %v", errs, vals, plan.Datasets)
	}
	if GetPath(vals, "storage.data.host_path_config.auto_permissions") != nil {
		t.Error("never change permissions of an existing shared folder")
	}

	_, errs = PlanStorage(f, map[string]any{}, "tank", "demo", map[string]StorageChoice{
		"storage.data": {Mode: "existing", Path: "/mnt/tank/ix-apps"}},
		[]ExtraFolder{{Path: "/etc", MountPath: "/x"}, {Path: "/mnt/tank/Movies", MountPath: "relative"},
			{Path: "/mnt/tank/Movies", MountPath: "/m"}, {Path: "/mnt/tank/Photos", MountPath: "/m"}}, shared)
	if len(errs) != 4 {
		t.Errorf("want 4 errors, got %+v", errs)
	}
}

func TestValidateAppName(t *testing.T) {
	for name, ok := range map[string]bool{"jellyfin": true, "my-app-2": true, "a": true, "": false, "2app": false,
		"My-App": false, "app-": false, "app_x": false, "with space": false, strings.Repeat("a", 41): false, strings.Repeat("a", 40): true} {
		if got := ValidateAppName(name) == ""; got != ok {
			t.Errorf("ValidateAppName(%q) ok=%v, want %v", name, got, ok)
		}
	}
	if n := SuggestName("jellyfin", map[string]bool{"jellyfin": true, "jellyfin-2": true}); n != "jellyfin"+"-3" {
		t.Errorf("suggest: %s", n)
	}
	if n := SuggestName("Home Assistant", nil); n != "home-assistant" {
		t.Errorf("suggest: %s", n)
	}
	if n := SuggestName("2fauth", nil); ValidateAppName(n) != "" {
		t.Errorf("suggest gave an invalid name %q", n)
	}
}

func TestHelpers(t *testing.T) {
	if CompareVersions("1.10.0", "1.9.3") != 1 || CompareVersions("1.2", "1.2.0") != 0 || CompareVersions("1.2.3", "1.2.4") != -1 {
		t.Error("CompareVersions")
	}
	if appVersion("12.4_1.3.27", "x") != "12.4" || appVersion("", "1.0") != "1.0" {
		t.Error("appVersion")
	}
	got := ReadmeText(`<h1>Jellyfin</h1> <p><a href="x">Jellyfin</a> is &amp; free.</p><!-- c --><p>Two</p>`)
	if got != "Jellyfin\n\nJellyfin is & free.\n\nTwo" {
		t.Errorf("ReadmeText: %q", got)
	}
	if s := RandomSecret(30); len(s) != 30 || strings.ContainsAny(s, "0O1lI") {
		t.Errorf("RandomSecret: %q", s)
	}
	for in, ok := range map[string]bool{"services:\n  a:\n    image: x\n": true, "": false, "version: 3\n": false,
		"services:\n\ta:\n": false, "services:\n  a:\n    volumes: [/mnt/tank/ix-apps:/x]\n": false} {
		if (ValidateCompose(in) == "") != ok {
			t.Errorf("ValidateCompose(%q) = %q", in, ValidateCompose(in))
		}
	}
	if a := TailscaleAddresses([]string{"192.168.1.5", "100.101.102.103", "100.128.0.1", "fd7a::1"}); len(a) != 1 || a[0] != "100.101.102.103" {
		t.Errorf("TailscaleAddresses: %v", a)
	}
	if ValidateTailscale("tskey-auth-abc", "my-nas") != "" || ValidateTailscale("abc", "nas") == "" ||
		ValidateTailscale("tskey-a", "My NAS") == "" || ValidateTailscale("", "nas") == "" {
		t.Error("ValidateTailscale")
	}
	if remoteURL("http://192.168.1.2:30013/web", "100.1.2.3") != "http://100.1.2.3:30013/web" {
		t.Error("remoteURL")
	}
	st := StatusOf("CRASHED")
	if st.Tone != "bad" || st.Help == "" {
		t.Errorf("StatusOf: %+v", st)
	}
	f := FoldersOf(map[string]any{"storage": map[string]any{
		"config": map[string]any{"type": "host_path", "host_path_config": map[string]any{"path": "/mnt/tank/app/config"}},
		"cache":  map[string]any{"type": "temporary"},
		"additional_storage": []any{map[string]any{"type": "host_path", "mount_path": "/media", "read_only": true,
			"host_path_config": map[string]any{"path": "/mnt/tank/Movies"}}},
	}}, nil)
	if len(f) != 3 || f[0].MountPath != "/media" || !f[0].ReadOnly || f[1].Kind != "temporary" || f[2].Path != "/mnt/tank/app/config" {
		t.Errorf("FoldersOf: %+v", f)
	}
}

func TestMergeCatalog(t *testing.T) {
	v := "1.0"
	rank := 50
	rows := []tnAvailable{
		{Name: "zeta", Train: "community", Title: "Zeta", LatestAppVersion: &v},
		{Name: "nextcloud", Train: "community", Title: "Nextcloud (community)"},
		{Name: "nextcloud", Train: "stable", Title: "Nextcloud", Installed: true},
		{Name: "alpha", Train: "community", Title: "Alpha", PopularityRank: &rank},
		{Name: "jellyfin", Train: "community", Title: "Jellyfin"},
	}
	out := MergeCatalog(rows)
	names := []string{}
	for _, o := range out {
		names = append(names, o.Name)
	}
	if strings.Join(names, ",") != "jellyfin,nextcloud,alpha,zeta" {
		t.Errorf("order: %v", names)
	}
	if out[1].Train != "stable" || !out[1].Installed {
		t.Errorf("nextcloud: %+v", out[1])
	}
}
