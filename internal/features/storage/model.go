package storage

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ---- what TrueNAS sends ----

// tnNode is one entry of pool.query's topology (a disk group or a disk).
type tnNode struct {
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	GUID        json.RawMessage `json:"guid"`
	Status      string          `json:"status"`
	Path        *string         `json:"path"`
	Disk        *string         `json:"disk"`
	Device      *string         `json:"device"`
	UnavailDisk json.RawMessage `json:"unavail_disk"`
	Stats       struct {
		ReadErrors     int64 `json:"read_errors"`
		WriteErrors    int64 `json:"write_errors"`
		ChecksumErrors int64 `json:"checksum_errors"`
	} `json:"stats"`
	Children []tnNode `json:"children"`
}

func (n tnNode) guid() string {
	if len(n.GUID) == 0 || string(n.GUID) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(n.GUID, &s) == nil {
		return s
	}
	return strings.Trim(string(n.GUID), `"`)
}

// label is what pool.replace / pool.remove / pool.attach accept for this node.
func (n tnNode) label() string {
	if g := n.guid(); g != "" {
		return g
	}
	return n.Name
}

// diskName finds the disk (sda) behind a leaf node, even when it is missing.
func (n tnNode) diskName() string {
	if n.Disk != nil && *n.Disk != "" {
		return *n.Disk
	}
	if len(n.UnavailDisk) > 0 && string(n.UnavailDisk) != "null" {
		var u struct {
			Name    string `json:"name"`
			Devname string `json:"devname"`
		}
		if json.Unmarshal(n.UnavailDisk, &u) == nil && u.Name != "" {
			return u.Name
		}
	}
	return ""
}

// groupType normalises a disk group's type: DISK becomes STRIPE and a bare
// RAIDZ (as newer TrueNAS may send) gets its parity from the name.
func (n tnNode) groupType() string {
	t := strings.ToUpper(n.Type)
	switch {
	case t == "DISK" || t == "FILE":
		return "STRIPE"
	case t == "RAIDZ":
		name := strings.ToLower(n.Name)
		for _, p := range []string{"1", "2", "3"} {
			if strings.HasPrefix(name, "raidz"+p) {
				return "RAIDZ" + p
			}
		}
		return "RAIDZ1"
	}
	return t
}

type tnTopology struct {
	Data    []tnNode `json:"data"`
	Spare   []tnNode `json:"spare"`
	Spares  []tnNode `json:"spares"`
	Cache   []tnNode `json:"cache"`
	Log     []tnNode `json:"log"`
	Special []tnNode `json:"special"`
	Dedup   []tnNode `json:"dedup"`
}

type tnScan struct {
	Function   *string         `json:"function"`
	State      *string         `json:"state"`
	Percentage *float64        `json:"percentage"`
	Errors     *int64          `json:"errors"`
	EndTime    json.RawMessage `json:"end_time"`
	StartTime  json.RawMessage `json:"start_time"`
	SecsLeft   *int64          `json:"total_secs_left"`
}

type tnExpand struct {
	State      *string  `json:"state"`
	Percentage *float64 `json:"percentage"`
}

type tnPool struct {
	ID           int         `json:"id"`
	Name         string      `json:"name"`
	GUID         any         `json:"guid"`
	Status       string      `json:"status"`
	Healthy      bool        `json:"healthy"`
	StatusDetail *string     `json:"status_detail"`
	Size         *int64      `json:"size"`
	Allocated    *int64      `json:"allocated"`
	Free         *int64      `json:"free"`
	Scan         *tnScan     `json:"scan"`
	Expand       *tnExpand   `json:"expand"`
	Topology     *tnTopology `json:"topology"`
}

type tnDisk struct {
	Identifier  string  `json:"identifier"`
	Name        string  `json:"name"`
	Serial      string  `json:"serial"`
	Size        *int64  `json:"size"`
	Model       *string `json:"model"`
	Type        *string `json:"type"`
	Rotation    *int    `json:"rotationrate"`
	Description string  `json:"description"`
	Pool        *string `json:"pool"`
	Bus         string  `json:"bus"`
}

// parseTime reads the time formats TrueNAS uses: {"$date": ms}, ISO text,
// or a unix timestamp in seconds (or milliseconds).
func parseTime(raw json.RawMessage) *time.Time {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var d struct {
		Date *float64 `json:"$date"`
	}
	if json.Unmarshal(raw, &d) == nil && d.Date != nil {
		t := time.UnixMilli(int64(*d.Date)).UTC()
		return &t
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, s); err == nil {
				return &t
			}
		}
		if n, err := strconv.ParseFloat(s, 64); err == nil {
			raw = json.RawMessage(strconv.FormatFloat(n, 'f', -1, 64))
		} else {
			return nil
		}
	}
	var n float64
	if json.Unmarshal(raw, &n) == nil && n > 0 {
		var t time.Time
		if n > 1e11 {
			t = time.UnixMilli(int64(n)).UTC()
		} else {
			t = time.Unix(int64(n), 0).UTC()
		}
		return &t
	}
	return nil
}

// ---- what OpenHex sends to the browser ----

// MemberView is one disk inside a pool.
type MemberView struct {
	Disk           string   `json:"disk"`  // sda, or "" if TrueNAS cannot tell
	Label          string   `json:"label"` // what to pass back for replace/remove
	Name           string   `json:"name"`  // ZFS's own name for it
	Status         string   `json:"status"`
	ReadErrors     int64    `json:"read_errors"`
	WriteErrors    int64    `json:"write_errors"`
	ChecksumErrors int64    `json:"checksum_errors"`
	Size           int64    `json:"size"`
	Model          string   `json:"model"`
	Type           string   `json:"type"`
	Temp           *float64 `json:"temp"`
	Verdict        Verdict  `json:"verdict"`
}

// GroupView is one disk group.
type GroupView struct {
	Name    string       `json:"name"`
	Label   string       `json:"label"`
	Type    string       `json:"type"`
	Role    string       `json:"role"` // data, log, cache, special, dedup
	Kind    string       `json:"kind"` // plain words
	Status  string       `json:"status"`
	CanFail int          `json:"can_fail"` // more disks that may still fail
	Members []MemberView `json:"disks"`
}

// ScanView is the latest integrity check or repair.
type ScanView struct {
	Kind     string     `json:"kind"` // check | repair
	Running  bool       `json:"running"`
	Percent  float64    `json:"percent"`
	Errors   int64      `json:"errors"`
	Finished *time.Time `json:"finished"`
	Canceled bool       `json:"canceled"`
	SecsLeft *int64     `json:"secs_left"`
}

// PoolView is a pool as the interface shows it.
type PoolView struct {
	ID         int          `json:"id"`
	Name       string       `json:"name"`
	Status     string       `json:"status"`
	Detail     string       `json:"detail,omitempty"`
	Health     Verdict      `json:"health"`
	Size       int64        `json:"size"`
	Used       int64        `json:"used"`
	Free       int64        `json:"free"`
	Groups     []GroupView  `json:"groups"`
	Spares     []MemberView `json:"spares"`
	Scan       *ScanView    `json:"scan"`
	LastCheck  *time.Time   `json:"last_check"`
	Expanding  *float64     `json:"expanding"` // percent, while a disk group is being widened
	CanLose    int          `json:"can_lose"`
	DiskCount  int          `json:"disk_count"`
	AppsPool   bool         `json:"apps_pool"`
	Schedule   *Schedule    `json:"schedule,omitempty"`
	BadMembers int          `json:"bad_members"`
}

// DiskView is a disk as the interface shows it.
type DiskView struct {
	Name           string   `json:"name"`
	Identifier     string   `json:"identifier"`
	Serial         string   `json:"serial"`
	Model          string   `json:"model"`
	Size           int64    `json:"size"`
	Type           string   `json:"type"`
	Bus            string   `json:"bus"`
	Rotation       *int     `json:"rotation"`
	Description    string   `json:"description"`
	Temp           *float64 `json:"temp"`
	Pool           string   `json:"pool"`
	Group          string   `json:"group"`
	Role           string   `json:"role"` // data, spare, boot, old (holds a disconnected pool), or "" when unused
	Unused         bool     `json:"unused"`
	OldPool        string   `json:"old_pool,omitempty"`
	Boot           bool     `json:"boot"`
	Status         string   `json:"status"`
	ReadErrors     int64    `json:"read_errors"`
	WriteErrors    int64    `json:"write_errors"`
	ChecksumErrors int64    `json:"checksum_errors"`
	Verdict        Verdict  `json:"verdict"`
}

// Schedule is the automatic integrity check of a pool.
type Schedule struct {
	ID        int    `json:"id"`
	Enabled   bool   `json:"enabled"`
	EveryDays int    `json:"every_days"`
	Day       string `json:"day"`  // cron day of week, 1 (Monday) - 7 (Sunday), or *
	Hour      string `json:"hour"` // 00-23
	Minute    string `json:"minute"`
}

// state is everything the storage pages need, read in one go.
type state struct {
	pools    []tnPool
	disks    []tnDisk
	temps    map[string]float64
	appsPool string
	now      time.Time
	// bootDisks are the disks TrueNAS starts from (boot.get_disks).
	bootDisks map[string]bool
	// oldPools maps a disk to a disconnected (exported) pool still on it.
	// When nil, loadOld fills it the first time a disk list needs it.
	oldPools map[string]string
	loadOld  func() map[string]string
}

// oldPool names the disconnected pool still on a disk, or "".
func (st *state) oldPool(disk string) string {
	if st.oldPools == nil {
		st.oldPools = map[string]string{}
		if st.loadOld != nil {
			st.oldPools = st.loadOld()
		}
	}
	return st.oldPools[disk]
}

func (st *state) disk(name string) *tnDisk {
	for i := range st.disks {
		if st.disks[i].Name == name {
			return &st.disks[i]
		}
	}
	return nil
}

func (st *state) temp(name string) *float64 {
	if t, ok := st.temps[name]; ok && t > 0 {
		return &t
	}
	return nil
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func (st *state) member(n tnNode) MemberView {
	m := MemberView{Disk: n.diskName(), Label: n.label(), Name: n.Name, Status: strings.ToUpper(n.Status),
		ReadErrors: n.Stats.ReadErrors, WriteErrors: n.Stats.WriteErrors, ChecksumErrors: n.Stats.ChecksumErrors}
	if d := st.disk(m.Disk); d != nil {
		m.Size, m.Model, m.Type = deref(d.Size), deref(d.Model), deref(d.Type)
		m.Temp = st.temp(d.Name)
	}
	m.Verdict = DiskVerdict(DiskFacts{Type: m.Type, InPool: true, Status: m.Status, ReadErrors: m.ReadErrors,
		WriteErrors: m.WriteErrors, CksumErrors: m.ChecksumErrors, Temp: m.Temp})
	return m
}

var roleWords = map[string]string{"log": "Write log", "cache": "Read cache", "special": "Metadata disks", "dedup": "Dedup table disks"}

func kindWords(typ string, width int) string {
	switch typ {
	case "STRIPE":
		return "Single disk, no protection"
	case "MIRROR":
		return fmt.Sprintf("Mirror of %d disks: %d can fail", width, width-1)
	case "RAIDZ1", "RAIDZ2", "RAIDZ3":
		p := parity(typ, width)
		return fmt.Sprintf("%s, %d disks: %d can fail", typ, width, p)
	}
	return typ
}

func (st *state) groups(role string, nodes []tnNode) []GroupView {
	out := []GroupView{}
	for _, n := range nodes {
		typ := n.groupType()
		g := GroupView{Name: n.Name, Label: n.label(), Type: typ, Role: role, Status: strings.ToUpper(n.Status), Members: []MemberView{}}
		if typ == "STRIPE" {
			m := st.member(n)
			g.Members = append(g.Members, m)
			if m.Disk != "" {
				g.Name = m.Disk
			}
		} else {
			for _, c := range n.Children {
				// A disk being replaced shows up as a REPLACING/SPARE node with two children.
				if len(c.Children) > 0 {
					for _, cc := range c.Children {
						g.Members = append(g.Members, st.member(cc))
					}
					continue
				}
				g.Members = append(g.Members, st.member(c))
			}
		}
		bad := 0
		for _, m := range g.Members {
			if m.Status != "ONLINE" {
				bad++
			}
		}
		g.CanFail = parity(typ, len(g.Members)) - bad
		if g.CanFail < 0 {
			g.CanFail = 0
		}
		g.Kind = kindWords(typ, len(g.Members))
		if w, ok := roleWords[role]; ok {
			g.Kind = w + " (" + g.Kind + ")"
		}
		out = append(out, g)
	}
	return out
}

func (st *state) poolView(p tnPool) PoolView {
	v := PoolView{ID: p.ID, Name: p.Name, Status: strings.ToUpper(p.Status), Detail: deref(p.StatusDetail),
		Size: deref(p.Size), Used: deref(p.Allocated), Free: deref(p.Free), Groups: []GroupView{}, Spares: []MemberView{},
		AppsPool: st.appsPool != "" && st.appsPool == p.Name}
	if p.Size != nil && p.Free == nil {
		v.Free = v.Size - v.Used
	}
	if p.Topology != nil {
		t := p.Topology
		v.Groups = append(v.Groups, st.groups("data", t.Data)...)
		v.Groups = append(v.Groups, st.groups("special", t.Special)...)
		v.Groups = append(v.Groups, st.groups("dedup", t.Dedup)...)
		v.Groups = append(v.Groups, st.groups("log", t.Log)...)
		v.Groups = append(v.Groups, st.groups("cache", t.Cache)...)
		spares := t.Spare
		if len(spares) == 0 {
			spares = t.Spares
		}
		for _, n := range spares {
			m := st.member(n)
			// An unused spare reports AVAIL; that is fine.
			if m.Status == "AVAIL" || m.Status == "INUSE" {
				m.Verdict = DiskVerdict(DiskFacts{Type: m.Type, InPool: true, Status: "ONLINE", ReadErrors: m.ReadErrors,
					WriteErrors: m.WriteErrors, CksumErrors: m.ChecksumErrors, Temp: m.Temp})
			}
			v.Spares = append(v.Spares, m)
		}
	}
	v.CanLose = -1
	var problems []string
	for _, g := range v.Groups {
		v.DiskCount += len(g.Members)
		if g.Role == "data" || g.Role == "special" || g.Role == "dedup" {
			if v.CanLose < 0 || g.CanFail < v.CanLose {
				v.CanLose = g.CanFail
			}
		}
		for _, m := range g.Members {
			if m.Verdict.Level != LevelGood {
				v.BadMembers++
				name := m.Disk
				if name == "" {
					name = "A disk"
				} else {
					name = "Disk " + name
				}
				if m.Status != "ONLINE" {
					continue // the pool status already says so
				}
				why := strings.ToLower(m.Verdict.Title) + "."
				if len(m.Verdict.Reasons) > 0 {
					why = m.Verdict.Reasons[0]
				}
				problems = append(problems, name+": "+why)
			}
		}
	}
	v.DiskCount += len(v.Spares)
	if v.CanLose < 0 {
		v.CanLose = 0
	}
	facts := PoolFacts{Status: v.Status, Size: v.Size, Used: v.Used, DiskProblems: problems, CanStillLose: v.CanLose, Now: st.now}
	if s := p.Scan; s != nil && s.Function != nil {
		sv := &ScanView{Kind: "check", Percent: deref(s.Percentage), Errors: deref(s.Errors), Finished: parseTime(s.EndTime), SecsLeft: s.SecsLeft}
		state := strings.ToUpper(deref(s.State))
		sv.Running = state == "SCANNING"
		sv.Canceled = state == "CANCELED"
		if strings.ToUpper(*s.Function) == "RESILVER" {
			sv.Kind = "repair"
			facts.Resilvering = sv.Running
		} else {
			facts.ScrubRunning = sv.Running
			facts.ScrubErrors = sv.Errors
			if !sv.Running && !sv.Canceled {
				v.LastCheck = sv.Finished
			}
		}
		v.Scan = sv
	}
	facts.LastScrub = v.LastCheck
	if v.Scan != nil && v.Scan.Kind == "repair" {
		// The last check time is unknown after a repair; don't nag about it.
		t := st.now
		facts.LastScrub = &t
	}
	if e := p.Expand; e != nil && strings.ToUpper(deref(e.State)) == "SCANNING" {
		pct := deref(e.Percentage)
		v.Expanding = &pct
	}
	v.Health = PoolVerdict(facts)
	return v
}

// membership says where a disk is used.
type membership struct {
	pool, group, role string
	node              tnNode
}

func (st *state) memberships() map[string]membership {
	out := map[string]membership{}
	for _, p := range st.pools {
		if p.Topology == nil {
			continue
		}
		var walk func(n tnNode, group, role string)
		walk = func(n tnNode, group, role string) {
			if len(n.Children) == 0 {
				if d := n.diskName(); d != "" {
					out[d] = membership{pool: p.Name, group: group, role: role, node: n}
				}
				return
			}
			for _, c := range n.Children {
				walk(c, group, role)
			}
		}
		t := p.Topology
		for role, nodes := range map[string][]tnNode{"data": t.Data, "log": t.Log, "cache": t.Cache, "special": t.Special, "dedup": t.Dedup, "spare": append(append([]tnNode{}, t.Spare...), t.Spares...)} {
			for _, n := range nodes {
				walk(n, n.Name, role)
			}
		}
	}
	return out
}

func (st *state) diskViews() []DiskView {
	mem := st.memberships()
	out := []DiskView{}
	for _, d := range st.disks {
		v := DiskView{Name: d.Name, Identifier: d.Identifier, Serial: d.Serial, Model: deref(d.Model), Size: deref(d.Size),
			Type: deref(d.Type), Bus: d.Bus, Rotation: d.Rotation, Description: d.Description, Temp: st.temp(d.Name)}
		if v.Type == "" {
			v.Type = "HDD"
		}
		facts := DiskFacts{Type: v.Type, Temp: v.Temp}
		if m, ok := mem[d.Name]; ok {
			v.Pool, v.Group, v.Role = m.pool, m.group, m.role
			v.Status = strings.ToUpper(m.node.Status)
			v.ReadErrors, v.WriteErrors, v.ChecksumErrors = m.node.Stats.ReadErrors, m.node.Stats.WriteErrors, m.node.Stats.ChecksumErrors
			facts.InPool = true
			facts.Status = v.Status
			if m.role == "spare" && (v.Status == "AVAIL" || v.Status == "INUSE") {
				facts.Status = "ONLINE"
			}
			facts.ReadErrors, facts.WriteErrors, facts.CksumErrors = v.ReadErrors, v.WriteErrors, v.ChecksumErrors
		} else if st.bootDisks[d.Name] || (d.Pool != nil && isBootPool(*d.Pool)) {
			v.Pool, v.Role, v.Boot = deref(d.Pool), "boot", true
			if v.Pool == "" {
				v.Pool = "boot-pool"
			}
			facts.InPool = true
		} else if d.Pool != nil && *d.Pool != "" {
			v.Pool, v.Role = *d.Pool, "data"
			facts.InPool = true
		} else if old := st.oldPool(d.Name); old != "" {
			// TrueNAS counts it as in use: importing that pool would need it.
			v.Role, v.OldPool = "old", old
		} else {
			v.Unused = true
		}
		v.Verdict = DiskVerdict(facts)
		out = append(out, v)
	}
	return out
}

func isBootPool(name string) bool { return name == "boot-pool" || name == "freenas-boot" }

func (st *state) unused() []DiskInfo {
	out := []DiskInfo{}
	for _, d := range st.diskViews() {
		if d.Unused {
			out = append(out, DiskInfo{Name: d.Name, Size: d.Size, Type: d.Type})
		}
	}
	return out
}
