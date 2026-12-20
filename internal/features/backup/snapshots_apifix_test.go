package backup_test

import "testing"

// On a TrueNAS without pool.snapshot.clone, the copy is made with
// zfs.resource.snapshot.clone, and OpenHex must not call the private
// zfs.resource.mount afterwards.
func TestRestoreCopyCallsNoPrivateMethod(t *testing.T) {
	app := start(t)
	app.Fake.Mu.Lock()
	app.Fake.Ext["backup.hide_pool_snapshot"] = true
	app.Fake.Mu.Unlock()
	app.Put("/api/backup/protection", map[string]any{"folder": "tank/Documents", "preset": "light"}, nil)
	list := snaps(app, "tank/Documents")
	if len(list.Snapshots) == 0 {
		t.Fatal("no undo points")
	}
	var cp map[string]any
	app.Post("/api/backup/snapshots/restore-copy", map[string]any{"id": list.Snapshots[0].ID, "name": "Docs copy"}, &cp)
	if cp["folder"] != "tank/Docs copy" {
		t.Fatalf("copy: %v", cp)
	}
	app.Fake.Mu.Lock()
	defer app.Fake.Mu.Unlock()
	if n := app.Fake.PrivateCalls(); n != 0 {
		t.Fatalf("zfs.resource.mount called %d times", n)
	}
}
