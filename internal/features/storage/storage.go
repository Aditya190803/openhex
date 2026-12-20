// Package storage holds OpenHex's storage API routes: pools, disks, disk
// health, the setup wizard and the risky jobs (replace, grow, export, wipe).
// Routes register in init() with web.Handle; see ARCHITECTURE.md.
package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

func init() {
	web.Handle("GET /api/storage/pools", listPools)
	web.Handle("POST /api/storage/pools", createPool)
	web.Handle("GET /api/storage/pools/{name}", getPool)
	web.Handle("POST /api/storage/pools/{name}/scrub", scrubPool)
	web.Handle("PUT /api/storage/pools/{name}/schedule", setSchedule)
	web.Handle("POST /api/storage/pools/{name}/replace", replaceDisk)
	web.Handle("GET /api/storage/pools/{name}/grow", growOptions)
	web.Handle("POST /api/storage/pools/{name}/grow", growPool)
	web.Handle("POST /api/storage/pools/{name}/spares", addSpare)
	web.Handle("DELETE /api/storage/pools/{name}/spares/{disk}", removeSpare)
	web.Handle("POST /api/storage/pools/{name}/export", exportPool)
	web.Handle("POST /api/storage/pools/{name}/upgrade", upgradePool)
	web.Handle("GET /api/storage/disks", listDisks)
	web.Handle("GET /api/storage/disks/{name}", getDisk)
	web.Handle("POST /api/storage/disks/{name}/wipe", wipeDisk)
	web.Handle("POST /api/storage/disks/{name}/smart-test", smartTest)
	web.Handle("GET /api/storage/boot", bootState)
	web.Handle("GET /api/storage/setup", setupInfo)
	web.Handle("POST /api/storage/layouts", layouts)
	web.Handle("POST /api/storage/apps-pool", setAppsPool)
	web.Handle("POST /api/storage/import/find", importFind)
	web.Handle("POST /api/storage/import", importPool)
}

// ---- helpers ----

func loadState(c *web.Ctx) (*state, error) {
	st := &state{temps: map[string]float64{}, now: time.Now(), bootDisks: map[string]bool{}}
	if err := c.Call("pool.query", &st.pools); err != nil {
		return nil, err
	}
	if err := c.Call("disk.query", &st.disks, []any{}, map[string]any{"extra": map[string]any{"pools": true}}); err != nil {
		return nil, err
	}
	var temps map[string]json.RawMessage
	if c.Call("disk.temperatures", &temps) == nil {
		for name, raw := range temps {
			var f float64
			if json.Unmarshal(raw, &f) == nil {
				st.temps[name] = f
				continue
			}
			var withLimits []json.RawMessage // [temp, crit] with include_thresholds
			if json.Unmarshal(raw, &withLimits) == nil && len(withLimits) > 0 && json.Unmarshal(withLimits[0], &f) == nil {
				st.temps[name] = f
			}
		}
	}
	var boot []string
	if c.Call("boot.get_disks", &boot) == nil {
		for _, b := range boot {
			st.bootDisks[b] = true
		}
	}
	// Which free-looking disks still hold a disconnected pool comes from
	// disk.details, which is slow on real hardware: read it only when a
	// disk list needs it (see olddisks.go).
	noteStorageChange(c)
	st.loadOld = func() map[string]string { return oldPoolDisks(c) }
	var dc struct {
		Pool *string `json:"pool"`
	}
	if c.Call("docker.config", &dc) == nil {
		st.appsPool = deref(dc.Pool)
	}
	return st, nil
}

func (st *state) pool(name string) (*tnPool, error) {
	for i := range st.pools {
		if st.pools[i].Name == name {
			return &st.pools[i], nil
		}
	}
	return nil, web.Fail(http.StatusNotFound, fmt.Sprintf("There is no pool called %q.", name))
}

// methodMissing reports whether TrueNAS said the method does not exist
// (it was added or removed in a newer version).
func methodMissing(err error) bool {
	var te *truenas.Error
	if !errors.As(err, &te) {
		return false
	}
	return te.Code == -32601 || strings.Contains(te.Message, "Method does not exist") || strings.Contains(te.Error(), "Method does not exist")
}

// startWatched starts a job and waits briefly, so an instant failure (such
// as a check that is already running) is reported instead of hidden.
func startWatched(c *web.Ctx, method string, params ...any) (int64, error) {
	id, err := c.TN.StartJob(c.Context, method, params...)
	if err != nil {
		return 0, err
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		j, err := c.TN.GetJob(c.Context, id)
		if err != nil {
			return id, nil
		}
		if j.Done() {
			if j.State != "SUCCESS" {
				msg := web.Friendly(j.Error)
				if msg == "" {
					msg = "TrueNAS could not start it."
				}
				return 0, web.Fail(http.StatusBadRequest, msg)
			}
			return id, nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	return id, nil
}

var poolNameRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.:-]*$`)

// ValidatePoolName checks a pool name the way ZFS and TrueNAS do and
// explains the problem in plain words. It returns "" when the name is fine.
func ValidatePoolName(name string) string {
	switch {
	case name == "":
		return "Give the pool a name."
	case len(name) > 50:
		return "Keep the name to 50 characters or fewer."
	case !poolNameRE.MatchString(name):
		return "Start the name with a letter and use only letters, numbers and _ . : -, with no spaces."
	}
	lower := strings.ToLower(name)
	for _, bad := range []string{"mirror", "raidz", "draid", "spare", "log", "boot-pool", "freenas-boot"} {
		if lower == bad || (bad != "log" && strings.HasPrefix(lower, bad)) {
			return fmt.Sprintf("%q is reserved. Pick another name.", name)
		}
	}
	if regexp.MustCompile(`^c[0-9]`).MatchString(name) || lower == "mnt" || lower == "ix-apps" {
		return fmt.Sprintf("%q is reserved. Pick another name.", name)
	}
	return ""
}

func (st *state) sortedPoolViews() []PoolView {
	out := []PoolView{}
	for _, p := range st.pools {
		out = append(out, st.poolView(p))
	}
	return out
}

// ---- pools ----

func listPools(c *web.Ctx) (any, error) {
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	views := st.sortedPoolViews()
	scheds := schedules(c)
	for i := range views {
		if s, ok := scheds[views[i].Name]; ok {
			s := s
			views[i].Schedule = &s
		}
	}
	return views, nil
}

func getPool(c *web.Ctx) (any, error) {
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	p, err := st.pool(c.Path("name"))
	if err != nil {
		return nil, err
	}
	v := st.poolView(*p)
	if s, ok := schedules(c)[p.Name]; ok {
		v.Schedule = &s
	}
	unused := st.unused()
	return map[string]any{"pool": v, "unused": unused, "grow": growFor(st, *p, unused), "upgrade": upgradeInfo(c, p.ID)}, nil
}

// schedules reads the automatic integrity checks, by pool name.
func schedules(c *web.Ctx) map[string]Schedule {
	var rows []struct {
		ID        int    `json:"id"`
		PoolName  string `json:"pool_name"`
		Threshold int    `json:"threshold"`
		Enabled   bool   `json:"enabled"`
		Schedule  struct {
			Minute string `json:"minute"`
			Hour   string `json:"hour"`
			Dow    string `json:"dow"`
		} `json:"schedule"`
	}
	out := map[string]Schedule{}
	if err := c.Call("pool.scrub.query", &rows); err != nil {
		return out
	}
	for _, r := range rows {
		out[r.PoolName] = Schedule{ID: r.ID, Enabled: r.Enabled, EveryDays: r.Threshold, Day: r.Schedule.Dow, Hour: r.Schedule.Hour, Minute: r.Schedule.Minute}
	}
	return out
}

type createIn struct {
	Name   string   `json:"name"`
	Disks  []string `json:"disks"`
	Layout string   `json:"layout"`
	// Encryption, when set, encrypts the pool with a passphrase or a key
	// the browser made (and had the person save) first. See encryption.go.
	Encryption *NewSecret `json:"encryption"`
}

func createPool(c *web.Ctx) (any, error) {
	var in createIn
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	in.Name = strings.TrimSpace(in.Name)
	if msg := ValidatePoolName(in.Name); msg != "" {
		return nil, web.Fail(http.StatusBadRequest, msg)
	}
	if in.Encryption != nil {
		if msg := in.Encryption.Check(); msg != "" {
			return nil, web.Fail(http.StatusBadRequest, msg)
		}
	}
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	if _, err := st.pool(in.Name); err == nil {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("You already have a pool called %q. Pick another name.", in.Name))
	}
	chosen, err := pickUnused(st, in.Disks)
	if err != nil {
		return nil, err
	}
	adv := Recommend(chosen)
	var opt *LayoutOption
	for i := range adv.Options {
		if adv.Options[i].ID == in.Layout {
			opt = &adv.Options[i]
		}
	}
	if opt == nil {
		return nil, web.Fail(http.StatusBadRequest, "That layout does not fit the disks you picked. Choose one of the suggestions.")
	}
	topo := map[string]any{"data": opt.Vdevs}
	if len(opt.Spares) > 0 {
		topo["spares"] = opt.Spares
	}
	args := map[string]any{"name": in.Name, "encryption": false, "topology": topo}
	if in.Encryption != nil {
		args["encryption"] = true
		args["encryption_options"] = in.Encryption.Options()
	}
	return c.StartJob("pool.create", args)
}

// pickUnused checks that every named disk exists, is listed once and is free.
func pickUnused(st *state, names []string) ([]DiskInfo, error) {
	if len(names) == 0 {
		return nil, web.Fail(http.StatusBadRequest, "Pick at least one disk.")
	}
	free := map[string]DiskInfo{}
	for _, d := range st.unused() {
		free[d.Name] = d
	}
	seen := map[string]bool{}
	out := []DiskInfo{}
	for _, n := range names {
		if seen[n] {
			return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("Disk %s is listed twice.", n))
		}
		seen[n] = true
		d, ok := free[n]
		if !ok {
			if st.disk(n) == nil {
				return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("There is no disk called %s.", n))
			}
			return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("Disk %s is already in use.", n))
		}
		out = append(out, d)
	}
	return out, nil
}

func setupInfo(c *web.Ctx) (any, error) {
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	disks := []DiskView{}
	var unused []DiskInfo
	for _, d := range st.diskViews() {
		if d.Unused {
			disks = append(disks, d)
			unused = append(unused, DiskInfo{Name: d.Name, Size: d.Size, Type: d.Type})
		}
	}
	sel := DefaultSelection(unused)
	var chosen []DiskInfo
	for _, d := range unused {
		for _, s := range sel {
			if s == d.Name {
				chosen = append(chosen, d)
			}
		}
	}
	name := "storage"
	for i := 2; ; i++ {
		if _, err := st.pool(name); err != nil {
			break
		}
		name = "storage" + strconv.Itoa(i)
	}
	return map[string]any{"has_pools": len(st.pools) > 0, "apps_pool": st.appsPool, "disks": disks,
		"selected": sel, "advice": Recommend(chosen), "suggested_name": name}, nil
}

func layouts(c *web.Ctx) (any, error) {
	var in struct {
		Disks []string `json:"disks"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	if len(in.Disks) == 0 {
		return Recommend(nil), nil
	}
	chosen, err := pickUnused(st, in.Disks)
	if err != nil {
		return nil, err
	}
	return Recommend(chosen), nil
}

func setAppsPool(c *web.Ctx) (any, error) {
	var in struct {
		Pool string `json:"pool"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	if _, err := st.pool(in.Pool); err != nil {
		return nil, err
	}
	if st.appsPool != "" {
		return map[string]any{"skipped": true, "pool": st.appsPool}, nil
	}
	return c.StartJob("docker.update", map[string]any{"pool": in.Pool})
}

// ---- integrity checks ----

func scrubPool(c *web.Ctx) (any, error) {
	var in struct {
		Action string `json:"action"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	p, err := st.pool(c.Path("name"))
	if err != nil {
		return nil, err
	}
	switch in.Action {
	case "", "start":
		if v := st.poolView(*p); v.Scan != nil && v.Scan.Running {
			if v.Scan.Kind == "repair" {
				return nil, web.Fail(http.StatusConflict, "A replacement disk is still being filled in. Run the check after that finishes.")
			}
			return nil, web.Fail(http.StatusConflict, "An integrity check is already running on this pool.")
		}
		// TrueNAS 27: zpool.scrub.run. 25.10: pool.scrub. Both run until the check ends,
		// so don't follow the job; the pool's scan status shows progress.
		_, err := startWatched(c, "zpool.scrub.run", map[string]any{"pool_name": p.Name, "scan_type": "SCRUB", "action": "START", "threshold": 0})
		if methodMissing(err) {
			_, err = startWatched(c, "pool.scrub", p.ID, "START")
		}
		if err != nil {
			return nil, err
		}
		return map[string]any{"started": true}, nil
	case "stop":
		_, err := c.TN.RunJob(c.Context, "zpool.scrub.run", map[string]any{"pool_name": p.Name, "scan_type": "SCRUB", "action": "CANCEL"})
		if methodMissing(err) {
			_, err = c.TN.RunJob(c.Context, "pool.scrub", p.ID, "STOP")
		}
		if err != nil {
			return nil, web.Fail(http.StatusBadRequest, web.Friendly(err.Error()))
		}
		return map[string]any{"stopped": true}, nil
	}
	return nil, web.Fail(http.StatusBadRequest, "Unknown action.")
}

func setSchedule(c *web.Ctx) (any, error) {
	var in struct {
		Enabled   bool   `json:"enabled"`
		EveryDays int    `json:"every_days"`
		Day       string `json:"day"`
		Hour      string `json:"hour"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	if in.EveryDays < 1 || in.EveryDays > 365 {
		return nil, web.Fail(http.StatusBadRequest, "Choose how often to check: between 1 and 365 days.")
	}
	if in.Day == "" {
		in.Day = "7"
	}
	if d, err := strconv.Atoi(in.Day); in.Day != "*" && (err != nil || d < 1 || d > 7) {
		return nil, web.Fail(http.StatusBadRequest, "Choose a day of the week.")
	}
	h, err := strconv.Atoi(in.Hour)
	if err != nil || h < 0 || h > 23 {
		return nil, web.Fail(http.StatusBadRequest, "Choose an hour between 0 and 23.")
	}
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	p, err := st.pool(c.Path("name"))
	if err != nil {
		return nil, err
	}
	data := map[string]any{"threshold": in.EveryDays, "enabled": in.Enabled,
		"schedule": map[string]any{"minute": "00", "hour": fmt.Sprintf("%02d", h), "dom": "*", "month": "*", "dow": in.Day}}
	var out any
	if s, ok := schedules(c)[p.Name]; ok {
		err = c.Call("pool.scrub.update", &out, s.ID, data)
	} else {
		data["pool"] = p.ID
		err = c.Call("pool.scrub.create", &out, data)
	}
	if err != nil {
		return nil, err
	}
	return schedules(c)[p.Name], nil
}

// ---- replace, grow, spares ----

func findMember(v PoolView, key string) (*MemberView, *GroupView) {
	for gi := range v.Groups {
		g := &v.Groups[gi]
		for mi := range g.Members {
			m := &g.Members[mi]
			if key != "" && (m.Label == key || m.Disk == key || m.Name == key) {
				return m, g
			}
		}
	}
	for i := range v.Spares {
		m := &v.Spares[i]
		if key != "" && (m.Label == key || m.Disk == key || m.Name == key) {
			return m, nil
		}
	}
	return nil, nil
}

func replaceDisk(c *web.Ctx) (any, error) {
	var in struct {
		Member string `json:"member"`
		Disk   string `json:"disk"`
		Force  bool   `json:"force"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	p, err := st.pool(c.Path("name"))
	if err != nil {
		return nil, err
	}
	v := st.poolView(*p)
	m, g := findMember(v, in.Member)
	if m == nil {
		return nil, web.Fail(http.StatusBadRequest, "That disk is not part of this pool.")
	}
	chosen, err := pickUnused(st, []string{in.Disk})
	if err != nil {
		return nil, err
	}
	need := m.Size
	if g != nil {
		var sizes []int64
		for _, o := range g.Members {
			if o.Size > 0 && o.Status == "ONLINE" {
				sizes = append(sizes, o.Size)
			}
		}
		if s := minSize(sizes); s > 0 && (need == 0 || s < need) {
			need = s
		}
	}
	if need > 0 && chosen[0].Size < need {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("Disk %s is too small. The new disk must be at least as big as the others in its disk group.", in.Disk))
	}
	d := st.disk(in.Disk)
	return c.StartJob("pool.replace", p.ID, map[string]any{"label": m.Label, "disk": d.Identifier, "force": in.Force, "preserve_settings": true})
}

func groupInfos(v PoolView) []GroupInfo {
	var out []GroupInfo
	for _, g := range v.Groups {
		if g.Role != "data" {
			continue
		}
		gi := GroupInfo{Name: g.Name, Label: g.Label, Type: g.Type}
		for _, m := range g.Members {
			gi.Sizes = append(gi.Sizes, m.Size)
		}
		out = append(out, gi)
	}
	return out
}

func growFor(st *state, p tnPool, unused []DiskInfo) []GrowOption {
	return GrowOptions(groupInfos(st.poolView(p)), unused)
}

func growOptions(c *web.Ctx) (any, error) {
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	p, err := st.pool(c.Path("name"))
	if err != nil {
		return nil, err
	}
	unused := st.unused()
	return map[string]any{"options": growFor(st, *p, unused), "unused": unused}, nil
}

func growPool(c *web.Ctx) (any, error) {
	var in struct {
		ID     string   `json:"id"`
		Disks  []string `json:"disks"`
		Target string   `json:"target"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	p, err := st.pool(c.Path("name"))
	if err != nil {
		return nil, err
	}
	v := st.poolView(*p)
	if v.Status != "ONLINE" {
		return nil, web.Fail(http.StatusConflict, "Fix the pool's problems first: grow it once it is healthy again.")
	}
	chosen, err := pickUnused(st, in.Disks)
	if err != nil {
		return nil, err
	}
	groups := groupInfos(v)
	if len(groups) == 0 {
		return nil, web.Fail(http.StatusBadRequest, "This pool has no disk groups to grow.")
	}
	switch in.ID {
	case "add-group":
		typ, width := groups[0].Type, len(groups[0].Sizes)
		if typ == "STRIPE" {
			width = 1
		}
		if len(chosen) != width {
			return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("A new disk group for this pool needs exactly %d %s.", width, plural(int64(width), "disk", "disks")))
		}
		gm := minSize(groups[0].Sizes)
		for _, d := range chosen {
			if typ != "STRIPE" && d.Size < gm/2 {
				return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("Disk %s is much smaller than the disks in the pool.", d.Name))
			}
		}
		return c.StartJob("pool.update", p.ID, map[string]any{"topology": map[string]any{"data": []VdevSpec{{Type: typ, Disks: in.Disks}}}})
	case "expand", "mirror":
		if len(chosen) != 1 {
			return nil, web.Fail(http.StatusBadRequest, "Pick exactly one disk.")
		}
		var target *GroupInfo
		for i := range groups {
			if groups[i].Label == in.Target || groups[i].Name == in.Target {
				target = &groups[i]
			}
		}
		if target == nil {
			return nil, web.Fail(http.StatusBadRequest, "That disk group is not part of this pool.")
		}
		if in.ID == "expand" && !strings.HasPrefix(target.Type, "RAIDZ") {
			return nil, web.Fail(http.StatusBadRequest, "Only RAIDZ disk groups can be widened by one disk.")
		}
		if in.ID == "mirror" && target.Type != "STRIPE" && target.Type != "MIRROR" {
			return nil, web.Fail(http.StatusBadRequest, "Only single disks and mirrors can get another copy.")
		}
		if chosen[0].Size < minSize(target.Sizes) {
			return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("Disk %s is smaller than the disks in that group.", chosen[0].Name))
		}
		return c.StartJob("pool.attach", p.ID, map[string]any{"target_vdev": target.Label, "new_disk": chosen[0].Name, "allow_duplicate_serials": false})
	}
	return nil, web.Fail(http.StatusBadRequest, "Choose how to grow the pool.")
}

func addSpare(c *web.Ctx) (any, error) {
	var in struct {
		Disk string `json:"disk"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	p, err := st.pool(c.Path("name"))
	if err != nil {
		return nil, err
	}
	chosen, err := pickUnused(st, []string{in.Disk})
	if err != nil {
		return nil, err
	}
	var smallest int64
	for _, g := range groupInfos(st.poolView(*p)) {
		if s := minSize(g.Sizes); smallest == 0 || (s > 0 && s < smallest) {
			smallest = s
		}
	}
	if chosen[0].Size < smallest {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("Disk %s is smaller than the disks in this pool, so it could not stand in for them.", in.Disk))
	}
	return c.StartJob("pool.update", p.ID, map[string]any{"topology": map[string]any{"spares": []string{in.Disk}}})
}

func removeSpare(c *web.Ctx) (any, error) {
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	p, err := st.pool(c.Path("name"))
	if err != nil {
		return nil, err
	}
	v := st.poolView(*p)
	for _, m := range v.Spares {
		if m.Disk == c.Path("disk") || m.Label == c.Path("disk") {
			if m.Status == "INUSE" {
				return nil, web.Fail(http.StatusConflict, "This spare is standing in for a failed disk right now. Replace the failed disk first.")
			}
			return c.StartJob("pool.remove", p.ID, map[string]any{"label": m.Label})
		}
	}
	return nil, web.Fail(http.StatusNotFound, "That disk is not a spare of this pool.")
}

// ---- danger zone ----

func exportPool(c *web.Ctx) (any, error) {
	var in struct {
		Destroy bool   `json:"destroy"`
		Confirm string `json:"confirm"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	p, err := st.pool(c.Path("name"))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Confirm) != p.Name {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("Type the pool name, %s, to confirm.", p.Name))
	}
	return c.StartJob("pool.export", p.ID, map[string]any{"cascade": in.Destroy, "restart_services": true, "destroy": in.Destroy})
}

func importFind(c *web.Ctx) (any, error) {
	return c.StartJob("pool.import_find")
}

func importPool(c *web.Ctx) (any, error) {
	var in struct {
		GUID string `json:"guid"`
		Name string `json:"name"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.GUID) == "" {
		return nil, web.Fail(http.StatusBadRequest, "Pick a pool to bring back.")
	}
	args := map[string]any{"guid": strings.TrimSpace(in.GUID)}
	if n := strings.TrimSpace(in.Name); n != "" {
		if msg := ValidatePoolName(n); msg != "" {
			return nil, web.Fail(http.StatusBadRequest, msg)
		}
		args["name"] = n
	}
	return c.StartJob("pool.import_pool", args)
}

// ---- disks ----

func listDisks(c *web.Ctx) (any, error) {
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	return st.diskViews(), nil
}

func getDisk(c *web.Ctx) (any, error) {
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	name := c.Path("name")
	for _, d := range st.diskViews() {
		if d.Name != name {
			continue
		}
		out := map[string]any{"disk": d, "smart": smartResults(c, d.Name)}
		if d.Pool != "" && !d.Boot {
			if p, err := st.pool(d.Pool); err == nil {
				pv := st.poolView(*p)
				out["pool"] = pv
				if m, _ := findMember(pv, d.Name); m != nil {
					out["member"] = m
				}
			}
		}
		return out, nil
	}
	return nil, web.Fail(http.StatusNotFound, fmt.Sprintf("There is no disk called %q.", name))
}

// smartResults reads the last self-tests. TrueNAS 25.10 and later no longer
// offer disk self-tests in their API, so this usually says "not available".
func smartResults(c *web.Ctx, disk string) map[string]any {
	var rows []struct {
		Disk  string `json:"disk"`
		Tests []struct {
			Description   string `json:"description"`
			Status        string `json:"status"`
			StatusVerbose string `json:"status_verbose"`
			Lifetime      int64  `json:"lifetime"`
		} `json:"tests"`
	}
	err := c.Call("smart.test.results", &rows, [][]any{{"disk", "=", disk}})
	if err != nil {
		return map[string]any{"supported": false}
	}
	out := map[string]any{"supported": true, "last": nil}
	if len(rows) > 0 && len(rows[0].Tests) > 0 {
		t := rows[0].Tests[0]
		out["last"] = map[string]any{"kind": t.Description, "status": t.Status, "detail": t.StatusVerbose, "lifetime_hours": t.Lifetime}
	}
	return out
}

func smartTest(c *web.Ctx) (any, error) {
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	d := st.disk(c.Path("name"))
	if d == nil {
		return nil, web.Fail(http.StatusNotFound, "There is no such disk.")
	}
	var out any
	err = c.Call("smart.test.manual_test", &out, []map[string]any{{"identifier": d.Identifier, "type": "SHORT"}})
	if methodMissing(err) {
		return nil, web.Fail(http.StatusNotImplemented, "This TrueNAS version does not run disk self-tests through its API. TrueNAS still watches the disks and raises an alert when one reports a problem.")
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"started": true}, nil
}

func wipeDisk(c *web.Ctx) (any, error) {
	var in struct {
		Confirm string `json:"confirm"`
		Mode    string `json:"mode"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	name := c.Path("name")
	if strings.TrimSpace(in.Confirm) != name {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("Type the disk name, %s, to confirm.", name))
	}
	switch in.Mode {
	case "":
		in.Mode = "QUICK"
	case "QUICK", "FULL", "FULL_RANDOM":
	default:
		return nil, web.Fail(http.StatusBadRequest, "Unknown wipe mode.")
	}
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	d := st.disk(name)
	if d == nil {
		return nil, web.Fail(http.StatusNotFound, fmt.Sprintf("There is no disk called %q.", name))
	}
	// Re-check with TrueNAS that nothing uses the disk, whatever the browser thought.
	if d.Pool != nil && *d.Pool != "" {
		return nil, web.Fail(http.StatusConflict, fmt.Sprintf("Disk %s is part of pool %s, so it cannot be wiped.", name, *d.Pool))
	}
	if m, ok := st.memberships()[name]; ok {
		return nil, web.Fail(http.StatusConflict, fmt.Sprintf("Disk %s is part of pool %s, so it cannot be wiped.", name, m.pool))
	}
	if st.bootDisks[name] {
		return nil, web.Fail(http.StatusConflict, "That is the disk TrueNAS starts from. It cannot be wiped.")
	}
	return c.StartJob("disk.wipe", name, in.Mode, true)
}

// ---- boot drive ----

func bootState(c *web.Ctx) (any, error) {
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	var p tnPool
	if err := c.Call("boot.get_state", &p); err != nil {
		return nil, err
	}
	v := st.poolView(p)
	return v, nil
}
