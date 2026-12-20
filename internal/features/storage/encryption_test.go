package storage_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/testkit"
)

type encRoot struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Locked  bool     `json:"locked"`
	IsPool  bool     `json:"is_pool"`
	Folders []string `json:"folders"`
	Shares  []string `json:"shares"`
	Apps    []string `json:"apps"`
}

func encRoots(t *testing.T, app *testkit.App) map[string]encRoot {
	t.Helper()
	var out struct {
		Roots  []encRoot `json:"roots"`
		Locked int       `json:"locked"`
	}
	app.Get("/api/storage/encryption", &out)
	m := map[string]encRoot{}
	for _, r := range out.Roots {
		m[r.Name] = r
	}
	return m
}

func makeEncPool(t *testing.T, app *testkit.App, name string, secret map[string]any, disks ...string) {
	t.Helper()
	var job map[string]any
	app.Post("/api/storage/pools", map[string]any{"name": name, "layout": "mirror", "disks": disks, "encryption": secret}, &job)
	app.WaitJob(job)
}

func TestCreateEncryptedPool(t *testing.T) {
	app := testkit.Start(t)
	body := func(enc map[string]any) map[string]any {
		return map[string]any{"name": "vault", "layout": "mirror", "disks": []string{"sda", "sdb"}, "encryption": enc}
	}
	failCode(t, app, "POST", "/api/storage/pools", body(map[string]any{"passphrase": "correct horse", "saved": false}), 400, "Tick that you saved")
	failCode(t, app, "POST", "/api/storage/pools", body(map[string]any{"passphrase": "short", "saved": true}), 400, "at least 8")
	failCode(t, app, "POST", "/api/storage/pools", body(map[string]any{"passphrase": "correct horse", "key": strings.Repeat("a", 64), "saved": true}), 400, "not both")
	failCode(t, app, "POST", "/api/storage/pools", body(map[string]any{"saved": true}), 400, "Choose a passphrase")
	failCode(t, app, "POST", "/api/storage/pools", body(map[string]any{"key": "abc", "saved": true}), 400, "not valid")
	failCode(t, app, "POST", "/api/storage/pools", body(map[string]any{"key": strings.Repeat("a", 64)}), 400, "Download the key file")

	makeEncPool(t, app, "vault", map[string]any{"passphrase": "correct horse", "saved": true}, "sda", "sdb")
	r := encRoots(t, app)["vault"]
	if r.Kind != "passphrase" || r.Locked || !r.IsPool {
		t.Fatalf("vault: %+v", r)
	}
	// A pool made without encryption is not listed.
	makePool(t, app, "plain", "mirror", "sdc", "sdd")
	if _, ok := encRoots(t, app)["plain"]; ok {
		t.Fatal("plain pool listed as encrypted")
	}
}

func TestLockAndUnlockWithPassphrase(t *testing.T) {
	app := testkit.Start(t)
	makeEncPool(t, app, "vault", map[string]any{"passphrase": "correct horse", "saved": true}, "sda", "sdb")
	withFake(app, func(s *fake.Server) {
		s.Datasets = append(s.Datasets, &fake.Dataset{ID: "vault/photos", Pool: "vault", ShareType: "SMB"})
	})

	var job map[string]any
	app.Post("/api/storage/encryption/lock", map[string]any{"dataset": "vault/photos"}, &job) // locks its root
	app.WaitJob(job)
	r := encRoots(t, app)["vault"]
	if !r.Locked || !strings.Contains(strings.Join(r.Folders, ","), "vault/photos") || !strings.Contains(strings.Join(r.Shares, ","), "Family") {
		t.Fatalf("after lock: %+v", r)
	}
	failCode(t, app, "POST", "/api/storage/encryption/lock", map[string]any{"dataset": "vault"}, 409, "already locked")

	var sum struct {
		Root    string   `json:"root"`
		Needs   string   `json:"needs"`
		Kind    string   `json:"kind"`
		Locked  bool     `json:"locked"`
		Folders []string `json:"folders"`
	}
	app.Get("/api/storage/encryption/summary?dataset=vault/photos", &sum)
	if sum.Root != "vault" || sum.Needs != "passphrase" || sum.Kind != "passphrase" || !sum.Locked || len(sum.Folders) != len(r.Folders) {
		t.Fatalf("summary: %+v", sum)
	}

	failCode(t, app, "POST", "/api/storage/encryption/unlock", map[string]any{"dataset": "vault", "passphrase": "wrong horse"}, 400, "not right")
	failCode(t, app, "POST", "/api/storage/encryption/unlock", map[string]any{"dataset": "vault"}, 400, "Type the passphrase")
	failCode(t, app, "POST", "/api/storage/encryption/unlock", map[string]any{"dataset": "plain"}, 400, "not encrypted")
	app.Post("/api/storage/encryption/unlock", map[string]any{"dataset": "vault/photos", "passphrase": "correct horse"}, &job)
	st := app.WaitJob(job)
	res, _ := json.Marshal(st["result"])
	if !strings.Contains(string(res), `"vault/photos"`) {
		t.Fatalf("unlock result: %s", res)
	}
	if encRoots(t, app)["vault"].Locked {
		t.Fatal("still locked")
	}
	failCode(t, app, "POST", "/api/storage/encryption/unlock", map[string]any{"dataset": "vault", "passphrase": "correct horse"}, 409, "already unlocked")
}

func TestChangePassphrase(t *testing.T) {
	app := testkit.Start(t)
	makeEncPool(t, app, "vault", map[string]any{"passphrase": "correct horse", "saved": true}, "sda", "sdb")
	failCode(t, app, "POST", "/api/storage/encryption/key", map[string]any{"dataset": "vault", "passphrase": "battery staple"}, 400, "Tick")
	var job map[string]any
	app.Post("/api/storage/encryption/key", map[string]any{"dataset": "vault", "passphrase": "battery staple", "saved": true}, &job)
	app.WaitJob(job)
	app.Post("/api/storage/encryption/lock", map[string]any{"dataset": "vault"}, &job)
	app.WaitJob(job)
	failCode(t, app, "POST", "/api/storage/encryption/unlock", map[string]any{"dataset": "vault", "passphrase": "correct horse"}, 400, "not right")
	app.Post("/api/storage/encryption/unlock", map[string]any{"dataset": "vault", "passphrase": "battery staple"}, &job)
	app.WaitJob(job)
	failCode(t, app, "POST", "/api/storage/encryption/key", map[string]any{"dataset": "nope", "passphrase": "battery staple", "saved": true}, 400, "not encrypted")
}

func TestKeyPoolDownloadAndUnlockWithFile(t *testing.T) {
	app := testkit.Start(t)
	var nk struct {
		Key string `json:"key"`
	}
	app.Get("/api/storage/encryption/new-key", &nk)
	if len(nk.Key) != 64 {
		t.Fatalf("new key: %q", nk.Key)
	}
	makeEncPool(t, app, "safe", map[string]any{"key": nk.Key, "saved": true}, "sda", "sdb")
	if r := encRoots(t, app)["safe"]; r.Kind != "key" || r.Locked {
		t.Fatalf("safe: %+v", r)
	}
	failCode(t, app, "POST", "/api/storage/encryption/lock", map[string]any{"dataset": "safe"}, 400, "key file")

	// Download the key file: TrueNAS's own format.
	req, _ := http.NewRequest("GET", app.URL+"/api/storage/encryption/key?dataset=safe", nil)
	resp, err := app.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var file map[string]string
	if resp.StatusCode != 200 || json.Unmarshal(data, &file) != nil || file["safe"] != nk.Key {
		t.Fatalf("key file %d: %s", resp.StatusCode, data)
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, "attachment") || !strings.Contains(cd, "safe-key-") {
		t.Fatalf("disposition: %q", cd)
	}

	// Brought in from another NAS: locked, and TrueNAS does not hold the key.
	withFake(app, func(s *fake.Server) { s.SetCrypt("safe", fake.CryptRoot{Format: "HEX", Secret: nk.Key, Locked: true}) })
	var sum struct {
		Needs string `json:"needs"`
	}
	app.Get("/api/storage/encryption/summary?dataset=safe", &sum)
	if sum.Needs != "key" {
		t.Fatalf("needs %q", sum.Needs)
	}
	failCode(t, app, "POST", "/api/storage/encryption/unlock", map[string]any{"dataset": "safe"}, 400, "key file")
	failCode(t, app, "POST", "/api/storage/encryption/unlock", map[string]any{"dataset": "safe", "key_file": "hello"}, 400, "not a key file")
	failCode(t, app, "POST", "/api/storage/encryption/unlock", map[string]any{"dataset": "safe", "key_file": `{"other": "` + strings.Repeat("b", 64) + `"}`}, 400, "is for other")
	failCode(t, app, "POST", "/api/storage/encryption/unlock", map[string]any{"dataset": "safe", "key_file": `{"safe": "` + strings.Repeat("b", 64) + `"}`}, 400, "does not unlock")
	var job map[string]any
	app.Post("/api/storage/encryption/unlock", map[string]any{"dataset": "safe", "key_file": string(data)}, &job)
	app.WaitJob(job)
	if encRoots(t, app)["safe"].Locked {
		t.Fatal("still locked after the key file")
	}
	// A passphrase pool has no key file.
	makeEncPool(t, app, "vault", map[string]any{"passphrase": "correct horse", "saved": true}, "sdc", "sdd")
	failCode(t, app, "GET", "/api/storage/encryption/key?dataset=vault", nil, 404, "passphrase")
}

func TestLockStopsAppsAndUnlockStartsThem(t *testing.T) {
	app := testkit.Start(t)
	makeEncPool(t, app, "vault", map[string]any{"passphrase": "correct horse", "saved": true}, "sda", "sdb")
	var job map[string]any
	app.Post("/api/storage/apps-pool", map[string]any{"pool": "vault"}, &job)
	app.WaitJob(job)
	withFake(app, func(s *fake.Server) {
		s.Installed()["jellyfin"] = &fake.FakeApp{Name: "jellyfin", CatalogApp: "jellyfin", State: "RUNNING"}
	})
	var sum struct {
		Uses struct {
			Apps []string `json:"apps"`
		} `json:"uses"`
	}
	app.Get("/api/storage/encryption/summary?dataset=vault", &sum)
	if len(sum.Uses.Apps) != 1 || sum.Uses.Apps[0] != "jellyfin" {
		t.Fatalf("uses: %+v", sum)
	}
	state := func() string {
		var st string
		withFake(app, func(s *fake.Server) { st = s.Installed()["jellyfin"].State })
		return st
	}
	app.Post("/api/storage/encryption/lock", map[string]any{"dataset": "vault"}, &job)
	app.WaitJob(job)
	if state() != "STOPPED" {
		t.Fatalf("app should stop with the lock: %s", state())
	}
	app.Post("/api/storage/encryption/unlock", map[string]any{"dataset": "vault", "passphrase": "correct horse"}, &job)
	app.WaitJob(job)
	if state() != "RUNNING" {
		t.Fatalf("app should start again: %s", state())
	}
}

func TestUnlockLeavesChildWithOwnPassphrase(t *testing.T) {
	app := testkit.Start(t)
	makeEncPool(t, app, "vault", map[string]any{"passphrase": "correct horse", "saved": true}, "sda", "sdb")
	withFake(app, func(s *fake.Server) {
		s.Datasets = append(s.Datasets, &fake.Dataset{ID: "vault/diary", Pool: "vault", ShareType: "SMB"})
		s.SetCrypt("vault/diary", fake.CryptRoot{Format: "PASSPHRASE", Secret: "another secret"})
	})
	var job map[string]any
	app.Post("/api/storage/encryption/lock", map[string]any{"dataset": "vault"}, &job)
	app.WaitJob(job)
	if r := encRoots(t, app); !r["vault"].Locked || !r["vault/diary"].Locked {
		t.Fatalf("lock should take the child along: %+v", r)
	}
	var sum struct {
		Root     string `json:"root"`
		Children []struct {
			Name   string `json:"name"`
			Locked bool   `json:"locked"`
		} `json:"children"`
	}
	// The child's own unlock starts at the locked pool above it.
	app.Get("/api/storage/encryption/summary?dataset=vault/diary", &sum)
	if sum.Root != "vault" || len(sum.Children) != 1 || sum.Children[0].Name != "vault/diary" {
		t.Fatalf("summary: %+v", sum)
	}
	app.Post("/api/storage/encryption/unlock", map[string]any{"dataset": "vault", "passphrase": "correct horse"}, &job)
	st := app.WaitJob(job)
	res, _ := json.Marshal(st["result"])
	if !strings.Contains(string(res), `"vault/diary":{"error":"Invalid Key"`) {
		t.Fatalf("child should stay locked: %s", res)
	}
	app.Post("/api/storage/encryption/unlock", map[string]any{"dataset": "vault/diary", "passphrase": "another secret"}, &job)
	app.WaitJob(job)
	if encRoots(t, app)["vault/diary"].Locked {
		t.Fatal("child still locked")
	}
}
