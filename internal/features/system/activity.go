package system

// Activity centre: one timeline of what happened on the NAS, merged from
// TrueNAS alerts (dismissed ones become the archive), finished and failed
// jobs (core.get_jobs), the audit log where TrueNAS has one (audit.query,
// 25.04 and later) and updates that are available (TrueNAS raises those as
// alerts). Every item is said in plain words; method names never show.
//
// Item ids start with the item's time in milliseconds, zero padded, so ids
// sort by time. "Read up to an id" is then a plain comparison, and that one
// id is all OpenHex stores per person: in the NAS's own per-user attributes
// (auth.set_attribute, shown by auth.me) when TrueNAS allows it, otherwise in
// memory for as long as OpenHex runs.

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Aditya190803/openhex/internal/web"
)

// ActivityItem is one thing that happened.
type ActivityItem struct {
	ID       string    `json:"id"`
	Time     time.Time `json:"time"`
	Kind     string    `json:"kind"` // alert | job | update | login | change | app | storage | backup
	Tone     string    `json:"tone"` // ok | warn | bad | info
	Title    string    `json:"title"`
	Text     string    `json:"text"`
	Link     *string   `json:"link"`
	Unread   bool      `json:"unread"`
	Source   string    `json:"source"`            // alert | job | audit
	Details  string    `json:"details,omitempty"` // TrueNAS's own words, when they differ from the title
	AlertID  string    `json:"alert_id,omitempty"`
	Open     bool      `json:"open,omitempty"`     // an alert that is still open
	Archived bool      `json:"archived,omitempty"` // a dismissed alert
}

// Activity is the answer to GET /api/activity.
type Activity struct {
	Items    []ActivityItem `json:"items"`
	More     bool           `json:"more"`
	Archived []ActivityItem `json:"archived"` // dismissed alerts, on the first page only
	Unread   int            `json:"unread"`
	Problems []string       `json:"problems"`
}

// ActivitySummary is the answer to GET /api/activity/summary.
type ActivitySummary struct {
	Unread int           `json:"unread"`
	Latest *ActivityItem `json:"latest"`
}

func init() {
	web.Handle("GET /api/activity", getActivity)
	web.Handle("GET /api/activity/summary", getActivitySummary)
	web.Handle("POST /api/activity/read", postActivityRead)
}

// ---- where read marks live ----

// ReadAttribute is the per-user TrueNAS attribute holding the read mark.
const ReadAttribute = "openhex.activity.read"

// unreadWindow: without a read mark, things older than this count as read,
// so a first visit is not a wall of unread items.
const unreadWindow = 24 * time.Hour

var readMarks = struct {
	sync.Mutex
	m map[string]string
}{m: map[string]string{}}

func readMark(c *web.Ctx) string {
	readMarks.Lock()
	mark := readMarks.m[c.User]
	readMarks.Unlock()
	var me struct {
		Attributes map[string]any `json:"attributes"`
	}
	if c.Call("auth.me", &me) == nil {
		if v, ok := me.Attributes[ReadAttribute].(string); ok && v > mark {
			mark = v
		}
	}
	if mark == "" {
		mark = idPrefix(time.Now().Add(-unreadWindow))
	}
	return mark
}

func setReadMark(c *web.Ctx, id string) {
	readMarks.Lock()
	if id > readMarks.m[c.User] {
		readMarks.m[c.User] = id
	}
	readMarks.Unlock()
	// Best effort: older TrueNAS (or the stand-in) may not keep attributes.
	_ = c.Call("auth.set_attribute", nil, ReadAttribute, id)
}

func idPrefix(t time.Time) string { return fmt.Sprintf("%013d", t.UnixMilli()) }

func itemID(t time.Time, source, key string) string {
	return idPrefix(t) + "." + source + "." + key
}

func strp(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// ---- jobs in plain words ----

// jobWord says what a finished job did. %s is the thing's name.
type jobWord struct {
	kind, ok, fail, link string
	named                string // used when the name is not known
}

var jobWords = map[string]jobWord{
	"pool.create":             {"storage", "Storage pool %s was created", "Creating storage pool %s failed", "/storage/pools/%s", "a storage pool"},
	"pool.update":             {"storage", "Pool %s was changed", "Changing pool %s failed", "/storage/pools/%s", "a storage pool"},
	"pool.export":             {"storage", "Pool %s was disconnected", "Disconnecting pool %s failed", "/storage", "a storage pool"},
	"pool.import_pool":        {"storage", "A storage pool was connected", "Connecting a storage pool failed", "/storage", ""},
	"pool.replace":            {"storage", "A disk in pool %s was replaced", "Replacing a disk in pool %s failed", "/storage/pools/%s", "a storage pool"},
	"pool.attach":             {"storage", "A disk was added to pool %s", "Adding a disk to pool %s failed", "/storage/pools/%s", "a storage pool"},
	"pool.remove":             {"storage", "A disk was taken out of pool %s", "Taking a disk out of pool %s failed", "/storage/pools/%s", "a storage pool"},
	"pool.expand":             {"storage", "Pool %s grew to use its bigger disks", "Growing pool %s failed", "/storage/pools/%s", "a storage pool"},
	"pool.scrub.scrub":        {"storage", "Pool %s finished its health check", "The health check of pool %s failed", "/storage/pools/%s", "a storage pool"},
	"pool.scrub":              {"storage", "Pool %s finished its health check", "The health check of pool %s failed", "/storage/pools/%s", "a storage pool"},
	"zpool.scrub.run":         {"storage", "Pool %s finished its health check", "The health check of pool %s failed", "/storage/pools/%s", "a storage pool"},
	"disk.wipe":               {"storage", "Disk %s was wiped", "Wiping disk %s failed", "/storage/disks/%s", "a disk"},
	"app.create":              {"app", "App %s was installed", "Installing app %s failed", "/apps/installed/%s", "an app"},
	"app.update":              {"app", "The settings of app %s were changed", "Changing the settings of app %s failed", "/apps/installed/%s", "an app"},
	"app.upgrade":             {"app", "App %s was updated", "Updating app %s failed", "/apps/installed/%s", "an app"},
	"app.delete":              {"app", "App %s was removed", "Removing app %s failed", "/apps", "an app"},
	"app.redeploy":            {"app", "App %s was restarted", "Restarting app %s failed", "/apps/installed/%s", "an app"},
	"app.rollback":            {"app", "App %s went back to its earlier version", "Taking app %s back to its earlier version failed", "/apps/installed/%s", "an app"},
	"docker.update":           {"app", "The place where apps are kept was set up", "Setting up where apps are kept failed", "/apps", ""},
	"replication.run":         {"backup", "Backup plan %s ran", "Backup plan %s failed", "/backup", "a backup plan"},
	"replication.run_onetime": {"backup", "A one-time backup finished", "A one-time backup failed", "/backup", ""},
	"cloudsync.sync":          {"backup", "Cloud backup %s ran", "Cloud backup %s failed", "/backup", "a cloud backup"},
	"cloud_backup.sync":       {"backup", "Cloud backup %s ran", "Cloud backup %s failed", "/backup", "a cloud backup"},
	"rsynctask.run":           {"backup", "Folder copy %s ran", "Folder copy %s failed", "/backup", "a folder copy"},
	"update.download":         {"update", "A TrueNAS update was downloaded and is ready to install", "Downloading a TrueNAS update failed", "/system/updates", ""},
	"update.run":              {"update", "TrueNAS was updated", "Installing a TrueNAS update failed", "/system/updates", ""},
	"update.update":           {"update", "TrueNAS was updated", "Installing a TrueNAS update failed", "/system/updates", ""},
	"update.file":             {"update", "TrueNAS was updated from a file", "Updating TrueNAS from a file failed", "/system/updates", ""},
	"config.upload":           {"change", "Settings were restored from a backup file", "Restoring settings from a backup file failed", "/system/backup", ""},
	"boot.attach":             {"storage", "A disk was added to the system disk (boot pool)", "Adding a disk to the system disk failed", "/storage", ""},
	"boot.replace":            {"storage", "A system disk (boot pool) was replaced", "Replacing a system disk failed", "/storage", ""},
}

// backupLookups maps a backup job method to the query that names its plans.
var backupLookups = map[string]string{
	"replication.run": "replication.query", "cloudsync.sync": "cloudsync.query",
	"cloud_backup.sync": "cloud_backup.query", "rsynctask.run": "rsynctask.query",
}

type tnJob struct {
	ID           int64           `json:"id"`
	Method       string          `json:"method"`
	State        string          `json:"state"`
	Arguments    []any           `json:"arguments"`
	Error        *string         `json:"error"`
	TimeStarted  json.RawMessage `json:"time_started"`
	TimeFinished json.RawMessage `json:"time_finished"`
}

// jobName finds the name of the thing a job worked on in its arguments.
func jobName(args []any) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	switch v := args[0].(type) {
	case string:
		return v, true
	case float64:
		return strconv.FormatInt(int64(v), 10), false // an id, to look up
	case map[string]any:
		for _, k := range []string{"name", "app_name", "pool_name", "id"} {
			if s, ok := v[k].(string); ok && s != "" {
				return s, true
			}
		}
	}
	return "", false
}

// JobItem turns a finished job into an activity item; ok is false for jobs
// that are not worth showing (internal work, downloads, running jobs).
func JobItem(j tnJob, names map[string]string) (ActivityItem, bool) {
	w, known := jobWords[j.Method]
	if !known || (j.State != "SUCCESS" && j.State != "FAILED") {
		return ActivityItem{}, false
	}
	when := parseTime(j.TimeFinished)
	if when == nil {
		when = parseTime(j.TimeStarted)
	}
	if when == nil {
		return ActivityItem{}, false
	}
	name, isName := jobName(j.Arguments)
	if !isName && name != "" {
		name = names[j.Method+":"+name]
	}
	if scrubStopped(j) {
		// A STOP or PAUSE job ends as soon as the check is stopped.
		w.ok, w.fail = "The health check of pool %s was stopped", "Stopping the health check of pool %s failed"
	}
	pattern := w.ok
	tone := "ok"
	if j.State == "FAILED" {
		pattern, tone = w.fail, "bad"
	}
	title, link := pattern, w.link
	if strings.Contains(pattern, "%s") {
		if name != "" {
			title = fmt.Sprintf(pattern, name)
		} else {
			title = generic(pattern, w.named)
		}
	}
	if strings.Contains(link, "%s") {
		if name != "" {
			link = fmt.Sprintf(link, name)
		} else {
			link = link[:strings.Index(link, "%s")]
			link = strings.TrimRight(link, "/")
			if i := strings.LastIndex(link, "/"); i > 0 && (strings.HasSuffix(link, "/pools") || strings.HasSuffix(link, "/disks") || strings.HasSuffix(link, "/installed")) {
				link = link[:i]
			}
		}
	}
	it := ActivityItem{ID: itemID(*when, "job", strconv.FormatInt(j.ID, 10)), Time: *when, Kind: w.kind, Tone: tone,
		Title: title + ".", Link: strp(link), Source: "job"}
	if j.State == "FAILED" && j.Error != nil {
		it.Text = cleanText(web.Friendly(firstLine(*j.Error)))
		it.Details = plainText(*j.Error)
		if it.Details == it.Text {
			it.Details = ""
		}
	}
	return it, true
}

// scrubStopped says whether an integrity-check job stopped or paused a
// check instead of running one: pool.scrub (25.10) takes [pool id, action],
// pool.scrub.scrub [pool name, action], zpool.scrub.run (27) {action}.
func scrubStopped(j tnJob) bool {
	var action string
	switch j.Method {
	case "pool.scrub", "pool.scrub.scrub":
		if len(j.Arguments) > 1 {
			action, _ = j.Arguments[1].(string)
		}
	case "zpool.scrub.run":
		if len(j.Arguments) > 0 {
			if m, ok := j.Arguments[0].(map[string]any); ok {
				action, _ = m["action"].(string)
			}
		}
	}
	switch strings.ToUpper(action) {
	case "STOP", "PAUSE", "CANCEL":
		return true
	}
	return false
}

// generic fills a sentence for an unnamed thing: "App %s was installed"
// becomes "An app was installed"; "Installing app %s failed" becomes
// "Installing an app failed".
func generic(pattern, named string) string {
	if named == "" {
		named = "something"
	}
	i := strings.Index(pattern, "%s")
	inNamed := map[string]bool{}
	for _, w := range strings.Fields(strings.ToLower(named)) {
		inNamed[w] = true
	}
	// Drop the nouns before %s that the generic name already says.
	words := strings.Fields(pattern[:i])
	for len(words) > 0 && inNamed[strings.ToLower(words[len(words)-1])] {
		words = words[:len(words)-1]
	}
	out := strings.TrimSpace(strings.Join(append(words, named), " ") + pattern[i+2:])
	return strings.ToUpper(out[:1]) + out[1:]
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i > 0 {
		s = s[:i]
	}
	return s
}

func readJobs(c *web.Ctx) ([]ActivityItem, error) {
	var jobs []tnJob
	if err := c.Call("core.get_jobs", &jobs, []any{[]any{"state", "in", []string{"SUCCESS", "FAILED"}}}); err != nil {
		return nil, err
	}
	// Name backup plans that jobs only know by number.
	names := map[string]string{}
	need := map[string]bool{}
	for _, j := range jobs {
		if q, ok := backupLookups[j.Method]; ok {
			if _, isName := jobName(j.Arguments); !isName {
				need[q] = true
			}
		}
	}
	for method, q := range backupLookups {
		if !need[q] {
			continue
		}
		var rows []map[string]any
		if c.Call(q, &rows) != nil {
			continue
		}
		for _, r := range rows {
			id, _ := r["id"].(float64)
			for _, k := range []string{"name", "description", "desc"} {
				if s, ok := r[k].(string); ok && s != "" {
					names[method+":"+strconv.FormatInt(int64(id), 10)] = s
					break
				}
			}
		}
	}
	// Name pools that pool jobs only know by id (pool.scrub, pool.update, ...).
	poolIDs := false
	for _, j := range jobs {
		if _, known := jobWords[j.Method]; known && strings.HasPrefix(j.Method, "pool.") {
			if n, isName := jobName(j.Arguments); !isName && n != "" {
				poolIDs = true
			}
		}
	}
	if poolIDs {
		var pools []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		}
		if c.Call("pool.query", &pools) == nil {
			for _, j := range jobs {
				if !strings.HasPrefix(j.Method, "pool.") {
					continue
				}
				for _, p := range pools {
					names[j.Method+":"+strconv.FormatInt(p.ID, 10)] = p.Name
				}
			}
		}
	}
	out := []ActivityItem{}
	for _, j := range jobs {
		if it, ok := JobItem(j, names); ok {
			out = append(out, it)
		}
	}
	return out, nil
}

// ---- alerts ----

// AlertItem turns an alert into an activity item.
func AlertItem(a AlertView) ActivityItem {
	when := a.When
	if when.IsZero() {
		when = time.Now().UTC()
	}
	kind := a.Kind
	if kind == "" {
		kind = "alert"
	}
	it := ActivityItem{ID: itemID(when, "alert", a.ID), Time: when, Kind: kind, Tone: a.Tone, Title: a.Text, Text: a.Hint,
		Link: strp(a.Link), Source: "alert", AlertID: a.ID, Open: !a.Dismissed, Archived: a.Dismissed}
	if !SameWords(a.Details, a.Text) {
		it.Details = a.Details
	}
	return it
}

// ---- audit log ----

type tnAudit struct {
	AuditID   string         `json:"audit_id"`
	MsgTime   float64        `json:"message_timestamp"`
	Address   string         `json:"address"`
	Username  string         `json:"username"`
	Event     string         `json:"event"`
	EventData map[string]any `json:"event_data"`
	Success   bool           `json:"success"`
}

// plainChange rewords an audit description: "Create user jamie" becomes
// "Added user jamie".
func plainChange(desc string) string {
	desc = strings.TrimSpace(strings.TrimSuffix(desc, ":"))
	for _, p := range [][2]string{{"Create ", "Added "}, {"Update ", "Changed "}, {"Delete ", "Removed "},
		{"Set ", "Changed "}, {"Static route create", "Added a network route"}} {
		if strings.HasPrefix(desc, p[0]) {
			return p[1] + strings.TrimPrefix(desc, p[0])
		}
	}
	return desc
}

func changeLink(desc string) string {
	d := strings.ToLower(desc)
	switch {
	case strings.Contains(d, "user") || strings.Contains(d, "group") || strings.Contains(d, "password"):
		return "/people"
	case strings.Contains(d, "smb") || strings.Contains(d, "nfs") || strings.Contains(d, "share"):
		return "/shares"
	case strings.Contains(d, "network") || strings.Contains(d, "route") || strings.Contains(d, "interface"):
		return "/system/network"
	case strings.Contains(d, "replication") || strings.Contains(d, "snapshot") || strings.Contains(d, "cloud"):
		return "/backup"
	case strings.Contains(d, "vm") || strings.Contains(d, "container"):
		return "/vms"
	}
	return ""
}

// AuditItems turns audit records into activity items. Successful sign-ins by
// the same person from the same address within six hours show once.
func AuditItems(rows []tnAudit) []ActivityItem {
	sort.Slice(rows, func(i, j int) bool { return rows[i].MsgTime > rows[j].MsgTime })
	out := []ActivityItem{}
	lastLogin := map[string]float64{}
	for _, r := range rows {
		if r.MsgTime <= 0 {
			continue
		}
		when := time.Unix(int64(r.MsgTime), 0).UTC()
		key := r.AuditID
		if key == "" {
			key = strconv.FormatInt(int64(r.MsgTime), 10)
		}
		it := ActivityItem{ID: itemID(when, "audit", key), Time: when, Source: "audit", Tone: "info"}
		user := r.Username
		if user == "" {
			user = "Someone"
		}
		switch r.Event {
		case "AUTHENTICATION":
			it.Kind = "login"
			from := ""
			if r.Address != "" {
				from = "From " + r.Address + "."
			}
			if !r.Success {
				it.Tone, it.Title, it.Text = "warn", "Someone tried to sign in as "+user+" with the wrong details.", from
				it.Link = strp("/people")
				break
			}
			k := user + "|" + r.Address
			if t, ok := lastLogin[k]; ok && t-r.MsgTime < 6*3600 {
				continue
			}
			lastLogin[k] = r.MsgTime
			it.Title, it.Text = user+" signed in.", from
		case "METHOD_CALL":
			desc, _ := r.EventData["description"].(string)
			method, _ := r.EventData["method"].(string)
			if !r.Success || desc == "" {
				continue
			}
			if _, isJob := jobWords[method]; isJob {
				continue // shown from the job, with its outcome
			}
			if strings.HasPrefix(desc, "App: ") || strings.HasPrefix(desc, "Pool ") {
				continue
			}
			it.Kind, it.Title, it.Text = "change", plainChange(desc)+".", "By "+user+"."
			it.Link = strp(changeLink(desc))
		case "REBOOT":
			it.Kind, it.Title = "change", "The NAS restarted."
		case "SHUTDOWN":
			it.Kind, it.Title = "change", "The NAS was shut down."
		default:
			continue
		}
		out = append(out, it)
	}
	return out
}

func readAudit(c *web.Ctx) ([]ActivityItem, error) {
	var rows []tnAudit
	q := map[string]any{
		"services":      []string{"MIDDLEWARE"},
		"query-filters": []any{[]any{"event", "in", []string{"AUTHENTICATION", "METHOD_CALL", "REBOOT", "SHUTDOWN"}}},
		"query-options": map[string]any{"limit": 200, "order_by": []string{"-message_timestamp"}},
	}
	if err := c.Call("audit.query", &rows, q); err != nil {
		return nil, err
	}
	return AuditItems(rows), nil
}

// ---- merging ----

// MergeActivity puts the sources together, newest first. A failed job that
// raised an open alert of the same kind around the same time shows once (as
// the alert). Dismissed alerts go to the archive.
func MergeActivity(alerts []AlertView, jobs, audit []ActivityItem, mark string) (items, archived []ActivityItem) {
	items, archived = []ActivityItem{}, []ActivityItem{}
	alertItems := []ActivityItem{}
	for _, a := range alerts {
		it := AlertItem(a)
		alertItems = append(alertItems, it)
		if it.Archived {
			archived = append(archived, it)
		} else {
			items = append(items, it)
		}
	}
	for _, j := range jobs {
		dup := false
		if j.Tone == "bad" {
			for _, a := range alertItems {
				if a.Kind != j.Kind || math.Abs(a.Time.Sub(j.Time).Minutes()) >= 15 {
					continue
				}
				if !a.Archived {
					dup = true
					break
				}
				// The dismissed alert knows the plan's name; the job may not.
				j.Title = a.Title
			}
		}
		if !dup {
			items = append(items, j)
		}
	}
	items = append(items, audit...)
	sort.SliceStable(items, func(i, j int) bool { return items[i].ID > items[j].ID })
	sort.SliceStable(archived, func(i, j int) bool { return archived[i].ID > archived[j].ID })
	for i := range items {
		items[i].Unread = items[i].ID > mark
	}
	return items, archived
}

func collectActivity(c *web.Ctx) (items, archived []ActivityItem, problems []string, err error) {
	var alerts []AlertView
	var jobs, audit []ActivityItem
	var mark string
	var g group
	g.run("Alerts", func() error {
		var e error
		alerts, e = readAlerts(c)
		return e
	})
	g.run("Tasks", func() error {
		var e error
		jobs, e = readJobs(c)
		return e
	})
	g.run("audit", func() error {
		var e error
		audit, e = readAudit(c)
		return e
	})
	g.run("mark", func() error { mark = readMark(c); return nil })
	problems = []string{}
	for _, p := range g.wait() {
		if p != "audit" { // the audit log is optional: older TrueNAS or turned off
			problems = append(problems, p)
		}
	}
	if len(problems) == 2 {
		return nil, nil, problems, web.Fail(http.StatusBadGateway, "TrueNAS did not send its alerts or tasks. Try again.")
	}
	items, archived = MergeActivity(alerts, jobs, audit, mark)
	return items, archived, problems, nil
}

// ---- handlers ----

func getActivity(c *web.Ctx) (any, error) {
	items, archived, problems, err := collectActivity(c)
	if err != nil {
		return nil, err
	}
	q := c.R.URL.Query()
	limit := 50
	if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 {
		limit = min(v, 500)
	}
	out := Activity{Items: []ActivityItem{}, Archived: []ActivityItem{}, Problems: problems}
	for _, it := range items {
		if it.Unread {
			out.Unread++
		}
	}
	before := q.Get("before")
	for _, it := range items {
		if before != "" && it.ID >= before {
			continue
		}
		if len(out.Items) == limit {
			out.More = true
			break
		}
		out.Items = append(out.Items, it)
	}
	if before == "" {
		out.Archived = archived
	}
	return out, nil
}

func getActivitySummary(c *web.Ctx) (any, error) {
	items, _, _, err := collectActivity(c)
	if err != nil {
		return nil, err
	}
	s := ActivitySummary{}
	for i := range items {
		if items[i].Unread {
			s.Unread++
		}
	}
	if len(items) > 0 {
		s.Latest = &items[0]
	}
	return s, nil
}

func postActivityRead(c *web.Ctx) (any, error) {
	var in struct {
		Upto string `json:"upto"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	upto := strings.TrimSpace(in.Upto)
	if upto == "" {
		upto = idPrefix(time.Now()) + "~" // everything so far
	}
	if len(upto) < 13 || strings.ContainsAny(upto, " \t\n") || len(upto) > 300 {
		return nil, bad("That is not an activity item.")
	}
	setReadMark(c, upto)
	return getActivitySummary(c)
}
