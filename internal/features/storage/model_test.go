package storage

import (
	"encoding/json"
	"testing"
	"time"
)

// A pool.query reply shaped like real TrueNAS: string guids, a 27-style bare
// RAIDZ type, a disk being replaced, a missing disk and an idle spare.
const realPool = `{
 "id": 1, "name": "tank", "guid": "123", "status": "DEGRADED", "healthy": false, "status_detail": "One or more devices could not be used.",
 "size": 12000, "allocated": 3000, "free": 9000,
 "scan": {"function": "RESILVER", "state": "SCANNING", "percentage": 40.5, "errors": 0, "end_time": null, "total_secs_left": 600},
 "expand": null,
 "topology": {
  "data": [{"name": "raidz2-0", "type": "RAIDZ", "guid": "900", "status": "DEGRADED", "stats": {"read_errors": 0, "write_errors": 0, "checksum_errors": 0},
   "children": [
    {"name": "p1", "type": "DISK", "guid": "901", "status": "ONLINE", "disk": "sda", "device": "sda1", "path": "/dev/disk/by-partuuid/p1", "stats": {"read_errors": 0, "write_errors": 0, "checksum_errors": 2}, "children": []},
    {"name": "p2", "type": "DISK", "guid": "902", "status": "ONLINE", "disk": "sdb", "device": "sdb1", "path": "/dev/disk/by-partuuid/p2", "stats": {"read_errors": 0, "write_errors": 0, "checksum_errors": 0}, "children": []},
    {"name": "replacing-2", "type": "REPLACING", "guid": "903", "status": "DEGRADED", "stats": {"read_errors": 0, "write_errors": 0, "checksum_errors": 0}, "children": [
      {"name": "777", "type": "DISK", "guid": "777", "status": "UNAVAIL", "disk": null, "device": null, "path": "/dev/disk/by-partuuid/p3", "unavail_disk": {"name": "sdc", "serial": "X"}, "stats": {"read_errors": 0, "write_errors": 0, "checksum_errors": 0}, "children": []},
      {"name": "p4", "type": "DISK", "guid": "904", "status": "ONLINE", "disk": "sdd", "device": "sdd1", "path": "/dev/disk/by-partuuid/p4", "stats": {"read_errors": 0, "write_errors": 0, "checksum_errors": 0}, "children": []}
    ]},
    {"name": "p5", "type": "DISK", "guid": "905", "status": "ONLINE", "disk": "sde", "device": "sde1", "path": "/dev/disk/by-partuuid/p5", "stats": {"read_errors": 0, "write_errors": 0, "checksum_errors": 0}, "children": []}
   ]}],
  "spare": [{"name": "p6", "type": "DISK", "guid": "906", "status": "AVAIL", "disk": "sdf", "device": "sdf1", "path": "/dev/disk/by-partuuid/p6", "stats": {"read_errors": 0, "write_errors": 0, "checksum_errors": 0}, "children": []}],
  "log": [], "cache": [], "special": [], "dedup": []
 }
}`

func TestStateFromRealShapes(t *testing.T) {
	var p tnPool
	if err := json.Unmarshal([]byte(realPool), &p); err != nil {
		t.Fatal(err)
	}
	size := int64(4000)
	ssd, hdd := "SSD", "HDD"
	st := &state{pools: []tnPool{p}, now: time.Now(), temps: map[string]float64{"sda": 40},
		bootDisks: map[string]bool{"nvme0n1": true}, oldPools: map[string]string{"sdh": "oldtank"}}
	for _, n := range []string{"sda", "sdb", "sdd", "sde", "sdf", "sdg", "sdh"} {
		st.disks = append(st.disks, tnDisk{Name: n, Identifier: "{serial}" + n, Size: &size, Type: &hdd})
	}
	st.disks = append(st.disks, tnDisk{Name: "nvme0n1", Size: &size, Type: &ssd})

	v := st.poolView(p)
	if len(v.Groups) != 1 || v.Groups[0].Type != "RAIDZ2" || v.Groups[0].Label != "900" {
		t.Fatalf("group: %+v", v.Groups)
	}
	g := v.Groups[0]
	if len(g.Members) != 5 || g.CanFail != 1 {
		t.Fatalf("members %d, can fail %d", len(g.Members), g.CanFail)
	}
	missing := g.Members[2]
	if missing.Disk != "sdc" || missing.Label != "777" || !missing.Verdict.Replace {
		t.Fatalf("missing disk: %+v", missing)
	}
	if g.Members[0].Verdict.Level != LevelAttention || g.Members[0].Temp == nil {
		t.Fatalf("checksum errors on sda: %+v", g.Members[0])
	}
	if len(v.Spares) != 1 || v.Spares[0].Verdict.Level != LevelGood || v.Spares[0].Label != "906" {
		t.Fatalf("spare: %+v", v.Spares)
	}
	if v.Scan == nil || v.Scan.Kind != "repair" || !v.Scan.Running || v.Health.Level != LevelAttention || v.CanLose != 1 {
		t.Fatalf("pool view: %+v", v)
	}

	views := map[string]DiskView{}
	for _, d := range st.diskViews() {
		views[d.Name] = d
	}
	if d := views["sdf"]; d.Role != "spare" || d.Pool != "tank" || d.Verdict.Level != LevelGood {
		t.Errorf("spare disk: %+v", d)
	}
	if d := views["sdd"]; d.Role != "data" || d.Group != "raidz2-0" {
		t.Errorf("replacing disk: %+v", d)
	}
	if d := views["nvme0n1"]; !d.Boot || d.Unused {
		t.Errorf("boot disk: %+v", d)
	}
	if d := views["sdh"]; d.Unused || d.OldPool != "oldtank" {
		t.Errorf("disk with an old pool must not count as free: %+v", d)
	}
	if d := views["sdg"]; !d.Unused {
		t.Errorf("free disk: %+v", d)
	}
	if u := st.unused(); len(u) != 1 || u[0].Name != "sdg" {
		t.Errorf("unused: %+v", u)
	}
}
