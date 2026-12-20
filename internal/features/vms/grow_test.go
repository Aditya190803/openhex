package vms_test

import (
	"fmt"
	"testing"

	"github.com/Aditya190803/openhex/internal/testkit"
)

type diskDev struct {
	ID      int    `json:"id"`
	Kind    string `json:"kind"`
	Zvol    string `json:"zvol"`
	Size    int64  `json:"size"`
	GrowMax int64  `json:"grow_max"`
}

func haDisk(t *testing.T, app *testkit.App) (int, diskDev, int) {
	t.Helper()
	var out struct {
		VM struct {
			ID int `json:"id"`
		} `json:"vm"`
		Devices []diskDev `json:"devices"`
	}
	app.Get("/api/vms/1", &out)
	nic := 0
	var disk diskDev
	for _, d := range out.Devices {
		switch d.Kind {
		case "disk":
			disk = d
		case "nic":
			nic = d.ID
		}
	}
	return out.VM.ID, disk, nic
}

func TestGrowVirtualDisk(t *testing.T) {
	const gb = int64(1) << 30
	app := testkit.Start(t)
	addPool(app)
	id, d, nic := haDisk(t, app)
	if d.Zvol != "tank/homeassistant-disk0" || d.Size != 32*gb || d.GrowMax <= d.Size || d.GrowMax%gb != 0 {
		t.Fatalf("disk: %+v", d)
	}
	grow := fmt.Sprintf("/api/vms/%d/devices/%d/grow", id, d.ID)
	failCode(t, app, "POST", grow, map[string]any{"size_gib": 16}, 400, "cannot be made smaller")
	failCode(t, app, "POST", grow, map[string]any{"size_gib": 32}, 400, "already 32 GB")
	failCode(t, app, "POST", grow, map[string]any{"size_gib": d.GrowMax/gb + 1}, 400, "not enough free space")
	failCode(t, app, "POST", grow, map[string]any{"size_gib": 0}, 400, "new disk size")
	failCode(t, app, "POST", fmt.Sprintf("/api/vms/%d/devices/%d/grow", id, nic), map[string]any{"size_gib": 64}, 400, "Only virtual disks")
	failCode(t, app, "POST", fmt.Sprintf("/api/vms/%d/devices/999/grow", id), map[string]any{"size_gib": 64}, 404, "")

	var out map[string]any
	app.Post(grow, map[string]any{"size_gib": 64}, &out)
	if _, d2, _ := haDisk(t, app); d2.Size != 64*gb {
		t.Fatalf("after growing: %+v", d2)
	}

	// Only while the virtual machine is off.
	app.Post(fmt.Sprintf("/api/vms/%d/power", id), map[string]string{"action": "start"}, nil)
	failCode(t, app, "POST", grow, map[string]any{"size_gib": 96}, 409, "Turn HomeAssistant off first")
}
