// Package shares holds OpenHex's shared-folder API routes: list, create,
// change and remove shared folders (SMB shares, each on its own dataset), a
// file browser (listing, new folders, uploads, picture and text previews,
// downloads; TrueNAS's API cannot rename, move or delete files), the Linux (NFS) export of a
// folder and the file-sharing server settings.
// Routes register in init() with web.Handle; see ARCHITECTURE.md.
package shares

import (
	"errors"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

func init() {
	web.Handle("GET /api/shares", listShares)
	web.Handle("POST /api/shares", createShare)
	web.Handle("GET /api/shares/settings", getSettings)
	web.Handle("PUT /api/shares/settings", putSettings)
	web.Handle("POST /api/shares/service", startService)
	web.Handle("GET /api/shares/{name}", getShare)
	web.Handle("PUT /api/shares/{name}", updateShare)
	web.Handle("DELETE /api/shares/{name}", deleteShare)
	web.Handle("PUT /api/shares/{name}/nfs", putNFS)
	web.Handle("GET /api/shares/{name}/files", listFiles)
	web.Handle("POST /api/shares/{name}/files/folder", makeFolder)
	web.Handle("GET /api/shares/{name}/file", getFile)
	web.Handle("POST /api/shares/{name}/files/upload", uploadFile)
}

// ---- helpers ----

func fail(status int, format string, a ...any) error {
	return web.Fail(status, fmt.Sprintf(format, a...))
}

// methodMissing reports whether TrueNAS said the method does not exist.
func methodMissing(err error) bool {
	var te *truenas.Error
	if !errors.As(err, &te) {
		return false
	}
	return te.Code == -32601 || strings.Contains(te.Message, "Method does not exist") || strings.Contains(te.Error(), "Method does not exist")
}

// reason gives the plain reason behind a TrueNAS error.
func reason(err error) string {
	var he *web.HTTPError
	if errors.As(err, &he) {
		return he.Message
	}
	return web.Friendly(err.Error())
}

func smbShares(c *web.Ctx) ([]tnShare, error) {
	var out []tnShare
	err := c.Call("sharing.smb.query", &out)
	return out, err
}

func findShare(c *web.Ctx, name string) (tnShare, error) {
	all, err := smbShares(c)
	if err != nil {
		return tnShare{}, err
	}
	for _, s := range all {
		if s.Name == name {
			return s, nil
		}
	}
	for _, s := range all {
		if strings.EqualFold(s.Name, name) {
			return s, nil
		}
	}
	return tnShare{}, fail(http.StatusNotFound, "There is no shared folder called %q.", name)
}

func datasets(c *web.Ctx) ([]tnDataset, error) {
	var out []tnDataset
	err := c.Call("pool.dataset.query", &out, []any{}, map[string]any{"extra": map[string]any{"flat": true, "retrieve_children": false}})
	return out, err
}

func getACL(c *web.Ctx, name string) ([]tnACE, error) {
	var acl tnACL
	if err := c.Call("sharing.smb.getacl", &acl, map[string]any{"share_name": name}); err != nil {
		return nil, err
	}
	return acl.ShareACL, nil
}

func setACL(c *web.Ctx, name string, entries []map[string]any) error {
	return c.Call("sharing.smb.setacl", nil, map[string]any{"share_name": name, "share_acl": entries})
}

func usersByName(c *web.Ctx) (map[string]tnUser, []tnUser, error) {
	var list []tnUser
	if err := c.Call("user.query", &list, [][]any{{"local", "=", true}}); err != nil {
		return nil, nil, err
	}
	m := map[string]tnUser{}
	out := []tnUser{}
	for _, u := range list {
		m[u.Username] = u
		if !u.Builtin && u.Username != "root" {
			out = append(out, u)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return m, out, nil
}

func service(c *web.Ctx, name string) (tnService, error) {
	var list []tnService
	if err := c.Call("service.query", &list, [][]any{{"service", "=", name}}); err != nil {
		return tnService{}, err
	}
	if len(list) == 0 {
		return tnService{}, fail(http.StatusBadGateway, "TrueNAS does not know the %s service.", name)
	}
	return list[0], nil
}

// ensureService turns a service on at boot and starts it now.
func ensureService(c *web.Ctx, name string) error {
	svc, err := service(c, name)
	if err != nil {
		return err
	}
	if !svc.Enable {
		if err := c.Call("service.update", nil, svc.ID, map[string]any{"enable": true}); err != nil {
			return err
		}
	}
	if svc.State == "RUNNING" {
		return nil
	}
	job, err := c.TN.RunJob(c.Context, "service.control", "START", name, map[string]any{"silent": false})
	if methodMissing(err) {
		// TrueNAS before 25.04 started services directly.
		var ok bool
		if err := c.Call("service.start", &ok, name, map[string]any{"silent": false}); err != nil {
			return err
		}
		return nil
	}
	if err != nil {
		return err
	}
	if string(job.Result) == "false" {
		return errors.New("the service did not start")
	}
	return nil
}

func hostInfo(c *web.Ctx) Host {
	h := Host{IPs: []string{}}
	var info struct {
		Hostname string `json:"hostname"`
	}
	if c.Call("system.info", &info) == nil {
		h.Hostname = info.Hostname
	}
	var cfg struct {
		Netbios string `json:"netbiosname"`
	}
	if c.Call("smb.config", &cfg) == nil {
		h.Netbios = cfg.Netbios
	}
	add := func(iface, cidr string) {
		ip := cidr
		if i := strings.Index(ip, "/"); i >= 0 {
			ip = ip[:i]
		}
		for _, skip := range []string{"docker", "veth", "br-", "kube", "vnet", "incus", "lo", "tap", "virbr"} {
			if strings.HasPrefix(iface, skip) {
				return
			}
		}
		if ip == "" || strings.HasPrefix(ip, "127.") || strings.HasPrefix(ip, "169.254.") {
			return
		}
		for _, x := range h.IPs {
			if x == ip {
				return
			}
		}
		h.IPs = append(h.IPs, ip)
	}
	var sum struct {
		IPs map[string]struct {
			IPV4 []string `json:"IPV4"`
		} `json:"ips"`
	}
	if c.Call("network.general.summary", &sum) == nil && len(sum.IPs) > 0 {
		names := []string{}
		for n := range sum.IPs {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			for _, a := range sum.IPs[n].IPV4 {
				add(n, a)
			}
		}
		return h
	}
	var ifaces []struct {
		Name  string `json:"name"`
		State struct {
			Aliases []struct {
				Type    string `json:"type"`
				Address string `json:"address"`
			} `json:"aliases"`
		} `json:"state"`
	}
	if c.Call("interface.query", &ifaces) == nil {
		for _, i := range ifaces {
			for _, a := range i.State.Aliases {
				if a.Type == "INET" {
					add(i.Name, a.Address)
				}
			}
		}
	}
	return h
}

// world is everything the shares pages need, read in one go.
type world struct {
	shares   []tnShare
	datasets []tnDataset
	nfs      []tnNFS
	acls     map[int][]tnACE
	aclErr   map[int]error
	host     Host
}

func loadWorld(c *web.Ctx, withACL bool) (*world, error) {
	w := &world{acls: map[int][]tnACE{}, aclErr: map[int]error{}}
	var err error
	if w.shares, err = smbShares(c); err != nil {
		return nil, err
	}
	if w.datasets, err = datasets(c); err != nil {
		return nil, err
	}
	if err := c.Call("sharing.nfs.query", &w.nfs); err != nil {
		w.nfs = nil
	}
	if withACL {
		var mu sync.Mutex
		var wg sync.WaitGroup
		sem := make(chan struct{}, 6)
		for _, s := range w.shares {
			wg.Add(1)
			go func(s tnShare) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				acl, err := getACL(c, s.Name)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					w.aclErr[s.ID] = err
				} else {
					w.acls[s.ID] = acl
				}
			}(s)
		}
		wg.Wait()
	}
	w.host = hostInfo(c)
	return w, nil
}

func (w *world) nfsFor(p string) *tnNFS {
	for i := range w.nfs {
		if path.Clean(w.nfs[i].Path) == path.Clean(p) {
			return &w.nfs[i]
		}
	}
	return nil
}

func (w *world) view(s tnShare) ShareView {
	v := ShareView{ID: s.ID, Name: s.Name, Path: s.Path, Description: s.Comment, Enabled: s.Enabled, Readonly: s.Readonly,
		Purpose: s.Purpose, TimeMachine: s.Purpose == "TIMEMACHINE_SHARE" || s.Timemachine, Locked: s.Locked != nil && *s.Locked}
	if v.Purpose == "" {
		v.Purpose = "DEFAULT_SHARE"
	}
	if ds, ok := datasetFor(path.Clean(s.Path), w.datasets); ok {
		v.Pool, v.Dataset = ds.Pool, ds.ID
		if v.Pool == "" {
			v.Pool = strings.SplitN(ds.ID, "/", 2)[0]
		}
		v.OwnFolder = ds.mount() == path.Clean(s.Path) && strings.Contains(ds.ID, "/")
		v.Used, v.Limit, v.Free = ds.Used.int(), ds.Quota.int(), ds.Available.int()
		v.Locked = v.Locked || ds.Locked
	}
	if acl, ok := w.acls[s.ID]; ok {
		v.Access = parseACL(acl)
	} else if err := w.aclErr[s.ID]; err != nil {
		v.Access = Access{Mode: "custom", People: []Person{}, Summary: []string{"OpenHex could not read who may use this folder: " + reason(err)}}
	} else {
		v.Access = Access{Mode: "everyone", Write: true, People: []Person{}}
	}
	if n := w.nfsFor(s.Path); n != nil {
		v.NFS = &NFSView{ID: n.ID, Enabled: n.Enabled, Networks: nonNil(n.Networks), Hosts: nonNil(n.Hosts), Readonly: n.Ro}
		if n.Mapall != nil {
			v.NFS.AsUser = *n.Mapall
		}
	}
	v.Connect = connectWays(w.host, s.Name, v.NFS, s.Path)
	return v
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// Folder is a folder on a pool that is not shared (for "share again").
type Folder struct {
	Name    string `json:"name"`
	Pool    string `json:"pool"`
	Dataset string `json:"dataset"`
	Used    int64  `json:"used"`
}

func (w *world) unshared() []Folder {
	out := []Folder{}
	for _, d := range w.datasets {
		parts := strings.Split(d.ID, "/")
		if len(parts) != 2 || d.Type == "VOLUME" {
			continue
		}
		leaf := parts[1]
		if ValidateShareName(leaf) != "" || strings.HasPrefix(leaf, ".") {
			continue
		}
		shared := false
		for _, s := range w.shares {
			if within(path.Clean(s.Path), d.mount()) || within(d.mount(), path.Clean(s.Path)) {
				shared = true
			}
		}
		if n := w.nfsFor(d.mount()); n != nil {
			shared = true
		}
		if !shared {
			out = append(out, Folder{Name: leaf, Pool: parts[0], Dataset: d.ID, Used: d.Used.int()})
		}
	}
	return out
}

// ---- routes ----

func listShares(c *web.Ctx) (any, error) {
	w, err := loadWorld(c, true)
	if err != nil {
		return nil, err
	}
	var pools []tnPool
	if err := c.Call("pool.query", &pools); err != nil {
		return nil, err
	}
	poolOut := []map[string]any{}
	for _, p := range pools {
		poolOut = append(poolOut, map[string]any{"name": p.Name, "healthy": p.Healthy || p.Status == "ONLINE", "free": p.Free, "size": p.Size})
	}
	views := []ShareView{}
	for _, s := range w.shares {
		if s.Path == "EXTERNAL" {
			continue
		}
		views = append(views, w.view(s))
	}
	sort.Slice(views, func(i, j int) bool { return strings.ToLower(views[i].Name) < strings.ToLower(views[j].Name) })
	_, people, err := usersByName(c)
	if err != nil {
		return nil, err
	}
	peopleOut := []map[string]any{}
	for _, u := range people {
		peopleOut = append(peopleOut, map[string]any{"name": u.Username, "full_name": u.FullName, "smb": u.SMB, "locked": u.Locked})
	}
	svc := map[string]any{"running": false, "enabled": false}
	if s, err := service(c, "cifs"); err == nil {
		svc = map[string]any{"running": s.State == "RUNNING", "enabled": s.Enable}
	}
	_, canRead := openFile(c)
	full := fullAdmin(c)
	return map[string]any{
		"shares": views, "unshared": w.unshared(), "pools": poolOut, "people": peopleOut,
		"host": w.host, "service": svc, "previews": canRead && full,
		// full_admin: the account has TrueNAS's FULL_ADMIN role, which
		// opening, downloading and uploading files (and settings backups)
		// need. See access.go.
		"full_admin": full,
	}, nil
}

func getShare(c *web.Ctx) (any, error) {
	s, err := findShare(c, c.Path("name"))
	if err != nil {
		return nil, err
	}
	w, err := loadWorld(c, false)
	if err != nil {
		return nil, err
	}
	if acl, err := getACL(c, s.Name); err == nil {
		w.acls[s.ID] = acl
	} else {
		w.aclErr[s.ID] = err
	}
	_, canRead := openFile(c)
	full := fullAdmin(c)
	return map[string]any{"share": w.view(s), "host": w.host, "previews": canRead && full, "full_admin": full}, nil
}

type createReq struct {
	Name        string `json:"name"`
	Pool        string `json:"pool"`
	Access      Access `json:"access"`
	Limit       int64  `json:"limit"`
	TimeMachine bool   `json:"time_machine"`
	Description string `json:"description"`
	// Existing shares a folder that is already on the pool instead of making a new one.
	Existing bool `json:"existing"`
}

// undo collects steps to take back when a later step fails.
type undo struct {
	c     *web.Ctx
	steps []struct {
		what string
		fn   func() error
	}
}

func (u *undo) add(what string, fn func() error) {
	u.steps = append(u.steps, struct {
		what string
		fn   func() error
	}{what, fn})
}

// run takes back every step, newest first, and lists what could not be undone.
func (u *undo) run() []string {
	left := []string{}
	for i := len(u.steps) - 1; i >= 0; i-- {
		if err := u.steps[i].fn(); err != nil {
			left = append(left, u.steps[i].what)
		}
	}
	return left
}

func validateDescription(d string) error {
	if strings.ContainsAny(d, "\n\r") {
		return fail(http.StatusBadRequest, "Keep the description on one line.")
	}
	if len(d) > 200 {
		return fail(http.StatusBadRequest, "Keep the description to 200 characters or fewer.")
	}
	return nil
}

func validateLimit(n int64) error {
	if n < 0 {
		return fail(http.StatusBadRequest, "The size limit cannot be negative.")
	}
	if n > 0 && n < minLimit {
		return fail(http.StatusBadRequest, "A size limit must be at least 2 GB, or leave it off.")
	}
	return nil
}

func createShare(c *web.Ctx) (any, error) {
	var in createReq
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	in.Description = strings.TrimSpace(in.Description)
	if msg := ValidateShareName(in.Name); msg != "" {
		return nil, web.Fail(http.StatusBadRequest, msg)
	}
	if err := validateDescription(in.Description); err != nil {
		return nil, err
	}
	if err := validateLimit(in.Limit); err != nil {
		return nil, err
	}
	var pools []tnPool
	if err := c.Call("pool.query", &pools); err != nil {
		return nil, err
	}
	if len(pools) == 0 {
		return nil, web.Fail(http.StatusBadRequest, "Set up storage first: there is no pool to keep the folder on.")
	}
	if in.Pool == "" {
		if len(pools) > 1 {
			return nil, web.Fail(http.StatusBadRequest, "Choose which pool should hold the folder.")
		}
		in.Pool = pools[0].Name
	}
	found := false
	for _, p := range pools {
		found = found || p.Name == in.Pool
	}
	if !found {
		return nil, fail(http.StatusBadRequest, "There is no pool called %q.", in.Pool)
	}
	users, _, err := usersByName(c)
	if err != nil {
		return nil, err
	}
	acl, err := buildACL(in.Access, users)
	if err != nil {
		return nil, web.Fail(http.StatusBadRequest, err.Error())
	}
	all, err := smbShares(c)
	if err != nil {
		return nil, err
	}
	for _, s := range all {
		if strings.EqualFold(s.Name, in.Name) {
			return nil, fail(http.StatusConflict, "There is already a shared folder called %s.", s.Name)
		}
	}
	dsName := in.Pool + "/" + in.Name
	dss, err := datasets(c)
	if err != nil {
		return nil, err
	}
	var existing *tnDataset
	for i := range dss {
		if dss[i].ID == dsName {
			existing = &dss[i]
		}
	}
	if existing != nil && !in.Existing {
		return nil, fail(http.StatusConflict, "Pool %s already has a folder called %s. Share that folder again, or pick another name.", in.Pool, in.Name)
	}
	if existing == nil && in.Existing {
		return nil, fail(http.StatusNotFound, "There is no folder called %s on pool %s.", in.Name, in.Pool)
	}

	u := &undo{c: c}
	failed := func(step string, err error) error {
		left := u.run()
		msg := fmt.Sprintf("The shared folder was not created: %s failed (%s).", step, reason(err))
		if len(left) == 0 {
			msg += " Nothing was left behind."
		} else {
			msg += " OpenHex could not clean up: " + strings.Join(left, ", ") + ". You can remove it in TrueNAS."
		}
		return web.Fail(http.StatusBadRequest, msg)
	}

	if in.TimeMachine {
		var cfg struct {
			Aapl bool `json:"aapl_extensions"`
		}
		if err := c.Call("smb.config", &cfg); err != nil {
			return nil, err
		}
		if !cfg.Aapl {
			if err := c.Call("smb.update", nil, map[string]any{"aapl_extensions": true}); err != nil {
				return nil, failed("turning on Mac support", err)
			}
			u.add("the Mac support setting", func() error {
				return c.Call("smb.update", nil, map[string]any{"aapl_extensions": false})
			})
		}
	}

	mount := "/mnt/" + dsName
	if existing != nil {
		mount = existing.mount()
		if in.Limit > 0 {
			return nil, web.Fail(http.StatusBadRequest, "Share the folder first, then set a size limit with Edit.")
		}
	} else {
		args := map[string]any{"name": dsName, "type": "FILESYSTEM", "share_type": "SMB"}
		if in.Limit > 0 {
			args["quota"] = in.Limit
		}
		if err := c.Call("pool.dataset.create", nil, args); err != nil {
			return nil, failed("making the folder", err)
		}
		u.add("the folder "+dsName, func() error {
			return c.Call("pool.dataset.delete", nil, dsName, map[string]any{"recursive": false})
		})
	}

	purpose := "DEFAULT_SHARE"
	if in.TimeMachine {
		purpose = "TIMEMACHINE_SHARE"
	}
	var share tnShare
	if err := c.Call("sharing.smb.create", &share, map[string]any{
		"name": in.Name, "path": mount, "comment": in.Description, "purpose": purpose,
	}); err != nil {
		return nil, failed("sharing the folder", err)
	}
	u.add("the share "+in.Name, func() error { return c.Call("sharing.smb.delete", nil, share.ID) })

	if err := setACL(c, share.Name, acl); err != nil {
		return nil, failed("setting who can use it", err)
	}
	if err := ensureService(c, "cifs"); err != nil {
		return nil, failed("starting file sharing", err)
	}

	w, err := loadWorld(c, false)
	if err != nil {
		return map[string]any{"name": share.Name}, nil
	}
	if a, err := getACL(c, share.Name); err == nil {
		w.acls[share.ID] = a
	}
	return w.view(share), nil
}

type updateReq struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Readonly    *bool   `json:"readonly"`
	Enabled     *bool   `json:"enabled"`
	Limit       *int64  `json:"limit"`
	Access      *Access `json:"access"`
}

func updateShare(c *web.Ctx) (any, error) {
	var in updateReq
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	s, err := findShare(c, c.Path("name"))
	if err != nil {
		return nil, err
	}
	w, err := loadWorld(c, false)
	if err != nil {
		return nil, err
	}
	v := w.view(s)

	// Check everything before changing anything.
	if in.Name != nil {
		if msg := ValidateShareName(*in.Name); msg != "" {
			return nil, web.Fail(http.StatusBadRequest, msg)
		}
		for _, o := range w.shares {
			if o.ID != s.ID && strings.EqualFold(o.Name, *in.Name) {
				return nil, fail(http.StatusConflict, "There is already a shared folder called %s.", o.Name)
			}
		}
	}
	if in.Description != nil {
		d := strings.TrimSpace(*in.Description)
		in.Description = &d
		if err := validateDescription(d); err != nil {
			return nil, err
		}
	}
	if in.Limit != nil {
		if err := validateLimit(*in.Limit); err != nil {
			return nil, err
		}
		if *in.Limit != v.Limit && !v.OwnFolder {
			return nil, web.Fail(http.StatusBadRequest, "This shared folder is part of a bigger folder, so it cannot have its own size limit.")
		}
		if *in.Limit > 0 && *in.Limit <= v.Used {
			return nil, fail(http.StatusBadRequest, "The folder already holds more than that. Pick a limit above what it uses now.")
		}
	}
	var acl []map[string]any
	if in.Access != nil {
		users, _, err := usersByName(c)
		if err != nil {
			return nil, err
		}
		if acl, err = buildACL(*in.Access, users); err != nil {
			return nil, web.Fail(http.StatusBadRequest, err.Error())
		}
	}

	done := []string{}
	partial := func(step string, err error) error {
		msg := fmt.Sprintf("Could not change %s: %s.", step, reason(err))
		if len(done) > 0 {
			msg += " These changes were saved: " + strings.Join(done, ", ") + "."
		}
		return web.Fail(http.StatusBadRequest, msg)
	}

	if in.Limit != nil && *in.Limit != v.Limit {
		if err := c.Call("pool.dataset.update", nil, v.Dataset, map[string]any{"quota": *in.Limit}); err != nil {
			return nil, partial("the size limit", err)
		}
		done = append(done, "size limit")
	}
	if acl != nil {
		if err := setACL(c, s.Name, acl); err != nil {
			return nil, partial("who can use it", err)
		}
		done = append(done, "who can use it")
	}
	upd := map[string]any{}
	if in.Description != nil && *in.Description != s.Comment {
		upd["comment"] = *in.Description
	}
	if in.Readonly != nil && *in.Readonly != s.Readonly {
		upd["readonly"] = *in.Readonly
	}
	if in.Enabled != nil && *in.Enabled != s.Enabled {
		upd["enabled"] = *in.Enabled
	}
	if len(upd) > 0 {
		if err := c.Call("sharing.smb.update", nil, s.ID, upd); err != nil {
			return nil, partial("the folder settings", err)
		}
		done = append(done, "settings")
	}
	if in.Name != nil && *in.Name != s.Name {
		if err := renameShare(c, w, s, v, *in.Name); err != nil {
			return nil, partial("the name", err)
		}
	}
	name := s.Name
	if in.Name != nil {
		name = *in.Name
	}
	ns, err := findShare(c, name)
	if err != nil {
		return nil, err
	}
	w, err = loadWorld(c, false)
	if err != nil {
		return nil, err
	}
	if a, err := getACL(c, ns.Name); err == nil {
		w.acls[ns.ID] = a
	}
	return w.view(ns), nil
}

// renameShare renames the share and, when the folder on the pool has the
// same name, the folder too. The access list is carried over.
func renameShare(c *web.Ctx, w *world, s tnShare, v ShareView, newName string) error {
	acl, aclErr := getACL(c, s.Name)
	newPath := ""
	oldDS := v.Dataset
	newDS := ""
	if v.OwnFolder && path.Base(oldDS) == s.Name {
		cand := path.Dir(oldDS) + "/" + newName
		taken := false
		for _, d := range w.datasets {
			taken = taken || d.ID == cand
		}
		if !taken {
			if err := c.Call("pool.dataset.rename", nil, oldDS, map[string]any{"new_name": cand, "force": true}); err == nil {
				newDS = cand
				newPath = path.Dir(path.Clean(s.Path)) + "/" + newName
			}
			// If the folder cannot be renamed (busy, older TrueNAS), only the share name changes.
		}
	}
	upd := map[string]any{"name": newName}
	if newPath != "" {
		upd["path"] = newPath
	}
	if err := c.Call("sharing.smb.update", nil, s.ID, upd); err != nil {
		if newDS != "" {
			_ = c.Call("pool.dataset.rename", nil, newDS, map[string]any{"new_name": oldDS, "force": true})
		}
		return err
	}
	if aclErr == nil {
		// Samba keeps share access lists by share name: set it again under the new one.
		_ = setACL(c, newName, rawACL(acl))
	}
	if newPath != "" {
		if n := w.nfsFor(s.Path); n != nil {
			_ = c.Call("sharing.nfs.update", nil, n.ID, map[string]any{"path": newPath})
		}
	}
	return nil
}

func deleteShare(c *web.Ctx) (any, error) {
	var in struct {
		DeleteFiles bool   `json:"delete_files"`
		Confirm     string `json:"confirm"`
	}
	if c.R.ContentLength > 0 {
		if err := c.Decode(&in); err != nil {
			return nil, err
		}
	}
	s, err := findShare(c, c.Path("name"))
	if err != nil {
		return nil, err
	}
	w, err := loadWorld(c, false)
	if err != nil {
		return nil, err
	}
	v := w.view(s)
	if in.DeleteFiles {
		if in.Confirm != s.Name {
			return nil, fail(http.StatusBadRequest, "Type the folder name %s exactly to delete it and its files.", s.Name)
		}
		if !v.OwnFolder {
			return nil, web.Fail(http.StatusBadRequest, "This shared folder is part of a bigger folder, so OpenHex can only stop sharing it. Its files stay where they are.")
		}
		for _, d := range w.datasets {
			if strings.HasPrefix(d.ID, v.Dataset+"/") {
				return nil, fail(http.StatusBadRequest, "The folder holds another folder with its own settings (%s). Delete that one first.", d.ID)
			}
		}
		for _, o := range w.shares {
			if o.ID != s.ID && within(path.Clean(o.Path), path.Clean(s.Path)) {
				return nil, fail(http.StatusBadRequest, "The shared folder %s lives inside this folder. Stop sharing it first.", o.Name)
			}
		}
	}
	if n := w.nfsFor(s.Path); n != nil {
		if err := c.Call("sharing.nfs.delete", nil, n.ID); err != nil {
			return nil, fail(http.StatusBadRequest, "Could not stop the Linux (NFS) sharing of this folder: %s.", reason(err))
		}
	}
	if err := c.Call("sharing.smb.delete", nil, s.ID); err != nil {
		return nil, err
	}
	if !in.DeleteFiles {
		return map[string]any{"ok": true, "message": fmt.Sprintf("%s is no longer shared. Its files are still on pool %s.", s.Name, v.Pool)}, nil
	}
	if err := c.Call("pool.dataset.delete", nil, v.Dataset, map[string]any{"recursive": false}); err != nil {
		return nil, fail(http.StatusBadRequest, "%s is no longer shared, but its files could not be deleted: %s. Try again in a minute, or delete it under Storage.", s.Name, reason(err))
	}
	return map[string]any{"ok": true, "message": fmt.Sprintf("%s and its files were deleted.", s.Name)}, nil
}

func startService(c *web.Ctx) (any, error) {
	if err := ensureService(c, "cifs"); err != nil {
		return nil, fail(http.StatusBadRequest, "File sharing could not start: %s.", reason(err))
	}
	return map[string]any{"ok": true}, nil
}
