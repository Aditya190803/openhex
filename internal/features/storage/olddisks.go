package storage

import (
	"net/http"
	"sync"
	"time"

	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

// Disks that look free but still hold a disconnected pool.
//
// Only disk.details says so (its "used" list carries exported_zpool), and on
// a real NAS it is slow: it reads every pool's status, scans every disk for
// importable pools and asks the enclosures (plugins/disk_/availability.py).
// So OpenHex reads it only when a page lists free disks (the disk list, a
// pool's grow and replace choices, the setup wizard, layouts) and keeps the
// answer for a short while per TrueNAS connection.
//
// Any storage change (every POST, PUT or DELETE under /api/storage goes
// through loadState) forgets the answer and reads it fresh for a while,
// because a pool create, grow, export, import or disk wipe runs as a job and
// changes which disks are free only when it ends.

// oldDisksTTL is how long one disk.details answer is reused.
var oldDisksTTL = 15 * time.Second

// oldDisksFresh is how long after a change every read goes to TrueNAS.
var oldDisksFresh = 90 * time.Second

type oldDisksEntry struct {
	at         time.Time
	pools      map[string]string // nil: nothing cached
	freshUntil time.Time
}

var oldDisks = struct {
	sync.Mutex
	m map[*truenas.Client]*oldDisksEntry
}{m: map[*truenas.Client]*oldDisksEntry{}}

// fetchOldPools asks TrueNAS which disks hold a disconnected pool. Tests
// replace it to count the calls.
var fetchOldPools = func(c *web.Ctx) map[string]string {
	var used []struct {
		Name     string  `json:"name"`
		Exported *string `json:"exported_zpool"`
	}
	out := map[string]string{}
	if c.Call("disk.details", &used, map[string]any{"type": "USED"}) == nil {
		for _, d := range used {
			if d.Exported != nil && *d.Exported != "" {
				out[d.Name] = *d.Exported
			}
		}
	}
	return out
}

// oldPoolDisks returns disk name -> disconnected pool, from the short-lived
// cache when it can.
func oldPoolDisks(c *web.Ctx) map[string]string {
	now := time.Now()
	oldDisks.Lock()
	e := oldDisks.m[c.TN]
	if e != nil && e.pools != nil && now.Sub(e.at) < oldDisksTTL {
		pools := e.pools
		oldDisks.Unlock()
		return pools
	}
	oldDisks.Unlock()

	pools := fetchOldPools(c)

	oldDisks.Lock()
	defer oldDisks.Unlock()
	for k, v := range oldDisks.m { // forget closed or long-idle connections
		if k.Closed() || (now.Sub(v.at) > 10*time.Minute && now.After(v.freshUntil)) {
			delete(oldDisks.m, k)
		}
	}
	e = oldDisks.m[c.TN]
	if e == nil {
		e = &oldDisksEntry{}
		oldDisks.m[c.TN] = e
	}
	if now.After(e.freshUntil) {
		e.at, e.pools = now, pools
	}
	return pools
}

// noteStorageChange forgets the cached answer when a request may change
// which disks are free (any request that is not a plain read).
func noteStorageChange(c *web.Ctx) {
	if c.R == nil || c.R.Method == http.MethodGet || c.R.Method == http.MethodHead {
		return
	}
	oldDisks.Lock()
	defer oldDisks.Unlock()
	e := oldDisks.m[c.TN]
	if e == nil {
		e = &oldDisksEntry{}
		oldDisks.m[c.TN] = e
	}
	e.pools, e.freshUntil = nil, time.Now().Add(oldDisksFresh)
}

// forgetOldPools drops every cached answer (tests).
func forgetOldPools() {
	oldDisks.Lock()
	oldDisks.m = map[*truenas.Client]*oldDisksEntry{}
	oldDisks.Unlock()
}
