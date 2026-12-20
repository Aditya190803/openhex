package vms

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/Aditya190803/openhex/internal/web"
)

// Making a virtual disk bigger. A virtual disk is a zvol; pool.dataset.update
// with a larger volsize grows it (TrueNAS refuses to shrink one, and warns
// when a zvol would take more than 80% of the space left,
// plugins/pool_/dataset.py). OpenHex grows a disk only while the virtual
// machine is off, so the system inside sees the new size when it starts.
// The system inside still has to extend its own partition into the space.

// zvolInfo reads the size of each virtual disk and the biggest size it can
// grow to: TrueNAS's own limit of 80% of the space the zvol could use
// (what is free plus what it uses now), in whole GiB.
func zvolInfo(c *web.Ctx, devices []tnDevice) (sizes, limits map[string]int64) {
	names := []any{}
	for _, d := range devices {
		if z := ZvolFromPath(str(d.Attributes["path"])); z != "" && d.dtype() == "DISK" {
			names = append(names, z)
		}
	}
	sizes, limits = map[string]int64{}, map[string]int64{}
	if len(names) == 0 {
		return sizes, limits
	}
	type parsed struct {
		Parsed any `json:"parsed"`
	}
	var rows []struct {
		ID        string  `json:"id"`
		Volsize   *parsed `json:"volsize"`
		Used      *parsed `json:"used"`
		Available *parsed `json:"available"`
	}
	if c.Call("pool.dataset.query", &rows, [][]any{{"id", "in", names}}) != nil {
		return sizes, limits
	}
	val := func(p *parsed) int64 {
		if p == nil {
			return 0
		}
		switch v := p.Parsed.(type) {
		case float64:
			return int64(v)
		case string:
			n, _ := strconv.ParseInt(v, 10, 64)
			return n
		}
		return 0
	}
	for _, r := range rows {
		if r.Volsize == nil {
			continue
		}
		sizes[r.ID] = val(r.Volsize)
		if r.Available != nil {
			limits[r.ID] = (val(r.Available) + val(r.Used)) * 8 / 10 / gib * gib
		}
	}
	return sizes, limits
}

type growIn struct {
	SizeGiB int64 `json:"size_gib"`
}

func growDisk(c *web.Ctx) (any, error) {
	id, err := pathID(c, "id")
	if err != nil {
		return nil, err
	}
	devID, err := strconv.Atoi(c.Path("dev"))
	if err != nil || devID <= 0 {
		return nil, fail("That device id is not valid.")
	}
	var in growIn
	if err := c.Decode(&in); err != nil {
		return nil, err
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
	zvol := ZvolFromPath(str(dev.Attributes["path"]))
	if dev.dtype() != "DISK" || zvol == "" {
		return nil, fail("Only virtual disks stored in a pool can be made bigger here.")
	}
	if st := strings.ToUpper(vm.Status.State); st != "STOPPED" && st != "SHUTOFF" && st != "" {
		return nil, web.Fail(http.StatusConflict, fmt.Sprintf("Turn %s off first. A disk can only be made bigger while the virtual machine is off.", vm.Name))
	}
	sizes, limits := zvolInfo(c, []tnDevice{*dev})
	cur, ok := sizes[zvol]
	if !ok || cur <= 0 {
		return nil, web.Fail(http.StatusBadGateway, "TrueNAS did not say how big this disk is. Try again.")
	}
	want := in.SizeGiB * gib
	switch {
	case in.SizeGiB <= 0 || in.SizeGiB > 1<<20:
		return nil, fail("Choose the new disk size in GB.")
	case want < cur:
		return nil, fail(fmt.Sprintf("A disk cannot be made smaller: that could destroy what is on it. It is %s now.", gibText(cur)))
	case want == cur:
		return nil, fail(fmt.Sprintf("The disk is already %s. Choose a bigger size.", gibText(cur)))
	case limits[zvol] > 0 && want > limits[zvol]:
		return nil, fail(fmt.Sprintf("There is not enough free space in the pool. This disk can grow to %s at most.", gibText(limits[zvol])))
	}
	var out any
	if err := c.Call("pool.dataset.update", &out, zvol, map[string]any{"volsize": want}); err != nil {
		return nil, err
	}
	return map[string]any{"zvol": zvol, "size": want, "was": cur}, nil
}

// gibText writes a size in whole GB as people expect for disks ("64 GB").
func gibText(b int64) string {
	g := float64(b) / float64(gib)
	if g == float64(int64(g)) {
		return fmt.Sprintf("%d GB", int64(g))
	}
	return fmt.Sprintf("%.1f GB", g)
}
