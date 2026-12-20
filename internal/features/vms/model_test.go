package vms

import (
	"strings"
	"testing"

	"github.com/Aditya190803/openhex/internal/truenas"
)

func limits() Limits {
	return Limits{MaxCPUs: 12, HostMiB: 32768, PoolFree: map[string]int64{"tank": 1000 * gib}, Networks: []string{"br0", "eno1"}, TPMWorks: true,
		HasVMName: func(n string) bool { return strings.EqualFold(n, "taken") }}
}

func TestPresets(t *testing.T) {
	if len(Presets()) != 3 {
		t.Fatalf("want 3 presets, got %d", len(Presets()))
	}
	w, ok := PresetFor("windows")
	if !ok || !w.TPM || !w.SecureBoot || w.DiskBus != "AHCI" || w.NICType != "E1000" || w.Time != "LOCAL" || w.MemoryMiB < 4096 || w.DiskGiB < 64 {
		t.Fatalf("windows preset looks wrong: %+v", w)
	}
	l, _ := PresetFor("linux")
	if l.TPM || l.DiskBus != "VIRTIO" || l.NICType != "VIRTIO" || l.Time != "UTC" {
		t.Fatalf("linux preset looks wrong: %+v", l)
	}
	if _, ok := PresetFor("beos"); ok {
		t.Fatal("unknown preset should not exist")
	}
}

func TestBuildPlanWindows(t *testing.T) {
	plan, err := BuildPlan(CreateIn{Kind: "windows", Name: "Win11", Pool: "tank", ISO: "/mnt/tank/isos/Win11.iso", Network: "br0", Autostart: true}, limits())
	if err != nil {
		t.Fatal(err)
	}
	vm := plan.VM
	if vm["cores"] != 4 || vm["vcpus"] != 1 || vm["memory"] != int64(8192) || vm["trusted_platform_module"] != true ||
		vm["enable_secure_boot"] != true || vm["bootloader"] != "UEFI" || vm["time"] != "LOCAL" || vm["autostart"] != true {
		t.Fatalf("vm args: %+v", vm)
	}
	if plan.ZvolName != "tank/win11-disk0" {
		t.Fatalf("zvol %q", plan.ZvolName)
	}
	if len(plan.Devices) != 4 {
		t.Fatalf("want disk, cdrom, nic, display; got %+v", plan.Devices)
	}
	d := plan.Devices[0]
	if d["dtype"] != "DISK" || d["create_zvol"] != true || d["zvol_volsize"] != 64*gib || d["type"] != "AHCI" {
		t.Fatalf("disk: %+v", d)
	}
	if plan.Devices[1]["dtype"] != "CDROM" || plan.Devices[1]["path"] != "/mnt/tank/isos/Win11.iso" {
		t.Fatalf("cdrom: %+v", plan.Devices[1])
	}
	if plan.Devices[2]["nic_attach"] != "br0" || plan.Devices[2]["type"] != "E1000" {
		t.Fatalf("nic: %+v", plan.Devices[2])
	}
	if plan.Devices[3]["type"] != "SPICE" || plan.Devices[3]["web"] != true || plan.Devices[3]["bind"] != "127.0.0.1" {
		t.Fatalf("display: %+v", plan.Devices[3])
	}
}

func TestBuildPlanLinuxCustom(t *testing.T) {
	plan, err := BuildPlan(CreateIn{Kind: "linux", Name: "ubuntu", Pool: "tank", Cores: 6, MemoryMiB: 2048, DiskGiB: 100, Display: "vnc", Password: "secret1", LegacyBIOS: true}, limits())
	if err != nil {
		t.Fatal(err)
	}
	if plan.VM["cores"] != 6 || plan.VM["memory"] != int64(2048) || plan.VM["bootloader"] != "UEFI_CSM" || plan.VM["trusted_platform_module"] != false {
		t.Fatalf("vm: %+v", plan.VM)
	}
	if _, ok := plan.VM["enable_secure_boot"]; ok {
		t.Fatal("linux should not ask for secure boot")
	}
	if len(plan.Devices) != 3 { // no ISO
		t.Fatalf("devices: %+v", plan.Devices)
	}
	if _, ok := plan.Devices[1]["nic_attach"]; ok {
		t.Fatal("default network should leave nic_attach unset")
	}
	disp := plan.Devices[2]
	if disp["type"] != "VNC" || disp["bind"] != "0.0.0.0" || disp["password"] != "secret1" || disp["web"] != false {
		t.Fatalf("vnc display: %+v", disp)
	}
	plan, err = BuildPlan(CreateIn{Kind: "other", Name: "x", Pool: "tank", Display: "none"}, limits())
	if err != nil || len(plan.Devices) != 2 {
		t.Fatalf("no display: %v %+v", err, plan.Devices)
	}
}

func TestBuildPlanRejects(t *testing.T) {
	cases := []struct {
		in   CreateIn
		says string
	}{
		{CreateIn{Kind: "", Name: "a", Pool: "tank"}, "Pick what"},
		{CreateIn{Kind: "linux", Name: "", Pool: "tank"}, "Give the virtual machine a name"},
		{CreateIn{Kind: "linux", Name: "my vm", Pool: "tank"}, "only letters"},
		{CreateIn{Kind: "linux", Name: "my-vm", Pool: "tank"}, "only letters"},
		{CreateIn{Kind: "linux", Name: "Taken", Pool: "tank"}, "already exists"},
		{CreateIn{Kind: "linux", Name: "a", Pool: "tank", Cores: 13}, "between 1 and 12"},
		{CreateIn{Kind: "linux", Name: "a", Pool: "tank", MemoryMiB: 100}, "at least 256"},
		{CreateIn{Kind: "linux", Name: "a", Pool: "tank", MemoryMiB: 32768}, "at most 31 GB"},
		{CreateIn{Kind: "windows", Name: "a", Pool: "tank", DiskGiB: 30}, "at least 64 GB"},
		{CreateIn{Kind: "linux", Name: "a", Pool: ""}, "Pick the pool"},
		{CreateIn{Kind: "linux", Name: "a", Pool: "other"}, "no pool called"},
		{CreateIn{Kind: "linux", Name: "a", Pool: "tank", DiskGiB: 2000}, "only 1.1 TB free"},
		{CreateIn{Kind: "linux", Name: "a", Pool: "tank", ISO: "/etc/passwd.iso"}, "/mnt/"},
		{CreateIn{Kind: "linux", Name: "a", Pool: "tank", ISO: "/mnt/tank/../etc/x.iso"}, "/mnt/"},
		{CreateIn{Kind: "linux", Name: "a", Pool: "tank", ISO: "/mnt/tank/readme.txt"}, ".iso"},
		{CreateIn{Kind: "linux", Name: "a", Pool: "tank", Network: "wlan9"}, "not available"},
		{CreateIn{Kind: "linux", Name: "a", Pool: "tank", Display: "vnc"}, "password of 6 to 8"},
		{CreateIn{Kind: "linux", Name: "a", Pool: "tank", Display: "rdp"}, "how to see the screen"},
	}
	for _, c := range cases {
		_, err := BuildPlan(c.in, limits())
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%+v: got %v, want %q", c.in, err, c.says)
		}
	}
}

func TestStateWords(t *testing.T) {
	for state, want := range map[string]string{"RUNNING": "Running", "STOPPED": "Turned off", "SUSPENDED": "Paused", "ERROR": "Has a problem", "": "Unknown", "MIGRATING": "Migrating"} {
		if got, _ := StateWords(state); got != want {
			t.Errorf("%s: got %q want %q", state, got, want)
		}
	}
}

func TestNetworkChoicesBothShapes(t *testing.T) {
	b, i := NetworkChoices(map[string]any{"BRIDGE": []any{"br0"}, "MACVLAN": []any{"eno1", "eno2"}})
	if len(b) != 1 || len(i) != 2 {
		t.Fatalf("27 shape: %v %v", b, i)
	}
	b, i = NetworkChoices(map[string]any{"br1": "br1", "enp3s0": "enp3s0"})
	if len(b) != 1 || b[0] != "br1" || len(i) != 1 || i[0] != "enp3s0" {
		t.Fatalf("25.10 shape: %v %v", b, i)
	}
}

func TestPCIChoices(t *testing.T) {
	s := func(v string) *string { return &v }
	gpu := tnPCI{Available: true, Description: "GPU"}
	gpu.Capability.Class = s("0x030000")
	sata := tnPCI{Available: false, Critical: true}
	sata.Capability.Class = s("0x010601")
	out := PCIChoices(map[string]tnPCI{"pci_b": sata, "pci_a": gpu}, true)
	if len(out) != 2 || out[0].Kind != "gpu" || !out[0].Available || out[1].Available || !strings.Contains(out[1].Problem, "needs this device") {
		t.Fatalf("choices: %+v", out)
	}
	out = PCIChoices(map[string]tnPCI{"pci_a": gpu}, false)
	if out[0].Available || !strings.Contains(out[0].Problem, "IOMMU") {
		t.Fatalf("no iommu: %+v", out)
	}
}

func TestDescribeDevice(t *testing.T) {
	d := describeDevice(tnDevice{ID: 3, Attributes: map[string]any{"dtype": "DISK", "path": "/dev/zvol/tank/vm-disk0", "type": "VIRTIO"}}, map[string]int64{"tank/vm-disk0": 5})
	if d.Kind != "disk" || d.Zvol != "tank/vm-disk0" || d.SizeByte != 5 || !strings.Contains(d.Detail, "pool tank") {
		t.Fatalf("disk: %+v", d)
	}
	d = describeDevice(tnDevice{Attributes: map[string]any{"dtype": "CDROM", "path": "/mnt/tank/isos/debian.iso"}}, nil)
	if d.Kind != "cdrom" || !strings.HasPrefix(d.Detail, "debian.iso") {
		t.Fatalf("cdrom: %+v", d)
	}
}

func TestMethodMissing(t *testing.T) {
	e := &truenas.Error{Code: -32601, Message: "Method not found"}
	if !methodMissing(e) {
		t.Fatal("-32601 should count as missing")
	}
	e2 := &truenas.Error{Code: -32001}
	e2.Data.Reason = "Method does not exist: vm.query"
	if !methodMissing(e2) {
		t.Fatal("reason text should count as missing")
	}
	e3 := &truenas.Error{Code: -32001}
	e3.Data.Reason = "VM is busy"
	if methodMissing(e3) {
		t.Fatal("other errors are not missing methods")
	}
}

func TestShareMemory(t *testing.T) {
	cases := []struct{ total, floor int64 }{{8192, 4096}, {16384, 4096}, {32768, 6553}, {65536, 8192}, {262144, 8192}}
	for _, c := range cases {
		if f := NASFloorMiB(c.total); f != c.floor {
			t.Errorf("floor for %d MiB: %d, want %d", c.total, f, c.floor)
		}
	}
	u := ShareMemory(32768, 4096, 2048)
	if !u.Known || u.HardMaxMiB != 31744 || u.SafeMaxMiB != 32768-6553-4096-2048 {
		t.Fatalf("32 GB NAS: %+v", u)
	}
	if u := ShareMemory(8192, 8192, 0); u.SafeMaxMiB != 0 || u.HardMaxMiB != 7168 {
		t.Fatalf("full NAS should leave no safe room: %+v", u)
	}
	if u := ShareMemory(0, 0, 0); u.Known || u.HardMaxMiB != 0 {
		t.Fatalf("unknown memory: %+v", u)
	}
	for _, p := range Presets() {
		if p.MinCores < 1 || p.MinCores > p.Cores || p.MinMemMiB > p.MemoryMiB || p.MinDiskGiB > p.DiskGiB {
			t.Errorf("preset %s: minimums above the defaults: %+v", p.Kind, p)
		}
	}
}

func TestPoolKinds(t *testing.T) {
	k := PoolKinds([]DiskKind{
		{Type: "SSD", Pool: "fast"}, {Type: "SSD", Pool: "fast"},
		{Type: "HDD", Pool: "tank"}, {Type: "HDD", Pool: "tank"},
		{Type: "HDD", Pool: "mix"}, {Type: "SSD", Pool: "mix"},
		{Type: "UNKNOWN", Pool: "odd"}, {Type: "SSD", Pool: ""},
	})
	if len(k) != 2 || k["fast"] != "SSD" || k["tank"] != "HDD" {
		t.Fatalf("kinds: %v", k)
	}
}
