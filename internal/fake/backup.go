package fake

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Backup methods of the stand-in TrueNAS, part 1: snapshots (undo points)
// and periodic snapshot tasks. Replication, keychain and rsync live in
// backup_repl.go. State is kept in s.Ext["backup.state"].
//
// Snapshot tasks "run" lazily: whenever snapshots or tasks are queried, each
// enabled task takes the snapshots it would have taken since the last look
// (one per look) and drops the ones past their lifetime. A new task backfills
// a few snapshots so the demo shows a realistic history straight away.

type fakeSnapTask struct {
	ID            int
	Dataset       string
	Recursive     bool
	Exclude       []string
	LifetimeValue int
	LifetimeUnit  string
	NamingSchema  string
	AllowEmpty    bool
	Enabled       bool
	Schedule      map[string]string
	LastRun       time.Time
}

type fakeSnap struct {
	Dataset    string
	Name       string
	Created    time.Time
	Used       int64
	Referenced int64
	TaskID     int
	TXG        int
	Held       bool
}

func (sn *fakeSnap) id() string { return sn.Dataset + "@" + sn.Name }

type backupState struct {
	Tasks   []*fakeSnapTask
	Snaps   []*fakeSnap
	Origins map[string]string // clone dataset -> snapshot id
	Creds   []*fakeCred
	Repls   []*fakeRepl
	Rsync   []*fakeRsync
	Remote  map[string][]string // remote host -> dataset names on it
}

// backupSt returns the backup feature's fake state. Call with Mu held.
func (s *Server) backupSt() *backupState {
	if st, ok := s.Ext["backup.state"].(*backupState); ok {
		return st
	}
	st := &backupState{Origins: map[string]string{}, Remote: map[string][]string{}}
	s.Ext["backup.state"] = st
	return st
}

// errMissing mimics TrueNAS's reply for a method a version does not have.
func errMissing(name string) error { return Errorf("Method does not exist: %s", name) }

// legacySnapshotsHidden lets tests act like a TrueNAS without pool.snapshot.*.
func (s *Server) legacySnapshotsHidden() bool {
	h, _ := s.Ext["backup.hide_pool_snapshot"].(bool)
	return h
}

func checkKeys(prefix string, a map[string]any, allowed ...string) error {
	for k := range a {
		if !contains(allowed, k) {
			return Errorf("%s.%s: Extra inputs are not permitted", prefix, k)
		}
	}
	return nil
}

func smallHash(s string) int64 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return int64(h.Sum32())
}

// ---- naming ----

var strftimeRE = regexp.MustCompile(`%[YmdHMS]`)

func strftime(schema string, t time.Time) string {
	return strftimeRE.ReplaceAllStringFunc(schema, func(m string) string {
		switch m {
		case "%Y":
			return fmt.Sprintf("%04d", t.Year())
		case "%m":
			return fmt.Sprintf("%02d", int(t.Month()))
		case "%d":
			return fmt.Sprintf("%02d", t.Day())
		case "%H":
			return fmt.Sprintf("%02d", t.Hour())
		case "%M":
			return fmt.Sprintf("%02d", t.Minute())
		}
		return fmt.Sprintf("%02d", t.Second())
	})
}

func lifetime(v int, unit string) time.Duration {
	d := map[string]time.Duration{"HOUR": time.Hour, "DAY": 24 * time.Hour, "WEEK": 7 * 24 * time.Hour,
		"MONTH": 30 * 24 * time.Hour, "YEAR": 365 * 24 * time.Hour}[unit]
	return time.Duration(v) * d
}

// interval guesses how often a cron schedule fires.
func interval(c map[string]string) time.Duration {
	m, h := c["minute"], c["hour"]
	switch {
	case strings.HasPrefix(m, "*/"):
		var n int
		fmt.Sscanf(m[2:], "%d", &n)
		if n > 0 {
			return time.Duration(n) * time.Minute
		}
		return time.Minute
	case m == "*":
		return time.Minute
	case h == "*":
		return time.Hour
	case strings.HasPrefix(h, "*/"):
		var n int
		fmt.Sscanf(h[2:], "%d", &n)
		if n > 0 {
			return time.Duration(n) * time.Hour
		}
	case c["dow"] != "*" && c["dow"] != "":
		return 7 * 24 * time.Hour
	case c["dom"] != "*" && c["dom"] != "":
		return 30 * 24 * time.Hour
	}
	return 24 * time.Hour
}

// ---- snapshot taking ----

func (s *Server) datasetsUnder(root string, recursive bool, exclude []string) []*Dataset {
	out := []*Dataset{}
	for _, d := range s.Datasets {
		if d.ID != root && !(recursive && strings.HasPrefix(d.ID, root+"/")) {
			continue
		}
		skip := false
		for _, ex := range exclude {
			skip = skip || d.ID == ex || strings.HasPrefix(d.ID, ex+"/")
		}
		if !skip {
			out = append(out, d)
		}
	}
	return out
}

func (s *Server) findSnap(id string) *fakeSnap {
	for _, sn := range s.backupSt().Snaps {
		if sn.id() == id {
			return sn
		}
	}
	return nil
}

func (s *Server) addSnap(d *Dataset, name string, at time.Time, taskID int) *fakeSnap {
	if s.findSnap(d.ID+"@"+name) != nil {
		return nil
	}
	used := (smallHash(d.ID+name)%40 + 1) << 20
	if d.Used < 4<<20 {
		used = 64 << 10
	}
	sn := &fakeSnap{Dataset: d.ID, Name: name, Created: at.UTC(), Used: used, Referenced: d.Used, TaskID: taskID, TXG: s.NextID("txg") + 1000}
	st := s.backupSt()
	st.Snaps = append(st.Snaps, sn)
	return sn
}

func (s *Server) runSnapTask(t *fakeSnapTask, at time.Time) {
	name := strftime(t.NamingSchema, at.UTC())
	for _, d := range s.datasetsUnder(t.Dataset, t.Recursive, t.Exclude) {
		s.addSnap(d, name, at, t.ID)
	}
	t.LastRun = at
}

func (s *Server) hasClones(id string) bool {
	for _, o := range s.backupSt().Origins {
		if o == id {
			return true
		}
	}
	return false
}

// backupTick takes due snapshots and expires old ones. Call with Mu held.
func (s *Server) backupTick() {
	st := s.backupSt()
	now := time.Now().UTC()
	for _, t := range st.Tasks {
		if !t.Enabled {
			continue
		}
		iv := interval(t.Schedule)
		if now.Sub(t.LastRun) >= iv {
			s.runSnapTask(t, now.Truncate(iv))
		}
	}
	keep := st.Snaps[:0]
	for _, sn := range st.Snaps {
		if s.FindDataset(sn.Dataset) == nil {
			continue
		}
		var task *fakeSnapTask
		for _, t := range st.Tasks {
			if t.ID == sn.TaskID {
				task = t
			}
		}
		if task != nil && !sn.Held && !s.hasClones(sn.id()) && now.Sub(sn.Created) > lifetime(task.LifetimeValue, task.LifetimeUnit) {
			continue
		}
		keep = append(keep, sn)
	}
	st.Snaps = keep
	for ds := range st.Origins {
		if s.FindDataset(ds) == nil {
			delete(st.Origins, ds)
		}
	}
}

// ---- entries ----

func propLegacy(value string, raw string, parsed any) map[string]any {
	return map[string]any{"value": value, "rawvalue": raw, "parsed": parsed, "source": "NONE"}
}

func (s *Server) snapEntryLegacy(sn *fakeSnap, holds bool) map[string]any {
	e := map[string]any{
		"id": sn.id(), "name": sn.id(), "pool": strings.SplitN(sn.Dataset, "/", 2)[0], "type": "SNAPSHOT",
		"snapshot_name": sn.Name, "dataset": sn.Dataset, "createtxg": fmt.Sprint(sn.TXG),
		"properties": map[string]any{
			"used":       propLegacy(humanBytes(sn.Used), fmt.Sprint(sn.Used), sn.Used),
			"referenced": propLegacy(humanBytes(sn.Referenced), fmt.Sprint(sn.Referenced), sn.Referenced),
			"creation": propLegacy(sn.Created.Format("Mon Jan 2 15:04 2006"), fmt.Sprint(sn.Created.Unix()),
				map[string]any{"$date": sn.Created.UnixMilli()}),
		},
	}
	if holds {
		if sn.Held {
			e["holds"] = map[string]any{"truenas": 1}
		} else {
			e["holds"] = map[string]any{}
		}
	}
	return e
}

func propNew(raw string, value any) map[string]any {
	return map[string]any{"raw": raw, "source": nil, "value": value}
}

func (s *Server) snapEntryNew(sn *fakeSnap, holds bool) map[string]any {
	var h any
	if holds {
		h = []string{}
		if sn.Held {
			h = []string{"truenas"}
		}
	}
	return map[string]any{
		"createtxg": sn.TXG, "guid": smallHash(sn.id()), "name": sn.id(), "pool": strings.SplitN(sn.Dataset, "/", 2)[0],
		"dataset": sn.Dataset, "snapshot_name": sn.Name, "type": "SNAPSHOT", "holds": h, "user_properties": nil,
		"properties": map[string]any{
			"used":       propNew(fmt.Sprint(sn.Used), sn.Used),
			"referenced": propNew(fmt.Sprint(sn.Referenced), sn.Referenced),
			"creation":   propNew(fmt.Sprint(sn.Created.Unix()), sn.Created.Unix()),
		},
	}
}

func (s *Server) taskEntry(t *fakeSnapTask) map[string]any {
	state := map[string]any{"state": "PENDING"}
	if !t.LastRun.IsZero() {
		state = map[string]any{"state": "FINISHED", "datetime": map[string]any{"$date": t.LastRun.UnixMilli()},
			"last_snapshot": t.Dataset + "@" + strftime(t.NamingSchema, t.LastRun)}
	}
	return map[string]any{
		"id": t.ID, "dataset": t.Dataset, "recursive": t.Recursive, "exclude": t.Exclude,
		"lifetime_value": t.LifetimeValue, "lifetime_unit": t.LifetimeUnit, "enabled": t.Enabled,
		"naming_schema": t.NamingSchema, "allow_empty": t.AllowEmpty, "schedule": t.Schedule,
		"vmware_sync": false, "state": state,
	}
}

func (s *Server) findSnapTask(id int) *fakeSnapTask {
	for _, t := range s.backupSt().Tasks {
		if t.ID == id {
			return t
		}
	}
	return nil
}

var taskKeys = []string{"dataset", "recursive", "lifetime_value", "lifetime_unit", "enabled", "exclude", "naming_schema",
	"allow_empty", "schedule", "fixate_removal_date"}

func applySnapTask(prefix string, s *Server, t *fakeSnapTask, a map[string]any) error {
	if err := checkKeys(prefix, a, taskKeys...); err != nil {
		return err
	}
	if v, ok := a["dataset"].(string); ok {
		t.Dataset = v
	}
	if v, ok := a["recursive"].(bool); ok {
		t.Recursive = v
	}
	if v, ok := a["lifetime_value"].(float64); ok {
		t.LifetimeValue = int(v)
	}
	if v, ok := a["lifetime_unit"].(string); ok {
		t.LifetimeUnit = v
	}
	if v, ok := a["enabled"].(bool); ok {
		t.Enabled = v
	}
	if v, ok := a["allow_empty"].(bool); ok {
		t.AllowEmpty = v
	}
	if v, ok := a["naming_schema"].(string); ok {
		t.NamingSchema = v
	}
	if v, ok := a["exclude"].([]any); ok {
		t.Exclude = []string{}
		for _, x := range v {
			t.Exclude = append(t.Exclude, fmt.Sprint(x))
		}
	}
	if v, ok := a["schedule"].(map[string]any); ok {
		for k, x := range v {
			if !contains([]string{"minute", "hour", "dom", "month", "dow", "begin", "end"}, k) {
				return Errorf("%s.schedule.%s: Extra inputs are not permitted", prefix, k)
			}
			t.Schedule[k] = fmt.Sprint(x)
		}
	}
	if s.FindDataset(t.Dataset) == nil {
		return Errorf("%s.dataset: Dataset not found", prefix)
	}
	if t.LifetimeValue < 1 {
		return Errorf("%s.lifetime_value: Input should be greater than or equal to 1", prefix)
	}
	if !contains([]string{"HOUR", "DAY", "WEEK", "MONTH", "YEAR"}, t.LifetimeUnit) {
		return Errorf("%s.lifetime_unit: Input should be 'HOUR', 'DAY', 'WEEK', 'MONTH' or 'YEAR'", prefix)
	}
	for _, need := range []string{"%Y", "%m", "%d", "%H", "%M"} {
		if !strings.Contains(t.NamingSchema, need) {
			return Errorf("%s.naming_schema: %s must be present in naming schema", prefix, need)
		}
	}
	if !t.Recursive && len(t.Exclude) > 0 {
		return Errorf("%s.exclude: Excluding datasets is not necessary for non-recursive periodic snapshot tasks", prefix)
	}
	for _, ex := range t.Exclude {
		if !strings.HasPrefix(ex, t.Dataset+"/") {
			return Errorf("%s.exclude: Excluded dataset should be a child or other descendant of the selected dataset", prefix)
		}
	}
	return nil
}

func (s *Server) snapRows(filters []any, opts map[string]any, legacy bool) (any, error) {
	s.backupTick()
	holds := false
	if ex, ok := opts["extra"].(map[string]any); ok {
		holds, _ = ex["holds"].(bool)
	}
	rows := []map[string]any{}
	for _, sn := range s.backupSt().Snaps {
		if legacy {
			rows = append(rows, s.snapEntryLegacy(sn, holds))
		} else {
			rows = append(rows, s.snapEntryNew(sn, holds))
		}
	}
	return Query(rows, filters, opts)
}

func (s *Server) createSnapshot(prefix, dataset, name string, recursive bool) (*fakeSnap, error) {
	d := s.FindDataset(dataset)
	if d == nil {
		return nil, Errorf("%s.dataset: Dataset %s does not exist", prefix, dataset)
	}
	if name == "" || strings.ContainsAny(name, "@/ ") {
		return nil, Errorf("%s.name: Invalid snapshot name", prefix)
	}
	if s.findSnap(dataset+"@"+name) != nil {
		return nil, Errorf("%s.name: Snapshot %s@%s already exists", prefix, dataset, name)
	}
	now := time.Now().UTC()
	var first *fakeSnap
	for _, c := range s.datasetsUnder(dataset, recursive, nil) {
		sn := s.addSnap(c, name, now, 0)
		if c.ID == dataset {
			first = sn
		}
	}
	return first, nil
}

func (s *Server) deleteSnapshot(id string) error {
	sn := s.findSnap(id)
	if sn == nil {
		return Errorf("[ENOENT] Snapshot %s not found", id)
	}
	if sn.Held {
		return Errorf("[EBUSY] cannot destroy snapshot %s: dataset is busy", id)
	}
	if s.hasClones(id) {
		return Errorf("[EBUSY] cannot destroy '%s': snapshot has dependent clones", id)
	}
	st := s.backupSt()
	for i, x := range st.Snaps {
		if x == sn {
			st.Snaps = append(st.Snaps[:i], st.Snaps[i+1:]...)
			break
		}
	}
	return nil
}

func (s *Server) cloneSnapshot(prefix, id, dst string) error {
	sn := s.findSnap(id)
	if sn == nil {
		return Errorf("%s.snapshot: Snapshot %s does not exist", prefix, id)
	}
	i := strings.LastIndex(dst, "/")
	if i < 0 || s.FindDataset(dst[:i]) == nil {
		return Errorf("%s.dataset_dst: Parent dataset does not exist", prefix)
	}
	if !datasetPartRE.MatchString(dst[i+1:]) {
		return Errorf("%s.dataset_dst: Invalid dataset name", prefix)
	}
	if s.FindDataset(dst) != nil {
		return Errorf("%s.dataset_dst: Dataset %s already exists", prefix, dst)
	}
	src := s.FindDataset(sn.Dataset)
	share := "GENERIC"
	if src != nil {
		share = src.ShareType
	}
	s.Datasets = append(s.Datasets, &Dataset{ID: dst, Pool: strings.SplitN(dst, "/", 2)[0], ShareType: share, Used: 128 << 10, Props: map[string]string{}})
	s.backupSt().Origins[dst] = id
	return nil
}

func (s *Server) rollbackSnapshot(id string, recursive bool) error {
	sn := s.findSnap(id)
	if sn == nil {
		return Errorf("[ENOENT] Snapshot %s not found", id)
	}
	var newer []*fakeSnap
	for _, x := range s.backupSt().Snaps {
		if x.Dataset == sn.Dataset && x.TXG > sn.TXG {
			newer = append(newer, x)
		}
	}
	if len(newer) > 0 && !recursive {
		return Errorf("cannot rollback to '%s': more recent snapshots or bookmarks exist", id)
	}
	for _, x := range newer {
		if s.hasClones(x.id()) {
			return Errorf("cannot rollback to '%s': clones of previous snapshots exist", id)
		}
	}
	for _, x := range newer {
		_ = s.deleteSnapshot(x.id())
	}
	if d := s.FindDataset(sn.Dataset); d != nil {
		d.Used = sn.Referenced
	}
	return nil
}

func init() {
	// ---- pool.snapshot (25.10, and still in 27) ----
	legacy := func(name string, m Method) {
		Register(name, func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
			if s.legacySnapshotsHidden() {
				return nil, errMissing(name)
			}
			return m(s, sess, p)
		})
	}
	legacy("pool.snapshot.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		return s.snapRows(filters, opts, true)
	})
	legacy("pool.snapshot.create", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a map[string]any
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		if err := checkKeys("pool_snapshot_create", a, "dataset", "name", "naming_schema", "recursive", "exclude", "vmware_sync", "suspend_vms", "properties"); err != nil {
			return nil, err
		}
		ds, _ := a["dataset"].(string)
		name, _ := a["name"].(string)
		if schema, ok := a["naming_schema"].(string); ok && name == "" {
			name = strftime(schema, time.Now().UTC())
		}
		rec, _ := a["recursive"].(bool)
		sn, err := s.createSnapshot("pool_snapshot_create", ds, name, rec)
		if err != nil {
			return nil, err
		}
		return s.snapEntryLegacy(sn, false), nil
	})
	legacy("pool.snapshot.delete", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id string
		_ = Arg(p, 0, &id)
		if err := s.deleteSnapshot(id); err != nil {
			return nil, err
		}
		return true, nil
	})
	legacy("pool.snapshot.clone", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a map[string]any
		_ = Arg(p, 0, &a)
		if err := checkKeys("pool_snapshot_clone", a, "snapshot", "dataset_dst", "dataset_properties"); err != nil {
			return nil, err
		}
		snap, _ := a["snapshot"].(string)
		dst, _ := a["dataset_dst"].(string)
		if err := s.cloneSnapshot("pool_snapshot_clone", snap, dst); err != nil {
			return nil, err
		}
		return true, nil
	})
	legacy("pool.snapshot.rollback", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id string
		var o struct {
			Recursive bool `json:"recursive"`
		}
		_ = Arg(p, 0, &id)
		_ = Arg(p, 1, &o)
		return nil, s.rollbackSnapshot(id, o.Recursive)
	})
	legacy("pool.snapshot.hold", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id string
		_ = Arg(p, 0, &id)
		if sn := s.findSnap(id); sn != nil {
			sn.Held = true
			return nil, nil
		}
		return nil, Errorf("[ENOENT] Snapshot %s not found", id)
	})
	legacy("pool.snapshot.release", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id string
		_ = Arg(p, 0, &id)
		if sn := s.findSnap(id); sn != nil {
			sn.Held = false
			return nil, nil
		}
		return nil, Errorf("[ENOENT] Snapshot %s not found", id)
	})

	// ---- zfs.resource.snapshot (27) ----
	Register("zfs.resource.snapshot.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			Paths     []string `json:"paths"`
			Recursive bool     `json:"recursive"`
			GetHolds  bool     `json:"get_holds"`
		}
		_ = Arg(p, 0, &a)
		s.backupTick()
		rows := []map[string]any{}
		for _, sn := range s.backupSt().Snaps {
			ok := len(a.Paths) == 0
			for _, pth := range a.Paths {
				ok = ok || sn.Dataset == pth || sn.id() == pth || (a.Recursive && strings.HasPrefix(sn.Dataset, pth+"/"))
			}
			if ok {
				rows = append(rows, s.snapEntryNew(sn, a.GetHolds))
			}
		}
		return rows, nil
	})
	Register("zfs.resource.snapshot.create", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			Dataset   string `json:"dataset"`
			Name      string `json:"name"`
			Recursive bool   `json:"recursive"`
		}
		_ = Arg(p, 0, &a)
		sn, err := s.createSnapshot("zfs_resource_snapshot_create", a.Dataset, a.Name, a.Recursive)
		if err != nil {
			return nil, err
		}
		return s.snapEntryNew(sn, false), nil
	})
	Register("zfs.resource.snapshot.destroy", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			Path string `json:"path"`
		}
		_ = Arg(p, 0, &a)
		return nil, s.deleteSnapshot(a.Path)
	})
	Register("zfs.resource.snapshot.clone", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			Snapshot string `json:"snapshot"`
			Dataset  string `json:"dataset"`
		}
		_ = Arg(p, 0, &a)
		return nil, s.cloneSnapshot("zfs_resource_snapshot_clone", a.Snapshot, a.Dataset)
	})
	Register("zfs.resource.snapshot.rollback", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			Path      string `json:"path"`
			Recursive bool   `json:"recursive"`
		}
		_ = Arg(p, 0, &a)
		return nil, s.rollbackSnapshot(a.Path, a.Recursive)
	})
	Register("zfs.resource.mount", func(s *Server, _ *Session, p []json.RawMessage) (any, error) { return nil, nil })

	// ---- pool.snapshottask ----
	Register("pool.snapshottask.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		s.backupTick()
		rows := []map[string]any{}
		for _, t := range s.backupSt().Tasks {
			rows = append(rows, s.taskEntry(t))
		}
		return Query(rows, filters, opts)
	})
	Register("pool.snapshottask.create", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a map[string]any
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		t := &fakeSnapTask{Recursive: false, Exclude: []string{}, LifetimeValue: 2, LifetimeUnit: "WEEK",
			NamingSchema: "auto-%Y-%m-%d_%H-%M", AllowEmpty: true, Enabled: true,
			Schedule: map[string]string{"minute": "00", "hour": "*", "dom": "*", "month": "*", "dow": "*", "begin": "00:00", "end": "23:59"}}
		if err := applySnapTask("periodic_snapshot_create", s, t, a); err != nil {
			return nil, err
		}
		t.ID = s.NextID("snaptask")
		st := s.backupSt()
		st.Tasks = append(st.Tasks, t)
		// Backfill a short history so the demo looks lived-in.
		if t.Enabled {
			iv := interval(t.Schedule)
			keep := lifetime(t.LifetimeValue, t.LifetimeUnit)
			now := time.Now().UTC().Truncate(iv)
			n := 6
			if c := int(keep / iv); c < n {
				n = c
			}
			for i := n; i >= 1; i-- {
				s.runSnapTask(t, now.Add(-time.Duration(i)*iv))
			}
		}
		return s.taskEntry(t), nil
	})
	Register("pool.snapshottask.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		var a map[string]any
		_ = Arg(p, 0, &id)
		if err := Arg(p, 1, &a); err != nil {
			return nil, err
		}
		t := s.findSnapTask(id)
		if t == nil {
			return nil, Errorf("periodic_snapshot_update: Periodic snapshot task %d does not exist", id)
		}
		cp := *t
		cp.Schedule = map[string]string{}
		for k, v := range t.Schedule {
			cp.Schedule[k] = v
		}
		if err := applySnapTask("periodic_snapshot_update", s, &cp, a); err != nil {
			return nil, err
		}
		*t = cp
		return s.taskEntry(t), nil
	})
	Register("pool.snapshottask.delete", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		_ = Arg(p, 0, &id)
		st := s.backupSt()
		for i, t := range st.Tasks {
			if t.ID == id {
				st.Tasks = append(st.Tasks[:i], st.Tasks[i+1:]...)
				for _, r := range st.Repls {
					r.unbindTask(id)
				}
				return true, nil
			}
		}
		return nil, Errorf("periodic_snapshot_delete: Periodic snapshot task %d does not exist", id)
	})
	Register("pool.snapshottask.run", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		_ = Arg(p, 0, &id)
		t := s.findSnapTask(id)
		if t == nil {
			return nil, Errorf("Periodic snapshot task %d does not exist", id)
		}
		if !t.Enabled {
			return nil, Errorf("Task is not enabled")
		}
		s.runSnapTask(t, time.Now().UTC())
		return nil, nil
	})
}

// sortedSnaps is used by replication to find the newest snapshot of a dataset.
func (s *Server) newestSnap(dataset string) *fakeSnap {
	var list []*fakeSnap
	for _, sn := range s.backupSt().Snaps {
		if sn.Dataset == dataset {
			list = append(list, sn)
		}
	}
	if len(list) == 0 {
		return nil
	}
	sort.Slice(list, func(i, j int) bool { return list[i].TXG > list[j].TXG })
	return list[0]
}
