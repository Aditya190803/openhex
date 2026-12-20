// Package vms holds OpenHex's virtual machine API routes. Routes register in init()
// with web.Handle; see ARCHITECTURE.md.
//
// TrueNAS 25.10 and 27 run virtual machines with libvirt through the "vm.*"
// and "vm.device.*" API (25.04 used Incus through "virt.*" instead, which
// 25.10 removed). TrueNAS 27 also has Linux containers ("container.*"); they
// are listed with start and stop when the NAS offers them.
package vms

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

func init() {
	web.Handle("GET /api/vms", listVMs)
	web.Handle("POST /api/vms", createVM)
	web.Handle("GET /api/vms/options", createOptions)
	web.Handle("GET /api/vms/isos", listISOs)
	web.Handle("GET /api/vms/{id}", getVM)
	web.Handle("PUT /api/vms/{id}", updateVM)
	web.Handle("DELETE /api/vms/{id}", deleteVM)
	web.Handle("POST /api/vms/{id}/power", powerVM)
	web.Handle("GET /api/vms/{id}/display", displayURI)
	web.Handle("GET /api/vms/{id}/passthrough", passthrough)
	web.Handle("POST /api/vms/{id}/devices", addDevice)
	web.Handle("DELETE /api/vms/{id}/devices/{dev}", removeDevice)
	web.Handle("POST /api/vms/containers/{id}/power", powerContainer)
}

// ---- helpers ----

// methodMissing reports whether TrueNAS said the method does not exist
// (it was added or removed in another version).
func methodMissing(err error) bool {
	var te *truenas.Error
	if !errors.As(err, &te) {
		return false
	}
	msg := te.Message + " " + te.Error()
	return te.Code == -32601 || strings.Contains(msg, "Method does not exist") || strings.Contains(msg, "Method not found")
}

func fail(msg string) error { return web.Fail(http.StatusBadRequest, msg) }

func friendly(err error) string {
	var te *truenas.Error
	if errors.As(err, &te) {
		return web.Friendly(te.Error())
	}
	return web.Friendly(err.Error())
}

const oldAPIMessage = "This TrueNAS version runs virtual machines in a way OpenHex does not support. Update TrueNAS to 25.10 or newer to manage virtual machines here."

func pathID(c *web.Ctx, name string) (int, error) {
	id, err := strconv.Atoi(c.Path(name))
	if err != nil || id <= 0 {
		return 0, web.Fail(http.StatusBadRequest, "That virtual machine id is not valid.")
	}
	return id, nil
}

func loadVM(c *web.Ctx, id int) (tnVM, error) {
	var vms []tnVM
	if err := c.Call("vm.query", &vms, [][]any{{"id", "=", id}}); err != nil {
		if methodMissing(err) {
			return tnVM{}, fail(oldAPIMessage)
		}
		return tnVM{}, err
	}
	if len(vms) == 0 {
		return tnVM{}, web.Fail(http.StatusNotFound, "That virtual machine does not exist any more.")
	}
	return vms[0], nil
}

// Virtualization says whether the NAS's processor can run virtual machines.
type Virtualization struct {
	Supported bool   `json:"supported"`
	Message   string `json:"message,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

const noVirtMessage = "Your NAS's processor cannot run virtual machines right now. Turn on Intel VT-x (sometimes called Intel Virtualization Technology) or AMD-V (sometimes called SVM) in the computer's BIOS or UEFI settings, then restart the NAS. Some very old or low-power processors do not have it at all."

func virtualization(c *web.Ctx) Virtualization {
	var d struct {
		Supported bool    `json:"supported"`
		Error     *string `json:"error"`
	}
	err := c.Call("vm.virtualization_details", &d)
	if err != nil && methodMissing(err) {
		var ok bool
		if err2 := c.Call("vm.supports_virtualization", &ok); err2 == nil {
			d.Supported, err = ok, nil
		}
	}
	if err != nil {
		// Not knowing is not the same as not supported: let TrueNAS say no at start.
		return Virtualization{Supported: true}
	}
	if d.Supported {
		return Virtualization{Supported: true}
	}
	return Virtualization{Supported: false, Message: noVirtMessage, Detail: deref(d.Error)}
}

type hostInfo struct {
	Cores       int   `json:"cores"`
	MemoryMiB   int64 `json:"memory_mib"`
	AvailMiB    int64 `json:"available_mib"`
	MaxCPUs     int   `json:"max_cpus"`
	AvailKnown  bool  `json:"available_known"`
	MemoryKnown bool  `json:"memory_known"`
}

func host(c *web.Ctx) hostInfo {
	h := hostInfo{Cores: 4, MaxCPUs: 4}
	var si struct {
		Cores   int   `json:"cores"`
		Physmem int64 `json:"physmem"`
	}
	if c.Call("system.info", &si) == nil {
		if si.Cores > 0 {
			h.Cores, h.MaxCPUs = si.Cores, si.Cores
		}
		if si.Physmem > 0 {
			h.MemoryMiB, h.MemoryKnown = si.Physmem>>20, true
		}
	}
	var maxV int
	if c.Call("vm.maximum_supported_vcpus", &maxV) == nil && maxV > 0 && maxV < h.MaxCPUs {
		h.MaxCPUs = maxV
	}
	var avail int64
	if c.Call("vm.get_available_memory", &avail, false) == nil {
		h.AvailMiB, h.AvailKnown = avail>>20, true
	}
	return h
}

// ---- list ----

// ContainerView is one Linux container (TrueNAS 27).
type ContainerView struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	State       string `json:"state"`
	StateText   string `json:"state_text"`
	Tone        string `json:"tone"`
	Running     bool   `json:"running"`
	MemoryMiB   *int64 `json:"memory_mib"`
	Autostart   bool   `json:"autostart"`
}

func listContainers(c *web.Ctx) *[]ContainerView {
	var rows []struct {
		ID          int    `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Memory      *int64 `json:"memory"`
		Autostart   bool   `json:"autostart"`
		Status      struct {
			State string `json:"state"`
		} `json:"status"`
	}
	if err := c.Call("container.query", &rows); err != nil {
		return nil
	}
	out := []ContainerView{}
	for _, r := range rows {
		text, tone := StateWords(r.Status.State)
		out = append(out, ContainerView{ID: r.ID, Name: r.Name, Description: r.Description, State: r.Status.State,
			StateText: text, Tone: tone, Running: r.Status.State == "RUNNING", MemoryMiB: r.Memory, Autostart: r.Autostart})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return &out
}

func listVMs(c *web.Ctx) (any, error) {
	var vms []tnVM
	if err := c.Call("vm.query", &vms); err != nil {
		if methodMissing(err) {
			return map[string]any{"supported_api": false, "message": oldAPIMessage, "vms": []VMView{},
				"virtualization": Virtualization{Supported: true}, "containers": listContainers(c)}, nil
		}
		return nil, err
	}
	views := []VMView{}
	for _, v := range vms {
		views = append(views, viewVM(v))
	}
	sort.Slice(views, func(i, j int) bool { return strings.ToLower(views[i].Name) < strings.ToLower(views[j].Name) })
	return map[string]any{"supported_api": true, "vms": views, "virtualization": virtualization(c),
		"host": host(c), "containers": listContainers(c)}, nil
}

// ---- create ----

type poolChoice struct {
	Name    string `json:"name"`
	Free    int64  `json:"free"`
	Healthy bool   `json:"healthy"`
	Kind    string `json:"kind"` // SSD, HDD or "" when mixed or unknown
}

func pools(c *web.Ctx) ([]poolChoice, error) {
	var rows []struct {
		Name    string `json:"name"`
		Free    int64  `json:"free"`
		Healthy bool   `json:"healthy"`
		Status  string `json:"status"`
	}
	if err := c.Call("pool.query", &rows); err != nil {
		return nil, err
	}
	kinds := map[string]string{}
	var disks []struct {
		Type string  `json:"type"`
		Pool *string `json:"pool"`
	}
	if c.Call("disk.query", &disks, []any{}, map[string]any{"extra": map[string]any{"pools": true}}) == nil {
		dk := []DiskKind{}
		for _, d := range disks {
			if d.Pool != nil {
				dk = append(dk, DiskKind{Type: d.Type, Pool: *d.Pool})
			}
		}
		kinds = PoolKinds(dk)
	}
	out := []poolChoice{}
	for _, r := range rows {
		out = append(out, poolChoice{Name: r.Name, Free: r.Free, Healthy: r.Healthy || r.Status == "ONLINE", Kind: kinds[r.Name]})
	}
	return out, nil
}

// memoryUse adds up what other virtual machines (on, or set to start with the
// NAS) and running apps are set to use. except is the VM being changed, or 0.
func memoryUse(c *web.Ctx, h hostInfo, except int) MemoryUse {
	var vms, apps int64
	nVMs, nApps, noLimit := 0, 0, 0
	var rows []tnVM
	if c.Call("vm.query", &rows) == nil {
		for _, v := range rows {
			st := strings.ToUpper(v.Status.State)
			if v.ID == except || !(v.Autostart || st == "RUNNING" || st == "SUSPENDED") {
				continue
			}
			vms += v.Memory
			nVMs++
		}
	}
	var running []struct {
		State  string         `json:"state"`
		Config map[string]any `json:"config"`
	}
	if c.Call("app.query", &running, []any{}, map[string]any{"extra": map[string]any{"retrieve_config": true}}) == nil {
		for _, a := range running {
			if st := strings.ToUpper(a.State); st != "RUNNING" && st != "DEPLOYING" {
				continue
			}
			nApps++
			if m := appMemoryLimit(a.Config); m > 0 {
				apps += m
			} else {
				noLimit++
			}
		}
	}
	var total int64
	if h.MemoryKnown {
		total = h.MemoryMiB
	}
	u := ShareMemory(total, vms, apps)
	u.VMs, u.Apps, u.AppsNoLimit = nVMs, nApps, noLimit
	return u
}

// appMemoryLimit reads resources.limits.memory (MB) from an app's settings.
func appMemoryLimit(cfg map[string]any) int64 {
	res, _ := cfg["resources"].(map[string]any)
	lim, _ := res["limits"].(map[string]any)
	return num(lim["memory"])
}

func networks(c *web.Ctx) (bridges, ifaces []string) {
	var raw map[string]any
	if c.Call("vm.device.nic_attach_choices", &raw) != nil {
		return []string{}, []string{}
	}
	b, i := NetworkChoices(raw)
	if b == nil {
		b = []string{}
	}
	if i == nil {
		i = []string{}
	}
	return b, i
}

func vmNames(c *web.Ctx) map[string]bool {
	var rows []struct {
		Name string `json:"name"`
	}
	out := map[string]bool{}
	if c.Call("vm.query", &rows) == nil {
		for _, r := range rows {
			out[strings.ToLower(r.Name)] = true
		}
	}
	return out
}

func createOptions(c *web.Ctx) (any, error) {
	if err := c.Call("vm.query", nil, [][]any{{"id", "=", -1}}); err != nil && methodMissing(err) {
		return nil, fail(oldAPIMessage)
	}
	ps, err := pools(c)
	if err != nil {
		return nil, err
	}
	bridges, ifaces := networks(c)
	h := host(c)
	names := []string{}
	for n := range vmNames(c) {
		names = append(names, n)
	}
	return map[string]any{
		"presets": Presets(), "pools": ps, "bridges": bridges, "interfaces": ifaces,
		"host": h, "memory_use": memoryUse(c, h, 0), "virtualization": virtualization(c), "taken_names": names,
	}, nil
}

func createVM(c *web.Ctx) (any, error) {
	var in CreateIn
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	ps, err := pools(c)
	if err != nil {
		return nil, err
	}
	h := host(c)
	bridges, ifaces := networks(c)
	names := vmNames(c)
	lim := Limits{MaxCPUs: h.MaxCPUs, PoolFree: map[string]int64{}, Networks: append(bridges, ifaces...), TPMWorks: true,
		HasVMName: func(n string) bool { return names[strings.ToLower(n)] }}
	if h.MemoryKnown {
		lim.HostMiB = h.MemoryMiB
	}
	for _, p := range ps {
		lim.PoolFree[p.Name] = p.Free
	}
	plan, err := BuildPlan(in, lim)
	if err != nil {
		return nil, fail(err.Error())
	}
	if v := virtualization(c); !v.Supported {
		return nil, fail(v.Message)
	}

	var vm tnVM
	notes := []string{}
	if err := c.Call("vm.create", &vm, plan.VM); err != nil {
		if plan.VM["enable_secure_boot"] != true || methodMissing(err) {
			return nil, err
		}
		// Some systems lack the Secure Boot firmware; Windows 10 still installs without it.
		delete(plan.VM, "enable_secure_boot")
		if err2 := c.Call("vm.create", &vm, plan.VM); err2 != nil {
			return nil, err
		}
		notes = append(notes, "Secure Boot could not be turned on, so Windows 11 setup may refuse to install. Windows 10 and Linux work fine.")
	}
	rollback := func(step string, err error) error {
		_ = c.Call("vm.delete", nil, vm.ID, map[string]any{"zvols": true, "force": true})
		return fail(fmt.Sprintf("The virtual machine could not be set up (%s): %s Nothing was kept.", step, friendly(err)))
	}
	zvol := plan.ZvolName
	for _, attrs := range plan.Devices {
		dtype, _ := attrs["dtype"].(string)
		for try := 1; ; try++ {
			err := c.Call("vm.device.create", nil, map[string]any{"vm": vm.ID, "attributes": attrs})
			if err == nil {
				break
			}
			if dtype == "DISK" && try < 6 && strings.Contains(strings.ToLower(friendly(err)), "already exists") {
				zvol = strings.TrimSuffix(plan.ZvolName, "-disk0") + fmt.Sprintf("-disk%d", try)
				attrs["zvol_name"] = zvol
				continue
			}
			return nil, rollback(deviceStep(dtype), err)
		}
	}
	return map[string]any{"id": vm.ID, "name": vm.Name, "disk": zvol, "notes": notes}, nil
}

func deviceStep(dtype string) string {
	switch dtype {
	case "DISK":
		return "making its disk"
	case "CDROM":
		return "attaching the installer"
	case "NIC":
		return "connecting it to the network"
	case "DISPLAY":
		return "adding its screen"
	}
	return "adding a device"
}

// ---- ISO picker ----

type isoFolder struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type isoFile struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Size int64  `json:"size"`
}

type dirEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

func isInstaller(name string) bool {
	n := strings.ToLower(name)
	return strings.HasSuffix(n, ".iso") || strings.HasSuffix(n, ".img")
}

func listISOs(c *web.Ctx) (any, error) {
	p := strings.TrimSpace(c.R.URL.Query().Get("path"))
	out := map[string]any{"available": true, "path": p, "parent": "", "folders": []isoFolder{}, "files": []isoFile{}}
	if p == "" {
		// Start at the shared folders.
		var ds []struct {
			ID         string `json:"id"`
			Type       string `json:"type"`
			Mountpoint string `json:"mountpoint"`
		}
		if err := c.Call("pool.dataset.query", &ds, [][]any{}, map[string]any{"extra": map[string]any{"properties": []string{"mountpoint"}, "flat": true}}); err != nil {
			return nil, err
		}
		folders := []isoFolder{}
		for _, d := range ds {
			if d.Type != "" && d.Type != "FILESYSTEM" {
				continue
			}
			if strings.Contains(d.ID, "/ix-") || strings.Contains(d.ID, "/.") || strings.HasSuffix(d.ID, "/ix-apps") {
				continue
			}
			mp := d.Mountpoint
			if mp == "" {
				mp = "/mnt/" + d.ID
			}
			folders = append(folders, isoFolder{Name: d.ID, Path: mp})
		}
		sort.Slice(folders, func(i, j int) bool { return folders[i].Name < folders[j].Name })
		out["folders"] = folders
		// Look for installers at the top of each shared folder so the common case is one click.
		files := []isoFile{}
		for i, f := range folders {
			if i >= 25 {
				break
			}
			var entries []dirEntry
			if err := c.Call("filesystem.listdir", &entries, f.Path); err != nil {
				if methodMissing(err) {
					out["available"] = false
					break
				}
				continue
			}
			for _, e := range entries {
				if e.Type == "FILE" && isInstaller(e.Name) {
					files = append(files, isoFile{Name: e.Name, Path: e.Path, Size: e.Size})
				}
			}
		}
		out["files"] = files
		return out, nil
	}
	if !strings.HasPrefix(p, "/mnt/") || path.Clean(p) != p || strings.Contains(p, "..") {
		return nil, fail("Pick a folder inside a shared folder.")
	}
	var entries []dirEntry
	if err := c.Call("filesystem.listdir", &entries, p, [][]any{}, map[string]any{"order_by": []string{"name"}, "limit": 2000}); err != nil {
		if methodMissing(err) {
			out["available"] = false
			return out, nil
		}
		return nil, err
	}
	folders, files := []isoFolder{}, []isoFile{}
	for _, e := range entries {
		if strings.HasPrefix(e.Name, ".") {
			continue
		}
		switch {
		case e.Type == "DIRECTORY":
			folders = append(folders, isoFolder{Name: e.Name, Path: e.Path})
		case e.Type == "FILE" && isInstaller(e.Name):
			files = append(files, isoFile{Name: e.Name, Path: e.Path, Size: e.Size})
		}
	}
	sort.Slice(folders, func(i, j int) bool { return strings.ToLower(folders[i].Name) < strings.ToLower(folders[j].Name) })
	sort.Slice(files, func(i, j int) bool { return strings.ToLower(files[i].Name) < strings.ToLower(files[j].Name) })
	out["folders"], out["files"] = folders, files
	if parent := path.Dir(p); strings.Count(parent, "/") >= 2 {
		out["parent"] = parent
	}
	return out, nil
}

// ---- detail ----

func zvolSizes(c *web.Ctx, devices []tnDevice) map[string]int64 {
	names := []any{}
	for _, d := range devices {
		if z := ZvolFromPath(str(d.Attributes["path"])); z != "" && d.dtype() == "DISK" {
			names = append(names, z)
		}
	}
	out := map[string]int64{}
	if len(names) == 0 {
		return out
	}
	var rows []struct {
		ID      string `json:"id"`
		Volsize *struct {
			Parsed int64 `json:"parsed"`
		} `json:"volsize"`
	}
	if c.Call("pool.dataset.query", &rows, [][]any{{"id", "in", names}}) == nil {
		for _, r := range rows {
			if r.Volsize != nil {
				out[r.ID] = r.Volsize.Parsed
			}
		}
	}
	return out
}

func getVM(c *web.Ctx) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	vm, err := loadVM(c, id)
	if err != nil {
		return nil, err
	}
	sizes := zvolSizes(c, vm.Devices)
	devs := []DeviceView{}
	sort.SliceStable(vm.Devices, func(i, j int) bool { return vm.Devices[i].Order < vm.Devices[j].Order })
	for _, d := range vm.Devices {
		devs = append(devs, describeDevice(d, sizes))
	}
	h := host(c)
	return map[string]any{"vm": viewVM(vm), "devices": devs, "host": h, "memory_use": memoryUse(c, h, id), "virtualization": virtualization(c)}, nil
}

type updateIn struct {
	Cores       *int    `json:"cores"`
	MemoryMiB   *int64  `json:"memory_mib"`
	Autostart   *bool   `json:"autostart"`
	Description *string `json:"description"`
}

func updateVM(c *web.Ctx) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	var in updateIn
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	vm, err := loadVM(c, id)
	if err != nil {
		return nil, err
	}
	h := host(c)
	upd := map[string]any{}
	if in.Cores != nil {
		if *in.Cores < 1 || *in.Cores > h.MaxCPUs {
			return nil, fail(fmt.Sprintf("Pick between 1 and %d processor cores.", h.MaxCPUs))
		}
		upd["vcpus"], upd["cores"], upd["threads"] = 1, *in.Cores, 1
	}
	if in.MemoryMiB != nil {
		m := *in.MemoryMiB
		if m < 256 {
			return nil, fail("Give it at least 256 MB of memory.")
		}
		if h.MemoryKnown && m > h.MemoryMiB-1024 {
			return nil, fail(fmt.Sprintf("The NAS has %s of memory in total and needs some for itself. Give the virtual machine at most %s.",
				mibText(h.MemoryMiB), mibText(h.MemoryMiB-1024)))
		}
		upd["memory"] = m
		if vm.MinMemory != nil && *vm.MinMemory > m {
			// Memory ballooning cannot promise more than the new total.
			upd["min_memory"] = nil
		}
	}
	if in.Autostart != nil {
		upd["autostart"] = *in.Autostart
	}
	if in.Description != nil {
		d := strings.TrimSpace(*in.Description)
		if len(d) > 250 {
			return nil, fail("Keep the description to 250 characters or fewer.")
		}
		upd["description"] = d
	}
	if len(upd) == 0 {
		return nil, fail("Nothing to change.")
	}
	var out tnVM
	if err := c.Call("vm.update", &out, id, upd); err != nil {
		return nil, err
	}
	return map[string]any{"vm": viewVM(out)}, nil
}

type deleteIn struct {
	Confirm     string `json:"confirm"`
	DeleteDisks bool   `json:"delete_disks"`
}

func deleteVM(c *web.Ctx) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	var in deleteIn
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	vm, err := loadVM(c, id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Confirm) != vm.Name {
		return nil, fail("Type the virtual machine's name exactly to delete it.")
	}
	raw, err := c.TN.CallRaw(c.Context, "vm.delete", id, map[string]any{"zvols": in.DeleteDisks, "force": true})
	if err != nil {
		return nil, err
	}
	// Older versions may run the delete as a job; follow it if so.
	var job int64
	if json.Unmarshal(raw, &job) == nil && job > 0 {
		return web.Job{ID: job}, nil
	}
	return map[string]any{"ok": true}, nil
}

type powerIn struct {
	Action string `json:"action"`
}

func powerVM(c *web.Ctx) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	var in powerIn
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	vm, err := loadVM(c, id)
	if err != nil {
		return nil, err
	}
	state := strings.ToUpper(vm.Status.State)
	switch in.Action {
	case "start":
		if state == "RUNNING" {
			return nil, fail(vm.Name + " is already running.")
		}
		if v := virtualization(c); !v.Supported {
			return nil, fail(v.Message)
		}
		if err := c.Call("vm.start", nil, id, map[string]any{"overcommit": false}); err != nil {
			msg := friendly(err)
			if strings.Contains(strings.ToLower(msg), "memory") {
				return nil, fail(fmt.Sprintf("There is not enough free memory to start %s. Turn off another virtual machine or app, or give this one less memory. (%s)", vm.Name, msg))
			}
			return nil, fail(msg)
		}
		return map[string]any{"ok": true}, nil
	case "stop":
		if state != "RUNNING" && state != "SUSPENDED" {
			return nil, fail(vm.Name + " is already turned off.")
		}
		return c.StartJob("vm.stop", id, map[string]any{"force": false, "force_after_timeout": true})
	case "restart":
		if state != "RUNNING" {
			return nil, fail(vm.Name + " is not running.")
		}
		return c.StartJob("vm.restart", id)
	case "poweroff":
		if state != "RUNNING" && state != "SUSPENDED" {
			return nil, fail(vm.Name + " is already turned off.")
		}
		return nil, c.Call("vm.poweroff", nil, id)
	case "suspend":
		if state != "RUNNING" {
			return nil, fail(vm.Name + " is not running.")
		}
		return nil, c.Call("vm.suspend", nil, id)
	case "resume":
		if state != "SUSPENDED" {
			return nil, fail(vm.Name + " is not paused.")
		}
		return nil, c.Call("vm.resume", nil, id)
	}
	return nil, fail("Pick start, stop, restart, poweroff, suspend or resume.")
}

func displayURI(c *web.Ctx) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	vm, err := loadVM(c, id)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"uri": nil, "running": strings.EqualFold(vm.Status.State, "RUNNING"), "error": nil}
	var r struct {
		Error *string `json:"error"`
		URI   *string `json:"uri"`
	}
	// An empty host lets TrueNAS use the address OpenHex reached it at.
	if err := c.Call("vm.get_display_web_uri", &r, id, "", map[string]any{"protocol": "HTTPS"}); err != nil {
		if methodMissing(err) {
			out["error"] = "This TrueNAS version cannot show the screen in a browser."
			return out, nil
		}
		return nil, err
	}
	if r.URI != nil && *r.URI != "" {
		out["uri"] = *r.URI
	} else {
		msg := deref(r.Error)
		switch {
		case strings.Contains(msg, "not configured for this VM"), msg == "":
			msg = "This virtual machine has no screen. Add one below."
		case strings.Contains(msg, "Web display is not configured"):
			msg = "This virtual machine's screen is set up for a VNC app, not for the browser."
		}
		out["error"] = msg
	}
	return out, nil
}

// ---- devices ----

func passthrough(c *web.Ctx) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	if _, err := loadVM(c, id); err != nil {
		return nil, err
	}
	iommu := false
	_ = c.Call("vm.device.iommu_enabled", &iommu)
	pci := map[string]tnPCI{}
	_ = c.Call("vm.device.passthrough_device_choices", &pci)
	usb := map[string]tnUSB{}
	_ = c.Call("vm.device.usb_passthrough_choices", &usb)
	all := PCIChoices(pci, iommu)
	gpus, others := []PassChoice{}, []PassChoice{}
	for _, p := range all {
		if p.Kind == "gpu" {
			gpus = append(gpus, p)
		} else {
			others = append(others, p)
		}
	}
	bridges, ifaces := networks(c)
	ps, _ := pools(c)
	if ps == nil {
		ps = []poolChoice{}
	}
	return map[string]any{"iommu": iommu, "gpus": gpus, "pci": others, "usb": USBChoices(usb),
		"bridges": bridges, "interfaces": ifaces, "pools": ps}, nil
}

type deviceIn struct {
	Kind    string `json:"kind"` // cdrom, usb, pci, gpu, nic, display, disk
	ISO     string `json:"iso"`
	ID      string `json:"id"`
	Network string `json:"network"`
	Pool    string `json:"pool"`
	SizeGiB int    `json:"size_gib"`
}

func hasDevice(vm tnVM, dtype string) *tnDevice {
	for i := range vm.Devices {
		if vm.Devices[i].dtype() == dtype {
			return &vm.Devices[i]
		}
	}
	return nil
}

func addDevice(c *web.Ctx) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	var in deviceIn
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	vm, err := loadVM(c, id)
	if err != nil {
		return nil, err
	}
	var attrs map[string]any
	switch in.Kind {
	case "cdrom":
		if in.ISO == "" {
			return nil, fail("Pick the installer file (.iso).")
		}
		if msg := ValidateISO(in.ISO); msg != "" {
			return nil, fail(msg)
		}
		if cd := hasDevice(vm, "CDROM"); cd != nil {
			// Swap the disc in the existing drive.
			if err := c.Call("vm.device.update", nil, cd.ID, map[string]any{"attributes": map[string]any{"dtype": "CDROM", "path": in.ISO}}); err != nil {
				return nil, err
			}
			return map[string]any{"ok": true}, nil
		}
		attrs = map[string]any{"dtype": "CDROM", "path": in.ISO}
	case "usb":
		if in.ID == "" {
			return nil, fail("Pick the USB device.")
		}
		var usb map[string]tnUSB
		if err := c.Call("vm.device.usb_passthrough_choices", &usb); err != nil {
			return nil, err
		}
		u, ok := usb[in.ID]
		if !ok {
			return nil, fail("That USB device is not plugged in any more.")
		}
		if u.Error != nil && *u.Error != "" {
			return nil, fail(*u.Error)
		}
		attrs = map[string]any{"dtype": "USB", "device": in.ID, "controller_type": "nec-xhci"}
	case "pci", "gpu":
		if in.ID == "" {
			return nil, fail("Pick the device.")
		}
		iommu := false
		_ = c.Call("vm.device.iommu_enabled", &iommu)
		var pci map[string]tnPCI
		if err := c.Call("vm.device.passthrough_device_choices", &pci); err != nil {
			return nil, err
		}
		p, ok := pci[in.ID]
		if !ok {
			return nil, fail("That device was not found.")
		}
		for _, ch := range PCIChoices(map[string]tnPCI{in.ID: p}, iommu) {
			if !ch.Available {
				msg := ch.Problem
				if msg == "" {
					msg = "That device cannot be given to a virtual machine."
				}
				return nil, fail(msg)
			}
		}
		attrs = map[string]any{"dtype": "PCI", "pptdev": in.ID}
	case "nic":
		bridges, ifaces := networks(c)
		if in.Network != "" && !contains(append(bridges, ifaces...), in.Network) {
			return nil, fail(fmt.Sprintf("The network %q is not available on this NAS.", in.Network))
		}
		attrs = map[string]any{"dtype": "NIC", "type": "VIRTIO"}
		if in.Network != "" {
			attrs["nic_attach"] = in.Network
		}
	case "display":
		if hasDevice(vm, "DISPLAY") != nil {
			return nil, fail(vm.Name + " already has a screen.")
		}
		attrs = map[string]any{"dtype": "DISPLAY", "type": "SPICE", "web": true, "bind": "127.0.0.1", "resolution": "1280x1024"}
	case "disk":
		if in.SizeGiB < 1 || in.SizeGiB > 64*1024 {
			return nil, fail("Pick a disk size between 1 GB and 64 TB.")
		}
		ps, err := pools(c)
		if err != nil {
			return nil, err
		}
		var free int64 = -1
		for _, p := range ps {
			if p.Name == in.Pool {
				free = p.Free
			}
		}
		if free < 0 {
			return nil, fail(fmt.Sprintf("There is no pool called %q.", in.Pool))
		}
		if int64(in.SizeGiB)*gib > free {
			return nil, fail(fmt.Sprintf("Pool %s has only %s free.", in.Pool, bytesText(free)))
		}
		n := 0
		for _, d := range vm.Devices {
			if d.dtype() == "DISK" || d.dtype() == "RAW" {
				n++
			}
		}
		bus := "VIRTIO"
		if first := hasDevice(vm, "DISK"); first != nil && str(first.Attributes["type"]) == "AHCI" {
			bus = "AHCI"
		}
		base := in.Pool + "/" + strings.ToLower(vm.Name) + "-disk"
		for try := n; try < n+6; try++ {
			attrs = map[string]any{"dtype": "DISK", "create_zvol": true, "zvol_name": fmt.Sprintf("%s%d", base, try),
				"zvol_volsize": int64(in.SizeGiB) * gib, "type": bus}
			err := c.Call("vm.device.create", nil, map[string]any{"vm": vm.ID, "attributes": attrs})
			if err == nil {
				return map[string]any{"ok": true, "disk": attrs["zvol_name"]}, nil
			}
			if !strings.Contains(strings.ToLower(friendly(err)), "already exists") {
				return nil, err
			}
		}
		return nil, fail("Could not find a free name for the new disk.")
	default:
		return nil, fail("Pick what to add.")
	}
	if err := c.Call("vm.device.create", nil, map[string]any{"vm": vm.ID, "attributes": attrs}); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

type removeIn struct {
	DeleteData bool   `json:"delete_data"`
	Confirm    string `json:"confirm"`
}

func removeDevice(c *web.Ctx) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	devID, err := strconv.Atoi(c.Path("dev"))
	if err != nil || devID <= 0 {
		return nil, fail("That device id is not valid.")
	}
	var in removeIn
	if c.R.ContentLength > 0 {
		if err := c.Decode(&in); err != nil {
			return nil, err
		}
	}
	vm, err := loadVM(c, id)
	if err != nil {
		return nil, err
	}
	var dev *tnDevice
	for i := range vm.Devices {
		if vm.Devices[i].ID == devID {
			dev = &vm.Devices[i]
		}
	}
	if dev == nil {
		return nil, web.Fail(http.StatusNotFound, "That device is not part of this virtual machine.")
	}
	opts := map[string]any{"force": false, "zvol": false, "raw_file": false}
	if in.DeleteData {
		zvol := ZvolFromPath(str(dev.Attributes["path"]))
		if dev.dtype() != "DISK" || zvol == "" {
			return nil, fail("Only virtual disks can be erased here.")
		}
		if strings.TrimSpace(in.Confirm) != zvol {
			return nil, fail("Type the disk's name exactly to erase it.")
		}
		opts["zvol"] = true
	}
	if err := c.Call("vm.device.delete", nil, devID, opts); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// ---- containers (TrueNAS 27) ----

func powerContainer(c *web.Ctx) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	var in powerIn
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	switch in.Action {
	case "start":
		if err := c.Call("container.start", nil, id); err != nil {
			if methodMissing(err) {
				return nil, fail("This TrueNAS version has no Linux containers.")
			}
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	case "stop":
		j, err := c.StartJob("container.stop", id, map[string]any{"force": false, "force_after_timeout": true})
		if err != nil && methodMissing(err) {
			return nil, fail("This TrueNAS version has no Linux containers.")
		}
		return j, err
	}
	return nil, fail("Pick start or stop.")
}
