// Package system holds OpenHex's home dashboard and settings API routes:
// the at-a-glance home page, NAS name and time zone, network, updates,
// services, UPS, alerts and email, configuration backup, power and about.
// Routes register in init() with web.Handle; see ARCHITECTURE.md.
//
// Live numbers (CPU, memory, network) come from reporting.netdata_get_data
// with a short time window and aggregate=false. That is a plain call that
// works on TrueNAS 25.10 and 27; the "reporting.realtime" event TrueNAS's own
// dashboard uses would need an event subscription, which OpenHex's client
// does not do. If reporting is unavailable, CPU falls back to an estimate from
// the load average in system.info.
package system

import (
	"errors"
	"html"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

// SourceURL is where OpenHex's code lives.
const SourceURL = "https://github.com/Aditya190803/openhex"

func init() {
	web.Handle("GET /api/home", getHome)
	web.Handle("GET /api/home/stats", getStats)

	web.Handle("GET /api/system/general", getGeneral)
	web.Handle("PUT /api/system/general", putGeneral)
	web.Handle("GET /api/system/about", getAbout)
	web.Handle("POST /api/system/power", postPower)

	web.Handle("GET /api/system/network", getNetwork)
	web.Handle("PUT /api/system/network/interfaces/{name}", putInterface)
	web.Handle("POST /api/system/network/keep", keepNetwork)
	web.Handle("POST /api/system/network/undo", undoNetwork)
	web.Handle("POST /api/system/network/bridge", createBridge)

	web.Handle("GET /api/system/update", getUpdate)
	web.Handle("POST /api/system/update/check", checkUpdate)
	web.Handle("POST /api/system/update/install", installUpdate)
	web.Handle("GET /api/system/update/versions", listBootEnvs)
	web.Handle("DELETE /api/system/update/versions/{id}", deleteBootEnv)

	web.Handle("GET /api/system/services", listServices)
	web.Handle("PUT /api/system/services/{name}", putService)

	web.Handle("GET /api/system/ups", getUPS)
	web.Handle("PUT /api/system/ups", putUPS)
	web.Handle("GET /api/system/ups/drivers", upsDrivers)

	web.Handle("GET /api/system/alerts", listAlerts)
	web.Handle("POST /api/system/alerts/{id}/dismiss", dismissAlert)
	web.Handle("POST /api/system/alerts/{id}/restore", restoreAlert)
	web.Handle("GET /api/system/email", getEmail)
	web.Handle("PUT /api/system/email", putEmail)
	web.Handle("POST /api/system/email/test", testEmail)

	web.Handle("GET /api/system/config-backup", backupInfo)
	web.Handle("POST /api/system/config-backup", downloadBackup)
	web.Handle("POST /api/system/config-backup/restore", restoreBackup)
}

// methodMissing reports whether TrueNAS said the method does not exist
// (it was added or removed in another version).
func methodMissing(err error) bool {
	var te *truenas.Error
	if !errors.As(err, &te) {
		return false
	}
	return te.Code == -32601 || strings.Contains(te.Message, "Method does not exist") || strings.Contains(te.Error(), "Method does not exist")
}

func bad(msg string) error { return web.Fail(http.StatusBadRequest, msg) }

// group runs independent TrueNAS calls in parallel and remembers which parts failed.
type group struct {
	wg       sync.WaitGroup
	mu       sync.Mutex
	problems []string
}

func (g *group) run(what string, fn func() error) {
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		if err := fn(); err != nil {
			g.mu.Lock()
			g.problems = append(g.problems, what)
			g.mu.Unlock()
		}
	}()
}

func (g *group) wait() []string {
	g.wg.Wait()
	sort.Strings(g.problems)
	if g.problems == nil {
		return []string{}
	}
	return g.problems
}

var tagRE = regexp.MustCompile(`<[^>]*>`)

// plainText turns TrueNAS's formatted alert text (which may hold HTML) into plain text.
func plainText(s string) string {
	s = strings.ReplaceAll(s, "<br>", " ")
	s = tagRE.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	return strings.Join(strings.Fields(s), " ")
}

// shortVersion turns "TrueNAS-25.10.1" into "25.10.1".
func shortVersion(v string) string {
	v = strings.TrimPrefix(v, "TrueNAS-SCALE-")
	return strings.TrimPrefix(v, "TrueNAS-")
}
