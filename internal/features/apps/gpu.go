package apps

// Graphics cards for apps: media servers and photo apps use one to convert
// video and recognise faces much faster. TrueNAS lists the cards apps may
// use (app.gpu_choices) and takes them in an app's resources.gpus setting
// (the definitions/gpu_configuration dict): use_all_gpus hands over every
// card that is not NVIDIA; NVIDIA cards are picked one by one in
// nvidia_gpu_selection ({pci_slot: {use_gpu, uuid}}) and need TrueNAS's
// NVIDIA driver, which docker.update {nvidia: true} turns on.

import (
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/Aditya190803/openhex/internal/web"
)

func init() {
	web.Handle("GET /api/apps/gpus", gpuRoute)
	web.Handle("POST /api/apps/gpus/nvidia", nvidiaRoute)
}

// GPUCard is one graphics card apps can use.
type GPUCard struct {
	Slot   string `json:"slot"`
	Name   string `json:"name"`
	NVIDIA bool   `json:"nvidia"`
	UUID   string `json:"-"`
}

// GPUState is what the NAS offers apps.
type GPUState struct {
	Cards []GPUCard `json:"cards"`
	// NVIDIA: the NAS has an NVIDIA card; DriverOn: its driver is on.
	// TrueNAS lists an NVIDIA card in Cards only while the driver is on.
	NVIDIA   bool `json:"nvidia"`
	DriverOn bool `json:"driver_on"`
	// Text names the cards: "Intel UHD Graphics 770 and NVIDIA GeForce RTX 3060".
	Text string `json:"text"`
}

// Usable reports whether turning the graphics card on for an app would
// hand it any card right now.
func (g GPUState) Usable() bool {
	for _, c := range g.Cards {
		if !c.NVIDIA || g.DriverOn {
			return true
		}
	}
	return false
}

var bracketRE = regexp.MustCompile(`\[([^\]]+)\]`)

// GPUName turns a device description into a short name people know:
// "Intel Corporation AlderLake-S GT1 [UHD Graphics 770]" -> "Intel UHD Graphics 770".
func GPUName(vendor, desc string) string {
	desc = strings.TrimSpace(desc)
	v := strings.TrimSpace(vendor)
	if len(v) > 1 && strings.ToUpper(v) == v {
		v = v[:1] + strings.ToLower(v[1:])
	}
	if strings.EqualFold(v, "nvidia") || strings.EqualFold(v, "amd") {
		v = strings.ToUpper(v)
	}
	if m := bracketRE.FindAllStringSubmatch(desc, -1); len(m) > 0 {
		inner := strings.TrimSpace(m[len(m)-1][1])
		if v != "" && !strings.Contains(strings.ToLower(inner), strings.ToLower(v)) {
			return v + " " + inner
		}
		return inner
	}
	if desc == "" {
		if v == "" {
			return "Graphics card"
		}
		return v + " graphics card"
	}
	if v != "" && !strings.Contains(strings.ToLower(desc), strings.ToLower(v)) {
		return v + " " + desc
	}
	return desc
}

type tnGPU struct {
	Vendor  *string        `json:"vendor"`
	Desc    *string        `json:"description"`
	Error   *string        `json:"error"`
	Slot    *string        `json:"pci_slot"`
	Special map[string]any `json:"vendor_specific_config"`
}

// gpuStateOf builds the state from app.gpu_choices and docker.config's nvidia.
func gpuStateOf(choices map[string]tnGPU, driverOn bool) GPUState {
	st := GPUState{Cards: []GPUCard{}, DriverOn: driverOn}
	for slot, g := range choices {
		if g.Error != nil && *g.Error != "" {
			continue
		}
		vendor := deref(g.Vendor)
		c := GPUCard{Slot: slot, Name: GPUName(vendor, deref(g.Desc)), NVIDIA: strings.EqualFold(vendor, "nvidia")}
		if g.Slot != nil && *g.Slot != "" {
			c.Slot = *g.Slot
		}
		if u, ok := g.Special["uuid"].(string); ok {
			c.UUID = u
		}
		if c.NVIDIA && c.UUID == "" {
			continue // TrueNAS cannot hand it to an app without its UUID
		}
		st.NVIDIA = st.NVIDIA || c.NVIDIA
		st.Cards = append(st.Cards, c)
	}
	sort.Slice(st.Cards, func(i, j int) bool { return st.Cards[i].Slot < st.Cards[j].Slot })
	names := []string{}
	for _, c := range st.Cards {
		names = append(names, c.Name)
	}
	st.Text = joinWords(names)
	return st
}

// loadGPUs asks TrueNAS which cards apps can use. A TrueNAS that cannot
// say gives an empty state.
func loadGPUs(c *web.Ctx) GPUState {
	var choices map[string]tnGPU
	if err := c.Call("app.gpu_choices", &choices); err != nil {
		return GPUState{Cards: []GPUCard{}}
	}
	var dc struct {
		NVIDIA bool `json:"nvidia"`
	}
	_ = c.Call("docker.config", &dc)
	st := gpuStateOf(choices, dc.NVIDIA)
	if !st.NVIDIA {
		var present bool
		if c.Call("docker.nvidia_present", &present) == nil && present {
			st.NVIDIA = true
		}
	}
	return st
}

// GPUOn reports whether an app's gpus setting hands it a card.
func GPUOn(cur map[string]any) bool {
	if b, _ := cur["use_all_gpus"].(bool); b {
		return true
	}
	sel, _ := cur["nvidia_gpu_selection"].(map[string]any)
	for _, v := range sel {
		if m, ok := v.(map[string]any); ok {
			if b, _ := m["use_gpu"].(bool); b {
				return true
			}
		}
	}
	return false
}

// GPUValues returns the app's new gpus setting: cur with every usable
// card handed over (on) or none (off). Cards that are not NVIDIA go with
// use_all_gpus; NVIDIA cards are picked one by one, and only while their
// driver is on. Other keys of cur stay as they are.
func GPUValues(st GPUState, on bool, cur map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range cur {
		out[k] = v
	}
	other := false
	sel := map[string]any{}
	for _, c := range st.Cards {
		if !c.NVIDIA {
			other = true
			continue
		}
		if on && st.DriverOn {
			sel[c.Slot] = map[string]any{"use_gpu": true, "uuid": c.UUID}
		}
	}
	out["use_all_gpus"] = on && other
	out["nvidia_gpu_selection"] = sel
	return out
}

// gpuCheck explains why on cannot hand the app a card, or "".
func gpuCheck(st GPUState, on bool) string {
	switch {
	case !on:
		return ""
	case len(st.Cards) == 0:
		return "TrueNAS does not see a graphics card apps can use."
	case !st.Usable():
		return "Turn on the NVIDIA driver first, so apps can use the NVIDIA card."
	}
	return ""
}

func gpuRoute(c *web.Ctx) (any, error) {
	return loadGPUs(c), nil
}

// nvidiaRoute turns TrueNAS's NVIDIA driver on or off (docker.update
// nvidia). TrueNAS loads the driver and restarts the apps service.
func nvidiaRoute(c *web.Ctx) (any, error) {
	var in struct {
		On bool `json:"on"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	st := loadGPUs(c)
	if in.On && !st.NVIDIA {
		return nil, web.Fail(http.StatusBadRequest, "This NAS has no NVIDIA card for the driver to drive.")
	}
	if st.DriverOn == in.On {
		return map[string]any{"driver_on": in.On}, nil
	}
	return c.StartJob("docker.update", map[string]any{"nvidia": in.On})
}
