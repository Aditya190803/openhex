package system

import (
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"

	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

// Network changes use TrueNAS's safe test-and-confirm flow:
//
//  1. interface.update stages the change (TrueNAS remembers the old settings),
//     interface.save_network_config stages the gateway and DNS servers.
//  2. interface.commit applies it with rollback on and a check-in timer.
//  3. The browser then asks OpenHex to keep it (interface.checkin). That call
//     only gets through when the browser still reaches OpenHex and OpenHex
//     still reaches TrueNAS. If it never arrives, TrueNAS puts the old
//     settings back by itself when the timer runs out.

// CheckinSeconds is how long TrueNAS waits for the "keep it" before undoing a network change.
var CheckinSeconds = 60

// PortView is one network port on the settings page.
type PortView struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Description string   `json:"description"`
	Link        bool     `json:"link"`
	Speed       string   `json:"speed"`
	MAC         string   `json:"mac"`
	DHCP        bool     `json:"dhcp"`
	Addresses   []string `json:"addresses"` // what it has now, a.b.c.d/nn
	Fixed       []string `json:"fixed"`     // fixed addresses set in TrueNAS
	OpenHex     bool     `json:"openhex"`   // OpenHex reaches TrueNAS through this port
	Bridge      string   `json:"bridge"`    // the bridge this port carries, if any
	Members     []string `json:"members"`   // a bridge's ports
}

func waitingSeconds(c *web.Ctx) (int, error) {
	var left *int
	if err := c.Call("interface.checkin_waiting", &left); err != nil {
		return 0, err
	}
	if left == nil {
		return 0, nil
	}
	return *left, nil
}

func openhexIP(c *web.Ctx) string {
	var ip *string
	if c.Call("interface.websocket_local_ip", &ip) != nil || ip == nil {
		return ""
	}
	return *ip
}

func getNetwork(c *web.Ctx) (any, error) {
	var ifaces []tnIface
	var cfg struct {
		Hostname string `json:"hostname"`
		Gateway  string `json:"ipv4gateway"`
		NS1      string `json:"nameserver1"`
		NS2      string `json:"nameserver2"`
		NS3      string `json:"nameserver3"`
		State    struct {
			Gateway string `json:"ipv4gateway"`
			NS1     string `json:"nameserver1"`
			NS2     string `json:"nameserver2"`
			NS3     string `json:"nameserver3"`
		} `json:"state"`
	}
	var ip string
	var left int
	var g group
	g.run("ports", func() error {
		var err error
		ifaces, err = physicalIfaces(c)
		return err
	})
	g.run("config", func() error { return c.Call("network.configuration.config", &cfg) })
	g.run("ip", func() error { ip = openhexIP(c); return nil })
	g.run("pending", func() error {
		var err error
		left, err = waitingSeconds(c)
		return err
	})
	if failed := g.wait(); len(failed) > 0 && (ifaces == nil || cfg.Hostname == "") {
		return nil, web.Fail(http.StatusBadGateway, "TrueNAS did not send its network settings. Try again.")
	}
	ports := []PortView{}
	carries := map[string]string{}
	for _, i := range ifaces {
		if i.Type == "BRIDGE" {
			for _, m := range i.Bridge {
				carries[m] = i.Name
			}
		}
	}
	for _, i := range ifaces {
		p := PortView{Name: i.Name, Type: i.Type, Description: i.Desc, Link: i.up(), Speed: speedWords(i.State.Media),
			MAC: i.State.MAC, DHCP: i.DHCP, Addresses: i.ipv4(), Fixed: []string{}, Bridge: carries[i.Name], Members: []string{}}
		if i.Type == "BRIDGE" {
			p.Members = append(p.Members, i.Bridge...)
		}
		for _, a := range i.Aliases {
			if a.Type == "INET" || a.Type == "" {
				p.Fixed = append(p.Fixed, fmt.Sprintf("%s/%d", a.Address, netmaskBits(a.Netmask)))
			}
		}
		for _, a := range p.Addresses {
			if ip != "" && strings.SplitN(a, "/", 2)[0] == ip {
				p.OpenHex = true
			}
		}
		ports = append(ports, p)
	}
	dns := []string{}
	for _, d := range []string{cfg.State.NS1, cfg.State.NS2, cfg.State.NS3} {
		if d != "" {
			dns = append(dns, d)
		}
	}
	var pending any
	if left > 0 {
		pending = map[string]any{"seconds": left}
	}
	return map[string]any{"ports": ports, "gateway": cfg.State.Gateway, "dns": dns, "openhex_ip": ip,
		"pending": pending, "checkin_seconds": CheckinSeconds, "vm_bridge": vmBridge(ifaces, ip)}, nil
}

// FixedAddress is a validated fixed-address request.
type FixedAddress struct {
	Address netip.Addr
	Prefix  int
	Gateway netip.Addr
	DNS     []netip.Addr
}

// ParseFixed checks a fixed address request and explains problems in plain words.
// address may be "192.168.1.20" (with prefix) or "192.168.1.20/24".
func ParseFixed(address string, prefix int, gateway string, dns []string) (FixedAddress, error) {
	var f FixedAddress
	address = strings.TrimSpace(address)
	if strings.Contains(address, "/") {
		p, err := netip.ParsePrefix(address)
		if err != nil {
			return f, bad("The address should look like 192.168.1.20/24.")
		}
		f.Address, prefix = p.Addr(), p.Bits()
	} else {
		a, err := netip.ParseAddr(address)
		if err != nil {
			return f, bad("The address should look like 192.168.1.20.")
		}
		f.Address = a
	}
	if !f.Address.Is4() {
		return f, bad("Use an IPv4 address, like 192.168.1.20.")
	}
	if prefix < 8 || prefix > 30 {
		return f, bad("The network size should be between /8 and /30. Most home networks use /24 (255.255.255.0).")
	}
	f.Prefix = prefix
	if f.Address.IsLoopback() || f.Address.IsMulticast() || f.Address.IsUnspecified() || f.Address.IsLinkLocalUnicast() {
		return f, bad("That address cannot be used for a NAS. Pick one from your home network, like 192.168.1.20.")
	}
	net := netip.PrefixFrom(f.Address, prefix).Masked()
	if f.Address == net.Addr() {
		return f, bad("That is the network's own address. Pick another number at the end.")
	}
	if f.Address == broadcast(net) {
		return f, bad("That is the network's broadcast address. Pick another number at the end.")
	}
	gw, err := netip.ParseAddr(strings.TrimSpace(gateway))
	if err != nil || !gw.Is4() {
		return f, bad("Enter your router's address (the gateway), like 192.168.1.1.")
	}
	if !net.Contains(gw) {
		return f, bad(fmt.Sprintf("The router (gateway) %s is not on the same network as %s/%d. Check both addresses.", gw, f.Address, prefix))
	}
	if gw == f.Address {
		return f, bad("The NAS and the router cannot have the same address.")
	}
	f.Gateway = gw
	for _, d := range dns {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		a, err := netip.ParseAddr(d)
		if err != nil {
			return f, bad(fmt.Sprintf("%q is not an address. DNS servers look like 192.168.1.1 or 1.1.1.1.", d))
		}
		f.DNS = append(f.DNS, a)
	}
	if len(f.DNS) > 3 {
		return f, bad("TrueNAS takes at most three DNS servers.")
	}
	return f, nil
}

func broadcast(p netip.Prefix) netip.Addr {
	a := p.Masked().Addr().As4()
	v := uint32(a[0])<<24 | uint32(a[1])<<16 | uint32(a[2])<<8 | uint32(a[3])
	v |= (1 << (32 - p.Bits())) - 1
	return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)})
}

func putInterface(c *web.Ctx) (any, error) {
	name := c.Path("name")
	var in struct {
		Mode    string   `json:"mode"` // dhcp | fixed
		Address string   `json:"address"`
		Prefix  int      `json:"prefix"`
		Gateway string   `json:"gateway"`
		DNS     []string `json:"dns"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	var fixed FixedAddress
	switch in.Mode {
	case "dhcp":
	case "fixed":
		var err error
		if fixed, err = ParseFixed(in.Address, in.Prefix, in.Gateway, in.DNS); err != nil {
			return nil, err
		}
	default:
		return nil, bad("Choose automatic (DHCP) or a fixed address.")
	}

	if left, err := waitingSeconds(c); err != nil {
		return nil, err
	} else if left > 0 {
		return nil, web.Fail(http.StatusConflict, "A network change is still being tested. Keep it or undo it first.")
	}
	ifaces, err := physicalIfaces(c)
	if err != nil {
		return nil, err
	}
	var port *tnIface
	for i := range ifaces {
		if ifaces[i].Name == name {
			port = &ifaces[i]
		}
	}
	if port == nil {
		return nil, web.Fail(http.StatusNotFound, fmt.Sprintf("There is no network port called %q.", name))
	}
	ip := openhexIP(c)
	onPort := false
	for _, a := range port.ipv4() {
		if strings.SplitN(a, "/", 2)[0] == ip {
			onPort = true
		}
	}
	if in.Mode == "fixed" && onPort && fixed.Address.String() != ip {
		return nil, bad(fmt.Sprintf("OpenHex talks to your NAS at %s through this port. If the NAS moves to %s, OpenHex loses contact and TrueNAS undoes the change after %d seconds. Keep %s here, or first point OpenHex at the new address.",
			ip, fixed.Address, CheckinSeconds, ip))
	}

	// Start from a clean slate: drop changes someone staged but never applied.
	var staged bool
	if err := c.Call("interface.has_pending_changes", &staged); err == nil && staged {
		if err := c.Call("interface.rollback", nil); err != nil {
			return nil, err
		}
	}
	undo := func(err error) error {
		_ = c.Call("interface.rollback", nil)
		return err
	}
	if in.Mode == "dhcp" {
		if err := c.Call("interface.update", nil, name, map[string]any{"ipv4_dhcp": true, "aliases": []any{}}); err != nil {
			return nil, undo(err)
		}
	} else {
		alias := map[string]any{"type": "INET", "address": fixed.Address.String(), "netmask": fixed.Prefix}
		if err := c.Call("interface.update", nil, name, map[string]any{"ipv4_dhcp": false, "aliases": []any{alias}}); err != nil {
			return nil, undo(err)
		}
		netcfg := map[string]any{"ipv4gateway": fixed.Gateway.String()}
		for i, d := range fixed.DNS {
			netcfg[fmt.Sprintf("nameserver%d", i+1)] = d.String()
		}
		if err := c.Call("interface.save_network_config", nil, netcfg); err != nil {
			return nil, undo(err)
		}
	}
	err = c.Call("interface.commit", nil, map[string]any{"rollback": true, "checkin_timeout": CheckinSeconds})
	if err != nil {
		var te *truenas.Error
		if errors.As(err, &te) {
			return nil, err // TrueNAS already put the old settings back
		}
		return nil, web.Fail(http.StatusBadGateway, fmt.Sprintf("OpenHex lost contact with your NAS while it applied the change. If contact does not come back, TrueNAS puts the old settings back within %d seconds.", CheckinSeconds))
	}
	return map[string]any{"pending": true, "seconds": CheckinSeconds}, nil
}

func keepNetwork(c *web.Ctx) (any, error) {
	left, err := waitingSeconds(c)
	if err != nil {
		return nil, err
	}
	if left <= 0 {
		return nil, web.Fail(http.StatusConflict, "No network change is waiting. If you made one, TrueNAS may already have put the old settings back.")
	}
	if err := c.Call("interface.checkin", nil); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "message": "Saved. Your NAS keeps the new network settings."}, nil
}

func undoNetwork(c *web.Ctx) (any, error) {
	if err := c.Call("interface.rollback", nil); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "message": "Undone. Your NAS is back on its old network settings."}, nil
}
