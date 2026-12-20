package storage_test

import (
	"sync"
	"testing"
	"time"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/features/storage"
	"github.com/Aditya190803/openhex/internal/testkit"
	"github.com/Aditya190803/openhex/internal/web"
)

// countOldPools swaps in a disk.details reader that counts its calls and
// says which disks hold a disconnected pool.
func countOldPools(t *testing.T, old map[string]string, ttl, fresh time.Duration) func() int {
	var mu sync.Mutex
	n := 0
	restore := storage.SetOldPoolsFetch(func(*web.Ctx) map[string]string {
		mu.Lock()
		n++
		mu.Unlock()
		out := map[string]string{}
		for k, v := range old {
			out[k] = v
		}
		return out
	}, ttl, fresh)
	t.Cleanup(restore)
	return func() int {
		mu.Lock()
		defer mu.Unlock()
		return n
	}
}

func TestDiskDetailsOnlyWhereUsed(t *testing.T) {
	app := testkit.Start(t)
	calls := countOldPools(t, map[string]string{"sdf": "oldtank"}, time.Minute, 0)
	makePool(t, app, "tank", "mirror", "sda", "sdb")
	base := calls() // the pool create itself checks which disks are free

	// Pages that do not list free disks do not ask.
	var pools []pool
	app.Get("/api/storage/pools", &pools)
	var boot any
	app.Get("/api/storage/boot", &boot)
	app.Put("/api/storage/pools/tank/schedule", map[string]any{"enabled": true, "every_days": 30, "day": "7", "hour": "3"}, nil)
	if got := calls(); got != base {
		t.Fatalf("disk.details asked %d times for pages that do not need it", got-base)
	}

	// The disk list does, and a second look soon after reuses the answer.
	var disks []disk
	app.Get("/api/storage/disks", &disks)
	app.Get("/api/storage/disks", &disks)
	getPool(t, app, "tank") // grow choices list free disks too
	if got := calls(); got != base+1 {
		t.Fatalf("want one disk.details call for three looks, got %d", got-base)
	}
	for _, d := range disks {
		if d.Name == "sdf" && (d.Unused || d.Role != "old") {
			t.Fatalf("a disk with a disconnected pool is not free: %+v", d)
		}
	}
	var setup struct {
		Disks []disk `json:"disks"`
	}
	app.Get("/api/storage/setup", &setup)
	for _, d := range setup.Disks {
		if d.Name == "sdf" {
			t.Fatal("the setup wizard must not offer a disk that holds a disconnected pool")
		}
	}

	// A change forgets the answer.
	var job map[string]any
	app.Post("/api/storage/disks/sdc/wipe", map[string]any{"confirm": "sdc"}, &job)
	app.WaitJob(job)
	before := calls()
	app.Get("/api/storage/disks", &disks)
	if calls() != before+1 {
		t.Fatal("after a wipe the disk list should ask TrueNAS again")
	}
}

func TestDiskDetailsFreshAfterChange(t *testing.T) {
	app := testkit.Start(t)
	calls := countOldPools(t, nil, time.Minute, time.Minute)
	var disks []disk
	app.Get("/api/storage/disks", &disks)
	app.Get("/api/storage/disks", &disks)
	if calls() != 1 {
		t.Fatalf("cached: %d calls", calls())
	}
	// While a change may still be running, every look asks again.
	failCode(t, app, "POST", "/api/storage/disks/sdzz/wipe", map[string]any{"confirm": "sdzz"}, 404, "")
	app.Get("/api/storage/disks", &disks)
	app.Get("/api/storage/disks", &disks)
	if calls() != 3 {
		t.Fatalf("after a change: %d calls, want 3", calls())
	}
}

func TestPoolUpgrade(t *testing.T) {
	app := testkit.Start(t)
	makePool(t, app, "tank", "mirror", "sda", "sdb")
	type reply struct {
		Upgrade struct {
			Available bool `json:"available"`
		} `json:"upgrade"`
	}
	var r reply
	app.Get("/api/storage/pools/tank", &r)
	if r.Upgrade.Available {
		t.Fatal("a new pool uses every feature")
	}
	failCode(t, app, "POST", "/api/storage/pools/tank/upgrade", map[string]any{"confirm": "tank"}, 409, "already uses every feature")

	withFake(app, func(s *fake.Server) { s.SetPoolUpgraded("tank", false) })
	app.Get("/api/storage/pools/tank", &r)
	if !r.Upgrade.Available {
		t.Fatal("after a TrueNAS update the pool should offer new features")
	}
	failCode(t, app, "POST", "/api/storage/pools/tank/upgrade", map[string]any{"confirm": "tan"}, 400, "Type the pool name")
	failCode(t, app, "POST", "/api/storage/pools/nope/upgrade", map[string]any{"confirm": "nope"}, 404, "")
	app.Post("/api/storage/pools/tank/upgrade", map[string]any{"confirm": "tank"}, nil)
	app.Get("/api/storage/pools/tank", &r)
	if r.Upgrade.Available {
		t.Fatal("upgraded pool still offers an upgrade")
	}
}
