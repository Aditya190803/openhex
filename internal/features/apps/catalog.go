package apps

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Aditya190803/openhex/internal/web"
)

// Popular apps are shown first, in this order, when the catalog has them.
var Popular = []string{"jellyfin", "plex", "immich", "nextcloud", "syncthing", "navidrome", "audiobookshelf",
	"pihole", "home-assistant", "vaultwarden", "automatic-ripping-machine", "qbittorrent", "tailscale"}

// CatalogItem is one app of the catalog for the browse page.
type CatalogItem struct {
	Name        string   `json:"name"`
	Train       string   `json:"train"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Categories  []string `json:"categories"`
	Tags        []string `json:"tags"`
	Version     string   `json:"version"`
	Installed   bool     `json:"installed"`
	Popular     int      `json:"popular,omitempty"` // 1-based place in Popular
	Rank        *int     `json:"-"`
}

type tnAvailable struct {
	Name               string   `json:"name"`
	Train              string   `json:"train"`
	Title              string   `json:"title"`
	Description        string   `json:"description"`
	Categories         []string `json:"categories"`
	Tags               []string `json:"tags"`
	Home               string   `json:"home"`
	LatestVersion      *string  `json:"latest_version"`
	LatestAppVersion   *string  `json:"latest_app_version"`
	LatestHumanVersion *string  `json:"latest_human_version"`
	Installed          bool     `json:"installed"`
	PopularityRank     *int     `json:"popularity_rank"`
	Recommended        bool     `json:"recommended"`
}

var availableFields = []any{"name", "train", "title", "description", "categories", "tags", "home", "latest_version",
	"latest_app_version", "latest_human_version", "installed", "popularity_rank", "recommended"}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func trainOrder(t string) int {
	switch t {
	case "stable":
		return 0
	case "community":
		return 1
	case "enterprise":
		return 2
	}
	return 3
}

// MergeCatalog keeps one entry per app name (stable before community), puts
// the popular apps first and sorts the rest by popularity, then title.
func MergeCatalog(rows []tnAvailable) []CatalogItem {
	best := map[string]tnAvailable{}
	installed := map[string]bool{}
	for _, r := range rows {
		installed[r.Name] = installed[r.Name] || r.Installed
		if cur, ok := best[r.Name]; !ok || trainOrder(r.Train) < trainOrder(cur.Train) {
			best[r.Name] = r
		}
	}
	pop := map[string]int{}
	for i, n := range Popular {
		pop[n] = i + 1
	}
	out := make([]CatalogItem, 0, len(best))
	for _, r := range best {
		title := r.Title
		if title == "" {
			title = r.Name
		}
		it := CatalogItem{Name: r.Name, Train: r.Train, Title: title, Description: r.Description,
			Categories: nonNil(r.Categories), Tags: nonNil(r.Tags), Version: deref(r.LatestAppVersion),
			Installed: installed[r.Name], Popular: pop[r.Name], Rank: r.PopularityRank}
		if it.Version == "" {
			it.Version = deref(r.LatestVersion)
		}
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Popular > 0) != (b.Popular > 0) {
			return a.Popular > 0
		}
		if a.Popular != b.Popular {
			return a.Popular < b.Popular
		}
		if (a.Rank != nil) != (b.Rank != nil) {
			return a.Rank != nil
		}
		if a.Rank != nil && *a.Rank != *b.Rank {
			return *a.Rank < *b.Rank
		}
		return strings.ToLower(a.Title) < strings.ToLower(b.Title)
	})
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func listCatalog(c *web.Ctx) (any, error) {
	ds, err := loadDocker(c)
	if err != nil {
		return nil, err
	}
	var rows []tnAvailable
	if err := c.Call("app.available", &rows, []any{}, map[string]any{"select": availableFields}); err != nil {
		if ds.Pool == "" {
			// The catalog is kept on the apps pool; without one it may not load.
			return map[string]any{"apps": []any{}, "categories": []any{}, "needs_pool": true, "docker": ds}, nil
		}
		return nil, err
	}
	var cats []string
	if err := c.Call("app.categories", &cats); err != nil {
		cats = []string{}
	}
	// With apps not set up yet, installing sets them up on a pool; with no
	// pool at all, people must make one first.
	pools := 0
	if ds.Pool == "" {
		if ps, err := loadPools(c); err == nil {
			pools = len(ps)
		}
	}
	return map[string]any{"apps": MergeCatalog(rows), "categories": cats, "needs_pool": ds.Pool == "", "pools": pools, "docker": ds}, nil
}

func refreshCatalog(c *web.Ctx) (any, error) {
	return c.StartJob("catalog.sync")
}

// ---- one catalog app ----

type tnVersion struct {
	Version      string         `json:"version"`
	HumanVersion string         `json:"human_version"`
	Healthy      bool           `json:"healthy"`
	Supported    bool           `json:"supported"`
	HealthyError *string        `json:"healthy_error"`
	AppMetadata  map[string]any `json:"app_metadata"`
	Schema       Schema         `json:"schema"`
}

type tnDetails struct {
	Name          string               `json:"name"`
	Title         string               `json:"title"`
	Description   string               `json:"description"`
	Home          string               `json:"home"`
	AppReadme     *string              `json:"app_readme"`
	Categories    []string             `json:"categories"`
	LatestVersion *string              `json:"latest_version"`
	Versions      map[string]tnVersion `json:"versions"`
}

// CompareVersions compares dotted versions numerically (1.10 > 1.9).
func CompareVersions(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		x, y := "0", "0"
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		nx, ex := strconv.Atoi(x)
		ny, ey := strconv.Atoi(y)
		switch {
		case ex == nil && ey == nil && nx != ny:
			if nx < ny {
				return -1
			}
			return 1
		case (ex != nil || ey != nil) && x != y:
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// pickVersion returns the version to install: the one asked for, else the
// catalog's latest, else the highest.
func pickVersion(d tnDetails, want string) (string, *tnVersion) {
	if want != "" && want != "latest" {
		if v, ok := d.Versions[want]; ok {
			return want, &v
		}
		return "", nil
	}
	if l := deref(d.LatestVersion); l != "" {
		if v, ok := d.Versions[l]; ok {
			return l, &v
		}
	}
	best := ""
	for k := range d.Versions {
		if best == "" || CompareVersions(k, best) > 0 {
			best = k
		}
	}
	if best == "" {
		return "", nil
	}
	v := d.Versions[best]
	return best, &v
}

var blockTagRE = regexp.MustCompile(`(?i)</?(p|h[1-6]|li|ul|ol|div|br)\b[^>]*>`)
var commentRE = regexp.MustCompile(`(?s)<!--.*?-->`)

// ReadmeText turns a catalog README (HTML) into plain paragraphs.
func ReadmeText(html string) string {
	s := commentRE.ReplaceAllString(html, " ")
	s = blockTagRE.ReplaceAllString(s, "\n")
	s = tagRE.ReplaceAllString(s, "")
	s = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&nbsp;", " ").Replace(s)
	var paras []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.Join(strings.Fields(l), " ")
		if l != "" {
			paras = append(paras, l)
		}
	}
	return strings.Join(paras, "\n\n")
}

// findTrain finds which train an app is in (stable first) and its catalog row.
func findTrain(c *web.Ctx, name, train string) (*tnAvailable, error) {
	filters := []any{[]any{"name", "=", name}}
	if train != "" {
		filters = append(filters, []any{"train", "=", train})
	}
	var rows []tnAvailable
	if err := c.Call("app.available", &rows, filters, map[string]any{"select": availableFields}); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, web.Fail(http.StatusNotFound, fmt.Sprintf("The catalog has no app called %q.", name))
	}
	sort.Slice(rows, func(i, j int) bool { return trainOrder(rows[i].Train) < trainOrder(rows[j].Train) })
	return &rows[0], nil
}

// SharedFolder is a dataset people can hand to an app.
type SharedFolder struct {
	Name string `json:"name"` // pool/Movies
	Path string `json:"path"` // /mnt/pool/Movies
	Leaf string `json:"leaf"` // Movies
}

func sharedFolders(c *web.Ctx) ([]SharedFolder, error) {
	var rows []struct {
		ID         string `json:"id"`
		Mountpoint string `json:"mountpoint"`
		Type       string `json:"type"`
		Comments   struct {
			Value string `json:"value"`
		} `json:"comments"`
	}
	if err := c.Call("pool.dataset.query", &rows, []any{}, map[string]any{"extra": map[string]any{"flat": true, "retrieve_children": false}}); err != nil {
		return nil, err
	}
	out := []SharedFolder{}
	for _, r := range rows {
		if !strings.Contains(r.ID, "/") || (r.Type != "" && r.Type != "FILESYSTEM") {
			continue
		}
		skip := false
		for _, part := range strings.Split(r.ID, "/")[1:] {
			if part == "ix-apps" || strings.HasPrefix(part, ".") || part == "ix-applications" {
				skip = true
			}
		}
		if skip || strings.HasPrefix(r.Comments.Value, "Made by OpenHex for the app ") {
			continue
		}
		mp := r.Mountpoint
		if mp == "" {
			mp = "/mnt/" + r.ID
		}
		out = append(out, SharedFolder{Name: r.ID, Path: mp, Leaf: r.ID[strings.LastIndex(r.ID, "/")+1:]})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// installContext is what the form needs from the system.
type installContext struct {
	TimeZone  string
	UsedPorts map[int]bool
	Auto      AutoContext
}

func loadContext(c *web.Ctx, appName string) installContext {
	ic := installContext{UsedPorts: map[int]bool{}, Auto: AutoContext{Host: NASHost(c.R, c.TN), AppName: appName}}
	if c.User != "" {
		var users []struct {
			Email *string `json:"email"`
		}
		if c.Call("user.query", &users, []any{[]any{"username", "=", c.User}}, map[string]any{"select": []any{"email"}}) == nil &&
			len(users) == 1 && users[0].Email != nil && strings.Contains(*users[0].Email, "@") {
			ic.Auto.Email = *users[0].Email
		}
	}
	var info struct {
		TimeZone string `json:"timezone"`
	}
	if c.Call("system.info", &info) == nil {
		ic.TimeZone = info.TimeZone
	}
	var ports []int
	if c.Call("app.used_ports", &ports) == nil {
		for _, p := range ports {
			ic.UsedPorts[p] = true
		}
	}
	return ic
}

// ApplyContext fills in system-specific defaults: the NAS's time zone, a
// free port when the app's usual port is taken by another app, and then the
// automatic answers (Autofill).
// It reports whether a port was moved.
func ApplyContext(f *Form, ic installContext) bool {
	moved := applyPorts(f, ic)
	Autofill(f, ic.Auto)
	return moved
}

func applyPorts(f *Form, ic installContext) bool {
	moved := false
	used := map[int]bool{}
	for p := range ic.UsedPorts {
		used[p] = true
	}
	each := func(fl *Field) {
		if fl.Ref == "timezone" && ic.TimeZone != "" {
			fl.Default = ic.TimeZone
		}
		if fl.Kind == "number" && strings.HasSuffix(fl.Path, "port_number") {
			if d, ok := fl.Default.(float64); ok {
				p := int(d)
				if used[p] {
					for used[p] && p < 65535 {
						p++
					}
					fl.Default = float64(p)
					moved = true
				}
				used[p] = true
			}
		}
	}
	for i := range f.Main {
		each(&f.Main[i])
	}
	for g := range f.Advanced {
		for i := range f.Advanced[g].Fields {
			each(&f.Advanced[g].Fields[i])
		}
	}
	return moved
}

func installedNames(c *web.Ctx, pool string) map[string]bool {
	taken := map[string]bool{}
	if pool == "" {
		return taken
	}
	var apps []struct {
		Name string `json:"name"`
	}
	if c.Call("app.query", &apps, []any{}, map[string]any{"select": []any{"name"}}) == nil {
		for _, a := range apps {
			taken[a.Name] = true
		}
	}
	return taken
}

func loadDetails(c *web.Ctx, name, train, version string) (*tnAvailable, *tnDetails, string, *tnVersion, error) {
	row, err := findTrain(c, name, train)
	if err != nil {
		return nil, nil, "", nil, err
	}
	var d tnDetails
	if err := c.Call("catalog.get_app_details", &d, name, map[string]any{"train": row.Train}); err != nil {
		return nil, nil, "", nil, err
	}
	ver, vd := pickVersion(d, version)
	if vd == nil {
		return nil, nil, "", nil, web.Fail(http.StatusNotFound, fmt.Sprintf("The catalog has no version %q of %s.", version, name))
	}
	return row, &d, ver, vd, nil
}

func catalogApp(c *web.Ctx) (any, error) {
	name := c.Path("name")
	ds, err := loadDocker(c)
	if err != nil {
		return nil, err
	}
	row, d, ver, vd, err := loadDetails(c, name, c.R.URL.Query().Get("train"), "")
	if err != nil {
		return nil, err
	}
	taken := installedNames(c, ds.Pool)
	suggested := SuggestName(name, taken)
	form := BuildForm(vd.Schema)
	MarkBulk(&form, name, row.Title)
	ic := loadContext(c, suggested)
	moved := ApplyContext(&form, ic)
	planPools := []PlanPool{}
	if pools, err := loadPools(c); err == nil {
		for _, p := range pools {
			planPools = append(planPools, PlanPool{Name: p.Name, Free: p.Free, Kind: p.Kind, Healthy: p.Healthy})
		}
	}
	folders := []SharedFolder{}
	if ds.Pool != "" || len(planPools) > 0 {
		if folders, err = sharedFolders(c); err != nil {
			return nil, err
		}
	}
	var similar []tnAvailable
	_ = c.Call("app.similar", &similar, name, row.Train)
	sim := []CatalogItem{}
	for _, s := range MergeCatalog(similar) {
		if len(sim) < 6 && s.Name != name {
			sim = append(sim, s)
		}
	}
	readme := ""
	if d.AppReadme != nil {
		readme = ReadmeText(*d.AppReadme)
	}
	meta := vd.AppMetadata
	var runAs []string
	if l, ok := meta["run_as_context"].([]any); ok {
		for _, x := range l {
			if m, ok := x.(map[string]any); ok {
				if s, _ := m["description"].(string); s != "" {
					runAs = append(runAs, s)
				}
			}
		}
	}
	var risks []string
	if l, ok := meta["risks"].([]any); ok {
		for _, x := range l {
			if m, ok := x.(map[string]any); ok {
				if s, _ := m["label"].(string); s != "" {
					risks = append(risks, s)
				}
			}
		}
	}
	title := row.Title
	if title == "" {
		title = name
	}
	warn := ""
	if !vd.Healthy || !vd.Supported {
		warn = "TrueNAS says this version cannot be installed on this system right now."
		if vd.HealthyError != nil && *vd.HealthyError != "" {
			warn += " " + web.Friendly(*vd.HealthyError)
		}
	}
	plan := MakePlan(form, PlanInput{CatalogApp: name, Title: title, Categories: row.Categories, AppName: suggested,
		Pool: ds.Pool, Pools: planPools, NAS: loadNASSize(c), Host: ic.Auto.Host, Shared: folders, TimeZone: ic.TimeZone, MovedPort: moved})
	if form.GPUs != "" {
		plan.GPU = MakePlanGPU(form, loadGPUs(c), row.Categories)
	}
	return map[string]any{
		"app": map[string]any{
			"name": name, "train": row.Train, "title": title, "description": row.Description, "home": row.Home,
			"categories": nonNil(row.Categories), "version": appVersion(vd.HumanVersion, deref(row.LatestAppVersion)),
			"package_version": ver, "installed": row.Installed, "readme": readme, "run_as": nonNil(runAs),
			"risks": nonNil(risks), "warning": warn,
		},
		"form": form, "docker": ds, "shared_folders": folders,
		"suggested_name": suggested, "similar": sim,
		"ask": Ask(form), "plan": plan,
	}, nil
}

// ---- install ----

type installRequest struct {
	CatalogApp string `json:"catalog_app"`
	Train      string `json:"train"`
	Version    string `json:"version"`
	AppName    string `json:"app_name"`
	// Pool is the app's drive, where its own small data goes ("" for the apps pool).
	Pool         string                   `json:"pool"`
	Values       map[string]any           `json:"values"`
	Storage      map[string]StorageChoice `json:"storage"`
	ExtraStorage []ExtraFolder            `json:"extra_storage"`
	// GPU: hand the app the NAS's graphics card (see gpu.go).
	GPU *bool `json:"gpu"`
}

type installResult struct {
	Job     int64           `json:"job"`
	AppName string          `json:"app_name"`
	Secrets []Secret        `json:"secrets"`
	Folders []PlannedFolder `json:"folders"`
	// Address is where the app opens once it runs.
	Address string `json:"address,omitempty"`
}

func fieldErrors(errs []FieldError) error {
	msgs := make([]string, 0, len(errs))
	for _, e := range errs {
		msgs = append(msgs, e.Message)
	}
	return web.Fail(http.StatusBadRequest, strings.Join(msgs, " "))
}

// install checks everything, makes the app's folders and starts app.create.
// tweak, when set, may change the answers before they are checked.
func install(c *web.Ctx, in installRequest) (*installResult, error) {
	if msg := ValidateAppName(in.AppName); msg != "" {
		return nil, web.Fail(http.StatusBadRequest, msg)
	}
	ds, err := loadDocker(c)
	if err != nil {
		return nil, err
	}
	if ds.Pool == "" {
		return nil, web.Fail(http.StatusConflict, "Choose a pool for apps first (on the Apps page).")
	}
	if installedNames(c, ds.Pool)[in.AppName] {
		return nil, web.Fail(http.StatusConflict, fmt.Sprintf("An app called %s is already installed. Pick another name.", in.AppName))
	}
	row, _, ver, vd, err := loadDetails(c, in.CatalogApp, in.Train, in.Version)
	if err != nil {
		return nil, err
	}
	// The app's drive and the pools its new folders go on must be pools of this NAS.
	pools, err := loadPools(c)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, p := range pools {
		known[p.Name] = true
	}
	if in.Pool == "" {
		in.Pool = ds.Pool
	}
	if !known[in.Pool] {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("There is no pool called %q.", in.Pool))
	}
	for _, ch := range in.Storage {
		if ch.Pool != "" && !known[ch.Pool] {
			return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("There is no pool called %q.", ch.Pool))
		}
	}
	form := BuildForm(vd.Schema)
	MarkBulk(&form, in.CatalogApp, row.Title)
	ic := loadContext(c, in.AppName)
	ApplyContext(&form, ic)
	if in.Values == nil {
		in.Values = map[string]any{}
	}
	// Filled-in answers sent back unchanged follow the ports actually chosen.
	KeepUntouched(form, in.Values)
	UsePorts(&form, in.Values)
	Autofill(&form, ic.Auto)
	values, secrets, errs := BuildValues(form, in.Values)
	folders, err := sharedFolders(c)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(folders))
	for _, f := range folders {
		paths = append(paths, f.Path)
	}
	plan, serrs := PlanStorage(form, values, in.Pool, in.AppName, in.Storage, in.ExtraStorage, paths)
	errs = append(errs, serrs...)
	errs = append(errs, checkInstallResources(values, loadNASSize(c))...)
	if in.GPU != nil && *in.GPU {
		if form.GPUs == "" {
			errs = append(errs, FieldError{Path: "gpu", Message: fmt.Sprintf("%s cannot use a graphics card.", row.Title)})
		} else {
			st := loadGPUs(c)
			if msg := gpuCheck(st, true); msg != "" {
				errs = append(errs, FieldError{Path: "gpu", Message: msg})
			} else {
				setPath(values, form.GPUs, GPUValues(st, true, nil))
			}
		}
	}
	if len(errs) > 0 {
		return nil, fieldErrors(errs)
	}
	if err := makeFolders(c, in.AppName, plan.Datasets); err != nil {
		return nil, err
	}
	job, err := c.StartJob("app.create", map[string]any{"app_name": in.AppName, "catalog_app": in.CatalogApp,
		"train": row.Train, "version": ver, "values": values})
	if err != nil {
		return nil, err
	}
	if secrets == nil {
		secrets = []Secret{}
	}
	return &installResult{Job: job.ID, AppName: in.AppName, Secrets: secrets, Folders: plan.Folders,
		Address: SelfURL(ic.Auto.Host, WebPort(&form))}, nil
}

// makeFolders creates the app's own datasets (parents first). Folders that
// already exist from an earlier install of the same app are reused. Parents
// are the datasets right under a pool (pool/app), one per pool the app uses.
func makeFolders(c *web.Ctx, app string, datasets []string) error {
	if len(datasets) == 0 {
		return nil
	}
	var parents []any
	for _, d := range datasets {
		if strings.Count(d, "/") == 1 {
			parents = append(parents, []any{"id", "=", d}, []any{"id", "^", d + "/"})
		}
	}
	var rows []struct {
		ID       string `json:"id"`
		Comments struct {
			Value string `json:"value"`
		} `json:"comments"`
	}
	if err := c.Call("pool.dataset.query", &rows, []any{[]any{"OR", parents}}); err != nil {
		return err
	}
	exists := map[string]bool{}
	for _, r := range rows {
		exists[r.ID] = true
		if strings.Count(r.ID, "/") == 1 && !strings.Contains(r.Comments.Value, folderMarker(app)) {
			return web.Fail(http.StatusConflict, fmt.Sprintf("You already have a shared folder called %s. Pick another app name so its files stay separate.", r.ID))
		}
	}
	for _, d := range datasets {
		if exists[d] {
			continue
		}
		err := c.Call("pool.dataset.create", nil, map[string]any{"name": d, "type": "FILESYSTEM", "share_type": "APPS",
			"comments": folderMarker(app)})
		if err != nil {
			return fmt.Errorf("making the folder %s: %w", d, err)
		}
	}
	return nil
}

func installApp(c *web.Ctx) (any, error) {
	var in installRequest
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	if in.CatalogApp == "" {
		return nil, web.Fail(http.StatusBadRequest, "Pick an app to install.")
	}
	return install(c, in)
}

// ---- custom app from Docker Compose ----

var composeServicesRE = regexp.MustCompile(`(?m)^services:\s*(#.*)?$`)

// ValidateCompose does the checks OpenHex can do before TrueNAS reads the file.
func ValidateCompose(s string) string {
	switch {
	case strings.TrimSpace(s) == "":
		return "Paste a Docker Compose file."
	case len(s) > 256<<10:
		return "That Compose file is too big (over 256 KB)."
	case strings.Contains(s, "\t"):
		return "Compose files use spaces for indenting, not tabs."
	case !composeServicesRE.MatchString(s):
		return "A Compose file needs a top-level services: section."
	case strings.Contains(s, "/ix-apps"), strings.Contains(s, "/.ix-apps"):
		// TrueNAS keeps every app's settings in /mnt/.ix-apps (older
		// versions: <pool>/ix-apps); see compose_guard.go for the rest.
		return "Apps cannot use TrueNAS's own ix-apps folder. Use one of your shared folders instead."
	}
	return composeHostPathProblem(s)
}

func installCustom(c *web.Ctx) (any, error) {
	var in struct {
		AppName string `json:"app_name"`
		Compose string `json:"compose"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	if msg := ValidateAppName(in.AppName); msg != "" {
		return nil, web.Fail(http.StatusBadRequest, msg)
	}
	if msg := ValidateCompose(in.Compose); msg != "" {
		return nil, web.Fail(http.StatusBadRequest, msg)
	}
	ds, err := loadDocker(c)
	if err != nil {
		return nil, err
	}
	if ds.Pool == "" {
		return nil, web.Fail(http.StatusConflict, "Choose a pool for apps first (on the Apps page).")
	}
	if installedNames(c, ds.Pool)[in.AppName] {
		return nil, web.Fail(http.StatusConflict, fmt.Sprintf("An app called %s is already installed. Pick another name.", in.AppName))
	}
	job, err := c.StartJob("app.create", map[string]any{"app_name": in.AppName, "custom_app": true,
		"custom_compose_config_string": in.Compose})
	if err != nil {
		return nil, err
	}
	return map[string]any{"job": job.ID, "app_name": in.AppName}, nil
}
