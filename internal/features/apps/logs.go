package apps

// An app's live log. TrueNAS offers a container's log only as an event
// source, app.container_log_follow:{"app_name", "container_id",
// "tail_lines"}, which sends the last lines and then each new one as it is
// written (plugins/apps/logs.py). OpenHex follows one container per
// TrueNAS connection, keeps its recent lines numbered, and the page asks
// for the lines after the last one it has. Nobody asking for a while ends
// the stream.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

func init() {
	web.Handle("GET /api/apps/installed/{name}/logs", appLogs)
}

const (
	logEvent     = "app.container_log_follow"
	logTail      = 500
	logKeep      = 2000 // lines kept per stream
	logReplyMax  = 1000 // lines per reply
	logIdleAfter = 45 * time.Second
	logFirstWait = 1500 * time.Millisecond
)

// LogLine is one line of a container's log.
type LogLine struct {
	N    int64  `json:"n"`
	Time string `json:"time,omitempty"` // RFC 3339, when TrueNAS gave one
	Text string `json:"text"`
}

type logStream struct {
	mu      sync.Mutex
	key     string // app/container
	name    string // event name with its arguments
	id      string // subscription id, "" before the reply
	lines   []LogLine
	next    int64
	ended   bool
	err     string
	asked   time.Time
	started time.Time
	first   chan struct{}
}

var (
	logsMu    sync.Mutex
	logsByTN  = map[*truenas.Client]*logStream{}
	logsClock = time.Now
)

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

// CleanLogText removes colour codes and the line end from a log line.
func CleanLogText(s string) string {
	s = ansiRE.ReplaceAllString(s, "")
	s = strings.TrimRight(s, "\r\n")
	return strings.Map(func(r rune) rune {
		if r == '\t' || r >= ' ' && r != 0x7f {
			return r
		}
		return -1
	}, s)
}

// LogTime turns TrueNAS's timestamp (Python's str(datetime), such as
// "2026-12-20 10:04:05.123456+01:00") into RFC 3339, or "".
func LogTime(s string) string {
	s = strings.TrimSpace(s)
	for _, l := range []string{"2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05-07:00", time.RFC3339Nano} {
		if t, err := time.Parse(l, s); err == nil {
			return t.Format(time.RFC3339Nano)
		}
	}
	return ""
}

func (st *logStream) onEvent(ev truenas.Event) {
	// TrueNAS names the event with its arguments; another container's
	// stream on the same connection must not leak in.
	if strings.Contains(ev.Collection, ":") && ev.Collection != st.name {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if ev.Ended() {
		st.ended = true
		if ev.Err != nil {
			st.err = web.Friendly(ev.Err.Error())
		}
		st.closeFirst()
		return
	}
	var f struct {
		Data      string  `json:"data"`
		Timestamp *string `json:"timestamp"`
	}
	if json.Unmarshal(ev.Fields, &f) != nil {
		return
	}
	text := CleanLogText(f.Data)
	t := ""
	if f.Timestamp != nil {
		t = LogTime(*f.Timestamp)
	}
	for _, l := range strings.Split(text, "\n") {
		st.next++
		st.lines = append(st.lines, LogLine{N: st.next, Time: t, Text: l})
	}
	if len(st.lines) > logKeep {
		st.lines = append([]LogLine(nil), st.lines[len(st.lines)-logKeep:]...)
	}
	st.closeFirst()
}

func (st *logStream) closeFirst() {
	select {
	case <-st.first:
	default:
		close(st.first)
	}
}

// followLog returns the stream for app/container on this connection,
// starting it (and ending any other) when needed. fresh is true when it
// just started.
func followLog(c *web.Ctx, app, container string) (*logStream, bool, error) {
	key := app + "/" + container
	logsMu.Lock()
	old := logsByTN[c.TN]
	if old != nil {
		old.mu.Lock()
		same := old.key == key && !old.ended
		if same {
			old.asked = logsClock()
		}
		old.mu.Unlock()
		if same {
			logsMu.Unlock()
			return old, false, nil
		}
	}
	arg, _ := json.Marshal(map[string]any{"app_name": app, "container_id": container, "tail_lines": logTail})
	st := &logStream{key: key, name: logEvent + ":" + string(arg), asked: logsClock(), started: logsClock(), first: make(chan struct{})}
	logsByTN[c.TN] = st
	if old == nil {
		go func(tn *truenas.Client) { // forget it with the connection
			<-tn.Done()
			logsMu.Lock()
			delete(logsByTN, tn)
			logsMu.Unlock()
		}(c.TN)
	}
	logsMu.Unlock()
	if old != nil {
		stopLog(c.TN, old)
	}
	ctx, cancel := context.WithTimeout(c.Context, 10*time.Second)
	id, err := c.TN.Subscribe(ctx, st.name, st.onEvent)
	cancel()
	if err != nil {
		logsMu.Lock()
		if logsByTN[c.TN] == st {
			delete(logsByTN, c.TN)
		}
		logsMu.Unlock()
		if methodMissing(err) {
			return nil, false, web.Fail(http.StatusNotImplemented, "This TrueNAS version does not offer app logs.")
		}
		return nil, false, err
	}
	st.mu.Lock()
	st.id = id
	st.mu.Unlock()
	go idleLog(c.TN, st)
	return st, true, nil
}

func stopLog(tn *truenas.Client, st *logStream) {
	st.mu.Lock()
	id, ended := st.id, st.ended
	st.ended = true
	st.mu.Unlock()
	if id != "" && !ended {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = tn.Unsubscribe(ctx, id)
		cancel()
	}
}

// idleLog ends a stream nobody has asked about for a while.
func idleLog(tn *truenas.Client, st *logStream) {
	t := time.NewTicker(logIdleAfter / 3)
	defer t.Stop()
	for {
		select {
		case <-tn.Done():
			return
		case <-t.C:
		}
		st.mu.Lock()
		idle, ended := logsClock().Sub(st.asked) > logIdleAfter, st.ended
		st.mu.Unlock()
		if ended {
			return
		}
		if idle {
			logsMu.Lock()
			if logsByTN[tn] == st {
				delete(logsByTN, tn)
			}
			logsMu.Unlock()
			stopLog(tn, st)
			return
		}
	}
}

// LinesAfter returns up to max lines numbered after n, and whether older
// lines than the ones returned were dropped.
func LinesAfter(lines []LogLine, n int64, max int) ([]LogLine, bool) {
	i := 0
	for i < len(lines) && lines[i].N <= n {
		i++
	}
	out := lines[i:]
	skipped := len(lines) > 0 && lines[0].N > n+1 && n > 0
	if len(out) > max {
		out, skipped = out[len(out)-max:], true
	}
	return append([]LogLine(nil), out...), skipped
}

func appLogs(c *web.Ctx) (any, error) {
	if c.TN == nil {
		return nil, web.Fail(http.StatusServiceUnavailable, "Not connected to TrueNAS.")
	}
	name := c.Path("name")
	a, err := findApp(c, name, false)
	if err != nil {
		return nil, err
	}
	v := viewOf(*a)
	out := map[string]any{"containers": v.Containers, "lines": []LogLine{}, "next": 0, "running": false}
	running := a.State == "RUNNING" || a.State == "DEPLOYING" || a.State == "CRASHED"
	if !running || len(v.Containers) == 0 {
		return out, nil
	}
	container := c.R.URL.Query().Get("container")
	if container == "" {
		container = v.Containers[0].ID
	}
	found := false
	for _, ct := range v.Containers {
		found = found || ct.ID == container
	}
	if !found {
		return nil, web.Fail(http.StatusNotFound, fmt.Sprintf("%s has no part with that id. It may have restarted: pick it again.", v.Title))
	}
	after, _ := strconv.ParseInt(c.R.URL.Query().Get("after"), 10, 64)
	st, fresh, err := followLog(c, name, container)
	if err != nil {
		return nil, err
	}
	if fresh && after > 0 {
		// A new stream (the old one ended or followed another part) starts
		// its numbering again: the page starts over.
		after = 0
		out["reset"] = true
	}
	if fresh || after == 0 {
		select { // the first lines come right after subscribing
		case <-st.first:
			// a burst of the last lines: give it a moment to arrive whole
			select {
			case <-time.After(150 * time.Millisecond):
			case <-c.Context.Done():
			}
		case <-time.After(logFirstWait):
		case <-c.Context.Done():
		}
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	lines, skipped := LinesAfter(st.lines, after, logReplyMax)
	out["running"] = true
	out["container"] = container
	out["lines"] = lines
	out["next"] = st.next
	out["skipped"] = skipped
	out["ended"] = st.ended
	if st.err != "" {
		out["error"] = st.err
	}
	return out, nil
}
