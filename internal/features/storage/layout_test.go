package storage

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

const tb = int64(1) << 40

func hdds(n int, size int64) []DiskInfo {
	var out []DiskInfo
	for i := 0; i < n; i++ {
		out = append(out, DiskInfo{Name: fmt.Sprintf("sd%c", 'a'+i), Size: size, Type: "HDD"})
	}
	return out
}

func TestRecommend(t *testing.T) {
	cases := []struct {
		name     string
		disks    []DiskInfo
		ids      []string // options in order; first is recommended
		groups   int      // groups in the recommended option
		width    int      // disks per group in the recommended option
		spares   int
		canFail  int
		usable   int64
		warnings int
		warnLike string
	}{
		{"one disk", hdds(1, 4*tb), []string{"stripe"}, 1, 1, 0, 0, 4 * tb, 0, ""},
		{"two disks", hdds(2, 4*tb), []string{"mirror", "stripe"}, 1, 2, 0, 1, 4 * tb, 0, ""},
		{"three disks", hdds(3, 4*tb), []string{"raidz1", "mirror3", "stripe"}, 1, 3, 0, 1, 8 * tb, 0, ""},
		{"four disks", hdds(4, 4*tb), []string{"raidz1", "mirrors", "raidz2"}, 1, 4, 0, 1, 12 * tb, 0, ""},
		{"five disks", hdds(5, 4*tb), []string{"raidz2", "raidz1", "mirrors"}, 1, 5, 0, 2, 12 * tb, 0, ""},
		{"six disks", hdds(6, 4*tb), []string{"raidz2", "raidz1", "mirrors"}, 1, 6, 0, 2, 16 * tb, 0, ""},
		{"twelve disks", hdds(12, tb), []string{"raidz2", "raidz1", "mirrors"}, 1, 12, 0, 2, 10 * tb, 0, ""},
		{"thirteen disks split", hdds(13, tb), []string{"raidz2", "raidz1", "mirrors"}, 2, 6, 1, 2, 8 * tb, 0, ""},
		{"twenty disks split", hdds(20, tb), []string{"raidz2", "raidz1", "mirrors"}, 2, 10, 0, 2, 16 * tb, 0, ""},
		{"mixed sizes", append(hdds(2, 4*tb), DiskInfo{Name: "sdz", Size: 2 * tb, Type: "HDD"}), []string{"raidz1", "mirror3", "stripe"}, 1, 3, 0, 1, 4 * tb, 1, "different sizes"},
		{"ssd and hdd", append(hdds(1, 4*tb), DiskInfo{Name: "nvme0n1", Size: 4 * tb, Type: "SSD"}), []string{"mirror", "stripe"}, 1, 2, 0, 1, 4 * tb, 1, "SSDs and hard drives"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			adv := Recommend(c.disks)
			var ids []string
			for _, o := range adv.Options {
				ids = append(ids, o.ID)
			}
			if strings.Join(ids, ",") != strings.Join(c.ids, ",") {
				t.Fatalf("options %v, want %v", ids, c.ids)
			}
			if len(adv.Options) < 1 || len(adv.Options) > 3 {
				t.Fatalf("want 1 to 3 options, got %d", len(adv.Options))
			}
			best := adv.Options[0]
			if !best.Recommended {
				t.Error("first option not marked recommended")
			}
			if len(best.Vdevs) != c.groups || len(best.Vdevs[0].Disks) != c.width {
				t.Errorf("groups %d x %d, want %d x %d", len(best.Vdevs), len(best.Vdevs[0].Disks), c.groups, c.width)
			}
			if len(best.Spares) != c.spares {
				t.Errorf("spares %d, want %d", len(best.Spares), c.spares)
			}
			if best.CanFail != c.canFail {
				t.Errorf("can fail %d, want %d", best.CanFail, c.canFail)
			}
			if best.Usable != c.usable {
				t.Errorf("usable %d TB, want %d TB", best.Usable/tb, c.usable/tb)
			}
			if len(adv.Warnings) != c.warnings || (c.warnLike != "" && !strings.Contains(strings.Join(adv.Warnings, " "), c.warnLike)) {
				t.Errorf("warnings %q", adv.Warnings)
			}
			// Every disk is used exactly once.
			used := map[string]int{}
			for _, o := range adv.Options {
				for k := range used {
					delete(used, k)
				}
				for _, v := range o.Vdevs {
					for _, d := range v.Disks {
						used[d]++
					}
				}
				for _, d := range o.Spares {
					used[d]++
				}
				for _, d := range c.disks {
					if used[d.Name] != 1 {
						t.Errorf("%s: disk %s used %d times", o.ID, d.Name, used[d.Name])
					}
				}
				if o.Title == "" || o.Protection == "" {
					t.Errorf("%s: missing words", o.ID)
				}
			}
		})
	}
}

func TestRecommendSingleDiskWarns(t *testing.T) {
	o := Recommend(hdds(1, tb)).Options[0]
	if o.CanFail != 0 || !strings.Contains(o.Warning, "lost") || !strings.Contains(o.Protection, "No protection") {
		t.Fatalf("single disk must warn clearly: %+v", o)
	}
	if len(Recommend(nil).Options) != 0 {
		t.Fatal("no disks, no options")
	}
}

func TestRecommendMirrorsOddCountKeepsSpare(t *testing.T) {
	for _, o := range Recommend(hdds(7, tb)).Options {
		if o.ID == "mirrors" && (len(o.Vdevs) != 3 || len(o.Spares) != 1 || o.CanFailBest != 3) {
			t.Fatalf("7 disks as pairs: %+v", o)
		}
	}
}

func TestDefaultSelection(t *testing.T) {
	disks := append(hdds(3, 4*tb), DiskInfo{Name: "nvme1n1", Size: tb, Type: "SSD"})
	if got := DefaultSelection(disks); strings.Join(got, ",") != "sda,sdb,sdc" {
		t.Fatalf("got %v", got)
	}
	ssds := []DiskInfo{{Name: "nvme1n1", Size: tb, Type: "SSD"}, {Name: "nvme2n1", Size: tb, Type: "SSD"}, {Name: "sda", Size: 4 * tb, Type: "HDD"}}
	if got := DefaultSelection(ssds); strings.Join(got, ",") != "nvme1n1,nvme2n1" {
		t.Fatalf("got %v", got)
	}
	if got := DefaultSelection(nil); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestValidatePoolName(t *testing.T) {
	ok := []string{"tank", "storage", "Pool_1", "my.pool-2", "logs"}
	bad := []string{"", "1tank", "has space", "mirror", "raidz2x", "spare", "log", "boot-pool", "c0disk", "mnt", strings.Repeat("a", 51), "tank/x"}
	for _, n := range ok {
		if msg := ValidatePoolName(n); msg != "" {
			t.Errorf("%q rejected: %s", n, msg)
		}
	}
	for _, n := range bad {
		if ValidatePoolName(n) == "" {
			t.Errorf("%q accepted", n)
		}
	}
}

func TestParseTime(t *testing.T) {
	want := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	for _, raw := range []string{
		fmt.Sprintf(`{"$date": %d}`, want.UnixMilli()),
		`"2026-03-01T12:00:00Z"`,
		fmt.Sprint(want.Unix()),
		fmt.Sprint(want.UnixMilli()),
	} {
		got := parseTime(json.RawMessage(raw))
		if got == nil || !got.Equal(want) {
			t.Errorf("%s: got %v", raw, got)
		}
	}
	for _, raw := range []string{"", "null", `"soon"`} {
		if parseTime(json.RawMessage(raw)) != nil {
			t.Errorf("%q should not parse", raw)
		}
	}
}
