package fake

// Stand-in TrueNAS methods for the home dashboard and settings: general
// settings, network, updates, UPS, mail and alert services, configuration
// download, power and live reporting numbers. State lives in
// s.Ext["system.state"].

import (
	"encoding/json"
	"fmt"
	"math"
	"net/netip"
	"regexp"
	"sort"
	"strings"
	"time"
)

// SysIface is a network port of the stand-in NAS, or a bridge over ports.
type SysIface struct {
	Name     string
	MAC      string
	Link     bool
	DHCP     bool
	DHCPAddr string // what the "router" hands out when DHCP is on
	Aliases  []SysAlias
	Desc     string
	Type     string   // "" or PHYSICAL, or BRIDGE
	Members  []string // a bridge's ports
	IPv6Auto bool
}

// SysAlias is a fixed address on a port.
type SysAlias struct {
	Type    string `json:"type"`
	Address string `json:"address"`
	Netmask int    `json:"netmask"`
}

// SysNet is the global network configuration.
type SysNet struct {
	Domain   string
	Gateway  string // "" means use the DHCP one
	NS       [3]string
	DHCPGW   string
	DHCPDNS  []string
	HTTPProx string
}

// SysState is the system feature's fake state.
type SysState struct {
	Ifaces []*SysIface
	Net    SysNet

	pendingIfaces []*SysIface
	pendingNet    *SysNet
	rollbackTimer *time.Timer
	rollbackAt    time.Time

	// Updates.
	UpdateProfile   string
	UpdateAutocheck bool
	UpdateAvailable string // version offered by the "update server"; "" for none
	UpdateApplied   bool
	UpdateOffline   bool // the update server cannot be reached

	UPS  map[string]any
	Mail map[string]any
	// MailSent records test mails (subject and recipients only).
	MailSent      []map[string]any
	AlertServices []map[string]any

	// Fail makes the named methods fail, for tests of partial failure.
	Fail map[string]bool

	Reboots, Shutdowns int
}

// Sys returns the system state. Call with Mu held.
func (s *Server) Sys() *SysState {
	if st, ok := s.Ext["system.state"].(*SysState); ok {
		return st
	}
	st := &SysState{Fail: map[string]bool{}}
	s.Ext["system.state"] = st
	return st
}

func cloneIfaces(in []*SysIface) []*SysIface {
	out := make([]*SysIface, 0, len(in))
	for _, i := range in {
		c := *i
		c.Aliases = append([]SysAlias{}, i.Aliases...)
		c.Members = append([]string{}, i.Members...)
		out = append(out, &c)
	}
	return out
}

func (st *SysState) iface(name string) *SysIface {
	for _, i := range st.Ifaces {
		if i.Name == name {
			return i
		}
	}
	return nil
}

func prefixBroadcast(addr string, bits int) string {
	p, err := netip.ParsePrefix(fmt.Sprintf("%s/%d", addr, bits))
	if err != nil || !p.Addr().Is4() {
		return ""
	}
	a := p.Masked().Addr().As4()
	v := uint32(a[0])<<24 | uint32(a[1])<<16 | uint32(a[2])<<8 | uint32(a[3])
	v |= (1 << (32 - bits)) - 1
	return fmt.Sprintf("%d.%d.%d.%d", v>>24, (v>>16)&255, (v>>8)&255, v&255)
}

// liveAliases are the addresses a port has right now.
func (i *SysIface) liveAliases() []SysAlias {
	if !i.Link {
		return []SysAlias{}
	}
	out := []SysAlias{}
	if i.DHCP && i.DHCPAddr != "" {
		out = append(out, SysAlias{Type: "INET", Address: i.DHCPAddr, Netmask: 24})
	}
	out = append(out, i.Aliases...)
	return out
}

func (i *SysIface) entry() map[string]any {
	live := []map[string]any{}
	for _, a := range i.liveAliases() {
		live = append(live, map[string]any{"type": a.Type, "address": a.Address, "netmask": a.Netmask, "broadcast": prefixBroadcast(a.Address, a.Netmask)})
	}
	link, media, flags := "LINK_STATE_DOWN", "", []string{"BROADCAST", "MULTICAST"}
	if i.Link {
		link, media = "LINK_STATE_UP", "1000baseT <full-duplex>"
		flags = []string{"UP", "BROADCAST", "RUNNING", "MULTICAST", "LOWER_UP"}
	}
	aliases := []map[string]any{}
	for _, a := range i.Aliases {
		aliases = append(aliases, map[string]any{"type": a.Type, "address": a.Address, "netmask": a.Netmask})
	}
	typ, members := "PHYSICAL", []string{}
	if i.Type == "BRIDGE" {
		typ, members = "BRIDGE", append(members, i.Members...)
	}
	return map[string]any{
		"id": i.Name, "name": i.Name, "fake": false, "type": typ, "description": i.Desc,
		"aliases": aliases, "ipv4_dhcp": i.DHCP, "ipv6_auto": i.IPv6Auto, "mtu": nil,
		"lag_ports": []any{}, "bridge_members": members, "stp": true, "enable_learning": true,
		"state": map[string]any{
			"name": i.Name, "orig_name": i.Name, "description": i.Desc, "mtu": 1500, "cloned": false,
			"flags": flags, "nd6_flags": []any{}, "capabilities": []any{}, "link_state": link,
			"media_type": "Ethernet", "media_subtype": "autoselect", "active_media_type": "Ethernet",
			"active_media_subtype": media, "supported_media": []any{"autoselect"}, "media_options": nil,
			"link_address": i.MAC, "permanent_link_address": i.MAC, "hardware_link_address": i.MAC,
			"aliases": live, "vrrp_config": []any{}, "ports": []any{},
		},
	}
}

func (s *Server) netConfig() map[string]any {
	st := s.Sys()
	n := st.Net
	gw := n.Gateway
	dns := [3]string{}
	anyDHCP := false
	for _, i := range st.Ifaces {
		if i.DHCP && i.Link {
			anyDHCP = true
		}
	}
	if gw == "" && anyDHCP {
		gw = n.DHCPGW
	}
	for k := range dns {
		dns[k] = n.NS[k]
		if n.NS[0] == "" && anyDHCP && k < len(n.DHCPDNS) {
			dns[k] = n.DHCPDNS[k]
		}
	}
	return map[string]any{
		"id": 1, "hostname": s.Hostname, "domain": n.Domain, "ipv4gateway": n.Gateway, "ipv6gateway": "",
		"nameserver1": n.NS[0], "nameserver2": n.NS[1], "nameserver3": n.NS[2], "httpproxy": n.HTTPProx,
		"hosts": []any{}, "domains": []any{}, "hostname_local": s.Hostname, "hostname_b": nil, "hostname_virtual": nil,
		"service_announcement": map[string]any{"netbios": false, "mdns": true, "wsd": true},
		"activity":             map[string]any{"type": "DENY", "activities": []any{}},
		"state": map[string]any{"ipv4gateway": gw, "ipv6gateway": "", "nameserver1": dns[0], "nameserver2": dns[1],
			"nameserver3": dns[2], "hosts": []any{}},
	}
}

var fakeHostnameRE = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

var fakeUPSDrivers = map[string]string{
	"usbhid-ups$Back-UPS ES 700":    "APC Back-UPS ES 700 (usbhid-ups)",
	"usbhid-ups$Back-UPS Pro 1500":  "APC Back-UPS Pro 1500 (usbhid-ups)",
	"usbhid-ups$Smart-UPS 1500":     "APC Smart-UPS 1500 USB (usbhid-ups)",
	"usbhid-ups$CP1500PFCLCD":       "CyberPower CP1500PFCLCD (usbhid-ups)",
	"usbhid-ups$CP850PFCLCD":        "CyberPower CP850PFCLCD (usbhid-ups)",
	"usbhid-ups$5E":                 "Eaton 5E (usbhid-ups)",
	"usbhid-ups$Ellipse ECO":        "Eaton Ellipse ECO (usbhid-ups)",
	"nutdrv_qx$Various":             "Various Megatec / Q1 USB (nutdrv_qx)",
	"blazer_usb$Various":            "Various USB (blazer_usb)",
	"snmp-ups$Network Management":   "APC Network Management Card (snmp-ups)",
	"apcsmart$Smart-UPS serial":     "APC Smart-UPS serial cable (apcsmart)",
	"genericups upstype=1$Back-UPS": "APC Back-UPS simple signalling (genericups)",
}

// Timezones offered by the stand-in.
var fakeTimezones = []string{
	"Africa/Johannesburg", "Africa/Lagos", "America/Chicago", "America/Denver", "America/Los_Angeles",
	"America/Mexico_City", "America/New_York", "America/Sao_Paulo", "America/Toronto", "Asia/Dubai",
	"Asia/Kolkata", "Asia/Shanghai", "Asia/Singapore", "Asia/Tokyo", "Australia/Sydney", "Europe/Amsterdam",
	"Europe/Berlin", "Europe/London", "Europe/Madrid", "Europe/Paris", "Europe/Rome", "Europe/Stockholm",
	"Pacific/Auckland", "Etc/UTC",
}

func shortVersion(v string) string { return strings.TrimPrefix(v, "TrueNAS-") }

func (s *Server) sysFail(method string) error {
	if s.Sys().Fail[method] {
		return Errorf("[EFAULT] %s failed (test)", method)
	}
	return nil
}

func failable(name string, m Method) {
	Register(name, func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
		if err := s.sysFail(name); err != nil {
			return nil, err
		}
		return m(s, sess, p)
	})
}

func init() {
	Seed(func(s *Server) {
		st := s.Sys()
		st.Ifaces = []*SysIface{
			{Name: "eno1", MAC: "3c:ec:ef:12:34:56", Link: true, DHCP: true, DHCPAddr: "192.168.1.50"},
			{Name: "eno2", MAC: "3c:ec:ef:12:34:57", Link: false, DHCP: false},
		}
		st.Net = SysNet{DHCPGW: "192.168.1.1", DHCPDNS: []string{"192.168.1.1"}}
		st.UpdateProfile, st.UpdateAutocheck = "GENERAL", true
		if shortVersion(s.Version) == "25.10.9" {
			st.UpdateAvailable = "25.10.10"
		}
		st.UPS = map[string]any{
			"id": 1, "mode": "MASTER", "identifier": "ups", "remotehost": "", "remoteport": 3493, "driver": "",
			"port": "", "options": "", "optionsupsd": "", "description": "", "shutdown": "BATT", "shutdowntimer": 30,
			"shutdowncmd": nil, "nocommwarntime": nil, "monuser": "upsmon", "monpwd": "fixmepass", "extrausers": "",
			"rmonitor": false, "hostsync": 15, "powerdown": true, "complete_identifier": "ups@localhost:3493",
		}
		st.Mail = map[string]any{
			"id": 1, "fromemail": "", "fromname": "", "outgoingserver": "", "port": 25, "security": "PLAIN",
			"smtp": false, "user": nil, "pass": nil, "oauth": nil,
		}
		st.AlertServices = []map[string]any{}
		s.AddAlert("NTPHealthCheck", "WARNING", "NTP health check failed - No Active NTP peers: [{'pool.ntp.org': 'No route to host'}]")
		s.AddAlert("HasUpdate", "INFO", "A system update is available. Go to System → Update to download and apply the update.")
		// They were raised a while ago, not when the demo started.
		for _, a := range s.Alerts {
			switch a.Klass {
			case "NTPHealthCheck":
				a.Time = time.Now().Add(-5*time.Hour - 12*time.Minute)
			case "HasUpdate":
				a.Time = time.Now().Add(-26 * time.Hour)
			}
		}
	})

	// ---- general ----
	Register("system.general.config", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		return s.generalConfig(), nil
	})
	Register("system.general.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a map[string]any
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		if tz, ok := a["timezone"].(string); ok {
			if !contains(fakeTimezones, tz) {
				return nil, Errorf("[EINVAL] general_settings.timezone: Timezone not known")
			}
			s.TimeZone = tz
		}
		return s.generalConfig(), nil
	})
	Register("system.general.timezone_choices", func(*Server, *Session, []json.RawMessage) (any, error) {
		out := map[string]string{}
		for _, z := range fakeTimezones {
			out[z] = z
		}
		return out, nil
	})

	// ---- network configuration ----
	failable("network.configuration.config", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		return s.netConfig(), nil
	})
	Register("network.configuration.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a map[string]any
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		st := s.Sys()
		if h, ok := a["hostname"].(string); ok {
			if !fakeHostnameRE.MatchString(h) {
				return nil, Errorf("[EINVAL] global_configuration_update.hostname: Invalid hostname")
			}
			s.Hostname = h
		}
		if d, ok := a["domain"].(string); ok {
			st.Net.Domain = d
		}
		if g, ok := a["ipv4gateway"].(string); ok {
			if g != "" {
				if _, err := netip.ParseAddr(g); err != nil {
					return nil, Errorf("[EINVAL] global_configuration_update.ipv4gateway: Not a valid IP address")
				}
			}
			st.Net.Gateway = g
		}
		for k := range st.Net.NS {
			if v, ok := a[fmt.Sprintf("nameserver%d", k+1)].(string); ok {
				st.Net.NS[k] = v
			}
		}
		return s.netConfig(), nil
	})

	// ---- interfaces ----
	failable("interface.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		rows := []map[string]any{}
		for _, i := range s.Sys().Ifaces {
			rows = append(rows, i.entry())
		}
		return Query(rows, filters, opts)
	})
	Register("interface.websocket_local_ip", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		for _, i := range s.Sys().Ifaces {
			if a := i.liveAliases(); len(a) > 0 {
				return a[0].Address, nil
			}
		}
		return nil, nil
	})
	Register("interface.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id string
		var a struct {
			DHCP    *bool       `json:"ipv4_dhcp"`
			IPv6    *bool       `json:"ipv6_auto"`
			Aliases *[]SysAlias `json:"aliases"`
			Desc    *string     `json:"description"`
		}
		if err := Arg(p, 0, &id); err != nil {
			return nil, err
		}
		if err := Arg(p, 1, &a); err != nil {
			return nil, err
		}
		st := s.Sys()
		i := st.iface(id)
		if i == nil {
			return nil, Errorf("[ENOENT] Interface %s not found", id)
		}
		if a.Aliases != nil {
			for _, al := range *a.Aliases {
				if _, err := netip.ParseAddr(al.Address); err != nil || al.Netmask < 1 || al.Netmask > 32 {
					return nil, Errorf("[EINVAL] interface_update.aliases: Invalid address %s/%d", al.Address, al.Netmask)
				}
			}
		}
		if st.pendingIfaces == nil {
			st.pendingIfaces = cloneIfaces(st.Ifaces)
			n := st.Net
			st.pendingNet = &n
		}
		if a.DHCP != nil {
			i.DHCP = *a.DHCP
		}
		if a.IPv6 != nil {
			i.IPv6Auto = *a.IPv6
		}
		if a.Aliases != nil {
			i.Aliases = []SysAlias{}
			for _, al := range *a.Aliases {
				if al.Type == "" {
					al.Type = "INET"
				}
				i.Aliases = append(i.Aliases, al)
			}
		}
		if a.Desc != nil {
			i.Desc = *a.Desc
		}
		return i.entry(), nil
	})
	// interface.create, for bridges (what OpenHex makes for virtual machines).
	Register("interface.create", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			Name    string     `json:"name"`
			Type    string     `json:"type"`
			Desc    string     `json:"description"`
			DHCP    bool       `json:"ipv4_dhcp"`
			IPv6    bool       `json:"ipv6_auto"`
			Aliases []SysAlias `json:"aliases"`
			Members []string   `json:"bridge_members"`
		}
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		st := s.Sys()
		if a.Type != "BRIDGE" {
			return nil, Errorf("[EINVAL] interface_create.type: the stand-in TrueNAS only makes bridges")
		}
		if a.Name == "" {
			for n := 0; ; n++ {
				if st.iface(fmt.Sprintf("br%d", n)) == nil {
					a.Name = fmt.Sprintf("br%d", n)
					break
				}
			}
		}
		if !regexp.MustCompile(`^br[0-9]+$`).MatchString(a.Name) {
			return nil, Errorf("[EINVAL] interface_create.name: Bridge interface must start with \"br\" followed by an unique number.")
		}
		if st.iface(a.Name) != nil {
			return nil, Errorf("[EINVAL] interface_create.name: Interface name is already in use.")
		}
		var first *SysIface
		for k, m := range a.Members {
			i := st.iface(m)
			if i == nil || i.Type == "BRIDGE" {
				return nil, Errorf("[EINVAL] interface_create.bridge_members.%d: Not a valid interface.", k)
			}
			for _, o := range st.Ifaces {
				if o.Type == "BRIDGE" && contains(o.Members, m) {
					return nil, Errorf("[EINVAL] interface_create.bridge_members.%d: Interface %s is currently in use by %s.", k, m, o.Name)
				}
			}
			for _, d := range s.vms().Devices {
				if d.Attrs["dtype"] == "NIC" && d.Attrs["nic_attach"] == m {
					if vm := s.vms().vm(d.VM); vm != nil {
						return nil, Errorf("[EINVAL] interface_create.bridge_members.%d: Interface %s is currently in use by %v (NIC device attached directly to it). Attach the device to the bridge instead.", k, m, vm.Conf["name"])
					}
				}
			}
			if first == nil {
				first = i
			}
		}
		if a.DHCP {
			for _, o := range st.Ifaces {
				if o.DHCP {
					return nil, Errorf("[EINVAL] interface_create.ipv4_dhcp: Only one interface can be used for DHCP.")
				}
			}
		}
		for _, al := range a.Aliases {
			if _, err := netip.ParseAddr(al.Address); err != nil || al.Netmask < 1 || al.Netmask > 128 {
				return nil, Errorf("[EINVAL] interface_create.aliases: Invalid address %s/%d", al.Address, al.Netmask)
			}
		}
		if st.pendingIfaces == nil {
			st.pendingIfaces = cloneIfaces(st.Ifaces)
			n := st.Net
			st.pendingNet = &n
		}
		br := &SysIface{Name: a.Name, Type: "BRIDGE", Members: a.Members, DHCP: a.DHCP, IPv6Auto: a.IPv6, Desc: a.Desc, Aliases: []SysAlias{}}
		for _, al := range a.Aliases {
			if al.Type == "" {
				al.Type = "INET"
			}
			br.Aliases = append(br.Aliases, al)
		}
		if first != nil {
			// The bridge takes its first port's hardware address, so the
			// router hands it the same automatic address.
			br.MAC, br.Link, br.DHCPAddr = first.MAC, first.Link, first.DHCPAddr
		}
		st.Ifaces = append(st.Ifaces, br)
		return br.entry(), nil
	})
	Register("interface.has_pending_changes", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		return s.Sys().pendingIfaces != nil, nil
	})
	Register("interface.network_config_to_be_removed", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		st := s.Sys()
		out := []string{}
		if st.Net.Gateway == "" {
			out = append(out, "ipv4gateway")
		}
		if st.Net.NS[0] == "" {
			out = append(out, "nameserver1")
		}
		return out, nil
	})
	Register("interface.save_network_config", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a map[string]string
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		st := s.Sys()
		if st.pendingIfaces == nil {
			return nil, Errorf("[EFAULT] There are no pending interface changes.")
		}
		gw, err := netip.ParseAddr(a["ipv4gateway"])
		if err != nil {
			return nil, Errorf("[EINVAL] config.ipv4gateway: Not a valid IPv4 address")
		}
		reachable := false
		for _, i := range st.Ifaces {
			for _, al := range i.Aliases {
				if pr, err := netip.ParsePrefix(fmt.Sprintf("%s/%d", al.Address, al.Netmask)); err == nil && pr.Masked().Contains(gw) {
					reachable = true
				}
			}
		}
		if !reachable {
			return nil, Errorf("[EFAULT] '%s' is not reachable from any interface on the system.", gw)
		}
		st.Net.Gateway = gw.String()
		for k := range st.Net.NS {
			st.Net.NS[k] = a[fmt.Sprintf("nameserver%d", k+1)]
		}
		return nil, nil
	})
	Register("interface.commit", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		opts := struct {
			Rollback bool `json:"rollback"`
			Timeout  int  `json:"checkin_timeout"`
		}{true, 60}
		_ = Arg(p, 0, &opts)
		st := s.Sys()
		ok := false
		for _, i := range st.Ifaces {
			if i.DHCP || len(i.Aliases) > 0 {
				ok = true
			}
		}
		if !ok {
			err := Errorf("[EINVAL] interface.commit: One interface must be configured with DHCP or a static IP address.")
			if opts.Rollback {
				s.sysRollback()
			}
			return nil, err
		}
		if st.rollbackTimer != nil {
			st.rollbackTimer.Stop()
			st.rollbackTimer = nil
		}
		if opts.Rollback && opts.Timeout > 0 && st.pendingIfaces != nil {
			st.rollbackAt = time.Now().Add(time.Duration(opts.Timeout) * time.Second)
			var t *time.Timer
			t = time.AfterFunc(time.Duration(opts.Timeout)*time.Second, func() {
				s.Mu.Lock()
				defer s.Mu.Unlock()
				if s.Sys().rollbackTimer == t {
					s.sysRollback()
				}
			})
			st.rollbackTimer = t
		} else {
			st.pendingIfaces, st.pendingNet = nil, nil
		}
		return nil, nil
	})
	Register("interface.checkin", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		st := s.Sys()
		if st.rollbackTimer != nil {
			st.rollbackTimer.Stop()
		}
		st.rollbackTimer, st.pendingIfaces, st.pendingNet = nil, nil, nil
		return nil, nil
	})
	Register("interface.cancel_rollback", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		st := s.Sys()
		if st.rollbackTimer != nil {
			st.rollbackTimer.Stop()
		}
		st.rollbackTimer = nil
		return nil, nil
	})
	Register("interface.checkin_waiting", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		st := s.Sys()
		if st.rollbackTimer == nil {
			return nil, nil
		}
		left := int(time.Until(st.rollbackAt).Seconds())
		if left <= 0 {
			return nil, nil
		}
		return left, nil
	})
	Register("interface.rollback", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		s.sysRollback()
		return nil, nil
	})

	// ---- updates ----
	Register("update.config", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		st := s.Sys()
		return map[string]any{"id": 1, "autocheck": st.UpdateAutocheck, "profile": st.UpdateProfile}, nil
	})
	Register("update.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			Autocheck *bool   `json:"autocheck"`
			Profile   *string `json:"profile"`
		}
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		st := s.Sys()
		if a.Autocheck != nil {
			st.UpdateAutocheck = *a.Autocheck
		}
		if a.Profile != nil {
			st.UpdateProfile = *a.Profile
		}
		return map[string]any{"id": 1, "autocheck": st.UpdateAutocheck, "profile": st.UpdateProfile}, nil
	})
	Register("update.status", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		st := s.Sys()
		errResult := func(name, reason string) map[string]any {
			return map[string]any{"code": "ERROR", "status": nil, "update_download_progress": nil,
				"error": map[string]any{"errname": name, "reason": reason}}
		}
		switch {
		case st.UpdateApplied:
			return errResult("EREBOOTREQUIRED", "System update was already applied, system reboot is required."), nil
		case st.UpdateOffline:
			return errResult("ENETUNREACH", "Error while fetching update manifest: Cannot connect to host update.sys.truenas.net:443"), nil
		}
		var nv any
		if st.UpdateAvailable != "" && st.UpdateAvailable != shortVersion(s.Version) {
			nv = map[string]any{"version": st.UpdateAvailable, "manifest": map[string]any{}, "release_notes": nil,
				"release_notes_url": "https://www.truenas.com/docs/scale/25.10/gettingstarted/scalereleasenotes/#" + st.UpdateAvailable}
		}
		return map[string]any{"code": "NORMAL", "error": nil, "update_download_progress": nil,
			"status": map[string]any{
				"current_version": map[string]any{"train": "TrueNAS-SCALE-Goldeye", "profile": "GENERAL", "matches_profile": true},
				"new_version":     nv,
			}}, nil
	})
	Register("update.download", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		st := s.Sys()
		if st.UpdateOffline {
			return s.StartJob("update.download", func() (any, error) {
				return nil, Errorf("Error while fetching update manifest: Cannot connect to host")
			}), nil
		}
		return s.StartJob("update.download", func() (any, error) { return true, nil }), nil
	})
	Register("update.run", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			Reboot  bool    `json:"reboot"`
			Version *string `json:"version"`
		}
		_ = Arg(p, 0, &a)
		st := s.Sys()
		offline, target := st.UpdateOffline, st.UpdateAvailable
		if a.Version != nil && *a.Version != "" {
			target = *a.Version
		}
		if st.UpdateApplied {
			return nil, Errorf("[EFAULT] System update was already applied, system reboot is required.")
		}
		return s.StartJob("update.run", func() (any, error) {
			if offline {
				return nil, Errorf("Error while fetching update manifest: Cannot connect to host update.sys.truenas.net:443")
			}
			if target == "" || target == shortVersion(s.versionLocked()) {
				return nil, Errorf("No update available")
			}
			s.Mu.Lock()
			defer s.Mu.Unlock()
			st := s.Sys()
			st.UpdateApplied = true
			s.ClearAlert("HasUpdate")
			s.bootEnvInstalled(target)
			if a.Reboot {
				s.Version = "TrueNAS-" + target
				st.UpdateApplied, st.UpdateAvailable = false, ""
				s.Started = time.Now()
				st.Reboots++
				s.bootEnvStarted(target)
			}
			return true, nil
		}), nil
	})

	// ---- power ----
	power := func(kind string) Method {
		return func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
			var reason string
			if err := Arg(p, 0, &reason); err != nil {
				return nil, err
			}
			if strings.TrimSpace(reason) == "" {
				return nil, Errorf("[EINVAL] %s.reason: Field required", kind)
			}
			return s.StartJob(kind, func() (any, error) {
				s.Mu.Lock()
				defer s.Mu.Unlock()
				st := s.Sys()
				if kind == "system.reboot" {
					st.Reboots++
					s.Started = time.Now()
					if st.UpdateApplied {
						st.UpdateApplied = false
						s.bootEnvStarted(st.UpdateAvailable)
						s.Version = "TrueNAS-" + st.UpdateAvailable
						st.UpdateAvailable = ""
					}
				} else {
					st.Shutdowns++
				}
				return nil, nil
			}), nil
		}
	}
	Register("system.reboot", power("system.reboot"))
	Register("system.shutdown", power("system.shutdown"))

	// ---- UPS ----
	Register("ups.config", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		return s.Sys().UPS, nil
	})
	Register("ups.driver_choices", func(*Server, *Session, []json.RawMessage) (any, error) {
		return fakeUPSDrivers, nil
	})
	Register("ups.port_choices", func(*Server, *Session, []json.RawMessage) (any, error) {
		return []string{"/dev/ttyS0", "/dev/ttyS1", "auto"}, nil
	})
	Register("ups.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a map[string]any
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		st := s.Sys()
		merged := map[string]any{}
		for k, v := range st.UPS {
			merged[k] = v
		}
		for k, v := range a {
			if k == "id" || k == "complete_identifier" {
				return nil, Errorf("[EINVAL] ups_update.%s: Extra inputs are not permitted", k)
			}
			merged[k] = v
		}
		if mode, _ := merged["mode"].(string); mode == "MASTER" {
			if port, _ := merged["port"].(string); port == "" {
				return nil, Errorf("[EINVAL] ups_update.port: This field is required")
			}
			drv, _ := merged["driver"].(string)
			if drv == "" {
				return nil, Errorf("[EINVAL] ups_update.driver: This field is required")
			}
			if _, ok := fakeUPSDrivers[drv]; !ok {
				return nil, Errorf("[EINVAL] ups_update.driver: Driver selected does not match local machine's driver list")
			}
		}
		if sh, _ := merged["shutdown"].(string); sh != "BATT" && sh != "LOWBATT" {
			return nil, Errorf("[EINVAL] ups_update.shutdown: Input should be 'LOWBATT' or 'BATT'")
		}
		merged["complete_identifier"] = fmt.Sprintf("%v@localhost:%v", merged["identifier"], merged["remoteport"])
		st.UPS = merged
		return merged, nil
	})

	// ---- mail and alert services ----
	Register("mail.config", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		return s.Sys().Mail, nil
	})
	Register("mail.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a map[string]any
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		st := s.Sys()
		for k, v := range a {
			if k == "id" {
				return nil, Errorf("[EINVAL] mail_update.id: Extra inputs are not permitted")
			}
			st.Mail[k] = v
		}
		if from, _ := st.Mail["fromemail"].(string); from != "" && !strings.Contains(from, "@") {
			return nil, Errorf("[EINVAL] mail_update.fromemail: Not a valid email address")
		}
		if sec, _ := st.Mail["security"].(string); sec != "PLAIN" && sec != "SSL" && sec != "TLS" {
			return nil, Errorf("[EINVAL] mail_update.security: Input should be 'PLAIN', 'SSL' or 'TLS'")
		}
		return st.Mail, nil
	})
	Register("mail.send", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var msg struct {
			Subject string   `json:"subject"`
			To      []string `json:"to"`
		}
		var cfg map[string]any
		if err := Arg(p, 0, &msg); err != nil {
			return nil, err
		}
		_ = Arg(p, 1, &cfg)
		st := s.Sys()
		eff := map[string]any{}
		for k, v := range st.Mail {
			eff[k] = v
		}
		for k, v := range cfg {
			eff[k] = v
		}
		server, _ := eff["outgoingserver"].(string)
		oauth, _ := eff["oauth"].(map[string]any)
		return s.StartJob("mail.send", func() (any, error) {
			if server == "" && len(oauth) == 0 {
				return nil, Errorf("You must provide an outgoing mailserver and mail server port when sending mail")
			}
			if strings.HasPrefix(server, "fail.") {
				return nil, Errorf("[Errno 111] Connection refused")
			}
			s.Mu.Lock()
			defer s.Mu.Unlock()
			s.Sys().MailSent = append(s.Sys().MailSent, map[string]any{"subject": msg.Subject, "to": msg.To})
			return true, nil
		}), nil
	})
	Register("mail.local_administrator_email", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		if u := s.FindUser("truenas_admin"); u != nil && u.Email != nil {
			return *u.Email, nil
		}
		return nil, nil
	})
	Register("alertservice.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		return Query(s.Sys().AlertServices, filters, opts)
	})
	alertSvc := func(s *Server, id int, p json.RawMessage) (map[string]any, error) {
		var a struct {
			Name       string         `json:"name"`
			Attributes map[string]any `json:"attributes"`
			Level      string         `json:"level"`
			Enabled    *bool          `json:"enabled"`
		}
		if err := json.Unmarshal(p, &a); err != nil {
			return nil, Errorf("bad argument: %v", err)
		}
		if a.Name == "" {
			return nil, Errorf("[EINVAL] alert_service_create.name: Field required")
		}
		levels := []string{"INFO", "NOTICE", "WARNING", "ERROR", "CRITICAL", "ALERT", "EMERGENCY"}
		if !contains(levels, a.Level) {
			return nil, Errorf("[EINVAL] alert_service_create.level: Invalid level")
		}
		if t, _ := a.Attributes["type"].(string); t == "" {
			return nil, Errorf("[EINVAL] alert_service_create.attributes.type: Field required")
		}
		en := true
		if a.Enabled != nil {
			en = *a.Enabled
		}
		title := a.Attributes["type"]
		if title == "Mail" {
			title = "Email"
		}
		return map[string]any{"id": id, "name": a.Name, "attributes": a.Attributes, "level": a.Level, "enabled": en, "type__title": title}, nil
	}
	Register("alertservice.create", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		if len(p) == 0 {
			return nil, Errorf("missing argument")
		}
		row, err := alertSvc(s, 0, p[0])
		if err != nil {
			return nil, err
		}
		row["id"] = s.NextID("alertservice")
		st := s.Sys()
		st.AlertServices = append(st.AlertServices, row)
		return row, nil
	})
	Register("alertservice.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		if err := Arg(p, 0, &id); err != nil || len(p) < 2 {
			return nil, Errorf("bad arguments")
		}
		st := s.Sys()
		for i, r := range st.AlertServices {
			if r["id"] == id {
				row, err := alertSvc(s, id, p[1])
				if err != nil {
					return nil, err
				}
				st.AlertServices[i] = row
				return row, nil
			}
		}
		return nil, Errorf("[ENOENT] Alert service %d does not exist", id)
	})
	Register("alertservice.delete", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		_ = Arg(p, 0, &id)
		st := s.Sys()
		for i, r := range st.AlertServices {
			if r["id"] == id {
				st.AlertServices = append(st.AlertServices[:i], st.AlertServices[i+1:]...)
				return true, nil
			}
		}
		return nil, Errorf("[ENOENT] Alert service %d does not exist", id)
	})

	// ---- configuration download ----
	Register("config.save", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		return s.StartJob("config.save", func() (any, error) { return nil, nil }), nil
	})
	Register("core.download", func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
		var method, filename string
		var args []json.RawMessage
		if err := Arg(p, 0, &method); err != nil {
			return nil, err
		}
		_ = Arg(p, 1, &args)
		_ = Arg(p, 2, &filename)
		var body []byte
		if method == "filesystem.get" {
			// filesystem.get is a job with an output pipe on real TrueNAS; the
			// stand-in serves made-up contents for files in its file tree.
			var path string
			_ = Arg(args, 0, &path)
			b, ok := s.DemoFile(path)
			if !ok {
				return nil, Errorf("[ENOENT] %s: file not found", path)
			}
			body = b
		} else {
			registryMu.Lock()
			m, ok := registry[method]
			registryMu.Unlock()
			if !ok {
				return nil, Errorf("Method does not exist: %s", method)
			}
			if _, err := m(s, sess, args); err != nil {
				return nil, err
			}
			body = []byte("# OpenHex stand-in TrueNAS: demo download from " + method + "\n")
			if method == "config.save" {
				var o struct {
					Secretseed bool `json:"secretseed"`
				}
				_ = Arg(args, 0, &o)
				body = demoSettingsFile(o.Secretseed)
			}
		}
		id := s.StartJob("core.download", func() (any, error) { return nil, nil })
		token := fmt.Sprintf("demo%d", id)
		s.Ext[fmt.Sprintf("download:%d", id)] = Download{Token: token, Name: filename, Body: body}
		return []any{id, fmt.Sprintf("/_download/%d?auth_token=%s", id, token)}, nil
	})

	// ---- live numbers ----
	failable("reporting.netdata_get_data", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var graphs []struct {
			Name       string  `json:"name"`
			Identifier *string `json:"identifier"`
		}
		var q struct {
			Start *float64 `json:"start"`
			End   *float64 `json:"end"`
		}
		if err := Arg(p, 0, &graphs); err != nil {
			return nil, err
		}
		_ = Arg(p, 1, &q)
		end := float64(time.Now().Unix())
		if q.End != nil {
			end = *q.End
		}
		start := end - 3600
		if q.Start != nil {
			start = *q.Start
		}
		// Netdata keeps per-second points and returns at most a few thousand;
		// the stand-in spaces its points so a long span stays small.
		if end-start > 24*3600 {
			start = end - 24*3600
		}
		step := math.Max(2, math.Floor((end-start)/300))
		upsOn := false
		if svc := s.FindService("ups"); svc != nil && svc.State == "RUNNING" {
			upsOn = true
		}
		out := []map[string]any{}
		for _, g := range graphs {
			ident := ""
			if g.Identifier != nil {
				ident = *g.Identifier
			}
			var legend []string
			var val func(t float64) []any
			switch g.Name {
			case "cpu":
				legend = []string{"time", "cpu"}
				// A calm base with slow swells and the odd busy spell.
				val = func(t float64) []any {
					v := 11 + 4*math.Sin(t/9) + 2*math.Sin(t/2.3) + 5*math.Sin(t/610) + 22*math.Pow(math.Max(0, math.Sin(t/377)), 12)
					return []any{math.Round(v*10) / 10}
				}
			case "memory":
				legend = []string{"time", "available"}
				val = func(t float64) []any {
					return []any{float64(int64(float64(int64(32)<<30) * (0.57 + 0.025*math.Sin(t/40) + 0.04*math.Sin(t/900))))}
				}
			case "interface":
				i := s.Sys().iface(ident)
				if i == nil {
					return nil, Errorf("[ENOENT] Interface %q not found", ident)
				}
				legend = []string{"time", "received", "sent"}
				link := i.Link
				val = func(t float64) []any {
					if !link {
						return []any{0.0, 0.0}
					}
					burst := 14000 * math.Pow(math.Max(0, math.Sin(t/523)), 10)
					return []any{math.Round(2600 + 1500*math.Sin(t/5) + 700*math.Sin(t/1.7) + burst), math.Round(800 + 500*math.Sin(t/7+1) + burst/6)}
				}
			case "upscharge", "upsruntime":
				legend = []string{"time", g.Name}
				if !upsOn {
					out = append(out, map[string]any{"name": g.Name, "identifier": g.Identifier, "data": []any{}, "legend": legend,
						"start": int64(start), "end": int64(end), "aggregations": map[string]any{"min": map[string]any{}, "mean": map[string]any{}, "max": map[string]any{}}})
					continue
				}
				v := 100.0
				if g.Name == "upsruntime" {
					v = 1500
				}
				val = func(float64) []any { return []any{v} }
			case "load", "uptime", "disktemp", "cputemp", "disk", "arcsize", "processes":
				legend = []string{"time", "value"}
				val = func(float64) []any { return []any{0.0} }
			default:
				return nil, Errorf("[ENOENT] '%s' is not a valid graph plugin.", g.Name)
			}
			data := [][]any{}
			for t := math.Floor(start); t <= end; t += step {
				data = append(data, append([]any{int64(t)}, val(t)...))
			}
			out = append(out, map[string]any{"name": g.Name, "identifier": g.Identifier, "data": data, "legend": legend,
				"start": int64(start), "end": int64(end), "aggregations": map[string]any{"min": map[string]any{}, "mean": map[string]any{}, "max": map[string]any{}}})
		}
		return out, nil
	})
}

func (s *Server) generalConfig() map[string]any {
	return map[string]any{
		"id": 1, "ui_certificate": nil, "ui_httpsport": 443, "ui_httpsredirect": false,
		"ui_httpsprotocols": []string{"TLSv1.2", "TLSv1.3"}, "ui_port": 80, "ui_address": []string{"0.0.0.0"},
		"ui_v6address": []string{"::"}, "ui_allowlist": []string{}, "ui_consolemsg": false,
		"ui_x_frame_options": "SAMEORIGIN", "kbdmap": "us", "timezone": s.TimeZone, "usage_collection": false,
		"wizardshown": true, "usage_collection_is_set": true, "ds_auth": false,
	}
}

func (s *Server) versionLocked() string {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	return s.Version
}

// sysRollback restores the network settings saved before the last change. Call with Mu held.
func (s *Server) sysRollback() {
	st := s.Sys()
	if st.rollbackTimer != nil {
		st.rollbackTimer.Stop()
	}
	st.rollbackTimer = nil
	if st.pendingIfaces != nil {
		st.Ifaces = st.pendingIfaces
		sort.SliceStable(st.Ifaces, func(a, b int) bool { return st.Ifaces[a].Name < st.Ifaces[b].Name })
	}
	if st.pendingNet != nil {
		st.Net = *st.pendingNet
	}
	st.pendingIfaces, st.pendingNet = nil, nil
}
