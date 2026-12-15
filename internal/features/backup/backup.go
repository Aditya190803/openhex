// Package backup holds OpenHex's backup API routes: undo points (ZFS
// snapshots and their schedules), buddy backups to another TrueNAS over SSH,
// local copies to a second pool, restoring from a buddy, and "Bring over",
// which copies data in from another NAS or computer.
//
// Routes register in init() with web.Handle; see ARCHITECTURE.md.
// OpenHex never stores the buddy's password or a backup passphrase: they go
// straight into the one TrueNAS call that needs them.
package backup

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

func init() {
	// overview
	web.Handle("GET /api/backup/overview", overview)
	web.Handle("GET /api/backup/presets", listPresets)

	// undo points
	web.Handle("GET /api/backup/folders", listFolders)
	web.Handle("PUT /api/backup/protection", setProtection)
	web.Handle("GET /api/backup/snapshots", listSnapshots)
	web.Handle("POST /api/backup/snapshots", takeSnapshot)
	web.Handle("DELETE /api/backup/snapshots", deleteSnapshot)
	web.Handle("POST /api/backup/snapshots/restore-copy", restoreCopy)
	web.Handle("POST /api/backup/snapshots/rollback", rollback)
	web.Handle("GET /api/backup/snapshots/browse", browseSnapshot)

	// connections to other boxes
	web.Handle("GET /api/backup/connections", listConnections)
	web.Handle("POST /api/backup/connections/pair", pairConnection)
	web.Handle("POST /api/backup/connections/keypair", newKeyPair)
	web.Handle("POST /api/backup/connections/manual", manualConnection)
	web.Handle("DELETE /api/backup/connections/{id}", deleteConnection)
	web.Handle("GET /api/backup/connections/{id}/datasets", remoteDatasets)

	// plans (replication tasks)
	web.Handle("GET /api/backup/plans", listPlans)
	web.Handle("POST /api/backup/plans", createPlan)
	web.Handle("PUT /api/backup/plans/{id}", updatePlan)
	web.Handle("DELETE /api/backup/plans/{id}", deletePlan)
	web.Handle("POST /api/backup/plans/{id}/run", runPlan)

	// being someone's buddy
	web.Handle("GET /api/backup/host", hostInfo)
	web.Handle("POST /api/backup/host/folder", hostFolder)
	web.Handle("POST /api/backup/host/user", hostUser)

	// bring over
	web.Handle("GET /api/backup/imports", listImports)
	web.Handle("POST /api/backup/imports", createImport)
	web.Handle("POST /api/backup/imports/{kind}/{id}/run", runImport)
	web.Handle("DELETE /api/backup/imports/{kind}/{id}", deleteImport)
	web.Handle("GET /api/backup/imports/usb", usbImport)
}

// ---- small helpers ----

func bad(msg string) error { return web.Fail(http.StatusBadRequest, msg) }

func methodMissing(err error) bool {
	if err == nil {
		return false
	}
	var te *truenas.Error
	if errors.As(err, &te) {
		return te.Code == -32601 || strings.Contains(te.Error(), "Method does not exist") || strings.Contains(te.Message, "Method does not exist")
	}
	return strings.Contains(err.Error(), "Method does not exist")
}

// num reads a JSON number that TrueNAS may send as a number or a string.
func num(raw json.RawMessage) int64 {
	if len(raw) == 0 {
		return 0
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return int64(f)
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		return n
	}
	return 0
}

// tnTime reads a TrueNAS date: {"$date": ms}, an ISO string or epoch seconds.
func tnTime(raw json.RawMessage) time.Time {
	if len(raw) == 0 || string(raw) == "null" {
		return time.Time{}
	}
	var d struct {
		Date *float64 `json:"$date"`
	}
	if json.Unmarshal(raw, &d) == nil && d.Date != nil {
		return time.UnixMilli(int64(*d.Date)).UTC()
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, s); err == nil {
				return t.UTC()
			}
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return time.Unix(n, 0).UTC()
		}
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil && f > 0 {
		if f > 1e12 {
			return time.UnixMilli(int64(f)).UTC()
		}
		return time.Unix(int64(f), 0).UTC()
	}
	return time.Time{}
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func pathID(c *web.Ctx) (int, error) {
	id, err := strconv.Atoi(c.Path("id"))
	if err != nil || id <= 0 {
		return 0, bad("That id is not valid.")
	}
	return id, nil
}

// ---- datasets (shared folders) ----

type dataset struct {
	ID         string          `json:"id"`
	Pool       string          `json:"pool"`
	Type       string          `json:"type"`
	Mountpoint *string         `json:"mountpoint"`
	Encrypted  bool            `json:"encrypted"`
	Used       json.RawMessage `json:"used"`
}

func (d dataset) used() int64 {
	var p struct {
		Parsed json.RawMessage `json:"parsed"`
	}
	if json.Unmarshal(d.Used, &p) == nil {
		return num(p.Parsed)
	}
	return 0
}

func (d dataset) mountpoint() string {
	if d.Mountpoint != nil && *d.Mountpoint != "" {
		return *d.Mountpoint
	}
	return "/mnt/" + d.ID
}

// hidden reports datasets people should not manage here (apps, system).
func hiddenDataset(id string) bool {
	for _, part := range strings.Split(id, "/")[1:] {
		if strings.HasPrefix(part, "ix-") || strings.HasPrefix(part, ".") || part == "ix-apps" {
			return true
		}
	}
	return false
}

func loadDatasets(c *web.Ctx) ([]dataset, error) {
	var rows []dataset
	if err := c.Call("pool.dataset.query", &rows, []any{}, map[string]any{"extra": map[string]any{"flat": true, "retrieve_children": false}}); err != nil {
		return nil, err
	}
	out := rows[:0]
	for _, d := range rows {
		if d.Type != "" && d.Type != "FILESYSTEM" {
			continue
		}
		if hiddenDataset(d.ID) {
			continue
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func findDataset(list []dataset, id string) *dataset {
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	return nil
}

func poolNames(c *web.Ctx) ([]string, error) {
	var pools []struct {
		Name string `json:"name"`
	}
	if err := c.Call("pool.query", &pools); err != nil {
		return nil, err
	}
	out := []string{}
	for _, p := range pools {
		out = append(out, p.Name)
	}
	return sortStrings(out), nil
}

func hostname(c *web.Ctx) string {
	var info struct {
		Hostname string `json:"hostname"`
	}
	if c.Call("system.info", &info) == nil && info.Hostname != "" {
		return SafeName(info.Hostname)
	}
	return "nas"
}

// ---- snapshot schedules ----

func loadTasks(c *web.Ctx) ([]SnapTask, error) {
	var rows []SnapTask
	if err := c.Call("pool.snapshottask.query", &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// protection describes how one folder is protected by undo-point schedules.
type protection struct {
	Preset    string     `json:"preset"`    // the folder's own OpenHex preset: off, light, standard, careful, custom
	Inherited []taskView `json:"inherited"` // schedules from a parent folder or the pool
	Own       []taskView `json:"own"`       // schedules on this folder itself
	Summary   string     `json:"summary"`
	Protected bool       `json:"protected"`
}

type taskView struct {
	ID      int    `json:"id"`
	Dataset string `json:"dataset"`
	Text    string `json:"text"`
	Enabled bool   `json:"enabled"`
	Managed bool   `json:"managed"`
}

func protectionFor(id string, tasks []SnapTask) protection {
	p := protection{Inherited: []taskView{}, Own: []taskView{}}
	var managed []SnapTask
	for _, t := range tasks {
		if !t.Covers(id) {
			continue
		}
		v := taskView{ID: t.ID, Dataset: t.Dataset, Text: t.Describe(), Enabled: t.Enabled, Managed: t.Managed()}
		if t.Dataset == id {
			p.Own = append(p.Own, v)
			if t.Managed() {
				managed = append(managed, t)
			}
		} else {
			p.Inherited = append(p.Inherited, v)
		}
		if t.Enabled {
			p.Protected = true
		}
	}
	p.Preset = MatchPreset(managed)
	if len(managed) != len(p.Own) && p.Preset == "off" {
		p.Preset = "custom"
	}
	var parts []string
	for _, v := range append(append([]taskView{}, p.Own...), p.Inherited...) {
		if v.Enabled {
			parts = append(parts, v.Text)
		}
	}
	switch {
	case len(parts) == 0:
		p.Summary = "No automatic undo points."
	default:
		p.Summary = strings.Join(parts, " + ")
		if len(p.Own) == 0 {
			p.Summary += fmt.Sprintf(" (set on %s)", p.Inherited[0].Dataset)
		}
	}
	return p
}

// ---- overview ----

func listPresets(*web.Ctx) (any, error) { return Presets(), nil }

func overview(c *web.Ctx) (any, error) {
	pools, err := poolNames(c)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"pools": pools, "has_pools": len(pools) > 0, "hostname": hostname(c)}
	if len(pools) == 0 {
		out["folders"], out["plans"], out["protected"], out["unprotected"] = []any{}, []any{}, 0, 0
		return out, nil
	}
	folders, err := folderViews(c)
	if err != nil {
		return nil, err
	}
	prot := 0
	for _, f := range folders {
		if f.Protection.Protected {
			prot++
		}
	}
	plans, err := planViews(c)
	if err != nil {
		return nil, err
	}
	out["folders"], out["plans"], out["protected"], out["unprotected"] = folders, plans, prot, len(folders)-prot
	return out, nil
}
