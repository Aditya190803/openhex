package fake

// Changing an installed app after install: its schema (app.query with
// include_app_schema), settings that TrueNAS keeps fixed (immutable),
// going back a version (app.rollback, app.rollback_versions), release
// notes (app.upgrade_summary's changelog), graphics cards (app.gpu_choices
// and the NVIDIA driver switch of docker.update), and the live log of an
// app's container (the app.container_log_follow event source).

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// versionDetails is what app.query returns as version_details with
// include_app_schema: the installed version's catalog entry, schema
// included. TrueNAS reads it from the app's own folder, so it is there
// even when the catalog no longer has that version; the fake falls back to
// the catalog's latest schema then.
func versionDetails(a *FakeApp) any {
	if a.Custom {
		return map[string]any{"schema": map[string]any{"groups": []any{}, "questions": []any{}}}
	}
	det, err := appDetails(a.Train, a.CatalogApp)
	if err != nil {
		return nil
	}
	vs, _ := det["versions"].(map[string]any)
	if v, ok := vs[a.Version]; ok {
		return v
	}
	if l, _ := det["latest_version"].(string); l != "" {
		return vs[l]
	}
	return nil
}

// immutablePaths lists the dotted paths of a schema's immutable settings.
func immutablePaths(qs []any, prefix string, out *[]string) {
	for _, x := range qs {
		q, _ := x.(map[string]any)
		if q == nil {
			continue
		}
		v, _ := q["variable"].(string)
		p := v
		if prefix != "" {
			p = prefix + "." + v
		}
		sch, _ := q["schema"].(map[string]any)
		if sch == nil {
			continue
		}
		if b, _ := sch["immutable"].(bool); b {
			*out = append(*out, p)
		}
		if attrs, ok := sch["attrs"].([]any); ok {
			immutablePaths(attrs, p, out)
		}
	}
}

// checkImmutable refuses a change to a setting the schema marks immutable,
// as app.schema.normalize_and_validate_values does on update.
func (s *Server) checkImmutable(a *FakeApp, merged map[string]any) error {
	vd, _ := versionDetails(a).(map[string]any)
	sch, _ := vd["schema"].(map[string]any)
	qs, _ := sch["questions"].([]any)
	var paths []string
	immutablePaths(qs, "", &paths)
	for _, p := range paths {
		if !equal(lookupMap(a.Values, p), lookupMap(merged, p)) {
			return Errorf("app_update.values.%s: %s cannot be changed", p, p[strings.LastIndex(p, ".")+1:])
		}
	}
	return nil
}

// changelogFor makes up short release notes for an app version, the way
// the catalog's app_changelog reads (some apps have none).
func changelogFor(app, human string) any {
	if app == "" || strings.HasPrefix(app, "a") {
		return nil
	}
	v := human
	if i := strings.LastIndex(v, "_"); i > 0 {
		v = v[:i]
	}
	return fmt.Sprintf("<h2>%s %s</h2>\n<ul>\n<li>Faster start-up and lower memory use.</li>\n<li>Fixes a problem where some settings were not saved.</li>\n<li>Security fixes from the upstream project.</li>\n</ul>", app, v)
}

// gpu is a graphics card of the stand-in NAS (device.get_gpus, normalized
// like app.gpu_choices_internal).
type gpu struct {
	Slot, Vendor, Description, UUID string
}

// demoGPUs: an Intel processor's built-in graphics and an NVIDIA card.
var demoGPUs = []gpu{
	{Slot: "0000:00:02.0", Vendor: "INTEL", Description: "Intel Corporation AlderLake-S GT1 [UHD Graphics 770]"},
	{Slot: "0000:01:00.0", Vendor: "NVIDIA", Description: "NVIDIA GeForce RTX 3060", UUID: "GPU-2c1d0b8e-6f3a-4d2b-9a51-7b1c0e4f9d23"},
}

// GPUs returns the graphics cards the NAS has (tests may replace them).
func (s *Server) GPUs() []gpu {
	if g, ok := s.Ext["apps.gpus"].([]gpu); ok {
		return g
	}
	return demoGPUs
}

// SetGPUs replaces the NAS's graphics cards (nil: none).
func (s *Server) SetGPUs(g []gpu) { s.Ext["apps.gpus"] = append([]gpu{}, g...) }

// NoGPUs leaves the NAS without graphics cards.
func (s *Server) NoGPUs() { s.Ext["apps.gpus"] = []gpu{} }

var wrapDockerOnce sync.Once

func init() {
	Register("app.rollback_versions", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var name string
		_ = Arg(p, 0, &name)
		a := s.Installed()[name]
		if a == nil {
			return nil, Errorf("App %s does not exist", name)
		}
		return rollbackVersions(a), nil
	})
	Register("app.rollback", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var name string
		var o struct {
			Version  string `json:"app_version"`
			Snapshot *bool  `json:"rollback_snapshot"`
		}
		_ = Arg(p, 0, &name)
		if err := Arg(p, 1, &o); err != nil || o.Version == "" {
			return nil, Errorf("app_rollback.options.app_version: Field required")
		}
		a := s.Installed()[name]
		if a == nil {
			return nil, Errorf("App %s does not exist", name)
		}
		return s.StartJob("app.rollback", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			a := s.Installed()[name]
			if a == nil {
				return nil, Errorf("App %s does not exist", name)
			}
			switch {
			case o.Version == a.Version:
				return nil, Errorf("[EINVAL] options.app_version: Cannot rollback to same version")
			case !contains(rollbackVersions(a), o.Version):
				return nil, Errorf("[EINVAL] options.app_version: Specified version is not available for rollback")
			case a.State == "STOPPED":
				return nil, Errorf("[EINVAL] app_name: App must not be in stopped state to rollback")
			}
			a.Version = o.Version
			if det, err := appDetails(a.Train, a.CatalogApp); err == nil {
				if v, ok := det["versions"].(map[string]any)[o.Version].(map[string]any); ok {
					a.HumanVersion, _ = v["human_version"].(string)
				}
			}
			if a.HumanVersion == "" || !strings.HasSuffix(a.HumanVersion, "_"+o.Version) {
				a.HumanVersion = o.Version
			}
			if a.Meta != nil {
				a.Meta["version"] = o.Version
			}
			// clean_newer_versions: only older versions stay to go back to.
			keep := []string{}
			for _, v := range a.History {
				if versionLess(v, o.Version) {
					keep = append(keep, v)
				}
			}
			a.History = keep
			a.State, a.DeployUntil = "DEPLOYING", time.Now().Add(s.deployDelay())
			return s.appEntry(a, "", false), nil
		}), nil
	})
	Register("app.gpu_choices", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		out := map[string]any{}
		driver, _ := s.Ext["docker.nvidia"].(bool)
		for _, g := range s.GPUs() {
			if g.Vendor == "NVIDIA" && !driver {
				// Without its driver TrueNAS cannot read the card's details
				// ("Unable to locate GPU details from procfs") and leaves it out.
				continue
			}
			vs := map[string]any{}
			if g.UUID != "" {
				vs["uuid"] = g.UUID
			}
			out[g.Slot] = map[string]any{"vendor": g.Vendor, "description": g.Description, "error": nil,
				"vendor_specific_config": vs, "pci_slot": g.Slot,
				"gpu_details": map[string]any{"addr": map[string]any{"pci_slot": g.Slot}, "vendor": g.Vendor,
					"description": g.Description, "available_to_host": true}}
		}
		return out, nil
	})
	Register("docker.nvidia_present", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		for _, g := range s.GPUs() {
			if g.Vendor == "NVIDIA" {
				return true, nil
			}
		}
		return false, nil
	})
	// docker.config and docker.update live with the pools (pools.go). The
	// NVIDIA driver switch (DockerEntry.nvidia) is added here by wrapping
	// them once, when the first server starts.
	Seed(func(*Server) {
		wrapDockerOnce.Do(func() {
			registryMu.Lock()
			defer registryMu.Unlock()
			cfg, upd := registry["docker.config"], registry["docker.update"]
			if cfg == nil || upd == nil {
				return
			}
			registry["docker.config"] = func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
				out, err := cfg(s, sess, p)
				if m, ok := out.(map[string]any); ok && err == nil {
					on, _ := s.Ext["docker.nvidia"].(bool)
					m["nvidia"] = on
				}
				return out, err
			}
			registry["docker.update"] = func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
				var a map[string]json.RawMessage
				_ = Arg(p, 0, &a)
				raw, ok := a["nvidia"]
				if !ok {
					return upd(s, sess, p)
				}
				var on bool
				if json.Unmarshal(raw, &on) != nil {
					return nil, Errorf("docker_update.nvidia: Input should be a valid boolean")
				}
				delete(a, "nvidia")
				if len(a) > 0 {
					return nil, Errorf("docker_update: the stand-in TrueNAS changes the NVIDIA driver on its own")
				}
				return s.StartJob("docker.update", func() (any, error) {
					s.Mu.Lock()
					defer s.Mu.Unlock()
					s.Ext["docker.nvidia"] = on
					return nil, nil
				}), nil
			}
		})
	})
}

func rollbackVersions(a *FakeApp) []string {
	out := []string{}
	for _, v := range a.History {
		if versionLess(v, a.Version) && !contains(out, v) {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return versionLess(out[i], out[j]) })
	return out
}

// ---- app.container_log_follow ----

// LogInterval is how often a followed container log gets a new line
// (tests may shorten it).
var LogInterval = 900 * time.Millisecond

var logWords = []string{
	"GET /api/health 200 3ms", "Scheduled task finished: refresh library", "Cache cleaned: 12 items removed",
	"Client connected from 192.168.1.24", "GET /web/index.html 200 8ms", "Database checkpoint complete",
	"Checking for new files in the library", "Session opened for admin", "Thumbnail queue is empty",
	"Background job finished in 140ms", "POST /api/sessions 201 21ms", "Watching 3 folders for changes",
}

func logStart(svc string) []string {
	return []string{
		"Starting " + svc,
		"Reading settings from /config",
		"Using time zone from the system",
		"Connecting to the database",
		"Database is ready (schema up to date)",
		"Loading plugins: 4 found",
		"[WARN] No hardware transcoding device found, using the processor",
		"Listening on 0.0.0.0:" + "8080",
		svc + " is ready",
	}
}

// startLogFollow runs the app.container_log_follow event source for one
// subscription: the last tail_lines of the log, then a new line now and
// then while the container runs. Called with Mu held.
func (s *Server) startLogFollow(sub *fakeSub, name, arg string) {
	var a struct {
		TailLines   *int   `json:"tail_lines"`
		AppName     string `json:"app_name"`
		ContainerID string `json:"container_id"`
	}
	fail := func(errno int, reason string) {
		go func() {
			notify(sub.sess, "notify_unsubscribed", map[string]any{"collection": name, "error": map[string]any{
				"error": errno, "errname": "EINVAL", "reason": reason, "extra": nil}})
			sub.end()
		}()
	}
	if err := json.Unmarshal([]byte(arg), &a); err != nil || a.AppName == "" || a.ContainerID == "" {
		fail(22, "[EINVAL] app_name: Field required")
		return
	}
	app := s.Installed()[a.AppName]
	if app == nil {
		fail(2, fmt.Sprintf("[ENOENT] App %s does not exist", a.AppName))
		return
	}
	s.settle(app)
	if app.State != "RUNNING" && app.State != "DEPLOYING" && app.State != "CRASHED" {
		fail(14, fmt.Sprintf("[EFAULT] Unable to retrieve logs of stopped '%s' app", a.AppName))
		return
	}
	svc := ""
	for i, n := range app.services() {
		if containerID(app, i) == a.ContainerID {
			svc = n
		}
	}
	if svc == "" {
		fail(2, fmt.Sprintf("[ENOENT] Container \"%s\" not found in app \"%s\"", a.ContainerID, a.AppName))
		return
	}
	tail := 500
	if a.TailLines != nil {
		tail = *a.TailLines
	}
	appName, cid := a.AppName, a.ContainerID
	go func() {
		send := func(t time.Time, line string) {
			notify(sub.sess, "collection_update", map[string]any{"msg": "added", "collection": name,
				"fields": map[string]any{"data": line + "\n", "timestamp": t.UTC().Format("2006-01-02 15:04:05.000000-07:00")}})
		}
		start := logStart(svc)
		now := time.Now()
		var first []string
		for i := 0; i < 30; i++ {
			if i < len(start) {
				first = append(first, start[i])
			} else {
				first = append(first, logWords[(i*7+len(appName))%len(logWords)])
			}
		}
		if tail < len(first) {
			first = first[len(first)-tail:]
		}
		for i, l := range first {
			send(now.Add(time.Duration(i-len(first))*time.Second), l)
		}
		gone := sub.sess.gone
		if gone == nil {
			gone = make(chan struct{})
		}
		t := time.NewTicker(LogInterval)
		defer t.Stop()
		for n := 0; ; n++ {
			select {
			case <-sub.stop:
				return
			case <-gone:
				return
			case <-t.C:
			}
			s.Mu.Lock()
			cur := s.Installed()[appName]
			alive := cur != nil && cur.State != "STOPPED"
			if cur != nil {
				alive = alive && func() bool {
					for i := range cur.services() {
						if containerID(cur, i) == cid {
							return true
						}
					}
					return false
				}()
			}
			s.Mu.Unlock()
			if !alive { // the container went away: TrueNAS ends the stream
				notify(sub.sess, "notify_unsubscribed", map[string]any{"collection": name, "error": nil})
				sub.end()
				return
			}
			send(time.Now(), logWords[(n*5+len(appName))%len(logWords)])
		}
	}()
}
