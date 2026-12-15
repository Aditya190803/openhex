package system

import "github.com/Aditya190803/openhex/internal/web"

// SetFetcher replaces how the config backup reaches TrueNAS, for tests.
// It returns a function that puts the old one back.
func SetFetcher(f func(c *web.Ctx) (Fetcher, bool)) func() {
	old := fetcherFor
	fetcherFor = f
	return func() { fetcherFor = old }
}
