// Package apps holds OpenHex's apps API routes: where apps live, installed
// apps and their actions, the app catalog with a friendly install form,
// custom apps from Docker Compose, and access from anywhere (Tailscale or
// WireGuard). Routes register in init() with web.Handle; see ARCHITECTURE.md.
package apps

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

func init() {
	web.Handle("GET /api/apps", overview)
	web.Handle("POST /api/apps/pool", choosePool)
	web.Handle("PUT /api/apps/pool", movePool)
	web.Handle("GET /api/apps/installed/{name}", getApp)
	web.Handle("POST /api/apps/installed/{name}/{action}", appAction)
	web.Handle("DELETE /api/apps/installed/{name}", deleteApp)
	web.Handle("DELETE /api/apps/folders/{name}", deleteFolders)
	web.Handle("GET /api/apps/catalog", listCatalog)
	web.Handle("POST /api/apps/catalog/refresh", refreshCatalog)
	web.Handle("GET /api/apps/catalog/{name}", catalogApp)
	web.Handle("GET /api/apps/icon/{name}", appIconRoute)
	web.Handle("POST /api/apps/install", installApp)
	web.Handle("POST /api/apps/custom", installCustom)
	web.Handle("GET /api/apps/remote", remoteStatus)
	web.Handle("POST /api/apps/remote/tailscale", setupTailscale)
	web.Handle("POST /api/apps/remote/wireguard", setupWireGuard)
}

// ---- TrueNAS shapes ----

type tnPortConfig struct {
	ContainerPort int    `json:"container_port"`
	Protocol      string `json:"protocol"`
	HostPorts     []struct {
		HostPort int    `json:"host_port"`
		HostIP   string `json:"host_ip"`
	} `json:"host_ports"`
}

type tnVolume struct {
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Mode        string `json:"mode"`
	Type        string `json:"type"`
}

type tnApp struct {
	Name             string            `json:"name"`
	State            string            `json:"state"`
	UpgradeAvailable bool              `json:"upgrade_available"`
	LatestVersion    *string           `json:"latest_version"`
	LatestAppVersion *string           `json:"latest_app_version"`
	ImageUpdates     bool              `json:"image_updates_available"`
	CustomApp        bool              `json:"custom_app"`
	HumanVersion     string            `json:"human_version"`
	Version          string            `json:"version"`
	Metadata         map[string]any    `json:"metadata"`
	Notes            *string           `json:"notes"`
	ActionRequired   bool              `json:"action_required"`
	Portals          map[string]string `json:"portals"`
	Config           map[string]any    `json:"config"`
	// VersionDetails is the installed version's catalog entry, with its
	// question schema (app.query with extra.include_app_schema).
	VersionDetails *struct {
		Schema Schema `json:"schema"`
	} `json:"version_details"`
	Workloads struct {
		Containers int            `json:"containers"`
		UsedPorts  []tnPortConfig `json:"used_ports"`
		Details    []struct {
			ID          string `json:"id"`
			ServiceName string `json:"service_name"`
			Image       string `json:"image"`
			State       string `json:"state"`
		} `json:"container_details"`
		Volumes []tnVolume `json:"volumes"`
		Images  []string   `json:"images"`
	} `json:"active_workloads"`
}

func (a tnApp) meta(k string) string {
	s, _ := a.Metadata[k].(string)
	return s
}

// ---- views ----

// Status is an app's state in plain words.
type Status struct {
	Text string `json:"text"`
	Tone string `json:"tone"` // ok, warn, bad, info, muted
	Help string `json:"help,omitempty"`
}

// Portal is a web page an app offers.
type Portal struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Container is one part of an app.
type Container struct {
	ID      string `json:"id"`
	Service string `json:"service"`
	Image   string `json:"image"`
	State   string `json:"state"`
	Text    string `json:"text"`
	Tone    string `json:"tone"`
}

// AppView is an installed app for the interface.
type AppView struct {
	Name             string      `json:"name"`
	Title            string      `json:"title"`
	CatalogApp       string      `json:"catalog_app"`
	Train            string      `json:"train"`
	Custom           bool        `json:"custom"`
	State            string      `json:"state"`
	Status           Status      `json:"status"`
	Version          string      `json:"version"`
	PackageVersion   string      `json:"package_version"`
	UpgradeAvailable bool        `json:"upgrade_available"`
	LatestVersion    string      `json:"latest_version,omitempty"`
	ImageUpdates     bool        `json:"image_updates"`
	Portals          []Portal    `json:"portals"`
	Description      string      `json:"description"`
	Categories       []string    `json:"categories"`
	Notes            string      `json:"notes,omitempty"`
	ActionRequired   bool        `json:"action_required"`
	Containers       []Container `json:"containers"`
	Ports            []string    `json:"ports"`
}

// StatusOf explains an app state.
func StatusOf(state string) Status {
	switch state {
	case "RUNNING":
		return Status{Text: "Running", Tone: "ok"}
	case "DEPLOYING":
		return Status{Text: "Starting up", Tone: "info", Help: "It is downloading or starting. The first start can take a few minutes."}
	case "STOPPED":
		return Status{Text: "Stopped", Tone: "muted", Help: "It is not running. Start it to use it again."}
	case "STOPPING":
		return Status{Text: "Stopping", Tone: "muted"}
	case "CRASHED":
		return Status{Text: "Stopped working", Tone: "bad", Help: "A part of this app crashed. Try restarting it. If it happens again, check its settings and the details below."}
	}
	return Status{Text: humanize(strings.ToLower(state)), Tone: "muted"}
}

func containerStatus(state string) (string, string) {
	switch state {
	case "running":
		return "Running", "ok"
	case "starting", "created":
		return "Starting", "info"
	case "exited":
		return "Finished", "muted"
	case "crashed":
		return "Crashed", "bad"
	}
	return state, "muted"
}

// appVersion turns "12.4_1.3.27" into "12.4".
func appVersion(human, fallback string) string {
	if i := strings.LastIndex(human, "_"); i > 0 {
		return human[:i]
	}
	if human != "" {
		return human
	}
	return fallback
}

func viewOf(a tnApp) AppView {
	v := AppView{Name: a.Name, Title: a.meta("title"), CatalogApp: a.meta("name"), Train: a.meta("train"),
		Custom: a.CustomApp, State: a.State, Status: StatusOf(a.State),
		Version: appVersion(a.HumanVersion, a.Version), PackageVersion: a.Version,
		UpgradeAvailable: a.UpgradeAvailable, ImageUpdates: a.ImageUpdates, Description: a.meta("description"),
		ActionRequired: a.ActionRequired, Portals: []Portal{}, Containers: []Container{}, Ports: []string{}, Categories: []string{}}
	if v.Title == "" || a.CustomApp {
		v.Title = a.Name
	}
	if a.LatestAppVersion != nil && *a.LatestAppVersion != "" {
		v.LatestVersion = *a.LatestAppVersion
	} else if a.LatestVersion != nil {
		v.LatestVersion = *a.LatestVersion
	}
	if cs, ok := a.Metadata["categories"].([]any); ok {
		for _, c := range cs {
			v.Categories = append(v.Categories, fmt.Sprint(c))
		}
	}
	if a.Notes != nil {
		v.Notes = strings.TrimSpace(*a.Notes)
	}
	names := make([]string, 0, len(a.Portals))
	for n := range a.Portals {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		v.Portals = append(v.Portals, Portal{Name: n, URL: a.Portals[n]})
	}
	for _, d := range a.Workloads.Details {
		t, tone := containerStatus(d.State)
		v.Containers = append(v.Containers, Container{ID: d.ID, Service: d.ServiceName, Image: d.Image, State: d.State, Text: t, Tone: tone})
	}
	seen := map[string]bool{}
	for _, p := range a.Workloads.UsedPorts {
		for _, hp := range p.HostPorts {
			s := fmt.Sprintf("%d/%s", hp.HostPort, p.Protocol)
			if !seen[s] {
				seen[s] = true
				v.Ports = append(v.Ports, s)
			}
		}
	}
	return v
}

// hostOf returns the host name or address the browser used to reach OpenHex,
// for turning 0.0.0.0 portal addresses into ones that open.
func hostOf(r *http.Request) string {
	h := r.Host
	if hh, _, err := net.SplitHostPort(h); err == nil {
		h = hh
	}
	h = strings.Trim(h, "[]")
	if !safeHost(h) {
		return ""
	}
	return h
}

// isLocalHost reports whether h only means "this machine" (loopback or
// "listen everywhere"), which opens nothing useful from another computer.
func isLocalHost(h string) bool {
	h = strings.ToLower(strings.Trim(h, "[]"))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}

// NASHost is the address to show for apps on the NAS: the host the browser
// used to reach OpenHex. When that is only this machine (OpenHex opened as
// localhost, for example through a tunnel or on a desktop next to the NAS),
// the address OpenHex uses for TrueNAS is the NAS's own address instead.
// The demo, where both are local, keeps the browser's host.
func NASHost(r *http.Request, tn *truenas.Client) string {
	h := hostOf(r)
	if h != "" && !isLocalHost(h) {
		return h
	}
	if tn != nil {
		if t := tn.Host(); t != "" && !isLocalHost(t) && safeHost(t) {
			return t
		}
	}
	return h
}

func safeHost(h string) bool {
	for _, c := range h {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == ':') {
			return false
		}
	}
	return h != ""
}

// fixPortals points portal addresses on 0.0.0.0, 127.0.0.1 or localhost at
// the NAS's own address.
func fixPortals(portals map[string]string, host string) {
	if host == "" {
		return
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	for k, u := range portals {
		m := portalHostRE.FindStringSubmatch(u)
		if m != nil && isLocalHost(m[2]) {
			portals[k] = m[1] + host + m[3]
		}
	}
}

func queryApps(c *web.Ctx, filters []any, withConfig bool) ([]tnApp, error) {
	return queryAppsWith(c, filters, withConfig, false)
}

// queryAppsWith is queryApps that can also ask for each app's question
// schema (withSchema).
func queryAppsWith(c *web.Ctx, filters []any, withConfig, withSchema bool) ([]tnApp, error) {
	extra := map[string]any{}
	if withSchema {
		extra["include_app_schema"] = true
	}
	host := NASHost(c.R, c.TN)
	if host != "" {
		extra["host_ip"] = host
	}
	if withConfig {
		extra["retrieve_config"] = true
	}
	if filters == nil {
		filters = []any{}
	}
	var apps []tnApp
	if err := c.Call("app.query", &apps, filters, map[string]any{"extra": extra}); err != nil {
		return nil, err
	}
	for i := range apps {
		fixPortals(apps[i].Portals, host)
	}
	return apps, nil
}

func findApp(c *web.Ctx, name string, withConfig bool) (*tnApp, error) {
	apps, err := queryApps(c, []any{[]any{"name", "=", name}}, withConfig)
	if err != nil {
		return nil, err
	}
	if len(apps) == 0 {
		return nil, web.Fail(http.StatusNotFound, fmt.Sprintf("There is no app called %q.", name))
	}
	return &apps[0], nil
}

// ---- where apps live ----

type dockerState struct {
	Pool        string `json:"pool"`
	Status      string `json:"status"`
	Description string `json:"description"`
	Ready       bool   `json:"ready"`
	Text        string `json:"text"`
}

func loadDocker(c *web.Ctx) (dockerState, error) {
	var cfg struct {
		Pool *string `json:"pool"`
	}
	if err := c.Call("docker.config", &cfg); err != nil {
		return dockerState{}, err
	}
	st := dockerState{}
	if cfg.Pool != nil {
		st.Pool = *cfg.Pool
	}
	var status struct {
		Status      string `json:"status"`
		Description string `json:"description"`
	}
	if err := c.Call("docker.status", &status); err == nil {
		st.Status, st.Description = status.Status, status.Description
	}
	st.Ready = st.Pool != "" && (st.Status == "RUNNING" || st.Status == "")
	switch {
	case st.Pool == "":
		st.Text = "Apps are not set up yet."
	case st.Status == "RUNNING" || st.Status == "":
		st.Text = fmt.Sprintf("Apps live on the %s pool.", st.Pool)
	case st.Status == "INITIALIZING" || st.Status == "PENDING" || st.Status == "MIGRATING":
		st.Text = "The apps service is getting ready. This takes a minute."
	case st.Status == "STOPPED" || st.Status == "STOPPING":
		st.Text = "The apps service is stopped."
	case st.Status == "FAILED":
		st.Text = "The apps service could not start."
	default:
		st.Text = "The apps service is " + strings.ToLower(st.Status) + "."
	}
	return st, nil
}

type poolChoice struct {
	Name    string `json:"name"`
	Free    int64  `json:"free"`
	Healthy bool   `json:"healthy"`
	// Kind is "SSD" or "HDD" when all of the pool's data disks are of that
	// kind, else "".
	Kind string `json:"kind,omitempty"`
}

type tnTopNode struct {
	Type     string      `json:"type"`
	Disk     *string     `json:"disk"`
	Children []tnTopNode `json:"children"`
}

func topDisks(nodes []tnTopNode, out *[]string) {
	for _, n := range nodes {
		if n.Disk != nil && *n.Disk != "" {
			*out = append(*out, *n.Disk)
		}
		topDisks(n.Children, out)
	}
}

func loadPools(c *web.Ctx) ([]poolChoice, error) {
	var pools []struct {
		Name     string `json:"name"`
		Free     int64  `json:"free"`
		Healthy  bool   `json:"healthy"`
		Topology struct {
			Data []tnTopNode `json:"data"`
		} `json:"topology"`
	}
	if err := c.Call("pool.query", &pools); err != nil {
		return nil, err
	}
	kinds := map[string]string{}
	if len(pools) > 0 {
		var disks []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		}
		if c.Call("disk.query", &disks, []any{}, map[string]any{"select": []any{"name", "type"}}) == nil {
			for _, d := range disks {
				kinds[d.Name] = d.Type
			}
		}
	}
	out := []poolChoice{}
	for _, p := range pools {
		var names []string
		topDisks(p.Topology.Data, &names)
		kind := ""
		for i, n := range names {
			k := kinds[n]
			if k != "SSD" && k != "HDD" || i > 0 && k != kind {
				kind = ""
				break
			}
			kind = k
		}
		out = append(out, poolChoice{Name: p.Name, Free: p.Free, Healthy: p.Healthy, Kind: kind})
	}
	return out, nil
}

func overview(c *web.Ctx) (any, error) {
	ds, err := loadDocker(c)
	if err != nil {
		return nil, err
	}
	pools, err := loadPools(c)
	if err != nil {
		return nil, err
	}
	views := []AppView{}
	if ds.Pool != "" {
		apps, err := queryApps(c, nil, false)
		if err != nil {
			return nil, err
		}
		for _, a := range apps {
			views = append(views, viewOf(a))
		}
	}
	sort.Slice(views, func(i, j int) bool { return views[i].Name < views[j].Name })
	pp := make([]PlanPool, 0, len(pools))
	for _, p := range pools {
		pp = append(pp, PlanPool{Name: p.Name, Free: p.Free, Kind: p.Kind, Healthy: p.Healthy})
	}
	rec, why := RecommendAppsPool(pp)
	if len(pools) < 2 {
		why = ""
	}
	return map[string]any{"docker": ds, "pools": pools, "apps": views, "recommend": rec, "why": why}, nil
}

func choosePool(c *web.Ctx) (any, error) {
	var in struct {
		Pool string `json:"pool"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	pools, err := loadPools(c)
	if err != nil {
		return nil, err
	}
	found := false
	for _, p := range pools {
		found = found || p.Name == in.Pool
	}
	if !found {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("There is no pool called %q.", in.Pool))
	}
	ds, err := loadDocker(c)
	if err != nil {
		return nil, err
	}
	if ds.Pool != "" {
		return nil, web.Fail(http.StatusConflict, fmt.Sprintf("Apps already live on the %s pool.", ds.Pool))
	}
	return c.StartJob("docker.update", map[string]any{"pool": in.Pool})
}

// movePool moves apps to another pool. With move, TrueNAS copies the hidden
// ix-apps folder (every installed app with its settings and the data TrueNAS
// keeps for it) to the new pool and starts the apps there; without it, the
// installed apps stay behind on the old pool and are not listed or running
// until apps live there again. Folders OpenHex made and shared folders stay
// where they are either way.
func movePool(c *web.Ctx) (any, error) {
	var in struct {
		Pool string `json:"pool"`
		Move bool   `json:"move"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	pools, err := loadPools(c)
	if err != nil {
		return nil, err
	}
	found := false
	for _, p := range pools {
		found = found || p.Name == in.Pool
	}
	if !found {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("There is no pool called %q.", in.Pool))
	}
	ds, err := loadDocker(c)
	if err != nil {
		return nil, err
	}
	if ds.Pool == "" {
		return choosePoolJob(c, in.Pool)
	}
	if ds.Pool == in.Pool {
		return nil, web.Fail(http.StatusConflict, fmt.Sprintf("Apps already live on the %s pool.", ds.Pool))
	}
	args := map[string]any{"pool": in.Pool}
	if in.Move {
		args["migrate_applications"] = true
	}
	return c.StartJob("docker.update", args)
}

func choosePoolJob(c *web.Ctx, pool string) (any, error) {
	return c.StartJob("docker.update", map[string]any{"pool": pool})
}

// ---- one installed app ----

// Folder is a place an installed app keeps files.
type Folder struct {
	Label     string `json:"label"`
	Path      string `json:"path,omitempty"`
	Kind      string `json:"kind"` // folder, managed, temporary, memory, network
	MountPath string `json:"mount_path,omitempty"`
	ReadOnly  bool   `json:"read_only,omitempty"`
	// Key is the storage setting it comes from ("config", "data"); Extra
	// marks a shared folder handed to the app (additional storage), which
	// can be taken away again. Bulk and What say the folder holds the
	// person's own files and what they are ("photos").
	Key   string `json:"key,omitempty"`
	Extra bool   `json:"extra,omitempty"`
	Bulk  bool   `json:"bulk,omitempty"`
	What  string `json:"what,omitempty"`
}

// Problem is a recent failure TrueNAS recorded for an app.
type Problem struct {
	What string `json:"what"`
	When string `json:"when,omitempty"`
	Text string `json:"text"`
	Log  string `json:"log,omitempty"`
}

// FoldersOf lists where an app keeps files, from its configuration
// (catalog apps) or its mounted volumes (custom apps).
func FoldersOf(config map[string]any, volumes []tnVolume) []Folder {
	out := []Folder{}
	st, _ := config["storage"].(map[string]any)
	keys := make([]string, 0, len(st))
	for k := range st {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		switch v := st[k].(type) {
		case map[string]any:
			if f, ok := folderOf(humanize(k), v); ok {
				f.Key = k
				out = append(out, f)
			}
		case []any:
			for _, e := range v {
				m, _ := e.(map[string]any)
				if m == nil {
					continue
				}
				mp, _ := m["mount_path"].(string)
				if f, ok := folderOf("Extra folder", m); ok {
					f.MountPath = mp
					f.ReadOnly, _ = m["read_only"].(bool)
					f.Key, f.Extra = k, true
					out = append(out, f)
				}
			}
		}
	}
	if len(out) == 0 {
		for _, v := range volumes {
			if v.Type != "bind" || !strings.HasPrefix(v.Source, "/mnt/") {
				continue
			}
			kind := "folder"
			if strings.HasPrefix(v.Source, "/mnt/.ix-apps/") {
				kind = "managed"
			}
			out = append(out, Folder{Label: "Folder", Path: v.Source, Kind: kind, MountPath: v.Destination, ReadOnly: v.Mode == "ro"})
		}
	}
	return out
}

func folderOf(label string, m map[string]any) (Folder, bool) {
	t, _ := m["type"].(string)
	switch t {
	case "host_path":
		hp, _ := m["host_path_config"].(map[string]any)
		p, _ := hp["path"].(string)
		if p == "" {
			if acl, ok := hp["acl"].(map[string]any); ok {
				p, _ = acl["path"].(string)
			}
		}
		return Folder{Label: label, Path: p, Kind: "folder"}, true
	case "ix_volume":
		return Folder{Label: label, Kind: "managed"}, true
	case "temporary":
		return Folder{Label: label, Kind: "temporary"}, true
	case "tmpfs":
		return Folder{Label: label, Kind: "memory"}, true
	case "cifs", "nfs":
		return Folder{Label: label, Kind: "network"}, true
	}
	return Folder{}, false
}

// ownFolders returns the datasets OpenHex made for an app (pool/app on each
// pool it uses), apps pool first.
func ownFolders(c *web.Ctx, pool, app string) []string {
	out := []string{}
	pools, err := loadPools(c)
	if err != nil {
		return out
	}
	var ids []any
	for _, p := range pools {
		ids = append(ids, AppFolderDataset(p.Name, app))
	}
	if len(ids) == 0 {
		return out
	}
	var rows []struct {
		ID       string `json:"id"`
		Comments struct {
			Value string `json:"value"`
		} `json:"comments"`
	}
	if err := c.Call("pool.dataset.query", &rows, []any{[]any{"id", "in", ids}}); err != nil {
		return out
	}
	for _, r := range rows {
		if strings.Contains(r.Comments.Value, folderMarker(app)) {
			out = append(out, r.ID)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.HasPrefix(out[i], pool+"/"), strings.HasPrefix(out[j], pool+"/")
		if a != b {
			return a
		}
		return out[i] < out[j]
	})
	return out
}

func folderMarker(app string) string { return "Made by OpenHex for the app " + app }

// recentProblems finds the newest failed TrueNAS task for an app, with its
// log excerpt when TrueNAS kept one (app.create keeps install logs).
func recentProblems(c *web.Ctx, app string) []Problem {
	var jobs []struct {
		ID           int64           `json:"id"`
		Method       string          `json:"method"`
		Arguments    []any           `json:"arguments"`
		Error        string          `json:"error"`
		LogsExcerpt  *string         `json:"logs_excerpt"`
		TimeFinished json.RawMessage `json:"time_finished"`
	}
	methods := []any{"app.create", "app.update", "app.upgrade", "app.start", "app.redeploy", "app.rollback"}
	if err := c.Call("core.get_jobs", &jobs, []any{[]any{"method", "in", methods}, []any{"state", "=", "FAILED"}}); err != nil {
		return []Problem{}
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].ID > jobs[j].ID })
	out := []Problem{}
	for _, j := range jobs {
		if !argsName(j.Arguments, app) {
			continue
		}
		p := Problem{What: map[string]string{"app.create": "Installing", "app.update": "Changing settings", "app.upgrade": "Updating",
			"app.start": "Starting", "app.redeploy": "Restarting", "app.rollback": "Going back a version"}[j.Method],
			Text: web.Friendly(j.Error), When: jobTime(j.TimeFinished)}
		if j.LogsExcerpt != nil {
			p.Log = lastLines(*j.LogsExcerpt, 20)
		}
		out = append(out, p)
		break
	}
	return out
}

func argsName(args []any, app string) bool {
	if len(args) == 0 {
		return false
	}
	switch v := args[0].(type) {
	case string:
		return v == app
	case map[string]any:
		return v["app_name"] == app
	}
	return false
}

func jobTime(raw json.RawMessage) string {
	var d struct {
		Date int64 `json:"$date"`
	}
	if json.Unmarshal(raw, &d) == nil && d.Date > 0 {
		return time.UnixMilli(d.Date).UTC().Format(time.RFC3339)
	}
	return ""
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func getApp(c *web.Ctx) (any, error) {
	name := c.Path("name")
	ds, err := loadDocker(c)
	if err != nil {
		return nil, err
	}
	if ds.Pool == "" {
		return nil, web.Fail(http.StatusNotFound, "Apps are not set up yet.")
	}
	a, form, err := appWithForm(c, name)
	if err != nil {
		return nil, err
	}
	v := viewOf(*a)
	folders := FoldersOf(a.Config, a.Workloads.Volumes)
	if form != nil {
		DescribeFolders(folders, *form)
	}
	own := ownFolders(c, ds.Pool, name)
	var res any
	if r := appResources(a.Config); r != nil && !a.CustomApp {
		nas := loadNASSize(c)
		res = map[string]any{"cpus": r.CPUs, "memory": r.Memory, "nas_cores": nas.Cores, "nas_memory": nas.Memory}
	}
	out := map[string]any{
		"app": v, "folders": folders, "own_folders": joinWords(own), "own_folder_list": own,
		"resources": res,
		"problems":  recentProblems(c, name), "pool": ds.Pool,
		// What can be changed after install (see edit.go).
		"can_edit": form != nil, "can_add_folders": form != nil && form.ExtraStorage != "",
	}
	if form != nil && form.ExtraStorage != "" {
		shared, err := sharedFolders(c)
		if err != nil {
			shared = []SharedFolder{}
		}
		out["shared_folders"] = shared
		out["read_only_default"] = !writeApps[a.meta("name")]
	}
	if form != nil && form.GPUs != "" {
		if st := loadGPUs(c); len(st.Cards) > 0 || st.NVIDIA {
			cur, _ := GetPath(a.Config, form.GPUs).(map[string]any)
			out["gpu"] = map[string]any{"on": GPUOn(cur), "text": st.Text, "nvidia": st.NVIDIA, "driver_on": st.DriverOn}
		}
	}
	return out, nil
}

func appAction(c *web.Ctx) (any, error) {
	name := c.Path("name")
	a, err := findApp(c, name, false)
	if err != nil {
		return nil, err
	}
	switch c.Path("action") {
	case "start":
		return c.StartJob("app.start", name)
	case "stop":
		return c.StartJob("app.stop", name)
	case "restart":
		return c.StartJob("app.redeploy", name)
	case "update":
		if !a.UpgradeAvailable {
			return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("%s is already up to date.", name))
		}
		if a.State == "STOPPED" {
			return nil, web.Fail(http.StatusConflict, fmt.Sprintf("Start %s first: TrueNAS only updates an app while it runs.", viewOf(*a).Title))
		}
		return c.StartJob("app.upgrade", name, map[string]any{"app_version": "latest", "snapshot_hostpaths": false})
	case "resources":
		return setResources(c, a)
	case "rollback":
		return rollbackApp(c, a)
	}
	return nil, web.Fail(http.StatusNotFound, "Unknown app action.")
}

func deleteApp(c *web.Ctx) (any, error) {
	name := c.Path("name")
	var in struct {
		DeleteData bool   `json:"delete_data"`
		Confirm    string `json:"confirm"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	a, err := findApp(c, name, false)
	if err != nil {
		return nil, err
	}
	if in.DeleteData && in.Confirm != name {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("Type %s to confirm that its data should be deleted.", name))
	}
	ds, _ := loadDocker(c)
	own := joinWords(ownFolders(c, ds.Pool, name))
	opts := map[string]any{"remove_images": true, "remove_ix_volumes": in.DeleteData}
	if a.CustomApp {
		opts["force_remove_custom_app"] = true
	}
	job, err := c.StartJob("app.delete", name, opts)
	if err != nil {
		return nil, err
	}
	return map[string]any{"job": job.ID, "folders": own}, nil
}

func deleteFolders(c *web.Ctx) (any, error) {
	name := c.Path("name")
	var in struct {
		Confirm string `json:"confirm"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	if in.Confirm != name {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("Type %s to confirm.", name))
	}
	ds, err := loadDocker(c)
	if err != nil {
		return nil, err
	}
	if ds.Pool != "" {
		if apps, err := queryApps(c, []any{[]any{"name", "=", name}}, false); err == nil && len(apps) > 0 {
			return nil, web.Fail(http.StatusConflict, fmt.Sprintf("%s is still installed. Remove the app first.", name))
		}
	}
	own := ownFolders(c, ds.Pool, name)
	if len(own) == 0 {
		return nil, web.Fail(http.StatusNotFound, "There are no folders OpenHex made for this app.")
	}
	for _, d := range own {
		if err := c.Call("pool.dataset.delete", nil, d, map[string]any{"recursive": true}); err != nil {
			return nil, err
		}
	}
	return map[string]any{"deleted": joinWords(own)}, nil
}

// methodMissing reports whether TrueNAS said a method does not exist.
func methodMissing(err error) bool {
	var te *truenas.Error
	if !errors.As(err, &te) {
		return false
	}
	return te.Code == -32601 || strings.Contains(te.Error(), "Method does not exist")
}
