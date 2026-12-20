package apps_test

import (
	"testing"
	"time"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/testkit"
)

type usageReply struct {
	Apps []struct {
		Name   string  `json:"name"`
		CPU    float64 `json:"cpu"`
		Memory int64   `json:"memory"`
		NetIn  int64   `json:"net_in"`
		NetOut int64   `json:"net_out"`
	} `json:"apps"`
	Source  string       `json:"source"`
	Reason  string       `json:"reason"`
	History [][5]float64 `json:"history"`
}

func TestUsage(t *testing.T) {
	fake.AppStatsInterval = 40 * time.Millisecond
	t.Cleanup(func() { fake.AppStatsInterval = 0 })
	a := testkit.Start(t)
	a.Fake.Mu.Lock()
	a.Fake.Ext["docker.pool"] = "tank"
	a.Fake.Installed()["jellyfin"] = &fake.FakeApp{Name: "jellyfin", CatalogApp: "jellyfin", State: "RUNNING"}
	a.Fake.Installed()["immich"] = &fake.FakeApp{Name: "immich", CatalogApp: "immich", State: "STOPPED"}
	a.Fake.Mu.Unlock()

	var u usageReply
	a.Get("/api/apps/usage", &u)
	if u.Source != "live" || len(u.Apps) != 2 {
		t.Fatalf("first usage: %+v", u)
	}
	for _, x := range u.Apps {
		switch x.Name {
		case "jellyfin":
			if x.CPU <= 0 || x.Memory <= 0 || x.NetIn <= 0 || x.NetOut <= 0 {
				t.Errorf("running app usage: %+v", x)
			}
		case "immich":
			if x.CPU != 0 || x.Memory != 0 {
				t.Errorf("stopped app usage: %+v", x)
			}
		default:
			t.Errorf("unexpected app %q", x.Name)
		}
	}
	time.Sleep(200 * time.Millisecond)
	a.Get("/api/apps/usage?app=jellyfin", &u)
	if len(u.History) < 3 {
		t.Fatalf("history: %d samples", len(u.History))
	}
	last := u.History[len(u.History)-1]
	if last[0] < float64(time.Now().Add(-time.Minute).Unix()) || last[2] <= 0 {
		t.Errorf("last sample: %v", last)
	}

	// A removed app drops out.
	a.Fake.Mu.Lock()
	delete(a.Fake.Installed(), "immich")
	a.Fake.Mu.Unlock()
	time.Sleep(150 * time.Millisecond)
	a.Get("/api/apps/usage", &u)
	if len(u.Apps) != 1 || u.Apps[0].Name != "jellyfin" {
		t.Errorf("after removing immich: %+v", u.Apps)
	}
}

func TestUsageUnavailable(t *testing.T) {
	a := testkit.Start(t) // no apps pool: TrueNAS ends app.stats with an error
	var u usageReply
	a.Get("/api/apps/usage", &u)
	if u.Source != "unavailable" || u.Reason == "" || len(u.Apps) != 0 {
		t.Fatalf("usage without apps: %+v", u)
	}
}
