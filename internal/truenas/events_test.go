package truenas_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/truenas"
)

func dialFake(t *testing.T, fs *fake.Server) *truenas.Client {
	t.Helper()
	ts := httptest.NewServer(fs)
	t.Cleanup(ts.Close)
	ctx := context.Background()
	c, err := truenas.Dial(ctx, truenas.Options{URL: "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/current"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	if _, err := c.Login(ctx, "truenas_admin", "demo"); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSubscribeAppStats(t *testing.T) {
	fake.AppStatsInterval = 40 * time.Millisecond
	t.Cleanup(func() { fake.AppStatsInterval = 0 })
	fs := fake.New()
	fs.Mu.Lock()
	fs.Ext["docker.pool"] = "tank"
	fs.Installed()["jellyfin"] = &fake.FakeApp{Name: "jellyfin", CatalogApp: "jellyfin", State: "RUNNING"}
	fs.Installed()["immich"] = &fake.FakeApp{Name: "immich", CatalogApp: "immich", State: "STOPPED"}
	fs.Mu.Unlock()
	c := dialFake(t, fs)
	ctx := context.Background()

	if c.Host() != "127.0.0.1" {
		t.Errorf("Host() = %q", c.Host())
	}

	events := make(chan truenas.Event, 16)
	id, err := c.Subscribe(ctx, "app.stats", func(e truenas.Event) {
		select {
		case events <- e:
		default:
		}
	})
	if err != nil || id == "" {
		t.Fatalf("subscribe: %q %v", id, err)
	}
	var ev truenas.Event
	select {
	case ev = <-events:
	case <-time.After(3 * time.Second):
		t.Fatal("no app.stats event")
	}
	if ev.Collection != "app.stats" || ev.Msg != "added" || ev.Ended() {
		t.Fatalf("event: %+v", ev)
	}
	var items []struct {
		AppName  string  `json:"app_name"`
		CPU      float64 `json:"cpu_usage"`
		Memory   int64   `json:"memory"`
		Networks []struct {
			RX int64 `json:"rx_bytes"`
		} `json:"networks"`
	}
	if err := json.Unmarshal(ev.Fields, &items); err != nil || len(items) != 2 {
		t.Fatalf("fields: %v %s", err, ev.Fields)
	}
	for _, it := range items {
		running := it.AppName == "jellyfin"
		if running != (it.Memory > 0) || running != (len(it.Networks) == 1) {
			t.Errorf("stats for %s: %+v", it.AppName, it)
		}
	}

	// After unsubscribing no more events come.
	if err := c.Unsubscribe(ctx, id); err != nil {
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond)
	for len(events) > 0 {
		<-events
	}
	select {
	case e := <-events:
		t.Fatalf("event after unsubscribe: %+v", e)
	case <-time.After(200 * time.Millisecond):
	}

	// Calls still work alongside events.
	if err := c.Call(ctx, "core.ping", nil); err != nil {
		t.Fatal(err)
	}
}

func TestSubscribeEndsWithError(t *testing.T) {
	fs := fake.New() // no apps pool: TrueNAS ends app.stats with an error
	c := dialFake(t, fs)
	ended := make(chan truenas.Event, 1)
	if _, err := c.Subscribe(context.Background(), `app.stats:{"interval": 2}`, func(e truenas.Event) {
		if e.Ended() {
			ended <- e
		}
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-ended:
		if e.Err == nil || !strings.Contains(e.Err.Error(), "Apps are not available") {
			t.Fatalf("ended without the reason: %+v %v", e, e.Err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no notify_unsubscribed")
	}
	// A bad argument is refused at subscribe time.
	if _, err := c.Subscribe(context.Background(), `app.stats:{"interval": 1}`, func(truenas.Event) {}); err == nil {
		t.Fatal("interval 1 should be refused")
	}
}
