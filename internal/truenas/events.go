package truenas

// Subscriptions to TrueNAS events (JSON-RPC 2.0, TrueNAS 25.04 and later).
//
// A client calls core.subscribe with an event name, such as "app.stats", and
// gets back a subscription id. TrueNAS then sends notifications (messages
// without an id) on the same connection:
//
//	{"jsonrpc": "2.0", "method": "collection_update",
//	 "params": {"msg": "added", "collection": "app.stats", "fields": [...]}}
//
// and, when an event source ends by itself (for example because the apps
// service stopped), one last
//
//	{"jsonrpc": "2.0", "method": "notify_unsubscribed",
//	 "params": {"collection": "app.stats", "error": {...} | null}}
//
// core.unsubscribe with the id ends a subscription early. See
// middlewared/api/base/server/ws_handler/rpc.py (send_event and
// notify_unsubscribed) in the TrueNAS middleware.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

// Event is one notification from a subscription.
type Event struct {
	// Collection is the event name, such as "app.stats".
	Collection string `json:"collection"`
	// Msg is "added", "changed" or "removed" for collection_update, and
	// "unsubscribed" when TrueNAS ended the subscription.
	Msg    string          `json:"msg"`
	ID     json.RawMessage `json:"id,omitempty"`
	Fields json.RawMessage `json:"fields,omitempty"`
	// Err is set when TrueNAS ended the subscription because of an error.
	Err error `json:"-"`
}

// Ended reports whether TrueNAS ended the subscription with this event.
func (e Event) Ended() bool { return e.Msg == "unsubscribed" }

type subscription struct {
	id   string
	name string
	fn   func(Event)
}

// subs holds every client's subscriptions. Client lives in client.go; its
// subscription state lives here, keyed by the client.
var (
	subsMu sync.Mutex
	subs   = map[*Client][]*subscription{}
	// watched marks clients whose end is already being waited for.
	watched = map[*Client]bool{}
)

// Subscribe asks TrueNAS for events named name (an event name, optionally
// followed by ":" and JSON arguments, like `app.stats:{"interval": 2}`) and
// calls fn for each one, from the connection's read loop: fn must return
// quickly. It returns the subscription id for Unsubscribe.
func (c *Client) Subscribe(ctx context.Context, name string, fn func(Event)) (string, error) {
	if fn == nil {
		return "", errors.New("no event handler given")
	}
	s := &subscription{name: name, fn: fn}
	// Register before asking, so an event that arrives right after the
	// reply is not lost.
	subsMu.Lock()
	subs[c] = append(subs[c], s)
	subsMu.Unlock()
	var id string
	if err := c.Call(ctx, "core.subscribe", &id, name); err != nil {
		c.dropSub(s)
		return "", err
	}
	subsMu.Lock()
	s.id = id
	if !watched[c] {
		watched[c] = true
		go func() { // forget the client's subscriptions once it is gone
			<-c.closed
			subsMu.Lock()
			delete(subs, c)
			delete(watched, c)
			subsMu.Unlock()
		}()
	}
	subsMu.Unlock()
	return id, nil
}

// Unsubscribe ends a subscription.
func (c *Client) Unsubscribe(ctx context.Context, id string) error {
	subsMu.Lock()
	var found *subscription
	for _, s := range subs[c] {
		if s.id == id {
			found = s
		}
	}
	subsMu.Unlock()
	if found != nil {
		c.dropSub(found)
	}
	if c.Closed() {
		return nil
	}
	return c.Call(ctx, "core.unsubscribe", nil, id)
}

// Done is closed when the connection to TrueNAS ends.
func (c *Client) Done() <-chan struct{} { return c.closed }

// Host is the host name or address OpenHex uses to reach TrueNAS, without
// the port, or "" if unknown.
func (c *Client) Host() string {
	h := strings.TrimPrefix(strings.TrimPrefix(c.httpBase, "https://"), "http://")
	if strings.HasPrefix(h, "[") {
		if i := strings.Index(h, "]"); i > 0 {
			return h[1:i]
		}
	}
	if i := strings.LastIndex(h, ":"); i > 0 && strings.Count(h, ":") == 1 {
		h = h[:i]
	}
	return h
}

func (c *Client) dropSub(s *subscription) {
	subsMu.Lock()
	defer subsMu.Unlock()
	list := subs[c]
	for i, x := range list {
		if x == s {
			subs[c] = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(subs[c]) == 0 {
		delete(subs, c)
	}
}

// sameEvent reports whether a collection name in a notification belongs to
// a subscription made with name. TrueNAS may echo the name with or without
// the ":{args}" part.
func sameEvent(collection, name string) bool {
	if collection == name {
		return true
	}
	short := func(s string) string {
		if i := strings.Index(s, ":"); i >= 0 {
			return s[:i]
		}
		return s
	}
	return short(collection) == short(name)
}

// handleNotification receives JSON-RPC notifications (messages without an
// id), such as events from subscriptions, and hands them to the matching
// subscribers. Unknown notifications are ignored.
func (c *Client) handleNotification(data []byte) {
	var n struct {
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if json.Unmarshal(data, &n) != nil {
		return
	}
	var ev Event
	switch n.Method {
	case "collection_update":
		if json.Unmarshal(n.Params, &ev) != nil {
			return
		}
	case "notify_unsubscribed":
		var p struct {
			Collection string          `json:"collection"`
			Error      json.RawMessage `json:"error"`
		}
		if json.Unmarshal(n.Params, &p) != nil {
			return
		}
		ev = Event{Collection: p.Collection, Msg: "unsubscribed"}
		if len(p.Error) > 0 && string(p.Error) != "null" {
			var e struct {
				Reason  string `json:"reason"`
				Message string `json:"message"`
			}
			_ = json.Unmarshal(p.Error, &e)
			msg := strings.TrimSpace(e.Reason)
			if msg == "" {
				msg = e.Message
			}
			if msg == "" {
				msg = "TrueNAS ended the subscription"
			}
			ev.Err = errors.New(msg)
		}
	default:
		return
	}
	subsMu.Lock()
	var hit []*subscription
	for _, s := range subs[c] {
		if sameEvent(ev.Collection, s.name) {
			hit = append(hit, s)
		}
	}
	subsMu.Unlock()
	for _, s := range hit {
		s.fn(ev)
		if ev.Ended() {
			c.dropSub(s)
		}
	}
}
