package vms_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Aditya190803/openhex/internal/fake"
	_ "github.com/Aditya190803/openhex/internal/features/vms"
	"github.com/Aditya190803/openhex/internal/testkit"
)

type vmView struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	State      string `json:"state"`
	StateText  string `json:"state_text"`
	Running    bool   `json:"running"`
	Paused     bool   `json:"paused"`
	CPUs       int    `json:"cpus"`
	MemoryMiB  int64  `json:"memory_mib"`
	Autostart  bool   `json:"autostart"`
	TPM        bool   `json:"tpm"`
	SecureBoot bool   `json:"secure_boot"`
	Firmware   string `json:"firmware"`
	ISO        string `json:"iso"`
	WebDisplay bool   `json:"web_display"`
	Disks      int    `json:"disks"`
}

type device struct {
	ID     int    `json:"id"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Zvol   string `json:"zvol"`
	Path   string `json:"path"`
}

type listOut struct {
	SupportedAPI   bool     `json:"supported_api"`
	VMs            []vmView `json:"vms"`
	Virtualization struct {
		Supported bool   `json:"supported"`
		Message   string `json:"message"`
	} `json:"virtualization"`
	Containers *[]struct {
		ID        int    `json:"id"`
		Name      string `json:"name"`
		Running   bool   `json:"running"`
		StateText string `json:"state_text"`
	} `json:"containers"`
}

func failCode(t *testing.T, app *testkit.App, method, path string, body any, want int, says string) {
	t.Helper()
	var out struct {
		Error string `json:"error"`
	}
	if code := app.Do(method, path, body, &out); code != want {
		t.Fatalf("%s %s: status %d (%s), want %d", method, path, code, out.Error, want)
	}
	if says != "" && !strings.Contains(out.Error, says) {
		t.Fatalf("%s %s: error %q should mention %q", method, path, out.Error, says)
	}
}

// addBridge gives the stand-in NAS a bridge br0 over eno1, as Settings >
// Network makes for virtual machines.
func addBridge(app *testkit.App) {
	withFake(app, func(s *fake.Server) {
		st := s.Sys()
		eno1 := st.Ifaces[0]
		st.Ifaces = append(st.Ifaces, &fake.SysIface{Name: "br0", Type: "BRIDGE", Members: []string{eno1.Name}, MAC: eno1.MAC,
			Link: true, DHCP: true, DHCPAddr: eno1.DHCPAddr})
		eno1.DHCP = false
	})
}

func withFake(app *testkit.App, fn func(s *fake.Server)) {
	app.Fake.Mu.Lock()
	defer app.Fake.Mu.Unlock()
	fn(app.Fake)
}

// addPool puts a 4 TB mirror called tank into the fake.
func addPool(app *testkit.App) {
	withFake(app, func(s *fake.Server) {
		name := "tank"
		s.Pools = append(s.Pools, &fake.Pool{ID: s.NextID("pool"), Name: name, Data: []fake.Vdev{{Type: "MIRROR", Disks: []string{"sda", "sdb"}}}})
		s.FindDisk("sda").Pool, s.FindDisk("sdb").Pool = &name, &name
		s.Datasets = append(s.Datasets, &fake.Dataset{ID: name, Pool: name, ShareType: "GENERIC", Used: 1 << 20})
	})
}

func list(t *testing.T, app *testkit.App) listOut {
	t.Helper()
	var out listOut
	app.Get("/api/vms", &out)
	return out
}

func byName(t *testing.T, app *testkit.App, name string) vmView {
	t.Helper()
	for _, v := range list(t, app).VMs {
		if v.Name == name {
			return v
		}
	}
	t.Fatalf("no VM called %s", name)
	return vmView{}
}

type detailOut struct {
	VM      vmView   `json:"vm"`
	Devices []device `json:"devices"`
}

func detail(t *testing.T, app *testkit.App, id int) detailOut {
	t.Helper()
	var out detailOut
	app.Get(fmt.Sprintf("/api/vms/%d", id), &out)
	return out
}

func devOf(d detailOut, kind string) *device {
	for i := range d.Devices {
		if d.Devices[i].Kind == kind {
			return &d.Devices[i]
		}
	}
	return nil
}

func poolFree(t *testing.T, app *testkit.App) int64 {
	var opts struct {
		Pools []struct {
			Name string `json:"name"`
			Free int64  `json:"free"`
		} `json:"pools"`
	}
	app.Get("/api/vms/options", &opts)
	for _, p := range opts.Pools {
		if p.Name == "tank" {
			return p.Free
		}
	}
	t.Fatal("no tank pool")
	return 0
}

func TestListShowsDemoVM(t *testing.T) {
	app := testkit.Start(t)
	out := list(t, app)
	if !out.SupportedAPI || !out.Virtualization.Supported {
		t.Fatalf("list: %+v", out)
	}
	if len(out.VMs) != 1 || out.VMs[0].Name != "HomeAssistant" || out.VMs[0].StateText != "Turned off" || out.VMs[0].CPUs != 2 || out.VMs[0].MemoryMiB != 4096 {
		t.Fatalf("demo VM: %+v", out.VMs)
	}
	if out.Containers != nil {
		t.Fatal("TrueNAS 25.10 has no containers")
	}
	d := detail(t, app, out.VMs[0].ID)
	if devOf(d, "disk") == nil || devOf(d, "nic") == nil || devOf(d, "display") == nil {
		t.Fatalf("devices: %+v", d.Devices)
	}
	failCode(t, app, "GET", "/api/vms/999", nil, 404, "does not exist")
	failCode(t, app, "GET", "/api/vms/abc", nil, 400, "not valid")
}

func TestPowerActions(t *testing.T) {
	app := testkit.Start(t)
	vm := byName(t, app, "HomeAssistant")
	path := fmt.Sprintf("/api/vms/%d/power", vm.ID)
	failCode(t, app, "POST", path, map[string]string{"action": "stop"}, 400, "already turned off")
	app.Post(path, map[string]string{"action": "start"}, nil)
	if v := byName(t, app, "HomeAssistant"); !v.Running || v.StateText != "Running" {
		t.Fatalf("after start: %+v", v)
	}
	failCode(t, app, "POST", path, map[string]string{"action": "start"}, 400, "already running")
	app.Post(path, map[string]string{"action": "suspend"}, nil)
	if v := byName(t, app, "HomeAssistant"); !v.Paused || v.StateText != "Paused" {
		t.Fatalf("after suspend: %+v", v)
	}
	app.Post(path, map[string]string{"action": "resume"}, nil)
	var job map[string]any
	app.Post(path, map[string]string{"action": "restart"}, &job)
	app.WaitJob(job)
	if v := byName(t, app, "HomeAssistant"); !v.Running {
		t.Fatalf("after restart: %+v", v)
	}
	app.Post(path, map[string]string{"action": "stop"}, &job)
	app.WaitJob(job)
	if v := byName(t, app, "HomeAssistant"); v.Running || v.State != "STOPPED" {
		t.Fatalf("after stop: %+v", v)
	}
	app.Post(path, map[string]string{"action": "start"}, nil)
	app.Post(path, map[string]string{"action": "poweroff"}, nil)
	if v := byName(t, app, "HomeAssistant"); v.Running {
		t.Fatalf("after force off: %+v", v)
	}
	failCode(t, app, "POST", path, map[string]string{"action": "explode"}, 400, "Pick start")

	// Not enough memory: give it more than is free and start.
	app.Put(fmt.Sprintf("/api/vms/%d", vm.ID), map[string]any{"memory_mib": 30000}, nil)
	failCode(t, app, "POST", path, map[string]string{"action": "start"}, 400, "not enough free memory")
}

func TestNoVirtualization(t *testing.T) {
	app := testkit.Start(t)
	withFake(app, func(s *fake.Server) { s.Ext["vms.novirt"] = true })
	out := list(t, app)
	if out.Virtualization.Supported || !strings.Contains(out.Virtualization.Message, "BIOS") {
		t.Fatalf("virtualization: %+v", out.Virtualization)
	}
	failCode(t, app, "POST", fmt.Sprintf("/api/vms/%d/power", out.VMs[0].ID), map[string]string{"action": "start"}, 400, "VT-x")
}

func TestCreateWindowsVM(t *testing.T) {
	app := testkit.Start(t)
	var opts struct {
		Presets []struct {
			Kind string `json:"kind"`
		} `json:"presets"`
		Pools      []any    `json:"pools"`
		Bridges    []string `json:"bridges"`
		Interfaces []string `json:"interfaces"`
		Host       struct {
			MaxCPUs   int   `json:"max_cpus"`
			MemoryMiB int64 `json:"memory_mib"`
		} `json:"host"`
	}
	app.Get("/api/vms/options", &opts)
	if len(opts.Bridges) != 0 || len(opts.Interfaces) != 2 {
		t.Fatalf("no bridge yet, two ports: %+v", opts)
	}
	addBridge(app)
	app.Get("/api/vms/options", &opts)
	if len(opts.Presets) != 3 || len(opts.Pools) != 0 || len(opts.Bridges) != 1 || len(opts.Interfaces) != 2 || opts.Host.MaxCPUs != 12 || opts.Host.MemoryMiB != 32768 {
		t.Fatalf("options: %+v", opts)
	}
	in := map[string]any{"kind": "windows", "name": "Win11", "pool": "tank", "iso": "/mnt/tank/isos/Win11_24H2.iso", "network": "br0"}
	failCode(t, app, "POST", "/api/vms", in, 400, "no pool called")
	addPool(app)
	before := poolFree(t, app)

	var created struct {
		ID   int    `json:"id"`
		Disk string `json:"disk"`
	}
	app.Post("/api/vms", in, &created)
	if created.Disk != "tank/win11-disk0" {
		t.Fatalf("created: %+v", created)
	}
	d := detail(t, app, created.ID)
	if !d.VM.TPM || !d.VM.SecureBoot || d.VM.CPUs != 4 || d.VM.MemoryMiB != 8192 || d.VM.Firmware != "UEFI" || d.VM.ISO != "/mnt/tank/isos/Win11_24H2.iso" || !d.VM.WebDisplay || d.VM.Autostart {
		t.Fatalf("vm: %+v", d.VM)
	}
	kinds := []string{}
	for _, x := range d.Devices {
		kinds = append(kinds, x.Kind)
	}
	if strings.Join(kinds, ",") != "cdrom,disk,nic,display" {
		t.Fatalf("device order %v", kinds)
	}
	if disk := devOf(d, "disk"); disk.Zvol != "tank/win11-disk0" || !strings.Contains(disk.Detail, "SATA") {
		t.Fatalf("disk: %+v", disk)
	}
	if after := poolFree(t, app); before-after != 64<<30 {
		t.Fatalf("pool should lose 64 GiB, lost %d", before-after)
	}

	failCode(t, app, "POST", "/api/vms", in, 400, "already exists")
	failCode(t, app, "POST", "/api/vms", map[string]any{"kind": "linux", "name": "my vm", "pool": "tank"}, 400, "only letters")
	failCode(t, app, "POST", "/api/vms", map[string]any{"kind": "linux", "name": "big", "pool": "tank", "disk_gib": 9000}, 400, "free")
	failCode(t, app, "POST", "/api/vms", map[string]any{"kind": "linux", "name": "lan", "pool": "tank", "network": "wlan0"}, 400, "not available")
	failCode(t, app, "POST", "/api/vms", map[string]any{"kind": "linux", "name": "x", "pool": "tank", "surprise": 1}, 400, "not understood")

	// A leftover disk from an older VM with the same name gets a new name instead of failing.
	app.Delete(fmt.Sprintf("/api/vms/%d", created.ID), map[string]any{"confirm": "Win11", "delete_disks": false}, nil)
	app.Post("/api/vms", map[string]any{"kind": "linux", "name": "Win11", "pool": "tank", "display": "none"}, &created)
	if created.Disk != "tank/win11-disk1" {
		t.Fatalf("second disk name: %+v", created)
	}
	d = detail(t, app, created.ID)
	if devOf(d, "display") != nil || devOf(d, "cdrom") != nil || d.VM.TPM {
		t.Fatalf("linux without screen: %+v", d)
	}
}

func TestCreateRollsBackOnDeviceFailure(t *testing.T) {
	app := testkit.Start(t)
	addPool(app)
	before := len(list(t, app).VMs)
	free := poolFree(t, app)
	withFake(app, func(s *fake.Server) { s.Ext["vms.fail_device"] = "NIC" })
	failCode(t, app, "POST", "/api/vms", map[string]any{"kind": "linux", "name": "deb", "pool": "tank"}, 400, "connecting it to the network")
	if len(list(t, app).VMs) != before {
		t.Fatal("the half-made VM should be removed")
	}
	if poolFree(t, app) != free {
		t.Fatal("the half-made VM's disk should be removed")
	}
}

func TestUpdateVM(t *testing.T) {
	app := testkit.Start(t)
	vm := byName(t, app, "HomeAssistant")
	path := fmt.Sprintf("/api/vms/%d", vm.ID)
	var out struct {
		VM vmView `json:"vm"`
	}
	app.Put(path, map[string]any{"cores": 4, "memory_mib": 6144, "autostart": true, "description": "HA"}, &out)
	if out.VM.CPUs != 4 || out.VM.MemoryMiB != 6144 || !out.VM.Autostart {
		t.Fatalf("updated: %+v", out.VM)
	}
	failCode(t, app, "PUT", path, map[string]any{"cores": 64}, 400, "between 1 and 12")
	failCode(t, app, "PUT", path, map[string]any{"memory_mib": 100}, 400, "at least 256")
	failCode(t, app, "PUT", path, map[string]any{"memory_mib": 40000}, 400, "at most")
	failCode(t, app, "PUT", path, map[string]any{}, 400, "Nothing to change")
}

func TestDevicesAndPassthrough(t *testing.T) {
	app := testkit.Start(t)
	addPool(app)
	vm := byName(t, app, "HomeAssistant")
	base := fmt.Sprintf("/api/vms/%d", vm.ID)

	var pt struct {
		IOMMU bool `json:"iommu"`
		GPUs  []struct {
			ID        string `json:"id"`
			Available bool   `json:"available"`
			Warning   string `json:"warning"`
		} `json:"gpus"`
		PCI []struct {
			ID        string `json:"id"`
			Available bool   `json:"available"`
			Problem   string `json:"problem"`
		} `json:"pci"`
		USB []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"usb"`
	}
	app.Get(base+"/passthrough", &pt)
	if !pt.IOMMU || len(pt.GPUs) != 1 || !pt.GPUs[0].Available || pt.GPUs[0].Warning == "" || len(pt.PCI) != 2 || len(pt.USB) != 2 {
		t.Fatalf("passthrough: %+v", pt)
	}
	critical := ""
	for _, p := range pt.PCI {
		if !p.Available {
			critical = p.ID
		}
	}
	if critical == "" {
		t.Fatal("the SATA controller should not be available")
	}

	// Installer disc: add, swap, eject.
	failCode(t, app, "POST", base+"/devices", map[string]any{"kind": "cdrom", "iso": "/root/evil.iso"}, 400, "/mnt/")
	app.Post(base+"/devices", map[string]any{"kind": "cdrom", "iso": "/mnt/tank/isos/haos.iso"}, nil)
	app.Post(base+"/devices", map[string]any{"kind": "cdrom", "iso": "/mnt/tank/isos/haos2.iso"}, nil)
	d := detail(t, app, vm.ID)
	cd := devOf(d, "cdrom")
	if cd == nil || cd.Path != "/mnt/tank/isos/haos2.iso" || len(d.Devices) != 4 {
		t.Fatalf("cdrom swap: %+v", d.Devices)
	}
	app.Delete(fmt.Sprintf("%s/devices/%d", base, cd.ID), nil, nil)
	if devOf(detail(t, app, vm.ID), "cdrom") != nil {
		t.Fatal("ejected disc should be gone")
	}

	// USB and graphics card.
	app.Post(base+"/devices", map[string]any{"kind": "usb", "id": pt.USB[0].ID}, nil)
	failCode(t, app, "POST", base+"/devices", map[string]any{"kind": "usb", "id": "usb_9_9"}, 400, "not plugged in")
	app.Post(base+"/devices", map[string]any{"kind": "gpu", "id": pt.GPUs[0].ID}, nil)
	failCode(t, app, "POST", base+"/devices", map[string]any{"kind": "pci", "id": critical}, 400, "needs this device")
	failCode(t, app, "POST", base+"/devices", map[string]any{"kind": "display"}, 400, "already has a screen")
	app.Post(base+"/devices", map[string]any{"kind": "nic", "network": "eno1"}, nil)
	failCode(t, app, "POST", base+"/devices", map[string]any{"kind": "nic", "network": "wlan0"}, 400, "not available")
	failCode(t, app, "POST", base+"/devices", map[string]any{"kind": "toaster"}, 400, "Pick what")
	d = detail(t, app, vm.ID)
	if devOf(d, "usb") == nil || devOf(d, "pci") == nil {
		t.Fatalf("usb/pci: %+v", d.Devices)
	}

	// Extra disk, then erase it.
	var added struct {
		Disk string `json:"disk"`
	}
	failCode(t, app, "POST", base+"/devices", map[string]any{"kind": "disk", "pool": "tank", "size_gib": 0}, 400, "disk size")
	app.Post(base+"/devices", map[string]any{"kind": "disk", "pool": "tank", "size_gib": 10}, &added)
	if added.Disk != "tank/homeassistant-disk1" {
		t.Fatalf("extra disk: %+v", added)
	}
	var extra *device
	for _, x := range detail(t, app, vm.ID).Devices {
		if x.Zvol == added.Disk {
			x := x
			extra = &x
		}
	}
	if extra == nil {
		t.Fatal("extra disk missing")
	}
	devPath := fmt.Sprintf("%s/devices/%d", base, extra.ID)
	failCode(t, app, "DELETE", devPath, map[string]any{"delete_data": true, "confirm": "nope"}, 400, "exactly")
	app.Delete(devPath, map[string]any{"delete_data": true, "confirm": added.Disk}, nil)
	withFake(app, func(s *fake.Server) {
		if s.FindPool("tank").Used > 2<<20 {
			t.Errorf("erased disk should give its space back, pool used %d", s.FindPool("tank").Used)
		}
	})
	failCode(t, app, "DELETE", devPath, nil, 404, "not part")

	// Pass-through off in the BIOS.
	withFake(app, func(s *fake.Server) { s.Ext["vms.noiommu"] = true })
	app.Get(base+"/passthrough", &pt)
	if pt.IOMMU || pt.GPUs[0].Available {
		t.Fatalf("no iommu: %+v", pt)
	}
	failCode(t, app, "POST", base+"/devices", map[string]any{"kind": "gpu", "id": pt.GPUs[0].ID}, 400, "IOMMU")
}

func TestDisplayLink(t *testing.T) {
	app := testkit.Start(t)
	vm := byName(t, app, "HomeAssistant")
	var out struct {
		URI     *string `json:"uri"`
		Running bool    `json:"running"`
		Error   *string `json:"error"`
	}
	app.Get(fmt.Sprintf("/api/vms/%d/display", vm.ID), &out)
	if out.URI == nil || !strings.Contains(*out.URI, "/vm/display/") || !strings.Contains(*out.URI, "spice_auto.html") || !strings.HasPrefix(*out.URI, "https://") || out.Running {
		t.Fatalf("display: %+v", out)
	}
	d := detail(t, app, vm.ID)
	app.Delete(fmt.Sprintf("/api/vms/%d/devices/%d", vm.ID, devOf(d, "display").ID), nil, nil)
	app.Get(fmt.Sprintf("/api/vms/%d/display", vm.ID), &out)
	if out.URI != nil || out.Error == nil || !strings.Contains(*out.Error, "no screen") {
		t.Fatalf("no display: %+v", out)
	}
	app.Post(fmt.Sprintf("/api/vms/%d/devices", vm.ID), map[string]any{"kind": "display"}, nil)
	app.Get(fmt.Sprintf("/api/vms/%d/display", vm.ID), &out)
	if out.URI == nil {
		t.Fatal("screen should be back")
	}
}

func TestDeleteVM(t *testing.T) {
	app := testkit.Start(t)
	addPool(app)
	var created struct {
		ID   int    `json:"id"`
		Disk string `json:"disk"`
	}
	app.Post("/api/vms", map[string]any{"kind": "linux", "name": "Debian", "pool": "tank", "disk_gib": 16}, &created)
	path := fmt.Sprintf("/api/vms/%d", created.ID)
	app.Post(path+"/power", map[string]string{"action": "start"}, nil)
	failCode(t, app, "DELETE", path, map[string]any{"confirm": "debian"}, 400, "exactly")
	app.Delete(path, map[string]any{"confirm": "Debian", "delete_disks": true}, nil)
	failCode(t, app, "GET", path, nil, 404, "")
	withFake(app, func(s *fake.Server) {
		if s.FindPool("tank").Used > 2<<20 {
			t.Errorf("deleted disk should free its space, used %d", s.FindPool("tank").Used)
		}
	})
}

func TestISOPicker(t *testing.T) {
	app := testkit.Start(t)
	addPool(app)
	withFake(app, func(s *fake.Server) {
		s.Datasets = append(s.Datasets, &fake.Dataset{ID: "tank/isos", Pool: "tank", ShareType: "GENERIC"})
	})
	var out struct {
		Available bool `json:"available"`
		Folders   []struct {
			Name string `json:"name"`
			Path string `json:"path"`
		} `json:"folders"`
		Files  []any  `json:"files"`
		Parent string `json:"parent"`
	}
	app.Get("/api/vms/isos", &out)
	if len(out.Folders) != 2 || out.Folders[1].Path != "/mnt/tank/isos" {
		t.Fatalf("roots: %+v", out)
	}
	app.Get("/api/vms/isos?path=/mnt/tank/isos", &out)
	if out.Parent != "/mnt/tank" {
		t.Fatalf("folder: %+v", out)
	}
	failCode(t, app, "GET", "/api/vms/isos?path=/etc", nil, 400, "shared folder")
	failCode(t, app, "GET", "/api/vms/isos?path=/mnt/tank/../../etc", nil, 400, "shared folder")
}

func TestContainersOn27(t *testing.T) {
	app := testkit.Start(t)
	withFake(app, func(s *fake.Server) { s.Version = "TrueNAS-27.0.0" })
	out := list(t, app)
	if out.Containers == nil || len(*out.Containers) != 1 || (*out.Containers)[0].Running {
		t.Fatalf("containers: %+v", out.Containers)
	}
	id := (*out.Containers)[0].ID
	path := fmt.Sprintf("/api/vms/containers/%d/power", id)
	app.Post(path, map[string]string{"action": "start"}, nil)
	if c := (*list(t, app).Containers)[0]; !c.Running || c.StateText != "Running" {
		t.Fatalf("started: %+v", c)
	}
	var job map[string]any
	app.Post(path, map[string]string{"action": "stop"}, &job)
	app.WaitJob(job)
	if c := (*list(t, app).Containers)[0]; c.Running {
		t.Fatalf("stopped: %+v", c)
	}
	failCode(t, app, "POST", path, map[string]string{"action": "jump"}, 400, "Pick start")

	// On 27 the network choices come back as BRIDGE / MACVLAN lists.
	var opts struct {
		Bridges    []string `json:"bridges"`
		Interfaces []string `json:"interfaces"`
	}
	addBridge(app)
	app.Get("/api/vms/options", &opts)
	if len(opts.Bridges) != 1 || opts.Bridges[0] != "br0" || len(opts.Interfaces) != 2 {
		t.Fatalf("27 networks: %+v", opts)
	}
}

func TestContainersMissingOn25(t *testing.T) {
	app := testkit.Start(t)
	failCode(t, app, "POST", "/api/vms/containers/1/power", map[string]string{"action": "start"}, 400, "no Linux containers")
}

func TestSizeContext(t *testing.T) {
	app := testkit.Start(t)
	addPool(app)
	type use struct {
		Known      bool  `json:"known"`
		TotalMiB   int64 `json:"total_mib"`
		VMsMiB     int64 `json:"vms_mib"`
		VMs        int   `json:"vms"`
		FloorMiB   int64 `json:"floor_mib"`
		SafeMaxMiB int64 `json:"safe_max_mib"`
		HardMaxMiB int64 `json:"hard_max_mib"`
	}
	var opts struct {
		Pools []struct {
			Name string `json:"name"`
			Kind string `json:"kind"`
		} `json:"pools"`
		Presets []struct {
			Kind     string `json:"kind"`
			MinCores int    `json:"min_cores"`
		} `json:"presets"`
		Use use `json:"memory_use"`
	}
	app.Get("/api/vms/options", &opts)
	if len(opts.Pools) != 1 || opts.Pools[0].Kind != "HDD" {
		t.Fatalf("pool kind: %+v", opts.Pools)
	}
	if opts.Presets[0].Kind != "windows" || opts.Presets[0].MinCores != 2 {
		t.Fatalf("presets: %+v", opts.Presets)
	}
	// The demo VM is off and does not start with the NAS, so it does not count.
	if u := opts.Use; !u.Known || u.TotalMiB != 32768 || u.VMsMiB != 0 || u.FloorMiB != 6553 || u.HardMaxMiB != 31744 || u.SafeMaxMiB != 32768-6553 {
		t.Fatalf("memory use: %+v", u)
	}
	vm := byName(t, app, "HomeAssistant")
	app.Put(fmt.Sprintf("/api/vms/%d", vm.ID), map[string]any{"autostart": true}, nil)
	app.Get("/api/vms/options", &opts)
	if opts.Use.VMsMiB != 4096 || opts.Use.VMs != 1 || opts.Use.SafeMaxMiB != 32768-6553-4096 {
		t.Fatalf("a VM that starts with the NAS should count: %+v", opts.Use)
	}
	// On its own page a VM does not count against itself.
	var d struct {
		Use use `json:"memory_use"`
	}
	app.Get(fmt.Sprintf("/api/vms/%d", vm.ID), &d)
	if d.Use.VMsMiB != 0 || !d.Use.Known {
		t.Fatalf("detail memory use: %+v", d.Use)
	}
}
