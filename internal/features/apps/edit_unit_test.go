package apps

import (
	"encoding/json"
	"strings"
	"testing"
)

const editSchema = `{"groups":[{"name":"App Configuration"},{"name":"Network Configuration"}],"questions":[
 {"variable":"app","label":"","group":"App Configuration","schema":{"type":"dict","attrs":[
   {"variable":"admin_user","label":"Admin User","schema":{"type":"string","default":"","required":true,"immutable":true}},
   {"variable":"admin_password","label":"Admin Password","schema":{"type":"string","default":"","required":true,"private":true}},
   {"variable":"log_level","label":"Log Level","schema":{"type":"string","default":"info","enum":[{"value":"info","description":"Info"},{"value":"debug","description":"Debug"}]}},
   {"variable":"extra_hosts","label":"Extra Hosts","schema":{"type":"list","items":[{"variable":"h","label":"Host","schema":{"type":"string"}}]}},
   {"variable":"trash","label":"Enable Trash","schema":{"type":"boolean","default":false}}]}},
 {"variable":"network","label":"","group":"Network Configuration","schema":{"type":"dict","attrs":[
   {"variable":"web_port","label":"WebUI Port","schema":{"type":"dict","attrs":[
     {"variable":"port_number","label":"Port Number","schema":{"type":"int","default":30080,"required":true,"min":1,"max":65535}}]}},
   {"variable":"api_port","label":"API Port","schema":{"type":"dict","attrs":[
     {"variable":"port_number","label":"Port Number","schema":{"type":"int","default":30081,"required":true,"min":1,"max":65535}}]}}]}},
 {"variable":"resources","label":"","group":"Resources","schema":{"type":"dict","attrs":[
   {"variable":"limits","label":"Limits","schema":{"type":"dict","attrs":[
     {"variable":"cpus","label":"CPUs","schema":{"type":"int","default":2,"required":true}},
     {"variable":"memory","label":"Memory","schema":{"type":"int","default":4096,"required":true}}]}},
   {"variable":"gpus","label":"GPU Configuration","schema":{"type":"dict","$ref":["definitions/gpu_configuration"],"attrs":[
     {"variable":"use_all_gpus","label":"Passthrough","schema":{"type":"boolean","default":false}},
     {"variable":"nvidia_gpu_selection","label":"NVIDIA","schema":{"type":"dict","additional_attrs":true,"attrs":[]}}]}}]}}
]}`

func editFixture(t *testing.T) (Schema, map[string]any) {
	t.Helper()
	var s Schema
	if err := json.Unmarshal([]byte(editSchema), &s); err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	_ = json.Unmarshal([]byte(`{"app":{"admin_user":"admin","admin_password":"s3cret-made-up","log_level":"warn","extra_hosts":["a.lan"],"trash":false},
		"network":{"web_port":{"port_number":8080,"bind_mode":"published"},"api_port":{"port_number":8081}},
		"resources":{"limits":{"cpus":2,"memory":4096},"gpus":{"use_all_gpus":false,"nvidia_gpu_selection":{},"kfd_device_exists":false}},
		"ix_context":{"app_name":"x"}}`), &cfg)
	return s, cfg
}

func TestEditForm(t *testing.T) {
	s, cfg := editFixture(t)
	f := EditForm(s, cfg, "x", "X")
	if f.GPUs != "resources.gpus" {
		t.Errorf("gpus path: %q", f.GPUs)
	}
	if f.FieldByPath("resources.gpus.use_all_gpus") != nil {
		t.Error("the graphics card is one choice, not a field")
	}
	pw := f.FieldByPath("app.admin_password")
	if pw == nil || pw.Default != nil || !pw.Set || pw.Kind != "password" {
		t.Errorf("a secret must not be sent and must say it is set: %+v", pw)
	}
	if u := f.FieldByPath("app.admin_user"); u == nil || !u.Immutable || u.Default != "admin" {
		t.Errorf("admin user: %+v", u)
	}
	if p := f.FieldByPath("network.web_port.port_number"); p == nil || p.Default != float64(8080) {
		t.Errorf("port: %+v", p)
	}
	ll := f.FieldByPath("app.log_level")
	if ll == nil || ll.Default != "warn" || len(ll.Options) != 3 {
		t.Errorf("a current value that is not a choice stays one: %+v", ll)
	}
}

func TestBuildChanges(t *testing.T) {
	s, cfg := editFixture(t)
	f := EditForm(s, cfg, "x", "X")
	// Everything sent back as shown: nothing changes.
	same := map[string]any{"app.admin_user": "admin", "app.admin_password": "", "app.log_level": "warn",
		"app.extra_hosts": "a.lan", "app.trash": false, "network.web_port.port_number": "8080",
		"network.api_port.port_number": 8081, "resources.limits.cpus": 2, "resources.limits.memory": "4096"}
	vals, ch, errs := BuildChanges(f, cfg, same)
	if len(vals) != 0 || len(ch) != 0 || len(errs) != 0 {
		t.Fatalf("unchanged: %v %v %v", vals, ch, errs)
	}
	// A new port and trash on: the whole network and app settings go, with
	// the password and the rest kept.
	vals, ch, errs = BuildChanges(f, cfg, map[string]any{"network.web_port.port_number": 9090, "app.trash": true, "app.admin_password": ""})
	if len(errs) != 0 || len(ch) != 2 {
		t.Fatalf("changes: %v %v", ch, errs)
	}
	if GetPath(vals, "network.web_port.port_number") != int64(9090) || GetPath(vals, "network.web_port.bind_mode") != "published" ||
		GetPath(vals, "network.api_port.port_number") != float64(8081) {
		t.Errorf("network sent whole: %v", vals["network"])
	}
	if GetPath(vals, "app.admin_password") != "s3cret-made-up" || GetPath(vals, "app.trash") != true {
		t.Errorf("app sent whole with the secret kept: %v", vals["app"])
	}
	if _, ok := vals["resources"]; ok {
		t.Error("unchanged top-level settings are not sent")
	}
	if GetPath(cfg, "app.trash") != false {
		t.Error("the current settings must not change")
	}
	// A new secret is sent; an immutable setting cannot change.
	vals, _, errs = BuildChanges(f, cfg, map[string]any{"app.admin_password": "new-one-123"})
	if len(errs) != 0 || GetPath(vals, "app.admin_password") != "new-one-123" {
		t.Errorf("new secret: %v %v", vals, errs)
	}
	_, _, errs = BuildChanges(f, cfg, map[string]any{"app.admin_user": "root"})
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "cannot be changed") {
		t.Errorf("immutable: %v", errs)
	}
	_, _, errs = BuildChanges(f, cfg, map[string]any{"network.web_port.port_number": 70000})
	if len(errs) != 1 {
		t.Errorf("out of range: %v", errs)
	}
}

func TestCheckPorts(t *testing.T) {
	s, cfg := editFixture(t)
	f := EditForm(s, cfg, "x", "X")
	taken := otherPorts([]int{8080, 8081, 9000, 9001}, f, cfg, nil)
	if len(taken) != 2 || taken[0] != 9000 {
		t.Fatalf("other apps' ports: %v", taken)
	}
	vals, ch, _ := BuildChanges(f, cfg, map[string]any{"network.web_port.port_number": 9000})
	errs := CheckPorts(f, vals, ch, taken)
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "like 9002") {
		t.Errorf("taken port: %v", errs)
	}
	vals, ch, _ = BuildChanges(f, cfg, map[string]any{"network.web_port.port_number": 8081})
	if errs := CheckPorts(f, vals, ch, taken); len(errs) != 0 {
		t.Errorf("its own other port is not another app's: %v", errs)
	}
	vals, ch, _ = BuildChanges(f, cfg, map[string]any{"network.web_port.port_number": 9100, "network.api_port.port_number": 9100})
	if errs := CheckPorts(f, vals, ch, taken); len(errs) != 1 {
		t.Errorf("two settings on one port: %v", errs)
	}
}

func TestGPUs(t *testing.T) {
	for _, c := range [][3]string{
		{"INTEL", "Intel Corporation AlderLake-S GT1 [UHD Graphics 770]", "Intel UHD Graphics 770"},
		{"NVIDIA", "NVIDIA GeForce RTX 3060", "NVIDIA GeForce RTX 3060"},
		{"AMD", "Advanced Micro Devices, Inc. [AMD/ATI] Navi 23 [Radeon RX 6600]", "AMD Radeon RX 6600"},
		{"", "", "Graphics card"},
	} {
		if got := GPUName(c[0], c[1]); got != c[2] {
			t.Errorf("GPUName(%q) = %q, want %q", c[1], got, c[2])
		}
	}
	str := func(s string) *string { return &s }
	choices := map[string]tnGPU{
		"0000:00:02.0": {Vendor: str("INTEL"), Desc: str("Intel Corporation [UHD Graphics 770]")},
		"0000:01:00.0": {Vendor: str("NVIDIA"), Desc: str("NVIDIA GeForce RTX 3060"), Special: map[string]any{"uuid": "GPU-1"}},
		"0000:02:00.0": {Vendor: str("AMD"), Desc: str("broken"), Error: str("GPU not available to host")},
	}
	st := gpuStateOf(choices, true)
	if len(st.Cards) != 2 || !st.NVIDIA || st.Text != "Intel UHD Graphics 770 and NVIDIA GeForce RTX 3060" {
		t.Fatalf("state: %+v", st)
	}
	on := GPUValues(st, true, map[string]any{"kfd_device_exists": false})
	sel, _ := on["nvidia_gpu_selection"].(map[string]any)
	if on["use_all_gpus"] != true || len(sel) != 1 || on["kfd_device_exists"] != false || !GPUOn(on) {
		t.Errorf("on: %v", on)
	}
	if off := GPUValues(st, false, on); GPUOn(off) {
		t.Errorf("off: %v", off)
	}
	// NVIDIA only, driver off: nothing usable yet.
	nv := gpuStateOf(map[string]tnGPU{}, false)
	nv.NVIDIA = true
	if nv.Usable() || gpuCheck(nv, true) == "" || gpuCheck(nv, false) != "" {
		t.Errorf("nvidia without its driver: %+v", nv)
	}
}

func TestLogHelpers(t *testing.T) {
	if got := CleanLogText("\x1b[32mINFO\x1b[0m ready\r\n"); got != "INFO ready" {
		t.Errorf("clean: %q", got)
	}
	if got := LogTime("2026-12-20 10:04:05.123456+01:00"); got != "2026-12-20T10:04:05.123456+01:00" {
		t.Errorf("time: %q", got)
	}
	if LogTime("nonsense") != "" {
		t.Error("a bad time is empty")
	}
	var lines []LogLine
	for i := int64(5); i <= 10; i++ {
		lines = append(lines, LogLine{N: i})
	}
	got, skipped := LinesAfter(lines, 7, 100)
	if len(got) != 3 || got[0].N != 8 || skipped {
		t.Errorf("after 7: %v %v", got, skipped)
	}
	if got, skipped = LinesAfter(lines, 2, 100); len(got) != 6 || !skipped {
		t.Errorf("after 2 (older lines dropped): %v %v", got, skipped)
	}
	if got, skipped = LinesAfter(lines, 0, 2); len(got) != 2 || got[1].N != 10 || !skipped {
		t.Errorf("at most 2: %v %v", got, skipped)
	}
}

func TestExtraEntries(t *testing.T) {
	ok := map[string]bool{"/mnt/tank/Movies": true, "/mnt/tank/Music": true}
	old := map[string]map[string]any{"/mnt/tank/Music|/media/Music": {"type": "host_path", "read_only": true, "mount_path": "/media/Music",
		"host_path_config": map[string]any{"acl_enable": false, "path": "/mnt/tank/Music", "auto_permissions": true}}}
	list, _, errs := extraEntries([]ExtraFolder{{Path: "/mnt/tank/Movies", MountPath: "/media/Movies", ReadOnly: true},
		{Path: "/mnt/tank/Music", MountPath: "/media/Music"}}, ok, old)
	if len(errs) != 0 || len(list) != 2 {
		t.Fatalf("%v %v", list, errs)
	}
	m := list[1].(map[string]any)
	if m["read_only"] != false || GetPath(m, "host_path_config.auto_permissions") != true {
		t.Errorf("an unchanged entry keeps its settings: %v", m)
	}
	if old["/mnt/tank/Music|/media/Music"]["read_only"] != true {
		t.Error("the old entry must not change")
	}
	_, _, errs = extraEntries([]ExtraFolder{{Path: "/mnt/tank/Secret", MountPath: "/x"}, {Path: "/mnt/tank/Movies", MountPath: "/"}}, ok, nil)
	if len(errs) != 2 {
		t.Errorf("errors: %v", errs)
	}
}
