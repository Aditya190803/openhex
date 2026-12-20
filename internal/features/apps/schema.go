package apps

// Turning a TrueNAS app's question schema (questions.yaml, as returned by
// catalog.get_app_details) into a short, friendly install form, and turning
// the answers back into the `values` that app.create expects.
//
// TrueNAS fills in every default itself (app.schema.normalize_and_validate_values),
// so the values we send hold only what the person changed, required answers,
// generated secrets and the storage choices.

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"path"
	"regexp"
	"sort"
	"strings"
)

// Question is one entry of a questions.yaml schema.
type Question struct {
	Variable    string  `json:"variable"`
	Label       string  `json:"label"`
	Description string  `json:"description"`
	Group       string  `json:"group"`
	Schema      QSchema `json:"schema"`
}

// QSchema is the schema part of a question.
type QSchema struct {
	Type            string          `json:"type"`
	Default         json.RawMessage `json:"default"`
	Required        bool            `json:"required"`
	Private         bool            `json:"private"`
	Hidden          bool            `json:"hidden"`
	Immutable       bool            `json:"immutable"`
	Null            bool            `json:"null"`
	Enum            []EnumItem      `json:"enum"`
	Attrs           []Question      `json:"attrs"`
	Items           []Question      `json:"items"`
	ShowIf          [][]any         `json:"show_if"`
	Min             *float64        `json:"min"`
	Max             *float64        `json:"max"`
	MinLength       *int            `json:"min_length"`
	MaxLength       *int            `json:"max_length"`
	ValidChars      string          `json:"valid_chars"`
	ValidCharsError string          `json:"valid_chars_error"`
	Ref             []string        `json:"$ref"`
}

// EnumItem is one allowed value.
type EnumItem struct {
	Value       any    `json:"value"`
	Description string `json:"description"`
}

// Schema is the "schema" of one app version: groups and questions.
type Schema struct {
	Groups []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	} `json:"groups"`
	Questions []Question `json:"questions"`
}

func (s QSchema) hasDefault() bool {
	return len(s.Default) > 0 && string(s.Default) != "null"
}

func (s QSchema) defaultValue() any {
	if len(s.Default) == 0 {
		return nil
	}
	var v any
	if json.Unmarshal(s.Default, &v) != nil {
		return nil
	}
	return v
}

func (s QSchema) hasRef(name string) bool {
	for _, r := range s.Ref {
		if r == name {
			return true
		}
	}
	return false
}

// ---- form ----

// Form is what the install page shows.
type Form struct {
	// Main are the questions people must answer (required with no default)
	// plus a few optional ones that matter, such as sign-in tokens.
	Main []Field `json:"main"`
	// Advanced holds every other simple setting, grouped like TrueNAS groups them.
	Advanced []FieldGroup `json:"advanced"`
	// Storage lists the places the app keeps its files.
	Storage []StorageSlot `json:"storage"`
	// ExtraStorage is the path of the "additional storage" list, if the app has one.
	ExtraStorage string `json:"extra_storage,omitempty"`
	// Defaults holds the schema defaults of settings that are not form
	// fields (lists of dicts, for example) but that show_if conditions use.
	Defaults map[string]any `json:"defaults,omitempty"`
}

// FieldGroup is a titled set of advanced fields.
type FieldGroup struct {
	Title  string  `json:"title"`
	Fields []Field `json:"fields"`
}

// Field is one input of the install form.
type Field struct {
	Path     string   `json:"path"` // dotted values path, e.g. "tailscale.auth_key"
	Label    string   `json:"label"`
	Help     string   `json:"help,omitempty"`
	Kind     string   `json:"kind"` // text, password, number, toggle, select, list
	Required bool     `json:"required"`
	Default  any      `json:"default"`
	Options  []Option `json:"options,omitempty"`
	Min      *float64 `json:"min,omitempty"`
	Max      *float64 `json:"max,omitempty"`
	MinLen   *int     `json:"min_length,omitempty"`
	MaxLen   *int     `json:"max_length,omitempty"`
	Pattern  string   `json:"pattern,omitempty"`
	PatErr   string   `json:"pattern_error,omitempty"`
	// AutoSecret: left empty, a strong random value is made at install time.
	AutoSecret bool   `json:"auto_secret,omitempty"`
	ShowIf     []Cond `json:"show_if,omitempty"`
	Ref        string `json:"ref,omitempty"` // "timezone", "certificate", ...
	Nullable   bool   `json:"nullable,omitempty"`
	// Auto says what OpenHex fills in when the person leaves it (see autofill.go).
	Auto string `json:"auto,omitempty"`
	// Filled: Default is a value OpenHex filled in for this NAS (an address,
	// a user name), not the app's own default.
	Filled bool `json:"filled,omitempty"`

	schemaDefault any
	itemKind      string
	spec          secretSpec // how to make up an automatic secret
	keep          bool       // a made-up value the person needs later
}

// Option is one choice of a select.
type Option struct {
	Value any    `json:"value"`
	Label string `json:"label"`
}

// Cond is a show_if condition with the field path made absolute.
type Cond struct {
	Path  string `json:"path"`
	Op    string `json:"op"`
	Value any    `json:"value"`
}

// StorageSlot is one place where an app keeps files (an ix_volume / host_path choice).
type StorageSlot struct {
	Path  string `json:"path"` // e.g. "storage.config"
	Key   string `json:"key"`  // e.g. "config"
	Label string `json:"label"`
	Help  string `json:"help,omitempty"`
	// DefaultMode is "new" (OpenHex makes a folder) or "keep" (leave the app's own
	// default, such as temporary space).
	DefaultMode string `json:"default_mode"`
	// KeepLabel explains what "keep" means for this slot.
	KeepLabel       string `json:"keep_label,omitempty"`
	AutoPermissions bool   `json:"auto_permissions,omitempty"`
	ShowIf          []Cond `json:"show_if,omitempty"`
	// Bulk: the slot holds the person's own files (photos, documents,
	// downloads...), What says which in a word or two (see bulk.go). Other
	// slots hold the app's own small data and stay on the app's drive.
	Bulk bool   `json:"bulk,omitempty"`
	What string `json:"what,omitempty"`
}

var tagRE = regexp.MustCompile(`<[^>]*>`)

// plainText turns schema descriptions (which use </br> and some HTML) into text.
func plainText(s string) string {
	s = strings.NewReplacer("</br>", "\n", "<br>", "\n", "<br/>", "\n", "<br />", "\n").Replace(s)
	s = tagRE.ReplaceAllString(s, "")
	lines := strings.Split(s, "\n")
	out := lines[:0]
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func groupTitle(g string) string {
	g = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(g), " Configuration"))
	if g == "" {
		return "Other settings"
	}
	return g
}

// isStorageDict reports whether a dict question is a storage choice
// (a "type" enum with ix_volume or host_path, and matching config dicts).
func isStorageDict(attrs []Question) bool {
	var typ *Question
	cfg := false
	for i := range attrs {
		switch attrs[i].Variable {
		case "type":
			typ = &attrs[i]
		case "ix_volume_config", "host_path_config":
			cfg = true
		}
	}
	if typ == nil || !cfg {
		return false
	}
	for _, e := range typ.Schema.Enum {
		if e.Value == "host_path" {
			return true
		}
	}
	return false
}

func findAttr(attrs []Question, name string) *Question {
	for i := range attrs {
		if attrs[i].Variable == name {
			return &attrs[i]
		}
	}
	return nil
}

// secretNameRE matches values TrueNAS apps use for passwords they make up
// themselves. Keys issued by other services (auth keys, claim tokens) do not match.
var secretNameRE = regexp.MustCompile(`(?i)(password|passwd|secret|admin_token|jwt)`)
var externalKeyRE = regexp.MustCompile(`(?i)(auth_?key|api_?key|claim|token)`)

// importantOptional reports optional fields worth showing up front: sign-in
// keys and tokens from other services, which people usually want to set.
func importantOptional(q Question) bool {
	return q.Schema.Private && q.Schema.Type == "string" && externalKeyRE.MatchString(q.Variable)
}

// BuildForm turns a schema into a Form.
func BuildForm(s Schema) Form {
	f := Form{Main: []Field{}, Advanced: []FieldGroup{}, Storage: []StorageSlot{}}
	groups := map[string]*FieldGroup{}
	var order []string
	add := func(group string, fl Field) {
		t := groupTitle(group)
		g, ok := groups[t]
		if !ok {
			g = &FieldGroup{Title: t}
			groups[t] = g
			order = append(order, t)
		}
		g.Fields = append(g.Fields, fl)
	}
	b := &builder{form: &f, add: add, all: map[string]any{}}
	b.walk(s.Questions, "", "", "", nil, true)
	// A password next to a user name the person is asked for belongs to that
	// account somewhere else (an MQTT server, a MyJDownloader account): ask it too.
	for i := range f.Main {
		fl := &f.Main[i]
		if fl.Auto != AutoSecret || !regexp.MustCompile(`(?i)(pass|secret)`).MatchString(lastSeg(fl.Path)) {
			continue
		}
		dir := fl.Path[:strings.LastIndex(fl.Path, ".")+1]
		for _, o := range f.Main {
			if o.Path != fl.Path && strings.HasPrefix(o.Path, dir) && !strings.Contains(o.Path[len(dir):], ".") &&
				regexp.MustCompile(`(?i)(access_key|root_user)$`).MatchString(lastSeg(o.Path)) {
				fl.keep = true // the secret half of S3 credentials
			}
			if o.Path != fl.Path && strings.HasPrefix(o.Path, dir) && !strings.Contains(o.Path[len(dir):], ".") &&
				o.Auto == "" && o.Required && isEmpty(o.Default) && regexp.MustCompile(`(?i)(user(name)?|login|email|account)$`).MatchString(lastSeg(o.Path)) {
				fl.Auto, fl.AutoSecret = "", false
			}
		}
	}
	// Conditions on settings that are not fields use the schema's defaults.
	known := map[string]bool{}
	for _, fl := range f.allFields() {
		known[fl.Path] = true
	}
	var conds []Cond
	for _, fl := range f.allFields() {
		conds = append(conds, fl.ShowIf...)
	}
	for _, sl := range f.Storage {
		conds = append(conds, sl.ShowIf...)
	}
	for _, c := range conds {
		if v, ok := b.all[c.Path]; ok && !known[c.Path] {
			if f.Defaults == nil {
				f.Defaults = map[string]any{}
			}
			f.Defaults[c.Path] = v
		}
	}
	for _, t := range order {
		if len(groups[t].Fields) > 0 {
			f.Advanced = append(f.Advanced, *groups[t])
		}
	}
	return f
}

type builder struct {
	form *Form
	add  func(group string, fl Field)
	all  map[string]any // schema defaults by path, of every question
}

// walk visits questions under prefix. parentLabel is the nearest non-empty
// dict label; conds are inherited show_if conditions; visible tells whether
// the parent is shown with default values.
func (b *builder) walk(qs []Question, prefix, group, parentLabel string, conds []Cond, visible bool) {
	defaults := map[string]any{}
	for _, q := range qs {
		if q.Schema.hasDefault() {
			defaults[q.Variable] = q.Schema.defaultValue()
		}
	}
	for _, q := range qs {
		g := q.Group
		if g == "" {
			g = group
		}
		p := q.Variable
		if prefix != "" {
			p = prefix + "." + q.Variable
		}
		if q.Schema.hasDefault() {
			b.all[p] = q.Schema.defaultValue()
		}
		myConds := append([]Cond{}, conds...)
		vis := visible
		for _, c := range q.Schema.ShowIf {
			if len(c) != 3 {
				continue
			}
			name, _ := c[0].(string)
			op, _ := c[1].(string)
			cp := name
			if prefix != "" {
				cp = prefix + "." + name
			}
			myConds = append(myConds, Cond{Path: cp, Op: op, Value: c[2]})
			if !evalCond(defaults[name], op, c[2]) {
				vis = false
			}
		}
		if q.Schema.Hidden {
			continue
		}
		label := strings.TrimSpace(q.Label)
		switch q.Schema.Type {
		case "dict":
			if isStorageDict(q.Schema.Attrs) {
				b.storage(q, p, myConds, vis)
				continue
			}
			if q.Schema.hasRef("normalize/acl") {
				continue
			}
			pl := parentLabel
			if label != "" {
				pl = label
			}
			b.walk(q.Schema.Attrs, p, g, pl, myConds, vis)
			continue
		case "list":
			if q.Variable == "additional_storage" && b.form.ExtraStorage == "" && strings.HasPrefix(p, "storage") {
				b.form.ExtraStorage = p
				continue
			}
			if len(q.Schema.Items) == 1 && isSimple(q.Schema.Items[0].Schema.Type) && len(q.Schema.Items[0].Schema.Enum) == 0 {
				fl := b.field(q, p, parentLabel, myConds)
				fl.Kind = "list"
				fl.itemKind = q.Schema.Items[0].Schema.Type
				if vis {
					b.add(g, fl)
				}
			}
			continue
		}
		if !isSimple(q.Schema.Type) {
			continue
		}
		fl := b.field(q, p, parentLabel, myConds)
		needs := q.Schema.Required && isEmpty(q.Schema.defaultValue()) && q.Schema.Type != "boolean" && len(q.Schema.Enum) == 0
		switch {
		case !vis && len(myConds) == 0:
			continue
		case (needs || importantOptional(q)) && vis:
			if needs && fl.Kind == "text" && strings.HasSuffix(q.Variable, "admin_user") {
				fl.Default = "admin"
			}
			if needs {
				fl.Auto = classify(q, &fl)
				// Only values OpenHex knows how to make up are generated.
				fl.AutoSecret = fl.Auto == AutoSecret
				if fl.Auto != "" && fl.Auto != AutoSecret && fl.Kind == "password" {
					fl.Kind = "text" // an address or a user name is not a secret
				}
			}
			b.form.Main = append(b.form.Main, fl)
		default:
			b.add(g, fl)
		}
	}
}

func isSimple(t string) bool {
	switch t {
	case "string", "text", "int", "boolean", "path", "hostpath", "ipaddr", "uri", "cron":
		return true
	}
	return false
}

func isEmpty(v any) bool {
	if v == nil {
		return true
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s) == ""
	}
	return false
}

func (b *builder) field(q Question, p, parentLabel string, conds []Cond) Field {
	s := q.Schema
	label := strings.TrimSpace(q.Label)
	if label == "" {
		label = humanize(q.Variable)
	}
	if parentLabel != "" && !strings.Contains(strings.ToLower(label), strings.ToLower(parentLabel)) &&
		!strings.HasPrefix(strings.ToLower(parentLabel), "configuration") {
		label = parentLabel + ": " + label
	}
	fl := Field{Path: p, Label: label, Help: plainText(q.Description), Required: s.Required,
		Default: s.defaultValue(), schemaDefault: s.defaultValue(), Min: s.Min, Max: s.Max,
		MinLen: s.MinLength, MaxLen: s.MaxLength, Pattern: strings.TrimSpace(s.ValidChars),
		PatErr: plainText(s.ValidCharsError), ShowIf: conds, Nullable: s.Null, keep: keepAfter(q, p)}
	for _, r := range s.Ref {
		if strings.HasPrefix(r, "definitions/") {
			fl.Ref = strings.TrimPrefix(r, "definitions/")
		}
	}
	switch {
	case len(s.Enum) > 0:
		fl.Kind = "select"
		for _, e := range s.Enum {
			l := strings.TrimSpace(e.Description)
			if l == "" {
				l = fmt.Sprint(e.Value)
			}
			fl.Options = append(fl.Options, Option{Value: e.Value, Label: l})
			if fl.Default == nil && e.Value == "" {
				fl.Default = "" // "leave blank to disable"
			}
		}
	case s.Type == "boolean":
		fl.Kind = "toggle"
		if fl.Default == nil {
			fl.Default = false
		}
	case s.Type == "int":
		fl.Kind = "number"
	case s.Private:
		fl.Kind = "password"
		fl.AutoSecret = s.Type == "string" && secretNameRE.MatchString(q.Variable) && !externalKeyRE.MatchString(q.Variable)
	default:
		fl.Kind = "text"
	}
	return fl
}

func humanize(v string) string {
	v = strings.ReplaceAll(v, "_", " ")
	if v == "" {
		return v
	}
	return strings.ToUpper(v[:1]) + v[1:]
}

func (b *builder) storage(q Question, p string, conds []Cond, visible bool) {
	if !visible && len(conds) == 0 {
		return
	}
	attrs := q.Schema.Attrs
	typ := findAttr(attrs, "type")
	def, _ := typ.Schema.defaultValue().(string)
	key := q.Variable
	slot := StorageSlot{Path: p, Key: key, Label: strings.TrimSpace(q.Label), Help: plainText(q.Description), ShowIf: conds}
	if slot.Label == "" {
		slot.Label = humanize(key)
	}
	if hp := findAttr(attrs, "host_path_config"); hp != nil && findAttr(hp.Schema.Attrs, "auto_permissions") != nil {
		slot.AutoPermissions = true
	}
	switch def {
	case "ix_volume", "host_path", "":
		slot.DefaultMode = "new"
	default:
		slot.DefaultMode = "keep"
		for _, e := range typ.Schema.Enum {
			if e.Value == def {
				slot.KeepLabel = keepLabel(def, e.Description)
			}
		}
	}
	b.form.Storage = append(b.form.Storage, slot)
}

func keepLabel(kind, desc string) string {
	switch kind {
	case "temporary":
		return "Temporary space (emptied when the app is reinstalled)"
	case "tmpfs":
		return "Memory only (emptied when the app restarts)"
	}
	if desc != "" {
		return desc
	}
	return "The app's own default"
}

// ---- show_if ----

func evalCond(got any, op string, want any) bool {
	eq := jsonEqual(got, want)
	switch op {
	case "=":
		return eq
	case "!=":
		return !eq
	case "in", "nin":
		list, _ := want.([]any)
		in := false
		for _, w := range list {
			if jsonEqual(got, w) {
				in = true
			}
		}
		return in == (op == "in")
	}
	return true
}

func jsonEqual(a, b any) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

// ---- values ----

// Secret is a value OpenHex generated. Show it once; never log it.
type Secret struct {
	Path  string `json:"path"`
	Label string `json:"label"`
	Value string `json:"value"`
	// Kind is "user" for a user name OpenHex filled in, else "secret".
	Kind string `json:"kind"`
}

// FieldError ties a message to a form field.
type FieldError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// effective starts the values show_if looks at: the defaults of settings
// that are not fields, then every field's default.
func (f Form) effective() map[string]any {
	eff := map[string]any{}
	for k, v := range f.Defaults {
		eff[k] = v
	}
	for _, fl := range f.allFields() {
		eff[fl.Path] = fl.Default
	}
	return eff
}

func (f Form) allFields() []Field {
	out := append([]Field{}, f.Main...)
	for _, g := range f.Advanced {
		out = append(out, g.Fields...)
	}
	return out
}

// FieldByPath finds a field of the form, or nil.
func (f *Form) FieldByPath(p string) *Field {
	for i := range f.Main {
		if f.Main[i].Path == p {
			return &f.Main[i]
		}
	}
	for g := range f.Advanced {
		for i := range f.Advanced[g].Fields {
			if f.Advanced[g].Fields[i].Path == p {
				return &f.Advanced[g].Fields[i]
			}
		}
	}
	return nil
}

// SetDefault changes the default the form shows (and sends) for a field,
// for example the system time zone. It does nothing for unknown fields.
func (f *Form) SetDefault(p string, v any) {
	if fl := f.FieldByPath(p); fl != nil {
		fl.Default = v
	}
}

// BuildValues checks the answers (keyed by field path) and returns the
// nested values for app.create, the sign-in details to show once (generated
// passwords and keys the person needs later, and the user name OpenHex
// filled in next to them), and field errors. Passwords the app only uses
// between its own parts are made up too but not returned: TrueNAS keeps them
// in the app's settings. Unknown keys are ignored. Fields hidden by show_if are not sent.
func BuildValues(f Form, answers map[string]any) (map[string]any, []Secret, []FieldError) {
	values := map[string]any{}
	var secrets, users []Secret
	var errs []FieldError
	fields := f.allFields()
	// Effective values first, so show_if can look at them.
	eff := f.effective()
	for _, fl := range fields {
		eff[fl.Path] = fl.Default
		if v, ok := answers[fl.Path]; ok && v != nil {
			eff[fl.Path] = v
		}
	}
	for _, fl := range fields {
		if !shown(fl.ShowIf, eff) {
			continue
		}
		raw, given := answers[fl.Path]
		if !given || raw == nil {
			raw = fl.Default
		}
		v, msg := normalize(fl, raw)
		if msg != "" {
			errs = append(errs, FieldError{Path: fl.Path, Message: fl.Label + ": " + msg})
			continue
		}
		if isEmpty(v) && fl.Required && fl.Kind != "toggle" && !emptyChoice(fl) {
			if fl.AutoSecret {
				v = generateSecret(fl)
				if fl.keep {
					secrets = append(secrets, Secret{Path: fl.Path, Label: fl.Label, Value: v.(string), Kind: "secret"})
				}
			} else {
				errs = append(errs, FieldError{Path: fl.Path, Message: fl.Label + ": fill this in."})
				continue
			}
		}
		if isEmpty(v) && !fl.Required && isEmpty(fl.schemaDefault) {
			continue
		}
		if fl.Auto == AutoUser && fl.Filled && jsonEqual(v, fl.Default) {
			if s, ok := v.(string); ok {
				users = append(users, Secret{Path: fl.Path, Label: fl.Label, Value: s, Kind: "user"})
			}
		}
		if jsonEqual(v, fl.schemaDefault) {
			continue // TrueNAS fills in its own defaults
		}
		setPath(values, fl.Path, v)
	}
	sort.Slice(errs, func(i, j int) bool { return errs[i].Path < errs[j].Path })
	if len(secrets) > 0 {
		secrets = append(users, secrets...)
	}
	return values, secrets, errs
}

func shown(conds []Cond, eff map[string]any) bool {
	for _, c := range conds {
		if !evalCond(eff[c.Path], c.Op, c.Value) {
			return false
		}
	}
	return true
}

// normalize converts one answer to the type the schema wants and checks it.
func normalize(fl Field, raw any) (any, string) {
	switch fl.Kind {
	case "toggle":
		switch v := raw.(type) {
		case bool:
			return v, ""
		case string:
			return v == "true" || v == "on", ""
		}
		return false, ""
	case "number":
		var n float64
		switch v := raw.(type) {
		case nil:
			return nil, ""
		case float64:
			n = v
		case int:
			n = float64(v)
		case string:
			if strings.TrimSpace(v) == "" {
				return nil, ""
			}
			if _, err := fmt.Sscanf(strings.TrimSpace(v), "%g", &n); err != nil {
				return nil, "enter a number."
			}
		default:
			return nil, "enter a number."
		}
		if n != float64(int64(n)) {
			return nil, "enter a whole number."
		}
		if fl.Min != nil && n < *fl.Min {
			return nil, fmt.Sprintf("use %g or more.", *fl.Min)
		}
		if fl.Max != nil && n > *fl.Max {
			return nil, fmt.Sprintf("use %g or less.", *fl.Max)
		}
		return int64(n), ""
	case "select":
		for _, o := range fl.Options {
			if jsonEqual(o.Value, raw) || fmt.Sprint(o.Value) == fmt.Sprint(raw) {
				return o.Value, ""
			}
		}
		return nil, "pick one of the choices."
	case "list":
		var items []any
		switch v := raw.(type) {
		case []any:
			items = v
		case string:
			for _, l := range strings.Split(v, "\n") {
				if l = strings.TrimSpace(l); l != "" {
					items = append(items, l)
				}
			}
		case nil:
		default:
			return nil, "enter one item per line."
		}
		out := []any{}
		for _, it := range items {
			if s := strings.TrimSpace(fmt.Sprint(it)); s != "" {
				if fl.itemKind == "int" {
					var n int64
					if _, err := fmt.Sscanf(s, "%d", &n); err != nil {
						return nil, fmt.Sprintf("%q is not a whole number.", s)
					}
					out = append(out, n)
				} else {
					out = append(out, s)
				}
			}
		}
		return out, ""
	}
	s, ok := raw.(string)
	if !ok {
		if raw == nil {
			return "", ""
		}
		s = fmt.Sprint(raw)
	}
	if fl.Kind != "password" {
		s = strings.TrimSpace(s)
	}
	if s == "" {
		return "", ""
	}
	if fl.MinLen != nil && len(s) < *fl.MinLen {
		return nil, fmt.Sprintf("use at least %d characters.", *fl.MinLen)
	}
	if fl.MaxLen != nil && len(s) > *fl.MaxLen {
		return nil, fmt.Sprintf("use at most %d characters.", *fl.MaxLen)
	}
	if fl.Pattern != "" {
		if re, err := regexp.Compile(fl.Pattern); err == nil && !re.MatchString(s) {
			if fl.PatErr != "" {
				return nil, fl.PatErr
			}
			return nil, "that is not in the expected format."
		}
	}
	return s, ""
}

// setPath sets a dotted path in a nested map.
func setPath(m map[string]any, p string, v any) {
	parts := strings.Split(p, ".")
	cur := m
	for _, k := range parts[:len(parts)-1] {
		next, ok := cur[k].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[k] = next
		}
		cur = next
	}
	cur[parts[len(parts)-1]] = v
}

// GetPath reads a dotted path from nested maps.
func GetPath(m map[string]any, p string) any {
	var cur any = m
	for _, k := range strings.Split(p, ".") {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = mm[k]
	}
	return cur
}

const secretChars = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"

// RandomSecret returns n random letters and digits (no look-alikes, nothing
// that needs escaping in a database address).
func RandomSecret(n int) string {
	b := make([]byte, n)
	max := big.NewInt(int64(len(secretChars)))
	for i := range b {
		x, err := rand.Int(rand.Reader, max)
		if err != nil {
			panic(err)
		}
		b[i] = secretChars[x.Int64()]
	}
	return string(b)
}

// ---- app names ----

var appNameRE = regexp.MustCompile(`^[a-z]([-a-z0-9]*[a-z0-9])?$`)

// ValidateAppName checks a new app's name the way TrueNAS does and explains
// the problem in plain words. It returns "" when the name is fine.
func ValidateAppName(name string) string {
	switch {
	case name == "":
		return "Give the app a name."
	case len(name) > 40:
		return "Keep the name to 40 characters or fewer."
	case name[0] < 'a' || name[0] > 'z':
		return "Start the name with a lowercase letter."
	case strings.HasSuffix(name, "-"):
		return "The name cannot end with a hyphen."
	case !appNameRE.MatchString(name):
		return "Use only lowercase letters, numbers and hyphens (-), with no spaces."
	}
	return ""
}

// SuggestName picks a free app name based on want: want, want-2, want-3...
func SuggestName(want string, taken map[string]bool) string {
	base := strings.ToLower(want)
	base = regexp.MustCompile(`[^a-z0-9-]+`).ReplaceAllString(base, "-")
	base = strings.Trim(base, "-")
	if base == "" || base[0] < 'a' || base[0] > 'z' {
		base = "app-" + base
		base = strings.Trim(base, "-")
	}
	if len(base) > 36 {
		base = strings.Trim(base[:36], "-")
	}
	if !taken[base] {
		return base
	}
	for i := 2; ; i++ {
		n := fmt.Sprintf("%s-%d", base, i)
		if !taken[n] {
			return n
		}
	}
}

// ---- storage ----

// StorageChoice is what the person picked for one storage slot.
type StorageChoice struct {
	// Mode is "new" (make a folder for it), "existing" (use a shared folder) or "keep".
	Mode string `json:"mode"`
	// Path is the shared folder's path (/mnt/pool/name) for "existing".
	Path string `json:"path"`
	// Pool is where a "new" folder goes; "" means the app's own pool.
	Pool string `json:"pool,omitempty"`
}

// ExtraFolder maps a shared folder into the app.
type ExtraFolder struct {
	Path      string `json:"path"`
	MountPath string `json:"mount_path"`
	ReadOnly  bool   `json:"read_only"`
}

// StoragePlan is the result of PlanStorage.
type StoragePlan struct {
	// Datasets to create (each parent before its children), e.g.
	// ["tank/jellyfin", "tank/jellyfin/config"]; an app whose files go on two
	// pools gets a parent on each.
	Datasets []string `json:"datasets"`
	// Folders the app will use, for showing people where things went.
	Folders []PlannedFolder `json:"folders"`
}

// PlannedFolder describes where one slot's files go.
type PlannedFolder struct {
	Label string `json:"label"`
	Path  string `json:"path"`
	New   bool   `json:"new"`
}

// AppFolderDataset is the dataset OpenHex makes for an app's own folders.
func AppFolderDataset(pool, app string) string { return pool + "/" + app }

var mountPathRE = regexp.MustCompile(`^/[A-Za-z0-9._/ -]*$`)

// PlanStorage applies storage choices to values (in place) and returns the
// datasets OpenHex must create. shared lists the shared-folder paths people may
// pick (/mnt/...). Slots hidden by show_if are left alone.
func PlanStorage(f Form, values map[string]any, pool, app string, choices map[string]StorageChoice, extras []ExtraFolder, shared []string) (StoragePlan, []FieldError) {
	plan := StoragePlan{Datasets: []string{}, Folders: []PlannedFolder{}}
	var errs []FieldError
	ok := map[string]bool{}
	for _, s := range shared {
		ok[path.Clean(s)] = true
	}
	parents := map[string]bool{}
	eff := f.effective()
	for _, fl := range f.allFields() {
		eff[fl.Path] = fl.Default
		if v := GetPath(values, fl.Path); v != nil {
			eff[fl.Path] = v
		}
	}
	for _, slot := range f.Storage {
		if !shown(slot.ShowIf, eff) {
			continue
		}
		ch, given := choices[slot.Path]
		mode := ch.Mode
		if !given || mode == "" {
			mode = slot.DefaultMode
		}
		switch mode {
		case "keep":
			plan.Folders = append(plan.Folders, PlannedFolder{Label: slot.Label, Path: ""})
		case "new":
			on := pool
			if ch.Pool != "" {
				on = ch.Pool
			}
			parent := AppFolderDataset(on, app)
			if !parents[parent] {
				parents[parent] = true
				plan.Datasets = append(plan.Datasets, parent)
			}
			ds := parent + "/" + slot.Key
			plan.Datasets = append(plan.Datasets, ds)
			hp := map[string]any{"acl_enable": false, "path": "/mnt/" + ds}
			if slot.AutoPermissions {
				hp["auto_permissions"] = true
			}
			setPath(values, slot.Path, map[string]any{"type": "host_path", "host_path_config": hp})
			plan.Folders = append(plan.Folders, PlannedFolder{Label: slot.Label, Path: "/mnt/" + ds, New: true})
		case "existing":
			p := path.Clean(ch.Path)
			if !ok[p] {
				errs = append(errs, FieldError{Path: slot.Path, Message: slot.Label + ": pick one of your shared folders."})
				continue
			}
			setPath(values, slot.Path, map[string]any{"type": "host_path",
				"host_path_config": map[string]any{"acl_enable": false, "path": p}})
			plan.Folders = append(plan.Folders, PlannedFolder{Label: slot.Label, Path: p})
		default:
			errs = append(errs, FieldError{Path: slot.Path, Message: slot.Label + ": choose where it keeps its files."})
		}
	}
	if len(extras) > 0 {
		if f.ExtraStorage == "" {
			errs = append(errs, FieldError{Path: "extra_storage", Message: "This app cannot be given extra folders."})
		} else {
			list := []any{}
			seen := map[string]bool{}
			for _, e := range extras {
				p := path.Clean(e.Path)
				mp := path.Clean(strings.TrimSpace(e.MountPath))
				if !ok[p] {
					errs = append(errs, FieldError{Path: "extra_storage", Message: fmt.Sprintf("%s is not one of your shared folders.", e.Path)})
					continue
				}
				if mp == "." || mp == "/" || !mountPathRE.MatchString(mp) {
					errs = append(errs, FieldError{Path: "extra_storage", Message: fmt.Sprintf("Where %s appears inside the app must be a path like /media/%s.", path.Base(p), path.Base(p))})
					continue
				}
				if seen[mp] {
					errs = append(errs, FieldError{Path: "extra_storage", Message: fmt.Sprintf("Two folders would appear at %s inside the app. Give each its own place.", mp)})
					continue
				}
				seen[mp] = true
				list = append(list, map[string]any{"type": "host_path", "read_only": e.ReadOnly, "mount_path": mp,
					"host_path_config": map[string]any{"acl_enable": false, "path": p}})
				plan.Folders = append(plan.Folders, PlannedFolder{Label: "Shared folder at " + mp, Path: p})
			}
			setPath(values, f.ExtraStorage, list)
		}
	}
	return plan, errs
}
