package storage

import (
	"fmt"
	"sort"
	"strings"
)

// DiskInfo is what the layout recommender needs to know about a disk.
type DiskInfo struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Type string `json:"type"` // HDD or SSD
}

// VdevSpec is one disk group as pool.create and pool.update take it.
type VdevSpec struct {
	Type  string   `json:"type"`
	Disks []string `json:"disks"`
}

// LayoutOption is one way to arrange the chosen disks.
type LayoutOption struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Summary     string     `json:"summary"`
	Protection  string     `json:"protection"`
	Vdevs       []VdevSpec `json:"vdevs"`
	Spares      []string   `json:"spares"`
	Usable      int64      `json:"usable"`
	Raw         int64      `json:"raw"`
	CanFail     int        `json:"can_fail"`     // any this many disks may fail with no data loss
	CanFailBest int        `json:"can_fail_max"` // at most this many, if they are in different groups
	Recommended bool       `json:"recommended"`
	Warning     string     `json:"warning,omitempty"`
}

// LayoutAdvice is the recommender's answer.
type LayoutAdvice struct {
	Options  []LayoutOption `json:"options"`
	Warnings []string       `json:"warnings"`
}

// Widest disk group the recommender builds before it splits a set into several groups.
const maxGroupWidth = 12

// minWidth is the fewest disks each group type needs.
var minWidth = map[string]int{"STRIPE": 1, "MIRROR": 2, "RAIDZ1": 3, "RAIDZ2": 4, "RAIDZ3": 5}

// parity is how many disks in one group may fail.
func parity(typ string, width int) int {
	switch typ {
	case "MIRROR":
		return width - 1
	case "RAIDZ1":
		return 1
	case "RAIDZ2":
		return 2
	case "RAIDZ3":
		return 3
	}
	return 0
}

// GroupUsable is the usable space of one disk group, before ZFS overhead.
func GroupUsable(typ string, sizes []int64) int64 {
	if len(sizes) == 0 {
		return 0
	}
	min := sizes[0]
	var sum int64
	for _, s := range sizes {
		sum += s
		if s < min {
			min = s
		}
	}
	if typ == "STRIPE" || typ == "DISK" {
		return sum
	}
	data := len(sizes) - parity(typ, len(sizes))
	if typ == "MIRROR" {
		data = 1
	}
	if data < 0 {
		data = 0
	}
	return min * int64(data)
}

// Recommend suggests two or three ways to arrange disks into a new pool,
// best first. It is a pure function so it can be tested on its own.
func Recommend(disks []DiskInfo) LayoutAdvice {
	adv := LayoutAdvice{Options: []LayoutOption{}, Warnings: []string{}}
	n := len(disks)
	if n == 0 {
		return adv
	}
	// Biggest first, so groups hold disks of similar size.
	ds := append([]DiskInfo(nil), disks...)
	sort.SliceStable(ds, func(i, j int) bool {
		if ds[i].Size != ds[j].Size {
			return ds[i].Size > ds[j].Size
		}
		return ds[i].Name < ds[j].Name
	})
	adv.Warnings = append(adv.Warnings, mixWarnings(ds)...)

	add := func(o LayoutOption, ok bool) {
		if ok {
			adv.Options = append(adv.Options, o)
		}
	}
	switch {
	case n == 1:
		add(build(ds, "STRIPE", 1, 0), true)
	case n == 2:
		add(build(ds, "MIRROR", 2, 0), true)
		add(build(ds, "STRIPE", 1, 0), true)
	case n == 3:
		add(build(ds, "RAIDZ1", 3, 0), true)
		add(build(ds, "MIRROR", 3, 0), true)
		add(build(ds, "STRIPE", 1, 0), true)
	case n == 4:
		add(build(ds, "RAIDZ1", 4, 0), true)
		add(build(ds, "MIRROR", 2, 0), true)
		add(build(ds, "RAIDZ2", 4, 0), true)
	default:
		add(splitRaidz(ds, "RAIDZ2", maxGroupWidth, 10))
		add(splitRaidz(ds, "RAIDZ1", 8, 6))
		spares := n % 2
		add(build(ds, "MIRROR", 2, spares), true)
	}
	if len(adv.Options) > 0 {
		adv.Options[0].Recommended = true
	}
	return adv
}

// splitRaidz builds RAIDZ groups no wider than max. Wider sets are split
// into equal groups of about `target` disks; leftovers become spares.
func splitRaidz(ds []DiskInfo, typ string, max, target int) (LayoutOption, bool) {
	n := len(ds)
	groups := 1
	if n > max {
		groups = (n + target - 1) / target
	}
	width := n / groups
	if width < minWidth[typ] {
		return LayoutOption{}, false
	}
	return build(ds, typ, width, n-groups*width), true
}

// build makes an option of groups `width` wide, keeping the smallest
// `spares` disks as hot spares. STRIPE puts every disk in one stripe.
func build(ds []DiskInfo, typ string, width, spares int) LayoutOption {
	use := ds[:len(ds)-spares]
	o := LayoutOption{ID: strings.ToLower(typ), Vdevs: []VdevSpec{}, Spares: []string{}}
	for _, d := range ds[len(ds)-spares:] {
		o.Spares = append(o.Spares, d.Name)
	}
	for _, d := range ds {
		o.Raw += d.Size
	}
	if typ == "STRIPE" {
		width = len(use)
	}
	for i := 0; i+width <= len(use); i += width {
		g := VdevSpec{Type: typ}
		var sizes []int64
		for _, d := range use[i : i+width] {
			g.Disks = append(g.Disks, d.Name)
			sizes = append(sizes, d.Size)
		}
		o.Vdevs = append(o.Vdevs, g)
		o.Usable += GroupUsable(typ, sizes)
	}
	groups := len(o.Vdevs)
	per := parity(typ, width)
	o.CanFail = per
	o.CanFailBest = per * groups
	if typ == "MIRROR" && width == 2 && groups > 1 {
		o.ID = "mirrors"
	}
	if typ == "MIRROR" && width > 2 {
		o.ID = fmt.Sprintf("mirror%d", width)
	}
	plural := func(k int, one, many string) string {
		if k == 1 {
			return one
		}
		return fmt.Sprintf(many, k)
	}
	switch typ {
	case "STRIPE":
		o.Title = "No protection (all space)"
		if len(use) == 1 {
			o.Title = "Single disk"
		}
		o.Summary = "Uses every byte of every disk."
		o.Protection = "No protection: if any disk fails, everything on this pool is lost."
		o.Warning = "If a disk fails, all files on this pool are lost. Keep a backup somewhere else."
	case "MIRROR":
		if groups == 1 {
			o.Title = "Mirror"
			o.Summary = fmt.Sprintf("Every file is kept on all %d disks.", width)
			o.Protection = plural(per, "1 disk can fail without losing anything.", "Any %d disks can fail without losing anything.")
		} else {
			o.Title = "Mirrored pairs"
			o.Summary = fmt.Sprintf("%d pairs of disks; each file is kept on both disks of a pair. Fast, and easy to grow two disks at a time.", groups)
			o.Protection = fmt.Sprintf("1 disk in each pair can fail (up to %d in total) without losing anything. If both disks of one pair fail, everything is lost.", groups)
		}
	default:
		p := parity(typ, width)
		if groups == 1 {
			o.Title = fmt.Sprintf("Protected against %s", plural(p, "1 failed disk", "%d failed disks"))
			o.Summary = fmt.Sprintf("One disk group of %d disks (%s). Good balance of space and safety.", width, typ)
			o.Protection = plural(p, "Any 1 disk can fail without losing anything.", "Any %d disks can fail without losing anything.")
		} else {
			o.Title = fmt.Sprintf("Protected against %s per group", plural(p, "1 failed disk", "%d failed disks"))
			o.Summary = fmt.Sprintf("%d disk groups of %d disks each (%s). Wide sets are split so repairs stay quick.", groups, width, typ)
			o.Protection = fmt.Sprintf("Any %d disks can fail without losing anything (up to %d if they are in different groups).", p, p*groups)
		}
	}
	if len(o.Spares) > 0 {
		o.Summary += " " + plural(len(o.Spares), "1 disk is kept as a spare that takes over when a disk fails.", "%d disks are kept as spares that take over when a disk fails.")
	}
	return o
}

// mixWarnings explains problems with the chosen set of disks.
func mixWarnings(ds []DiskInfo) []string {
	var out []string
	kinds := map[string]int{}
	sizes := map[int64]bool{}
	for _, d := range ds {
		kinds[diskKind(d.Type)]++
		sizes[d.Size] = true
	}
	if kinds["SSD"] > 0 && kinds["HDD"] > 0 {
		out = append(out, "You picked both SSDs and hard drives. A pool runs at the speed of its slowest disks, so the SSDs would be wasted. Consider a separate pool for the SSDs.")
	}
	if len(sizes) > 1 {
		out = append(out, "The disks have different sizes. In each disk group every disk only counts as big as the smallest one, so some space goes unused.")
	}
	return out
}

func diskKind(t string) string {
	if strings.EqualFold(t, "SSD") {
		return "SSD"
	}
	return "HDD"
}

// DefaultSelection picks the unused disks the setup wizard starts with:
// every unused disk of the kind (HDD or SSD) that gives the most space.
func DefaultSelection(disks []DiskInfo) []string {
	total := map[string]int64{}
	count := map[string]int{}
	for _, d := range disks {
		total[diskKind(d.Type)] += d.Size
		count[diskKind(d.Type)]++
	}
	kind := "HDD"
	if count["HDD"] == 0 || (count["SSD"] > count["HDD"]) || (count["SSD"] == count["HDD"] && total["SSD"] > total["HDD"]) {
		kind = "SSD"
	}
	out := []string{}
	for _, d := range disks {
		if diskKind(d.Type) == kind {
			out = append(out, d.Name)
		}
	}
	return out
}
