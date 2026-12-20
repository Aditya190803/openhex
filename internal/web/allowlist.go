package web

import (
	"context"
	"log"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/Aditya190803/openhex/internal/truenas"
)

// TrueNAS can limit which addresses may use its web interface and API
// (System > General > "Allowed IP addresses", ui_allowlist). TrueNAS checks
// the address of whoever opens the API connection. When OpenHex runs on the
// NAS itself that address is 127.0.0.1, so TrueNAS's check no longer sees
// the browser. OpenHex therefore reads the list and applies it to browsers
// itself, the same way TrueNAS does: an empty list allows everyone.
//
// The list is read with the signing-in person's own session at every
// finished sign-in (accounts that may not read system settings keep the
// last list read), and checked at sign-in and on every API request.

const notAllowedMsg = "This device's address is not on the NAS's list of allowed IP addresses. " +
	"Use a device on an allowed network, or change the list in TrueNAS (System > General > Allowed IP addresses)."

type allowlists struct {
	mu    sync.Mutex
	lists map[string][]netip.Prefix // NAS name -> allowed networks (empty: everyone)
}

// set stores a NAS's list as TrueNAS reports it.
func (a *allowlists) set(nas string, raw []string) {
	var nets []netip.Prefix
	for _, e := range raw {
		if p, ok := parseAllowed(e); ok {
			nets = append(nets, p)
		} else {
			log.Printf("allowed IP addresses: ignoring %q, which is not an address or network", e)
		}
	}
	if len(raw) > 0 && len(nets) == 0 {
		// Every entry was unreadable: TrueNAS would let nobody in.
		nets = []netip.Prefix{}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lists == nil {
		a.lists = map[string][]netip.Prefix{}
	}
	if len(raw) == 0 {
		delete(a.lists, nas)
		return
	}
	a.lists[nas] = nets
}

// allowed reports whether a browser at ip may use the NAS.
func (a *allowlists) allowed(nas, ip string) bool {
	a.mu.Lock()
	nets, set := a.lists[nas]
	a.mu.Unlock()
	if !set {
		return true
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	return inPrefixes(addr.Unmap(), nets)
}

// check refreshes the NAS's list with a freshly signed-in session and then
// checks ip against it.
func (a *allowlists) check(ctx context.Context, nas string, tn *truenas.Client, ip string) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var conf struct {
		Allowlist []string `json:"ui_allowlist"`
	}
	if err := tn.Call(ctx, "system.general.config", &conf); err == nil {
		a.set(nas, conf.Allowlist)
	}
	return a.allowed(nas, ip)
}

// parseAllowed reads one ui_allowlist entry: a network such as
// 192.168.1.0/24 or a single address.
func parseAllowed(s string) (netip.Prefix, bool) {
	s = strings.TrimSpace(s)
	if p, err := netip.ParsePrefix(s); err == nil {
		// Like Python's ip_network(strict=False) would accept; TrueNAS
		// stores networks, so keep the masked form.
		return netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-unmapBits(p)).Masked(), true
	}
	if addr, err := netip.ParseAddr(s); err == nil {
		addr = addr.Unmap()
		return netip.PrefixFrom(addr, addr.BitLen()), true
	}
	return netip.Prefix{}, false
}

// unmapBits is how many prefix bits an IPv4-mapped IPv6 prefix loses when
// written as IPv4.
func unmapBits(p netip.Prefix) int {
	if p.Addr().Is4In6() && p.Bits() >= 96 {
		return 96
	}
	return 0
}
