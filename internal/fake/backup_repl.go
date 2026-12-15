package fake

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"
)

// Backup methods of the stand-in TrueNAS, part 2: SSH keychain credentials,
// replication tasks (PUSH/PULL, SSH/LOCAL) and rsync tasks.
//
// Other boxes are imaginary: a host name containing "offline" cannot be
// reached, which lets the demo and the tests show failures. The demo
// password for pairing with another box is "demo".

type fakeCred struct {
	ID    int
	Name  string
	Type  string
	Attrs map[string]any
}

func (c *fakeCred) entry() map[string]any {
	return map[string]any{"id": c.ID, "name": c.Name, "type": c.Type, "attributes": c.Attrs}
}

func (c *fakeCred) host() string { h, _ := c.Attrs["host"].(string); return h }

type fakeRepl struct {
	ID      int
	Data    map[string]any
	TaskIDs []int
	State   map[string]any
	LastJob int
}

func (r *fakeRepl) unbindTask(id int) {
	out := []int{}
	for _, t := range r.TaskIDs {
		if t != id {
			out = append(out, t)
		}
	}
	r.TaskIDs = out
}

type fakeRsync struct {
	ID       int
	Data     map[string]any
	LastJob  int
	Finished time.Time
}

func offline(host string) bool { return strings.Contains(strings.ToLower(host), "offline") }

func (s *Server) findCred(id int) *fakeCred {
	for _, c := range s.backupSt().Creds {
		if c.ID == id {
			return c
		}
	}
	return nil
}

func (s *Server) findRepl(id int) *fakeRepl {
	for _, r := range s.backupSt().Repls {
		if r.ID == id {
			return r
		}
	}
	return nil
}

func (s *Server) jobByID(id int) *Job {
	for _, j := range s.Jobs {
		if j.ID == id {
			return j
		}
	}
	return nil
}

func randKey(seed string, n int) string {
	b := make([]byte, n)
	h := smallHash(seed)
	for i := range b {
		h = h*1103515245 + 12345
		b[i] = byte(h >> 16)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func (s *Server) remoteAdd(host, ds string) {
	st := s.backupSt()
	parts := strings.Split(ds, "/")
	for i := 1; i <= len(parts); i++ {
		p := strings.Join(parts[:i], "/")
		if !contains(st.Remote[host], p) {
			st.Remote[host] = append(st.Remote[host], p)
		}
	}
	sort.Strings(st.Remote[host])
}

func (s *Server) seedRemote(host string) {
	if len(s.backupSt().Remote[host]) > 0 {
		return
	}
	for _, d := range []string{"tank/Family Photos", "tank/Documents", "tank/Media", "backup"} {
		s.remoteAdd(host, d)
	}
}

// BackupSetReplicationState lets tests pretend a replication ran at a given
// time. Call with Mu held.
func (s *Server) BackupSetReplicationState(id int, state string, at time.Time, errText string) {
	r := s.findRepl(id)
	if r == nil {
		return
	}
	r.State = map[string]any{"state": state, "datetime": map[string]any{"$date": at.UnixMilli()}}
	if errText != "" {
		r.State["error"] = errText
	}
}

// ---- replication ----

var replKeys = []string{"name", "direction", "transport", "ssh_credentials", "netcat_active_side", "netcat_active_side_listen_address",
	"netcat_active_side_port_min", "netcat_active_side_port_max", "netcat_passive_side_connect_address", "sudo",
	"source_datasets", "target_dataset", "recursive", "exclude", "properties", "properties_exclude", "properties_override",
	"replicate", "encryption", "encryption_inherit", "encryption_key", "encryption_key_format", "encryption_key_location",
	"periodic_snapshot_tasks", "naming_schema", "also_include_naming_schema", "name_regex", "auto", "schedule",
	"restrict_schedule", "only_matching_schedule", "allow_from_scratch", "readonly", "hold_pending_snapshots",
	"retention_policy", "lifetime_value", "lifetime_unit", "lifetimes", "compression", "speed_limit", "large_block",
	"embed", "compressed", "retries", "logging_level", "enabled"}

func replDefaults() map[string]any {
	return map[string]any{
		"ssh_credentials": nil, "netcat_active_side": nil, "netcat_active_side_listen_address": nil,
		"netcat_active_side_port_min": nil, "netcat_active_side_port_max": nil, "netcat_passive_side_connect_address": nil,
		"sudo": false, "exclude": []any{}, "properties": true, "properties_exclude": []any{}, "properties_override": map[string]any{},
		"replicate": false, "encryption": false, "encryption_inherit": nil, "encryption_key": nil, "encryption_key_format": nil,
		"encryption_key_location": nil, "naming_schema": []any{}, "also_include_naming_schema": []any{}, "name_regex": nil,
		"schedule": nil, "restrict_schedule": nil, "only_matching_schedule": false, "allow_from_scratch": false,
		"readonly": "SET", "hold_pending_snapshots": false, "lifetime_value": nil, "lifetime_unit": nil, "lifetimes": []any{},
		"compression": nil, "speed_limit": nil, "large_block": true, "embed": false, "compressed": true, "retries": 5,
		"logging_level": nil, "enabled": true,
	}
}

func listLen(v any) int { l, _ := v.([]any); return len(l) }

func strList(v any) []string {
	out := []string{}
	l, _ := v.([]any)
	for _, x := range l {
		out = append(out, fmt.Sprint(x))
	}
	return out
}

func cronDefaults(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := map[string]any{"minute": "00", "hour": "*", "dom": "*", "month": "*", "dow": "*", "begin": "00:00", "end": "23:59"}
	for k, x := range m {
		out[k] = fmt.Sprint(x)
	}
	return out
}

// validateRepl follows the rules in TrueNAS's replication plugin. Call with Mu held.
func (s *Server) validateRepl(prefix string, d map[string]any, selfID int) error {
	e := func(field, msg string) error { return Errorf("%s.%s: %s", prefix, field, msg) }
	name, _ := d["name"].(string)
	if strings.TrimSpace(name) == "" {
		return e("name", "Field required")
	}
	for _, r := range s.backupSt().Repls {
		if r.ID != selfID && r.Data["name"] == name {
			return e("name", "Replication task with this name already exists")
		}
	}
	dir, _ := d["direction"].(string)
	transport, _ := d["transport"].(string)
	if dir != "PUSH" && dir != "PULL" {
		return e("direction", "Input should be 'PUSH' or 'PULL'")
	}
	if !contains([]string{"SSH", "SSH+NETCAT", "LOCAL"}, transport) {
		return e("transport", "Input should be 'SSH', 'SSH+NETCAT' or 'LOCAL'")
	}
	for _, k := range []string{"recursive", "auto", "retention_policy", "source_datasets", "target_dataset"} {
		if _, ok := d[k]; !ok {
			return e(k, "Field required")
		}
	}
	srcs := strList(d["source_datasets"])
	if len(srcs) == 0 {
		return e("source_datasets", "List should have at least 1 item after validation, not 0")
	}
	if t, _ := d["target_dataset"].(string); t == "" {
		return e("target_dataset", "Field required")
	}
	rp, _ := d["retention_policy"].(string)
	if !contains([]string{"SOURCE", "CUSTOM", "NONE"}, rp) {
		return e("retention_policy", "Input should be 'SOURCE', 'CUSTOM' or 'NONE'")
	}
	auto, _ := d["auto"].(bool)
	hasSchedule := d["schedule"] != nil
	regex, _ := d["name_regex"].(string)
	tasks := listLen(d["periodic_snapshot_tasks"])
	if dir == "PUSH" {
		if listLen(d["naming_schema"]) > 0 {
			return e("naming_schema", "This field has no sense for push replication")
		}
		if tasks == 0 && listLen(d["also_include_naming_schema"]) == 0 && regex == "" {
			return e("periodic_snapshot_tasks", "You must at least either bind a periodic snapshot task or provide \"Also Include Naming Schema\" or \"Name Regex\" for push replication task")
		}
		if auto && tasks == 0 && !hasSchedule {
			return e("auto", "Push replication that runs automatically must be either bound to a periodic snapshot task or have a schedule")
		}
		for _, src := range srcs {
			if s.FindDataset(src) == nil {
				return e("source_datasets", fmt.Sprintf("Dataset %s does not exist", src))
			}
		}
	} else {
		if auto && !hasSchedule {
			return e("auto", "Pull replication that runs automatically must have a schedule")
		}
		if tasks > 0 {
			return e("periodic_snapshot_tasks", "Pull replication can't be bound to a periodic snapshot task")
		}
		if listLen(d["naming_schema"]) == 0 && regex == "" {
			return e("naming_schema", "Naming schema or Name regex are required for pull replication")
		}
		if listLen(d["also_include_naming_schema"]) > 0 {
			return e("also_include_naming_schema", "This field has no sense for pull replication")
		}
		if h, _ := d["hold_pending_snapshots"].(bool); h {
			return e("hold_pending_snapshots", "Pull replication tasks can't hold pending snapshots because they don't do source retention")
		}
	}
	if transport == "LOCAL" {
		if d["ssh_credentials"] != nil {
			return e("ssh_credentials", "Remote credentials have no sense for local replication")
		}
		if d["compression"] != nil {
			return e("compression", "Compression has no sense for local replication")
		}
		if d["speed_limit"] != nil {
			return e("speed_limit", "Speed limit has no sense for local replication")
		}
	} else {
		id, ok := d["ssh_credentials"].(float64)
		if !ok {
			return e("ssh_credentials", "SSH Credentials are required for non-local replication")
		}
		if c := s.findCred(int(id)); c == nil || c.Type != "SSH_CREDENTIALS" {
			return e("ssh_credentials", "Credential does not exist or is not of SSH_CREDENTIALS type")
		}
	}
	if c, ok := d["compression"].(string); ok && !contains([]string{"LZ4", "PIGZ", "PLZIP"}, c) {
		return e("compression", "Input should be 'LZ4', 'PIGZ' or 'PLZIP'")
	}
	if enc, _ := d["encryption"].(bool); enc {
		if inh, _ := d["encryption_inherit"].(bool); !inh {
			for _, k := range []string{"encryption_key", "encryption_key_format", "encryption_key_location"} {
				if d[k] == nil {
					return e(k, "This property is required when remote dataset encryption is enabled")
				}
			}
			if f, _ := d["encryption_key_format"].(string); f == "PASSPHRASE" {
				if k, _ := d["encryption_key"].(string); len(k) < 8 {
					return e("encryption_key", "Passphrase must be at least 8 characters")
				}
			}
		}
	}
	if hasSchedule && !auto {
		return e("schedule", "You can't have schedule for replication that does not run automatically")
	}
	if regex != "" {
		if tasks > 0 {
			return e("name_regex", "Naming regex can't be used with periodic snapshot tasks")
		}
		if listLen(d["naming_schema"]) > 0 || listLen(d["also_include_naming_schema"]) > 0 {
			return e("name_regex", "Naming regex can't be used with Naming schema")
		}
		if rp == "CUSTOM" {
			return e("retention_policy", "Only `Same as Source` and `None` retention policies can be used with Naming regex")
		}
	}
	if rp == "CUSTOM" {
		if d["lifetime_value"] == nil || d["lifetime_unit"] == nil {
			return e("lifetime_value", "This field is required for custom retention policy")
		}
	} else if d["lifetime_value"] != nil || d["lifetime_unit"] != nil {
		return e("lifetime_value", "This field has no sense for specified retention policy")
	}
	if ro, _ := d["readonly"].(string); !contains([]string{"SET", "REQUIRE", "IGNORE"}, ro) {
		return e("readonly", "Input should be 'SET', 'REQUIRE' or 'IGNORE'")
	}
	enabled, _ := d["enabled"].(bool)
	for _, x := range strList(d["periodic_snapshot_tasks"]) {
		var id int
		fmt.Sscanf(x, "%d", &id)
		t := s.findSnapTask(id)
		if t == nil {
			return e("periodic_snapshot_tasks", fmt.Sprintf("Periodic snapshot task %d does not exist", id))
		}
		if enabled && !t.Enabled {
			return e("periodic_snapshot_tasks", "You can't bind disabled periodic snapshot task to enabled replication task")
		}
	}
	return nil
}

func (s *Server) replEntry(r *fakeRepl) map[string]any {
	out := map[string]any{}
	for k, v := range r.Data {
		out[k] = v
	}
	out["id"] = r.ID
	if id, ok := r.Data["ssh_credentials"].(float64); ok {
		if c := s.findCred(int(id)); c != nil {
			out["ssh_credentials"] = c.entry()
		}
	}
	tasks := []any{}
	for _, id := range r.TaskIDs {
		if t := s.findSnapTask(id); t != nil {
			e := s.taskEntry(t)
			e["state"] = "FINISHED"
			delete(e, "vmware_sync")
			tasks = append(tasks, e)
		}
	}
	out["periodic_snapshot_tasks"] = tasks
	out["state"] = r.State
	out["job"] = nil
	if j := s.jobByID(r.LastJob); j != nil && j.State == "RUNNING" {
		out["job"] = map[string]any{"id": j.ID, "state": j.State, "progress": j.Progress}
	}
	out["has_encrypted_dataset_keys"] = false
	return out
}

func (s *Server) applyRepl(prefix string, r *fakeRepl, a map[string]any) error {
	if err := checkKeys(prefix, a, replKeys...); err != nil {
		return err
	}
	data := map[string]any{}
	for k, v := range r.Data {
		data[k] = v
	}
	for k, v := range a {
		if k == "schedule" || k == "restrict_schedule" {
			v = cronDefaults(v)
		}
		data[k] = v
	}
	if _, ok := a["periodic_snapshot_tasks"]; !ok {
		ids := []any{}
		for _, id := range r.TaskIDs {
			ids = append(ids, float64(id))
		}
		data["periodic_snapshot_tasks"] = ids
	}
	if err := s.validateRepl(prefix, data, r.ID); err != nil {
		return err
	}
	if v, ok := a["periodic_snapshot_tasks"]; ok {
		r.TaskIDs = []int{}
		for _, x := range strList(v) {
			var id int
			fmt.Sscanf(x, "%d", &id)
			r.TaskIDs = append(r.TaskIDs, id)
		}
	}
	delete(data, "periodic_snapshot_tasks")
	r.Data = data
	return nil
}

// runRepl does the copy of a replication task. Call with Mu held.
func (s *Server) runRepl(r *fakeRepl) error {
	dir, _ := r.Data["direction"].(string)
	transport, _ := r.Data["transport"].(string)
	target, _ := r.Data["target_dataset"].(string)
	srcs := strList(r.Data["source_datasets"])
	var cred *fakeCred
	if id, ok := r.Data["ssh_credentials"].(float64); ok {
		cred = s.findCred(int(id))
	}
	if transport != "LOCAL" {
		if cred == nil {
			return Errorf("SSH credentials were deleted")
		}
		if offline(cred.host()) {
			return Errorf("[EHOSTUNREACH] Unable to connect to %s: No route to host", cred.host())
		}
	}
	targetFor := func(src string) string {
		if len(srcs) == 1 {
			return target
		}
		return target + "/" + path.Base(src)
	}
	last := ""
	if dir == "PUSH" && transport != "LOCAL" {
		if pool := strings.SplitN(target, "/", 2)[0]; !contains(s.backupSt().Remote[cred.host()], pool) {
			return Errorf("Target pool %s does not exist on %s", pool, cred.host())
		}
	}
	if dir == "PUSH" {
		for _, src := range srcs {
			sn := s.newestSnap(src)
			if sn == nil {
				return Errorf("Dataset %s does not have any snapshots matching the naming schema", src)
			}
			dst := targetFor(src)
			last = dst + "@" + sn.Name
			for _, child := range s.datasetsUnder(src, true, nil) {
				name := dst + strings.TrimPrefix(child.ID, src)
				if transport == "LOCAL" {
					parent := name[:strings.LastIndex(name, "/")]
					if s.FindDataset(parent) == nil {
						return Errorf("Target dataset %s does not exist", parent)
					}
					if d := s.FindDataset(name); d != nil {
						d.Used = child.Used
					} else {
						s.Datasets = append(s.Datasets, &Dataset{ID: name, Pool: strings.SplitN(name, "/", 2)[0], ShareType: child.ShareType, Used: child.Used, Props: map[string]string{}})
					}
				} else {
					s.remoteAdd(cred.host(), name)
				}
			}
		}
	} else {
		for _, src := range srcs {
			if !contains(s.backupSt().Remote[cred.host()], src) {
				return Errorf("Source dataset %s does not exist on remote side", src)
			}
			dst := targetFor(src)
			parent := dst[:strings.LastIndex(dst, "/")]
			if s.FindDataset(parent) == nil {
				return Errorf("Target dataset %s does not exist", parent)
			}
			for _, rd := range s.backupSt().Remote[cred.host()] {
				if rd != src && !strings.HasPrefix(rd, src+"/") {
					continue
				}
				name := dst + strings.TrimPrefix(rd, src)
				if s.FindDataset(name) == nil {
					s.Datasets = append(s.Datasets, &Dataset{ID: name, Pool: strings.SplitN(name, "/", 2)[0], ShareType: "GENERIC",
						Used: (smallHash(rd)%3000 + 500) << 20, Props: map[string]string{}})
				}
			}
			last = dst + "@auto-" + time.Now().UTC().Format("2006-01-02_15-04")
		}
	}
	r.State = map[string]any{"state": "FINISHED", "datetime": map[string]any{"$date": time.Now().UnixMilli()}, "warnings": []any{}, "last_snapshot": last}
	return nil
}

// ---- rsync ----

var rsyncKeys = []string{"path", "user", "mode", "remotehost", "remoteport", "remotemodule", "ssh_credentials", "remotepath",
	"direction", "desc", "schedule", "recursive", "times", "compress", "archive", "delete", "quiet", "preserveperm",
	"preserveattr", "delayupdates", "extra", "enabled", "validate_rpath", "ssh_keyscan"}

func rsyncDefaults() map[string]any {
	return map[string]any{"mode": "MODULE", "remotehost": nil, "remoteport": nil, "remotemodule": nil, "ssh_credentials": nil,
		"remotepath": "", "direction": "PUSH", "desc": "", "schedule": cronDefaults(map[string]any{}), "recursive": true, "times": true,
		"compress": true, "archive": false, "delete": false, "quiet": false, "preserveperm": false, "preserveattr": false,
		"delayupdates": true, "extra": []any{}, "enabled": true}
}

func (s *Server) validateRsync(prefix string, d map[string]any) error {
	e := func(field, msg string) error { return Errorf("%s.%s: %s", prefix, field, msg) }
	p, _ := d["path"].(string)
	if p == "" {
		return e("path", "Field required")
	}
	found := false
	for _, ds := range s.Datasets {
		mp := "/mnt/" + ds.ID
		found = found || p == mp || strings.HasPrefix(p, mp+"/")
	}
	if !found {
		return e("path", "The path must reside within a pool mount point")
	}
	user, _ := d["user"].(string)
	if user == "" {
		return e("user", "Field required")
	}
	if s.FindUser(user) == nil {
		return e("user", fmt.Sprintf("Provided user \"%s\" does not exist", user))
	}
	if dir, _ := d["direction"].(string); dir != "PUSH" && dir != "PULL" {
		return e("direction", "Input should be 'PULL' or 'PUSH'")
	}
	switch d["mode"] {
	case "MODULE":
		if h, _ := d["remotehost"].(string); h == "" {
			return e("remotehost", "This field is required")
		}
		if m, _ := d["remotemodule"].(string); m == "" {
			return e("remotemodule", "This field is required")
		}
		if d["ssh_credentials"] != nil {
			return e("ssh_credentials", "SSH credentials can't be used when mode is MODULE")
		}
	case "SSH":
		if id, ok := d["ssh_credentials"].(float64); ok {
			if c := s.findCred(int(id)); c == nil || c.Type != "SSH_CREDENTIALS" {
				return e("ssh_credentials", "Credential does not exist or is not of SSH_CREDENTIALS type")
			}
		} else {
			if h, _ := d["remotehost"].(string); h == "" {
				return e("remotehost", "This field is required")
			}
			return e("user", "In order to use rsync over SSH you need a user with a private key (DSA/ECDSA/RSA) set up in home dir.")
		}
		if rp, _ := d["remotepath"].(string); rp == "" {
			return e("remotepath", "This field is required")
		}
	default:
		return e("mode", "Input should be 'MODULE' or 'SSH'")
	}
	return nil
}

func (s *Server) rsyncEntry(t *fakeRsync) map[string]any {
	out := map[string]any{}
	for k, v := range t.Data {
		out[k] = v
	}
	out["id"] = t.ID
	p, _ := t.Data["path"].(string)
	out["dataset"], out["relative_path"] = nil, nil
	best := ""
	for _, ds := range s.Datasets {
		mp := "/mnt/" + ds.ID
		if (p == mp || strings.HasPrefix(p, mp+"/")) && len(ds.ID) > len(best) {
			best = ds.ID
		}
	}
	if best != "" {
		out["dataset"], out["relative_path"] = best, strings.TrimPrefix(strings.TrimPrefix(p, "/mnt/"+best), "/")
	}
	if id, ok := t.Data["ssh_credentials"].(float64); ok {
		if c := s.findCred(int(id)); c != nil {
			out["ssh_credentials"] = c.entry()
		}
	}
	out["locked"] = false
	out["job"] = nil
	if j := s.jobByID(t.LastJob); j != nil {
		job := map[string]any{"id": j.ID, "method": j.Method, "state": j.State, "error": j.Error, "progress": j.Progress,
			"time_started": map[string]any{"$date": j.TimeAt.UnixMilli()}, "time_finished": nil}
		if !t.Finished.IsZero() && j.State != "RUNNING" {
			job["time_finished"] = map[string]any{"$date": t.Finished.UnixMilli()}
		}
		out["job"] = job
	}
	return out
}

func (s *Server) findRsync(id int) *fakeRsync {
	for _, t := range s.backupSt().Rsync {
		if t.ID == id {
			return t
		}
	}
	return nil
}

func init() {
	// ---- keychain ----
	Register("keychaincredential.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		rows := []map[string]any{}
		for _, c := range s.backupSt().Creds {
			rows = append(rows, c.entry())
		}
		return Query(rows, filters, opts)
	})
	Register("keychaincredential.create", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			Name       string         `json:"name"`
			Type       string         `json:"type"`
			Attributes map[string]any `json:"attributes"`
		}
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		c, err := s.createCred(a.Name, a.Type, a.Attributes)
		if err != nil {
			return nil, err
		}
		return c.entry(), nil
	})
	Register("keychaincredential.delete", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		var o struct {
			Cascade bool `json:"cascade"`
		}
		_ = Arg(p, 0, &id)
		_ = Arg(p, 1, &o)
		st := s.backupSt()
		c := s.findCred(id)
		if c == nil {
			return nil, Errorf("keychaincredential_delete: Credential %d does not exist", id)
		}
		if !o.Cascade {
			for _, r := range st.Repls {
				if v, _ := r.Data["ssh_credentials"].(float64); int(v) == id {
					return nil, Errorf("This credential is used by replication task %q", r.Data["name"])
				}
			}
			for _, t := range st.Rsync {
				if v, _ := t.Data["ssh_credentials"].(float64); int(v) == id {
					return nil, Errorf("This credential is used by rsync task %d", t.ID)
				}
			}
			for _, o := range st.Creds {
				if v, _ := o.Attrs["private_key"].(float64); o.Type == "SSH_CREDENTIALS" && int(v) == id {
					return nil, Errorf("This key pair is used by SSH connection %q", o.Name)
				}
			}
		}
		for i, x := range st.Creds {
			if x == c {
				st.Creds = append(st.Creds[:i], st.Creds[i+1:]...)
				break
			}
		}
		return nil, nil
	})
	Register("keychaincredential.generate_ssh_key_pair", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		seed := fmt.Sprint(time.Now().UnixNano(), s.NextID("sshkey"))
		return map[string]any{
			"private_key": "-----BEGIN OPENSSH PRIVATE KEY-----\n" + randKey(seed+"priv", 96) + "\n-----END OPENSSH PRIVATE KEY-----\n",
			"public_key":  "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABgQ" + randKey(seed+"pub", 48),
		}, nil
	})
	Register("keychaincredential.remote_ssh_host_key_scan", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			Host string `json:"host"`
			Port int    `json:"port"`
		}
		_ = Arg(p, 0, &a)
		if a.Host == "" {
			return nil, Errorf("keychain_remote_ssh_host_key_scan.host: Field required")
		}
		if offline(a.Host) {
			return nil, Errorf("ssh-keyscan failed: Connection refused")
		}
		return "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI" + randKey(a.Host, 24), nil
	})
	Register("keychaincredential.remote_ssh_semiautomatic_setup", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a map[string]any
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		if err := checkKeys("keychain_remote_ssh_semiautomatic_setup", a, "name", "url", "verify_ssl", "token", "admin_username",
			"password", "otp_token", "username", "private_key", "connect_timeout", "sudo"); err != nil {
			return nil, err
		}
		name, _ := a["name"].(string)
		raw, _ := a["url"].(string)
		u, err := url.Parse(raw)
		if name == "" {
			return nil, Errorf("keychain_remote_ssh_semiautomatic_setup.name: Field required")
		}
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return nil, Errorf("keychain_remote_ssh_semiautomatic_setup.url: Input should be a valid URL")
		}
		keyID, _ := a["private_key"].(float64)
		if k := s.findCred(int(keyID)); k == nil || k.Type != "SSH_KEY_PAIR" {
			return nil, Errorf("Specified key pair not found")
		}
		if offline(u.Hostname()) {
			return nil, Errorf("Unable to connect to remote system: [Errno 113] No route to host")
		}
		token, _ := a["token"].(string)
		pass, _ := a["password"].(string)
		admin, _ := a["admin_username"].(string)
		switch {
		case token != "":
			if token != "demo-token" {
				return nil, Errorf("Invalid token")
			}
		case pass != "":
			if admin == "" || pass != "demo" {
				return nil, Errorf("Invalid username or password")
			}
		default:
			return nil, Errorf("You should specify either remote system password or temporary authentication token")
		}
		user, _ := a["username"].(string)
		if user == "" {
			user = "root"
		}
		s.seedRemote(u.Hostname())
		c, err := s.createCred(name, "SSH_CREDENTIALS", map[string]any{"host": u.Hostname(), "port": float64(22), "username": user,
			"private_key": keyID, "remote_host_key": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI" + randKey(u.Hostname(), 24),
			"connect_timeout": float64(10)})
		if err != nil {
			return nil, err
		}
		return c.entry(), nil
	})

	// ---- replication ----
	Register("replication.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		s.backupTick()
		rows := []map[string]any{}
		for _, r := range s.backupSt().Repls {
			rows = append(rows, s.replEntry(r))
		}
		return Query(rows, filters, opts)
	})
	Register("replication.create", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a map[string]any
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		r := &fakeRepl{Data: replDefaults(), TaskIDs: []int{}, State: map[string]any{"state": "PENDING"}}
		if err := s.applyRepl("replication_create", r, a); err != nil {
			return nil, err
		}
		r.ID = s.NextID("replication")
		st := s.backupSt()
		st.Repls = append(st.Repls, r)
		return s.replEntry(r), nil
	})
	Register("replication.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		var a map[string]any
		_ = Arg(p, 0, &id)
		if err := Arg(p, 1, &a); err != nil {
			return nil, err
		}
		r := s.findRepl(id)
		if r == nil {
			return nil, Errorf("replication_update: Replication task %d does not exist", id)
		}
		cp := *r
		if err := s.applyRepl("replication_update", &cp, a); err != nil {
			return nil, err
		}
		*r = cp
		return s.replEntry(r), nil
	})
	Register("replication.delete", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		_ = Arg(p, 0, &id)
		st := s.backupSt()
		for i, r := range st.Repls {
			if r.ID == id {
				st.Repls = append(st.Repls[:i], st.Repls[i+1:]...)
				return true, nil
			}
		}
		return nil, Errorf("replication_delete: Replication task %d does not exist", id)
	})
	Register("replication.run", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		_ = Arg(p, 0, &id)
		r := s.findRepl(id)
		if r == nil {
			return nil, Errorf("Replication task %d does not exist", id)
		}
		if r.State["state"] == "RUNNING" {
			return nil, Errorf("Task is already running")
		}
		r.State = map[string]any{"state": "RUNNING", "datetime": map[string]any{"$date": time.Now().UnixMilli()}}
		r.LastJob = s.StartJob("replication.run", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			if err := s.runRepl(r); err != nil {
				r.State = map[string]any{"state": "ERROR", "datetime": map[string]any{"$date": time.Now().UnixMilli()}, "error": err.Error()}
				return nil, err
			}
			return nil, nil
		})
		return r.LastJob, nil
	})
	Register("replication.list_datasets", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var transport string
		var credID int
		_ = Arg(p, 0, &transport)
		_ = Arg(p, 1, &credID)
		if transport == "LOCAL" {
			out := []string{}
			for _, d := range s.Datasets {
				out = append(out, d.ID)
			}
			sort.Strings(out)
			return out, nil
		}
		c := s.findCred(credID)
		if c == nil || c.Type != "SSH_CREDENTIALS" {
			return nil, Errorf("SSH credentials are required")
		}
		if offline(c.host()) {
			return nil, Errorf("[EHOSTUNREACH] Unable to connect to %s: No route to host", c.host())
		}
		return append([]string{}, s.backupSt().Remote[c.host()]...), nil
	})
	Register("replication.create_dataset", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var ds, transport string
		var credID int
		_ = Arg(p, 0, &ds)
		_ = Arg(p, 1, &transport)
		_ = Arg(p, 2, &credID)
		if transport == "LOCAL" {
			if s.FindDataset(ds) == nil {
				s.Datasets = append(s.Datasets, &Dataset{ID: ds, Pool: strings.SplitN(ds, "/", 2)[0], ShareType: "GENERIC", Used: 96 << 10, Props: map[string]string{}})
			}
			return nil, nil
		}
		c := s.findCred(credID)
		if c == nil {
			return nil, Errorf("SSH credentials are required")
		}
		if offline(c.host()) {
			return nil, Errorf("[EHOSTUNREACH] Unable to connect to %s", c.host())
		}
		pool := strings.SplitN(ds, "/", 2)[0]
		if !contains(s.backupSt().Remote[c.host()], pool) {
			return nil, Errorf("Pool %s does not exist on the remote side", pool)
		}
		s.remoteAdd(c.host(), ds)
		return nil, nil
	})

	// ---- rsync ----
	Register("rsynctask.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		rows := []map[string]any{}
		for _, t := range s.backupSt().Rsync {
			rows = append(rows, s.rsyncEntry(t))
		}
		return Query(rows, filters, opts)
	})
	Register("rsynctask.create", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a map[string]any
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		if err := checkKeys("rsync_task_create", a, rsyncKeys...); err != nil {
			return nil, err
		}
		d := rsyncDefaults()
		for k, v := range a {
			if k == "schedule" {
				v = cronDefaults(v)
			}
			d[k] = v
		}
		delete(d, "validate_rpath")
		delete(d, "ssh_keyscan")
		if err := s.validateRsync("rsync_task_create", d); err != nil {
			return nil, err
		}
		t := &fakeRsync{ID: s.NextID("rsync"), Data: d}
		st := s.backupSt()
		st.Rsync = append(st.Rsync, t)
		return s.rsyncEntry(t), nil
	})
	Register("rsynctask.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		var a map[string]any
		_ = Arg(p, 0, &id)
		if err := Arg(p, 1, &a); err != nil {
			return nil, err
		}
		t := s.findRsync(id)
		if t == nil {
			return nil, Errorf("rsync_task_update: Rsync task %d does not exist", id)
		}
		if err := checkKeys("rsync_task_update", a, rsyncKeys...); err != nil {
			return nil, err
		}
		d := map[string]any{}
		for k, v := range t.Data {
			d[k] = v
		}
		for k, v := range a {
			d[k] = v
		}
		delete(d, "validate_rpath")
		delete(d, "ssh_keyscan")
		if err := s.validateRsync("rsync_task_update", d); err != nil {
			return nil, err
		}
		t.Data = d
		return s.rsyncEntry(t), nil
	})
	Register("rsynctask.delete", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		_ = Arg(p, 0, &id)
		st := s.backupSt()
		for i, t := range st.Rsync {
			if t.ID == id {
				st.Rsync = append(st.Rsync[:i], st.Rsync[i+1:]...)
				return true, nil
			}
		}
		return nil, Errorf("rsync_task_delete: Rsync task %d does not exist", id)
	})
	Register("rsynctask.run", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		_ = Arg(p, 0, &id)
		t := s.findRsync(id)
		if t == nil {
			return nil, Errorf("Rsync task %d does not exist", id)
		}
		if j := s.jobByID(t.LastJob); j != nil && j.State == "RUNNING" {
			return nil, Errorf("This task is already running")
		}
		t.LastJob = s.StartJob("rsynctask.run", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			defer func() { t.Finished = time.Now().UTC() }()
			host, _ := t.Data["remotehost"].(string)
			if id, ok := t.Data["ssh_credentials"].(float64); ok {
				if c := s.findCred(int(id)); c != nil {
					host = c.host()
				}
			}
			if offline(host) {
				return nil, Errorf("rsync command with pid 4242 failed with exit code 10: rsync: failed to connect to %s: Connection refused (111)", host)
			}
			p, _ := t.Data["path"].(string)
			for _, ds := range s.Datasets {
				if "/mnt/"+ds.ID == p {
					ds.Used += (smallHash(host+p)%4000 + 800) << 20
				}
			}
			return nil, nil
		})
		return t.LastJob, nil
	})
}

// createCred validates and stores a keychain credential. Call with Mu held.
func (s *Server) createCred(name, typ string, attrs map[string]any) (*fakeCred, error) {
	st := s.backupSt()
	if strings.TrimSpace(name) == "" {
		return nil, Errorf("keychain_credential_create.name: Field required")
	}
	for _, c := range st.Creds {
		if c.Name == name {
			return nil, Errorf("keychain_credential_create.name: This name already exists")
		}
	}
	if attrs == nil {
		attrs = map[string]any{}
	}
	switch typ {
	case "SSH_KEY_PAIR":
		pk, _ := attrs["private_key"].(string)
		pub, _ := attrs["public_key"].(string)
		if pk == "" && pub == "" {
			return nil, Errorf("keychain_credential_create.attributes: At least one of the two keys must be provided on creation")
		}
	case "SSH_CREDENTIALS":
		if h, _ := attrs["host"].(string); h == "" {
			return nil, Errorf("keychain_credential_create.attributes.host: Field required")
		}
		keyID, _ := attrs["private_key"].(float64)
		if k := s.findCred(int(keyID)); k == nil || k.Type != "SSH_KEY_PAIR" {
			return nil, Errorf("keychain_credential_create.attributes.private_key: Key pair does not exist")
		}
		if h, _ := attrs["remote_host_key"].(string); h == "" {
			return nil, Errorf("keychain_credential_create.attributes.remote_host_key: Field required")
		}
		if _, ok := attrs["port"]; !ok {
			attrs["port"] = float64(22)
		}
		if _, ok := attrs["username"]; !ok {
			attrs["username"] = "root"
		}
		if _, ok := attrs["connect_timeout"]; !ok {
			attrs["connect_timeout"] = float64(10)
		}
	default:
		return nil, Errorf("keychain_credential_create.type: Input should be 'SSH_KEY_PAIR' or 'SSH_CREDENTIALS'")
	}
	c := &fakeCred{ID: s.NextID("keychain"), Name: name, Type: typ, Attrs: attrs}
	st.Creds = append(st.Creds, c)
	return c, nil
}
