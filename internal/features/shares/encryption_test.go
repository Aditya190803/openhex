package shares_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/testkit"
)

type shareOut struct {
	Name    string `json:"name"`
	Dataset string `json:"dataset"`
	Locked  bool   `json:"locked"`
}

func shareByName(t *testing.T, app *testkit.App, name string) shareOut {
	t.Helper()
	var out struct {
		Share shareOut `json:"share"`
	}
	app.Get("/api/shares/"+name, &out)
	return out.Share
}

func cryptOf(app *testkit.App, id string) string {
	app.Fake.Mu.Lock()
	defer app.Fake.Mu.Unlock()
	root, _ := app.Fake.CryptRootOf(id)
	return root
}

func lockedErr(t *testing.T, app *testkit.App, body map[string]any, want int, says string) {
	t.Helper()
	var out struct {
		Error string `json:"error"`
	}
	if code := app.Do("POST", "/api/shares/encrypted", body, &out); code != want || !strings.Contains(out.Error, says) {
		t.Fatalf("status %d %q, want %d %q", code, out.Error, want, says)
	}
}

func TestEncryptedShareWithOwnPassphrase(t *testing.T) {
	app := ready(t)
	everyone := map[string]any{"mode": "everyone", "write": true, "people": []any{}}
	base := func(extra map[string]any) map[string]any {
		b := map[string]any{"name": "Diary", "pool": "tank", "access": everyone, "description": "Private notes"}
		for k, v := range extra {
			b[k] = v
		}
		return b
	}
	lockedErr(t, app, base(map[string]any{"lock": "pool"}), 400, "not encrypted")
	lockedErr(t, app, base(map[string]any{"lock": "own", "passphrase": "short", "saved": true}), 400, "at least 8")
	lockedErr(t, app, base(map[string]any{"lock": "own", "passphrase": "a long secret"}), 400, "Tick")
	lockedErr(t, app, base(map[string]any{"lock": "maybe"}), 400, "Choose how")

	var s shareOut
	app.Post("/api/shares/encrypted", base(map[string]any{"lock": "own", "passphrase": "a long secret", "saved": true, "limit": 1 << 30}), &s)
	if s.Name != "Diary" || s.Dataset != "tank/Diary" {
		t.Fatalf("share: %+v", s)
	}
	if cryptOf(app, "tank/Diary") != "tank/Diary" {
		t.Fatal("the folder should be its own encryption root")
	}
	lockedErr(t, app, base(map[string]any{"lock": "own", "passphrase": "a long secret", "saved": true}), 409, "already")

	// Locking it marks the share locked; unlocking brings it back.
	var job map[string]any
	app.Post("/api/storage/encryption/lock", map[string]any{"dataset": "tank/Diary"}, &job)
	app.WaitJob(job)
	if !shareByName(t, app, "Diary").Locked {
		t.Fatal("share should show locked")
	}
	app.Post("/api/storage/encryption/unlock", map[string]any{"dataset": "tank/Diary", "passphrase": "a long secret"}, &job)
	app.WaitJob(job)
	if shareByName(t, app, "Diary").Locked {
		t.Fatal("share should be unlocked again")
	}
}

func TestEncryptedShareOnEncryptedPool(t *testing.T) {
	app := testkit.Start(t)
	call(t, app, "pool.create", map[string]any{"name": "vault", "encryption": true,
		"encryption_options": map[string]any{"passphrase": "correct horse"},
		"topology":           map[string]any{"data": []any{map[string]any{"type": "MIRROR", "disks": []string{"sda", "sdb"}}}}})
	for i := 0; i < 200 && !hasDataset(app, "vault"); i++ {
		waitABit()
	}
	everyone := map[string]any{"mode": "everyone", "write": true, "people": []any{}}
	var s shareOut
	app.Post("/api/shares/encrypted", map[string]any{"name": "Taxes", "pool": "vault", "access": everyone, "lock": "pool"}, &s)
	if s.Dataset != "vault/Taxes" || cryptOf(app, "vault/Taxes") != "vault" {
		t.Fatalf("folder should use the pool's lock: %+v root %q", s, cryptOf(app, "vault/Taxes"))
	}
	app.Fake.Mu.Lock()
	app.Fake.SetCrypt("vault", fake.CryptRoot{Format: "PASSPHRASE", Secret: "correct horse", Locked: true})
	app.Fake.Mu.Unlock()
	if !shareByName(t, app, "Taxes").Locked {
		t.Fatal("share on a locked pool should show locked")
	}
	lockedErr(t, app, map[string]any{"name": "More", "pool": "vault", "access": everyone, "lock": "pool"}, 409, "locked")
}

func waitABit() { time.Sleep(10 * time.Millisecond) }
