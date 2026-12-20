package fake

// Subscriptions (core.subscribe / core.unsubscribe) and the app.stats event
// source, like TrueNAS 25.04 and later: events arrive as JSON-RPC
// notifications, "collection_update" for each batch and "notify_unsubscribed"
// when a source ends by itself.

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"time"
)

// subscriptions of all sessions, by id, so core.unsubscribe can stop them.
type fakeSub struct {
	sess *Session
	stop chan struct{}
	once sync.Once
}

func (f *fakeSub) end() { f.once.Do(func() { close(f.stop) }) }

var (
	fakeSubsMu sync.Mutex
	fakeSubs   = map[string]*fakeSub{}
	fakeSubN   int
)

func notify(sess *Session, method string, params any) {
	if sess.push == nil {
		return
	}
	out, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	if err == nil {
		sess.push(out)
	}
}

func init() {
	Register("core.subscribe", func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
		var name string
		if err := Arg(p, 0, &name); err != nil || name == "" {
			return nil, Errorf("event: a name is required")
		}
		short, arg, _ := strings.Cut(name, ":")
		interval := 2
		if short == "app.stats" && arg != "" {
			var a struct {
				Interval *int `json:"interval"`
			}
			if err := json.Unmarshal([]byte(arg), &a); err != nil {
				return nil, Errorf("app.stats: %v", err)
			}
			if a.Interval != nil {
				if *a.Interval < 2 {
					return nil, Errorf("interval: Input should be greater than or equal to 2")
				}
				interval = *a.Interval
			}
		}
		fakeSubsMu.Lock()
		fakeSubN++
		id := fmt.Sprintf("fake-sub-%d", fakeSubN)
		sub := &fakeSub{sess: sess, stop: make(chan struct{})}
		fakeSubs[id] = sub
		fakeSubsMu.Unlock()
		go func() { // forget it when it ends or the connection goes
			gone := sess.gone
			if gone == nil {
				gone = make(chan struct{})
			}
			select {
			case <-sub.stop:
			case <-gone:
				sub.end()
			}
			fakeSubsMu.Lock()
			delete(fakeSubs, id)
			fakeSubsMu.Unlock()
		}()
		if short == "app.stats" {
			go s.runAppStats(sub, name, time.Duration(interval)*time.Second)
		}
		if short == "app.container_log_follow" {
			s.startLogFollow(sub, name, arg) // appedit.go
		}
		return id, nil
	})
	Register("core.unsubscribe", func(_ *Server, sess *Session, p []json.RawMessage) (any, error) {
		var id string
		_ = Arg(p, 0, &id)
		fakeSubsMu.Lock()
		sub := fakeSubs[id]
		if sub != nil && sub.sess == sess {
			delete(fakeSubs, id)
		}
		fakeSubsMu.Unlock()
		if sub != nil && sub.sess == sess {
			sub.end()
		}
		return nil, nil
	})
}

// AppStatsInterval overrides the app.stats interval (tests use a short one).
// Zero keeps the interval asked for.
var AppStatsInterval time.Duration

// runAppStats sends plausible per-app usage every interval, like TrueNAS's
// app.stats event source (plugins/apps/stats.py): one item per configured
// app, zeros for apps that are not running.
func (s *Server) runAppStats(sub *fakeSub, name string, interval time.Duration) {
	if AppStatsInterval > 0 {
		interval = AppStatsInterval
	}
	s.Mu.Lock()
	err := s.dockerReady()
	s.Mu.Unlock()
	if err != nil {
		notify(sub.sess, "notify_unsubscribed", map[string]any{"collection": name, "error": map[string]any{
			"error": 22, "errname": "EINVAL", "reason": "[EFAULT] Apps are not available", "extra": nil}})
		sub.end()
		return
	}
	gone := sub.sess.gone
	if gone == nil {
		gone = make(chan struct{})
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for step := 0; ; step++ {
		select {
		case <-sub.stop:
			return
		case <-gone:
			return
		case <-t.C:
		}
		s.Mu.Lock()
		items := s.appStats(step, interval)
		s.Mu.Unlock()
		notify(sub.sess, "collection_update", map[string]any{"msg": "added", "collection": name, "fields": items})
	}
}

// appStats makes one batch of usage numbers. Each app gets its own steady
// level from its name, with a slow wave and a little noise on top. Call with
// Mu held.
func (s *Server) appStats(step int, interval time.Duration) []map[string]any {
	apps := s.Installed()
	names := make([]string, 0, len(apps))
	for n := range apps {
		names = append(names, n)
	}
	sort.Strings(names)
	out := []map[string]any{}
	for _, n := range names {
		a := apps[n]
		s.settle(a)
		item := map[string]any{"app_name": n, "cpu_usage": 0, "memory": 0, "networks": []any{},
			"blkio": map[string]any{"read": 0, "write": 0}}
		if a.State == "RUNNING" || a.State == "DEPLOYING" {
			h := fnv.New32a()
			_, _ = h.Write([]byte(n))
			seed := h.Sum32()
			base := 0.4 + float64(seed%60)/10 // 0.4 to 6.3 percent
			memBase := 90 + float64(seed%700) // MiB
			wave := math.Sin(float64(step)*interval.Seconds()/23 + float64(seed%7))
			cpu := base * (1 + .45*wave + .35*(rand.Float64()-.5))
			if a.State == "DEPLOYING" {
				cpu = base * 3
			}
			mem := memBase * (1 + .05*wave + .02*rand.Float64())
			rx := int(float64(4000+seed%90000) * (1 + .6*wave + .4*rand.Float64()))
			tx := int(float64(1500+seed%40000) * (1 + .5*wave + .4*rand.Float64()))
			item["cpu_usage"] = math.Max(0, math.Round(cpu*10)/10)
			item["memory"] = int64(mem * (1 << 20))
			item["networks"] = []any{map[string]any{"interface_name": "eth0", "rx_bytes": rx, "tx_bytes": tx}}
			item["blkio"] = map[string]any{"read": int64(seed%50) << 20, "write": int64(seed%20) << 20}
		}
		out = append(out, item)
	}
	return out
}
