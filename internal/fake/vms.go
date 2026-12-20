package fake

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// Virtual machine methods of the stand-in TrueNAS, shaped like TrueNAS 25.10
// and 27 (libvirt "vm.*" and "vm.device.*"), plus TrueNAS 27's Linux
// containers ("container.*"), which answer "Method does not exist" while the
// fake reports a 25.x version.
//
// Test switches in s.Ext (set with s.Mu held):
//   "vms.novirt" = true   the processor has no virtualization
//   "vms.noiommu" = true  PCI pass-through is off
//   "vms.fail_device" = "NIC"  vm.device.create fails for that device type

type vmsVM struct {
	ID    int
	Conf  map[string]any
	State string
	PID   int
}

type vmsDevice struct {
	ID    int
	VM    int
	Order int
	Attrs map[string]any
}

type vmsContainer struct {
	ID          int
	Name        string
	Description string
	Memory      *int64
	Autostart   bool
	State       string
}

// vmsState is kept in s.Ext["vms.state"].
type vmsState struct {
	VMs        []*vmsVM
	Devices    []*vmsDevice
	Zvols      map[string]int64 // zvol name -> size in bytes
	Containers []*vmsContainer
}

func (s *Server) vms() *vmsState {
	if st, ok := s.Ext["vms.state"].(*vmsState); ok {
		return st
	}
	st := &vmsState{Zvols: map[string]int64{}}
	s.Ext["vms.state"] = st
	return st
}

func (st *vmsState) vm(id int) *vmsVM {
	for _, v := range st.VMs {
		if v.ID == id {
			return v
		}
	}
	return nil
}

func (st *vmsState) device(id int) *vmsDevice {
	for _, d := range st.Devices {
		if d.ID == id {
			return d
		}
	}
	return nil
}

func (st *vmsState) devicesOf(vm int) []*vmsDevice {
	out := []*vmsDevice{}
	for _, d := range st.Devices {
		if d.VM == vm {
			out = append(out, d)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Order < out[j].Order })
	return out
}

func vmsDefaults() map[string]any {
	return map[string]any{
		"name": "", "command_line_args": "", "cpu_mode": "CUSTOM", "cpu_model": nil, "description": "",
		"vcpus": 1, "cores": 1, "threads": 1, "cpuset": nil, "nodeset": nil,
		"enable_cpu_topology_extension": false, "pin_vcpus": false, "suspend_on_snapshot": true,
		"trusted_platform_module": false, "memory": 512, "min_memory": nil, "hyperv_enlightenments": false,
		"bootloader": "UEFI", "bootloader_ovmf": "OVMF_CODE_4M.fd", "autostart": true, "hide_from_msr": false,
		"ensure_display_device": true, "video_model": "VGA", "time": "LOCAL", "shutdown_timeout": 90,
		"arch_type": nil, "machine_type": nil, "uuid": nil, "enable_secure_boot": false,
	}
}

func vmsDeviceEntry(d *vmsDevice) map[string]any {
	attrs := map[string]any{}
	for k, v := range d.Attrs {
		attrs[k] = v
	}
	return map[string]any{"id": d.ID, "vm": d.VM, "order": d.Order, "attributes": attrs}
}

func (s *Server) vmsEntry(v *vmsVM) map[string]any {
	st := s.vms()
	out := map[string]any{}
	for k, val := range v.Conf {
		out[k] = val
	}
	devs := []any{}
	display := false
	for _, d := range st.devicesOf(v.ID) {
		devs = append(devs, vmsDeviceEntry(d))
		if d.Attrs["dtype"] == "DISPLAY" {
			display = true
		}
	}
	var pid any
	domain := "SHUTOFF"
	switch v.State {
	case "RUNNING":
		pid, domain = v.PID, "RUNNING"
	case "SUSPENDED":
		pid, domain = v.PID, "PAUSED"
	}
	out["id"] = v.ID
	out["devices"] = devs
	out["display_available"] = display
	out["status"] = map[string]any{"state": v.State, "pid": pid, "domain_state": domain}
	return out
}

func vmsInt(v any) int64 {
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

var vmsNameRE = regexp.MustCompile(`^[a-zA-Z_0-9]+$`)

// vmsAvailableMemory is what is left for VMs: 32 GiB less 6 GiB for the
// system and its cache, less every running VM.
func (s *Server) vmsAvailableMemory() int64 {
	avail := int64(26) << 30
	for _, v := range s.vms().VMs {
		if v.State == "RUNNING" || v.State == "SUSPENDED" {
			avail -= vmsInt(v.Conf["memory"]) << 20
		}
	}
	if avail < 0 {
		return 0
	}
	return avail
}

func (s *Server) vmsIs27() bool { return !strings.HasPrefix(s.Version, "TrueNAS-25") }

func vmsPCIChoices() map[string]any {
	dev := func(class, vendor, product, ctrl string, group int, critical bool, drivers []string) map[string]any {
		return map[string]any{
			"capability": map[string]any{"class": class, "domain": "0x0000", "bus": "0x01", "slot": "0x00", "function": "0x0",
				"product": product, "vendor": vendor},
			"controller_type": ctrl, "iommu_group": map[string]any{"number": group, "addresses": []any{}},
			"available": !critical, "drivers": drivers, "error": nil, "reset_mechanism_defined": true,
			"description": vendor + " " + product, "critical": critical, "device_path": nil,
		}
	}
	return map[string]any{
		"pci_0000_01_00_0": dev("0x030000", "NVIDIA Corporation", "TU117 [GeForce GTX 1650]", "VGA compatible controller", 14, false, []string{"nouveau"}),
		"pci_0000_01_00_1": dev("0x040300", "NVIDIA Corporation", "TU117 High Definition Audio Controller", "Audio device", 14, false, []string{"snd_hda_intel"}),
		"pci_0000_00_17_0": dev("0x010601", "Intel Corporation", "SATA Controller [AHCI mode]", "SATA controller", 5, true, []string{"ahci"}),
	}
}

func vmsUSBChoices() map[string]any {
	dev := func(vendor, vid, product, pid, bus, num string) map[string]any {
		return map[string]any{
			"capability": map[string]any{"product": product, "product_id": pid, "vendor": vendor, "vendor_id": vid, "bus": bus, "device": num},
			"available":  true, "error": nil, "description": vendor + " " + product,
		}
	}
	return map[string]any{
		"usb_1_3": dev("ITead", "0x1a86", "Sonoff Zigbee 3.0 USB Dongle Plus", "0x55d4", "1", "3"),
		"usb_1_5": dev("American Power Conversion", "0x051d", "Back-UPS ES 700", "0x0002", "1", "5"),
	}
}

func vmsCheckKeys(schema string, data map[string]any, allowed map[string]any) error {
	for k := range data {
		if _, ok := allowed[k]; !ok {
			return Errorf("%s.%s: Extra inputs are not permitted", schema, k)
		}
	}
	return nil
}

func (s *Server) vmsCreateDevice(st *vmsState, vmID int, order int, attrs map[string]any) (*vmsDevice, error) {
	vm := st.vm(vmID)
	if vm == nil {
		return nil, Errorf("vm_device_create.vm: VM %d does not exist", vmID)
	}
	dtype, _ := attrs["dtype"].(string)
	if f, _ := s.Ext["vms.fail_device"].(string); f != "" && f == dtype {
		return nil, Errorf("vm_device_create.attributes: [EFAULT] Failed to set up %s device", dtype)
	}
	str := func(k string) string { v, _ := attrs[k].(string); return v }
	switch dtype {
	case "DISK":
		if c, _ := attrs["create_zvol"].(bool); c {
			name := str("zvol_name")
			size := vmsInt(attrs["zvol_volsize"])
			if name == "" || size <= 0 {
				return nil, Errorf("vm_device_create.attributes.zvol_name: This field is required.")
			}
			if str("path") != "" {
				return nil, Errorf(`vm_device_create.attributes.path: The "path" attribute must not be specified when creating a zvol.`)
			}
			parent := name[:max(strings.LastIndex(name, "/"), 0)]
			pool := s.FindPool(strings.SplitN(name, "/", 2)[0])
			if parent == "" || pool == nil || (parent != pool.Name && s.FindDataset(parent) == nil) {
				return nil, Errorf("vm_device_create.attributes.zvol_name: Parent %q does not exist.", parent)
			}
			if _, dup := st.Zvols[name]; dup || s.FindDataset(name) != nil {
				return nil, Errorf("vm_device_create.attributes.zvol_name: %q already exists.", name)
			}
			if free := s.PoolSize(pool) - s.PoolUsed(pool); size > free {
				return nil, Errorf("vm_device_create.attributes.zvol_volsize: Not enough space in pool %s", pool.Name)
			}
			st.Zvols[name] = size
			pool.Used += size
			attrs["path"] = "/dev/zvol/" + strings.ReplaceAll(name, " ", "+")
			delete(attrs, "create_zvol")
			delete(attrs, "zvol_name")
			delete(attrs, "zvol_volsize")
		} else if !strings.HasPrefix(str("path"), "/dev/zvol/") {
			return nil, Errorf("vm_device_create.attributes.path: Disk path must start with /dev/zvol/")
		}
		if attrs["type"] == nil {
			attrs["type"] = "AHCI"
		}
		if t := str("type"); t != "AHCI" && t != "VIRTIO" {
			return nil, Errorf("vm_device_create.attributes.type: Input should be 'AHCI' or 'VIRTIO'")
		}
		for k, v := range map[string]any{"logical_sectorsize": nil, "physical_sectorsize": nil, "iotype": "THREADS", "serial": nil} {
			if _, ok := attrs[k]; !ok {
				attrs[k] = v
			}
		}
	case "CDROM":
		p := str("path")
		if !strings.HasPrefix(p, "/mnt/") || strings.ContainsAny(p, "{}") {
			return nil, Errorf("vm_device_create.attributes.path: Path must start with /mnt/")
		}
	case "RAW":
		if str("path") == "" {
			return nil, Errorf("vm_device_create.attributes.path: This field is required.")
		}
	case "NIC":
		if attrs["type"] == nil {
			attrs["type"] = "E1000"
		}
		if a := str("nic_attach"); a != "" && s.Sys().iface(a) == nil {
			return nil, Errorf("vm_device_create.attributes.nic_attach: Not a valid choice.")
		}
		if attrs["mac"] == nil {
			attrs["mac"] = fmt.Sprintf("00:a0:98:%02x:%02x:%02x", vmID%256, s.NextID("vm.mac")%256, 0x42)
		}
		if _, ok := attrs["trust_guest_rx_filters"]; !ok {
			attrs["trust_guest_rx_filters"] = false
		}
	case "DISPLAY":
		if attrs["type"] == nil {
			attrs["type"] = "SPICE"
		}
		for _, d := range st.devicesOf(vmID) {
			if d.Attrs["dtype"] == "DISPLAY" && d.Attrs["type"] == attrs["type"] {
				return nil, Errorf("vm_device_create.attributes.type: Only one %s Display device is supported", attrs["type"])
			}
		}
		if attrs["bind"] == nil {
			attrs["bind"] = "127.0.0.1"
		}
		if b := str("bind"); b != "127.0.0.1" && b != "0.0.0.0" && b != "192.168.1.50" {
			return nil, Errorf("vm_device_create.attributes.bind: Requested bind address is not valid")
		}
		if attrs["resolution"] == nil {
			attrs["resolution"] = "1024x768"
		}
		if attrs["web"] == nil {
			attrs["web"] = true
		}
		if _, ok := attrs["password"]; !ok {
			attrs["password"] = nil
		}
		n := s.NextID("vm.port")
		attrs["port"], attrs["web_port"], attrs["wait"] = 5900+2*n, 5901+2*n, false
	case "USB":
		dev := str("device")
		if dev != "" {
			if _, ok := vmsUSBChoices()[dev]; !ok {
				return nil, Errorf("vm_device_create.attributes.device: USB device %s not found", dev)
			}
		} else if attrs["usb"] == nil {
			return nil, Errorf("vm_device_create.attributes.device: Either device or usb must be set")
		}
		for _, d := range st.devicesOf(vmID) {
			if d.Attrs["dtype"] == "USB" && dev != "" && d.Attrs["device"] == dev {
				return nil, Errorf("vm_device_create.attributes.device: %s already has USB device %q configured", vm.Conf["name"], dev)
			}
		}
		if attrs["controller_type"] == nil {
			attrs["controller_type"] = "nec-xhci"
		}
	case "PCI":
		if b, _ := s.Ext["vms.noiommu"].(bool); b {
			return nil, Errorf("vm_device_create.attributes.pptdev: IOMMU support is required.")
		}
		info, ok := vmsPCIChoices()[str("pptdev")].(map[string]any)
		if !ok {
			return nil, Errorf("vm_device_create.attributes.pptdev: Not a valid choice. The PCI device is not available for passthru")
		}
		if crit, _ := info["critical"].(bool); crit {
			return nil, Errorf("vm_device_create.attributes.pptdev: %s is a critical device and cannot be passed through", str("pptdev"))
		}
	default:
		return nil, Errorf("vm_device_create.attributes.dtype: Input tag %q found using 'dtype' does not match any of the expected tags", dtype)
	}
	if order == 0 {
		switch dtype {
		case "CDROM":
			order = 1000
		case "DISK", "RAW":
			order = 1001
		default:
			order = 1002
		}
	}
	d := &vmsDevice{ID: s.NextID("vm.device"), VM: vmID, Order: order, Attrs: attrs}
	st.Devices = append(st.Devices, d)
	return d, nil
}

func (s *Server) vmsDropZvol(st *vmsState, path string) {
	if !strings.HasPrefix(path, "/dev/zvol/") {
		return
	}
	name := strings.ReplaceAll(strings.TrimPrefix(path, "/dev/zvol/"), "+", " ")
	size, ok := st.Zvols[name]
	if !ok {
		return
	}
	delete(st.Zvols, name)
	if p := s.FindPool(strings.SplitN(name, "/", 2)[0]); p != nil {
		p.Used -= size
	}
}

// zvolEntry renders a virtual disk the way pool.dataset.query does for a
// VOLUME. Call with Mu held.
func (s *Server) zvolEntry(name string, size int64) map[string]any {
	pool := strings.SplitN(name, "/", 2)[0]
	var avail int64
	if p := s.FindPool(pool); p != nil {
		avail = max(s.PoolSize(p)-s.PoolUsed(p), 0)
	}
	b := func(n int64) map[string]any {
		return map[string]any{"parsed": n, "rawvalue": fmt.Sprint(n), "value": humanBytes(n)}
	}
	return map[string]any{
		"id": name, "name": name, "pool": pool, "type": "VOLUME", "encrypted": false, "children": []any{},
		"volsize": b(size), "used": b(size), "available": b(avail), "refreservation": b(size),
		"volblocksize": map[string]any{"value": "16K", "parsed": "16K"}, "readonly": map[string]any{"parsed": false},
		"locked": false, "short_name": name[strings.LastIndex(name, "/")+1:],
	}
}

// zvolsAsked: virtual disks show up in pool.dataset.query only when the
// query names datasets by id, so pages that list folders are unchanged.
func zvolsAsked(filters []any) bool {
	for _, f := range filters {
		if l, ok := f.([]any); ok && len(l) == 3 && l[0] == "id" {
			return true
		}
	}
	return false
}

func init() {
	Seed(func(s *Server) {
		// pool.dataset.* live in pools.go; add the virtual disks (zvols).
		wrapMethod("vms.zvol.query", "pool.dataset.query", func(base Method) Method {
			return func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
				var filters []any
				var opts map[string]any
				_ = Arg(p, 0, &filters)
				_ = Arg(p, 1, &opts)
				if !zvolsAsked(filters) || len(s.vms().Zvols) == 0 {
					return base(s, sess, p)
				}
				rows := []map[string]any{}
				for _, d := range s.Datasets {
					rows = append(rows, s.DatasetEntry(d))
				}
				for name, size := range s.vms().Zvols {
					rows = append(rows, s.zvolEntry(name, size))
				}
				return Query(rows, filters, opts)
			}
		})
		wrapMethod("vms.zvol.update", "pool.dataset.update", func(base Method) Method {
			return func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
				var id string
				_ = Arg(p, 0, &id)
				cur, ok := s.vms().Zvols[id]
				if !ok {
					return base(s, sess, p)
				}
				var a struct {
					Volsize   *int64 `json:"volsize"`
					ForceSize bool   `json:"force_size"`
				}
				if err := Arg(p, 1, &a); err != nil {
					return nil, err
				}
				if a.Volsize != nil {
					v := *a.Volsize
					pool := s.FindPool(strings.SplitN(id, "/", 2)[0])
					switch {
					case v < cur:
						return nil, Errorf("[EINVAL] pool_dataset_update.volsize: You cannot shrink a zvol from GUI, this may lead to data loss.")
					case v%(16<<10) != 0:
						return nil, Errorf("[EINVAL] pool_dataset_update.volsize: Volume size should be a multiple of volume block size")
					case pool != nil && !a.ForceSize && float64(v) > float64(s.PoolSize(pool)-s.PoolUsed(pool)+cur)*0.8:
						return nil, Errorf("[EINVAL] pool_dataset_update.volsize: It is not recommended to use more than 80%% of your available space for VOLUME")
					}
					if pool != nil {
						pool.Used += v - cur
					}
					s.vms().Zvols[id] = v
					cur = v
				}
				return s.zvolEntry(id, cur), nil
			}
		})

		st := s.vms()
		conf := vmsDefaults()
		for k, v := range map[string]any{"name": "HomeAssistant", "description": "Home Assistant OS", "cores": 2, "memory": 4096,
			"autostart": false, "time": "UTC", "cpu_mode": "HOST-MODEL", "uuid": "6f1c8b8e-3a77-4f43-9e1a-2c3f0b0d8a11"} {
			conf[k] = v
		}
		vm := &vmsVM{ID: s.NextID("vm"), Conf: conf, State: "STOPPED"}
		st.VMs = append(st.VMs, vm)
		st.Zvols["tank/homeassistant-disk0"] = 32 << 30
		for _, a := range []map[string]any{
			{"dtype": "DISK", "path": "/dev/zvol/tank/homeassistant-disk0", "type": "VIRTIO"},
			{"dtype": "NIC", "type": "VIRTIO"},
			{"dtype": "DISPLAY", "type": "SPICE", "web": true, "bind": "127.0.0.1", "resolution": "1280x1024"},
		} {
			_, _ = s.vmsCreateDevice(st, vm.ID, 0, a)
		}
		mem := int64(1024)
		st.Containers = append(st.Containers, &vmsContainer{ID: s.NextID("container"), Name: "debian", Description: "Debian 13 container",
			Memory: &mem, Autostart: false, State: "STOPPED"})
	})

	getVM := func(s *Server, p []json.RawMessage) (*vmsVM, error) {
		var id int
		if err := Arg(p, 0, &id); err != nil {
			return nil, err
		}
		vm := s.vms().vm(id)
		if vm == nil {
			return nil, Errorf("VM %d does not exist", id)
		}
		return vm, nil
	}

	Register("vm.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		rows := []map[string]any{}
		for _, v := range s.vms().VMs {
			rows = append(rows, s.vmsEntry(v))
		}
		return Query(rows, filters, opts)
	})

	Register("vm.create", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var data map[string]any
		if err := Arg(p, 0, &data); err != nil {
			return nil, err
		}
		conf := vmsDefaults()
		if err := vmsCheckKeys("vm_create", data, conf); err != nil {
			return nil, err
		}
		for k, v := range data {
			conf[k] = v
		}
		if err := s.vmsValidate("vm_create", conf, 0); err != nil {
			return nil, err
		}
		if sb, _ := conf["enable_secure_boot"].(bool); sb {
			if conf["machine_type"] == nil {
				conf["machine_type"], conf["arch_type"] = "pc-q35-6.2", "x86_64"
			}
			if ovmf, _ := data["bootloader_ovmf"].(string); ovmf == "" {
				conf["bootloader_ovmf"] = "OVMF_CODE_4M.secboot.fd"
			}
		}
		if conf["uuid"] == nil {
			n := s.NextID("vm.uuid")
			conf["uuid"] = fmt.Sprintf("0b7e%04x-1d2c-4e5f-8a9b-%012x", n, n)
		}
		vm := &vmsVM{ID: s.NextID("vm"), Conf: conf, State: "STOPPED"}
		s.vms().VMs = append(s.vms().VMs, vm)
		return s.vmsEntry(vm), nil
	})

	Register("vm.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		vm, err := getVM(s, p)
		if err != nil {
			return nil, err
		}
		var data map[string]any
		if err := Arg(p, 1, &data); err != nil {
			return nil, err
		}
		allowed := vmsDefaults()
		delete(allowed, "uuid")
		delete(allowed, "bootloader_ovmf")
		delete(allowed, "enable_secure_boot")
		if err := vmsCheckKeys("vm_update", data, allowed); err != nil {
			return nil, err
		}
		conf := map[string]any{}
		for k, v := range vm.Conf {
			conf[k] = v
		}
		for k, v := range data {
			conf[k] = v
		}
		if err := s.vmsValidate("vm_update", conf, vm.ID); err != nil {
			return nil, err
		}
		vm.Conf = conf
		return s.vmsEntry(vm), nil
	})

	Register("vm.delete", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		vm, err := getVM(s, p)
		if err != nil {
			return nil, err
		}
		var o struct {
			Zvols bool `json:"zvols"`
			Force bool `json:"force"`
		}
		_ = Arg(p, 1, &o)
		if (vm.State == "RUNNING" || vm.State == "SUSPENDED") && !o.Force {
			return nil, Errorf("%q is %s; stop the VM first or pass force to delete it.", vm.Conf["name"], strings.ToLower(vm.State))
		}
		st := s.vms()
		keep := st.Devices[:0]
		for _, d := range st.Devices {
			if d.VM != vm.ID {
				keep = append(keep, d)
				continue
			}
			if o.Zvols && d.Attrs["dtype"] == "DISK" {
				path, _ := d.Attrs["path"].(string)
				s.vmsDropZvol(st, path)
			}
		}
		st.Devices = keep
		vms := st.VMs[:0]
		for _, v := range st.VMs {
			if v.ID != vm.ID {
				vms = append(vms, v)
			}
		}
		st.VMs = vms
		return true, nil
	})

	Register("vm.start", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		vm, err := getVM(s, p)
		if err != nil {
			return nil, err
		}
		var o struct {
			Overcommit bool `json:"overcommit"`
		}
		_ = Arg(p, 1, &o)
		if b, _ := s.Ext["vms.novirt"].(bool); b {
			return nil, Errorf("This system does not support virtualization.")
		}
		if vm.State == "RUNNING" || vm.State == "SUSPENDED" {
			return nil, Errorf("VM %q is already running", vm.Conf["name"])
		}
		need := vmsInt(vm.Conf["memory"]) << 20
		if !o.Overcommit && need > s.vmsAvailableMemory() {
			return nil, Errorf("[ENOMEM] Cannot guarantee memory for guest %s", vm.Conf["name"])
		}
		vm.State, vm.PID = "RUNNING", 4000+vm.ID
		return nil, nil
	})

	Register("vm.stop", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		vm, err := getVM(s, p)
		if err != nil {
			return nil, err
		}
		return s.StartJob("vm.stop", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			vm.State, vm.PID = "STOPPED", 0
			return nil, nil
		}), nil
	})

	Register("vm.restart", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		vm, err := getVM(s, p)
		if err != nil {
			return nil, err
		}
		return s.StartJob("vm.restart", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			vm.State, vm.PID = "RUNNING", 5000+vm.ID
			return nil, nil
		}), nil
	})

	Register("vm.poweroff", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		vm, err := getVM(s, p)
		if err != nil {
			return nil, err
		}
		vm.State, vm.PID = "STOPPED", 0
		return nil, nil
	})

	Register("vm.suspend", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		vm, err := getVM(s, p)
		if err != nil {
			return nil, err
		}
		if vm.State != "RUNNING" {
			return nil, Errorf("VM %q is not running", vm.Conf["name"])
		}
		vm.State = "SUSPENDED"
		return nil, nil
	})

	Register("vm.resume", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		vm, err := getVM(s, p)
		if err != nil {
			return nil, err
		}
		if vm.State != "SUSPENDED" {
			return nil, Errorf("VM %q is not suspended", vm.Conf["name"])
		}
		vm.State = "RUNNING"
		return nil, nil
	})

	Register("vm.status", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		vm, err := getVM(s, p)
		if err != nil {
			return nil, err
		}
		return s.vmsEntry(vm)["status"], nil
	})

	Register("vm.supports_virtualization", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		b, _ := s.Ext["vms.novirt"].(bool)
		return !b, nil
	})
	Register("vm.virtualization_details", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		if b, _ := s.Ext["vms.novirt"].(bool); b {
			return map[string]any{"supported": false, "error": "Your CPU does not support KVM extensions"}, nil
		}
		return map[string]any{"supported": true, "error": nil}, nil
	})
	Register("vm.maximum_supported_vcpus", func(*Server, *Session, []json.RawMessage) (any, error) { return 255, nil })
	Register("vm.flags", func(*Server, *Session, []json.RawMessage) (any, error) {
		return map[string]any{"intel_vmx": false, "unrestricted_guest": false, "amd_rvi": true, "amd_asids": true}, nil
	})
	Register("vm.get_available_memory", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		return s.vmsAvailableMemory(), nil
	})
	Register("vm.bootloader_options", func(*Server, *Session, []json.RawMessage) (any, error) {
		return map[string]any{"UEFI": "UEFI", "UEFI_CSM": "Legacy BIOS"}, nil
	})
	Register("vm.bootloader_ovmf_choices", func(*Server, *Session, []json.RawMessage) (any, error) {
		return map[string]any{"OVMF_CODE_4M.fd": "OVMF_CODE_4M.fd", "OVMF_CODE_4M.secboot.fd": "OVMF_CODE_4M.secboot.fd", "OVMF_CODE.fd": "OVMF_CODE.fd"}, nil
	})
	Register("vm.random_mac", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		return fmt.Sprintf("00:a0:98:%02x:%02x:%02x", s.NextID("vm.mac")%256, 0x11, 0x22), nil
	})
	Register("vm.get_display_web_uri", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		vm, err := getVM(s, p)
		if err != nil {
			return nil, err
		}
		var host string
		var o struct {
			Protocol string `json:"protocol"`
		}
		_ = Arg(p, 1, &host)
		_ = Arg(p, 2, &o)
		if host == "" {
			host = "truenas.local"
		}
		proto := strings.ToLower(o.Protocol)
		if proto == "" {
			proto = "http"
		}
		out := map[string]any{"error": nil, "uri": nil}
		found := false
		for _, d := range s.vms().devicesOf(vm.ID) {
			if d.Attrs["dtype"] != "DISPLAY" {
				continue
			}
			found = true
			if web, _ := d.Attrs["web"].(bool); web {
				path := fmt.Sprintf("vm/display/%d/", d.ID)
				out["uri"] = fmt.Sprintf("%s://%s/%sspice_auto.html?%s", proto, host, path,
					url.Values{"path": {path}, "autoconnect": {"1"}}.Encode())
				out["error"] = nil
				break
			}
			out["error"] = "Web display is not configured"
		}
		if !found {
			out["error"] = "Display device is not configured for this VM"
		}
		return out, nil
	})

	Register("vm.device.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		rows := []map[string]any{}
		for _, d := range s.vms().Devices {
			rows = append(rows, vmsDeviceEntry(d))
		}
		return Query(rows, filters, opts)
	})

	Register("vm.device.create", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var data struct {
			VM         int            `json:"vm"`
			Order      *int           `json:"order"`
			Attributes map[string]any `json:"attributes"`
		}
		if err := Arg(p, 0, &data); err != nil {
			return nil, err
		}
		if data.Attributes == nil {
			return nil, Errorf("vm_device_create.attributes: Field required")
		}
		order := 0
		if data.Order != nil {
			order = *data.Order
		}
		d, err := s.vmsCreateDevice(s.vms(), data.VM, order, data.Attributes)
		if err != nil {
			return nil, err
		}
		return vmsDeviceEntry(d), nil
	})

	Register("vm.device.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		var data struct {
			Order      *int           `json:"order"`
			Attributes map[string]any `json:"attributes"`
		}
		_ = Arg(p, 0, &id)
		if err := Arg(p, 1, &data); err != nil {
			return nil, err
		}
		d := s.vms().device(id)
		if d == nil {
			return nil, Errorf("VM device %d does not exist", id)
		}
		if t, ok := data.Attributes["dtype"]; ok && t != d.Attrs["dtype"] {
			return nil, Errorf("vm_device_update.attributes.dtype: Device type cannot be changed")
		}
		if d.Attrs["dtype"] == "CDROM" {
			if path, ok := data.Attributes["path"].(string); ok && (!strings.HasPrefix(path, "/mnt/") || strings.ContainsAny(path, "{}")) {
				return nil, Errorf("vm_device_update.attributes.path: Path must start with /mnt/")
			}
		}
		for k, v := range data.Attributes {
			d.Attrs[k] = v
		}
		if data.Order != nil {
			d.Order = *data.Order
		}
		return vmsDeviceEntry(d), nil
	})

	Register("vm.device.delete", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		var o struct {
			Zvol    bool `json:"zvol"`
			RawFile bool `json:"raw_file"`
			Force   bool `json:"force"`
		}
		_ = Arg(p, 0, &id)
		_ = Arg(p, 1, &o)
		st := s.vms()
		d := st.device(id)
		if d == nil {
			return nil, Errorf("VM device %d does not exist", id)
		}
		if o.Zvol {
			if d.Attrs["dtype"] != "DISK" {
				return nil, Errorf("The device is not a disk and has no zvol to delete")
			}
			path, _ := d.Attrs["path"].(string)
			s.vmsDropZvol(st, path)
		}
		keep := st.Devices[:0]
		for _, x := range st.Devices {
			if x.ID != id {
				keep = append(keep, x)
			}
		}
		st.Devices = keep
		return true, nil
	})

	// Like interface.choices: every port and bridge; names starting with
	// "br" are bridges.
	Register("vm.device.nic_attach_choices", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		bridges, ports := []string{}, []string{}
		for _, i := range s.Sys().Ifaces {
			if strings.HasPrefix(i.Name, "br") {
				bridges = append(bridges, i.Name)
			} else {
				ports = append(ports, i.Name)
			}
		}
		if s.vmsIs27() {
			return map[string]any{"BRIDGE": bridges, "MACVLAN": ports}, nil
		}
		out := map[string]any{}
		for _, n := range append(bridges, ports...) {
			out[n] = n
		}
		return out, nil
	})
	Register("vm.device.bind_choices", func(*Server, *Session, []json.RawMessage) (any, error) {
		return map[string]any{"0.0.0.0": "0.0.0.0", "127.0.0.1": "127.0.0.1", "192.168.1.50": "192.168.1.50"}, nil
	})
	Register("vm.device.iommu_enabled", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		b, _ := s.Ext["vms.noiommu"].(bool)
		return !b, nil
	})
	Register("vm.device.passthrough_device_choices", func(*Server, *Session, []json.RawMessage) (any, error) {
		return vmsPCIChoices(), nil
	})
	Register("vm.device.usb_passthrough_choices", func(*Server, *Session, []json.RawMessage) (any, error) {
		return vmsUSBChoices(), nil
	})
	Register("vm.device.usb_controller_choices", func(*Server, *Session, []json.RawMessage) (any, error) {
		out := map[string]any{}
		for _, c := range []string{"piix3-uhci", "piix4-uhci", "ehci", "ich9-ehci1", "vt82c686b-uhci", "pci-ohci", "nec-xhci", "qemu-xhci"} {
			out[c] = c
		}
		return out, nil
	})
	Register("vm.device.disk_choices", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		out := map[string]any{}
		for name := range s.vms().Zvols {
			out["/dev/zvol/"+strings.ReplaceAll(name, " ", "+")] = name
		}
		return out, nil
	})

	// TrueNAS 27's Linux containers.
	gate := func(method string, m Method) Method {
		return func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
			if !s.vmsIs27() {
				return nil, Errorf("Method does not exist: %s", method)
			}
			return m(s, sess, p)
		}
	}
	findCt := func(s *Server, p []json.RawMessage) (*vmsContainer, error) {
		var id int
		_ = Arg(p, 0, &id)
		for _, c := range s.vms().Containers {
			if c.ID == id {
				return c, nil
			}
		}
		return nil, Errorf("Container %d does not exist", id)
	}
	Register("container.query", gate("container.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		rows := []map[string]any{}
		for _, c := range s.vms().Containers {
			var pid any
			if c.State == "RUNNING" {
				pid = 7000 + c.ID
			}
			rows = append(rows, map[string]any{"id": c.ID, "uuid": fmt.Sprintf("c0ffee00-0000-4000-8000-%012d", c.ID),
				"name": c.Name, "description": c.Description, "devices": []any{}, "cpuset": nil, "memory": c.Memory,
				"autostart": c.Autostart, "time": "LOCAL", "shutdown_timeout": 90, "dataset": "tank/.truenas_containers/containers/" + c.Name,
				"init": "/sbin/init", "initdir": nil, "initenv": map[string]any{}, "inituser": nil, "initgroup": nil,
				"idmap": map[string]any{"type": "DEFAULT"}, "capabilities_policy": "DEFAULT", "capabilities_state": map[string]any{},
				"default_network": nil, "status": map[string]any{"state": c.State, "pid": pid, "domain_state": nil}})
		}
		return Query(rows, filters, opts)
	}))
	Register("container.start", gate("container.start", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		c, err := findCt(s, p)
		if err != nil {
			return nil, err
		}
		if c.State == "RUNNING" {
			return nil, Errorf("Container %q is already running", c.Name)
		}
		c.State = "RUNNING"
		return nil, nil
	}))
	Register("container.stop", gate("container.stop", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		c, err := findCt(s, p)
		if err != nil {
			return nil, err
		}
		return s.StartJob("container.stop", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			c.State = "STOPPED"
			return nil, nil
		}), nil
	}))
}

func (s *Server) vmsValidate(schema string, conf map[string]any, id int) error {
	name, _ := conf["name"].(string)
	if name == "" {
		return Errorf("%s.name: Field required", schema)
	}
	if !vmsNameRE.MatchString(name) {
		return Errorf("%s.name: Only alphanumeric characters are allowed.", schema)
	}
	for _, v := range s.vms().VMs {
		if v.ID != id && strings.EqualFold(fmt.Sprint(v.Conf["name"]), name) {
			return Errorf("%s.name: This name already exists.", schema)
		}
	}
	if vmsInt(conf["memory"]) < 20 {
		return Errorf("%s.memory: Input should be greater than or equal to 20", schema)
	}
	if mm := conf["min_memory"]; mm != nil && vmsInt(mm) > vmsInt(conf["memory"]) {
		return Errorf("%s.min_memory: Minimum memory should not be greater than defined/maximum memory", schema)
	}
	for _, k := range []string{"vcpus", "cores", "threads"} {
		if vmsInt(conf[k]) < 1 {
			return Errorf("%s.%s: Input should be greater than or equal to 1", schema, k)
		}
	}
	if n := vmsInt(conf["vcpus"]) * vmsInt(conf["cores"]) * vmsInt(conf["threads"]); n > 255 {
		return Errorf("%s.vcpus: Maximum 255 vcpus are supported.", schema)
	}
	if b, _ := conf["bootloader"].(string); b != "UEFI" && b != "UEFI_CSM" {
		return Errorf("%s.bootloader: Input should be 'UEFI_CSM' or 'UEFI'", schema)
	}
	if t, _ := conf["time"].(string); t != "LOCAL" && t != "UTC" {
		return Errorf("%s.time: Input should be 'LOCAL' or 'UTC'", schema)
	}
	if m, _ := conf["cpu_mode"].(string); m != "CUSTOM" && m != "HOST-MODEL" && m != "HOST-PASSTHROUGH" {
		return Errorf("%s.cpu_mode: Input should be 'CUSTOM', 'HOST-MODEL' or 'HOST-PASSTHROUGH'", schema)
	}
	return nil
}
