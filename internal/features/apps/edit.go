package apps

// Changing an installed app: the install form again, filled in with the
// app's current settings (app.config / app.query retrieve_config), saved
// through app.update. TrueNAS's app.update merges the new values into the
// old ones at the top level only, so OpenHex sends each top-level setting
// it changes whole (as resources.go does for the limits). Secrets are not
// sent to the browser and stay as they are unless a new one is typed;
// settings TrueNAS marks immutable are read only. Where the app keeps its
// own data cannot change after install; the shared folders it can see can
// (folders route).

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strings"

	"github.com/Aditya190803/openhex/internal/web"
)

func init() {
	web.Handle("GET /api/apps/installed/{name}/settings", getSettings)
	web.Handle("PUT /api/apps/installed/{name}/settings", putSettings)
	web.Handle("PUT /api/apps/installed/{name}/folders", putFolders)
}

// appWithForm finds an installed app with its settings and the form for
// its installed version. The form is nil for custom apps (they change
// through their Compose file) and when TrueNAS gives no schema.
func appWithForm(c *web.Ctx, name string) (*tnApp, *Form, error) {
	apps, err := queryAppsWith(c, []any{[]any{"name", "=", name}}, true, true)
	if err != nil {
		return nil, nil, err
	}
	if len(apps) == 0 {
		return nil, nil, web.Fail(http.StatusNotFound, fmt.Sprintf("There is no app called %q.", name))
	}
	a := &apps[0]
	if a.CustomApp {
		return a, nil, nil
	}
	var schema *Schema
	if a.VersionDetails != nil && len(a.VersionDetails.Schema.Questions) > 0 {
		schema = &a.VersionDetails.Schema
	} else if app := a.meta("name"); app != "" {
		// An older TrueNAS without include_app_schema: the catalog's copy.
		if _, _, _, vd, err := loadDetails(c, app, a.meta("train"), a.Version); err == nil {
			schema = &vd.Schema
		} else if _, _, _, vd, err := loadDetails(c, app, a.meta("train"), ""); err == nil {
			schema = &vd.Schema
		}
	}
	if schema == nil {
		return a, nil, nil
	}
	if a.Config == nil {
		a.Config = map[string]any{}
	}
	f := EditForm(*schema, a.Config, a.meta("name"), a.meta("title"))
	return a, &f, nil
}

// EditForm is the install form for an installed app, filled in with its
// current settings (config). Secrets show empty, with Set telling whether
// they have a value.
func EditForm(s Schema, config map[string]any, app, title string) Form {
	f := BuildForm(s)
	MarkBulk(&f, app, title)
	fill := func(fl *Field) {
		cur := GetPath(config, fl.Path)
		fl.Filled, fl.Auto = false, ""
		if fl.Kind == "password" || fl.AutoSecret {
			fl.Set = !isEmpty(cur)
			fl.Default, fl.AutoSecret = nil, false
			if fl.Kind != "password" {
				fl.Kind = "password"
			}
			return
		}
		if cur == nil {
			return
		}
		fl.Default = cur
		if fl.Kind == "select" {
			found := false
			for _, o := range fl.Options {
				found = found || jsonEqual(o.Value, cur)
			}
			if !found { // a value the choices no longer list stays a choice
				fl.Options = append(fl.Options, Option{Value: cur, Label: fmt.Sprint(cur)})
			}
		}
	}
	for i := range f.Main {
		fill(&f.Main[i])
	}
	for g := range f.Advanced {
		for i := range f.Advanced[g].Fields {
			fill(&f.Advanced[g].Fields[i])
		}
	}
	for k := range f.Defaults {
		if v := GetPath(config, k); v != nil {
			f.Defaults[k] = v
		}
	}
	return f
}

// emptyish: nothing, an empty string or an empty list.
func emptyish(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	}
	return false
}

func sameValue(a, b any) bool {
	return jsonEqual(a, b) || emptyish(a) && emptyish(b)
}

// deepCopy copies JSON-like values.
func deepCopy(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if json.Unmarshal(b, &out) != nil {
		return v
	}
	return out
}

// Change is one setting the person changed, for saying what was saved.
type Change struct {
	Path  string `json:"path"`
	Label string `json:"label"`
}

// BuildChanges compares the answers (keyed by field path) with the app's
// current settings and returns the values for app.update: each changed
// top-level setting, whole. Answers equal to the current value, empty
// secrets and settings hidden by show_if change nothing. Changing an
// immutable setting is an error.
func BuildChanges(f Form, config map[string]any, answers map[string]any) (map[string]any, []Change, []FieldError) {
	fields := f.allFields()
	eff := f.effective()
	for _, fl := range fields {
		if v, ok := answers[fl.Path]; ok && v != nil && !(fl.Kind == "password" && emptyish(v)) {
			eff[fl.Path] = v
		}
	}
	next, _ := deepCopy(config).(map[string]any)
	if next == nil {
		next = map[string]any{}
	}
	var changes []Change
	var errs []FieldError
	tops := map[string]bool{}
	for _, fl := range fields {
		if !shown(fl.ShowIf, eff) {
			continue
		}
		raw, given := answers[fl.Path]
		if !given || fl.Kind == "password" && emptyish(raw) {
			continue // a secret left empty stays as it is
		}
		v, msg := normalize(fl, raw)
		if msg != "" {
			errs = append(errs, FieldError{Path: fl.Path, Message: fl.Label + ": " + msg})
			continue
		}
		cur := GetPath(config, fl.Path)
		if cur == nil {
			cur = fl.schemaDefault
		}
		if fl.Kind == "number" && v == nil && cur == nil || sameValue(v, cur) {
			continue
		}
		if fl.Immutable {
			errs = append(errs, FieldError{Path: fl.Path, Message: fl.Label + ": this was set when the app was installed and cannot be changed now."})
			continue
		}
		if isEmpty(v) && fl.Required && fl.Kind != "toggle" && !emptyChoice(fl) {
			errs = append(errs, FieldError{Path: fl.Path, Message: fl.Label + ": fill this in."})
			continue
		}
		setPath(next, fl.Path, v)
		tops[strings.SplitN(fl.Path, ".", 2)[0]] = true
		changes = append(changes, Change{Path: fl.Path, Label: fl.Label})
	}
	sort.Slice(errs, func(i, j int) bool { return errs[i].Path < errs[j].Path })
	values := map[string]any{}
	for t := range tops {
		values[t] = next[t]
	}
	return values, changes, errs
}

// portFields lists the form's port number fields.
func portFields(f Form) []Field {
	var out []Field
	for _, fl := range f.allFields() {
		if fl.Kind == "number" && strings.HasSuffix(fl.Path, "port_number") {
			out = append(out, fl)
		}
	}
	return out
}

// otherPorts are the ports other apps use: TrueNAS's used ports without
// the ones this app has now.
func otherPorts(used []int, f Form, config map[string]any, a *tnApp) []int {
	mine := map[int]bool{}
	for _, fl := range portFields(f) {
		if n := intOf(GetPath(config, fl.Path)); n > 0 {
			mine[n] = true
		}
	}
	if a != nil {
		for _, p := range a.Workloads.UsedPorts {
			for _, hp := range p.HostPorts {
				mine[hp.HostPort] = true
			}
		}
	}
	out := []int{}
	seen := map[int]bool{}
	for _, p := range used {
		if !mine[p] && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Ints(out)
	return out
}

// CheckPorts explains a changed port that another app already uses, with
// a free one to pick instead.
func CheckPorts(f Form, values map[string]any, changes []Change, taken []int) []FieldError {
	used := map[int]bool{}
	for _, p := range taken {
		used[p] = true
	}
	var errs []FieldError
	mine := map[int]string{}
	for _, ch := range changes {
		fl := f.FieldByPath(ch.Path)
		if fl == nil || fl.Kind != "number" || !strings.HasSuffix(fl.Path, "port_number") {
			continue
		}
		n := intOf(GetPath(values, ch.Path))
		if n <= 0 {
			continue
		}
		switch {
		case n < 1024 && n != 80 && n != 443:
			// TrueNAS allows them, but they usually belong to the NAS itself.
		case used[n]:
			free := n + 1
			for used[free] && free < 65535 {
				free++
			}
			errs = append(errs, FieldError{Path: ch.Path, Message: fmt.Sprintf("%s: port %d is already used by another app. Pick another, like %d.", fl.Label, n, free)})
			continue
		}
		if other, dup := mine[n]; dup {
			errs = append(errs, FieldError{Path: ch.Path, Message: fmt.Sprintf("%s: port %d is also used for %s. Give each its own port.", fl.Label, n, other)})
		}
		mine[n] = fl.Label
	}
	return errs
}

func usedPorts(c *web.Ctx) []int {
	var ports []int
	if c.Call("app.used_ports", &ports) != nil {
		return []int{}
	}
	return ports
}

func getSettings(c *web.Ctx) (any, error) {
	name := c.Path("name")
	a, f, err := appWithForm(c, name)
	if err != nil {
		return nil, err
	}
	if f == nil {
		return nil, web.Fail(http.StatusBadRequest, customNote(a))
	}
	out := map[string]any{
		"app":        viewOf(*a),
		"form":       f,
		"used_ports": otherPorts(usedPorts(c), *f, a.Config, a),
	}
	if r := appResources(a.Config); r != nil {
		nas := loadNASSize(c)
		out["resources"] = map[string]any{"cpus": r.CPUs, "memory": r.Memory, "nas_cores": nas.Cores, "nas_memory": nas.Memory}
	}
	if f.GPUs != "" {
		st := loadGPUs(c)
		if len(st.Cards) > 0 || st.NVIDIA {
			cur, _ := GetPath(a.Config, f.GPUs).(map[string]any)
			out["gpu"] = map[string]any{"cards": st.Cards, "text": st.Text, "nvidia": st.NVIDIA, "driver_on": st.DriverOn, "on": GPUOn(cur)}
		}
	}
	return out, nil
}

func customNote(a *tnApp) string {
	if a != nil && a.CustomApp {
		return "Custom apps change through their Docker Compose file."
	}
	return "TrueNAS did not say which settings this app has, so OpenHex cannot change them."
}

func putSettings(c *web.Ctx) (any, error) {
	var in struct {
		Values map[string]any `json:"values"`
		GPU    *bool          `json:"gpu"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	name := c.Path("name")
	a, f, err := appWithForm(c, name)
	if err != nil {
		return nil, err
	}
	if f == nil {
		return nil, web.Fail(http.StatusBadRequest, customNote(a))
	}
	if in.Values == nil {
		in.Values = map[string]any{}
	}
	values, changes, errs := BuildChanges(*f, a.Config, in.Values)
	errs = append(errs, CheckPorts(*f, values, changes, otherPorts(usedPorts(c), *f, a.Config, a))...)
	for _, ch := range changes {
		if ch.Path == cpusPath || ch.Path == memoryPath {
			next, _ := values["resources"].(map[string]any)
			lim, _ := next["limits"].(map[string]any)
			if msg := CheckResources(intOf(lim["cpus"]), intOf(lim["memory"]), loadNASSize(c)); msg != "" {
				errs = append(errs, FieldError{Path: "resources", Message: msg})
			}
			break
		}
	}
	if in.GPU != nil && f.GPUs != "" {
		cur, _ := GetPath(a.Config, f.GPUs).(map[string]any)
		if GPUOn(cur) != *in.GPU {
			st := loadGPUs(c)
			if msg := gpuCheck(st, *in.GPU); msg != "" {
				errs = append(errs, FieldError{Path: f.GPUs, Message: msg})
			} else {
				top := strings.SplitN(f.GPUs, ".", 2)[0]
				next, ok := values[top].(map[string]any)
				if !ok {
					next, _ = deepCopy(a.Config[top]).(map[string]any)
					if next == nil {
						next = map[string]any{}
					}
				}
				wrap := map[string]any{top: next}
				setPath(wrap, f.GPUs, GPUValues(st, *in.GPU, cur))
				values[top] = wrap[top]
				changes = append(changes, Change{Path: f.GPUs, Label: "Graphics card"})
			}
		}
	}
	if len(errs) > 0 {
		return nil, fieldErrors(errs)
	}
	if len(changes) == 0 {
		return map[string]any{"unchanged": true, "changes": []Change{}}, nil
	}
	job, err := c.StartJob("app.update", name, map[string]any{"values": values})
	if err != nil {
		return nil, err
	}
	return map[string]any{"job": job.ID, "changes": changes}, nil
}

// DescribeFolders names an app's folders the way its form does ("Your
// photos") and marks the ones that hold the person's own files.
func DescribeFolders(folders []Folder, f Form) {
	slots := map[string]StorageSlot{}
	for _, s := range f.Storage {
		slots[s.Key] = s
	}
	for i := range folders {
		if folders[i].Extra {
			folders[i].Label = "Shared folder"
			continue
		}
		if s, ok := slots[folders[i].Key]; ok {
			folders[i].Label = s.Label
			folders[i].Bulk, folders[i].What = s.Bulk, s.What
		}
	}
}

// extraEntries turns shared folders handed to an app into the entries of
// its additional storage list. ok holds the folder paths that may be used;
// old holds the entries the app has now, by "path|mount": an unchanged
// entry keeps its other settings.
func extraEntries(extras []ExtraFolder, ok map[string]bool, old map[string]map[string]any) ([]any, []PlannedFolder, []FieldError) {
	list := []any{}
	planned := []PlannedFolder{}
	var errs []FieldError
	seen := map[string]bool{}
	for _, e := range extras {
		p := path.Clean(e.Path)
		mp := path.Clean(strings.TrimSpace(e.MountPath))
		if !ok[p] {
			errs = append(errs, FieldError{Path: "extra_storage", Message: fmt.Sprintf("%s is not one of your shared folders.", e.Path)})
			continue
		}
		if mp == "." || mp == "/" || !mountPathRE.MatchString(mp) {
			errs = append(errs, FieldError{Path: "extra_storage", Message: fmt.Sprintf("Where %s appears inside the app must be a path like /media/%s.", path.Base(p), path.Base(p))})
			continue
		}
		if seen[mp] {
			errs = append(errs, FieldError{Path: "extra_storage", Message: fmt.Sprintf("Two folders would appear at %s inside the app. Give each its own place.", mp)})
			continue
		}
		seen[mp] = true
		entry := map[string]any{"type": "host_path", "read_only": e.ReadOnly, "mount_path": mp,
			"host_path_config": map[string]any{"acl_enable": false, "path": p}}
		if prev, found := old[p+"|"+mp]; found {
			entry, _ = deepCopy(prev).(map[string]any)
			entry["read_only"] = e.ReadOnly
		}
		list = append(list, entry)
		planned = append(planned, PlannedFolder{Label: "Shared folder at " + mp, Path: p})
	}
	return list, planned, errs
}

// putFolders sets the shared folders an app can see (its additional
// storage). Folders it keeps its own data in stay where they are.
func putFolders(c *web.Ctx) (any, error) {
	var in struct {
		Folders []ExtraFolder `json:"folders"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	name := c.Path("name")
	a, f, err := appWithForm(c, name)
	if err != nil {
		return nil, err
	}
	if f == nil {
		return nil, web.Fail(http.StatusBadRequest, customNote(a))
	}
	if f.ExtraStorage == "" {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("%s cannot be given extra folders.", viewOf(*a).Title))
	}
	shared, err := sharedFolders(c)
	if err != nil {
		return nil, err
	}
	ok := map[string]bool{}
	for _, s := range shared {
		ok[path.Clean(s.Path)] = true
	}
	// What the app has now: host folders it already sees may stay even if
	// they are not shared folders (picked in TrueNAS); other kinds (network
	// shares, TrueNAS volumes) are kept as they are.
	old := map[string]map[string]any{}
	var keep []any
	cur, _ := GetPath(a.Config, f.ExtraStorage).([]any)
	for _, e := range cur {
		m, _ := e.(map[string]any)
		if m == nil {
			continue
		}
		if m["type"] != "host_path" {
			keep = append(keep, m)
			continue
		}
		p, _ := GetPath(m, "host_path_config.path").(string)
		mp, _ := m["mount_path"].(string)
		if p != "" {
			old[path.Clean(p)+"|"+path.Clean(mp)] = m
			ok[path.Clean(p)] = true
		}
	}
	list, _, errs := extraEntries(in.Folders, ok, old)
	if len(errs) > 0 {
		return nil, fieldErrors(errs)
	}
	list = append(list, keep...)
	top := strings.SplitN(f.ExtraStorage, ".", 2)[0]
	next, _ := deepCopy(map[string]any{top: a.Config[top]}).(map[string]any)
	if _, isMap := next[top].(map[string]any); !isMap && strings.Contains(f.ExtraStorage, ".") {
		next[top] = map[string]any{}
	}
	if sameValue(GetPath(next, f.ExtraStorage), list) {
		return map[string]any{"unchanged": true}, nil
	}
	setPath(next, f.ExtraStorage, list)
	job, err := c.StartJob("app.update", name, map[string]any{"values": map[string]any{top: next[top]}})
	if err != nil {
		return nil, err
	}
	return map[string]any{"job": job.ID}, nil
}
