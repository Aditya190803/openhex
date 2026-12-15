package truenas_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/truenas"
)

func TestClientAgainstFake(t *testing.T) {
	fs := fake.New()
	fs.JobDelay = 0
	ts := httptest.NewServer(fs)
	defer ts.Close()
	ctx := context.Background()
	c, err := truenas.Dial(ctx, truenas.Options{URL: "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/current"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Call(ctx, "system.info", nil); err == nil {
		t.Fatal("call before login should fail")
	}
	if _, err := c.Login(ctx, "truenas_admin", "wrong"); err == nil {
		t.Fatal("wrong password accepted")
	}
	if r, err := c.Login(ctx, "truenas_admin", "demo"); err != nil || r != truenas.LoginOK {
		t.Fatalf("login: %v %v", r, err)
	}
	var info struct{ Hostname string }
	if err := c.Call(ctx, "system.info", &info); err != nil || info.Hostname == "" {
		t.Fatalf("system.info: %v %+v", err, info)
	}
	j, err := c.RunJob(ctx, "pool.create", map[string]any{"name": "tank",
		"topology": map[string]any{"data": []any{map[string]any{"type": "RAIDZ1", "disks": []string{"sda", "sdb", "sdc"}}}}})
	if err != nil || j.State != "SUCCESS" {
		t.Fatalf("pool.create: %v %+v", err, j)
	}
	_, err = c.RunJob(ctx, "pool.create", map[string]any{"name": "tank2",
		"topology": map[string]any{"data": []any{map[string]any{"type": "MIRROR", "disks": []string{"sda", "sdd"}}}}})
	if err == nil {
		t.Fatal("reusing a disk should fail")
	}
	var pools []map[string]any
	if err := c.Call(ctx, "pool.query", &pools, [][]any{{"name", "=", "tank"}}); err != nil || len(pools) != 1 {
		t.Fatalf("pool.query: %v %v", err, pools)
	}
	if size, _ := pools[0]["size"].(float64); int64(size) != 8*fake.TiB {
		t.Fatalf("raidz1 of 3x4TiB should be 8TiB, got %v", pools[0]["size"])
	}
}

func TestFingerprintValidation(t *testing.T) {
	_, err := truenas.Dial(context.Background(), truenas.Options{URL: "wss://127.0.0.1:1/api/current", Fingerprint: "zz"})
	if err == nil || !strings.Contains(err.Error(), "fingerprint") {
		t.Fatalf("want fingerprint error, got %v", err)
	}
}
