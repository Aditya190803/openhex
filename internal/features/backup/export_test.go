package backup

import (
	"context"
	"encoding/json"

	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

// SetSSHStartResult makes service.control START ssh answer with result
// (as TrueNAS does with silent: true) and checks that OpenHex asked for
// silent: false. It returns a function that puts the real call back.
func SetSSHStartResult(result string) func() {
	old := runJob
	runJob = func(c *web.Ctx, ctx context.Context, method string, params ...any) (truenas.Job, error) {
		if method == "service.control" && len(params) == 3 {
			if o, ok := params[2].(map[string]any); ok && o["silent"] == false {
				return truenas.Job{State: "SUCCESS", Result: json.RawMessage(result)}, nil
			}
		}
		return old(c, ctx, method, params...)
	}
	return func() { runJob = old }
}
