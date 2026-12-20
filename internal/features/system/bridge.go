package system

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

// "Let virtual machines reach the NAS": a virtual machine attached straight
// to a network port (macvtap) reaches the rest of the home network but not
// the NAS itself. A bridge over the main port fixes that: the NAS's own
// address moves from the port to the bridge, and virtual machines join the
// bridge.
//
// It uses the same test-and-confirm flow as other network changes
// (network.go): interface.update takes the address off the port,
// interface.create makes the bridge with the port as its member and the
// port's old address settings, interface.commit applies both with rollback
// on, and the browser confirms with interface.checkin. If OpenHex loses the
// NAS, TrueNAS undoes all of it by itself.

// BridgeInfo tells the network page whether virtual machines can reach the NAS.
type BridgeInfo struct {
	// Name of a bridge that already has a port in it; "" when there is none.
	Name string `json:"name"`
	// Port the bridge would be built on (the one OpenHex talks through).
	Port string `json:"port"`
	// Problem says why a bridge cannot be made now; "" when it can.
	Problem string `json:"problem"`
	// DHCP is true when the port gets its address automatically, which
	// may change once the bridge takes over.
	DHCP bool `json:"dhcp"`
}

func vmBridge(ifaces []tnIface, openhexIP string) BridgeInfo {
	var out BridgeInfo
	inUse := map[string]bool{}
	for _, i := range ifaces {
		switch i.Type {
		case "BRIDGE":
			if len(i.Bridge) > 0 && out.Name == "" {
				out.Name = i.Name
			}
			for _, m := range i.Bridge {
				inUse[m] = true
			}
		case "LINK_AGGREGATION":
			for _, m := range i.Lag {
				inUse[m] = true
			}
		}
	}
	if out.Name != "" {
		return out
	}
	port := mainPhysical(ifaces, openhexIP, inUse)
	if port == nil {
		out.Problem = "No connected network port was found to build it on."
		return out
	}
	out.Port, out.DHCP = port.Name, port.DHCP
	if !port.DHCP && len(port.Aliases) == 0 {
		out.Problem = fmt.Sprintf("Port %s has no address settings of its own. Set it to automatic or a fixed address first.", port.Name)
	}
	return out
}

// mainPhysical picks the port OpenHex talks through, or else the first
// connected one, among physical ports not used by a bridge or combined ports.
func mainPhysical(ifaces []tnIface, openhexIP string, inUse map[string]bool) *tnIface {
	var first *tnIface
	for k := range ifaces {
		i := &ifaces[k]
		if (i.Type != "" && i.Type != "PHYSICAL") || inUse[i.Name] {
			continue
		}
		for _, a := range i.ipv4() {
			if openhexIP != "" && strings.SplitN(a, "/", 2)[0] == openhexIP {
				return i
			}
		}
		if first == nil && i.up() {
			first = i
		}
	}
	return first
}

func bridgeName(ifaces []tnIface) string {
	taken := map[string]bool{}
	for _, i := range ifaces {
		taken[i.Name] = true
	}
	for n := 0; ; n++ {
		if name := fmt.Sprintf("br%d", n); !taken[name] {
			return name
		}
	}
}

func createBridge(c *web.Ctx) (any, error) {
	var in struct {
		Port string `json:"port"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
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
	info := vmBridge(ifaces, openhexIP(c))
	switch {
	case info.Name != "":
		return nil, web.Fail(http.StatusConflict, fmt.Sprintf("Virtual machines can already reach the NAS through bridge %s.", info.Name))
	case info.Problem != "":
		return nil, web.Fail(http.StatusConflict, info.Problem)
	case in.Port != "" && in.Port != info.Port:
		return nil, web.Fail(http.StatusConflict, "The network ports changed. Reload the page and try again.")
	}
	var port tnIface
	for _, i := range ifaces {
		if i.Name == info.Port {
			port = i
		}
	}
	aliases := []any{}
	for _, a := range port.Aliases {
		if a.Type == "INET" || a.Type == "INET6" || a.Type == "" {
			typ := a.Type
			if typ == "" {
				typ = "INET"
			}
			aliases = append(aliases, map[string]any{"type": typ, "address": a.Address, "netmask": netmaskBits(a.Netmask)})
		}
	}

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
	// The port gives its address settings to the bridge. TrueNAS allows DHCP
	// on one interface only, so the port is changed first.
	if err := c.Call("interface.update", nil, port.Name, map[string]any{"ipv4_dhcp": false, "ipv6_auto": false, "aliases": []any{}}); err != nil {
		return nil, undo(err)
	}
	name := bridgeName(ifaces)
	br := map[string]any{"type": "BRIDGE", "name": name, "bridge_members": []string{port.Name},
		"ipv4_dhcp": port.DHCP, "ipv6_auto": port.IPv6, "aliases": aliases,
		"description": "For virtual machines"}
	if err := c.Call("interface.create", nil, br); err != nil {
		return nil, undo(err)
	}
	err = c.Call("interface.commit", nil, map[string]any{"rollback": true, "checkin_timeout": CheckinSeconds})
	if err != nil {
		var te *truenas.Error
		if errors.As(err, &te) {
			return nil, err // TrueNAS already put the old settings back
		}
		return nil, web.Fail(http.StatusBadGateway, fmt.Sprintf("OpenHex lost contact with your NAS while it made the bridge. If contact does not come back, TrueNAS puts the old settings back within %d seconds.", CheckinSeconds))
	}
	return map[string]any{"pending": true, "seconds": CheckinSeconds, "bridge": name, "port": port.Name}, nil
}
