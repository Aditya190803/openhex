package fake

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Query applies TrueNAS-style query-filters and query-options to a slice of
// items (anything that encodes to a JSON array of objects).
//
// Supported filters: [field, op, value] with op one of = != > >= < <= in nin
// ^ (starts with) $ (ends with) ~ (regex) rin (list field contains value),
// and ["OR", [filter, ...]]. Fields may be dotted ("topology.data").
// Supported options: get, limit, offset, order_by (prefix "-" to reverse), select.
func Query(items any, filters []any, opts map[string]any) (any, error) {
	raw, err := json.Marshal(items)
	if err != nil {
		return nil, err
	}
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, r := range rows {
		ok, err := matchAll(r, filters)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, r)
		}
	}
	if ob, ok := opts["order_by"].([]any); ok {
		for i := len(ob) - 1; i >= 0; i-- {
			f, _ := ob[i].(string)
			desc := strings.HasPrefix(f, "-")
			f = strings.TrimPrefix(f, "-")
			sort.SliceStable(out, func(a, b int) bool {
				less := fmt.Sprint(lookup(out[a], f)) < fmt.Sprint(lookup(out[b], f))
				if desc {
					return !less && fmt.Sprint(lookup(out[a], f)) != fmt.Sprint(lookup(out[b], f))
				}
				return less
			})
		}
	}
	if off, ok := opts["offset"].(float64); ok && int(off) < len(out) {
		out = out[int(off):]
	}
	if lim, ok := opts["limit"].(float64); ok && lim > 0 && int(lim) < len(out) {
		out = out[:int(lim)]
	}
	if sel, ok := opts["select"].([]any); ok && len(sel) > 0 {
		for i, r := range out {
			n := map[string]any{}
			for _, f := range sel {
				if fs, ok := f.(string); ok {
					n[fs] = lookup(r, fs)
				}
			}
			out[i] = n
		}
	}
	if g, _ := opts["get"].(bool); g {
		if len(out) == 0 {
			return nil, Errorf("Object not found")
		}
		return out[0], nil
	}
	return out, nil
}

func matchAll(r map[string]any, filters []any) (bool, error) {
	for _, f := range filters {
		ok, err := match(r, f)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

func match(r map[string]any, f any) (bool, error) {
	fl, ok := f.([]any)
	if !ok {
		return false, Errorf("bad filter %v", f)
	}
	if len(fl) == 2 && fl[0] == "OR" {
		subs, _ := fl[1].([]any)
		for _, s := range subs {
			ok, err := match(r, s)
			if err != nil {
				return false, err
			}
			if ok {
				return true, nil
			}
		}
		return false, nil
	}
	if len(fl) != 3 {
		return false, Errorf("bad filter %v", f)
	}
	field, _ := fl[0].(string)
	op, _ := fl[1].(string)
	want := fl[2]
	got := lookup(r, field)
	switch op {
	case "=":
		return equal(got, want), nil
	case "!=":
		return !equal(got, want), nil
	case ">", ">=", "<", "<=":
		g, ok1 := got.(float64)
		w, ok2 := want.(float64)
		if !ok1 || !ok2 {
			return false, nil
		}
		switch op {
		case ">":
			return g > w, nil
		case ">=":
			return g >= w, nil
		case "<":
			return g < w, nil
		}
		return g <= w, nil
	case "in", "nin":
		list, _ := want.([]any)
		in := false
		for _, w := range list {
			if equal(got, w) {
				in = true
			}
		}
		return in == (op == "in"), nil
	case "rin", "rnin":
		list, _ := got.([]any)
		in := false
		for _, g := range list {
			if equal(g, want) {
				in = true
			}
		}
		return in == (op == "rin"), nil
	case "^":
		return strings.HasPrefix(fmt.Sprint(got), fmt.Sprint(want)), nil
	case "$":
		return strings.HasSuffix(fmt.Sprint(got), fmt.Sprint(want)), nil
	case "~":
		re, err := regexp.Compile(fmt.Sprint(want))
		if err != nil {
			return false, Errorf("bad regex")
		}
		return re.MatchString(fmt.Sprint(got)), nil
	}
	return false, Errorf("unsupported filter operator %q", op)
}

func equal(a, b any) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

func lookup(r map[string]any, field string) any {
	var cur any = r
	for _, part := range strings.Split(field, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[part]
	}
	return cur
}
