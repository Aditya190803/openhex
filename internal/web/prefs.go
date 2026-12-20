package web

import (
	"encoding/json"
	"net/http"
	"regexp"
	"sync"
)

// Per-person interface preferences (theme, hidden home cards, tour seen...).
// They live on the NAS itself, in the signed-in person's TrueNAS user
// attributes (auth.set_attribute, read back from auth.me), so they follow
// the person to any browser. OpenHex keeps them all under one attribute.
//
//	GET /api/prefs                         -> {"prefs": {key: value}}
//	PUT /api/prefs {"key": k, "value": v}  -> {"prefs": {...}}   (null removes k)

const prefsAttribute = "openhex"

var (
	prefKey   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	prefLocks sync.Map // user -> *sync.Mutex, so two quick saves do not lose each other
)

func init() {
	Handle("GET /api/prefs", getPrefs)
	Handle("PUT /api/prefs", putPrefs)
}

func readPrefs(c *Ctx) (map[string]json.RawMessage, error) {
	var me struct {
		Attributes map[string]json.RawMessage `json:"attributes"`
	}
	if err := c.Call("auth.me", &me); err != nil {
		return nil, err
	}
	prefs := map[string]json.RawMessage{}
	if raw, ok := me.Attributes[prefsAttribute]; ok && len(raw) > 0 && string(raw) != "null" {
		// Anything that is not an object (an old or foreign value) is ignored.
		_ = json.Unmarshal(raw, &prefs)
	}
	return prefs, nil
}

func getPrefs(c *Ctx) (any, error) {
	prefs, err := readPrefs(c)
	if err != nil {
		return nil, err
	}
	return map[string]any{"prefs": prefs}, nil
}

func putPrefs(c *Ctx) (any, error) {
	var in struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	if !prefKey.MatchString(in.Key) {
		return nil, Fail(http.StatusBadRequest, "That setting name is not allowed.")
	}
	if len(in.Value) > 16<<10 {
		return nil, Fail(http.StatusBadRequest, "That setting is too large to keep.")
	}
	l, _ := prefLocks.LoadOrStore(c.User, &sync.Mutex{})
	mu := l.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	prefs, err := readPrefs(c)
	if err != nil {
		return nil, err
	}
	if len(in.Value) == 0 || string(in.Value) == "null" {
		delete(prefs, in.Key)
	} else {
		prefs[in.Key] = in.Value
	}
	if len(prefs) > 200 {
		return nil, Fail(http.StatusBadRequest, "Too many settings are kept already.")
	}
	if err := c.Call("auth.set_attribute", nil, prefsAttribute, prefs); err != nil {
		return nil, err
	}
	return map[string]any{"prefs": prefs}, nil
}
