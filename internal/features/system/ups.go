package system

import (
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/Aditya190803/openhex/internal/web"
)

// UPS monitoring: a battery backup tells TrueNAS when the power is out, and
// TrueNAS shuts down cleanly before the battery runs flat.

type tnUPS struct {
	Mode          string `json:"mode"`
	Identifier    string `json:"identifier"`
	Driver        string `json:"driver"`
	Port          string `json:"port"`
	RemoteHost    string `json:"remotehost"`
	Shutdown      string `json:"shutdown"`
	ShutdownTimer int    `json:"shutdowntimer"`
	Description   string `json:"description"`
}

type tnService struct {
	ID      int    `json:"id"`
	Service string `json:"service"`
	Enable  bool   `json:"enable"`
	State   string `json:"state"`
}

func service(c *web.Ctx, name string) (*tnService, error) {
	var rows []tnService
	if err := c.Call("service.query", &rows, [][]any{{"service", "=", name}}); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, web.Fail(http.StatusNotFound, "TrueNAS has no service called "+name+".")
	}
	return &rows[0], nil
}

// UPSStatus is the battery backup's state right now.
type UPSStatus struct {
	Configured bool     `json:"configured"`
	Running    bool     `json:"running"`
	OnBattery  bool     `json:"on_battery"`
	LowBattery bool     `json:"low_battery"`
	NoContact  bool     `json:"no_contact"`
	Charge     *float64 `json:"charge"`          // percent
	Runtime    *float64 `json:"runtime_minutes"` // estimated
	Text       string   `json:"text"`
	Tone       string   `json:"tone"` // ok | warn | bad | muted
}

func upsConfigured(u tnUPS) bool {
	if strings.EqualFold(u.Mode, "SLAVE") {
		return u.RemoteHost != ""
	}
	return u.Driver != "" && u.Port != ""
}

// upsStatus reads the UPS state. It returns nil (and no error) when no UPS is set up.
func upsStatus(c *web.Ctx) (*UPSStatus, error) {
	var cfg tnUPS
	if err := c.Call("ups.config", &cfg); err != nil {
		if methodMissing(err) {
			return nil, nil
		}
		return nil, err
	}
	if !upsConfigured(cfg) {
		return nil, nil
	}
	st := &UPSStatus{Configured: true}
	svc, err := service(c, "ups")
	if err != nil {
		return nil, err
	}
	st.Running = svc.State == "RUNNING"
	if !st.Running {
		st.Text, st.Tone = "UPS monitoring is set up but turned off, so the NAS will not shut down by itself in a power cut.", "warn"
		return st, nil
	}
	if alerts, err := readAlerts(c); err == nil {
		for _, a := range alerts {
			if a.Dismissed {
				continue
			}
			switch a.Klass {
			case "UPSOnBattery":
				st.OnBattery = true
			case "UPSBatteryLow":
				st.LowBattery = true
			case "UPSCommbad":
				st.NoContact = true
			}
		}
	}
	var res []tnGraph
	end := time.Now().Unix()
	if c.Call("reporting.netdata_get_data", &res, []map[string]any{{"name": "upscharge"}, {"name": "upsruntime"}},
		map[string]any{"start": end - 120, "end": end, "aggregate": false}) == nil {
		for _, g := range res {
			v := g.latest("")
			if v == nil || *v <= 0 {
				continue
			}
			switch g.Name {
			case "upscharge":
				r := math.Round(*v)
				st.Charge = &r
			case "upsruntime":
				r := math.Round(*v / 60)
				st.Runtime = &r
			}
		}
	}
	battery := ""
	if st.Charge != nil {
		battery = fmt.Sprintf(" Battery %.0f%%", *st.Charge)
		if st.Runtime != nil {
			battery += fmt.Sprintf(", about %.0f minutes of runtime", *st.Runtime)
		}
		battery += "."
	}
	switch {
	case st.NoContact:
		st.Text, st.Tone = "TrueNAS cannot talk to the UPS. Check its USB or network cable.", "bad"
	case st.LowBattery:
		st.Text, st.Tone = "Power is out and the battery is low. The NAS is shutting down to protect your files."+battery, "bad"
	case st.OnBattery:
		st.Text, st.Tone = "Power is out: the NAS is running on battery."+battery, "warn"
	default:
		st.Text, st.Tone = "On mains power."+battery, "ok"
	}
	return st, nil
}

// UPSView is the UPS settings page.
type UPSView struct {
	Configured  bool       `json:"configured"`
	Enabled     bool       `json:"enabled"`
	Running     bool       `json:"running"`
	Mode        string     `json:"mode"` // MASTER (plugged into this NAS) or SLAVE (another machine shares it)
	Driver      string     `json:"driver"`
	DriverLabel string     `json:"driver_label"`
	Port        string     `json:"port"`
	Ports       []string   `json:"ports"`
	RemoteHost  string     `json:"remote_host"`
	When        string     `json:"when"`    // battery | low
	Minutes     int        `json:"minutes"` // minutes on battery before shutting down
	USBDriver   string     `json:"usb_driver"`
	Status      *UPSStatus `json:"status"`
}

func driverChoices(c *web.Ctx) (map[string]string, error) {
	var d map[string]string
	err := c.Call("ups.driver_choices", &d)
	return d, err
}

// usbDriver picks a driver choice for "most USB battery backups" (NUT's usbhid-ups).
func usbDriver(choices map[string]string) string {
	keys := make([]string, 0, len(choices))
	for k := range choices {
		if strings.HasPrefix(k, "usbhid-ups$") || strings.HasPrefix(k, "usbhid-ups ") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return ""
	}
	return keys[0]
}

func getUPS(c *web.Ctx) (any, error) {
	var cfg tnUPS
	if err := c.Call("ups.config", &cfg); err != nil {
		return nil, err
	}
	v := UPSView{Configured: upsConfigured(cfg), Mode: strings.ToUpper(cfg.Mode), Driver: cfg.Driver, Port: cfg.Port,
		RemoteHost: cfg.RemoteHost, When: "battery", Minutes: cfg.ShutdownTimer / 60, Ports: []string{}}
	if strings.EqualFold(cfg.Shutdown, "LOWBATT") {
		v.When = "low"
	}
	if v.Minutes < 1 {
		v.Minutes = 1
	}
	var g group
	g.run("service", func() error {
		svc, err := service(c, "ups")
		if err == nil {
			v.Enabled, v.Running = svc.Enable, svc.State == "RUNNING"
		}
		return err
	})
	g.run("ports", func() error { return c.Call("ups.port_choices", &v.Ports) })
	g.run("drivers", func() error {
		d, err := driverChoices(c)
		if err == nil {
			v.DriverLabel = d[cfg.Driver]
			v.USBDriver = usbDriver(d)
		}
		return err
	})
	g.run("status", func() error {
		s, err := upsStatus(c)
		v.Status = s
		return err
	})
	g.wait()
	return v, nil
}

// upsDrivers searches the (long) list of UPS models.
func upsDrivers(c *web.Ctx) (any, error) {
	d, err := driverChoices(c)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(c.R.URL.Query().Get("q")))
	type choice struct {
		ID    string `json:"id"`
		Label string `json:"label"`
	}
	out := []choice{}
	for k, label := range d {
		if q == "" || strings.Contains(strings.ToLower(label), q) || strings.Contains(strings.ToLower(k), q) {
			out = append(out, choice{k, label})
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Label < out[b].Label })
	more := false
	if len(out) > 50 {
		out, more = out[:50], true
	}
	return map[string]any{"drivers": out, "more": more}, nil
}

func putUPS(c *web.Ctx) (any, error) {
	var in struct {
		Driver  string `json:"driver"`
		Port    string `json:"port"`
		When    string `json:"when"`
		Minutes int    `json:"minutes"`
		On      bool   `json:"on"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	in.Driver, in.Port = strings.TrimSpace(in.Driver), strings.TrimSpace(in.Port)
	if in.Driver == "" {
		return nil, bad("Pick your UPS model, or \"Most USB battery backups\".")
	}
	if in.Port == "" {
		in.Port = "auto"
	}
	shutdown := "BATT"
	switch in.When {
	case "battery", "":
		if in.Minutes < 1 || in.Minutes > 120 {
			return nil, bad("Choose between 1 and 120 minutes on battery before the NAS shuts down.")
		}
	case "low":
		shutdown = "LOWBATT"
		if in.Minutes < 1 {
			in.Minutes = 5
		}
	default:
		return nil, bad("Choose when the NAS should shut down.")
	}
	var g group
	var drivers map[string]string
	var ports []string
	g.run("drivers", func() error {
		var err error
		drivers, err = driverChoices(c)
		return err
	})
	g.run("ports", func() error { return c.Call("ups.port_choices", &ports) })
	if failed := g.wait(); len(failed) > 0 {
		return nil, web.Fail(http.StatusBadGateway, "TrueNAS did not list the UPS models and ports. Try again.")
	}
	if _, ok := drivers[in.Driver]; !ok {
		return nil, bad("TrueNAS does not know that UPS model. Search the list again.")
	}
	okPort := in.Port == "auto"
	for _, p := range ports {
		if p == in.Port {
			okPort = true
		}
	}
	if !okPort {
		return nil, bad("That connection is not one TrueNAS offers. Pick one from the list.")
	}
	if err := c.Call("ups.update", nil, map[string]any{"mode": "MASTER", "driver": in.Driver, "port": in.Port,
		"shutdown": shutdown, "shutdowntimer": in.Minutes * 60}); err != nil {
		return nil, err
	}
	return setService(c, "ups", in.On)
}
