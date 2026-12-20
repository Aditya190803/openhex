package apps

// Access from anywhere: OpenHex sets up the Tailscale app (or WireGuard via
// wg-easy) from the TrueNAS catalog. Nothing here talks to any outside
// service; only the installed app does, once people press install.

import (
	"net"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/Aditya190803/openhex/internal/web"
)

// RemoteApp is the state of one remote-access app.
type RemoteApp struct {
	Available bool     `json:"available"`
	Train     string   `json:"train,omitempty"`
	Installed bool     `json:"installed"`
	Name      string   `json:"name,omitempty"`
	State     string   `json:"state,omitempty"`
	Status    *Status  `json:"status,omitempty"`
	Hostname  string   `json:"hostname,omitempty"`
	Addresses []string `json:"addresses,omitempty"`
	ExitNode  bool     `json:"exit_node,omitempty"`
	Portals   []Portal `json:"portals,omitempty"`
	UDPPort   int      `json:"udp_port,omitempty"`
}

// RemoteLink is how to open one of your apps when away.
type RemoteLink struct {
	App        string `json:"app"`
	Title      string `json:"title"`
	CatalogApp string `json:"catalog_app"`
	URL        string `json:"url"`
}

var tailnetNet = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// TailscaleAddresses picks the Tailscale (100.64.0.0/10) addresses out of a list of IPs.
func TailscaleAddresses(ips []string) []string {
	out := []string{}
	for _, s := range ips {
		if ip := net.ParseIP(s); ip != nil && tailnetNet.Contains(ip) {
			out = append(out, ip.String())
		}
	}
	sort.Strings(out)
	return out
}

func catalogHas(c *web.Ctx, name string) (bool, string) {
	row, err := findTrain(c, name, "")
	if err != nil {
		return false, ""
	}
	return true, row.Train
}

func remoteStatus(c *web.Ctx) (any, error) {
	ds, err := loadDocker(c)
	if err != nil {
		return nil, err
	}
	ts, wg := RemoteApp{}, RemoteApp{}
	ts.Available, ts.Train = catalogHas(c, "tailscale")
	wg.Available, wg.Train = catalogHas(c, "wg-easy")
	links := []RemoteLink{}
	if ds.Pool != "" {
		apps, err := queryApps(c, nil, true)
		if err != nil {
			return nil, err
		}
		for _, a := range apps {
			switch a.meta("name") {
			case "tailscale":
				if ts.Installed {
					continue
				}
				st := StatusOf(a.State)
				ts.Installed, ts.Name, ts.State, ts.Status = true, a.Name, a.State, &st
				ts.Hostname, _ = GetPath(a.Config, "tailscale.hostname").(string)
				ts.ExitNode, _ = GetPath(a.Config, "tailscale.advertise_exit_node").(bool)
			case "wg-easy":
				if wg.Installed {
					continue
				}
				st := StatusOf(a.State)
				wg.Installed, wg.Name, wg.State, wg.Status = true, a.Name, a.State, &st
				wg.Portals = viewOf(a).Portals
				if p, ok := GetPath(a.Config, "network.udp_port.port_number").(float64); ok {
					wg.UDPPort = int(p)
				} else {
					wg.UDPPort = 51820
				}
			}
		}
		if ts.Installed {
			ts.Addresses = tailscaleIPs(c)
			host := ts.Hostname
			if len(ts.Addresses) > 0 {
				host = ts.Addresses[0]
			}
			for _, a := range apps {
				if a.meta("name") == "tailscale" || a.meta("name") == "wg-easy" {
					continue
				}
				v := viewOf(a)
				for _, p := range v.Portals {
					if u := remoteURL(p.URL, host); u != "" {
						links = append(links, RemoteLink{App: a.Name, Title: v.Title, CatalogApp: v.CatalogApp, URL: u})
					}
				}
			}
		}
	}
	return map[string]any{"docker": ds, "tailscale": ts, "wireguard": wg, "links": links}, nil
}

var portalHostRE = regexp.MustCompile(`^(https?://)(\[[^\]]+\]|[^/:]+)(.*)$`)

// remoteURL swaps the host of a portal address for the remote host name.
func remoteURL(portal, host string) string {
	if host == "" {
		return ""
	}
	m := portalHostRE.FindStringSubmatch(portal)
	if m == nil {
		return ""
	}
	return m[1] + host + m[3]
}

// tailscaleIPs asks TrueNAS for the addresses in use and keeps the Tailscale
// ones. Older systems or the demo may not answer; that is fine.
func tailscaleIPs(c *web.Ctx) []string {
	var rows []struct {
		Address string `json:"address"`
	}
	if err := c.Call("interface.ip_in_use", &rows, map[string]any{"ipv4": true, "ipv6": false}); err != nil {
		return []string{}
	}
	ips := make([]string, 0, len(rows))
	for _, r := range rows {
		ips = append(ips, r.Address)
	}
	return TailscaleAddresses(ips)
}

var tsHostRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// ValidateTailscale checks the Tailscale form and explains problems plainly.
func ValidateTailscale(key, host string) string {
	key = strings.TrimSpace(key)
	switch {
	case key == "":
		return "Paste an auth key from your Tailscale account."
	case strings.ContainsAny(key, " \t\n"):
		return "The auth key has spaces in it. Copy it again without spaces."
	case !strings.HasPrefix(key, "tskey-"):
		return "That does not look like a Tailscale auth key. Keys start with tskey-."
	case host == "":
		return "Give this NAS a name on your Tailscale network."
	case !tsHostRE.MatchString(host):
		return "Use only lowercase letters, numbers and hyphens in the name, starting and ending with a letter or number."
	}
	return ""
}

func setupTailscale(c *web.Ctx) (any, error) {
	var in struct {
		AuthKey  string `json:"auth_key"`
		Hostname string `json:"hostname"`
		ExitNode bool   `json:"exit_node"`
		AppName  string `json:"app_name"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	in.Hostname = strings.ToLower(strings.TrimSpace(in.Hostname))
	if msg := ValidateTailscale(in.AuthKey, in.Hostname); msg != "" {
		return nil, web.Fail(http.StatusBadRequest, msg)
	}
	ok, train := catalogHas(c, "tailscale")
	if !ok {
		return nil, web.Fail(http.StatusNotFound, "The TrueNAS app catalog has no Tailscale app right now. Refresh the catalog and try again.")
	}
	if in.AppName == "" {
		in.AppName = "tailscale"
	}
	res, err := install(c, installRequest{CatalogApp: "tailscale", Train: train, AppName: in.AppName,
		Values: map[string]any{"tailscale.auth_key": strings.TrimSpace(in.AuthKey), "tailscale.hostname": in.Hostname,
			"tailscale.advertise_exit_node": in.ExitNode}})
	if err != nil {
		return nil, err
	}
	return map[string]any{"job": res.Job, "app_name": res.AppName}, nil
}

func setupWireGuard(c *web.Ctx) (any, error) {
	var in struct {
		AppName string `json:"app_name"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	ok, train := catalogHas(c, "wg-easy")
	if !ok {
		return nil, web.Fail(http.StatusNotFound, "The TrueNAS app catalog has no WireGuard (wg-easy) app right now.")
	}
	if in.AppName == "" {
		in.AppName = "wg-easy"
	}
	res, err := install(c, installRequest{CatalogApp: "wg-easy", Train: train, AppName: in.AppName})
	if err != nil {
		return nil, err
	}
	return map[string]any{"job": res.Job, "app_name": res.AppName, "folders": res.Folders}, nil
}
