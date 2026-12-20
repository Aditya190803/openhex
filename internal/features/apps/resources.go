package apps

// Processor and memory: the limits TrueNAS apps take in resources.limits
// (cpus as a whole number of cores, memory in MB), at install time and for
// an installed app.

import (
	"fmt"
	"net/http"

	"github.com/Aditya190803/openhex/internal/web"
)

const (
	cpusPath   = "resources.limits.cpus"
	memoryPath = "resources.limits.memory"
)

// ResourceDefaults are an app's processor and memory limits by default.
type ResourceDefaults struct {
	CPUs   int `json:"cpus"`   // cores
	Memory int `json:"memory"` // MB
}

// ResourcesOf returns the form's processor and memory limits, or nil when
// the app has none.
func ResourcesOf(f Form) *ResourceDefaults {
	cpu, mem := f.FieldByPath(cpusPath), f.FieldByPath(memoryPath)
	if cpu == nil || mem == nil {
		return nil
	}
	r := &ResourceDefaults{CPUs: intOf(cpu.Default), Memory: intOf(mem.Default)}
	if r.CPUs <= 0 {
		r.CPUs = 2
	}
	if r.Memory <= 0 {
		r.Memory = 4096
	}
	return r
}

func intOf(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	}
	return 0
}

// NASSize is how many cores and how much memory (MB) the NAS has.
type NASSize struct {
	Cores  int `json:"cores"`
	Memory int `json:"memory"` // MB
}

func loadNASSize(c *web.Ctx) NASSize {
	var info struct {
		Cores   int   `json:"cores"`
		Physmem int64 `json:"physmem"`
	}
	_ = c.Call("system.info", &info)
	return NASSize{Cores: info.Cores, Memory: int(info.Physmem >> 20)}
}

// CheckResources explains a processor or memory limit the NAS cannot give.
// A zero NASSize field skips that check. It returns "" when both are fine.
func CheckResources(cpus, memory int, nas NASSize) string {
	switch {
	case cpus < 1:
		return "Give it at least 1 core."
	case nas.Cores > 0 && cpus > nas.Cores:
		return fmt.Sprintf("Your NAS has %d %s, so an app can use at most %d.", nas.Cores, plural(nas.Cores, "core", "cores"), nas.Cores)
	case memory < 256:
		return "Give it at least 256 MB of memory."
	case nas.Memory > 0 && memory > nas.Memory:
		return fmt.Sprintf("Your NAS has %s of memory, so an app can use at most that.", memText(nas.Memory))
	}
	return ""
}

// memText writes MB as "4 GB" or "512 MB".
func memText(mb int) string {
	if mb >= 1024 && mb%1024 == 0 {
		return fmt.Sprintf("%d GB", mb/1024)
	}
	if mb >= 1024 {
		return fmt.Sprintf("%.1f GB", float64(mb)/1024)
	}
	return fmt.Sprintf("%d MB", mb)
}

// checkInstallResources checks the limits an install would send.
func checkInstallResources(values map[string]any, nas NASSize) []FieldError {
	cpu, mem := GetPath(values, cpusPath), GetPath(values, memoryPath)
	if cpu == nil && mem == nil {
		return nil
	}
	c, m := intOf(cpu), intOf(mem)
	if cpu == nil {
		c = 1
	}
	if mem == nil {
		m = 256
	}
	if msg := CheckResources(c, m, nas); msg != "" {
		return []FieldError{{Path: "resources", Message: msg}}
	}
	return nil
}

// appResources reads an installed app's limits from its configuration, or nil.
func appResources(config map[string]any) *ResourceDefaults {
	lim, ok := GetPath(config, "resources.limits").(map[string]any)
	if !ok {
		return nil
	}
	r := &ResourceDefaults{CPUs: intOf(lim["cpus"]), Memory: intOf(lim["memory"])}
	if r.CPUs == 0 && r.Memory == 0 {
		return nil
	}
	return r
}

// setResources changes an installed app's processor and memory limits.
// app.update merges only the top level of values, so the whole resources
// setting (with its GPU choices) is sent back with the new limits in it.
func setResources(c *web.Ctx, a *tnApp) (any, error) {
	var in struct {
		CPUs   int `json:"cpus"`
		Memory int `json:"memory"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	if a.CustomApp {
		return nil, web.Fail(http.StatusBadRequest, "Custom apps set their limits in their Compose file.")
	}
	if msg := CheckResources(in.CPUs, in.Memory, loadNASSize(c)); msg != "" {
		return nil, web.Fail(http.StatusBadRequest, msg)
	}
	var config map[string]any
	if err := c.Call("app.config", &config, a.Name); err != nil {
		return nil, err
	}
	res, _ := config["resources"].(map[string]any)
	if res == nil || res["limits"] == nil {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("%s has no processor or memory limits to change.", a.Name))
	}
	out := map[string]any{}
	for k, v := range res {
		out[k] = v
	}
	limits := map[string]any{}
	if old, ok := res["limits"].(map[string]any); ok {
		for k, v := range old {
			limits[k] = v
		}
	}
	limits["cpus"] = in.CPUs
	limits["memory"] = in.Memory
	out["limits"] = limits
	return c.StartJob("app.update", a.Name, map[string]any{"values": map[string]any{"resources": out}})
}
