package system

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Aditya190803/openhex/internal/features/storage"
	"github.com/Aditya190803/openhex/internal/web"
)

// ---- what the home page gets ----

// Home is everything the home page shows, read in one go.
type Home struct {
	Headline    string         `json:"headline"`
	Attention   []Attention    `json:"attention"`
	Facts       Facts          `json:"facts"`
	Pools       []PoolSummary  `json:"pools"`
	SetupNeeded bool           `json:"setup_needed"`
	Disks       *DiskSummary   `json:"disks"`
	Alerts      []AlertView    `json:"alerts"`
	Apps        *Count         `json:"apps"`
	VMs         *Count         `json:"vms"`
	Network     []IfaceSummary `json:"network"`
	Stats       *Stats         `json:"stats"`
	Problems    []string       `json:"problems"` // parts that could not be read
	Updated     time.Time      `json:"updated"`
	UPS         *UPSStatus     `json:"ups"`
}

// Attention is one thing that needs the owner's attention.
type Attention struct {
	Text string `json:"text"`
	Tone string `json:"tone"` // warn | bad
	Link string `json:"link"`
}

// Facts are quick facts about the NAS.
type Facts struct {
	Hostname string  `json:"hostname"`
	Version  string  `json:"version"`
	Uptime   float64 `json:"uptime_seconds"`
	CPU      string  `json:"cpu"`
	Cores    int     `json:"cores"`
	Memory   int64   `json:"memory"`
	Product  string  `json:"product"`
	Maker    string  `json:"manufacturer"`
	TimeZone string  `json:"timezone"`
	ECC      bool    `json:"ecc"`
	Address  string  `json:"address"`
}

// PoolSummary is a pool on the home page.
type PoolSummary struct {
	Name   string          `json:"name"`
	Status string          `json:"status"`
	Size   int64           `json:"size"`
	Used   int64           `json:"used"`
	Free   int64           `json:"free"`
	Health storage.Verdict `json:"health"`
}

// DiskSummary sums up disk temperatures.
type DiskSummary struct {
	Count   int      `json:"count"`
	Warmest string   `json:"warmest"`
	MaxTemp *float64 `json:"max_temp"`
	Level   string   `json:"level"` // good | attention | failing
	Text    string   `json:"text"`
	Warm    []string `json:"warm"` // disks running warm or hot
}

// Count is running/total for apps or VMs.
type Count struct {
	Running int `json:"running"`
	Total   int `json:"total"`
}

// IfaceSummary is one network port on the home page.
type IfaceSummary struct {
	Name      string   `json:"name"`
	Link      bool     `json:"link"`
	Speed     string   `json:"speed"`
	Addresses []string `json:"addresses"`
	DHCP      bool     `json:"dhcp"`
}

// ---- TrueNAS shapes ----

type tnInfo struct {
	Version  string    `json:"version"`
	Hostname string    `json:"hostname"`
	Physmem  int64     `json:"physmem"`
	Model    string    `json:"model"`
	Cores    int       `json:"cores"`
	Loadavg  []float64 `json:"loadavg"`
	Uptime   float64   `json:"uptime_seconds"`
	Product  *string   `json:"system_product"`
	Maker    *string   `json:"system_manufacturer"`
	Serial   *string   `json:"system_serial"`
	TimeZone string    `json:"timezone"`
	ECC      bool      `json:"ecc_memory"`
}

type tnVdev struct {
	Type     string   `json:"type"`
	Status   string   `json:"status"`
	Children []tnVdev `json:"children"`
}

type tnPool struct {
	Name      string `json:"name"`
	Status    string `json:"status"`
	Size      *int64 `json:"size"`
	Allocated *int64 `json:"allocated"`
	Free      *int64 `json:"free"`
	Scan      *struct {
		Function *string         `json:"function"`
		State    *string         `json:"state"`
		Errors   *int64          `json:"errors"`
		EndTime  json.RawMessage `json:"end_time"`
	} `json:"scan"`
	Topology *struct {
		Data []tnVdev `json:"data"`
	} `json:"topology"`
}

type tnIface struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	DHCP    bool     `json:"ipv4_dhcp"`
	Desc    string   `json:"description"`
	Lag     []string `json:"lag_ports"`
	Bridge  []string `json:"bridge_members"`
	Aliases []struct {
		Type    string `json:"type"`
		Address string `json:"address"`
		Netmask any    `json:"netmask"`
	} `json:"aliases"`
	State struct {
		LinkState string `json:"link_state"`
		Media     string `json:"active_media_subtype"`
		MAC       string `json:"link_address"`
		Aliases   []struct {
			Type    string `json:"type"`
			Address string `json:"address"`
			Netmask any    `json:"netmask"`
		} `json:"aliases"`
	} `json:"state"`
}

func (i tnIface) up() bool { return i.State.LinkState == "LINK_STATE_UP" }

func netmaskBits(v any) int {
	switch m := v.(type) {
	case float64:
		return int(m)
	case string:
		if n, err := strconv.Atoi(m); err == nil {
			return n
		}
		// dotted netmask
		parts := strings.Split(m, ".")
		bits := 0
		for _, p := range parts {
			n, _ := strconv.Atoi(p)
			for n > 0 {
				bits += n & 1
				n >>= 1
			}
		}
		return bits
	}
	return 0
}

// ipv4 returns the port's live IPv4 addresses as "a.b.c.d/nn".
func (i tnIface) ipv4() []string {
	out := []string{}
	for _, a := range i.State.Aliases {
		if a.Type == "INET" {
			out = append(out, fmt.Sprintf("%s/%d", a.Address, netmaskBits(a.Netmask)))
		}
	}
	return out
}

// speedWords turns "1000baseT <full-duplex>" into "1 Gb/s".
func speedWords(media string) string {
	m := regexp.MustCompile(`^(\d+)(G?)base`).FindStringSubmatch(media)
	if m == nil {
		return ""
	}
	n, _ := strconv.Atoi(m[1])
	if m[2] == "G" {
		n *= 1000
	}
	switch {
	case n >= 1000 && n%1000 == 0:
		return fmt.Sprintf("%d Gb/s", n/1000)
	case n >= 1000:
		return fmt.Sprintf("%.1f Gb/s", float64(n)/1000)
	}
	return fmt.Sprintf("%d Mb/s", n)
}

// physicalIfaces lists the ports worth showing (no loopback or virtual bridges for apps).
func physicalIfaces(c *web.Ctx) ([]tnIface, error) {
	var all []tnIface
	if err := c.Call("interface.query", &all); err != nil {
		return nil, err
	}
	out := []tnIface{}
	for _, i := range all {
		if i.Type == "" || i.Type == "PHYSICAL" || i.Type == "LINK_AGGREGATION" || i.Type == "VLAN" || i.Type == "BRIDGE" {
			if strings.HasPrefix(i.Name, "veth") || strings.HasPrefix(i.Name, "docker") || strings.HasPrefix(i.Name, "vnet") || strings.HasPrefix(i.Name, "tap") {
				continue
			}
			out = append(out, i)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out, nil
}

// ---- pools ----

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
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			return &t
		}
		return nil
	}
	var n float64
	if json.Unmarshal(raw, &n) == nil && n > 0 {
		t := time.Unix(int64(n), 0).UTC()
		if n > 1e11 {
			t = time.UnixMilli(int64(n)).UTC()
		}
		return &t
	}
	return nil
}

func redundancy(v tnVdev) int {
	t := strings.ToUpper(v.Type)
	switch {
	case t == "MIRROR":
		return len(v.Children) - 1
	case strings.HasPrefix(t, "RAIDZ") || strings.HasPrefix(t, "DRAID"):
		n, err := strconv.Atoi(t[5:6])
		if err != nil {
			return 1
		}
		return n
	}
	return 0
}

func canStillLose(vdevs []tnVdev) int {
	best := -1
	for _, v := range vdevs {
		failed := 0
		for _, ch := range v.Children {
			if s := strings.ToUpper(ch.Status); s != "ONLINE" && s != "" {
				failed++
			}
		}
		if len(v.Children) == 0 && strings.ToUpper(v.Status) != "ONLINE" {
			failed++
		}
		left := redundancy(v) - failed
		if left < 0 {
			left = 0
		}
		if best < 0 || left < best {
			best = left
		}
	}
	if best < 0 {
		return 0
	}
	return best
}

func summarizePool(p tnPool, now time.Time) PoolSummary {
	ps := PoolSummary{Name: p.Name, Status: strings.ToUpper(p.Status)}
	if p.Size != nil {
		ps.Size = *p.Size
	}
	if p.Allocated != nil {
		ps.Used = *p.Allocated
	}
	if p.Free != nil {
		ps.Free = *p.Free
	} else {
		ps.Free = ps.Size - ps.Used
	}
	f := storage.PoolFacts{Status: ps.Status, Size: ps.Size, Used: ps.Used, Now: now}
	if p.Scan != nil {
		fn, st := "", ""
		if p.Scan.Function != nil {
			fn = strings.ToUpper(*p.Scan.Function)
		}
		if p.Scan.State != nil {
			st = strings.ToUpper(*p.Scan.State)
		}
		switch {
		case fn == "SCRUB" && st == "SCANNING":
			f.ScrubRunning = true
		case fn == "RESILVER" && st == "SCANNING":
			f.Resilvering = true
		case fn == "SCRUB" && st == "FINISHED":
			f.LastScrub = parseTime(p.Scan.EndTime)
			if p.Scan.Errors != nil {
				f.ScrubErrors = *p.Scan.Errors
			}
		}
	}
	if p.Topology != nil {
		f.CanStillLose = canStillLose(p.Topology.Data)
	}
	ps.Health = storage.PoolVerdict(f)
	return ps
}

// ---- disks ----

type tnDisk struct {
	Name string  `json:"name"`
	Type *string `json:"type"`
}

func readTemps(c *web.Ctx) (map[string]float64, error) {
	var raw map[string]json.RawMessage
	if err := c.Call("disk.temperatures", &raw); err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for name, r := range raw {
		var f float64
		if json.Unmarshal(r, &f) == nil {
			if f > 0 {
				out[name] = f
			}
			continue
		}
		var withLimits []json.RawMessage
		if json.Unmarshal(r, &withLimits) == nil && len(withLimits) > 0 && json.Unmarshal(withLimits[0], &f) == nil && f > 0 {
			out[name] = f
		}
	}
	return out, nil
}

func summarizeDisks(disks []tnDisk, temps map[string]float64) *DiskSummary {
	ds := &DiskSummary{Count: len(disks), Level: storage.LevelGood, Warm: []string{}}
	var reasons []string
	sort.Slice(disks, func(a, b int) bool { return disks[a].Name < disks[b].Name })
	for _, d := range disks {
		t, ok := temps[d.Name]
		if !ok {
			continue
		}
		if ds.MaxTemp == nil || t > *ds.MaxTemp {
			t := t
			ds.MaxTemp, ds.Warmest = &t, d.Name
		}
		typ := "HDD"
		if d.Type != nil {
			typ = *d.Type
		}
		v := storage.DiskVerdict(storage.DiskFacts{Type: typ, InPool: true, Status: "ONLINE", Temp: &t})
		if v.Level != storage.LevelGood {
			ds.Warm = append(ds.Warm, d.Name)
			if v.Level == storage.LevelFailing || ds.Level == storage.LevelGood {
				ds.Level = v.Level
			}
			if len(v.Reasons) > 0 {
				reasons = append(reasons, "Disk "+d.Name+": "+v.Reasons[0])
			}
		}
	}
	switch {
	case ds.Count == 0:
		ds.Text = "No disks found."
	case ds.MaxTemp == nil:
		ds.Text = fmt.Sprintf("%d %s. TrueNAS does not report their temperatures.", ds.Count, plural(ds.Count, "disk", "disks"))
	case len(ds.Warm) == 0:
		ds.Text = fmt.Sprintf("All %d %s at a comfortable temperature. The warmest is %s at %.0f °C.", ds.Count, plural(ds.Count, "disk is", "disks are"), ds.Warmest, *ds.MaxTemp)
	default:
		ds.Text = strings.Join(reasons, " ")
	}
	return ds
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// ---- apps and VMs ----

// countRunning counts items of a query whose state (at the given dotted path) is RUNNING.
// A method that does not exist on this TrueNAS counts as none.
func countRunning(c *web.Ctx, method string, path ...string) (Count, error) {
	var rows []map[string]any
	if err := c.Call(method, &rows); err != nil {
		if methodMissing(err) {
			return Count{}, nil
		}
		return Count{}, err
	}
	n := Count{Total: len(rows)}
	for _, r := range rows {
		var v any = r
		for _, p := range path {
			m, _ := v.(map[string]any)
			v = m[p]
		}
		if s, _ := v.(string); strings.EqualFold(s, "RUNNING") {
			n.Running++
		}
	}
	return n, nil
}

// ---- alerts ----

// AlertView is an alert in plain words.
type AlertView struct {
	ID        string    `json:"id"`
	Klass     string    `json:"klass"`
	Level     string    `json:"level"`
	Tone      string    `json:"tone"`  // info | warn | bad
	Label     string    `json:"label"` // plain word for the level
	Text      string    `json:"text"`
	When      time.Time `json:"when"`
	Dismissed bool      `json:"dismissed"`
}

var levelRank = map[string]int{"INFO": 0, "NOTICE": 1, "WARNING": 2, "ERROR": 3, "CRITICAL": 4, "ALERT": 5, "EMERGENCY": 6}

func levelWords(level string) (tone, label string) {
	switch levelRank[strings.ToUpper(level)] {
	case 0, 1:
		return "info", "For your information"
	case 2:
		return "warn", "Warning"
	default:
		return "bad", "Problem"
	}
}

func readAlerts(c *web.Ctx) ([]AlertView, error) {
	var raw []struct {
		UUID      string          `json:"uuid"`
		ID        string          `json:"id"`
		Klass     string          `json:"klass"`
		Level     string          `json:"level"`
		Formatted *string         `json:"formatted"`
		Text      string          `json:"text"`
		Dismissed bool            `json:"dismissed"`
		Datetime  json.RawMessage `json:"datetime"`
	}
	if err := c.Call("alert.list", &raw); err != nil {
		return nil, err
	}
	out := []AlertView{}
	for _, a := range raw {
		v := AlertView{ID: a.UUID, Klass: a.Klass, Level: strings.ToUpper(a.Level), Dismissed: a.Dismissed}
		if v.ID == "" {
			v.ID = a.ID
		}
		text := a.Text
		if a.Formatted != nil && *a.Formatted != "" {
			text = *a.Formatted
		}
		v.Text = plainText(text)
		v.Tone, v.Label = levelWords(v.Level)
		if t := parseTime(a.Datetime); t != nil {
			v.When = *t
		}
		out = append(out, v)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Dismissed != out[j].Dismissed {
			return !out[i].Dismissed
		}
		if ri, rj := levelRank[out[i].Level], levelRank[out[j].Level]; ri != rj {
			return ri > rj
		}
		return out[i].When.After(out[j].When)
	})
	return out, nil
}

// Alert classes that repeat what the pool health already says.
var poolAlertClasses = map[string]bool{"VolumeStatus": true, "ZpoolCapacityNotice": true, "ZpoolCapacityWarning": true, "ZpoolCapacityCritical": true, "PoolUSBDisks": false}

// ---- GET /api/home ----

func getHome(c *web.Ctx) (any, error) {
	h := &Home{Pools: []PoolSummary{}, Alerts: []AlertView{}, Network: []IfaceSummary{}, Attention: []Attention{}, Updated: time.Now().UTC()}
	var g group
	var info tnInfo
	infoOK, poolsOK := false, false
	var pools []tnPool
	var disks []tnDisk
	var temps map[string]float64
	var ifaces []tnIface

	g.run("Basic facts about the NAS", func() error {
		if err := c.Call("system.info", &info); err != nil {
			return err
		}
		infoOK = true
		return nil
	})
	g.run("Storage pools", func() error {
		if err := c.Call("pool.query", &pools); err != nil {
			return err
		}
		poolsOK = true
		return nil
	})
	g.run("Disk temperatures", func() error {
		if err := c.Call("disk.query", &disks, []any{}, map[string]any{"select": []string{"name", "type"}}); err != nil {
			return err
		}
		t, err := readTemps(c)
		temps = t
		return err
	})
	g.run("Alerts", func() error {
		a, err := readAlerts(c)
		if err == nil {
			h.Alerts = a
		}
		return err
	})
	g.run("Apps", func() error {
		n, err := countRunning(c, "app.query", "state")
		if err == nil {
			h.Apps = &n
		}
		return err
	})
	g.run("Virtual machines", func() error {
		vms, err := countRunning(c, "vm.query", "status", "state")
		if err != nil {
			return err
		}
		ct, err := countRunning(c, "container.query", "status", "state")
		if err != nil {
			return err
		}
		vms.Running += ct.Running
		vms.Total += ct.Total
		h.VMs = &vms
		return nil
	})
	g.run("Network", func() error {
		var err error
		ifaces, err = physicalIfaces(c)
		return err
	})
	g.run("Live numbers", func() error {
		st, err := readStats(c)
		h.Stats = st
		return err
	})
	g.run("UPS", func() error {
		u, err := upsStatus(c)
		h.UPS = u
		return err
	})
	h.Problems = g.wait()

	if infoOK {
		h.Facts = Facts{Hostname: info.Hostname, Version: shortVersion(info.Version), Uptime: info.Uptime, CPU: info.Model,
			Cores: info.Cores, Memory: info.Physmem, TimeZone: info.TimeZone, ECC: info.ECC}
		if info.Product != nil {
			h.Facts.Product = *info.Product
		}
		if info.Maker != nil {
			h.Facts.Maker = *info.Maker
		}
	}
	now := time.Now()
	for _, p := range pools {
		h.Pools = append(h.Pools, summarizePool(p, now))
	}
	sort.Slice(h.Pools, func(a, b int) bool { return h.Pools[a].Name < h.Pools[b].Name })
	h.SetupNeeded = poolsOK && len(pools) == 0
	if disks != nil {
		h.Disks = summarizeDisks(disks, temps)
	}
	for _, i := range ifaces {
		s := IfaceSummary{Name: i.Name, Link: i.up(), Speed: speedWords(i.State.Media), Addresses: i.ipv4(), DHCP: i.DHCP}
		h.Network = append(h.Network, s)
		if h.Facts.Address == "" && s.Link && len(s.Addresses) > 0 {
			h.Facts.Address = strings.SplitN(s.Addresses[0], "/", 2)[0]
		}
	}

	// What needs attention.
	poolIssue := false
	for _, p := range h.Pools {
		if p.Health.Level == storage.LevelGood {
			continue
		}
		poolIssue = true
		text := fmt.Sprintf("Pool %s: %s.", p.Name, strings.ToLower(p.Health.Title))
		if len(p.Health.Reasons) > 0 {
			text = fmt.Sprintf("Pool %s: %s", p.Name, p.Health.Reasons[0])
		}
		tone := "warn"
		if p.Health.Level == storage.LevelFailing {
			tone = "bad"
		}
		h.Attention = append(h.Attention, Attention{Text: text, Tone: tone, Link: "/storage/pools/" + p.Name})
	}
	if h.Disks != nil {
		for _, name := range h.Disks.Warm {
			tone := "warn"
			if h.Disks.Level == storage.LevelFailing {
				tone = "bad"
			}
			h.Attention = append(h.Attention, Attention{Text: fmt.Sprintf("Disk %s is running hot (%.0f °C).", name, temps[name]), Tone: tone, Link: "/storage/disks/" + name})
		}
	}
	for _, a := range h.Alerts {
		if a.Dismissed || levelRank[a.Level] < levelRank["WARNING"] {
			continue
		}
		if poolIssue && poolAlertClasses[a.Klass] {
			continue
		}
		h.Attention = append(h.Attention, Attention{Text: a.Text, Tone: a.Tone, Link: "/system/alerts"})
	}
	switch n := len(h.Attention); {
	case n == 0 && len(h.Problems) > 0:
		h.Headline = "Some details could not be read"
	case n == 0:
		h.Headline = "Everything looks good"
	case n == 1:
		h.Headline = "1 thing needs your attention"
	default:
		h.Headline = fmt.Sprintf("%d things need your attention", n)
	}
	return h, nil
}

// ---- live numbers ----

// Stats are the live numbers the home page polls.
type Stats struct {
	CPU      *float64  `json:"cpu"`       // percent
	MemUsed  *int64    `json:"mem_used"`  // bytes
	MemTotal int64     `json:"mem_total"` // bytes
	NetIn    *float64  `json:"net_in"`    // bytes per second, all ports
	NetOut   *float64  `json:"net_out"`   // bytes per second, all ports
	Source   string    `json:"source"`    // live | estimate
	At       time.Time `json:"at"`
}

type tnGraph struct {
	Name       string   `json:"name"`
	Identifier *string  `json:"identifier"`
	Legend     []string `json:"legend"`
	Data       [][]any  `json:"data"`
}

// latest averages the last few non-empty values of a graph column.
func (gr tnGraph) latest(column string) *float64 {
	col := -1
	for i, l := range gr.Legend {
		if l == column {
			col = i
		}
	}
	if col < 0 {
		// One value column: take it whatever it is called.
		if len(gr.Legend) == 2 {
			col = 1
		} else {
			return nil
		}
	}
	sum, n := 0.0, 0
	for i := len(gr.Data) - 1; i >= 0 && n < 3; i-- {
		row := gr.Data[i]
		if col >= len(row) || row[col] == nil {
			continue
		}
		f, ok := row[col].(float64)
		if !ok || math.IsNaN(f) {
			continue
		}
		sum += f
		n++
	}
	if n == 0 {
		return nil
	}
	v := sum / float64(n)
	return &v
}

func readStats(c *web.Ctx) (*Stats, error) {
	st := &Stats{At: time.Now().UTC(), Source: "live"}
	var info tnInfo
	var ifaces []tnIface
	var g group
	g.run("info", func() error { return c.Call("system.info", &info) })
	g.run("ifaces", func() error {
		var err error
		ifaces, err = physicalIfaces(c)
		return err
	})
	failed := g.wait()
	if len(failed) == 2 {
		return nil, fmt.Errorf("could not read system facts")
	}
	st.MemTotal = info.Physmem
	graphs := []map[string]any{{"name": "cpu"}, {"name": "memory"}}
	member := map[string]bool{}
	for _, i := range ifaces {
		for _, m := range append(append([]string{}, i.Lag...), i.Bridge...) {
			member[m] = true
		}
	}
	for _, i := range ifaces {
		if i.up() && !member[i.Name] {
			graphs = append(graphs, map[string]any{"name": "interface", "identifier": i.Name})
		}
	}
	end := time.Now().Unix()
	var res []tnGraph
	err := c.Call("reporting.netdata_get_data", &res, graphs, map[string]any{"start": end - 30, "end": end, "aggregate": false})
	if err != nil {
		// Estimate CPU from the load average so the page still shows something.
		st.Source = "estimate"
		if len(info.Loadavg) > 0 && info.Cores > 0 {
			v := math.Min(100, math.Round(info.Loadavg[0]/float64(info.Cores)*1000)/10)
			st.CPU = &v
		}
		return st, nil
	}
	var in, out float64
	haveNet := false
	for _, gr := range res {
		switch gr.Name {
		case "cpu":
			if v := gr.latest("cpu"); v != nil {
				r := math.Round(math.Min(100, math.Max(0, *v))*10) / 10
				st.CPU = &r
			}
		case "memory":
			if v := gr.latest("available"); v != nil && st.MemTotal > 0 {
				used := st.MemTotal - int64(*v)
				if used < 0 {
					used = 0
				}
				st.MemUsed = &used
			}
		case "interface":
			// Kilobits per second -> bytes per second.
			if v := gr.latest("received"); v != nil {
				in += math.Abs(*v) * 1000 / 8
				haveNet = true
			}
			if v := gr.latest("sent"); v != nil {
				out += math.Abs(*v) * 1000 / 8
				haveNet = true
			}
		}
	}
	if haveNet {
		st.NetIn, st.NetOut = &in, &out
	}
	return st, nil
}

func getStats(c *web.Ctx) (any, error) {
	return readStats(c)
}
