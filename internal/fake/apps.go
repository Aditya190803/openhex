package fake

// Apps and the apps catalog: app.*, catalog.*.
//
// The catalog comes from the real TrueNAS apps catalog (apps_catalog.go):
// every app of the stable and community trains with its description, and the
// real (trimmed) question schema for the apps OpenHex features, plus a few
// more real schemas in apps_catalog_extra.go. Other apps get a small generic schema. Installed apps go DEPLOYING -> RUNNING and expose a
// web portal on 0.0.0.0, like TrueNAS reports them.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// FakeApp is an installed app in the stand-in TrueNAS.
type FakeApp struct {
	Name         string
	CatalogApp   string
	Train        string
	Version      string
	HumanVersion string
	Custom       bool
	Compose      string
	Values       map[string]any
	State        string // RUNNING, STOPPED, DEPLOYING, CRASHED, STOPPING
	DeployUntil  time.Time
	Meta         map[string]any
	Notes        string
	// Crash makes the app crash once it has deployed (for tests and the demo).
	Crash bool
	// History lists the versions it ran before an upgrade, oldest first:
	// what app.rollback_versions offers (TrueNAS keeps each version's
	// folder until a rollback cleans out the newer ones).
	History []string
}

type catalogDetail struct {
	AppMetadata map[string]any  `json:"app_metadata"`
	Schema      json.RawMessage `json:"schema"`
	Readme      string          `json:"readme"`
}

var (
	catalogOnce    sync.Once
	catalogApps    map[string]map[string]map[string]any
	catalogDetails map[string]catalogDetail
)

func loadCatalog() {
	catalogOnce.Do(func() {
		if err := json.Unmarshal([]byte(catalogAppsJSON), &catalogApps); err != nil {
			panic("fake: bad catalog data: " + err.Error())
		}
		if err := json.Unmarshal([]byte(catalogDetailsJSON), &catalogDetails); err != nil {
			panic("fake: bad catalog details: " + err.Error())
		}
	})
}

var fakeTrains = []string{"stable", "community"}

// Installed returns the installed apps, by name. Call with Mu held.
func (s *Server) Installed() map[string]*FakeApp {
	m, ok := s.Ext["apps.installed"].(map[string]*FakeApp)
	if !ok {
		m = map[string]*FakeApp{}
		s.Ext["apps.installed"] = m
	}
	return m
}

func (s *Server) dockerReady() error {
	if p, _ := s.Ext["docker.pool"].(string); p == "" {
		return Errorf("No pool configured for Docker")
	}
	return nil
}

// catalogEntry returns the catalog info of an app in a train, or nil.
func catalogEntry(train, name string) map[string]any {
	loadCatalog()
	if t, ok := catalogApps[train]; ok {
		return t[name]
	}
	return nil
}

func (s *Server) availableRows() []map[string]any {
	loadCatalog()
	installed := map[string]bool{}
	for _, a := range s.Installed() {
		if !a.Custom {
			installed[a.Train+"/"+a.CatalogApp] = true
		}
	}
	rows := []map[string]any{}
	for _, train := range fakeTrains {
		names := make([]string, 0, len(catalogApps[train]))
		for n := range catalogApps[train] {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			row := map[string]any{}
			for k, v := range catalogApps[train][n] {
				row[k] = v
			}
			row["catalog"] = "TRUENAS"
			row["train"] = train
			row["installed"] = installed[train+"/"+n]
			row["popularity_rank"] = popularity[n]
			row["location"] = "/mnt/.ix-apps/truenas_catalog/trains/" + train + "/" + n
			row["app_readme"] = nil
			row["maintainers"] = []any{map[string]any{"name": "truenas", "email": "dev@truenas.com", "url": "https://www.truenas.com/"}}
			row["screenshots"] = []any{}
			row["sources"] = []any{}
			row["icon_url"] = nil
			row["healthy_error"] = nil
			rows = append(rows, row)
		}
	}
	return rows
}

var popularity = map[string]any{"plex": 1, "jellyfin": 2, "immich": 3, "nextcloud": 4, "qbittorrent": 5, "tailscale": 6,
	"pihole": 7, "vaultwarden": 8, "syncthing": 9, "home-assistant": 10, "audiobookshelf": 11, "navidrome": 12}

func prevVersion(v string) string {
	parts := strings.Split(v, ".")
	n, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil || n == 0 {
		return ""
	}
	parts[len(parts)-1] = strconv.Itoa(n - 1)
	return strings.Join(parts, ".")
}

// genericSchema is used for catalog apps without a bundled schema.
func genericSchema(title string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{
		"groups": []any{
			map[string]any{"name": title + " Configuration", "description": "Configure " + title},
			map[string]any{"name": "Network Configuration", "description": "Configure Network for " + title},
			map[string]any{"name": "Storage Configuration", "description": "Configure Storage for " + title},
		},
		"questions": []any{
			map[string]any{"variable": "TZ", "label": "Timezone", "group": title + " Configuration",
				"schema": map[string]any{"type": "string", "default": "Etc/UTC", "required": true, "$ref": []any{"definitions/timezone"}}},
			map[string]any{"variable": "network", "label": "", "group": "Network Configuration", "schema": map[string]any{"type": "dict", "attrs": []any{
				map[string]any{"variable": "web_port", "label": "WebUI Port", "schema": map[string]any{"type": "dict", "attrs": []any{
					map[string]any{"variable": "bind_mode", "label": "Port Bind Mode", "schema": map[string]any{"type": "string", "default": "published",
						"enum": []any{map[string]any{"value": "published", "description": "Publish port on the host for external access"},
							map[string]any{"value": "exposed", "description": "Expose port for inter-container communication"}}}},
					map[string]any{"variable": "port_number", "label": "Port Number", "schema": map[string]any{"type": "int", "default": 30000 + len(title)*7, "min": 1, "max": 65535, "required": true}},
				}}},
			}}},
			map[string]any{"variable": "storage", "label": "", "group": "Storage Configuration", "schema": map[string]any{"type": "dict", "attrs": []any{
				map[string]any{"variable": "config", "label": title + " Config Storage", "description": "The path to store " + title + " configuration.",
					"schema": map[string]any{"type": "dict", "attrs": []any{
						map[string]any{"variable": "type", "label": "Type", "schema": map[string]any{"type": "string", "required": true, "default": "ix_volume",
							"enum": []any{map[string]any{"value": "host_path", "description": "Host Path (Path that already exists on the system)"},
								map[string]any{"value": "ix_volume", "description": "ixVolume (Dataset created automatically by the system)"}}}},
						map[string]any{"variable": "ix_volume_config", "label": "ixVolume Configuration", "schema": map[string]any{"type": "dict",
							"show_if": []any{[]any{"type", "=", "ix_volume"}}, "attrs": []any{
								map[string]any{"variable": "acl_enable", "label": "Enable ACL", "schema": map[string]any{"type": "boolean", "default": false}},
								map[string]any{"variable": "dataset_name", "label": "Dataset Name", "schema": map[string]any{"type": "string", "required": true, "hidden": true, "default": "config"}},
							}}},
						map[string]any{"variable": "host_path_config", "label": "Host Path Configuration", "schema": map[string]any{"type": "dict",
							"show_if": []any{[]any{"type", "=", "host_path"}}, "attrs": []any{
								map[string]any{"variable": "acl_enable", "label": "Enable ACL", "schema": map[string]any{"type": "boolean", "default": false}},
								map[string]any{"variable": "path", "label": "Host Path", "schema": map[string]any{"type": "hostpath", "required": true,
									"show_if": []any{[]any{"acl_enable", "=", false}}}},
							}}},
					}}},
			}}},
		},
	})
	return b
}

// appDetails builds catalog.get_app_details for an app.
func appDetails(train, name string) (map[string]any, error) {
	e := catalogEntry(train, name)
	if e == nil {
		return nil, Errorf("Unable to locate %q app in %q train", name, train)
	}
	title, _ := e["title"].(string)
	latest, _ := e["latest_version"].(string)
	human, _ := e["latest_human_version"].(string)
	appVersion, _ := e["latest_app_version"].(string)
	d, ok := catalogDetails[train+"/"+name]
	meta := map[string]any{}
	schema := genericSchema(title)
	readme := ""
	if ok {
		for k, v := range d.AppMetadata {
			meta[k] = v
		}
		schema = d.Schema
		readme = d.Readme
	} else {
		if extra, ok := catalogExtraSchemas[train+"/"+name]; ok {
			schema = json.RawMessage(extra)
		}
		for _, k := range []string{"name", "title", "description", "home", "categories"} {
			meta[k] = e[k]
		}
		meta["app_version"] = appVersion
		meta["train"] = train
		meta["keywords"] = e["tags"]
		meta["run_as_context"] = []any{}
		meta["capabilities"] = []any{}
		meta["host_mounts"] = []any{}
	}
	meta["version"] = latest
	schema = withResources(schema, name, title)
	var schemaObj map[string]any
	_ = json.Unmarshal(schema, &schemaObj)
	version := func(v, h string) map[string]any {
		m := map[string]any{}
		for k, val := range meta {
			m[k] = val
		}
		m["version"] = v
		return map[string]any{
			"name": name, "categories": e["categories"], "app_metadata": m, "location": "/mnt/.ix-apps/truenas_catalog/trains/" + train + "/" + name + "/" + v,
			"healthy": true, "supported": true, "healthy_error": nil, "required_features": []any{},
			"version": v, "human_version": h, "home": e["home"], "readme": readme, "changelog": nil,
			"last_update": e["last_update"], "schema": schemaObj, "values": map[string]any{},
		}
	}
	versions := map[string]any{latest: version(latest, human)}
	if pv := prevVersion(latest); pv != "" {
		versions[pv] = version(pv, appVersion+"_"+pv)
	}
	out := map[string]any{}
	for k, v := range e {
		out[k] = v
	}
	out["app_readme"] = readme
	out["versions"] = versions
	out["location"] = "/mnt/.ix-apps/truenas_catalog/trains/" + train + "/" + name
	out["maintainers"] = []any{}
	out["screenshots"] = []any{}
	out["sources"] = []any{}
	out["icon_url"] = nil
	return out, nil
}

// ---- schema defaults (a small version of app.schema.normalize_and_validate_values) ----

type fq struct {
	Variable string `json:"variable"`
	Schema   struct {
		Type     string  `json:"type"`
		Default  any     `json:"default"`
		Required bool    `json:"required"`
		Attrs    []fq    `json:"attrs"`
		ShowIf   [][]any `json:"show_if"`
	} `json:"schema"`
}

func fillDefaults(qs []fq, vals map[string]any, prefix string, missing *[]string) map[string]any {
	out := map[string]any{}
	for k, v := range vals {
		out[k] = v
	}
	for _, q := range qs {
		if _, ok := out[q.Variable]; !ok && q.Schema.Default != nil {
			out[q.Variable] = q.Schema.Default
		}
	}
	for _, q := range qs {
		hidden := false
		for _, c := range q.Schema.ShowIf {
			if len(c) == 3 {
				name, _ := c[0].(string)
				eq := equal(out[name], c[2])
				if (c[1] == "=" && !eq) || (c[1] == "!=" && eq) {
					hidden = true
				}
			}
		}
		if hidden {
			delete(out, q.Variable)
			continue
		}
		switch q.Schema.Type {
		case "dict":
			sub, _ := out[q.Variable].(map[string]any)
			out[q.Variable] = fillDefaults(q.Schema.Attrs, sub, prefix+q.Variable+".", missing)
		case "list":
			if _, ok := out[q.Variable]; !ok {
				out[q.Variable] = []any{}
			}
		default:
			v, ok := out[q.Variable]
			if q.Schema.Required && (!ok || v == nil || v == "") {
				*missing = append(*missing, prefix+q.Variable)
			}
		}
	}
	return out
}

func lookupMap(m map[string]any, path string) any {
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

func toInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	}
	return 0
}

// webPort is the published web port of an app, or 0.
func (a *FakeApp) webPort() int {
	if a.Custom {
		if m := regexp.MustCompile(`(?m)^\s*-\s*["']?(\d+):\d+`).FindStringSubmatch(a.Compose); m != nil {
			n, _ := strconv.Atoi(m[1])
			return n
		}
		return 0
	}
	return toInt(lookupMap(a.Values, "network.web_port.port_number"))
}

func (a *FakeApp) portals() map[string]any {
	p := a.webPort()
	if p == 0 {
		return map[string]any{}
	}
	path := "/"
	switch a.CatalogApp {
	case "plex":
		path = "/web"
	case "pihole":
		path = "/admin/"
	}
	return map[string]any{"Web UI": fmt.Sprintf("http://0.0.0.0:%d%s", p, path)}
}

func (a *FakeApp) services() []string {
	if a.Custom {
		var out []string
		in := false
		for _, l := range strings.Split(a.Compose, "\n") {
			t := strings.TrimRight(l, " \r")
			if strings.TrimSpace(t) == "" || strings.HasPrefix(strings.TrimSpace(t), "#") {
				continue
			}
			if !strings.HasPrefix(t, " ") {
				in = strings.HasPrefix(t, "services:")
				continue
			}
			if in && regexp.MustCompile(`^  [A-Za-z0-9_.-]+:\s*$`).MatchString(t) {
				out = append(out, strings.TrimSuffix(strings.TrimSpace(t), ":"))
			}
		}
		if len(out) == 0 {
			out = []string{a.Name}
		}
		return out
	}
	out := []string{a.CatalogApp}
	if st, ok := a.Values["storage"].(map[string]any); ok {
		if _, ok := st["postgres_data"]; ok {
			out = append(out, "postgres")
		}
	}
	for _, k := range []string{"redis_password"} {
		if sub, ok := a.Values[a.CatalogApp].(map[string]any); ok && sub[k] != nil {
			out = append(out, "redis")
		}
	}
	return out
}

func (a *FakeApp) images() []string {
	if a.Custom {
		var out []string
		for _, m := range regexp.MustCompile(`(?m)^\s*image:\s*["']?([^"'\s]+)`).FindAllStringSubmatch(a.Compose, -1) {
			out = append(out, m[1])
		}
		return out
	}
	img := map[string]string{"jellyfin": "ghcr.io/jellyfin/jellyfin:12.4", "plex": "plexinc/pms-docker:1.43.6.11212-fa660d0cd",
		"immich": "ghcr.io/immich-app/immich-server:v3.4.2", "nextcloud": "nextcloud:35.0.4", "tailscale": "ghcr.io/tailscale/tailscale:v1.106.6",
		"syncthing": "ghcr.io/syncthing/syncthing:2.2.0", "wg-easy": "ghcr.io/wg-easy/wg-easy:15.5.0", "pihole": "ghcr.io/pi-hole/pihole:2026.11.0",
		"vaultwarden": "ghcr.io/dani-garcia/vaultwarden:1.37.5", "navidrome": "ghcr.io/navidrome/navidrome:0.65.0",
		"audiobookshelf": "ghcr.io/advplyr/audiobookshelf:2.39.0", "qbittorrent": "ghcr.io/home-operations/qbittorrent:5.3.1"}[a.CatalogApp]
	if img == "" {
		img = "ghcr.io/example/" + a.CatalogApp + ":latest"
	}
	out := []string{img}
	for _, s := range a.services()[1:] {
		out = append(out, map[string]string{"postgres": "postgres:17", "redis": "valkey/valkey:8"}[s])
	}
	return out
}

func (a *FakeApp) volumes() []any {
	out := []any{}
	st, _ := a.Values["storage"].(map[string]any)
	keys := make([]string, 0, len(st))
	for k := range st {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		switch v := st[k].(type) {
		case map[string]any:
			switch v["type"] {
			case "host_path":
				p, _ := lookupMap(v, "host_path_config.path").(string)
				out = append(out, map[string]any{"source": p, "destination": "/" + k, "mode": "rw", "type": "bind"})
			case "ix_volume":
				out = append(out, map[string]any{"source": "/mnt/.ix-apps/app_mounts/" + a.Name + "/" + k, "destination": "/" + k, "mode": "rw", "type": "bind"})
			}
		case []any:
			for _, e := range v {
				m, _ := e.(map[string]any)
				if m == nil || m["type"] != "host_path" {
					continue
				}
				p, _ := lookupMap(m, "host_path_config.path").(string)
				mode := "rw"
				if m["read_only"] == true {
					mode = "ro"
				}
				out = append(out, map[string]any{"source": p, "destination": m["mount_path"], "mode": mode, "type": "bind"})
			}
		}
	}
	return out
}

func (s *Server) settle(a *FakeApp) {
	if a.State == "DEPLOYING" && !time.Now().Before(a.DeployUntil) {
		a.State = "RUNNING"
		if a.Crash {
			a.State = "CRASHED"
		}
	}
}

func (s *Server) appEntry(a *FakeApp, hostIP string, withConfig bool) map[string]any {
	s.settle(a)
	latest, latestApp := any(nil), any(nil)
	upgrade := false
	if !a.Custom {
		if e := catalogEntry(a.Train, a.CatalogApp); e != nil {
			latest, latestApp = e["latest_version"], e["latest_app_version"]
			if lv, _ := latest.(string); lv != "" && versionLess(a.Version, lv) {
				upgrade = true
			}
		}
	}
	containers := []any{}
	ports := []any{}
	images := []any{}
	vols := []any{}
	if a.State != "STOPPED" {
		state := map[string]string{"RUNNING": "running", "DEPLOYING": "starting", "CRASHED": "crashed", "STOPPING": "running"}[a.State]
		p := a.webPort()
		var portCfg []any
		if p > 0 {
			portCfg = []any{map[string]any{"container_port": p, "protocol": "tcp",
				"host_ports": []any{map[string]any{"host_port": p, "host_ip": "0.0.0.0"}}}}
			ports = portCfg
		}
		imgs := a.images()
		vols = a.volumes()
		for i, svc := range a.services() {
			st := state
			pc := []any{}
			if i == 0 {
				pc = portCfg
			} else if st == "crashed" {
				st = "running"
			}
			img := ""
			if i < len(imgs) {
				img = imgs[i]
			}
			cv := []any{}
			if i == 0 {
				cv = vols
			}
			containers = append(containers, map[string]any{"id": containerID(a, i), "service_name": svc,
				"image": img, "port_config": pc, "state": st, "volume_mounts": cv})
		}
		for _, im := range imgs {
			images = append(images, im)
		}
	}
	portals := a.portals()
	if hostIP != "" {
		for k, v := range portals {
			portals[k] = strings.Replace(v.(string), "0.0.0.0", hostIP, 1)
		}
	}
	var notes any
	if a.Notes != "" {
		notes = a.Notes
	}
	e := map[string]any{
		"name": a.Name, "id": a.Name, "state": a.State, "upgrade_available": upgrade,
		"latest_version": latest, "latest_app_version": latestApp, "image_updates_available": false,
		"custom_app": a.Custom, "migrated": false, "human_version": a.HumanVersion, "version": a.Version,
		"metadata": a.Meta, "notes": notes, "action_required": false, "portals": portals, "version_details": nil,
		"active_workloads": map[string]any{"containers": len(containers), "used_ports": ports, "used_host_ips": []any{},
			"container_details": containers, "volumes": vols, "images": images, "networks": []any{}},
	}
	if withConfig {
		e["config"] = a.Values
	}
	return e
}

// containerID is the id of an app's i-th container.
func containerID(a *FakeApp, i int) string {
	return fmt.Sprintf("%x", len(a.Name)*7919+i*104729+0xabc000)
}

func versionLess(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x < y
		}
	}
	return false
}

// pathExists reports whether a host path is a dataset mountpoint (or inside one).
func (s *Server) pathExists(p string) bool {
	if p == "" || !strings.HasPrefix(p, "/mnt/") {
		return false
	}
	ds := strings.TrimPrefix(p, "/mnt/")
	for _, d := range s.Datasets {
		if d.ID == ds || strings.HasPrefix(ds, d.ID+"/") {
			return true
		}
	}
	return false
}

func (s *Server) checkHostPaths(vals map[string]any) error {
	st, _ := vals["storage"].(map[string]any)
	for k, v := range st {
		var entries []map[string]any
		switch t := v.(type) {
		case map[string]any:
			entries = append(entries, t)
		case []any:
			for _, e := range t {
				if m, ok := e.(map[string]any); ok {
					entries = append(entries, m)
				}
			}
		}
		for _, e := range entries {
			if e["type"] != "host_path" {
				continue
			}
			p, _ := lookupMap(e, "host_path_config.path").(string)
			if strings.Contains(p, "/ix-apps") {
				return Errorf("app_create.values.storage.%s.host_path_config.path: Invalid path %s. Mounting ix-apps dataset is not allowed", k, p)
			}
			if !s.pathExists(p) {
				return Errorf("app_create.values.storage.%s.host_path_config.path: This path does not exist.", k)
			}
		}
	}
	return nil
}

func (s *Server) deployDelay() time.Duration { return s.JobDelay * 4 }

var composeServicesRE = regexp.MustCompile(`(?m)^services:\s*$`)

func init() {
	Register("catalog.config", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		return map[string]any{"id": "TRUENAS", "label": "TRUENAS", "preferred_trains": fakeTrains,
			"location": "/mnt/.ix-apps/truenas_catalog"}, nil
	})
	Register("catalog.trains", func(*Server, *Session, []json.RawMessage) (any, error) {
		return []string{"community", "enterprise", "stable"}, nil
	})
	Register("catalog.synced", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		v, _ := s.Ext["apps.catalog_synced"].(bool)
		return v, nil
	})
	Register("catalog.sync", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		return s.StartJob("catalog.sync", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			s.Ext["apps.catalog_synced"] = true
			return nil, nil
		}), nil
	})
	Register("catalog.apps", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var o struct {
			Trains []string `json:"trains"`
		}
		_ = Arg(p, 0, &o)
		out := map[string]any{}
		for _, r := range s.availableRows() {
			t := r["train"].(string)
			if len(o.Trains) > 0 && !contains(o.Trains, t) {
				continue
			}
			if out[t] == nil {
				out[t] = map[string]any{}
			}
			out[t].(map[string]any)[r["name"].(string)] = r
		}
		return out, nil
	})
	Register("catalog.get_app_details", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var name string
		var o struct {
			Train string `json:"train"`
		}
		_ = Arg(p, 0, &name)
		_ = Arg(p, 1, &o)
		if o.Train == "" {
			return nil, Errorf("catalog_get_app_details.app_version_details.train: Field required")
		}
		return appDetails(o.Train, name)
	})

	Register("app.available", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		s.Ext["apps.catalog_synced"] = true
		return Query(s.availableRows(), filters, opts)
	})
	Register("app.latest", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		rows, _ := Query(s.availableRows(), []any{[]any{"last_update", "!=", nil}}, map[string]any{"order_by": []any{"-last_update"}})
		return Query(rows, filters, opts)
	})
	Register("app.categories", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		set := map[string]bool{}
		for _, r := range s.availableRows() {
			if cs, ok := r["categories"].([]any); ok {
				for _, c := range cs {
					set[fmt.Sprint(c)] = true
				}
			}
		}
		out := []string{}
		for c := range set {
			out = append(out, c)
		}
		sort.Strings(out)
		return out, nil
	})
	Register("app.similar", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var name, train string
		_ = Arg(p, 0, &name)
		_ = Arg(p, 1, &train)
		rows := s.availableRows()
		var me map[string]any
		for _, r := range rows {
			if r["name"] == name && r["train"] == train {
				me = r
			}
		}
		if me == nil {
			return nil, Errorf("Object not found")
		}
		set := func(v any) map[string]bool {
			m := map[string]bool{}
			if l, ok := v.([]any); ok {
				for _, x := range l {
					m[fmt.Sprint(x)] = true
				}
			}
			return m
		}
		cats, tags := set(me["categories"]), set(me["tags"])
		type scored struct {
			r     map[string]any
			score int
		}
		var out []scored
		seen := map[string]bool{}
		for _, r := range rows {
			n := r["name"].(string)
			if n == name || seen[n] {
				continue
			}
			sc := 0
			for c := range set(r["categories"]) {
				if cats[c] {
					sc++
				}
			}
			for t := range set(r["tags"]) {
				if tags[t] {
					sc++
				}
			}
			if sc > 0 {
				seen[n] = true
				out = append(out, scored{r, sc})
			}
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
		res := []any{}
		for _, o := range out {
			res = append(res, o.r)
		}
		return res, nil
	})

	Register("app.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		if s.dockerReady() != nil {
			return []any{}, nil
		}
		extra, _ := opts["extra"].(map[string]any)
		host, _ := extra["host_ip"].(string)
		withCfg, _ := extra["retrieve_config"].(bool)
		withSchema, _ := extra["include_app_schema"].(bool)
		rows := []map[string]any{}
		names := []string{}
		for n := range s.Installed() {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			e := s.appEntry(s.Installed()[n], host, withCfg)
			if withSchema {
				e["version_details"] = versionDetails(s.Installed()[n])
			}
			rows = append(rows, e)
		}
		if opts != nil {
			delete(opts, "extra")
		}
		return Query(rows, filters, opts)
	})
	Register("app.get_instance", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var name string
		_ = Arg(p, 0, &name)
		a := s.Installed()[name]
		if a == nil {
			return nil, Errorf("App %s does not exist", name)
		}
		return s.appEntry(a, "", false), nil
	})
	Register("app.config", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var name string
		_ = Arg(p, 0, &name)
		a := s.Installed()[name]
		if a == nil {
			return nil, Errorf("App %s does not exist", name)
		}
		if a.Custom {
			return map[string]any{"services": map[string]any{}}, nil
		}
		return a.Values, nil
	})
	Register("app.used_ports", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		out := []int{}
		for _, a := range s.Installed() {
			if p := a.webPort(); p > 0 {
				out = append(out, p)
			}
		}
		sort.Ints(out)
		return out, nil
	})
	Register("app.outdated_docker_images", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		return []string{}, nil
	})

	Register("app.create", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			CustomApp     bool           `json:"custom_app"`
			Values        map[string]any `json:"values"`
			Compose       string         `json:"custom_compose_config_string"`
			ComposeConfig map[string]any `json:"custom_compose_config"`
			CatalogApp    *string        `json:"catalog_app"`
			AppName       string         `json:"app_name"`
			Train         string         `json:"train"`
			Version       string         `json:"version"`
		}
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		if a.Train == "" {
			a.Train = "stable"
		}
		if a.Version == "" {
			a.Version = "latest"
		}
		if len(a.AppName) == 0 || len(a.AppName) > 40 || !regexp.MustCompile(`^[a-z]([-a-z0-9]*[a-z0-9])?$`).MatchString(a.AppName) {
			return nil, Errorf("app_create.app_name: String should match pattern '^[a-z]([-a-z0-9]*[a-z0-9])?$'")
		}
		name := a.AppName
		return s.StartJob("app.create", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			if err := s.dockerReady(); err != nil {
				return nil, err
			}
			if s.Installed()[name] != nil {
				return nil, Errorf("Application with name %s already exists", name)
			}
			app := &FakeApp{Name: name, State: "DEPLOYING", DeployUntil: time.Now().Add(s.deployDelay())}
			if a.CustomApp {
				if strings.TrimSpace(a.Compose) == "" && len(a.ComposeConfig) == 0 {
					return nil, Errorf("app_create.custom_compose_config: This field is required")
				}
				if a.Compose != "" && !composeServicesRE.MatchString(a.Compose) {
					return nil, Errorf("app_create.custom_compose_config_string: Compose file must define 'services'")
				}
				app.Custom, app.Compose, app.Version, app.HumanVersion = true, a.Compose, "1.0.0", "1.0.0"
				app.CatalogApp, app.Train = "ix-app", "stable"
				app.Meta = map[string]any{"name": "ix-app", "title": "Custom App", "train": "stable", "version": "1.0.0",
					"app_version": "1.0.0", "description": "This is a custom app where user can use his/her own docker compose file for deploying services",
					"categories": []any{"custom"}}
				app.Values = map[string]any{}
				app.Crash = strings.Contains(a.Compose, "crash")
				s.Installed()[name] = app
				return s.appEntry(app, "", false), nil
			}
			if a.CatalogApp == nil || *a.CatalogApp == "" {
				return nil, Errorf("app_create.catalog_app: This field is required")
			}
			det, err := appDetails(a.Train, *a.CatalogApp)
			if err != nil {
				return nil, err
			}
			e := catalogEntry(a.Train, *a.CatalogApp)
			ver := a.Version
			if ver == "latest" {
				ver, _ = e["latest_version"].(string)
			}
			vd, ok := det["versions"].(map[string]any)[ver].(map[string]any)
			if !ok {
				return nil, Errorf("Version %s not found in %s app", ver, *a.CatalogApp)
			}
			var sch struct {
				Questions []fq `json:"questions"`
			}
			b, _ := json.Marshal(vd["schema"])
			_ = json.Unmarshal(b, &sch)
			var missing []string
			vals := fillDefaults(sch.Questions, a.Values, "", &missing)
			if len(missing) > 0 {
				return nil, Errorf("[EINVAL] app_create.values.%s: Field required", missing[0])
			}
			if err := s.checkHostPaths(vals); err != nil {
				return nil, err
			}
			if err := checkLimits(vals, "app_create.values"); err != nil {
				return nil, err
			}
			app.CatalogApp, app.Train, app.Version = *a.CatalogApp, a.Train, ver
			app.HumanVersion, _ = vd["human_version"].(string)
			app.Meta, _ = vd["app_metadata"].(map[string]any)
			app.Values = vals
			if p := app.webPort(); p > 0 {
				for _, other := range s.Installed() {
					if other.webPort() == p {
						return nil, Errorf("app_create.values.network.web_port.port_number: The port %d is already in use by %s", p, other.Name)
					}
				}
			}
			if app.CatalogApp == "nextcloud" {
				app.Notes = "# Welcome to TrueNAS SCALE\nThank you for installing Nextcloud!\nSign in with the admin account you set during install."
			}
			s.Installed()[name] = app
			return s.appEntry(app, "", false), nil
		}), nil
	})

	Register("app.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var name string
		var u struct {
			Values  map[string]any `json:"values"`
			Compose string         `json:"custom_compose_config_string"`
		}
		_ = Arg(p, 0, &name)
		_ = Arg(p, 1, &u)
		if s.Installed()[name] == nil {
			return nil, Errorf("App %s does not exist", name)
		}
		return s.StartJob("app.update", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			a := s.Installed()[name]
			if a == nil {
				return nil, Errorf("App %s does not exist", name)
			}
			if a.Custom && u.Compose != "" {
				a.Compose = u.Compose
			}
			// Like TrueNAS: the new values replace the old ones key by key at the
			// top level only, then the whole result is checked.
			merged := map[string]any{}
			for k, v := range a.Values {
				merged[k] = v
			}
			for k, v := range u.Values {
				merged[k] = v
			}
			if err := checkLimits(merged, "app_update.values"); err != nil {
				return nil, err
			}
			if _, ok := u.Values["storage"]; ok {
				if err := s.checkHostPaths(merged); err != nil {
					return nil, err
				}
			}
			if err := s.checkImmutable(a, merged); err != nil {
				return nil, err
			}
			if p := toInt(lookupMap(merged, "network.web_port.port_number")); p > 0 {
				for _, other := range s.Installed() {
					if other != a && other.webPort() == p {
						return nil, Errorf("app_update.values.network.web_port.port_number: The port %d is already in use by %s", p, other.Name)
					}
				}
			}
			a.Values = merged
			if a.State == "RUNNING" || a.State == "CRASHED" {
				// TrueNAS recreates the containers with the new settings
				// (compose up --force-recreate) unless the app is stopped.
				a.State, a.DeployUntil = "DEPLOYING", time.Now().Add(s.deployDelay())
			}
			return s.appEntry(a, "", false), nil
		}), nil
	})

	scale := func(method, to string) Method {
		return func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
			var name string
			_ = Arg(p, 0, &name)
			if s.Installed()[name] == nil {
				return nil, Errorf("App %s does not exist", name)
			}
			return s.StartJob(method, func() (any, error) {
				s.Mu.Lock()
				defer s.Mu.Unlock()
				a := s.Installed()[name]
				if a == nil {
					return nil, Errorf("App %s does not exist", name)
				}
				if to == "STOPPED" {
					a.State = "STOPPED"
					return nil, nil
				}
				a.State, a.DeployUntil = "DEPLOYING", time.Now().Add(s.deployDelay())
				if method == "app.redeploy" {
					return s.appEntry(a, "", false), nil
				}
				return nil, nil
			}), nil
		}
	}
	Register("app.start", scale("app.start", "RUNNING"))
	Register("app.stop", scale("app.stop", "STOPPED"))
	Register("app.redeploy", scale("app.redeploy", "RUNNING"))

	Register("app.upgrade_summary", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var name string
		_ = Arg(p, 0, &name)
		a := s.Installed()[name]
		if a == nil {
			return nil, Errorf("App %s does not exist", name)
		}
		e := catalogEntry(a.Train, a.CatalogApp)
		if a.Custom || e == nil {
			return nil, Errorf("No upgrade available for %s", name)
		}
		lv, _ := e["latest_version"].(string)
		lh, _ := e["latest_human_version"].(string)
		return map[string]any{"latest_version": lv, "latest_human_version": lh, "upgrade_version": lv,
			"upgrade_human_version": lh, "available_versions_for_upgrade": []any{map[string]any{"version": lv, "human_version": lh}},
			"changelog": changelogFor(a.CatalogApp, lh)}, nil
	})
	Register("app.upgrade", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var name string
		_ = Arg(p, 0, &name)
		a := s.Installed()[name]
		if a == nil {
			return nil, Errorf("App %s does not exist", name)
		}
		if a.State == "STOPPED" {
			return nil, Errorf("In order to upgrade an app, it must not be in stopped state")
		}
		return s.StartJob("app.upgrade", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			a := s.Installed()[name]
			if a == nil {
				return nil, Errorf("App %s does not exist", name)
			}
			if a.Custom {
				a.State, a.DeployUntil = "DEPLOYING", time.Now().Add(s.deployDelay())
				return s.appEntry(a, "", false), nil
			}
			e := catalogEntry(a.Train, a.CatalogApp)
			lv, _ := e["latest_version"].(string)
			if !versionLess(a.Version, lv) {
				return nil, Errorf("No upgrade available for %s", name)
			}
			a.History = append(a.History, a.Version)
			a.Version = lv
			a.HumanVersion, _ = e["latest_human_version"].(string)
			if a.Meta != nil {
				a.Meta["version"] = lv
			}
			a.State, a.DeployUntil = "DEPLOYING", time.Now().Add(s.deployDelay())
			return s.appEntry(a, "", false), nil
		}), nil
	})
	Register("app.delete", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var name string
		var o struct {
			RemoveImages    bool `json:"remove_images"`
			RemoveIXVolumes bool `json:"remove_ix_volumes"`
		}
		_ = Arg(p, 0, &name)
		_ = Arg(p, 1, &o)
		if s.Installed()[name] == nil {
			return nil, Errorf("App %s does not exist", name)
		}
		return s.StartJob("app.delete", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			if s.Installed()[name] == nil {
				return nil, Errorf("App %s does not exist", name)
			}
			delete(s.Installed(), name)
			removed, _ := s.Ext["apps.removed_volumes"].([]string)
			if o.RemoveIXVolumes {
				s.Ext["apps.removed_volumes"] = append(removed, name)
			}
			return true, nil
		}), nil
	})
}
