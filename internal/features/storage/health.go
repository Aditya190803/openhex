package storage

import (
	"fmt"
	"strings"
	"time"
)

// Health levels, shared by disks and pools.
const (
	LevelGood      = "good"
	LevelAttention = "attention"
	LevelFailing   = "failing"
)

// Verdict is a plain-language judgement of a disk or pool.
type Verdict struct {
	Level   string   `json:"level"`   // good | attention | failing
	Title   string   `json:"title"`   // e.g. "Healthy"
	Reasons []string `json:"reasons"` // why, one sentence each
	Replace bool     `json:"replace"` // the disk should be replaced
}

// DiskFacts is what DiskVerdict looks at.
type DiskFacts struct {
	Type        string   // HDD or SSD
	InPool      bool     // the disk is a member of a pool
	Status      string   // its status in the pool: ONLINE, DEGRADED, FAULTED, UNAVAIL, OFFLINE, REMOVED
	ReadErrors  int64    // read errors ZFS counted
	WriteErrors int64    // write errors ZFS counted
	CksumErrors int64    // checksum errors ZFS counted
	Temp        *float64 // degrees Celsius, nil if unknown
	SMART       string   // last self-test: PASSED, FAILED or "" if unknown
}

// Temperature limits in °C: from warm to hot.
var tempLimits = map[string][2]float64{
	"HDD": {46, 55},
	"SSD": {60, 70},
}

// Errors (read + write) at which a disk counts as failing.
const failingIOErrors = 10

// DiskVerdict decides whether a disk is healthy, needs attention or is failing.
func DiskVerdict(f DiskFacts) Verdict {
	v := Verdict{Level: LevelGood, Reasons: []string{}}
	worse := func(level string) {
		if level == LevelFailing || (level == LevelAttention && v.Level == LevelGood) {
			v.Level = level
		}
	}
	switch strings.ToUpper(f.Status) {
	case "FAULTED":
		worse(LevelFailing)
		v.Replace = true
		v.Reasons = append(v.Reasons, "TrueNAS stopped using this disk because it kept failing.")
	case "UNAVAIL", "REMOVED":
		worse(LevelFailing)
		v.Replace = true
		v.Reasons = append(v.Reasons, "This disk cannot be reached. It may have died or come loose.")
	case "OFFLINE":
		worse(LevelAttention)
		v.Reasons = append(v.Reasons, "This disk was taken offline, so its disk group has less protection.")
	case "DEGRADED":
		worse(LevelAttention)
		v.Reasons = append(v.Reasons, "TrueNAS sees too many errors on this disk.")
	}
	if strings.EqualFold(f.SMART, "FAILED") {
		worse(LevelFailing)
		v.Replace = true
		v.Reasons = append(v.Reasons, "The disk's own self-test failed.")
	}
	if io := f.ReadErrors + f.WriteErrors; io > 0 {
		if io >= failingIOErrors {
			worse(LevelFailing)
			v.Replace = true
			v.Reasons = append(v.Reasons, fmt.Sprintf("%d read or write errors. The disk is wearing out.", io))
		} else {
			worse(LevelAttention)
			v.Reasons = append(v.Reasons, fmt.Sprintf("%d read or write %s. Keep an eye on it.", io, plural(io, "error", "errors")))
		}
	}
	if f.CksumErrors > 0 {
		worse(LevelAttention)
		v.Reasons = append(v.Reasons, fmt.Sprintf("%d damaged %s found and repaired. Often a loose or bad cable.", f.CksumErrors, plural(f.CksumErrors, "block was", "blocks were")))
	}
	if f.Temp != nil && *f.Temp > 0 {
		lim := tempLimits[diskKind(f.Type)]
		switch {
		case *f.Temp >= lim[1]:
			worse(LevelFailing)
			v.Reasons = append(v.Reasons, fmt.Sprintf("Too hot (%.0f °C). Check fans and airflow soon: heat shortens a disk's life.", *f.Temp))
		case *f.Temp >= lim[0]:
			worse(LevelAttention)
			v.Reasons = append(v.Reasons, fmt.Sprintf("Running warm (%.0f °C). Better airflow would help it last longer.", *f.Temp))
		}
	}
	switch {
	case v.Replace:
		v.Title = "Replace this disk"
	case v.Level == LevelFailing:
		v.Title = "Needs action now"
	case v.Level == LevelAttention:
		v.Title = "Needs attention"
	case !f.InPool:
		v.Title = "Healthy, not in use"
	default:
		v.Title = "Healthy"
	}
	return v
}

// PoolFacts is what PoolVerdict looks at.
type PoolFacts struct {
	Status       string // ONLINE, DEGRADED, FAULTED, UNAVAIL, SUSPENDED, OFFLINE
	Size, Used   int64  // bytes
	ScrubErrors  int64  // errors found by the last integrity check
	LastScrub    *time.Time
	ScrubRunning bool
	Resilvering  bool
	DiskProblems []string // one line per disk that is not healthy
	CanStillLose int      // disks that may still fail without data loss (smallest over all groups)
	Now          time.Time
}

// Days without an integrity check before OpenHex mentions it.
const scrubOverdueDays = 45

// PoolVerdict decides whether a pool is healthy, needs attention or is failing.
func PoolVerdict(f PoolFacts) Verdict {
	v := Verdict{Level: LevelGood, Title: "Healthy", Reasons: []string{}}
	worse := func(level string) {
		if level == LevelFailing || (level == LevelAttention && v.Level == LevelGood) {
			v.Level = level
		}
	}
	switch strings.ToUpper(f.Status) {
	case "ONLINE", "":
	case "DEGRADED":
		worse(LevelAttention)
		switch {
		case f.CanStillLose <= 0:
			v.Reasons = append(v.Reasons, "A disk has failed. Your files are still there, but one more failure in the same disk group would lose them. Replace the disk soon.")
		default:
			v.Reasons = append(v.Reasons, fmt.Sprintf("A disk has failed. Your files are safe, and %d more %s fail, but replace it soon.", f.CanStillLose, plural(int64(f.CanStillLose), "disk can", "disks can")))
		}
	default:
		worse(LevelFailing)
		v.Reasons = append(v.Reasons, "The pool is offline: too many disks failed or cannot be reached. Check that all disks are connected.")
	}
	if f.Resilvering {
		v.Reasons = append(v.Reasons, "A replacement disk is being filled in. This can take hours; the pool stays usable.")
	}
	for _, p := range f.DiskProblems {
		worse(LevelAttention)
		v.Reasons = append(v.Reasons, p)
	}
	if f.ScrubErrors > 0 {
		worse(LevelAttention)
		v.Reasons = append(v.Reasons, fmt.Sprintf("The last integrity check found %d %s.", f.ScrubErrors, plural(f.ScrubErrors, "problem", "problems")))
	}
	if f.Size > 0 {
		pct := float64(f.Used) / float64(f.Size) * 100
		switch {
		case pct >= 90:
			worse(LevelAttention)
			v.Reasons = append(v.Reasons, fmt.Sprintf("Almost full (%.0f%% used). Free up space or add disks: a very full pool gets slow.", pct))
		case pct >= 80:
			v.Reasons = append(v.Reasons, fmt.Sprintf("Getting full (%.0f%% used).", pct))
		}
	}
	st := strings.ToUpper(f.Status)
	if !f.ScrubRunning && (st == "ONLINE" || st == "" || st == "DEGRADED") {
		now := f.Now
		if now.IsZero() {
			now = time.Now()
		}
		if f.LastScrub == nil {
			v.Reasons = append(v.Reasons, "No integrity check has run yet.")
		} else if days := int(now.Sub(*f.LastScrub).Hours() / 24); days > scrubOverdueDays {
			worse(LevelAttention)
			v.Reasons = append(v.Reasons, fmt.Sprintf("The last integrity check was %d days ago.", days))
		}
	}
	switch v.Level {
	case LevelFailing:
		v.Title = "Failing"
	case LevelAttention:
		v.Title = "Needs attention"
	}
	return v
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// GroupInfo describes an existing data disk group, for GrowOptions.
type GroupInfo struct {
	Name  string // e.g. raidz1-0, or the disk name for a single-disk group
	Label string // what pool.attach takes as target_vdev: the guid, or the name
	Type  string // STRIPE (single disk), MIRROR, RAIDZ1, RAIDZ2, RAIDZ3
	Sizes []int64
}

// GrowOption is one way to add space or safety to a pool.
type GrowOption struct {
	ID      string   `json:"id"` // add-group | expand | mirror
	Title   string   `json:"title"`
	Explain string   `json:"explain"`
	Disks   []string `json:"disks"`
	Target  string   `json:"target,omitempty"` // group label for expand / mirror
	Group   string   `json:"group,omitempty"`  // group name, for people
	Gain    int64    `json:"gain"`             // extra usable bytes, about
	Warning string   `json:"warning,omitempty"`
}

// GrowOptions lists ways to grow a pool with the given unused disks
// (biggest first is best). Pure, so it can be tested on its own.
func GrowOptions(groups []GroupInfo, unused []DiskInfo) []GrowOption {
	out := []GrowOption{}
	if len(groups) == 0 || len(unused) == 0 {
		return out
	}
	free := append([]DiskInfo(nil), unused...)
	sortBySizeDesc(free)
	g := groups[0]
	width := len(g.Sizes)
	gmin := minSize(g.Sizes)

	// 1. A new disk group just like the existing ones.
	typ := g.Type
	if typ == "STRIPE" || typ == "DISK" {
		typ = "STRIPE"
		width = 1
	}
	if len(free) >= width {
		pick := free[:width]
		var sizes []int64
		var names []string
		for _, d := range pick {
			sizes = append(sizes, d.Size)
			names = append(names, d.Name)
		}
		o := GrowOption{ID: "add-group", Disks: names, Gain: GroupUsable(typ, sizes)}
		if typ == "STRIPE" {
			o.Title = "Add a disk for more space"
			o.Explain = "The new disk adds its whole size to the pool, with no protection."
			o.Warning = "If any disk in this pool fails, all its files are lost."
		} else {
			o.Title = fmt.Sprintf("Add another disk group of %d disks", width)
			o.Explain = fmt.Sprintf("The new disks form a disk group just like the one you have (%s) and add its space at once. A disk group can never be removed again.", typ)
			if minSize(sizes) < gmin {
				o.Warning = "The new disks are smaller than the ones in the pool."
			}
		}
		out = append(out, o)
	}

	for _, grp := range groups {
		gm := minSize(grp.Sizes)
		var fit *DiskInfo
		for i := range free {
			if free[i].Size >= gm {
				fit = &free[i]
			}
		}
		if fit == nil {
			continue
		}
		switch grp.Type {
		case "RAIDZ1", "RAIDZ2", "RAIDZ3":
			out = append(out, GrowOption{ID: "expand", Target: grp.Label, Group: grp.Name, Disks: []string{fit.Name},
				Title: fmt.Sprintf("Widen disk group %s by one disk", grp.Name), Gain: gm,
				Explain: "The disk group gets one disk wider (RAIDZ expansion). TrueNAS spreads the existing files over the new disk in the background, which can take a day or more; the pool stays usable. Files written before keep using slightly more space until they are rewritten."})
		case "STRIPE", "DISK":
			out = append(out, GrowOption{ID: "mirror", Target: grp.Label, Group: grp.Name, Disks: []string{fit.Name},
				Title: fmt.Sprintf("Protect %s with a copy", grp.Name), Gain: 0,
				Explain: "The new disk becomes a mirror of this disk: every file is kept on both, so one of them can fail. This adds no space."})
		}
		if len(out) >= 4 {
			break
		}
	}
	return out
}

func minSize(s []int64) int64 {
	if len(s) == 0 {
		return 0
	}
	m := s[0]
	for _, x := range s {
		if x < m {
			m = x
		}
	}
	return m
}

func sortBySizeDesc(ds []DiskInfo) {
	for i := 1; i < len(ds); i++ {
		for j := i; j > 0 && (ds[j].Size > ds[j-1].Size || ds[j].Size == ds[j-1].Size && ds[j].Name < ds[j-1].Name); j-- {
			ds[j], ds[j-1] = ds[j-1], ds[j]
		}
	}
}
