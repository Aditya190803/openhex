package backup

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Aditya190803/openhex/internal/web"
)

// Undo points: ZFS snapshots of shared folders and the schedules that take them.
//
// TrueNAS 25.10 and 27 both offer pool.snapshot.*; 27 adds zfs.resource.snapshot.*
// and may drop the older names later, so every call falls back to the newer
// method when TrueNAS says the older one does not exist.

type folderView struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Pool       string     `json:"pool"`
	IsPool     bool       `json:"is_pool"`
	Mountpoint string     `json:"mountpoint"`
	Used       int64      `json:"used"`
	Encrypted  bool       `json:"encrypted"`
	Protection protection `json:"protection"`
}

func folderViews(c *web.Ctx) ([]folderView, error) {
	ds, err := loadDatasets(c)
	if err != nil {
		return nil, err
	}
	tasks, err := loadTasks(c)
	if err != nil {
		return nil, err
	}
	out := []folderView{}
	for _, d := range ds {
		out = append(out, folderView{ID: d.ID, Name: path.Base(d.ID), Pool: d.Pool, IsPool: !strings.Contains(d.ID, "/"),
			Mountpoint: d.mountpoint(), Used: d.used(), Encrypted: d.Encrypted, Protection: protectionFor(d.ID, tasks)})
	}
	return out, nil
}

func listFolders(c *web.Ctx) (any, error) {
	pools, err := poolNames(c)
	if err != nil {
		return nil, err
	}
	folders, err := folderViews(c)
	if err != nil {
		return nil, err
	}
	return map[string]any{"has_pools": len(pools) > 0, "folders": folders, "presets": Presets()}, nil
}

// setProtection switches a folder (or a whole pool) to one of the presets.
// Only schedules OpenHex made are changed; schedules made elsewhere stay.
func setProtection(c *web.Ctx) (any, error) {
	var in struct {
		Folder string `json:"folder"`
		Preset string `json:"preset"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	specs, err := PresetTasks(in.Preset, in.Folder)
	if err != nil {
		return nil, bad("Pick one of the offered choices.")
	}
	ds, err := loadDatasets(c)
	if err != nil {
		return nil, err
	}
	if findDataset(ds, in.Folder) == nil {
		return nil, web.Fail(http.StatusNotFound, fmt.Sprintf("There is no shared folder called %q.", in.Folder))
	}
	tasks, err := loadTasks(c)
	if err != nil {
		return nil, err
	}
	var old []SnapTask
	for _, t := range tasks {
		if t.Dataset == in.Folder && t.Managed() {
			old = append(old, t)
		}
	}
	// Keep schedules that already match; replace the rest.
	keep := map[int]bool{}
	var create []map[string]any
	for _, s := range specs {
		matched := false
		for _, t := range old {
			if !keep[t.ID] && specMatches(t, s) {
				keep[t.ID], matched = true, true
				break
			}
		}
		if !matched {
			create = append(create, s)
		}
	}
	var removed []int
	for _, t := range old {
		if !keep[t.ID] {
			removed = append(removed, t.ID)
		}
	}
	// Plans bound to schedules that would go away must be re-bound or block.
	plans, err := loadReplications(c)
	if err != nil {
		return nil, err
	}
	if len(removed) > 0 && len(specs) == 0 {
		for _, p := range plans {
			if p.boundToAny(removed) {
				return nil, web.Fail(http.StatusConflict, fmt.Sprintf("The backup plan %q copies these undo points. Delete that plan first, or pick another schedule instead of Off.", p.Name))
			}
		}
	}
	var newIDs []int
	for _, s := range create {
		var t SnapTask
		if err := c.Call("pool.snapshottask.create", &t, s); err != nil {
			return nil, err
		}
		newIDs = append(newIDs, t.ID)
	}
	for id := range keep {
		newIDs = append(newIDs, id)
	}
	for _, p := range plans {
		if !p.boundToAny(removed) {
			continue
		}
		ids := []int{}
		for _, t := range p.Tasks {
			if !containsInt(removed, t.ID) {
				ids = append(ids, t.ID)
			}
		}
		for _, id := range newIDs {
			if !containsInt(ids, id) {
				ids = append(ids, id)
			}
		}
		if err := c.Call("replication.update", nil, p.ID, map[string]any{"periodic_snapshot_tasks": ids}); err != nil {
			return nil, err
		}
	}
	for _, id := range removed {
		if err := c.Call("pool.snapshottask.delete", nil, id); err != nil {
			return nil, err
		}
	}
	tasks, err = loadTasks(c)
	if err != nil {
		return nil, err
	}
	return protectionFor(in.Folder, tasks), nil
}

func specMatches(t SnapTask, s map[string]any) bool {
	sch, _ := s["schedule"].(map[string]any)
	spec := TaskSpec{NamingSchema: s["naming_schema"].(string), LifetimeValue: s["lifetime_value"].(int), LifetimeUnit: s["lifetime_unit"].(string),
		Schedule: Cron{Minute: fmt.Sprint(sch["minute"]), Hour: fmt.Sprint(sch["hour"]), Dom: fmt.Sprint(sch["dom"]), Month: fmt.Sprint(sch["month"]), Dow: fmt.Sprint(sch["dow"])}}
	return sameSpec(t, spec) && t.Recursive && t.Enabled
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// ---- snapshots ----

// Snapshot is one undo point.
type Snapshot struct {
	ID         string    `json:"id"`
	Folder     string    `json:"folder"`
	Name       string    `json:"name"`
	Created    time.Time `json:"created"`
	Used       int64     `json:"used"`
	Referenced int64     `json:"referenced"`
	Automatic  bool      `json:"automatic"`
	Held       bool      `json:"held"`
}

type propVal struct {
	Rawvalue json.RawMessage `json:"rawvalue"`
	Raw      json.RawMessage `json:"raw"`
	Parsed   json.RawMessage `json:"parsed"`
	Value    json.RawMessage `json:"value"`
}

func (p propVal) int() int64 {
	for _, r := range []json.RawMessage{p.Rawvalue, p.Raw, p.Parsed, p.Value} {
		if n := num(r); n != 0 {
			return n
		}
	}
	return 0
}

func (p propVal) time() time.Time {
	for _, r := range []json.RawMessage{p.Rawvalue, p.Raw} {
		if n := num(r); n > 0 {
			return time.Unix(n, 0).UTC()
		}
	}
	for _, r := range []json.RawMessage{p.Parsed, p.Value} {
		if t := tnTime(r); !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}

type rawSnap struct {
	ID           string             `json:"id"`
	Name         string             `json:"name"`
	Dataset      string             `json:"dataset"`
	SnapshotName string             `json:"snapshot_name"`
	CreateTxg    json.RawMessage    `json:"createtxg"`
	Properties   map[string]propVal `json:"properties"`
	Holds        json.RawMessage    `json:"holds"`
}

var snapProps = []string{"used", "referenced", "creation"}

func querySnapshots(c *web.Ctx, folder string) ([]Snapshot, error) {
	var rows []rawSnap
	err := c.Call("pool.snapshot.query", &rows, [][]any{{"dataset", "=", folder}},
		map[string]any{"extra": map[string]any{"properties": snapProps, "holds": true}})
	if methodMissing(err) {
		rows = nil
		err = c.Call("zfs.resource.snapshot.query", &rows, map[string]any{"paths": []string{folder}, "properties": snapProps, "get_holds": true})
	}
	if err != nil {
		return nil, err
	}
	out := []Snapshot{}
	for _, r := range rows {
		id := r.ID
		if id == "" {
			id = r.Name
		}
		ds, short := r.Dataset, r.SnapshotName
		if i := strings.Index(id, "@"); i > 0 {
			if ds == "" {
				ds = id[:i]
			}
			if short == "" {
				short = id[i+1:]
			}
		}
		if ds != folder {
			continue
		}
		s := Snapshot{ID: id, Folder: ds, Name: short, Used: r.Properties["used"].int(), Referenced: r.Properties["referenced"].int(),
			Created: r.Properties["creation"].time(), Automatic: !strings.HasPrefix(short, "manual-")}
		if s.Created.IsZero() {
			s.Created = SnapshotTime(short)
		}
		h := strings.TrimSpace(string(r.Holds))
		s.Held = h != "" && h != "null" && h != "{}" && h != "[]"
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Created.Equal(out[j].Created) {
			return out[i].Name > out[j].Name
		}
		return out[i].Created.After(out[j].Created)
	})
	return out, nil
}

func folderParam(c *web.Ctx, ds []dataset) (*dataset, error) {
	f := strings.TrimSpace(c.R.URL.Query().Get("folder"))
	d := findDataset(ds, f)
	if d == nil {
		return nil, web.Fail(http.StatusNotFound, fmt.Sprintf("There is no shared folder called %q.", f))
	}
	return d, nil
}

func listSnapshots(c *web.Ctx) (any, error) {
	ds, err := loadDatasets(c)
	if err != nil {
		return nil, err
	}
	d, err := folderParam(c, ds)
	if err != nil {
		return nil, err
	}
	snaps, err := querySnapshots(c, d.ID)
	if err != nil {
		return nil, err
	}
	tasks, err := loadTasks(c)
	if err != nil {
		return nil, err
	}
	var total int64
	for _, s := range snaps {
		total += s.Used
	}
	fv := folderView{ID: d.ID, Name: path.Base(d.ID), Pool: d.Pool, IsPool: !strings.Contains(d.ID, "/"), Mountpoint: d.mountpoint(),
		Used: d.used(), Encrypted: d.Encrypted, Protection: protectionFor(d.ID, tasks)}
	return map[string]any{"folder": fv, "snapshots": snaps, "space": total, "presets": Presets()}, nil
}

// splitSnap checks a snapshot id and returns its folder and name.
func splitSnap(id string) (string, string, error) {
	i := strings.Index(id, "@")
	if i <= 0 || i == len(id)-1 || strings.Count(id, "@") != 1 {
		return "", "", bad("That undo point name is not valid.")
	}
	return id[:i], id[i+1:], nil
}

// findSnapshot checks that the undo point exists and returns it.
func findSnapshot(c *web.Ctx, id string) (*Snapshot, error) {
	folder, _, err := splitSnap(id)
	if err != nil {
		return nil, err
	}
	snaps, err := querySnapshots(c, folder)
	if err != nil {
		return nil, err
	}
	for i := range snaps {
		if snaps[i].ID == id {
			return &snaps[i], nil
		}
	}
	return nil, web.Fail(http.StatusNotFound, "That undo point no longer exists. It may have expired.")
}

func takeSnapshot(c *web.Ctx) (any, error) {
	var in struct {
		Folder string `json:"folder"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	ds, err := loadDatasets(c)
	if err != nil {
		return nil, err
	}
	if findDataset(ds, in.Folder) == nil {
		return nil, web.Fail(http.StatusNotFound, fmt.Sprintf("There is no shared folder called %q.", in.Folder))
	}
	name := "manual-" + time.Now().UTC().Format("2006-01-02_15-04-05")
	var out any
	err = c.Call("pool.snapshot.create", &out, map[string]any{"dataset": in.Folder, "name": name, "recursive": false})
	if methodMissing(err) {
		err = c.Call("zfs.resource.snapshot.create", &out, map[string]any{"dataset": in.Folder, "name": name, "recursive": false})
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": in.Folder + "@" + name, "name": name}, nil
}

func deleteSnapshot(c *web.Ctx) (any, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	s, err := findSnapshot(c, in.ID)
	if err != nil {
		return nil, err
	}
	if s.Held {
		return nil, web.Fail(http.StatusConflict, "A backup plan still needs this undo point to send the next changes, so it cannot be deleted yet.")
	}
	err = c.Call("pool.snapshot.delete", nil, s.ID)
	if methodMissing(err) {
		err = c.Call("zfs.resource.snapshot.destroy", nil, map[string]any{"path": s.ID})
	}
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "dependent clone") {
			return nil, web.Fail(http.StatusConflict, "A restored copy was made from this undo point. Delete that copy first, then try again.")
		}
		return nil, err
	}
	return map[string]any{"deleted": s.ID}, nil
}

// restoreCopy makes a new shared folder next to the original with the
// files as they were at the undo point (a ZFS clone).
func restoreCopy(c *web.Ctx) (any, error) {
	var in struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	s, err := findSnapshot(c, in.ID)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(s.Folder, "/") {
		return nil, bad("Undo points of a whole pool cannot be restored as a copy here. Open one of its shared folders instead.")
	}
	ds, err := loadDatasets(c)
	if err != nil {
		return nil, err
	}
	parent := s.Folder[:strings.LastIndex(s.Folder, "/")]
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = UniqueName(path.Base(s.Folder)+"-restored-"+s.Created.Format("2006-01-02"), func(n string) bool { return findDataset(ds, parent+"/"+n) != nil })
	}
	if msg := FolderNameOK(name); msg != "" {
		return nil, bad(msg)
	}
	dst := parent + "/" + name
	if findDataset(ds, dst) != nil {
		return nil, web.Fail(http.StatusConflict, fmt.Sprintf("There is already a folder called %q. Pick another name.", name))
	}
	// pool.snapshot.clone (25.10 and 27) mounts the copy itself. The
	// zfs.resource fallback is for a TrueNAS without it; OpenHex does not
	// call zfs.resource.mount, which is private to TrueNAS.
	err = c.Call("pool.snapshot.clone", nil, map[string]any{"snapshot": s.ID, "dataset_dst": dst})
	if methodMissing(err) {
		err = c.Call("zfs.resource.snapshot.clone", nil, map[string]any{"snapshot": s.ID, "dataset": dst})
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"folder": dst, "name": name}, nil
}

// rollback returns the whole folder to an undo point. Newer changes and
// newer undo points are lost, so the folder name must be typed to confirm.
func rollback(c *web.Ctx) (any, error) {
	var in struct {
		ID      string `json:"id"`
		Confirm string `json:"confirm"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	s, err := findSnapshot(c, in.ID)
	if err != nil {
		return nil, err
	}
	want := path.Base(s.Folder)
	if strings.TrimSpace(in.Confirm) != want {
		return nil, bad(fmt.Sprintf("Type the folder name, %s, to confirm.", want))
	}
	err = c.Call("pool.snapshot.rollback", nil, s.ID, map[string]any{"recursive": true})
	if methodMissing(err) {
		err = c.Call("zfs.resource.snapshot.rollback", nil, map[string]any{"path": s.ID, "recursive": true})
	}
	if err != nil {
		msg := web.Friendly(err.Error())
		if strings.Contains(strings.ToLower(msg), "clone") {
			return nil, web.Fail(http.StatusConflict, "A restored copy was made from a newer undo point. Delete that copy first, then try again.")
		}
		return nil, err
	}
	return map[string]any{"rolled_back": s.ID}, nil
}

// browseSnapshot lists files inside an undo point. TrueNAS shows each undo
// point read-only at <mountpoint>/.zfs/snapshot/<name>.
func browseSnapshot(c *web.Ctx) (any, error) {
	q := c.R.URL.Query()
	id := q.Get("id")
	folder, name, err := splitSnap(id)
	if err != nil {
		return nil, err
	}
	sub := path.Clean("/" + q.Get("path"))
	if strings.Contains(q.Get("path"), "..") {
		return nil, bad("That path is not valid.")
	}
	ds, err := loadDatasets(c)
	if err != nil {
		return nil, err
	}
	d := findDataset(ds, folder)
	if d == nil {
		return nil, web.Fail(http.StatusNotFound, "That shared folder no longer exists.")
	}
	root := d.mountpoint() + "/.zfs/snapshot/" + name
	full := strings.TrimSuffix(root+sub, "/")
	var rows []struct {
		Name  string          `json:"name"`
		Path  string          `json:"path"`
		Type  string          `json:"type"`
		Size  json.RawMessage `json:"size"`
		Mtime json.RawMessage `json:"mtime"`
	}
	err = c.Call("filesystem.listdir", &rows, full, []any{}, map[string]any{"order_by": []string{"name"}, "limit": 2000})
	if methodMissing(err) {
		return map[string]any{"supported": false, "path": sub, "entries": []any{}, "share_path": root,
			"message": "This TrueNAS version cannot list files inside an undo point from OpenHex."}, nil
	}
	if err != nil {
		return map[string]any{"supported": false, "path": sub, "entries": []any{}, "share_path": root,
			"message": "TrueNAS could not open this undo point: " + web.Friendly(err.Error())}, nil
	}
	type entry struct {
		Name string `json:"name"`
		Path string `json:"path"`
		Dir  bool   `json:"dir"`
		Size int64  `json:"size"`
	}
	out := []entry{}
	for _, r := range rows {
		rel := strings.TrimPrefix(path.Join(sub, r.Name), "/")
		out = append(out, entry{Name: r.Name, Path: rel, Dir: r.Type == "DIRECTORY", Size: num(r.Size)})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return map[string]any{"supported": true, "path": sub, "entries": out, "share_path": root,
		"hidden_folder": ".zfs/snapshot/" + name}, nil
}

var _ = strconv.Itoa
