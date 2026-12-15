package system

import (
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/Aditya190803/openhex/internal/web"
)

// ---- NAS name and time zone ----

var hostnameRE = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

// ValidateHostname checks a NAS name and explains the problem in plain words.
// It returns "" when the name is fine.
func ValidateHostname(name string) string {
	switch {
	case name == "":
		return "Give your NAS a name."
	case len(name) > 63:
		return "Keep the name to 63 characters or fewer."
	case strings.Contains(name, "."):
		return "Leave out dots: use just the name, like \"nas\" or \"home-nas\"."
	case !hostnameRE.MatchString(name):
		return "Use only letters, numbers and dashes, with no spaces, and start and end with a letter or number."
	case regexp.MustCompile(`^[0-9]+$`).MatchString(name):
		return "Use at least one letter in the name."
	}
	return ""
}

type tzChoice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

func timezones(c *web.Ctx) ([]tzChoice, error) {
	var m map[string]string
	if err := c.Call("system.general.timezone_choices", &m); err != nil {
		return nil, err
	}
	out := make([]tzChoice, 0, len(m))
	for id, label := range m {
		out = append(out, tzChoice{id, label})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out, nil
}

func getGeneral(c *web.Ctx) (any, error) {
	var net struct {
		Hostname string `json:"hostname"`
		Domain   string `json:"domain"`
	}
	var gen struct {
		Timezone string `json:"timezone"`
	}
	var tz []tzChoice
	var g group
	g.run("network", func() error { return c.Call("network.configuration.config", &net) })
	g.run("general", func() error { return c.Call("system.general.config", &gen) })
	g.run("zones", func() error {
		var err error
		tz, err = timezones(c)
		return err
	})
	if failed := g.wait(); len(failed) > 0 {
		return nil, web.Fail(http.StatusBadGateway, "TrueNAS did not send its general settings. Try again.")
	}
	return map[string]any{"hostname": net.Hostname, "domain": net.Domain, "timezone": gen.Timezone, "timezones": tz}, nil
}

func putGeneral(c *web.Ctx) (any, error) {
	var in struct {
		Hostname *string `json:"hostname"`
		Timezone *string `json:"timezone"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	if in.Hostname != nil {
		name := strings.TrimSpace(*in.Hostname)
		if msg := ValidateHostname(name); msg != "" {
			return nil, bad(msg)
		}
		if err := c.Call("network.configuration.update", nil, map[string]any{"hostname": name}); err != nil {
			return nil, err
		}
	}
	if in.Timezone != nil {
		tz, err := timezones(c)
		if err != nil {
			return nil, err
		}
		found := false
		for _, z := range tz {
			if z.ID == *in.Timezone {
				found = true
			}
		}
		if !found {
			return nil, bad("Pick a time zone from the list.")
		}
		if err := c.Call("system.general.update", nil, map[string]any{"timezone": *in.Timezone}); err != nil {
			return nil, err
		}
	}
	return getGeneral(c)
}

// ---- about ----

func getAbout(c *web.Ctx) (any, error) {
	var info tnInfo
	if err := c.Call("system.info", &info); err != nil {
		return nil, err
	}
	out := map[string]any{"truenas_version": shortVersion(info.Version), "hostname": info.Hostname, "cpu": info.Model,
		"cores": info.Cores, "memory": info.Physmem, "ecc": info.ECC, "uptime_seconds": info.Uptime, "source": SourceURL,
		"product": "", "manufacturer": "", "serial": ""}
	if info.Product != nil {
		out["product"] = *info.Product
	}
	if info.Maker != nil {
		out["manufacturer"] = *info.Maker
	}
	if info.Serial != nil {
		out["serial"] = *info.Serial
	}
	return out, nil
}

// ---- power ----

func postPower(c *web.Ctx) (any, error) {
	var in struct {
		Action string `json:"action"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	reason := "Requested in OpenHex by " + c.User
	var method, msg string
	switch in.Action {
	case "restart":
		method, msg = "system.reboot", "Your NAS is restarting. OpenHex will lose contact for a few minutes; sign in again once it is back."
	case "shutdown":
		method, msg = "system.shutdown", "Your NAS is shutting down. Turn it back on with its power button."
	default:
		return nil, bad("Choose restart or shut down.")
	}
	// Both are jobs on TrueNAS 25.10 and 27: system.reboot(reason, {delay}).
	if _, err := c.StartJob(method, reason, map[string]any{}); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "message": msg}, nil
}

// ---- services ----

type serviceInfo struct {
	Name  string
	Title string
	About string
}

var serviceList = []serviceInfo{
	{"cifs", "Windows file sharing (SMB)", "Lets Windows, Mac and Linux computers open your shared folders. Most homes want this on."},
	{"nfs", "Linux file sharing (NFS)", "Shares folders with Linux computers and some media players. Leave it off unless something needs it."},
	{"ssh", "Remote command line (SSH)", "Lets you sign in to the NAS from a terminal. Leave it off unless you need it."},
	{"ups", "UPS monitoring", "Watches a battery backup and shuts the NAS down safely in a power cut. Set it up under UPS first."},
}

func listServices(c *web.Ctx) (any, error) {
	var rows []tnService
	if err := c.Call("service.query", &rows); err != nil {
		return nil, err
	}
	byName := map[string]tnService{}
	for _, r := range rows {
		byName[r.Service] = r
	}
	out := []map[string]any{}
	for _, s := range serviceList {
		r, ok := byName[s.Name]
		if !ok {
			continue
		}
		out = append(out, map[string]any{"name": s.Name, "title": s.Title, "about": s.About,
			"enabled": r.Enable, "running": r.State == "RUNNING"})
	}
	return out, nil
}

func putService(c *web.Ctx) (any, error) {
	name := c.Path("name")
	known := false
	for _, s := range serviceList {
		if s.Name == name {
			known = true
		}
	}
	if !known {
		return nil, web.Fail(http.StatusNotFound, "OpenHex does not manage that service.")
	}
	var in struct {
		On bool `json:"on"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	if name == "ups" && in.On {
		var cfg tnUPS
		if err := c.Call("ups.config", &cfg); err != nil {
			return nil, err
		}
		if !upsConfigured(cfg) {
			return nil, bad("Set up your UPS first (Settings, UPS), then turn monitoring on.")
		}
	}
	return setService(c, name, in.On)
}

// setService turns a service on or off now and at start-up. It returns the
// start or stop job so the browser can follow it.
func setService(c *web.Ctx, name string, on bool) (any, error) {
	if err := c.Call("service.update", nil, name, map[string]any{"enable": on}); err != nil {
		return nil, err
	}
	verb := "STOP"
	if on {
		verb = "START"
	}
	job, err := c.StartJob("service.control", verb, name, map[string]any{"silent": false})
	if err != nil {
		return nil, err
	}
	return job, nil
}
