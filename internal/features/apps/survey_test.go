package apps

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestCatalogSurvey builds the install sheet for every app of a converted
// catalog (questions.yaml as JSON, one file per app, as <train>__<app>.json)
// and writes what each still asks to $OPENHEX_SURVEY_OUT (default
// /tmp/survey.txt). It checks that every value OpenHex fills in passes the
// schema's own checks. Skipped unless OPENHEX_CATALOG_QJ names the folder.
func TestCatalogSurvey(t *testing.T) {
	dir := os.Getenv("OPENHEX_CATALOG_QJ")
	if dir == "" {
		t.Skip("set OPENHEX_CATALOG_QJ to a folder of catalog schemas as JSON")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	sort.Strings(files)
	if len(files) == 0 {
		t.Fatalf("no schemas in %s", dir)
	}
	outPath := os.Getenv("OPENHEX_SURVEY_OUT")
	if outPath == "" {
		outPath = "/tmp/survey.txt"
	}
	out, err := os.Create(outPath)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	counts := map[string]int{}
	asking, askingNoEmail, filledTotal := 0, 0, 0
	for _, f := range files {
		b, _ := os.ReadFile(f)
		var s Schema
		if err := json.Unmarshal(b, &s); err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		app := name[strings.Index(name, "__")+2:]
		form := BuildForm(s)
		ApplyContext(&form, installContext{TimeZone: "Europe/Berlin", UsedPorts: map[int]bool{},
			Auto: AutoContext{Host: "192.168.1.10", AppName: app, Email: "sam@example.com"}})
		ask := Ask(form)
		noEmail := BuildForm(s)
		ApplyContext(&noEmail, installContext{UsedPorts: map[int]bool{}, Auto: AutoContext{Host: "192.168.1.10", AppName: app}})
		if len(Ask(noEmail)) > 0 {
			askingNoEmail++
		}
		var filled []string
		for _, fl := range form.Main {
			if fl.Filled || fl.AutoSecret && fl.Required {
				filled = append(filled, fmt.Sprintf("%s=%s", lastSeg(fl.Path), fl.Auto))
				filledTotal++
			}
		}
		// Every filled-in answer must pass the schema's checks.
		answers := map[string]any{}
		for _, a := range ask {
			answers[a.Path] = "x"
		}
		_, _, errs := BuildValues(form, answers)
		for _, e := range errs {
			ok := false
			for _, a := range ask {
				ok = ok || a.Path == e.Path
			}
			if !ok {
				t.Errorf("%s: filled-in value refused: %s", name, e.Message)
			}
		}
		var asks []string
		for _, a := range ask {
			asks = append(asks, lastSeg(a.Path))
			counts[lastSeg(a.Path)]++
		}
		if len(ask) > 0 {
			asking++
		}
		fmt.Fprintf(out, "%s\tASK %d: %s\tFILLED: %s\n", name, len(ask), strings.Join(asks, " "), strings.Join(filled, " "))
	}
	fmt.Fprintf(out, "apps that ask something: %d of %d (%d when TrueNAS has no email for the person); values filled in: %d\n",
		asking, len(files), askingNoEmail, filledTotal)
	type kv struct {
		k string
		v int
	}
	var l []kv
	for k, v := range counts {
		l = append(l, kv{k, v})
	}
	sort.Slice(l, func(i, j int) bool { return l[i].v > l[j].v || l[i].v == l[j].v && l[i].k < l[j].k })
	for _, e := range l {
		fmt.Fprintf(out, "ASKED %s %d\n", e.k, e.v)
	}
	t.Logf("apps that ask something: %d of %d", asking, len(files))
}

// TestBulkSurvey sorts every app's storage slots into big data (the person's
// own files, asked about in the install sheet) and small data (the app's own),
// and writes the result to $OPENHEX_BULK_OUT (default /tmp/bulk.txt).
// Skipped unless OPENHEX_CATALOG_QJ names the folder of schemas.
func TestBulkSurvey(t *testing.T) {
	dir := os.Getenv("OPENHEX_CATALOG_QJ")
	if dir == "" {
		t.Skip("set OPENHEX_CATALOG_QJ to a folder of catalog schemas as JSON")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	sort.Strings(files)
	outPath := os.Getenv("OPENHEX_BULK_OUT")
	if outPath == "" {
		outPath = "/tmp/bulk.txt"
	}
	out, err := os.Create(outPath)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	withBulk, slots, bulkSlots, withRes := 0, 0, 0, 0
	whats := map[string]int{}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		var s Schema
		if err := json.Unmarshal(b, &s); err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		app := name[strings.Index(name, "__")+2:]
		form := BuildForm(s)
		MarkBulk(&form, app, "")
		var big, small []string
		for _, sl := range form.Storage {
			slots++
			if sl.Bulk {
				big = append(big, sl.Key+"="+sl.What)
				bulkSlots++
				whats[sl.What]++
			} else {
				small = append(small, sl.Key)
			}
		}
		if len(big) > 0 {
			withBulk++
		}
		if r := ResourcesOf(form); r != nil {
			withRes++
		}
		fmt.Fprintf(out, "%s\tBIG: %s\tSMALL: %s\n", name, strings.Join(big, " "), strings.Join(small, " "))
	}
	fmt.Fprintf(out, "apps with a big-data slot: %d of %d; big-data slots: %d of %d; apps with processor and memory limits: %d\n",
		withBulk, len(files), bulkSlots, slots, withRes)
	for w, n := range whats {
		fmt.Fprintf(out, "WHAT %s %d\n", w, n)
	}
	t.Logf("apps with a big-data slot: %d of %d", withBulk, len(files))
}
