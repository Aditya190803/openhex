package apps

// Live usage per app (CPU, memory, network), from TrueNAS's app.stats event
// source. TrueNAS only offers these numbers as a subscription, so each
// signed-in connection subscribes once, on the first GET /api/apps/usage,
// keeps the latest numbers and a few minutes of history, and unsubscribes
// again when nobody has asked for a while.

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

func init() {
	web.Handle("GET /api/apps/usage", appUsage)
}

// AppUsage is one app's usage right now. CPU is a percentage of the whole
// machine; memory is in bytes; network in bytes per second.
type AppUsage struct {
	Name   string  `json:"name"`
	CPU    float64 `json:"cpu"`
	Memory int64   `json:"memory"`
	NetIn  int64   `json:"net_in"`
	NetOut int64   `json:"net_out"`
}

// usageSample is one point of an app's history: [unix, cpu, memory, net_in, net_out].
type usageSample [5]float64

const (
	statsEvent     = "app.stats"
	statsInterval  = 2 * time.Second // TrueNAS's default for app.stats
	historyLen     = 150             // five minutes at the default interval
	idleAfter      = 90 * time.Second
	retryAfter     = 30 * time.Second
	firstEventWait = 3500 * time.Millisecond
)

type usageState struct {
	mu        sync.Mutex
	id        string // subscription id, "" when not subscribed
	err       string // why usage is unavailable
	failedAt  time.Time
	asked     time.Time
	updated   time.Time
	latest    map[string]AppUsage
	history   map[string][]usageSample
	firstSeen chan struct{} // closed on the first event after subscribing
}

var (
	usageMu    sync.Mutex
	usageByTN  = map[*truenas.Client]*usageState{}
	usageClock = time.Now // tests may replace it
)

func usageFor(tn *truenas.Client) *usageState {
	usageMu.Lock()
	defer usageMu.Unlock()
	st := usageByTN[tn]
	if st == nil {
		st = &usageState{latest: map[string]AppUsage{}, history: map[string][]usageSample{}}
		usageByTN[tn] = st
		go func() { // forget it with the connection
			<-tn.Done()
			usageMu.Lock()
			delete(usageByTN, tn)
			usageMu.Unlock()
		}()
	}
	return st
}

// statsItem is one entry of an app.stats event (AppStatsEventSourceEventItem).
type statsItem struct {
	AppName  string  `json:"app_name"`
	CPU      float64 `json:"cpu_usage"`
	Memory   int64   `json:"memory"`
	Networks []struct {
		RX int64 `json:"rx_bytes"`
		TX int64 `json:"tx_bytes"`
	} `json:"networks"`
}

// usageFromEvent turns the fields of one app.stats event into usage rows.
func usageFromEvent(fields json.RawMessage) ([]AppUsage, bool) {
	var items []statsItem
	if json.Unmarshal(fields, &items) != nil {
		// Some versions wrap the list as {"result": [...]}.
		var wrapped struct {
			Result []statsItem `json:"result"`
		}
		if json.Unmarshal(fields, &wrapped) != nil {
			return nil, false
		}
		items = wrapped.Result
	}
	out := make([]AppUsage, 0, len(items))
	for _, it := range items {
		if it.AppName == "" {
			continue
		}
		u := AppUsage{Name: it.AppName, CPU: it.CPU, Memory: it.Memory}
		if u.CPU < 0 {
			u.CPU = 0
		}
		for _, n := range it.Networks {
			u.NetIn += n.RX
			u.NetOut += n.TX
		}
		out = append(out, u)
	}
	return out, true
}

func (st *usageState) onEvent(ev truenas.Event) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if ev.Ended() {
		st.id = ""
		st.err = "TrueNAS stopped sending app usage."
		if ev.Err != nil {
			st.err = "TrueNAS stopped sending app usage: " + web.Friendly(ev.Err.Error())
		}
		st.failedAt = usageClock()
		st.closeFirst()
		return
	}
	rows, ok := usageFromEvent(ev.Fields)
	if !ok {
		return
	}
	now := usageClock()
	st.updated = now
	st.err = ""
	seen := map[string]bool{}
	for _, u := range rows {
		seen[u.Name] = true
		st.latest[u.Name] = u
		h := append(st.history[u.Name], usageSample{float64(now.Unix()), u.CPU, float64(u.Memory), float64(u.NetIn), float64(u.NetOut)})
		if len(h) > historyLen {
			h = append([]usageSample(nil), h[len(h)-historyLen:]...)
		}
		st.history[u.Name] = h
	}
	for name := range st.latest { // removed apps
		if !seen[name] {
			delete(st.latest, name)
			delete(st.history, name)
		}
	}
	st.closeFirst()
}

func (st *usageState) closeFirst() {
	if st.firstSeen != nil {
		select {
		case <-st.firstSeen:
		default:
			close(st.firstSeen)
		}
	}
}

// ensure subscribes if needed. It returns a channel closed on the first
// event when it just subscribed, or nil.
func (st *usageState) ensure(c *web.Ctx) <-chan struct{} {
	st.mu.Lock()
	if st.id != "" || (st.err != "" && usageClock().Sub(st.failedAt) < retryAfter) {
		st.mu.Unlock()
		return nil
	}
	st.id = "pending"
	first := make(chan struct{})
	st.firstSeen = first
	st.mu.Unlock()

	tn := c.TN
	ctx, cancel := context.WithTimeout(c.Context, 10*time.Second)
	id, err := tn.Subscribe(ctx, statsEvent, st.onEvent)
	cancel()
	st.mu.Lock()
	defer st.mu.Unlock()
	if err != nil {
		st.id = ""
		st.failedAt = usageClock()
		st.err = "TrueNAS did not offer app usage: " + web.Friendly(err.Error())
		if methodMissing(err) {
			st.err = "This TrueNAS version does not offer live app usage."
		}
		return nil
	}
	if st.id != "pending" { // ended before the reply came
		return nil
	}
	st.id = id
	go st.idleWatch(tn, id)
	return first
}

// idleWatch unsubscribes once nobody has asked for usage for a while, so
// TrueNAS stops collecting numbers nobody looks at.
func (st *usageState) idleWatch(tn *truenas.Client, id string) {
	t := time.NewTicker(idleAfter / 3)
	defer t.Stop()
	for {
		select {
		case <-tn.Done():
			return
		case <-t.C:
		}
		st.mu.Lock()
		if st.id != id {
			st.mu.Unlock()
			return
		}
		idle := usageClock().Sub(st.asked) > idleAfter
		if idle {
			st.id = ""
			st.latest = map[string]AppUsage{}
			st.history = map[string][]usageSample{}
		}
		st.mu.Unlock()
		if idle {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_ = tn.Unsubscribe(ctx, id)
			cancel()
			return
		}
	}
}

func appUsage(c *web.Ctx) (any, error) {
	if c.TN == nil {
		return nil, web.Fail(http.StatusServiceUnavailable, "Not connected to TrueNAS.")
	}
	st := usageFor(c.TN)
	st.mu.Lock()
	st.asked = usageClock()
	st.mu.Unlock()
	if first := st.ensure(c); first != nil {
		select { // the first numbers come one interval after subscribing
		case <-first:
		case <-time.After(firstEventWait):
		case <-c.Context.Done():
		}
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	apps := make([]AppUsage, 0, len(st.latest))
	for _, u := range st.latest {
		apps = append(apps, u)
	}
	sort.Slice(apps, func(i, j int) bool { return apps[i].Name < apps[j].Name })
	out := map[string]any{"apps": apps, "source": "live", "interval": statsInterval.Seconds()}
	if st.id == "" && st.err != "" {
		out["source"] = "unavailable"
		out["reason"] = st.err
	}
	if !st.updated.IsZero() {
		out["updated"] = st.updated.UTC().Format(time.RFC3339)
	}
	if c.R.URL.Query().Get("history") == "1" { // the last minute of every app, for small charts
		all := map[string][]usageSample{}
		for name, h := range st.history {
			if len(h) > 30 {
				h = h[len(h)-30:]
			}
			all[name] = append([]usageSample(nil), h...)
		}
		out["histories"] = all
	}
	if name := c.R.URL.Query().Get("app"); name != "" {
		h := st.history[name]
		if h == nil {
			h = []usageSample{}
		}
		out["history"] = append([]usageSample(nil), h...)
	}
	return out, nil
}
