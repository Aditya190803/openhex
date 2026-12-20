package storage

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/Aditya190803/openhex/internal/web"
)

// Pool feature upgrade. After a TrueNAS update, ZFS may offer features the
// pool does not use yet. pool.query with extra.is_upgraded says so (25.10
// also has pool.is_upgraded, removed in 27; the query extra works in both).
// pool.upgrade turns every supported feature on. It is one-way: an upgraded
// pool can no longer be opened by older TrueNAS versions, so a boot
// environment of an older version cannot use it either.

// UpgradeInfo says whether a pool can take new features.
type UpgradeInfo struct {
	Available bool `json:"available"`
}

func upgradeInfo(c *web.Ctx, id int) UpgradeInfo {
	var rows []struct {
		IsUpgraded *bool `json:"is_upgraded"`
	}
	if err := c.Call("pool.query", &rows, [][]any{{"id", "=", id}}, map[string]any{"extra": map[string]any{"is_upgraded": true}}); err != nil || len(rows) != 1 || rows[0].IsUpgraded == nil {
		return UpgradeInfo{}
	}
	return UpgradeInfo{Available: !*rows[0].IsUpgraded}
}

func upgradePool(c *web.Ctx) (any, error) {
	var in struct {
		Confirm string `json:"confirm"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	st, err := loadState(c)
	if err != nil {
		return nil, err
	}
	p, err := st.pool(c.Path("name"))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Confirm) != p.Name {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("Type the pool name, %s, to confirm.", p.Name))
	}
	if !upgradeInfo(c, p.ID).Available {
		return nil, web.Fail(http.StatusConflict, "This pool already uses every feature this TrueNAS version offers.")
	}
	if p.Status != "ONLINE" {
		return nil, web.Fail(http.StatusConflict, "Fix the pool's problems first: upgrade it once it is healthy again.")
	}
	if err := c.Call("pool.upgrade", nil, p.ID); err != nil {
		return nil, err
	}
	return map[string]any{"upgraded": true}, nil
}
