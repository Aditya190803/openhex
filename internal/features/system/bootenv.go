package system

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/Aditya190803/openhex/internal/web"
)

// Older TrueNAS versions (boot environments). Every update leaves the
// version it replaced on the boot drive, so the NAS can go back to it. They
// fill the boot drive over time; TrueNAS's "boot pool is almost full" alert
// asks to remove old ones. boot.environment.query lists them (25.10 and 27;
// fields id, active, activated, created, used_bytes, keep);
// boot.environment.destroy {"id": ...} removes one. TrueNAS refuses to remove
// the running one; OpenHex also keeps the one chosen for the next start.

// BootEnv is one installed TrueNAS version on the boot drive.
type BootEnv struct {
	ID      string     `json:"id"`
	Created *time.Time `json:"created"`
	Size    int64      `json:"size"`
	Active  bool       `json:"active"` // running now
	Next    bool       `json:"next"`   // starts next time
	Keep    bool       `json:"keep"`   // TrueNAS's updater will not remove it by itself
	CanDrop bool       `json:"can_delete"`
}

type tnBootEnv struct {
	ID        string          `json:"id"`
	Active    bool            `json:"active"`
	Activated bool            `json:"activated"`
	Created   json.RawMessage `json:"created"`
	UsedBytes int64           `json:"used_bytes"`
	Keep      bool            `json:"keep"`
}

func bootEnvs(c *web.Ctx) ([]BootEnv, error) {
	var rows []tnBootEnv
	if err := c.Call("boot.environment.query", &rows); err != nil {
		return nil, err
	}
	out := []BootEnv{}
	for _, r := range rows {
		out = append(out, BootEnv{ID: r.ID, Created: parseTime(r.Created), Size: r.UsedBytes, Active: r.Active, Next: r.Activated,
			Keep: r.Keep, CanDrop: !r.Active && !r.Activated})
	}
	// Running first, then the next one, then newest first.
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].Active != out[b].Active {
			return out[a].Active
		}
		if out[a].Next != out[b].Next {
			return out[a].Next
		}
		ta, tb := out[a].Created, out[b].Created
		if ta != nil && tb != nil && !ta.Equal(*tb) {
			return ta.After(*tb)
		}
		return out[a].ID > out[b].ID
	})
	return out, nil
}

func listBootEnvs(c *web.Ctx) (any, error) {
	envs, err := bootEnvs(c)
	if methodMissing(err) {
		return map[string]any{"supported": false, "versions": []BootEnv{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var total int64
	for _, e := range envs {
		if e.CanDrop {
			total += e.Size
		}
	}
	return map[string]any{"supported": true, "versions": envs, "removable_bytes": total}, nil
}

func deleteBootEnv(c *web.Ctx) (any, error) {
	var in struct {
		Confirm string `json:"confirm"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	id := c.Path("id")
	envs, err := bootEnvs(c)
	if err != nil {
		return nil, err
	}
	for _, e := range envs {
		if e.ID != id {
			continue
		}
		switch {
		case e.Active:
			return nil, web.Fail(http.StatusConflict, "This is the version the NAS is running now. It cannot be removed.")
		case e.Next:
			return nil, web.Fail(http.StatusConflict, "The NAS starts this version next time. It cannot be removed.")
		case strings.TrimSpace(in.Confirm) != e.ID:
			return nil, bad("Type the version, " + e.ID + ", to confirm.")
		}
		if err := c.Call("boot.environment.destroy", nil, map[string]any{"id": e.ID}); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": e.ID}, nil
	}
	return nil, web.Fail(http.StatusNotFound, "There is no older TrueNAS version called "+id+" on the boot drive.")
}
