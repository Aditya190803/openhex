package backup

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Pure logic for backups: undo-point presets, recognising them again, and
// judging whether a backup plan is healthy. No TrueNAS calls here, so it is
// easy to test.

// Cron is a TrueNAS schedule (pool.snapshottask "schedule").
type Cron struct {
	Minute string `json:"minute"`
	Hour   string `json:"hour"`
	Dom    string `json:"dom"`
	Month  string `json:"month"`
	Dow    string `json:"dow"`
	Begin  string `json:"begin,omitempty"`
	End    string `json:"end,omitempty"`
}

// TaskSpec is one automatic undo-point schedule (a pool.snapshottask).
type TaskSpec struct {
	Label         string `json:"label"`
	NamingSchema  string `json:"naming_schema"`
	LifetimeValue int    `json:"lifetime_value"`
	LifetimeUnit  string `json:"lifetime_unit"`
	Schedule      Cron   `json:"schedule"`
}

// Preset is a named bundle of undo-point schedules.
type Preset struct {
	ID      string     `json:"id"`
	Title   string     `json:"title"`
	Explain string     `json:"explain"`
	Tasks   []TaskSpec `json:"tasks"`
}

// ManagedPrefix marks snapshot schedules that OpenHex made. Others are left alone.
const ManagedPrefix = "openhex-"

const stamp = "%Y-%m-%d_%H-%M"

var (
	every15 = TaskSpec{Label: "Every 15 minutes, kept 1 day", NamingSchema: ManagedPrefix + "15min-" + stamp, LifetimeValue: 1, LifetimeUnit: "DAY",
		Schedule: Cron{Minute: "*/15", Hour: "*", Dom: "*", Month: "*", Dow: "*", Begin: "00:00", End: "23:59"}}
	hourly2d = TaskSpec{Label: "Hourly, kept 2 days", NamingSchema: ManagedPrefix + "hourly-" + stamp, LifetimeValue: 2, LifetimeUnit: "DAY",
		Schedule: Cron{Minute: "00", Hour: "*", Dom: "*", Month: "*", Dow: "*", Begin: "00:00", End: "23:59"}}
	hourly1w = TaskSpec{Label: "Hourly, kept 1 week", NamingSchema: ManagedPrefix + "hourly-" + stamp, LifetimeValue: 1, LifetimeUnit: "WEEK",
		Schedule: hourly2d.Schedule}
	daily2w = TaskSpec{Label: "Daily, kept 2 weeks", NamingSchema: ManagedPrefix + "daily-" + stamp, LifetimeValue: 2, LifetimeUnit: "WEEK",
		Schedule: Cron{Minute: "00", Hour: "0", Dom: "*", Month: "*", Dow: "*", Begin: "00:00", End: "23:59"}}
	daily4w  = TaskSpec{Label: "Daily, kept 4 weeks", NamingSchema: daily2w.NamingSchema, LifetimeValue: 4, LifetimeUnit: "WEEK", Schedule: daily2w.Schedule}
	daily3mo = TaskSpec{Label: "Daily, kept 3 months", NamingSchema: daily2w.NamingSchema, LifetimeValue: 3, LifetimeUnit: "MONTH", Schedule: daily2w.Schedule}
)

// Presets lists the choices offered for automatic undo points, gentlest first.
func Presets() []Preset {
	return []Preset{
		{ID: "off", Title: "Off", Explain: "No automatic undo points. You can still make one by hand.", Tasks: nil},
		{ID: "light", Title: "Daily, kept 2 weeks", Explain: "One undo point every night. Uses very little space.",
			Tasks: []TaskSpec{daily2w}},
		{ID: "standard", Title: "Hourly, kept 2 days + daily, kept 4 weeks", Explain: "Recommended. Undo a mistake from this morning, or get back a file from last month.",
			Tasks: []TaskSpec{hourly2d, daily4w}},
		{ID: "careful", Title: "Every 15 minutes for a day, hourly for a week, daily for 3 months", Explain: "For folders that change a lot, such as work documents. Uses more space.",
			Tasks: []TaskSpec{every15, hourly1w, daily3mo}},
	}
}

// PresetByID returns the preset with that id.
func PresetByID(id string) (Preset, bool) {
	for _, p := range Presets() {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// PresetTasks maps a preset to the pool.snapshottask.create payloads for one folder.
// Every schedule snapshots child folders too (recursive), so a pool-wide setting
// covers every shared folder in the pool.
func PresetTasks(presetID, dataset string) ([]map[string]any, error) {
	p, ok := PresetByID(presetID)
	if !ok {
		return nil, fmt.Errorf("unknown preset %q", presetID)
	}
	out := []map[string]any{}
	for _, t := range p.Tasks {
		out = append(out, map[string]any{
			"dataset":        dataset,
			"recursive":      true,
			"exclude":        []string{},
			"lifetime_value": t.LifetimeValue,
			"lifetime_unit":  t.LifetimeUnit,
			"naming_schema":  t.NamingSchema,
			"allow_empty":    true,
			"enabled":        true,
			"schedule": map[string]any{
				"minute": t.Schedule.Minute, "hour": t.Schedule.Hour, "dom": t.Schedule.Dom,
				"month": t.Schedule.Month, "dow": t.Schedule.Dow, "begin": t.Schedule.Begin, "end": t.Schedule.End,
			},
		})
	}
	return out, nil
}

// SnapTask is the part of a pool.snapshottask entry OpenHex reads.
type SnapTask struct {
	ID            int      `json:"id"`
	Dataset       string   `json:"dataset"`
	Recursive     bool     `json:"recursive"`
	Exclude       []string `json:"exclude"`
	LifetimeValue int      `json:"lifetime_value"`
	LifetimeUnit  string   `json:"lifetime_unit"`
	NamingSchema  string   `json:"naming_schema"`
	Enabled       bool     `json:"enabled"`
	Schedule      Cron     `json:"schedule"`
}

// Managed reports whether OpenHex made this schedule.
func (t SnapTask) Managed() bool { return strings.HasPrefix(t.NamingSchema, ManagedPrefix) }

// Covers reports whether the task takes undo points of the dataset.
func (t SnapTask) Covers(dataset string) bool {
	if t.Dataset == dataset {
		return true
	}
	if !t.Recursive || !strings.HasPrefix(dataset, t.Dataset+"/") {
		return false
	}
	for _, ex := range t.Exclude {
		if dataset == ex || strings.HasPrefix(dataset, ex+"/") {
			return false
		}
	}
	return true
}

// Describe says in plain words what a schedule does, such as "Hourly, kept 2 days".
func (t SnapTask) Describe() string {
	every := describeCron(t.Schedule)
	unit := strings.ToLower(t.LifetimeUnit)
	if t.LifetimeValue != 1 {
		unit += "s"
	}
	return fmt.Sprintf("%s, kept %d %s", every, t.LifetimeValue, unit)
}

func describeCron(c Cron) string {
	switch {
	case strings.HasPrefix(c.Minute, "*/") && c.Hour == "*":
		return "Every " + strings.TrimPrefix(c.Minute, "*/") + " minutes"
	case c.Minute == "*":
		return "Every minute"
	case c.Hour == "*" && c.Dom == "*" && c.Dow == "*":
		return "Hourly"
	case c.Dom == "*" && c.Dow == "*" && !strings.ContainsAny(c.Hour, "*/,-"):
		return "Daily"
	case c.Dom == "*" && c.Dow != "*":
		return "Weekly"
	case c.Dom != "*":
		return "Monthly"
	}
	return "On a custom schedule"
}

func sameSpec(t SnapTask, s TaskSpec) bool {
	return t.NamingSchema == s.NamingSchema && t.LifetimeValue == s.LifetimeValue &&
		strings.EqualFold(t.LifetimeUnit, s.LifetimeUnit) && t.Schedule.Minute == s.Schedule.Minute &&
		strings.TrimLeft(t.Schedule.Hour, "0") == strings.TrimLeft(s.Schedule.Hour, "0") &&
		t.Schedule.Dom == s.Schedule.Dom && t.Schedule.Dow == s.Schedule.Dow
}

// MatchPreset finds which preset a folder's own OpenHex schedules are.
// It returns "off" when there are none and "custom" when they match no preset.
func MatchPreset(tasks []SnapTask) string {
	if len(tasks) == 0 {
		return "off"
	}
	for _, p := range Presets() {
		if len(p.Tasks) != len(tasks) {
			continue
		}
		used := make([]bool, len(tasks))
		all := true
		for _, s := range p.Tasks {
			found := false
			for i, t := range tasks {
				if !used[i] && sameSpec(t, s) {
					used[i], found = true, true
					break
				}
			}
			if !found {
				all = false
				break
			}
		}
		if all {
			return p.ID
		}
	}
	return "custom"
}

// ---- plan health ----

// StaleAfter is how old the last good backup may get before OpenHex warns.
const StaleAfter = 72 * time.Hour

// Health is a plain verdict on a backup plan.
type Health struct {
	Level   string `json:"level"` // ok, warn, bad, off, new, running
	Title   string `json:"title"`
	Warning string `json:"warning,omitempty"`
	Stale   bool   `json:"stale"`
}

// PlanHealth judges a plan from its state. kind is buddy, local, restore or import.
// lastGood is the last time a run finished well (zero if never).
func PlanHealth(now time.Time, kind string, enabled bool, state, errText string, lastGood time.Time) Health {
	running := state == "RUNNING" || state == "WAITING"
	if running {
		return Health{Level: "running", Title: "Copying now"}
	}
	oneOff := kind == "restore" || kind == "import"
	if !enabled && !oneOff {
		return Health{Level: "off", Title: "Paused", Warning: "This plan is paused, so nothing is being copied. Resume it to protect your files again."}
	}
	if lastGood.IsZero() {
		if state == "ERROR" {
			return Health{Level: "bad", Title: "Has not worked yet", Warning: errSentence(errText)}
		}
		if oneOff {
			return Health{Level: "new", Title: "Not run yet"}
		}
		return Health{Level: "new", Title: "Waiting for its first run"}
	}
	if oneOff {
		if state == "ERROR" {
			return Health{Level: "bad", Title: "The last copy failed", Warning: errSentence(errText)}
		}
		return Health{Level: "ok", Title: "Copied"}
	}
	if age := now.Sub(lastGood); age > StaleAfter {
		days := int(age.Hours() / 24)
		w := fmt.Sprintf("The last good backup was %d days ago.", days)
		switch kind {
		case "buddy":
			w += " Your buddy's box may be off or unreachable. Ask them to check it is on and connected."
		case "local":
			w += " The backup disk may be disconnected or full."
		}
		if errText != "" {
			w += " TrueNAS said: " + errSentence(errText)
		}
		return Health{Level: "bad", Title: "Backup is out of date", Warning: w, Stale: true}
	}
	if state == "ERROR" {
		return Health{Level: "warn", Title: "The last try failed", Warning: errSentence(errText) + " Your older backups are still there; TrueNAS tries again at the next scheduled time."}
	}
	return Health{Level: "ok", Title: "Up to date"}
}

func errSentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "TrueNAS did not say why."
	}
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

var stampRE = regexp.MustCompile(`(\d{4}-\d{2}-\d{2})_(\d{2})-(\d{2})(?:-(\d{2}))?`)

// SnapshotTime reads the time out of a snapshot name such as
// "tank/Photos@openhex-daily-2026-12-14_00-00". It returns zero if there is none.
func SnapshotTime(name string) time.Time {
	if i := strings.Index(name, "@"); i >= 0 {
		name = name[i+1:]
	}
	m := stampRE.FindStringSubmatch(name)
	if m == nil {
		return time.Time{}
	}
	sec := m[4]
	if sec == "" {
		sec = "00"
	}
	t, err := time.Parse("2006-01-02 15:04:05", fmt.Sprintf("%s %s:%s:%s", m[1], m[2], m[3], sec))
	if err != nil {
		return time.Time{}
	}
	return t
}

// ---- names ----

var hostCleanRE = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

// SafeName turns a host or folder name into something usable as a ZFS name part.
func SafeName(s string) string {
	s = hostCleanRE.ReplaceAllString(strings.TrimSpace(s), "-")
	s = strings.Trim(s, "-.")
	if s == "" {
		return "nas"
	}
	if len(s) > 60 {
		s = s[:60]
	}
	return s
}

// FolderNameOK checks a new shared folder name (one path part).
func FolderNameOK(name string) string {
	switch {
	case strings.TrimSpace(name) == "":
		return "Give the new folder a name."
	case len(name) > 200:
		return "Keep the folder name shorter."
	case strings.ContainsAny(name, "/@#%\\"):
		return "Use letters, numbers, spaces and _ . - : only (no / @ # %)."
	case !folderRE.MatchString(name):
		return "Use letters, numbers, spaces and _ . - : only."
	}
	return ""
}

var folderRE = regexp.MustCompile(`^[A-Za-z0-9_.: -]+$`)

// UniqueName returns base, or base-2, base-3, ... whichever is not taken.
func UniqueName(base string, taken func(string) bool) string {
	if !taken(base) {
		return base
	}
	for i := 2; ; i++ {
		n := fmt.Sprintf("%s-%d", base, i)
		if !taken(n) {
			return n
		}
	}
}

// SortStrings is a small helper for stable output.
func sortStrings(s []string) []string { sort.Strings(s); return s }
