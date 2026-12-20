package fake

// Processor and memory limits for the stand-in catalog. The bundled schemas
// are trimmed and leave out the "resources" setting that nearly every real
// TrueNAS app has (resources.limits.cpus in cores, resources.limits.memory in
// MB, and GPU choices), so it is added back here the way TrueNAS writes it.

import (
	"encoding/json"
	"fmt"
)

// gpuApps are the catalog apps whose real schema offers graphics cards
// (resources.gpus): media servers, photo and video apps, AI and video
// recorders. Other apps only have processor and memory limits.
var gpuApps = map[string]bool{"jellyfin": true, "plex": true, "emby": true, "immich": true, "ollama": true,
	"frigate": true, "handbrake": true, "tdarr": true, "unmanic": true, "photoprism": true, "kodi": true,
	"open-webui": true, "localai": true, "comfyui": true, "invokeai": true, "stable-diffusion-webui": true,
	"fileflows": true, "jellyfin-vue": true, "dispatcharr": true, "scrypted": true, "shinobi": true, "channels-dvr": true}

// withResources adds the resources setting to a schema that has none.
func withResources(schema json.RawMessage, name, title string) json.RawMessage {
	var s map[string]any
	if json.Unmarshal(schema, &s) != nil {
		return schema
	}
	qs, _ := s["questions"].([]any)
	for _, q := range qs {
		if m, ok := q.(map[string]any); ok && m["variable"] == "resources" {
			return schema
		}
	}
	// Every app of the real catalog ships with 2 cores and 4 GB.
	lim := [2]int{2, 4096}
	groups, _ := s["groups"].([]any)
	s["groups"] = append(groups, map[string]any{"name": "Resources Configuration", "description": "Configure Resources for " + title})
	attrs := []any{
		map[string]any{"variable": "limits", "label": "Limits", "schema": map[string]any{"type": "dict", "attrs": []any{
			map[string]any{"variable": "cpus", "label": "CPUs", "description": fmt.Sprintf("CPUs limit for %s.", title),
				"schema": map[string]any{"type": "int", "default": lim[0], "required": true}},
			map[string]any{"variable": "memory", "label": "Memory (in MB)", "description": fmt.Sprintf("Memory limit for %s.", title),
				"schema": map[string]any{"type": "int", "default": lim[1], "required": true}},
		}}},
	}
	if gpuApps[name] {
		// As the catalog writes it (library/.../templates/questions.yaml).
		attrs = append(attrs, map[string]any{"variable": "gpus", "label": "GPU Configuration", "schema": map[string]any{
			"type": "dict", "$ref": []any{"definitions/gpu_configuration"}, "attrs": []any{
				map[string]any{"variable": "use_all_gpus", "label": "Passthrough available (non-NVIDIA) GPUs",
					"description": "This will passthrough all available GPUs to the app. (Except NVIDIA)",
					"schema":      map[string]any{"type": "boolean", "default": false}},
				map[string]any{"variable": "nvidia_gpu_selection", "label": "Select NVIDIA GPU(s)",
					"schema": map[string]any{"type": "dict", "additional_attrs": true, "attrs": []any{}}},
			}}})
	}
	s["questions"] = append(qs, map[string]any{"variable": "resources", "label": "", "group": "Resources Configuration",
		"schema": map[string]any{"type": "dict", "attrs": attrs}})
	b, err := json.Marshal(s)
	if err != nil {
		return schema
	}
	return b
}

// checkLimits is what app.schema.normalize_and_validate_values says about
// resources.limits: whole numbers, at least one core and some memory.
func checkLimits(vals map[string]any, prefix string) error {
	res, ok := vals["resources"].(map[string]any)
	if !ok {
		return nil
	}
	lim, ok := res["limits"].(map[string]any)
	if !ok {
		return nil
	}
	for k, min := range map[string]float64{"cpus": 1, "memory": 1} {
		v, present := lim[k]
		if !present {
			continue
		}
		n, isNum := v.(float64)
		if !isNum || n != float64(int64(n)) || n < min {
			return Errorf("%s.resources.limits.%s: Input should be a valid integer of at least %d", prefix, k, int(min))
		}
	}
	return nil
}
