package fake

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"path"
	"sort"
	"strings"
	"time"
)

// Shared-folder methods of the stand-in TrueNAS: SMB and NFS shares, the SMB
// server settings, share access lists, a small in-memory file tree for
// filesystem.listdir / stat / mkdir, and pool.dataset.rename.
//
// Demo shares are added the first time a shares method runs while a pool
// exists, so the demo (which starts without a pool) shows them once storage
// is set up.

// SMBShare is a sharing.smb entry.
type SMBShare struct {
	ID        int            `json:"id"`
	Purpose   string         `json:"purpose"`
	Name      string         `json:"name"`
	Path      string         `json:"path"`
	Enabled   bool           `json:"enabled"`
	Comment   string         `json:"comment"`
	Readonly  bool           `json:"readonly"`
	Browsable bool           `json:"browsable"`
	ABSE      bool           `json:"access_based_share_enumeration"`
	Locked    bool           `json:"locked"`
	Audit     map[string]any `json:"audit"`
	Options   map[string]any `json:"options"`
}

// NFSShare is a sharing.nfs entry.
type NFSShare struct {
	ID              int      `json:"id"`
	Path            string   `json:"path"`
	Aliases         []string `json:"aliases"`
	Comment         string   `json:"comment"`
	Networks        []string `json:"networks"`
	Hosts           []string `json:"hosts"`
	Ro              bool     `json:"ro"`
	MaprootUser     *string  `json:"maproot_user"`
	MaprootGroup    *string  `json:"maproot_group"`
	MapallUser      *string  `json:"mapall_user"`
	MapallGroup     *string  `json:"mapall_group"`
	Security        []string `json:"security"`
	Enabled         bool     `json:"enabled"`
	Locked          bool     `json:"locked"`
	ExposeSnapshots bool     `json:"expose_snapshots"`
}

// fsNode is one entry of the fake file tree.
type fsNode struct {
	Type   string // FILE, DIRECTORY, SYMLINK
	Size   int64
	Mtime  time.Time
	Target string // realpath of a symlink
	// Data is an uploaded file's contents (Stored); nil when it was too
	// big to keep, so it reads back as demo text.
	Data   []byte
	Stored bool
}

// sharesState is kept in s.Ext["shares.state"].
type sharesState struct {
	SMB    []*SMBShare
	NFS    []*NFSShare
	ACL    map[string][]map[string]any // by lower-case share name; normalised entries (sid based)
	Config map[string]any              // smb.config
	Seeded bool
	// Tree maps a directory path to its entries. Dataset mountpoints are
	// directories even when missing here; they get demo files on first look.
	Tree   map[string]map[string]*fsNode
	Filled map[string]bool
	// Owner remembers which dataset a mountpoint's files belong to, so a
	// deleted and recreated folder starts empty again.
	Owner map[string]*Dataset
}

// SharesFail lets tests make a method fail: set
// s.Ext["shares.fail"] = map[string]string{"sharing.smb.setacl": "reason"}.
func (s *Server) sharesFail(method string) error {
	if m, ok := s.Ext["shares.fail"].(map[string]string); ok {
		if msg, bad := m[method]; bad {
			return Errorf("%s", msg)
		}
	}
	return nil
}

func (s *Server) shares() *sharesState {
	st, ok := s.Ext["shares.state"].(*sharesState)
	if !ok {
		st = &sharesState{ACL: map[string][]map[string]any{}, Tree: map[string]map[string]*fsNode{}, Filled: map[string]bool{}, Owner: map[string]*Dataset{},
			Config: map[string]any{
				"id": 1, "netbiosname": strings.ToUpper(s.Hostname), "netbiosalias": []string{}, "workgroup": "WORKGROUP",
				"description": "TrueNAS Server", "enable_smb1": false, "unixcharset": "UTF-8", "localmaster": false,
				"syslog": false, "aapl_extensions": false, "admin_group": nil, "guest": "nobody", "filemask": "DEFAULT",
				"dirmask": "DEFAULT", "ntlmv1_auth": false, "multichannel": false, "encryption": "DEFAULT",
				"bindip": []string{}, "server_sid": "S-1-5-21-3623811015-3361044348-30300820", "smb_options": "", "debug": false,
			}}
		s.Ext["shares.state"] = st
	}
	if !st.Seeded && len(s.Pools) > 0 {
		st.Seeded = true
		s.seedShares(st)
	}
	return st
}

// seedShares adds two demo shared folders on the first pool.
func (s *Server) seedShares(st *sharesState) {
	if len(st.SMB) > 0 {
		return
	}
	pool := s.Pools[0].Name
	add := func(name, comment string, used, quota int64, acl []map[string]any) {
		id := pool + "/" + name
		if s.FindDataset(id) == nil {
			s.Datasets = append(s.Datasets, &Dataset{ID: id, Pool: pool, ShareType: "SMB", Used: used, Quota: quota, Props: map[string]string{}})
		}
		sh := &SMBShare{ID: s.NextID("smbshare"), Purpose: "DEFAULT_SHARE", Name: name, Path: "/mnt/" + id, Enabled: true,
			Comment: comment, Browsable: true, Audit: map[string]any{"enable": false, "watch_list": []string{}, "ignore_list": []string{}},
			Options: map[string]any{"aapl_name_mangling": false, "hostsallow": []string{}, "hostsdeny": []string{}}}
		st.SMB = append(st.SMB, sh)
		if acl != nil {
			st.ACL[strings.ToLower(name)] = acl
		}
	}
	add("Family", "Everyday files for the whole family", 48<<30, 0, nil)
	add("Media", "Films and music", 610<<30, 2*TiB, []map[string]any{everyoneACE("READ")})
}

func everyoneACE(perm string) map[string]any {
	return map[string]any{"ae_who_sid": "S-1-1-0", "ae_perm": perm, "ae_type": "ALLOWED"}
}

const fakeSIDPrefix = "S-1-5-21-3623811015-3361044348-30300820-"

var smbReserved = map[string]bool{"global": true, "printers": true, "homes": true, "ipc$": true}

func validShareName(name string) error {
	if strings.TrimSpace(name) == "" {
		return Errorf("sharing_smb_create.name: This field is required")
	}
	if len(name) > 80 {
		return Errorf("sharing_smb_create.name: Share name must be 80 characters or fewer")
	}
	if strings.ContainsAny(name, "\\/[]:|<>+=;,*?\"") {
		return Errorf("sharing_smb_create.name: Share name contains illegal characters")
	}
	if smbReserved[strings.ToLower(name)] {
		return Errorf("sharing_smb_create.name: %s is a reserved name", name)
	}
	return nil
}

// pathExists reports whether a directory exists in the fake. Call with Mu held.
func (s *Server) fsIsDir(p string) bool {
	p = path.Clean(p)
	if !strings.HasPrefix(p, "/mnt/") {
		return false
	}
	if s.FindDataset(strings.TrimPrefix(p, "/mnt/")) != nil {
		return true
	}
	parent, name := path.Split(p)
	parent = path.Clean(parent)
	if s.fsIsDir(parent) {
		s.fsFill(parent)
		if n := s.shares().Tree[parent][name]; n != nil && n.Type == "DIRECTORY" {
			return true
		}
	}
	return false
}

// fsFill gives a dataset mountpoint demo content the first time it is listed.
func (s *Server) fsFill(dir string) {
	st := s.shares()
	ds := s.FindDataset(strings.TrimPrefix(dir, "/mnt/"))
	if ds != nil && st.Owner[dir] != ds {
		// A new dataset at this mountpoint: forget files of an old one.
		for d := range st.Tree {
			if d == dir || strings.HasPrefix(d, dir+"/") {
				delete(st.Tree, d)
				delete(st.Filled, d)
			}
		}
		st.Owner[dir] = ds
	}
	if st.Filled[dir] {
		return
	}
	st.Filled[dir] = true
	if st.Tree[dir] == nil {
		st.Tree[dir] = map[string]*fsNode{}
	}
	if ds == nil || !strings.Contains(ds.ID, "/") {
		return // only shared folders (not pool roots or plain directories) get demo files
	}
	now := time.Now()
	day := 24 * time.Hour
	put := func(dir, name, typ string, size int64, age time.Duration) {
		if st.Tree[dir] == nil {
			st.Tree[dir] = map[string]*fsNode{}
		}
		st.Tree[dir][name] = &fsNode{Type: typ, Size: size, Mtime: now.Add(-age)}
	}
	put(dir, "Photos", "DIRECTORY", 4, 3*day)
	put(dir, "Documents", "DIRECTORY", 3, 10*day)
	put(dir, "beach.jpg", "FILE", 3_400_000, 2*day)
	put(dir, "sunset.png", "FILE", 1_250_000, 5*day)
	put(dir, "notes.txt", "FILE", 2_048, 1*day)
	put(dir, "holiday.mp4", "FILE", 512_000_000, 40*day)
	put(dir, ".DS_Store", "FILE", 6_148, 3*day)
	st.Tree[dir]["Link to system"] = &fsNode{Type: "SYMLINK", Size: 4, Mtime: now.Add(-day), Target: "/etc"}
	photos := dir + "/Photos"
	put(photos, "cat.webp", "FILE", 220_000, 6*day)
	put(photos, "garden.jpeg", "FILE", 2_800_000, 8*day)
	put(photos, "party.gif", "FILE", 900_000, 9*day)
	put(photos, "IMG_0042.HEIC", "FILE", 2_100_000, 12*day)
	put(photos, "2024", "DIRECTORY", 1, 300*day)
	put(photos+"/2024", "snow.jpg", "FILE", 3_100_000, 300*day)
	put(dir+"/Documents", "Budget.xlsx", "FILE", 48_000, 15*day)
	put(dir+"/Documents", "Letter.pdf", "FILE", 120_000, 20*day)
	put(dir+"/Documents", "Recipes.docx", "FILE", 64_000, 25*day)
	st.Filled[photos] = true
	st.Filled[photos+"/2024"] = true
	st.Filled[dir+"/Documents"] = true
}

func (s *Server) fsEntry(dir, name string, n *fsNode, mount bool) map[string]any {
	p := dir + "/" + name
	real := p
	if n.Target != "" {
		real = n.Target
	}
	mode := 0o100664
	if n.Type == "DIRECTORY" {
		mode = 0o40775
	}
	return map[string]any{
		"name": name, "path": p, "realpath": real, "type": n.Type, "size": n.Size, "allocation_size": n.Size,
		"mode": mode, "mount_id": 1, "acl": true, "uid": 950, "gid": 950, "is_mountpoint": mount, "is_ctldir": false,
		"attributes": []string{}, "xattrs": []string{}, "zfs_attrs": []string{"ARCHIVE"},
	}
}

// fsList lists a directory, including child dataset mountpoints. Call with Mu held.
func (s *Server) fsList(dir string) []map[string]any {
	s.fsFill(dir)
	out := []map[string]any{}
	seen := map[string]bool{}
	for _, d := range s.Datasets {
		mp := "/mnt/" + d.ID
		if path.Dir(mp) == dir {
			name := path.Base(mp)
			seen[name] = true
			out = append(out, s.fsEntry(dir, name, &fsNode{Type: "DIRECTORY", Size: 2, Mtime: time.Now()}, true))
		}
	}
	for name, n := range s.shares().Tree[dir] {
		if !seen[name] {
			out = append(out, s.fsEntry(dir, name, n, false))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["name"].(string) < out[j]["name"].(string) })
	return out
}

func (s *Server) fsLookup(p string) (*fsNode, bool) {
	p = path.Clean(p)
	if s.fsIsDir(p) {
		var mt time.Time
		dir, name := path.Split(p)
		if n := s.shares().Tree[path.Clean(dir)][name]; n != nil {
			mt = n.Mtime
		} else {
			mt = s.Started
		}
		return &fsNode{Type: "DIRECTORY", Size: 2, Mtime: mt}, s.FindDataset(strings.TrimPrefix(p, "/mnt/")) != nil
	}
	dir, name := path.Split(p)
	dir = path.Clean(dir)
	if !s.fsIsDir(dir) {
		return nil, false
	}
	s.fsFill(dir)
	return s.shares().Tree[dir][name], false
}

// DemoFile returns made-up contents for a file in the fake file tree: a
// small coloured picture for image files, a line of text otherwise. It is
// meant for a fake core.download / filesystem.get. Call with Mu held.
func (s *Server) DemoFile(p string) ([]byte, bool) {
	s.shares()
	n, _ := s.fsLookup(p)
	if n == nil || n.Type != "FILE" {
		return nil, false
	}
	if n.Stored && n.Data != nil {
		return append([]byte{}, n.Data...), true
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(path.Base(p)))
	seed := h.Sum32()
	img := image.NewRGBA(image.Rect(0, 0, 160, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 160; x++ {
			img.Set(x, y, color.RGBA{R: uint8(int(seed) + x), G: uint8(int(seed>>8) + y), B: uint8(int(seed>>16) + x/2 + y/2), A: 255})
		}
	}
	var buf bytes.Buffer
	switch strings.ToLower(path.Ext(p)) {
	case ".jpg", ".jpeg":
		_ = jpeg.Encode(&buf, img, nil)
	case ".gif":
		_ = gif.Encode(&buf, img, nil)
	case ".png", ".webp", ".bmp":
		_ = png.Encode(&buf, img)
	case ".txt", ".md", ".log", ".csv":
		buf.WriteString(demoText(path.Base(p)))
	default:
		buf.WriteString("This is a demo file from OpenHex's stand-in TrueNAS: " + path.Base(p) + "\n")
	}
	return buf.Bytes(), true
}

func (s *Server) smbFind(id int) *SMBShare {
	for _, sh := range s.shares().SMB {
		if sh.ID == id {
			return sh
		}
	}
	return nil
}

func (s *Server) smbByName(name string) *SMBShare {
	for _, sh := range s.shares().SMB {
		if strings.EqualFold(sh.Name, name) {
			return sh
		}
	}
	return nil
}

func (s *Server) nfsFind(id int) *NFSShare {
	for _, sh := range s.shares().NFS {
		if sh.ID == id {
			return sh
		}
	}
	return nil
}

// applySMB applies create/update fields onto a share.
func (s *Server) applySMB(sh *SMBShare, a map[string]any, schema string) error {
	if v, ok := a["name"].(string); ok {
		if err := validShareName(v); err != nil {
			return err
		}
		if o := s.smbByName(v); o != nil && o != sh {
			return Errorf("%s.name: Share with this name already exists.", schema)
		}
		sh.Name = v
	}
	if v, ok := a["path"].(string); ok {
		if !strings.HasPrefix(v, "/mnt/") || !s.fsIsDir(v) {
			return Errorf("%s.path: Path %s does not exist", schema, v)
		}
		sh.Path = path.Clean(v)
	}
	if v, ok := a["purpose"].(string); ok {
		switch v {
		case "DEFAULT_SHARE", "LEGACY_SHARE", "TIMEMACHINE_SHARE", "MULTIPROTOCOL_SHARE", "TIME_LOCKED_SHARE", "PRIVATE_DATASETS_SHARE":
		default:
			return Errorf("%s.purpose: Invalid purpose %s", schema, v)
		}
		if v == "TIMEMACHINE_SHARE" && s.shares().Config["aapl_extensions"] != true {
			return Errorf("%s.purpose: Apple SMB2/3 protocol extension support is required by this parameter. This feature may be enabled in the general SMB server configuration.", schema)
		}
		sh.Purpose = v
		if v == "TIMEMACHINE_SHARE" {
			sh.Options = map[string]any{"timemachine_quota": 0, "auto_snapshot": false, "auto_dataset_creation": false,
				"dataset_naming_schema": nil, "vuid": nil, "hostsallow": []string{}, "hostsdeny": []string{}}
		}
	}
	if v, ok := a["comment"].(string); ok {
		if strings.ContainsAny(v, "\n\r") {
			return Errorf("%s.comment: Must be a single line", schema)
		}
		sh.Comment = v
	}
	for key, dst := range map[string]*bool{"enabled": &sh.Enabled, "readonly": &sh.Readonly, "browsable": &sh.Browsable,
		"access_based_share_enumeration": &sh.ABSE} {
		if v, ok := a[key].(bool); ok {
			*dst = v
		}
	}
	return nil
}

func (s *Server) applyNFS(sh *NFSShare, a map[string]any, schema string) error {
	if v, ok := a["path"].(string); ok {
		if !s.fsIsDir(v) {
			return Errorf("%s.path: Path %s does not exist", schema, v)
		}
		sh.Path = path.Clean(v)
	}
	if v, ok := a["networks"].([]any); ok {
		nets := []string{}
		seen := map[string]bool{}
		for _, n := range v {
			str, _ := n.(string)
			if !strings.Contains(str, "/") || strings.Count(str, ".") != 3 {
				return Errorf("%s.networks: %s: invalid network. Use network/mask (CIDR) notation", schema, str)
			}
			if seen[str] {
				return Errorf("%s.networks: Entries must be unique", schema)
			}
			seen[str] = true
			nets = append(nets, str)
		}
		sh.Networks = nets
	}
	if v, ok := a["comment"].(string); ok {
		sh.Comment = v
	}
	if v, ok := a["ro"].(bool); ok {
		sh.Ro = v
	}
	if v, ok := a["enabled"].(bool); ok {
		sh.Enabled = v
	}
	for key, dst := range map[string]**string{"maproot_user": &sh.MaprootUser, "maproot_group": &sh.MaprootGroup,
		"mapall_user": &sh.MapallUser, "mapall_group": &sh.MapallGroup} {
		if raw, set := a[key]; set {
			if str, ok := raw.(string); ok && str != "" {
				*dst = &str
			} else {
				*dst = nil
			}
		}
	}
	for _, o := range s.shares().NFS {
		if o != sh && o.Path == sh.Path {
			return Errorf("%s.path: Export already exists for this path", schema)
		}
	}
	return nil
}

// aclOut renders stored ACL entries the way sharing.smb.getacl does.
func (s *Server) aclOut(name string) map[string]any {
	entries, ok := s.shares().ACL[strings.ToLower(name)]
	if !ok {
		entries = []map[string]any{everyoneACE("FULL")}
	}
	out := []map[string]any{}
	for _, e := range entries {
		sid, _ := e["ae_who_sid"].(string)
		row := map[string]any{"ae_who_sid": sid, "ae_perm": e["ae_perm"], "ae_type": e["ae_type"], "ae_who_id": nil, "ae_who_str": nil}
		switch {
		case sid == "S-1-1-0":
			row["ae_who_str"] = "everyone@"
		case strings.HasPrefix(sid, fakeSIDPrefix+"20"):
			var uid int
			fmt.Sscanf(strings.TrimPrefix(sid, fakeSIDPrefix+"20"), "%d", &uid)
			for _, u := range s.Users {
				if u.UID == uid {
					row["ae_who_id"] = map[string]any{"id_type": "USER", "id": uid}
					row["ae_who_str"] = u.Username
				}
			}
		case strings.HasPrefix(sid, fakeSIDPrefix+"30"):
			var gid int
			fmt.Sscanf(strings.TrimPrefix(sid, fakeSIDPrefix+"30"), "%d", &gid)
			for _, g := range s.Groups {
				if g.GID == gid {
					row["ae_who_id"] = map[string]any{"id_type": "GROUP", "id": gid}
					row["ae_who_str"] = g.Name
				}
			}
		}
		out = append(out, row)
	}
	return map[string]any{"share_name": name, "share_acl": out}
}

func queryArgs(p []json.RawMessage) ([]any, map[string]any) {
	var filters []any
	var opts map[string]any
	_ = Arg(p, 0, &filters)
	_ = Arg(p, 1, &opts)
	return filters, opts
}

func init() {
	// ---- SMB shares ----
	Register("sharing.smb.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		f, o := queryArgs(p)
		return Query(s.shares().SMB, f, o)
	})
	Register("sharing.smb.create", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		if err := s.sharesFail("sharing.smb.create"); err != nil {
			return nil, err
		}
		var a map[string]any
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		if _, ok := a["name"].(string); !ok {
			return nil, Errorf("sharing_smb_create.name: Field required")
		}
		if _, ok := a["path"].(string); !ok {
			return nil, Errorf("sharing_smb_create.path: Field required")
		}
		if _, ok := a["purpose"]; !ok {
			a["purpose"] = "DEFAULT_SHARE"
		}
		st := s.shares()
		sh := &SMBShare{Enabled: true, Browsable: true, Audit: map[string]any{"enable": false, "watch_list": []string{}, "ignore_list": []string{}},
			Options: map[string]any{"aapl_name_mangling": false, "hostsallow": []string{}, "hostsdeny": []string{}}}
		if err := s.applySMB(sh, a, "sharing_smb_create"); err != nil {
			return nil, err
		}
		sh.ID = s.NextID("smbshare")
		st.SMB = append(st.SMB, sh)
		return sh, nil
	})
	Register("sharing.smb.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		if err := s.sharesFail("sharing.smb.update"); err != nil {
			return nil, err
		}
		var id int
		var a map[string]any
		_ = Arg(p, 0, &id)
		if err := Arg(p, 1, &a); err != nil {
			return nil, err
		}
		sh := s.smbFind(id)
		if sh == nil {
			return nil, Errorf("SMB share %d does not exist", id)
		}
		old := *sh
		if err := s.applySMB(sh, a, "sharing_smb_update"); err != nil {
			*sh = old
			return nil, err
		}
		if !strings.EqualFold(old.Name, sh.Name) {
			st := s.shares()
			if acl, ok := st.ACL[strings.ToLower(old.Name)]; ok {
				st.ACL[strings.ToLower(sh.Name)] = acl
				delete(st.ACL, strings.ToLower(old.Name))
			}
		}
		return sh, nil
	})
	Register("sharing.smb.delete", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		if err := s.sharesFail("sharing.smb.delete"); err != nil {
			return nil, err
		}
		var id int
		_ = Arg(p, 0, &id)
		st := s.shares()
		for i, sh := range st.SMB {
			if sh.ID == id {
				st.SMB = append(st.SMB[:i], st.SMB[i+1:]...)
				delete(st.ACL, strings.ToLower(sh.Name))
				return true, nil
			}
		}
		return nil, Errorf("SMB share %d does not exist", id)
	})
	Register("sharing.smb.getacl", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			ShareName string `json:"share_name"`
		}
		_ = Arg(p, 0, &a)
		sh := s.smbByName(a.ShareName)
		if sh == nil {
			return nil, Errorf("sharing_smb_getacl.share_name: Share does not exist")
		}
		return s.aclOut(sh.Name), nil
	})
	Register("sharing.smb.setacl", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		if err := s.sharesFail("sharing.smb.setacl"); err != nil {
			return nil, err
		}
		var a struct {
			ShareName string `json:"share_name"`
			ShareACL  []struct {
				Perm  string  `json:"ae_perm"`
				Type  string  `json:"ae_type"`
				SID   *string `json:"ae_who_sid"`
				WhoID *struct {
					IDType string `json:"id_type"`
					ID     int    `json:"id"`
				} `json:"ae_who_id"`
				WhoStr *string `json:"ae_who_str"`
			} `json:"share_acl"`
		}
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		sh := s.smbByName(a.ShareName)
		if sh == nil {
			return nil, Errorf("smb_share_acl.share_name: Share does not exist")
		}
		norm := []map[string]any{}
		for i, e := range a.ShareACL {
			if e.Perm != "FULL" && e.Perm != "CHANGE" && e.Perm != "READ" {
				return nil, Errorf("sharing_smb_setacl.share_acl.%d.ae_perm: Invalid permission", i)
			}
			if e.Type != "ALLOWED" && e.Type != "DENIED" {
				return nil, Errorf("sharing_smb_setacl.share_acl.%d.ae_type: Invalid type", i)
			}
			// Like TrueNAS 27, ae_who_str alone is not enough: a SID or Unix id is required.
			if e.SID == nil && e.WhoID == nil {
				return nil, Errorf("sharing_smb_setacl.share_acl.%d.sid: Either a SID or Unix ID must be specified for ACL entry.", i)
			}
			sid := ""
			if e.SID != nil {
				sid = *e.SID
			} else {
				switch e.WhoID.IDType {
				case "USER":
					var u *User
					for _, x := range s.Users {
						if x.UID == e.WhoID.ID {
							u = x
						}
					}
					if u == nil {
						return nil, Errorf("sharing_smb_setacl.share_acl.%d.ae_who_id: User or group does must exist and be an SMB account.", i)
					}
					if !u.SMB {
						return nil, Errorf("sharing_smb_setacl.share_acl.%d.ae_who_id: User or group must be explicitly configured as an SMB account in order to be used in an SMB share ACL.", i)
					}
					sid = fmt.Sprintf("%s20%d", fakeSIDPrefix, u.UID)
				case "GROUP":
					sid = fmt.Sprintf("%s30%d", fakeSIDPrefix, e.WhoID.ID)
				default:
					return nil, Errorf("sharing_smb_setacl.share_acl.%d.ae_who_id: unexpected ID type", i)
				}
			}
			norm = append(norm, map[string]any{"ae_who_sid": sid, "ae_perm": e.Perm, "ae_type": e.Type})
		}
		st := s.shares()
		if len(norm) == 0 {
			delete(st.ACL, strings.ToLower(sh.Name))
		} else {
			st.ACL[strings.ToLower(sh.Name)] = norm
		}
		return s.aclOut(sh.Name), nil
	})

	// ---- SMB server settings ----
	Register("smb.config", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		return s.shares().Config, nil
	})
	Register("smb.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		if err := s.sharesFail("smb.update"); err != nil {
			return nil, err
		}
		var a map[string]any
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		cfg := s.shares().Config
		for k := range a {
			if _, known := cfg[k]; !known || k == "id" {
				return nil, Errorf("smb_update.%s: Extra inputs are not permitted", k)
			}
		}
		if w, ok := a["workgroup"].(string); ok {
			if w == "" || len(w) > 15 || strings.ContainsAny(w, "\\/:*?\"<>| ") {
				return nil, Errorf("smb_update.workgroup: Invalid workgroup name")
			}
		}
		if v, ok := a["aapl_extensions"].(bool); ok && !v {
			for _, sh := range s.shares().SMB {
				if sh.Purpose == "TIMEMACHINE_SHARE" {
					return nil, Errorf("smb_update.aapl_extensions: This option must be enabled when AFP or time machine shares are present")
				}
			}
		}
		for k, v := range a {
			cfg[k] = v
		}
		return cfg, nil
	})

	// ---- NFS shares ----
	Register("sharing.nfs.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		f, o := queryArgs(p)
		return Query(s.shares().NFS, f, o)
	})
	Register("sharing.nfs.create", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		if err := s.sharesFail("sharing.nfs.create"); err != nil {
			return nil, err
		}
		var a map[string]any
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		if _, ok := a["path"].(string); !ok {
			return nil, Errorf("sharing_nfs_create.path: Field required")
		}
		sh := &NFSShare{Aliases: []string{}, Networks: []string{}, Hosts: []string{}, Security: []string{}, Enabled: true}
		if err := s.applyNFS(sh, a, "sharing_nfs_create"); err != nil {
			return nil, err
		}
		sh.ID = s.NextID("nfsshare")
		st := s.shares()
		st.NFS = append(st.NFS, sh)
		return sh, nil
	})
	Register("sharing.nfs.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		var a map[string]any
		_ = Arg(p, 0, &id)
		if err := Arg(p, 1, &a); err != nil {
			return nil, err
		}
		sh := s.nfsFind(id)
		if sh == nil {
			return nil, Errorf("NFS share %d does not exist", id)
		}
		old := *sh
		if err := s.applyNFS(sh, a, "sharing_nfs_update"); err != nil {
			*sh = old
			return nil, err
		}
		return sh, nil
	})
	Register("sharing.nfs.delete", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		_ = Arg(p, 0, &id)
		st := s.shares()
		for i, sh := range st.NFS {
			if sh.ID == id {
				st.NFS = append(st.NFS[:i], st.NFS[i+1:]...)
				return true, nil
			}
		}
		return nil, Errorf("NFS share %d does not exist", id)
	})

	// ---- files ----
	Register("filesystem.listdir", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var dir string
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &dir)
		_ = Arg(p, 1, &filters)
		_ = Arg(p, 2, &opts)
		s.shares()
		dir = path.Clean(dir)
		if !s.fsIsDir(dir) {
			if n, _ := s.fsLookup(dir); n != nil {
				return nil, Errorf("Path %s is not a directory", dir)
			}
			return nil, Errorf("Directory %s does not exist", dir)
		}
		return Query(s.fsList(dir), filters, opts)
	})
	Register("filesystem.stat", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var target string
		_ = Arg(p, 0, &target)
		s.shares()
		target = path.Clean(target)
		n, mount := s.fsLookup(target)
		if n == nil {
			return nil, Errorf("Path %s not found", target)
		}
		real := target
		if n.Target != "" {
			real = n.Target
		}
		mode := 0o100664
		if n.Type == "DIRECTORY" {
			mode = 0o40775
		}
		t := float64(n.Mtime.UnixMilli()) / 1000
		return map[string]any{
			"realpath": real, "type": n.Type, "size": n.Size, "allocation_size": n.Size, "mode": mode, "mount_id": 1,
			"uid": 950, "gid": 950, "atime": t, "mtime": t, "ctime": t, "btime": t, "dev": 66, "inode": len(target),
			"nlink": 1, "acl": true, "is_mountpoint": mount, "is_ctldir": false, "attributes": []string{},
			"user": "truenas_admin", "group": "truenas_admin",
		}, nil
	})
	Register("filesystem.mkdir", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			Path    string         `json:"path"`
			Options map[string]any `json:"options"`
		}
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		s.shares()
		if !strings.HasPrefix(a.Path, "/") {
			return nil, Errorf("%s: not an absolute path.", a.Path)
		}
		target := path.Clean(a.Path)
		if n, _ := s.fsLookup(target); n != nil {
			return nil, Errorf("%s: path already exists.", target)
		}
		dir, name := path.Split(target)
		dir = path.Clean(dir)
		if !strings.HasPrefix(target, "/mnt/") {
			return nil, Errorf("%s: path not permitted", target)
		}
		if !s.fsIsDir(dir) {
			return nil, Errorf("[ENOENT] %s: No such file or directory", dir)
		}
		s.fsFill(dir)
		st := s.shares()
		n := &fsNode{Type: "DIRECTORY", Size: 2, Mtime: time.Now()}
		st.Tree[dir][name] = n
		st.Tree[target] = map[string]*fsNode{}
		st.Filled[target] = true
		return s.fsEntry(dir, name, n, false), nil
	})

	// ---- datasets ----
	Register("pool.dataset.rename", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		if err := s.sharesFail("pool.dataset.rename"); err != nil {
			return nil, err
		}
		var id string
		var a struct {
			NewName   string `json:"new_name"`
			Recursive bool   `json:"recursive"`
			Force     bool   `json:"force"`
		}
		_ = Arg(p, 0, &id)
		if err := Arg(p, 1, &a); err != nil {
			return nil, err
		}
		if !a.Force {
			return nil, Errorf("pool.dataset.rename.force: No safety checks are performed when renaming ZFS resources; this may break existing usages. If you understand the risks, please set force and proceed.")
		}
		d := s.FindDataset(id)
		if d == nil {
			return nil, Errorf("%s: dataset does not exist", id)
		}
		if !strings.Contains(id, "/") {
			return nil, Errorf("A pool's root dataset cannot be renamed")
		}
		if path.Dir(a.NewName) != path.Dir(id) || !datasetPartRE.MatchString(path.Base(a.NewName)) {
			return nil, Errorf("pool.dataset.rename.new_name: Invalid dataset name")
		}
		if s.FindDataset(a.NewName) != nil {
			return nil, Errorf("pool.dataset.rename.new_name: %s already exists", a.NewName)
		}
		st := s.shares()
		oldMP, newMP := "/mnt/"+id, "/mnt/"+a.NewName
		for _, x := range s.Datasets {
			if x.ID == id || strings.HasPrefix(x.ID, id+"/") {
				x.ID = a.NewName + strings.TrimPrefix(x.ID, id)
			}
		}
		for dir, kids := range st.Tree {
			if dir == oldMP || strings.HasPrefix(dir, oldMP+"/") {
				nd := newMP + strings.TrimPrefix(dir, oldMP)
				delete(st.Tree, dir)
				st.Tree[nd] = kids
			}
		}
		for dir, v := range st.Filled {
			if dir == oldMP || strings.HasPrefix(dir, oldMP+"/") {
				delete(st.Filled, dir)
				st.Filled[newMP+strings.TrimPrefix(dir, oldMP)] = v
			}
		}
		for dir, v := range st.Owner {
			if dir == oldMP || strings.HasPrefix(dir, oldMP+"/") {
				delete(st.Owner, dir)
				st.Owner[newMP+strings.TrimPrefix(dir, oldMP)] = v
			}
		}
		return nil, nil
	})
}

// demoText is the made-up contents of a text file in the demo.
func demoText(name string) string {
	return "This is " + name + ", a demo file from OpenHex's stand-in TrueNAS.\n\n" +
		"Shopping list\n" +
		"- bread\n- apples\n- coffee <the good one> & milk\n\n" +
		"Things to remember\n" +
		"1. Back up the photos before the trip.\n" +
		"2. Renew the car insurance in March.\n"
}
