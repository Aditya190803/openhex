package backup

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Aditya190803/openhex/internal/web"
)

// Backup plans are TrueNAS replication tasks:
//   buddy   PUSH over SSH to a friend's (or your own second) TrueNAS
//   local   PUSH on this box to another pool, such as a USB disk pool
//   restore PULL over SSH from a buddy into a new folder (run once)
//   import  PULL over SSH from another TrueNAS ("Bring over", run once)

const (
	importPrefix  = "OpenHex bring over: "
	restorePrefix = "OpenHex restore: "
	backupsFolder = "openhex-backups"
	copiesFolder  = "openhex-copies"
	// keyInDatabase tells TrueNAS to keep a replication passphrase in its own
	// database (what its web UI calls "Store Encryption key in Sending TrueNAS database").
	keyInDatabase = "$TrueNAS"
)

type sshCred struct {
	ID         int             `json:"id"`
	Name       string          `json:"name"`
	Type       string          `json:"type"`
	Attributes json.RawMessage `json:"attributes"`
}

type sshAttrs struct {
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Username   string `json:"username"`
	PrivateKey int    `json:"private_key"`
}

func (c sshCred) attrs() sshAttrs {
	var a sshAttrs
	_ = json.Unmarshal(c.Attributes, &a)
	if strings.Trim(a.Host, "*") == "" {
		a.Host = ""
	}
	return a
}

type replState struct {
	State        string          `json:"state"`
	Datetime     json.RawMessage `json:"datetime"`
	Error        string          `json:"error"`
	LastSnapshot string          `json:"last_snapshot"`
	Progress     json.RawMessage `json:"progress"`
}

type replication struct {
	ID              int        `json:"id"`
	Name            string     `json:"name"`
	Direction       string     `json:"direction"`
	Transport       string     `json:"transport"`
	SSHCredentials  *sshCred   `json:"ssh_credentials"`
	SourceDatasets  []string   `json:"source_datasets"`
	TargetDataset   string     `json:"target_dataset"`
	Encryption      bool       `json:"encryption"`
	Tasks           []SnapTask `json:"periodic_snapshot_tasks"`
	Auto            bool       `json:"auto"`
	Schedule        *Cron      `json:"schedule"`
	Enabled         bool       `json:"enabled"`
	RetentionPolicy string     `json:"retention_policy"`
	State           replState  `json:"state"`
	Job             *struct {
		ID       int64 `json:"id"`
		Progress struct {
			Percent     float64 `json:"percent"`
			Description string  `json:"description"`
		} `json:"progress"`
	} `json:"job"`
}

func (r replication) kind() string {
	switch {
	case r.Direction == "PULL" && strings.HasPrefix(r.Name, importPrefix):
		return "import"
	case r.Direction == "PULL":
		return "restore"
	case r.Transport == "LOCAL":
		return "local"
	}
	return "buddy"
}

func (r replication) boundToAny(ids []int) bool {
	for _, t := range r.Tasks {
		if containsInt(ids, t.ID) {
			return true
		}
	}
	return false
}

// lastGood is the last time a run finished well, as far as TrueNAS still knows.
func (r replication) lastGood() time.Time {
	if r.State.State == "FINISHED" {
		if t := tnTime(r.State.Datetime); !t.IsZero() {
			return t
		}
	}
	return SnapshotTime(r.State.LastSnapshot)
}

func loadReplications(c *web.Ctx) ([]replication, error) {
	var rows []replication
	if err := c.Call("replication.query", &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

type planView struct {
	ID         int         `json:"id"`
	Name       string      `json:"name"`
	Kind       string      `json:"kind"`
	Enabled    bool        `json:"enabled"`
	Folders    []string    `json:"folders"`
	Target     string      `json:"target"`
	Connection *connView   `json:"connection"`
	Encrypted  bool        `json:"encrypted"`
	When       string      `json:"when"`
	Health     Health      `json:"health"`
	State      string      `json:"state"`
	LastRun    *time.Time  `json:"last_run"`
	LastGood   *time.Time  `json:"last_good"`
	Error      string      `json:"error,omitempty"`
	Size       int64       `json:"size"`
	Job        int64       `json:"job,omitempty"`
	Percent    float64     `json:"percent,omitempty"`
	Undo       []string    `json:"undo"`
	Extra      interface{} `json:"-"`
}

type connView struct {
	ID       int      `json:"id"`
	Name     string   `json:"name"`
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Username string   `json:"username"`
	UsedBy   []string `json:"used_by"`
}

func whenText(r replication) string {
	if !r.Auto || r.Schedule == nil {
		if len(r.Tasks) > 0 && r.Auto {
			return "Right after each new undo point"
		}
		return "Only when you start it"
	}
	h := r.Schedule.Hour
	if len(h) == 1 {
		h = "0" + h
	}
	m := r.Schedule.Minute
	if len(m) == 1 {
		m = "0" + m
	}
	if r.Schedule.Dow == "*" && r.Schedule.Dom == "*" && !strings.ContainsAny(r.Schedule.Hour, "*,/-") {
		return fmt.Sprintf("Every night at %s:%s", h, m)
	}
	return "On a custom schedule"
}

func viewOf(r replication, used map[string]int64, now time.Time) planView {
	v := planView{ID: r.ID, Name: r.Name, Kind: r.kind(), Enabled: r.Enabled, Folders: r.SourceDatasets, Target: r.TargetDataset,
		Encrypted: r.Encryption, When: whenText(r), State: r.State.State, Error: r.State.Error, Undo: []string{}}
	if v.Folders == nil {
		v.Folders = []string{}
	}
	if r.SSHCredentials != nil {
		a := r.SSHCredentials.attrs()
		v.Connection = &connView{ID: r.SSHCredentials.ID, Name: r.SSHCredentials.Name, Host: a.Host, Port: a.Port, Username: a.Username}
	}
	if t := tnTime(r.State.Datetime); !t.IsZero() && r.State.State != "PENDING" {
		v.LastRun = &t
	}
	good := r.lastGood()
	v.LastGood = timePtr(good)
	v.Health = PlanHealth(now, v.Kind, r.Enabled, r.State.State, r.State.Error, good)
	if v.Kind == "buddy" || v.Kind == "local" {
		for _, f := range r.SourceDatasets {
			v.Size += used[f]
		}
	}
	for _, t := range r.Tasks {
		v.Undo = append(v.Undo, t.Describe())
	}
	if r.Job != nil && r.Job.ID > 0 && (v.State == "RUNNING" || v.State == "WAITING") {
		v.Job, v.Percent = r.Job.ID, r.Job.Progress.Percent
	}
	return v
}

func planViews(c *web.Ctx) ([]planView, error) {
	rows, err := loadReplications(c)
	if err != nil {
		return nil, err
	}
	ds, err := loadDatasets(c)
	if err != nil {
		return nil, err
	}
	used := map[string]int64{}
	for _, d := range ds {
		used[d.ID] = d.used()
	}
	now := time.Now()
	out := []planView{}
	for _, r := range rows {
		if r.kind() == "import" {
			continue
		}
		out = append(out, viewOf(r, used, now))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func listPlans(c *web.Ctx) (any, error) {
	plans, err := planViews(c)
	if err != nil {
		return nil, err
	}
	conns, err := connections(c)
	if err != nil {
		return nil, err
	}
	pools, err := poolNames(c)
	if err != nil {
		return nil, err
	}
	folders, err := folderViews(c)
	if err != nil {
		return nil, err
	}
	return map[string]any{"plans": plans, "connections": conns, "pools": pools, "folders": folders, "hostname": hostname(c)}, nil
}

func findPlan(c *web.Ctx) (*replication, error) {
	id, err := pathID(c)
	if err != nil {
		return nil, err
	}
	rows, err := loadReplications(c)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		if rows[i].ID == id {
			return &rows[i], nil
		}
	}
	return nil, web.Fail(http.StatusNotFound, "That backup plan no longer exists.")
}

// ---- create ----

type planIn struct {
	Kind          string   `json:"kind"`
	Name          string   `json:"name"`
	Folders       []string `json:"folders"`
	Connection    int      `json:"connection"`
	TargetPool    string   `json:"target_pool"`
	Passphrase    string   `json:"passphrase"`
	Hour          *int     `json:"hour"`
	RemoteDataset string   `json:"remote_dataset"`
	Pool          string   `json:"pool"`
	FolderName    string   `json:"folder_name"`
}

func createPlan(c *web.Ctx) (any, error) {
	var in planIn
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	switch in.Kind {
	case "buddy", "local":
		return createPush(c, in)
	case "restore":
		return createPull(c, in, false)
	}
	return nil, bad("Choose what kind of backup to set up.")
}

func connectionByID(c *web.Ctx, id int) (*sshCred, error) {
	if id <= 0 {
		return nil, bad("Pick the box to connect to, or pair with a new one first.")
	}
	var rows []sshCred
	if err := c.Call("keychaincredential.query", &rows, [][]any{{"id", "=", id}}); err != nil {
		return nil, err
	}
	if len(rows) == 0 || rows[0].Type != "SSH_CREDENTIALS" {
		return nil, web.Fail(http.StatusNotFound, "That connection no longer exists. Pair with the other box again.")
	}
	return &rows[0], nil
}

func validPassphrase(p string) string {
	if p == "" {
		return ""
	}
	if len(p) < 8 {
		return "The passphrase needs at least 8 characters."
	}
	if len(p) > 512 {
		return "The passphrase is too long."
	}
	return ""
}

func createPush(c *web.Ctx, in planIn) (any, error) {
	hour := 1
	if in.Hour != nil {
		hour = *in.Hour
	}
	if hour < 0 || hour > 23 {
		return nil, bad("Pick an hour between 0 and 23.")
	}
	if len(in.Folders) == 0 {
		return nil, bad("Pick at least one shared folder to back up.")
	}
	if msg := validPassphrase(in.Passphrase); msg != "" {
		return nil, bad(msg)
	}
	ds, err := loadDatasets(c)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	srcPools := map[string]bool{}
	encryptedSources := true
	for _, f := range in.Folders {
		d := findDataset(ds, f)
		if d == nil {
			return nil, bad(fmt.Sprintf("There is no shared folder called %q.", f))
		}
		if !strings.Contains(f, "/") {
			return nil, bad("Pick shared folders rather than a whole pool, so app data and system files stay out of the backup.")
		}
		if seen[f] {
			return nil, bad(fmt.Sprintf("%s is listed twice.", f))
		}
		seen[f] = true
		srcPools[d.Pool] = true
		if !d.Encrypted {
			encryptedSources = false
		}
	}
	for f := range seen {
		for g := range seen {
			if f != g && strings.HasPrefix(f, g+"/") {
				return nil, bad(fmt.Sprintf("%s is inside %s, which already includes it. Pick only %s.", f, g, g))
			}
		}
	}
	folders := sortStrings(append([]string{}, in.Folders...))
	pool := strings.TrimSpace(in.TargetPool)
	if pool == "" || strings.ContainsAny(pool, "/@ ") {
		return nil, bad("Pick the pool to keep the backup on.")
	}
	host := hostname(c)
	payload := map[string]any{
		"direction": "PUSH", "source_datasets": folders, "recursive": true, "exclude": []string{},
		"properties": true, "replicate": false, "auto": true, "retention_policy": "SOURCE",
		"readonly": "SET", "allow_from_scratch": false, "enabled": true, "hold_pending_snapshots": true,
		"schedule": map[string]any{"minute": "00", "hour": fmt.Sprint(hour), "dom": "*", "month": "*", "dow": "*", "begin": "00:00", "end": "23:59"},
	}
	var base string
	if in.Kind == "buddy" {
		cred, err := connectionByID(c, in.Connection)
		if err != nil {
			return nil, err
		}
		a := cred.attrs()
		payload["transport"], payload["ssh_credentials"] = "SSH", cred.ID
		payload["sudo"] = a.Username != "" && a.Username != "root"
		payload["compression"] = "LZ4"
		base = pool + "/" + backupsFolder + "/" + host
		// Make the parents on the other box. It is fine if they already exist.
		for _, p := range []string{pool + "/" + backupsFolder, base} {
			_ = c.Call("replication.create_dataset", nil, p, "SSH", cred.ID)
		}
		if in.Name == "" {
			in.Name = "Buddy backup to " + cred.Name
		}
	} else {
		pools, err := poolNames(c)
		if err != nil {
			return nil, err
		}
		found := false
		for _, p := range pools {
			found = found || p == pool
		}
		if !found {
			return nil, bad(fmt.Sprintf("There is no pool called %q on this NAS.", pool))
		}
		if srcPools[pool] {
			return nil, bad("Keep the copy on a different pool than the folders, so it survives if their pool fails.")
		}
		payload["transport"] = "LOCAL"
		base = pool + "/" + copiesFolder
		if findDataset(ds, base) == nil {
			if err := c.Call("pool.dataset.create", nil, map[string]any{"name": base, "share_type": "GENERIC"}); err != nil {
				return nil, err
			}
		}
		if in.Name == "" {
			in.Name = "Copy to " + pool
		}
	}
	if len(folders) == 1 {
		payload["target_dataset"] = base + "/" + path.Base(folders[0])
	} else {
		payload["target_dataset"] = base
	}
	if in.Passphrase != "" && !encryptedSources {
		payload["encryption"] = true
		payload["encryption_inherit"] = false
		payload["encryption_key"] = in.Passphrase
		payload["encryption_key_format"] = "PASSPHRASE"
		payload["encryption_key_location"] = keyInDatabase
	}
	// Bind the folders' undo-point schedules; give unprotected folders the light preset.
	tasks, err := loadTasks(c)
	if err != nil {
		return nil, err
	}
	ids := []int{}
	var added []string
	for _, f := range folders {
		covered := false
		for _, t := range tasks {
			if t.Enabled && t.Covers(f) {
				covered = true
				if !containsInt(ids, t.ID) {
					ids = append(ids, t.ID)
				}
			}
		}
		if covered {
			continue
		}
		specs, _ := PresetTasks("light", f)
		for _, s := range specs {
			var t SnapTask
			if err := c.Call("pool.snapshottask.create", &t, s); err != nil {
				return nil, err
			}
			ids = append(ids, t.ID)
		}
		added = append(added, f)
	}
	payload["periodic_snapshot_tasks"] = ids
	name, err := uniquePlanName(c, strings.TrimSpace(in.Name))
	if err != nil {
		return nil, err
	}
	payload["name"] = name
	var created replication
	if err := c.Call("replication.create", &created, payload); err != nil {
		return nil, err
	}
	return map[string]any{"plan": viewOf(created, nil, time.Now()), "protected_now": orEmpty(added)}, nil
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func uniquePlanName(c *web.Ctx, name string) (string, error) {
	if name == "" {
		name = "Backup"
	}
	if len(name) > 120 {
		name = name[:120]
	}
	rows, err := loadReplications(c)
	if err != nil {
		return "", err
	}
	return UniqueName(name, func(n string) bool {
		for _, r := range rows {
			if r.Name == n {
				return true
			}
		}
		return false
	}), nil
}

// createPull copies one dataset from another TrueNAS into a new folder here,
// then starts the copy. Used by "restore from buddy" and "Bring over".
func createPull(c *web.Ctx, in planIn, isImport bool) (any, error) {
	cred, err := connectionByID(c, in.Connection)
	if err != nil {
		return nil, err
	}
	remote := strings.TrimSpace(in.RemoteDataset)
	if remote == "" {
		return nil, bad("Pick what to copy from the other box.")
	}
	var list []string
	if err := c.Call("replication.list_datasets", &list, "SSH", cred.ID); err != nil {
		return nil, err
	}
	ok := false
	for _, d := range list {
		ok = ok || d == remote
	}
	if !ok {
		return nil, bad(fmt.Sprintf("The other box has no folder called %q.", remote))
	}
	target, err := newFolderTarget(c, in.Pool, in.FolderName)
	if err != nil {
		return nil, err
	}
	a := cred.attrs()
	prefix := restorePrefix
	if isImport {
		prefix = importPrefix
	}
	name, err := uniquePlanName(c, prefix+remote)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{
		"name": name, "direction": "PULL", "transport": "SSH", "ssh_credentials": cred.ID,
		"sudo": a.Username != "" && a.Username != "root", "source_datasets": []string{remote}, "target_dataset": target,
		"recursive": true, "properties": true, "properties_exclude": []string{"readonly", "mountpoint"},
		"replicate": false, "name_regex": ".*", "auto": false, "retention_policy": "NONE", "readonly": "IGNORE",
		"allow_from_scratch": false, "enabled": true, "compression": "LZ4",
	}
	var created replication
	if err := c.Call("replication.create", &created, payload); err != nil {
		return nil, err
	}
	job, err := c.StartJob("replication.run", created.ID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"plan": viewOf(created, nil, time.Now()), "job": job.ID, "folder": target}, nil
}

// newFolderTarget checks the pool and a new folder name and returns pool/name.
func newFolderTarget(c *web.Ctx, pool, folder string) (string, error) {
	pool, folder = strings.TrimSpace(pool), strings.TrimSpace(folder)
	pools, err := poolNames(c)
	if err != nil {
		return "", err
	}
	found := false
	for _, p := range pools {
		found = found || p == pool
	}
	if !found {
		return "", bad("Pick the pool to put the files on.")
	}
	if msg := FolderNameOK(folder); msg != "" {
		return "", bad(msg)
	}
	ds, err := loadDatasets(c)
	if err != nil {
		return "", err
	}
	target := pool + "/" + folder
	if findDataset(ds, target) != nil {
		return "", web.Fail(http.StatusConflict, fmt.Sprintf("There is already a folder called %q. Pick a new name so nothing gets overwritten.", folder))
	}
	return target, nil
}

// ---- update, delete, run ----

func updatePlan(c *web.Ctx) (any, error) {
	var in struct {
		Enabled *bool   `json:"enabled"`
		Name    *string `json:"name"`
		Hour    *int    `json:"hour"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	p, err := findPlan(c)
	if err != nil {
		return nil, err
	}
	upd := map[string]any{}
	if in.Enabled != nil {
		upd["enabled"] = *in.Enabled
		if *in.Enabled {
			for _, t := range p.Tasks {
				if !t.Enabled {
					if err := c.Call("pool.snapshottask.update", nil, t.ID, map[string]any{"enabled": true}); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" {
			return nil, bad("Give the plan a name.")
		}
		upd["name"] = n
	}
	if in.Hour != nil {
		if p.Schedule == nil || !p.Auto {
			return nil, bad("This plan does not run on a schedule.")
		}
		if *in.Hour < 0 || *in.Hour > 23 {
			return nil, bad("Pick an hour between 0 and 23.")
		}
		s := *p.Schedule
		s.Hour = fmt.Sprint(*in.Hour)
		upd["schedule"] = map[string]any{"minute": s.Minute, "hour": s.Hour, "dom": s.Dom, "month": s.Month, "dow": s.Dow, "begin": orDefault(s.Begin, "00:00"), "end": orDefault(s.End, "23:59")}
	}
	if len(upd) == 0 {
		return nil, bad("Nothing to change.")
	}
	var out replication
	if err := c.Call("replication.update", &out, p.ID, upd); err != nil {
		return nil, err
	}
	return viewOf(out, nil, time.Now()), nil
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func deletePlan(c *web.Ctx) (any, error) {
	p, err := findPlan(c)
	if err != nil {
		return nil, err
	}
	if p.State.State == "RUNNING" {
		return nil, web.Fail(http.StatusConflict, "This plan is copying right now. Wait for it to finish, then delete it.")
	}
	if err := c.Call("replication.delete", nil, p.ID); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": p.ID}, nil
}

func runPlan(c *web.Ctx) (any, error) {
	p, err := findPlan(c)
	if err != nil {
		return nil, err
	}
	if p.State.State == "RUNNING" {
		return nil, web.Fail(http.StatusConflict, "This plan is already copying.")
	}
	if !p.Enabled {
		return nil, web.Fail(http.StatusConflict, "Resume the plan first, then run it.")
	}
	return c.StartJob("replication.run", p.ID)
}

// ---- connections ----

func connections(c *web.Ctx) ([]connView, error) {
	var rows []sshCred
	if err := c.Call("keychaincredential.query", &rows, [][]any{{"type", "=", "SSH_CREDENTIALS"}}); err != nil {
		return nil, err
	}
	plans, err := loadReplications(c)
	if err != nil {
		return nil, err
	}
	out := []connView{}
	for _, r := range rows {
		a := r.attrs()
		v := connView{ID: r.ID, Name: r.Name, Host: a.Host, Port: a.Port, Username: a.Username, UsedBy: []string{}}
		for _, p := range plans {
			if p.SSHCredentials != nil && p.SSHCredentials.ID == r.ID {
				v.UsedBy = append(v.UsedBy, p.Name)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func listConnections(c *web.Ctx) (any, error) { return connections(c) }

func uniqueCredName(c *web.Ctx, name string) (string, error) {
	var rows []sshCred
	if err := c.Call("keychaincredential.query", &rows); err != nil {
		return "", err
	}
	return UniqueName(name, func(n string) bool {
		for _, r := range rows {
			if r.Name == n {
				return true
			}
		}
		return false
	}), nil
}

// newKeyPairCred makes an SSH key pair and stores it in TrueNAS's keychain.
func newKeyPairCred(c *web.Ctx, name string) (int, string, error) {
	var kp struct {
		PrivateKey string `json:"private_key"`
		PublicKey  string `json:"public_key"`
	}
	if err := c.Call("keychaincredential.generate_ssh_key_pair", &kp); err != nil {
		return 0, "", err
	}
	name, err := uniqueCredName(c, name)
	if err != nil {
		return 0, "", err
	}
	var cred sshCred
	if err := c.Call("keychaincredential.create", &cred, map[string]any{"name": name, "type": "SSH_KEY_PAIR",
		"attributes": map[string]any{"private_key": kp.PrivateKey, "public_key": kp.PublicKey}}); err != nil {
		return 0, "", err
	}
	return cred.ID, kp.PublicKey, nil
}

var hostRE = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$|^\[?[0-9a-fA-F:]+\]?$`)

// NormalizeURL turns "192.168.1.20" or "nas2.local" into "https://192.168.1.20".
func NormalizeURL(raw string) (string, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", fmt.Errorf("Enter the address of the other box, such as 192.168.1.20.")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || !hostRE.MatchString(u.Hostname()) {
		return "", "", fmt.Errorf("That address does not look right. Use something like 192.168.1.20 or nas2.local.")
	}
	return u.Scheme + "://" + u.Host, u.Hostname(), nil
}

func pairConnection(c *web.Ctx) (any, error) {
	var in struct {
		Name          string `json:"name"`
		URL           string `json:"url"`
		AdminUsername string `json:"admin_username"`
		Password      string `json:"password"`
		OTP           string `json:"otp"`
		Token         string `json:"token"`
		SSHUsername   string `json:"ssh_username"`
		VerifySSL     *bool  `json:"verify_ssl"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	u, host, err := NormalizeURL(in.URL)
	if err != nil {
		return nil, bad(err.Error())
	}
	admin := strings.TrimSpace(in.AdminUsername)
	if in.Token == "" && (admin == "" || in.Password == "") {
		return nil, bad("Enter the other box's admin username and password. OpenHex uses them once to pair and never keeps them.")
	}
	if admin == "" {
		admin = "truenas_admin"
	}
	sshUser := strings.TrimSpace(in.SSHUsername)
	if sshUser == "" {
		sshUser = admin
	}
	verify := true
	if in.VerifySSL != nil {
		verify = *in.VerifySSL
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = host
	}
	keyID, _, err := newKeyPairCred(c, name+" key")
	if err != nil {
		return nil, err
	}
	credName, err := uniqueCredName(c, name)
	if err != nil {
		return nil, err
	}
	args := map[string]any{"name": credName, "url": u, "verify_ssl": verify, "admin_username": admin,
		"username": sshUser, "private_key": keyID, "connect_timeout": 10, "sudo": sshUser != "root"}
	if in.Token != "" {
		args["token"] = strings.TrimSpace(in.Token)
	} else {
		args["password"] = in.Password
		if otp := strings.TrimSpace(in.OTP); otp != "" {
			args["otp_token"] = otp
		}
	}
	var cred sshCred
	err = c.Call("keychaincredential.remote_ssh_semiautomatic_setup", &cred, args)
	// The password is not needed again; drop our copies.
	in.Password, in.Token, in.OTP = "", "", ""
	args["password"], args["token"] = nil, nil
	if err != nil {
		_ = c.Call("keychaincredential.delete", nil, keyID)
		return nil, bad(pairingError(web.Friendly(err.Error()), u))
	}
	a := cred.attrs()
	return connView{ID: cred.ID, Name: cred.Name, Host: a.Host, Port: a.Port, Username: a.Username, UsedBy: []string{}}, nil
}

func pairingError(msg, u string) string {
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "certificate") || strings.Contains(low, "ssl"):
		return "The other box's security certificate could not be checked (TrueNAS uses its own certificate by default). If this is your home network, turn off \"Check the other box's certificate\" and try again."
	case strings.Contains(low, "unable to connect") || strings.Contains(low, "connection refused") || strings.Contains(low, "timed out"):
		return "Your NAS could not reach " + u + ". Check the address and that the other box is on."
	case strings.Contains(low, "otp") || strings.Contains(low, "two-factor") || strings.Contains(low, "2fa"):
		return "The other box asks for a two-step code. Enter the current code from the authenticator app and try again."
	case strings.Contains(low, "invalid") || strings.Contains(low, "password") || strings.Contains(low, "credential") || strings.Contains(low, "token"):
		return "The other box did not accept that username and password."
	case strings.Contains(low, "home directory"):
		return "The user on the other box needs a home folder TrueNAS can write to. Set one for that user on the other box and try again."
	}
	return "Pairing did not work: " + msg
}

func newKeyPair(c *web.Ctx) (any, error) {
	var in struct {
		Name string `json:"name"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "OpenHex key"
	}
	id, pub, err := newKeyPairCred(c, name)
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "public_key": pub}, nil
}

func manualConnection(c *web.Ctx) (any, error) {
	var in struct {
		Name      string `json:"name"`
		KeyPairID int    `json:"keypair_id"`
		Host      string `json:"host"`
		Port      int    `json:"port"`
		Username  string `json:"username"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	host := strings.TrimSpace(in.Host)
	if host == "" || !hostRE.MatchString(host) {
		return nil, bad("Enter the other box's address, such as 192.168.1.20.")
	}
	if in.Port == 0 {
		in.Port = 22
	}
	if in.Port < 1 || in.Port > 65535 {
		return nil, bad("The port must be between 1 and 65535.")
	}
	user := strings.TrimSpace(in.Username)
	if !userRE.MatchString(user) {
		return nil, bad("Enter the username to sign in with on the other box.")
	}
	var kp []sshCred
	if err := c.Call("keychaincredential.query", &kp, [][]any{{"id", "=", in.KeyPairID}}); err != nil {
		return nil, err
	}
	if in.KeyPairID <= 0 || len(kp) == 0 || kp[0].Type != "SSH_KEY_PAIR" {
		return nil, bad("Make a key first, and add it on the other box.")
	}
	var hostKey string
	if err := c.Call("keychaincredential.remote_ssh_host_key_scan", &hostKey, map[string]any{"host": host, "port": in.Port, "connect_timeout": 10}); err != nil {
		return nil, bad("Your NAS could not reach " + host + " over SSH. Check the address, and that SSH is turned on there.")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = host
	}
	name, err := uniqueCredName(c, name)
	if err != nil {
		return nil, err
	}
	var cred sshCred
	if err := c.Call("keychaincredential.create", &cred, map[string]any{"name": name, "type": "SSH_CREDENTIALS",
		"attributes": map[string]any{"host": host, "port": in.Port, "username": user, "private_key": in.KeyPairID,
			"remote_host_key": hostKey, "connect_timeout": 10}}); err != nil {
		return nil, err
	}
	a := cred.attrs()
	return connView{ID: cred.ID, Name: cred.Name, Host: a.Host, Port: a.Port, Username: a.Username, UsedBy: []string{}}, nil
}

var userRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,31}$`)

func deleteConnection(c *web.Ctx) (any, error) {
	id, err := pathID(c)
	if err != nil {
		return nil, err
	}
	cred, err := connectionByID(c, id)
	if err != nil {
		return nil, err
	}
	conns, err := connections(c)
	if err != nil {
		return nil, err
	}
	for _, v := range conns {
		if v.ID == id && len(v.UsedBy) > 0 {
			return nil, web.Fail(http.StatusConflict, fmt.Sprintf("The plan %q uses this connection. Delete the plan first.", v.UsedBy[0]))
		}
	}
	var tasks []rsyncTask
	if c.Call("rsynctask.query", &tasks) == nil {
		for _, t := range tasks {
			if t.SSHCredentials != nil && t.SSHCredentials.ID == id {
				return nil, web.Fail(http.StatusConflict, "A Bring over copy uses this connection. Delete it first.")
			}
		}
	}
	if err := c.Call("keychaincredential.delete", nil, id); err != nil {
		return nil, err
	}
	// Remove the key pair too when nothing else uses it.
	if key := cred.attrs().PrivateKey; key > 0 {
		var all []sshCred
		if c.Call("keychaincredential.query", &all, [][]any{{"type", "=", "SSH_CREDENTIALS"}}) == nil {
			used := false
			for _, o := range all {
				used = used || o.attrs().PrivateKey == key
			}
			if !used {
				_ = c.Call("keychaincredential.delete", nil, key)
			}
		}
	}
	return map[string]any{"deleted": id}, nil
}

func remoteDatasets(c *web.Ctx) (any, error) {
	id, err := pathID(c)
	if err != nil {
		return nil, err
	}
	cred, err := connectionByID(c, id)
	if err != nil {
		return nil, err
	}
	var list []string
	if err := c.Call("replication.list_datasets", &list, "SSH", cred.ID); err != nil {
		return nil, bad("Could not look at the other box: " + web.Friendly(err.Error()) + " Check that it is on and that SSH is turned on there.")
	}
	pools := []string{}
	backups := []string{}
	folders := []string{}
	host := hostname(c)
	for _, d := range list {
		parts := strings.Split(d, "/")
		if len(parts) == 1 {
			pools = append(pools, d)
			continue
		}
		if hiddenDataset(d) {
			continue
		}
		// pool/openhex-backups/<nas>/<folder>
		if len(parts) >= 4 && parts[1] == backupsFolder {
			backups = append(backups, d)
			continue
		}
		if parts[1] != backupsFolder {
			folders = append(folders, d)
		}
	}
	return map[string]any{"pools": sortStrings(pools), "backups": sortStrings(backups), "folders": sortStrings(folders),
		"hostname": host, "all": sortStrings(list)}, nil
}
