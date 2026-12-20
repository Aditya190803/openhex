package storage

import (
	"time"

	"github.com/Aditya190803/openhex/internal/web"
)

// SetOldPoolsFetch replaces how disk.details is read, for tests that count
// the calls. It returns a function that puts the old one back.
func SetOldPoolsFetch(f func(c *web.Ctx) map[string]string, ttl, fresh time.Duration) func() {
	old, oldTTL, oldFresh := fetchOldPools, oldDisksTTL, oldDisksFresh
	fetchOldPools, oldDisksTTL, oldDisksFresh = f, ttl, fresh
	forgetOldPools()
	return func() {
		fetchOldPools, oldDisksTTL, oldDisksFresh = old, oldTTL, oldFresh
		forgetOldPools()
	}
}
