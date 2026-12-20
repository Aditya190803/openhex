package shares

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ---- what TrueNAS sends ----

type tnShare struct {
	ID       int    `json:"id"`
	Purpose  string `json:"purpose"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Enabled  bool   `json:"enabled"`
	Comment  string `json:"comment"`
	Readonly bool   `json:"readonly"`
	Locked   *bool  `json:"locked"`
	// Older TrueNAS versions (before purposes) mark Time Machine shares here.
	Timemachine bool `json:"timemachine"`
}

// prop is a pool.dataset.query property such as {"parsed": 123, "value": "123B"}.
type prop struct {
	Parsed json.RawMessage `json:"parsed"`
	Value  any             `json:"value"`
}

func (p *prop) int() int64 {
	if p == nil || len(p.Parsed) == 0 || string(p.Parsed) == "null" {
		return 0
	}
	var f float64
	if json.Unmarshal(p.Parsed, &f) == nil {
		return int64(f)
	}
	var s string
	if json.Unmarshal(p.Parsed, &s) == nil {
		n, _ := strconv.ParseInt(s, 10, 64)
		return n
	}
	return 0
}

func (p *prop) str() string {
	if p == nil {
		return ""
	}
	var s string
	if json.Unmarshal(p.Parsed, &s) == nil {
		return s
	}
	if v, ok := p.Value.(string); ok {
		return v
	}
	return ""
}

type tnDataset struct {
	ID         string  `json:"id"`
	Pool       string  `json:"pool"`
	Type       string  `json:"type"`
	Mountpoint *string `json:"mountpoint"`
	Locked     bool    `json:"locked"`
	Used       *prop   `json:"used"`
	Available  *prop   `json:"available"`
	Quota      *prop   `json:"quota"`
	Comments   *prop   `json:"comments"`
}

func (d tnDataset) mount() string {
	if d.Mountpoint != nil && *d.Mountpoint != "" {
		return *d.Mountpoint
	}
	return "/mnt/" + d.ID
}

type tnACE struct {
	Perm  string  `json:"ae_perm"`
	Type  string  `json:"ae_type"`
	SID   *string `json:"ae_who_sid"`
	WhoID *struct {
		IDType string `json:"id_type"`
		ID     int    `json:"id"`
	} `json:"ae_who_id"`
	WhoStr *string `json:"ae_who_str"`
}

type tnACL struct {
	ShareName string  `json:"share_name"`
	ShareACL  []tnACE `json:"share_acl"`
}

type tnNFS struct {
	ID       int      `json:"id"`
	Path     string   `json:"path"`
	Comment  string   `json:"comment"`
	Networks []string `json:"networks"`
	Hosts    []string `json:"hosts"`
	Ro       bool     `json:"ro"`
	Enabled  bool     `json:"enabled"`
	Mapall   *string  `json:"mapall_user"`
}

type tnUser struct {
	ID       int    `json:"id"`
	UID      int    `json:"uid"`
	Username string `json:"username"`
	FullName string `json:"full_name"`
	SMB      bool   `json:"smb"`
	Builtin  bool   `json:"builtin"`
	Locked   bool   `json:"locked"`
	Local    bool   `json:"local"`
}

type tnPool struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Healthy bool   `json:"healthy"`
	Size    int64  `json:"size"`
	Free    int64  `json:"free"`
}

type tnService struct {
	ID      int    `json:"id"`
	Service string `json:"service"`
	Enable  bool   `json:"enable"`
	State   string `json:"state"`
}

// ---- what the browser gets ----

// Person is someone who may use a shared folder.
type Person struct {
	Name  string `json:"name"`
	Write bool   `json:"write"`
}

// Access says who can use a shared folder.
//
// Mode is "everyone" (anyone with an account on the NAS, Write says whether
// they may change files), "people" (only the listed people) or "custom" (set
// up in TrueNAS in a way OpenHex does not show in detail; Summary says what).
type Access struct {
	Mode    string   `json:"mode"`
	Write   bool     `json:"write"`
	People  []Person `json:"people"`
	Summary []string `json:"summary,omitempty"`
}

// NFSView is the Linux (NFS) export of a shared folder.
type NFSView struct {
	ID       int      `json:"id"`
	Enabled  bool     `json:"enabled"`
	Networks []string `json:"networks"`
	Hosts    []string `json:"hosts"`
	Readonly bool     `json:"readonly"`
	AsUser   string   `json:"as_user"`
}

// Way is one way to connect from a kind of device.
type Way struct {
	Device  string   `json:"device"` // windows, mac, linux, iphone, android
	Title   string   `json:"title"`
	Address []string `json:"address"`
	Steps   []string `json:"steps"`
}

// ShareView is one shared folder as the page shows it.
type ShareView struct {
	ID          int      `json:"id"`
	Name        string   `json:"name"`
	Path        string   `json:"path"`
	Description string   `json:"description"`
	Enabled     bool     `json:"enabled"`
	Readonly    bool     `json:"readonly"`
	TimeMachine bool     `json:"time_machine"`
	Purpose     string   `json:"purpose"`
	Locked      bool     `json:"locked"`
	Pool        string   `json:"pool"`
	Dataset     string   `json:"dataset"`
	OwnFolder   bool     `json:"own_folder"`
	Used        int64    `json:"used"`
	Limit       int64    `json:"limit"`
	Free        int64    `json:"free"`
	Access      Access   `json:"access"`
	NFS         *NFSView `json:"nfs"`
	Connect     []Way    `json:"connect"`
}

// Host is how devices on the network find the NAS.
type Host struct {
	Hostname string   `json:"hostname"`
	Netbios  string   `json:"netbios"`
	IPs      []string `json:"ips"`
}

// ---- rules ----

var shareNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.-]*$`)

// ValidateShareName checks a shared folder name. The same name is used for
// the folder on the pool, so it follows both SMB and ZFS rules. It returns ""
// when the name is fine.
func ValidateShareName(name string) string {
	switch {
	case name == "":
		return "Give the shared folder a name."
	case len(name) > 60:
		return "Keep the name to 60 characters or fewer."
	case strings.TrimSpace(name) != name:
		return "The name cannot start or end with a space."
	case !shareNameRE.MatchString(name):
		return "Start the name with a letter or number and use only letters, numbers, spaces and _ . -"
	case strings.HasSuffix(name, "."):
		return "The name cannot end with a dot."
	}
	switch strings.ToLower(name) {
	case "global", "printers", "homes", "ix-apps", "ix-applications", "home":
		return fmt.Sprintf("%q is reserved. Pick another name.", name)
	}
	if strings.HasPrefix(strings.ToLower(name), "ix-") {
		return "Names starting with ix- are used by TrueNAS. Pick another name."
	}
	return ""
}

const (
	everyoneSID = "S-1-1-0"
	minLimit    = int64(1) << 30 // TrueNAS refuses quotas below 1 GiB
)

// parseACL turns a share access list into the plain Access model.
func parseACL(entries []tnACE) Access {
	if len(entries) == 0 {
		// No list stored means Samba's default: everyone, full access.
		return Access{Mode: "everyone", Write: true, People: []Person{}}
	}
	if len(entries) == 1 && entries[0].SID != nil && *entries[0].SID == everyoneSID && entries[0].Type == "ALLOWED" {
		return Access{Mode: "everyone", Write: entries[0].Perm != "READ", People: []Person{}}
	}
	people := []Person{}
	simple := true
	for _, e := range entries {
		if e.Type != "ALLOWED" || e.WhoID == nil || e.WhoID.IDType != "USER" || e.WhoStr == nil || *e.WhoStr == "" {
			simple = false
			break
		}
		people = append(people, Person{Name: *e.WhoStr, Write: e.Perm != "READ"})
	}
	if simple {
		sort.Slice(people, func(i, j int) bool { return people[i].Name < people[j].Name })
		return Access{Mode: "people", People: people}
	}
	sum := []string{}
	for _, e := range entries {
		who := "Someone OpenHex cannot name"
		switch {
		case e.SID != nil && *e.SID == everyoneSID:
			who = "Everyone"
		case e.WhoStr != nil && *e.WhoStr != "" && e.WhoID != nil && e.WhoID.IDType != "USER":
			who = "Group " + *e.WhoStr
		case e.WhoStr != nil && *e.WhoStr != "":
			who = *e.WhoStr
		}
		what := map[string]string{"FULL": "full control", "CHANGE": "read and change files", "READ": "read only"}[e.Perm]
		if what == "" {
			what = "special permissions"
		}
		if e.Type == "DENIED" {
			sum = append(sum, fmt.Sprintf("%s: blocked (%s)", who, what))
		} else {
			sum = append(sum, fmt.Sprintf("%s: %s", who, what))
		}
	}
	return Access{Mode: "custom", People: []Person{}, Summary: sum}
}

// buildACL turns an Access into sharing.smb.setacl entries. users maps
// usernames to accounts; every named person must exist and be allowed to
// use shared folders.
func buildACL(a Access, users map[string]tnUser) ([]map[string]any, error) {
	perm := func(write bool) string {
		if write {
			return "CHANGE"
		}
		return "READ"
	}
	switch a.Mode {
	case "everyone":
		return []map[string]any{{"ae_who_sid": everyoneSID, "ae_perm": perm(a.Write), "ae_type": "ALLOWED"}}, nil
	case "people":
		if len(a.People) == 0 {
			return nil, fmt.Errorf("Choose at least one person, or let everyone use the folder.")
		}
		out := []map[string]any{}
		seen := map[string]bool{}
		for _, p := range a.People {
			if seen[p.Name] {
				continue
			}
			seen[p.Name] = true
			u, ok := users[p.Name]
			if !ok {
				return nil, fmt.Errorf("There is no account called %q.", p.Name)
			}
			if !u.SMB {
				return nil, fmt.Errorf("%s is not allowed to use shared folders yet. Turn that on for them under People first.", p.Name)
			}
			out = append(out, map[string]any{
				"ae_who_id": map[string]any{"id_type": "USER", "id": u.UID},
				"ae_perm":   perm(p.Write), "ae_type": "ALLOWED",
			})
		}
		return out, nil
	}
	return nil, fmt.Errorf("Choose who can use the folder.")
}

// rawACL copies entries read with getacl so they can be set again (after a rename).
func rawACL(entries []tnACE) []map[string]any {
	out := []map[string]any{}
	for _, e := range entries {
		m := map[string]any{"ae_perm": e.Perm, "ae_type": e.Type}
		switch {
		case e.WhoID != nil:
			m["ae_who_id"] = map[string]any{"id_type": e.WhoID.IDType, "id": e.WhoID.ID}
		case e.SID != nil:
			m["ae_who_sid"] = *e.SID
		default:
			continue
		}
		out = append(out, m)
	}
	return out
}

// datasetFor finds the dataset holding a path (the longest mountpoint that
// is the path or one of its parents).
func datasetFor(p string, all []tnDataset) (tnDataset, bool) {
	best := -1
	for i, d := range all {
		mp := d.mount()
		if p == mp || strings.HasPrefix(p, mp+"/") {
			if best < 0 || len(mp) > len(all[best].mount()) {
				best = i
			}
		}
	}
	if best < 0 {
		return tnDataset{}, false
	}
	return all[best], true
}

// connectWays explains how each kind of device opens a shared folder.
func connectWays(h Host, name string, nfs *NFSView, nfsPath string) []Way {
	host := h.Hostname
	if host == "" {
		host = "truenas"
	}
	win := h.Netbios
	if win == "" {
		win = host
	}
	mdns := host
	if !strings.Contains(host, ".") {
		mdns = host + ".local"
	}
	ip := ""
	if len(h.IPs) > 0 {
		ip = h.IPs[0]
	}
	esc := url.PathEscape(name)
	winAddr := []string{`\\` + win + `\` + name}
	macAddr := []string{"smb://" + mdns + "/" + esc}
	if ip != "" {
		winAddr = append(winAddr, `\\`+ip+`\`+name)
		macAddr = append(macAddr, "smb://"+ip+"/"+esc)
	}
	phone := "smb://" + mdns + "/" + esc
	server := mdns
	if ip != "" {
		phone, server = "smb://"+ip+"/"+esc, ip
	}
	ways := []Way{
		{Device: "windows", Title: "Windows", Address: winAddr, Steps: []string{
			"Open File Explorer.",
			"Click the address bar, type the address below and press Enter.",
			"Sign in with your NAS username and password if asked. To keep it, right-click the folder and choose \"Map network drive\".",
		}},
		{Device: "mac", Title: "Mac", Address: macAddr, Steps: []string{
			"In Finder, choose Go > Connect to Server (Command-K).",
			"Type the address below and click Connect.",
			"Choose \"Registered User\" and sign in with your NAS username and password.",
		}},
		{Device: "linux", Title: "Linux", Address: []string{"smb://" + mdns + "/" + esc}, Steps: []string{
			"In your file manager, open \"Other Locations\" or \"Network\".",
			"Type the address below into \"Connect to Server\" and sign in with your NAS username and password.",
		}},
		{Device: "iphone", Title: "iPhone and iPad", Address: []string{phone}, Steps: []string{
			"Open the Files app and tap the ... button, then Connect to Server.",
			"Type the address below, tap Connect and sign in as a Registered User.",
		}},
		{Device: "android", Title: "Android", Address: []string{server}, Steps: []string{
			"Use a file manager app that can open network folders (look for \"SMB\" or \"LAN\", for example in Solid Explorer or CX File Explorer).",
			"Add a network location with the server below and the folder name " + name + ", then sign in with your NAS username and password.",
		}},
	}
	if nfs != nil && nfs.Enabled {
		addr := server + ":" + nfsPath
		ways[2].Address = append(ways[2].Address, addr)
		ways[2].Steps = append(ways[2].Steps, "Or mount it over NFS: sudo mount -t nfs "+addr+" /mnt/"+strings.ReplaceAll(strings.ToLower(name), " ", "-"))
	}
	return ways
}

// cleanRel turns a path inside a shared folder into a clean relative path.
// It refuses anything that tries to step outside (..) or is not plain text.
func cleanRel(rel string) (string, bool) {
	if strings.ContainsAny(rel, "\x00\\") {
		return "", false
	}
	out := []string{}
	for _, p := range strings.Split(rel, "/") {
		switch p {
		case "", ".":
			continue
		case "..":
			return "", false
		}
		out = append(out, p)
	}
	return strings.Join(out, "/"), true
}

// within reports whether p is root or inside it.
func within(p, root string) bool {
	p, root = path.Clean(p), path.Clean(root)
	return p == root || strings.HasPrefix(p, root+"/")
}

// validFolderName checks a new folder name inside the file browser.
func validFolderName(n string) string {
	switch {
	case strings.TrimSpace(n) == "":
		return "Give the folder a name."
	case n == "." || n == "..":
		return "Pick another name."
	case len(n) > 255:
		return "That name is too long."
	case strings.ContainsAny(n, "/\\\x00"):
		return "A folder name cannot contain / or \\."
	case strings.TrimSpace(n) != n:
		return "The name cannot start or end with a space."
	}
	return ""
}

var kinds = map[string]string{
	"jpg": "image", "jpeg": "image", "png": "image", "gif": "image", "webp": "image", "bmp": "image", "avif": "image",
	"heic": "photo", "heif": "photo", "tif": "photo", "tiff": "photo", "raw": "photo", "cr2": "photo", "nef": "photo", "dng": "photo", "arw": "photo",
	"mp4": "video", "mkv": "video", "mov": "video", "avi": "video", "m4v": "video", "webm": "video", "wmv": "video",
	"mp3": "audio", "flac": "audio", "wav": "audio", "m4a": "audio", "ogg": "audio", "aac": "audio",
	"pdf": "document", "doc": "document", "docx": "document", "odt": "document", "xls": "document", "xlsx": "document",
	"ods": "document", "ppt": "document", "pptx": "document", "odp": "document", "rtf": "document", "pages": "document",
	"txt": "text", "md": "text", "csv": "text", "log": "text", "json": "text", "xml": "text", "yaml": "text", "yml": "text",
	"ini": "text", "conf": "text", "cfg": "text", "toml": "text", "nfo": "text", "srt": "text", "tsv": "text", "sh": "text",
	"zip": "archive", "7z": "archive", "rar": "archive", "tar": "archive", "gz": "archive", "xz": "archive", "bz2": "archive", "iso": "archive",
}

var mimes = map[string]string{
	"jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "gif": "image/gif", "webp": "image/webp",
	"bmp": "image/bmp", "avif": "image/avif", "pdf": "application/pdf", "txt": "text/plain", "md": "text/plain",
	"csv": "text/csv", "json": "application/json", "mp4": "video/mp4", "mp3": "audio/mpeg",
}

func ext(name string) string {
	i := strings.LastIndex(name, ".")
	if i <= 0 {
		return ""
	}
	return strings.ToLower(name[i+1:])
}

// kindOf groups a file by its extension: image (shown in the browser),
// photo (a picture browsers cannot show, such as HEIC), video, audio,
// document, text, archive or file.
func kindOf(name string) string {
	if k, ok := kinds[ext(name)]; ok {
		return k
	}
	return "file"
}

func mimeOf(name string) string {
	if m, ok := mimes[ext(name)]; ok {
		return m
	}
	return "application/octet-stream"
}
