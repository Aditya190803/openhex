package storage

import (
	"strings"
	"testing"
	"time"
)

func f64(v float64) *float64 { return &v }

func TestDiskVerdict(t *testing.T) {
	cases := []struct {
		name    string
		facts   DiskFacts
		level   string
		replace bool
		says    string
	}{
		{"healthy", DiskFacts{Type: "HDD", InPool: true, Status: "ONLINE", Temp: f64(35)}, LevelGood, false, ""},
		{"healthy unused", DiskFacts{Type: "HDD", Temp: f64(30)}, LevelGood, false, ""},
		{"unknown temperature", DiskFacts{Type: "HDD", InPool: true, Status: "ONLINE"}, LevelGood, false, ""},
		{"warm hdd", DiskFacts{Type: "HDD", InPool: true, Status: "ONLINE", Temp: f64(52)}, LevelAttention, false, "warm"},
		{"hot hdd", DiskFacts{Type: "HDD", InPool: true, Status: "ONLINE", Temp: f64(58)}, LevelFailing, false, "hot"},
		{"warm for hdd is fine for ssd", DiskFacts{Type: "SSD", InPool: true, Status: "ONLINE", Temp: f64(52)}, LevelGood, false, ""},
		{"warm ssd", DiskFacts{Type: "SSD", InPool: true, Status: "ONLINE", Temp: f64(63)}, LevelAttention, false, "warm"},
		{"hot ssd", DiskFacts{Type: "SSD", InPool: true, Status: "ONLINE", Temp: f64(75)}, LevelFailing, false, "hot"},
		{"faulted", DiskFacts{Type: "HDD", InPool: true, Status: "FAULTED"}, LevelFailing, true, "stopped using"},
		{"unavailable", DiskFacts{Type: "HDD", InPool: true, Status: "UNAVAIL"}, LevelFailing, true, "cannot be reached"},
		{"offline", DiskFacts{Type: "HDD", InPool: true, Status: "OFFLINE"}, LevelAttention, false, "offline"},
		{"degraded", DiskFacts{Type: "HDD", InPool: true, Status: "DEGRADED"}, LevelAttention, false, "errors"},
		{"few io errors", DiskFacts{Type: "HDD", InPool: true, Status: "ONLINE", ReadErrors: 2}, LevelAttention, false, "2 read or write errors"},
		{"many io errors", DiskFacts{Type: "HDD", InPool: true, Status: "ONLINE", ReadErrors: 4, WriteErrors: 8}, LevelFailing, true, "wearing out"},
		{"checksum errors", DiskFacts{Type: "HDD", InPool: true, Status: "ONLINE", CksumErrors: 3}, LevelAttention, false, "cable"},
		{"smart failed", DiskFacts{Type: "HDD", InPool: true, Status: "ONLINE", SMART: "FAILED"}, LevelFailing, true, "self-test"},
		{"smart passed", DiskFacts{Type: "HDD", InPool: true, Status: "ONLINE", SMART: "PASSED"}, LevelGood, false, ""},
		{"worst wins", DiskFacts{Type: "HDD", InPool: true, Status: "FAULTED", Temp: f64(50), CksumErrors: 1}, LevelFailing, true, "warm"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := DiskVerdict(c.facts)
			if v.Level != c.level || v.Replace != c.replace {
				t.Fatalf("got %s replace=%v, want %s replace=%v (%v)", v.Level, v.Replace, c.level, c.replace, v.Reasons)
			}
			if c.says != "" && !strings.Contains(strings.Join(v.Reasons, " "), c.says) {
				t.Errorf("reasons %q should mention %q", v.Reasons, c.says)
			}
			if c.level == LevelGood && len(v.Reasons) != 0 {
				t.Errorf("a healthy disk needs no reasons: %v", v.Reasons)
			}
			if v.Title == "" {
				t.Error("no title")
			}
		})
	}
}

func TestPoolVerdict(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	recent := now.Add(-3 * 24 * time.Hour)
	old := now.Add(-80 * 24 * time.Hour)
	cases := []struct {
		name  string
		facts PoolFacts
		level string
		says  string
	}{
		{"healthy", PoolFacts{Status: "ONLINE", Size: 100, Used: 10, LastScrub: &recent}, LevelGood, ""},
		{"never checked is fine", PoolFacts{Status: "ONLINE", Size: 100, Used: 10}, LevelGood, "No integrity check"},
		{"overdue check", PoolFacts{Status: "ONLINE", Size: 100, Used: 10, LastScrub: &old}, LevelAttention, "80 days ago"},
		{"check running", PoolFacts{Status: "ONLINE", Size: 100, Used: 10, LastScrub: &old, ScrubRunning: true}, LevelGood, ""},
		{"degraded, no margin", PoolFacts{Status: "DEGRADED", Size: 100, LastScrub: &recent}, LevelAttention, "one more failure"},
		{"degraded with margin", PoolFacts{Status: "DEGRADED", Size: 100, LastScrub: &recent, CanStillLose: 1}, LevelAttention, "1 more disk can"},
		{"faulted", PoolFacts{Status: "FAULTED"}, LevelFailing, "offline"},
		{"suspended", PoolFacts{Status: "SUSPENDED"}, LevelFailing, "offline"},
		{"disk problem", PoolFacts{Status: "ONLINE", Size: 100, LastScrub: &recent, DiskProblems: []string{"Disk sdf: needs attention."}}, LevelAttention, "sdf"},
		{"scrub errors", PoolFacts{Status: "ONLINE", Size: 100, LastScrub: &recent, ScrubErrors: 2}, LevelAttention, "2 problems"},
		{"almost full", PoolFacts{Status: "ONLINE", Size: 100, Used: 95, LastScrub: &recent}, LevelAttention, "Almost full"},
		{"getting full", PoolFacts{Status: "ONLINE", Size: 100, Used: 85, LastScrub: &recent}, LevelGood, "Getting full"},
		{"resilvering", PoolFacts{Status: "ONLINE", Size: 100, LastScrub: &recent, Resilvering: true}, LevelGood, "filled in"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.facts.Now = now
			v := PoolVerdict(c.facts)
			if v.Level != c.level {
				t.Fatalf("got %s, want %s (%v)", v.Level, c.level, v.Reasons)
			}
			if c.says != "" && !strings.Contains(strings.Join(v.Reasons, " "), c.says) {
				t.Errorf("reasons %q should mention %q", v.Reasons, c.says)
			}
			want := map[string]string{LevelGood: "Healthy", LevelAttention: "Needs attention", LevelFailing: "Failing"}[c.level]
			if v.Title != want {
				t.Errorf("title %q, want %q", v.Title, want)
			}
		})
	}
}

func TestGrowOptions(t *testing.T) {
	raidz := []GroupInfo{{Name: "raidz1-0", Label: "111", Type: "RAIDZ1", Sizes: []int64{4 * tb, 4 * tb, 4 * tb}}}
	got := GrowOptions(raidz, hdds(3, 4*tb))
	if len(got) != 2 || got[0].ID != "add-group" || len(got[0].Disks) != 3 || got[0].Gain != 8*tb {
		t.Fatalf("raidz with 3 free disks: %+v", got)
	}
	if got[1].ID != "expand" || got[1].Target != "111" || got[1].Gain != 4*tb || len(got[1].Disks) != 1 {
		t.Fatalf("expand option: %+v", got[1])
	}
	// One free disk: only expansion. Too small a disk: nothing.
	if got := GrowOptions(raidz, hdds(1, 4*tb)); len(got) != 1 || got[0].ID != "expand" {
		t.Fatalf("one disk: %+v", got)
	}
	if got := GrowOptions(raidz, hdds(1, tb)); len(got) != 0 {
		t.Fatalf("small disk: %+v", got)
	}
	// Mirror pool: add another pair.
	mirror := []GroupInfo{{Name: "mirror-0", Label: "222", Type: "MIRROR", Sizes: []int64{tb, tb}}}
	if got := GrowOptions(mirror, hdds(2, tb)); len(got) != 1 || got[0].ID != "add-group" || got[0].Gain != tb {
		t.Fatalf("mirror: %+v", got)
	}
	// Single disk: add space (with a warning) or protect it.
	single := []GroupInfo{{Name: "sda", Label: "333", Type: "STRIPE", Sizes: []int64{tb}}}
	got = GrowOptions(single, hdds(1, tb))
	if len(got) != 2 || got[0].ID != "add-group" || got[0].Warning == "" || got[1].ID != "mirror" || got[1].Gain != 0 {
		t.Fatalf("single: %+v", got)
	}
	if len(GrowOptions(nil, hdds(2, tb))) != 0 || len(GrowOptions(raidz, nil)) != 0 {
		t.Fatal("nothing to grow with")
	}
}
