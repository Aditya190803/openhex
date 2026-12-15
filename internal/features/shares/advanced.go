package shares

import (
	"fmt"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/Aditya190803/openhex/internal/web"
)

// ---- file sharing server settings (smb.config) ----

var workgroupRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,14}$`)

type smbConfig struct {
	Netbios     string `json:"netbiosname"`
	Workgroup   string `json:"workgroup"`
	Description string `json:"description"`
	Aapl        bool   `json:"aapl_extensions"`
}

func getSettings(c *web.Ctx) (any, error) {
	var cfg smbConfig
	if err := c.Call("smb.config", &cfg); err != nil {
		return nil, err
	}
	out := map[string]any{
		"workgroup": cfg.Workgroup, "description": cfg.Description, "netbios": cfg.Netbios, "mac_support": cfg.Aapl,
		"suggested_networks": localNetworks(c),
	}
	for _, name := range []string{"cifs", "nfs"} {
		key := map[string]string{"cifs": "smb", "nfs": "nfs"}[name]
		if s, err := service(c, name); err == nil {
			out[key] = map[string]any{"running": s.State == "RUNNING", "enabled": s.Enable}
		} else {
			out[key] = map[string]any{"running": false, "enabled": false}
		}
	}
	return out, nil
}

func putSettings(c *web.Ctx) (any, error) {
	var in struct {
		Workgroup   *string `json:"workgroup"`
		Description *string `json:"description"`
		MacSupport  *bool   `json:"mac_support"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	upd := map[string]any{}
	if in.Workgroup != nil {
		w := strings.TrimSpace(*in.Workgroup)
		if !workgroupRE.MatchString(w) {
			return nil, web.Fail(http.StatusBadRequest, "The workgroup name must be 1 to 15 letters or numbers (also _ . -), with no spaces. Most homes use WORKGROUP.")
		}
		upd["workgroup"] = w
	}
	if in.Description != nil {
		d := strings.TrimSpace(*in.Description)
		if strings.ContainsAny(d, "\n\r") || len(d) > 100 {
			return nil, web.Fail(http.StatusBadRequest, "Keep the description to one line of 100 characters or fewer.")
		}
		upd["description"] = d
	}
	if in.MacSupport != nil {
		upd["aapl_extensions"] = *in.MacSupport
	}
	if len(upd) > 0 {
		if err := c.Call("smb.update", nil, upd); err != nil {
			return nil, err
		}
	}
	return getSettings(c)
}

// localNetworks suggests the networks the NAS itself is on, such as 192.168.1.0/24.
func localNetworks(c *web.Ctx) []string {
	out := []string{}
	var sum struct {
		IPs map[string]struct {
			IPV4 []string `json:"IPV4"`
		} `json:"ips"`
	}
	if c.Call("network.general.summary", &sum) != nil {
		return out
	}
	seen := map[string]bool{}
	for iface, a := range sum.IPs {
		if strings.HasPrefix(iface, "docker") || strings.HasPrefix(iface, "veth") || strings.HasPrefix(iface, "br-") || iface == "lo" {
			continue
		}
		for _, cidr := range a.IPV4 {
			_, n, err := net.ParseCIDR(cidr)
			if err != nil || n.IP.IsLoopback() || n.IP.IsLinkLocalUnicast() {
				continue
			}
			if !seen[n.String()] {
				seen[n.String()] = true
				out = append(out, n.String())
			}
		}
	}
	sort.Strings(out)
	return out
}

// normalizeNetworks checks NFS networks and writes them as network/mask.
// A plain address becomes a single-computer network (/32).
func normalizeNetworks(in []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, raw := range in {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if !strings.Contains(s, "/") {
			ip := net.ParseIP(s)
			if ip == nil {
				return nil, fmt.Errorf("%q is not a network. Write it like 192.168.1.0/24, or a single address like 192.168.1.20.", s)
			}
			if ip.To4() != nil {
				s += "/32"
			} else {
				s += "/128"
			}
		}
		_, n, err := net.ParseCIDR(s)
		if err != nil {
			return nil, fmt.Errorf("%q is not a network. Write it like 192.168.1.0/24, or a single address like 192.168.1.20.", strings.TrimSpace(raw))
		}
		if ones, _ := n.Mask.Size(); ones == 0 {
			return nil, fmt.Errorf("%s would let every computer in the world in. Use your home network, such as 192.168.1.0/24.", s)
		}
		if !seen[n.String()] {
			seen[n.String()] = true
			out = append(out, n.String())
		}
	}
	return out, nil
}

// putNFS turns the Linux (NFS) sharing of a shared folder on or off.
func putNFS(c *web.Ctx) (any, error) {
	var in struct {
		Enabled  bool     `json:"enabled"`
		Networks []string `json:"networks"`
		Readonly bool     `json:"readonly"`
		AsUser   string   `json:"as_user"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	s, err := findShare(c, c.Path("name"))
	if err != nil {
		return nil, err
	}
	w, err := loadWorld(c, false)
	if err != nil {
		return nil, err
	}
	cur := w.nfsFor(s.Path)
	if !in.Enabled {
		if cur != nil {
			if err := c.Call("sharing.nfs.delete", nil, cur.ID); err != nil {
				return nil, err
			}
		}
		return map[string]any{"ok": true, "message": "Linux (NFS) sharing is off for " + s.Name + "."}, nil
	}
	nets, err := normalizeNetworks(in.Networks)
	if err != nil {
		return nil, web.Fail(http.StatusBadRequest, err.Error())
	}
	if len(nets) == 0 {
		return nil, web.Fail(http.StatusBadRequest, "Add the network your Linux computers are on, such as 192.168.1.0/24.")
	}
	args := map[string]any{"networks": nets, "ro": in.Readonly, "enabled": true}
	if in.AsUser != "" {
		users, _, err := usersByName(c)
		if err != nil {
			return nil, err
		}
		if _, ok := users[in.AsUser]; !ok {
			return nil, fail(http.StatusBadRequest, "There is no account called %q.", in.AsUser)
		}
		args["mapall_user"] = in.AsUser
	} else {
		args["mapall_user"] = nil
	}
	created := false
	if cur == nil {
		args["path"] = s.Path
		args["comment"] = "Shared folder " + s.Name
		var made tnNFS
		if err := c.Call("sharing.nfs.create", &made, args); err != nil {
			return nil, err
		}
		cur = &made
		created = true
	} else if err := c.Call("sharing.nfs.update", nil, cur.ID, args); err != nil {
		return nil, err
	}
	if err := ensureService(c, "nfs"); err != nil {
		if created {
			_ = c.Call("sharing.nfs.delete", nil, cur.ID)
		}
		return nil, fail(http.StatusBadRequest, "The Linux (NFS) service could not start: %s.", reason(err))
	}
	return map[string]any{"ok": true, "message": "Linux computers on " + strings.Join(nets, ", ") + " can now mount " + s.Name + "."}, nil
}
