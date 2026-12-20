package vms

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

// ---- TrueNAS shapes (vm.query / vm.device.query, TrueNAS 25.10 and 27) ----

type tnStatus struct {
	State       string  `json:"state"`
	PID         *int    `json:"pid"`
	DomainState *string `json:"domain_state"`
}

type tnDevice struct {
	ID         int            `json:"id"`
	VM         int            `json:"vm"`
	Order      int            `json:"order"`
	Attributes map[string]any `json:"attributes"`
}

type tnVM struct {
	ID               int        `json:"id"`
	Name             string     `json:"name"`
	Description      string     `json:"description"`
	Vcpus            int        `json:"vcpus"`
	Cores            int        `json:"cores"`
	Threads          int        `json:"threads"`
	Memory           int64      `json:"memory"` // MiB
	MinMemory        *int64     `json:"min_memory"`
	Autostart        bool       `json:"autostart"`
	Bootloader       string     `json:"bootloader"`
	TPM              bool       `json:"trusted_platform_module"`
	SecureBoot       bool       `json:"enable_secure_boot"`
	Time             string     `json:"time"`
	Devices          []tnDevice `json:"devices"`
	DisplayAvailable bool       `json:"display_available"`
	Status           tnStatus   `json:"status"`
}

func (d tnDevice) dtype() string { return str(d.Attributes["dtype"]) }

func str(v any) string {
	s, _ := v.(string)
	return s
}

func num(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int:
		return int64(n)
	case int64:
		return n
	}
	return 0
}

// ---- views sent to the browser ----

// VMView is one virtual machine in plain terms.
type VMView struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	State       string `json:"state"`
	StateText   string `json:"state_text"`
	Tone        string `json:"tone"`
	Running     bool   `json:"running"`
	Paused      bool   `json:"paused"`
	CPUs        int    `json:"cpus"`
	Cores       int    `json:"cores"`
	MemoryMiB   int64  `json:"memory_mib"`
	Autostart   bool   `json:"autostart"`
	Firmware    string `json:"firmware"`
	TPM         bool   `json:"tpm"`
	SecureBoot  bool   `json:"secure_boot"`
	HasDisplay  bool   `json:"has_display"`
	WebDisplay  bool   `json:"web_display"`
	ISO         string `json:"iso"`
	Disks       int    `json:"disks"`
}

// DeviceView is one device of a VM in plain terms.
type DeviceView struct {
	ID       int    `json:"id"`
	Kind     string `json:"kind"` // disk, cdrom, nic, display, usb, pci, raw, other
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Zvol     string `json:"zvol,omitempty"`
	Path     string `json:"path,omitempty"`
	SizeByte int64  `json:"size,omitempty"`
	// GrowMax is the biggest size a virtual disk can be grown to, in bytes
	// (0 when it cannot grow).
	GrowMax int64 `json:"grow_max,omitempty"`
	Order   int   `json:"order"`
}

// StateWords turns a TrueNAS VM state into plain words and a tone.
func StateWords(state string) (text, tone string) {
	switch strings.ToUpper(state) {
	case "RUNNING":
		return "Running", "ok"
	case "STOPPED", "SHUTOFF":
		return "Turned off", "muted"
	case "SUSPENDED", "PAUSED":
		return "Paused", "warn"
	case "CRASHED":
		return "Crashed", "bad"
	case "ERROR":
		return "Has a problem", "bad"
	case "":
		return "Unknown", "muted"
	}
	return strings.ToUpper(state[:1]) + strings.ToLower(state[1:]), "info"
}

func firmwareText(bootloader string) string {
	if bootloader == "UEFI_CSM" {
		return "Legacy BIOS"
	}
	return "UEFI"
}

func viewVM(v tnVM) VMView {
	text, tone := StateWords(v.Status.State)
	cores := max(v.Cores, 1)
	out := VMView{
		ID: v.ID, Name: v.Name, Description: v.Description, State: v.Status.State, StateText: text, Tone: tone,
		Running: strings.EqualFold(v.Status.State, "RUNNING"), Paused: strings.EqualFold(v.Status.State, "SUSPENDED"),
		CPUs: max(v.Vcpus, 1) * cores * max(v.Threads, 1), Cores: cores, MemoryMiB: v.Memory, Autostart: v.Autostart,
		Firmware: firmwareText(v.Bootloader), TPM: v.TPM, SecureBoot: v.SecureBoot,
	}
	for _, d := range v.Devices {
		switch d.dtype() {
		case "DISPLAY":
			out.HasDisplay = true
			if b, _ := d.Attributes["web"].(bool); b && str(d.Attributes["type"]) != "VNC" {
				out.WebDisplay = true
			}
		case "CDROM":
			if out.ISO == "" {
				out.ISO = str(d.Attributes["path"])
			}
		case "DISK", "RAW":
			out.Disks++
		}
	}
	return out
}

// ZvolFromPath turns /dev/zvol/tank/vm-disk0 into tank/vm-disk0.
func ZvolFromPath(p string) string {
	if !strings.HasPrefix(p, "/dev/zvol/") {
		return ""
	}
	return strings.ReplaceAll(strings.TrimPrefix(p, "/dev/zvol/"), "+", " ")
}

func describeDevice(d tnDevice, sizes map[string]int64) DeviceView {
	a := d.Attributes
	out := DeviceView{ID: d.ID, Order: d.Order}
	switch d.dtype() {
	case "DISK":
		out.Kind = "disk"
		out.Path = str(a["path"])
		out.Zvol = ZvolFromPath(out.Path)
		out.Title = "Virtual disk"
		where := out.Path
		if out.Zvol != "" {
			pool := strings.SplitN(out.Zvol, "/", 2)[0]
			where = fmt.Sprintf("Stored in pool %s as %s", pool, out.Zvol)
		}
		out.SizeByte = sizes[out.Zvol]
		out.Detail = where + busText(str(a["type"]))
	case "RAW":
		out.Kind = "raw"
		out.Path = str(a["path"])
		out.Title = "Disk image file"
		out.SizeByte = num(a["size"])
		out.Detail = out.Path + busText(str(a["type"]))
	case "CDROM":
		out.Kind = "cdrom"
		out.Path = str(a["path"])
		out.Title = "Installer disc (ISO)"
		out.Detail = path.Base(out.Path) + " from " + path.Dir(out.Path)
	case "NIC":
		out.Kind = "nic"
		out.Title = "Network"
		attach := str(a["nic_attach"])
		if attach == "" {
			attach = "the NAS's main network connection"
		}
		model := "fast VirtIO adapter"
		if str(a["type"]) == "E1000" {
			model = "Intel E1000 adapter (works without extra drivers)"
		}
		out.Detail = "Connected through " + attach + ", " + model
		if mac := str(a["mac"]); mac != "" {
			out.Detail += ", MAC " + mac
		}
	case "DISPLAY":
		out.Kind = "display"
		if str(a["type"]) == "VNC" {
			out.Title = "Screen (VNC)"
			out.Detail = fmt.Sprintf("Connect a VNC app to port %d", num(a["port"]))
		} else {
			out.Title = "Screen"
			out.Detail = "Opens in your web browser"
			if b, _ := a["web"].(bool); !b {
				out.Detail = fmt.Sprintf("SPICE app on port %d", num(a["port"]))
			}
		}
		if r := str(a["resolution"]); r != "" {
			out.Detail += ", " + r
		}
	case "USB":
		out.Kind = "usb"
		out.Title = "USB device"
		out.Detail = str(a["device"])
		if u, ok := a["usb"].(map[string]any); ok && out.Detail == "" {
			out.Detail = fmt.Sprintf("Vendor %s, product %s", str(u["vendor_id"]), str(u["product_id"]))
		}
		if out.Detail == "" {
			out.Detail = "USB controller only"
		}
	case "PCI":
		out.Kind = "pci"
		out.Title = "Passed-through PCI device"
		out.Detail = str(a["pptdev"])
	default:
		out.Kind = "other"
		out.Title = d.dtype()
	}
	return out
}

func busText(t string) string {
	switch t {
	case "VIRTIO":
		return " (fast VirtIO connection)"
	case "AHCI":
		return " (SATA connection, works without extra drivers)"
	}
	return ""
}

// ---- presets ----

// Preset is the starting point for a new VM of one kind.
type Preset struct {
	Kind       string `json:"kind"`
	Label      string `json:"label"`
	Help       string `json:"help"`
	Name       string `json:"name"`
	Cores      int    `json:"cores"`
	MinCores   int    `json:"min_cores"`
	MemoryMiB  int64  `json:"memory_mib"`
	MinMemMiB  int64  `json:"min_memory_mib"`
	DiskGiB    int    `json:"disk_gib"`
	MinDiskGiB int    `json:"min_disk_gib"`
	Bootloader string `json:"bootloader"`
	TPM        bool   `json:"tpm"`
	SecureBoot bool   `json:"secure_boot"`
	HyperV     bool   `json:"hyperv"`
	DiskBus    string `json:"disk_bus"`
	NICType    string `json:"nic_type"`
	Time       string `json:"time"`
	Resolution string `json:"resolution"`
}

var presets = []Preset{
	{Kind: "windows", Label: "Windows desktop", Help: "Windows 10 or 11. Includes the security chip (TPM) and Secure Boot that Windows 11 asks for.",
		Name: "Windows", Cores: 4, MinCores: 2, MemoryMiB: 8192, MinMemMiB: 4096, DiskGiB: 64, MinDiskGiB: 64, Bootloader: "UEFI", TPM: true, SecureBoot: true,
		HyperV: true, DiskBus: "AHCI", NICType: "E1000", Time: "LOCAL", Resolution: "1920x1080"},
	{Kind: "linux", Label: "Linux", Help: "Ubuntu, Debian, Fedora, Home Assistant OS and most other Linux systems.",
		Name: "Linux", Cores: 2, MinCores: 1, MemoryMiB: 4096, MinMemMiB: 512, DiskGiB: 32, MinDiskGiB: 8, Bootloader: "UEFI",
		DiskBus: "VIRTIO", NICType: "VIRTIO", Time: "UTC", Resolution: "1280x1024"},
	{Kind: "other", Label: "Something else", Help: "Other systems such as BSD or older software. Uses the most compatible settings.",
		Name: "MyVM", Cores: 2, MinCores: 1, MemoryMiB: 2048, MinMemMiB: 256, DiskGiB: 20, MinDiskGiB: 1, Bootloader: "UEFI",
		DiskBus: "AHCI", NICType: "E1000", Time: "UTC", Resolution: "1024x768"},
}

// ---- sharing out memory and picking a pool ----

// MemoryUse says how the NAS's memory is shared out, in MiB, so the size
// controls can say what a virtual machine leaves for the NAS.
type MemoryUse struct {
	Known       bool  `json:"known"`
	TotalMiB    int64 `json:"total_mib"`
	VMsMiB      int64 `json:"vms_mib"` // other VMs that are on or start with the NAS
	VMs         int   `json:"vms"`
	AppsMiB     int64 `json:"apps_mib"` // memory limits of running apps
	Apps        int   `json:"apps"`     // running apps
	AppsNoLimit int   `json:"apps_no_limit"`
	FloorMiB    int64 `json:"floor_mib"`    // what TrueNAS and its file cache should keep
	SafeMaxMiB  int64 `json:"safe_max_mib"` // the most a VM can have and still leave the floor
	HardMaxMiB  int64 `json:"hard_max_mib"` // the most OpenHex accepts (TrueNAS keeps 1 GB)
}

// NASFloorMiB is the memory TrueNAS should keep for itself and its ZFS file
// cache: a fifth of the total, at least 4 GB and at most 8 GB.
func NASFloorMiB(total int64) int64 {
	f := total / 5
	if f < 4096 {
		f = 4096
	}
	if f > 8192 {
		f = 8192
	}
	return f
}

// ShareMemory works out a MemoryUse from the NAS's total memory and what
// other virtual machines and apps are set to use. total 0 means unknown.
func ShareMemory(total, vms, apps int64) MemoryUse {
	u := MemoryUse{TotalMiB: total, VMsMiB: vms, AppsMiB: apps}
	if total <= 0 {
		return u
	}
	u.Known = true
	u.FloorMiB = NASFloorMiB(total)
	u.HardMaxMiB = total - 1024
	if u.HardMaxMiB < 256 {
		u.HardMaxMiB = 256
	}
	u.SafeMaxMiB = total - u.FloorMiB - vms - apps
	if u.SafeMaxMiB < 0 {
		u.SafeMaxMiB = 0
	}
	if u.SafeMaxMiB > u.HardMaxMiB {
		u.SafeMaxMiB = u.HardMaxMiB
	}
	return u
}

// DiskKind is one disk's type (HDD or SSD) and the pool it is in.
type DiskKind struct {
	Type string
	Pool string
}

// PoolKinds says, per pool, "SSD" when every disk is an SSD and "HDD" when
// every disk is a hard drive. Pools with both kinds, or unknown disks, are left out.
func PoolKinds(disks []DiskKind) map[string]string {
	out := map[string]string{}
	mixed := map[string]bool{}
	for _, d := range disks {
		if d.Pool == "" {
			continue
		}
		t := strings.ToUpper(d.Type)
		if t != "SSD" && t != "HDD" {
			mixed[d.Pool] = true
			continue
		}
		if prev, ok := out[d.Pool]; ok && prev != t {
			mixed[d.Pool] = true
		}
		out[d.Pool] = t
	}
	for p := range mixed {
		delete(out, p)
	}
	return out
}

// Presets lists the starting points for the create wizard.
func Presets() []Preset { return append([]Preset{}, presets...) }

// PresetFor returns the preset of a kind.
func PresetFor(kind string) (Preset, bool) {
	for _, p := range presets {
		if p.Kind == kind {
			return p, true
		}
	}
	return Preset{}, false
}

// ---- create plan ----

// CreateIn is what the create wizard sends.
type CreateIn struct {
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Cores       int    `json:"cores"`
	MemoryMiB   int64  `json:"memory_mib"`
	DiskGiB     int    `json:"disk_gib"`
	Pool        string `json:"pool"`
	ISO         string `json:"iso"`
	Network     string `json:"network"` // "" for TrueNAS's default, or a bridge / interface name
	Display     string `json:"display"` // web, vnc, none
	Password    string `json:"password"`
	Autostart   bool   `json:"autostart"`
	LegacyBIOS  bool   `json:"legacy_bios"`
}

// Limits are what the NAS allows, used to check a CreateIn.
type Limits struct {
	MaxCPUs   int
	HostMiB   int64
	PoolFree  map[string]int64 // bytes free by pool name
	Networks  []string         // valid non-default network choices
	TPMWorks  bool
	HasVMName func(string) bool
}

// Plan is the list of TrueNAS calls that make a VM.
type Plan struct {
	VM       map[string]any   `json:"vm"`
	Devices  []map[string]any `json:"devices"`
	ZvolName string           `json:"zvol"`
}

var vmNameRE = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// ValidateName checks a VM name the way TrueNAS does. It returns "" when fine.
func ValidateName(name string) string {
	switch {
	case name == "":
		return "Give the virtual machine a name."
	case len(name) > 100:
		return "Keep the name to 100 characters or fewer."
	case !vmNameRE.MatchString(name):
		return "Use only letters, numbers and _ in the name, with no spaces or dashes."
	}
	return ""
}

// ValidateISO checks an installer path. It returns "" when fine.
func ValidateISO(p string) string {
	if p == "" {
		return ""
	}
	if !strings.HasPrefix(p, "/mnt/") || strings.ContainsAny(p, "{}") || path.Clean(p) != p || strings.Contains(p, "/../") {
		return "Pick the installer file from a shared folder (its path starts with /mnt/)."
	}
	if !strings.HasSuffix(strings.ToLower(p), ".iso") && !strings.HasSuffix(strings.ToLower(p), ".img") {
		return "The installer should be an .iso file."
	}
	return ""
}

const gib = int64(1) << 30

// BuildPlan checks the wizard input and works out the TrueNAS calls. It is
// pure, so it is easy to test. The error is a plain-language message.
func BuildPlan(in CreateIn, lim Limits) (Plan, error) {
	p, ok := PresetFor(in.Kind)
	if !ok {
		return Plan{}, fmt.Errorf("Pick what the virtual machine is for: Windows, Linux or something else.")
	}
	in.Name = strings.TrimSpace(in.Name)
	if msg := ValidateName(in.Name); msg != "" {
		return Plan{}, fmt.Errorf("%s", msg)
	}
	if lim.HasVMName != nil && lim.HasVMName(in.Name) {
		return Plan{}, fmt.Errorf("A virtual machine called %s already exists. Pick another name.", in.Name)
	}
	if in.Cores == 0 {
		in.Cores = p.Cores
	}
	if in.MemoryMiB == 0 {
		in.MemoryMiB = p.MemoryMiB
	}
	if in.DiskGiB == 0 {
		in.DiskGiB = p.DiskGiB
	}
	maxCPUs := lim.MaxCPUs
	if maxCPUs <= 0 {
		maxCPUs = 16
	}
	if in.Cores < 1 || in.Cores > maxCPUs {
		return Plan{}, fmt.Errorf("Pick between 1 and %d processor cores.", maxCPUs)
	}
	if in.MemoryMiB < 256 {
		return Plan{}, fmt.Errorf("Give it at least 256 MB of memory.")
	}
	if lim.HostMiB > 0 && in.MemoryMiB > lim.HostMiB-1024 {
		return Plan{}, fmt.Errorf("The NAS has %s of memory in total and needs some for itself. Give the virtual machine at most %s.",
			mibText(lim.HostMiB), mibText(lim.HostMiB-1024))
	}
	if in.DiskGiB < 1 || in.DiskGiB > 64*1024 {
		return Plan{}, fmt.Errorf("Pick a disk size between 1 GB and 64 TB.")
	}
	if in.Kind == "windows" && in.DiskGiB < p.MinDiskGiB {
		return Plan{}, fmt.Errorf("Windows needs a disk of at least %d GB.", p.MinDiskGiB)
	}
	if in.Pool == "" {
		return Plan{}, fmt.Errorf("Pick the pool that will hold the virtual machine's disk.")
	}
	free, ok := lim.PoolFree[in.Pool]
	if !ok {
		return Plan{}, fmt.Errorf("There is no pool called %q.", in.Pool)
	}
	if int64(in.DiskGiB)*gib > free {
		return Plan{}, fmt.Errorf("Pool %s has only %s free. Pick a smaller disk or another pool.", in.Pool, bytesText(free))
	}
	if msg := ValidateISO(in.ISO); msg != "" {
		return Plan{}, fmt.Errorf("%s", msg)
	}
	if in.Network != "" && !contains(lim.Networks, in.Network) {
		return Plan{}, fmt.Errorf("The network %q is not available on this NAS.", in.Network)
	}
	switch in.Display {
	case "", "web":
		in.Display = "web"
	case "vnc":
		if len(in.Password) < 6 || len(in.Password) > 8 {
			return Plan{}, fmt.Errorf("A VNC screen can be reached from any computer on your network, so give it a password of 6 to 8 characters.")
		}
	case "none":
	default:
		return Plan{}, fmt.Errorf("Pick how to see the screen.")
	}
	if in.Display == "web" && in.Password != "" && len(in.Password) > 64 {
		return Plan{}, fmt.Errorf("Keep the screen password to 64 characters or fewer.")
	}

	bootloader := p.Bootloader
	secure := p.SecureBoot
	if in.LegacyBIOS {
		bootloader, secure = "UEFI_CSM", false
	}
	tpm := p.TPM && lim.TPMWorks
	vm := map[string]any{
		"name": in.Name, "description": strings.TrimSpace(in.Description),
		"vcpus": 1, "cores": in.Cores, "threads": 1, "memory": in.MemoryMiB,
		"bootloader": bootloader, "autostart": in.Autostart, "time": p.Time,
		"trusted_platform_module": tpm, "hyperv_enlightenments": p.HyperV,
		"cpu_mode": "HOST-MODEL", "shutdown_timeout": 90,
	}
	if secure {
		vm["enable_secure_boot"] = true
	}
	zvol := in.Pool + "/" + strings.ToLower(in.Name) + "-disk0"
	devices := []map[string]any{
		{"dtype": "DISK", "create_zvol": true, "zvol_name": zvol, "zvol_volsize": int64(in.DiskGiB) * gib, "type": p.DiskBus},
	}
	if in.ISO != "" {
		devices = append(devices, map[string]any{"dtype": "CDROM", "path": in.ISO})
	}
	nic := map[string]any{"dtype": "NIC", "type": p.NICType}
	if in.Network != "" {
		nic["nic_attach"] = in.Network
	}
	devices = append(devices, nic)
	switch in.Display {
	case "web":
		d := map[string]any{"dtype": "DISPLAY", "type": "SPICE", "web": true, "bind": "127.0.0.1", "resolution": p.Resolution}
		if in.Password != "" {
			d["password"] = in.Password
		}
		devices = append(devices, d)
	case "vnc":
		devices = append(devices, map[string]any{"dtype": "DISPLAY", "type": "VNC", "web": false, "bind": "0.0.0.0",
			"resolution": p.Resolution, "password": in.Password})
	}
	return Plan{VM: vm, Devices: devices, ZvolName: zvol}, nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func mibText(m int64) string {
	if m >= 1024 {
		g := float64(m) / 1024
		if g == float64(int64(g)) {
			return fmt.Sprintf("%d GB", int64(g))
		}
		return fmt.Sprintf("%.1f GB", g)
	}
	return fmt.Sprintf("%d MB", m)
}

func bytesText(b int64) string {
	units := []string{"bytes", "KB", "MB", "GB", "TB", "PB"}
	f := float64(b)
	i := 0
	for f >= 1000 && i < len(units)-1 {
		f /= 1000
		i++
	}
	if f >= 10 || i == 0 {
		return fmt.Sprintf("%d %s", int64(f+0.5), units[i])
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
}

// ---- passthrough choices ----

// PassChoice is one host device that can be handed to a VM.
type PassChoice struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"` // usb, gpu, pci
	Available bool   `json:"available"`
	Problem   string `json:"problem,omitempty"`
	Warning   string `json:"warning,omitempty"`
	Group     int    `json:"group,omitempty"`
}

type tnPCI struct {
	Capability struct {
		Class   *string `json:"class"`
		Product *string `json:"product"`
		Vendor  *string `json:"vendor"`
	} `json:"capability"`
	ControllerType *string `json:"controller_type"`
	IOMMUGroup     *struct {
		Number int `json:"number"`
	} `json:"iommu_group"`
	Available   bool    `json:"available"`
	Error       *string `json:"error"`
	Description string  `json:"description"`
	Critical    bool    `json:"critical"`
}

type tnUSB struct {
	Capability struct {
		Product  *string `json:"product"`
		Vendor   *string `json:"vendor"`
		VendorID *string `json:"vendor_id"`
		ProdID   *string `json:"product_id"`
	} `json:"capability"`
	Available   bool    `json:"available"`
	Error       *string `json:"error"`
	Description string  `json:"description"`
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// isGPU tells display controllers (PCI class 0x03xxxx) apart.
func isGPU(p tnPCI) bool {
	c := strings.ToLower(deref(p.Capability.Class))
	ct := strings.ToLower(deref(p.ControllerType))
	return strings.HasPrefix(c, "0x03") || strings.Contains(ct, "vga") || strings.Contains(ct, "display") || strings.Contains(ct, "3d controller")
}

// PCIChoices sorts PCI devices into graphics cards and other devices, with plain warnings.
func PCIChoices(all map[string]tnPCI, iommu bool) []PassChoice {
	out := []PassChoice{}
	for id, p := range all {
		name := strings.TrimSpace(strings.Join([]string{deref(p.Capability.Vendor), deref(p.Capability.Product)}, " "))
		if name == "" {
			name = p.Description
		}
		if name == "" {
			name = id
		}
		c := PassChoice{ID: id, Name: name, Kind: "pci", Available: p.Available && iommu}
		if p.IOMMUGroup != nil {
			c.Group = p.IOMMUGroup.Number
		}
		if isGPU(p) {
			c.Kind = "gpu"
			c.Warning = "The NAS and its apps can no longer use this graphics card while the virtual machine has it. Connect a monitor to the card to see the virtual machine's screen."
		} else {
			c.Warning = "The NAS can no longer use this device while the virtual machine has it."
		}
		switch {
		case !iommu:
			c.Problem = "Your NAS has device pass-through (IOMMU, also called VT-d or AMD-Vi) turned off. Turn it on in the computer's BIOS settings first."
		case p.Critical:
			c.Available = false
			c.Problem = "The NAS itself needs this device (for example for its own disks), so it cannot be given away."
		case p.Error != nil && *p.Error != "":
			c.Available = false
			c.Problem = *p.Error
		case !p.Available:
			c.Problem = "This device is in use and cannot be given to a virtual machine right now."
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind == "gpu"
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// USBChoices lists USB devices with plain names.
func USBChoices(all map[string]tnUSB) []PassChoice {
	out := []PassChoice{}
	for id, u := range all {
		name := strings.TrimSpace(deref(u.Capability.Vendor) + " " + deref(u.Capability.Product))
		if name == "" {
			name = u.Description
		}
		if name == "" {
			name = id
		}
		c := PassChoice{ID: id, Name: name, Kind: "usb", Available: u.Available,
			Warning: "The NAS stops seeing this USB device while the virtual machine has it."}
		if u.Error != nil && *u.Error != "" {
			c.Available, c.Problem = false, *u.Error
		} else if !u.Available {
			c.Problem = "This USB device is in use and cannot be given to a virtual machine right now."
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// NetworkChoices turns vm.device.nic_attach_choices into bridges and plain
// interfaces. TrueNAS 27 answers {"BRIDGE": [...], "MACVLAN": [...]}; 25.10
// answers {"name": "name", ...}.
func NetworkChoices(raw map[string]any) (bridges, ifaces []string) {
	b, hasB := raw["BRIDGE"].([]any)
	m, hasM := raw["MACVLAN"].([]any)
	if hasB || hasM {
		for _, x := range b {
			if s, ok := x.(string); ok {
				bridges = append(bridges, s)
			}
		}
		for _, x := range m {
			if s, ok := x.(string); ok {
				ifaces = append(ifaces, s)
			}
		}
	} else {
		for k := range raw {
			if strings.HasPrefix(k, "br") {
				bridges = append(bridges, k)
			} else {
				ifaces = append(ifaces, k)
			}
		}
	}
	sort.Strings(bridges)
	sort.Strings(ifaces)
	return bridges, ifaces
}
