// Package people holds OpenHex's people API routes: the accounts that can
// sign in and open shared folders, simple groups, and "My account" (own
// password and two-step sign-in). Routes register in init() with
// web.Handle; see ARCHITECTURE.md.
//
// TrueNAS calls used (25.10 and 27): user.query, user.get_instance,
// user.create, user.update, user.delete, user.set_password,
// user.renew_2fa_secret, user.unset_2fa_secret, group.query, group.create,
// group.update, group.delete, auth.me, auth.twofactor.config,
// auth.twofactor.update, sharing.smb.query, sharing.smb.getacl,
// pool.dataset.query. Administrator rights are granted the way the TrueNAS
// web interface does it: membership of the builtin_administrators group,
// which the built-in "Local Administrator" privilege maps to FULL_ADMIN.
package people

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

func init() {
	web.Handle("GET /api/people", overview)
	web.Handle("GET /api/people/username-check", usernameCheck)
	web.Handle("POST /api/people/users", createPerson)
	web.Handle("GET /api/people/users/{username}", getPerson)
	web.Handle("PUT /api/people/users/{username}", updatePerson)
	web.Handle("DELETE /api/people/users/{username}", deletePerson)
	web.Handle("POST /api/people/groups", createGroup)
	web.Handle("PUT /api/people/groups/{id}", updateGroup)
	web.Handle("DELETE /api/people/groups/{id}", deleteGroup)
	web.Handle("GET /api/people/me", getMe)
	web.Handle("POST /api/people/me/password", changeMyPassword)
	web.Handle("POST /api/people/me/twofactor/start", startTwoFactor)
	web.Handle("POST /api/people/me/twofactor/verify", verifyTwoFactor)
	web.Handle("DELETE /api/people/me/twofactor", turnOffTwoFactor)
	web.Handle("PUT /api/people/twofactor-policy", setTwoFactorPolicy)
}

const (
	adminGroupName = "builtin_administrators"
	adminUID       = 950 // truenas_admin (ADMIN_UID in TrueNAS)
	mainAdminName  = "truenas_admin"
	fullAdminRole  = "FULL_ADMIN"
)

// ---- TrueNAS shapes ----

type tnUser struct {
	ID               int      `json:"id"`
	UID              int      `json:"uid"`
	Username         string   `json:"username"`
	FullName         string   `json:"full_name"`
	Email            *string  `json:"email"`
	Builtin          bool     `json:"builtin"`
	Immutable        bool     `json:"immutable"`
	Local            bool     `json:"local"`
	SMB              bool     `json:"smb"`
	Locked           bool     `json:"locked"`
	PasswordDisabled bool     `json:"password_disabled"`
	Home             string   `json:"home"`
	Groups           []int    `json:"groups"`
	Roles            []string `json:"roles"`
	SID              *string  `json:"sid"`
	SSHPubKey        *string  `json:"sshpubkey"`
	TwoFactor        *bool    `json:"twofactor_auth_configured"`
	Group            *struct {
		ID   int    `json:"id"`
		GID  int    `json:"bsdgrp_gid"`
		Name string `json:"bsdgrp_group"`
	} `json:"group"`
}

type tnGroup struct {
	ID      int     `json:"id"`
	GID     int     `json:"gid"`
	Name    string  `json:"name"`
	Builtin bool    `json:"builtin"`
	Local   bool    `json:"local"`
	SMB     bool    `json:"smb"`
	Users   []int   `json:"users"`
	SID     *string `json:"sid"`
}

type tnShare struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	Enabled *bool  `json:"enabled"`
}

// ---- views ----

// Person is one account as the people page shows it.
type Person struct {
	ID        int    `json:"id"`
	Username  string `json:"username"`
	FullName  string `json:"full_name"`
	Email     string `json:"email"`
	Admin     bool   `json:"admin"`
	MainAdmin bool   `json:"main_admin"`
	Locked    bool   `json:"locked"`
	SMB       bool   `json:"smb"`
	Me        bool   `json:"me"`
	// System is true for TrueNAS's own administrator account (truenas_admin):
	// it can't be removed, and its file sharing and home folder are fixed.
	System  bool     `json:"system"`
	Groups  []string `json:"groups"`
	Folders []Folder `json:"folders"`
	// Detail only.
	TwoFactor   *bool        `json:"twofactor,omitempty"`
	Home        string       `json:"home,omitempty"`
	HasHome     bool         `json:"has_home"`
	SSHKey      string       `json:"ssh_key,omitempty"`
	HomeChoices []HomeChoice `json:"home_choices,omitempty"`
}

// Folder is a shared folder a person can open.
type Folder struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Access string `json:"access"` // FULL, CHANGE, READ
}

// GroupView is a group as the page shows it.
type GroupView struct {
	ID      int      `json:"id"`
	Name    string   `json:"name"`
	Members []string `json:"members"`
}

// HomeChoice is a shared folder that can hold a person's home folder.
type HomeChoice struct {
	Path  string `json:"path"`
	Label string `json:"label"`
}

// ---- loading ----

type state struct {
	me         string
	users      []tnUser
	groups     []tnGroup
	adminGroup *tnGroup
	shares     []tnShare
	acls       map[string][]ShareACE
	sharesOK   bool
}

func isDenied(err error) bool {
	var te *truenas.Error
	if !errors.As(err, &te) {
		return false
	}
	m := te.Error() + " " + te.Message + " " + te.Data.Errname
	return strings.Contains(m, "Not authorized") || strings.Contains(m, "EACCES") || strings.Contains(m, "EPERM") ||
		strings.Contains(m, "not authorized") || strings.Contains(m, "currently authenticated credential")
}

func methodMissing(err error) bool {
	var te *truenas.Error
	if !errors.As(err, &te) {
		return false
	}
	return te.Code == -32601 || strings.Contains(te.Message, "Method does not exist") || strings.Contains(te.Error(), "Method does not exist")
}

var errNotManager = web.Fail(http.StatusForbidden,
	"Only people who can manage this NAS can see and change other accounts. You can still change your own password under My account.")

func load(c *web.Ctx, withShares bool) (*state, error) {
	st := &state{me: c.User, acls: map[string][]ShareACE{}}
	if err := c.Call("user.query", &st.users, [][]any{{"local", "=", true}}); err != nil {
		if isDenied(err) {
			return nil, errNotManager
		}
		return nil, err
	}
	if err := c.Call("group.query", &st.groups, [][]any{{"local", "=", true}}); err != nil {
		if isDenied(err) {
			return nil, errNotManager
		}
		return nil, err
	}
	for i := range st.users {
		st.users[i].fixImmutable()
	}
	for i := range st.groups {
		if st.groups[i].Name == adminGroupName {
			st.adminGroup = &st.groups[i]
		}
	}
	if withShares {
		st.loadShares(c)
	}
	return st, nil
}

// loadShares reads SMB shares and their access lists. Missing methods (an
// older system, or no sharing support) mean no folders are listed.
func (st *state) loadShares(c *web.Ctx) {
	if err := c.Call("sharing.smb.query", &st.shares); err != nil {
		st.shares = nil
		return
	}
	st.sharesOK = true
	for _, sh := range st.shares {
		if sh.Enabled != nil && !*sh.Enabled {
			continue
		}
		var acl struct {
			ACL []ShareACE `json:"share_acl"`
		}
		if err := c.Call("sharing.smb.getacl", &acl, map[string]any{"share_name": sh.Name}); err == nil {
			st.acls[sh.Name] = acl.ACL
		}
	}
}

func (st *state) user(name string) (*tnUser, error) {
	for i := range st.users {
		if st.users[i].Username == name {
			return &st.users[i], nil
		}
	}
	return nil, web.Fail(http.StatusNotFound, fmt.Sprintf("There is no person with the username %q.", name))
}

// person finds an account the people page may change.
func (st *state) person(name string) (*tnUser, error) {
	u, err := st.user(name)
	if err != nil {
		return nil, err
	}
	if u.Builtin || !u.Local {
		return nil, web.Fail(http.StatusForbidden, fmt.Sprintf("%s is an account TrueNAS uses for itself. It can't be changed here.", name))
	}
	return u, nil
}

func (st *state) group(id int) *tnGroup {
	for i := range st.groups {
		if st.groups[i].ID == id {
			return &st.groups[i]
		}
	}
	return nil
}

func (st *state) isAdmin(u *tnUser) bool {
	for _, r := range u.Roles {
		if r == fullAdminRole {
			return true
		}
	}
	return st.adminGroup != nil && hasInt(u.Groups, st.adminGroup.ID)
}

// otherActiveAdmins counts accounts other than u that can manage the NAS and sign in.
func (st *state) otherActiveAdmins(u *tnUser) int {
	n := 0
	for i := range st.users {
		o := &st.users[i]
		if o.ID != u.ID && !o.Locked && !o.PasswordDisabled && st.isAdmin(o) {
			n++
		}
	}
	return n
}

// takenName says whether a username or group name is already used.
func (st *state) takenName(name string) string {
	for _, u := range st.users {
		if strings.EqualFold(u.Username, name) {
			return fmt.Sprintf("The username %q is already taken. Try another.", name)
		}
	}
	for _, g := range st.groups {
		if strings.EqualFold(g.Name, name) {
			return fmt.Sprintf("There is already a group called %q, so it can't be used as a username. Try another.", name)
		}
	}
	return ""
}

// visibleGroups are the groups people make themselves: not TrueNAS's own,
// and not the personal group TrueNAS makes for each account.
func (st *state) visibleGroups() []GroupView {
	out := []GroupView{}
	for _, g := range st.groups {
		if g.Builtin || !g.Local || st.personalGroup(g) {
			continue
		}
		v := GroupView{ID: g.ID, Name: g.Name, Members: []string{}}
		for _, id := range g.Users {
			for _, u := range st.users {
				if u.ID == id && !u.Builtin {
					v.Members = append(v.Members, u.Username)
				}
			}
		}
		sort.Strings(v.Members)
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

func (st *state) personalGroup(g tnGroup) bool {
	for _, u := range st.users {
		if u.Group != nil && u.Group.ID == g.ID {
			return true
		}
		if u.Username == g.Name {
			return true
		}
	}
	return false
}

func (st *state) view(u *tnUser) Person {
	p := Person{ID: u.ID, Username: u.Username, FullName: u.FullName, Email: deref(u.Email), Admin: st.isAdmin(u),
		MainAdmin: u.Username == mainAdminName || u.UID == adminUID, Locked: u.Locked, SMB: u.SMB, Me: u.Username == st.me,
		System: u.Immutable, Groups: []string{}, Folders: []Folder{}}
	if p.MainAdmin && (p.FullName == "" || p.FullName == "Local Administrator") {
		p.FullName = "Administrator"
	}
	for _, g := range st.visibleGroups() {
		if hasString(g.Members, u.Username) {
			p.Groups = append(p.Groups, g.Name)
		}
	}
	p.Folders = st.folders(u)
	return p
}

func (st *state) identity(u *tnUser) Identity {
	id := Identity{Username: u.Username, UID: u.UID, SID: deref(u.SID)}
	ids := append([]int{}, u.Groups...)
	if u.Group != nil {
		ids = append(ids, u.Group.ID)
		id.GIDs = append(id.GIDs, u.Group.GID)
		id.GroupNames = append(id.GroupNames, u.Group.Name)
	}
	for _, g := range st.groups {
		if hasInt(ids, g.ID) || hasInt(g.Users, u.ID) || (u.Group == nil && g.Name == u.Username) {
			id.GIDs = append(id.GIDs, g.GID)
			id.GroupNames = append(id.GroupNames, g.Name)
			if g.SID != nil {
				id.GroupSIDs = append(id.GroupSIDs, *g.SID)
			}
		}
	}
	return id
}

func (st *state) folders(u *tnUser) []Folder {
	out := []Folder{}
	if !u.SMB || u.Locked {
		return out
	}
	id := st.identity(u)
	for _, sh := range st.shares {
		acl, ok := st.acls[sh.Name]
		if !ok {
			continue
		}
		if a := ShareAccess(id, acl); a != "" {
			out = append(out, Folder{Name: sh.Name, Path: sh.Path, Access: a})
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

func (st *state) people() []Person {
	out := []Person{}
	for i := range st.users {
		u := &st.users[i]
		if u.Builtin || !u.Local {
			continue
		}
		out = append(out, st.view(u))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].MainAdmin != out[j].MainAdmin {
			return out[i].MainAdmin
		}
		return strings.ToLower(out[i].FullName) < strings.ToLower(out[j].FullName)
	})
	return out
}

// ---- people ----

func overview(c *web.Ctx) (any, error) {
	st, err := load(c, true)
	if err != nil {
		return nil, err
	}
	return map[string]any{"me": c.User, "people": st.people(), "groups": st.visibleGroups(),
		"shares_known": st.sharesOK}, nil
}

func usernameCheck(c *web.Ctx) (any, error) {
	st, err := load(c, false)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(c.R.URL.Query().Get("name"))
	if full := c.R.URL.Query().Get("full_name"); name == "" && full != "" {
		name = SuggestUsername(full, func(s string) bool { return st.takenName(s) != "" })
		return map[string]any{"ok": name != "", "suggestion": name, "problem": ""}, nil
	}
	problem := CheckUsername(name, st.takenName)
	return map[string]any{"ok": problem == "", "problem": problem}, nil
}

func getPerson(c *web.Ctx) (any, error) {
	st, err := load(c, true)
	if err != nil {
		return nil, err
	}
	u, err := st.person(c.Path("username"))
	if err != nil {
		return nil, err
	}
	fillUser(c, u)
	p := st.view(u)
	p.TwoFactor = u.TwoFactor
	p.Home = u.Home
	p.HasHome = keyAllowed(u, u.Home)
	p.SSHKey = deref(u.SSHPubKey)
	if !p.HasHome {
		p.HomeChoices = homeChoices(c)
	}
	return p, nil
}

// fixImmutable applies TrueNAS's own rule (account.py: builtin or uid 950),
// for versions whose user.query lacks the field.
func (u *tnUser) fixImmutable() {
	u.Immutable = u.Immutable || u.Builtin || u.UID == adminUID
}

// keyAllowed mirrors TrueNAS: SSH keys live in a home folder on a pool,
// except for root and truenas_admin, whose home is on the boot drive.
func keyAllowed(u *tnUser, home string) bool {
	return strings.HasPrefix(home, "/mnt/") || u.UID == 0 || u.UID == adminUID
}

// fillUser reads every field of an account with user.get_instance (the SSH
// key, two-step sign-in state and primary group are not always in user.query).
func fillUser(c *web.Ctx, u *tnUser) {
	var full tnUser
	if err := c.Call("user.get_instance", &full, u.ID); err == nil && full.ID == u.ID {
		if full.Roles == nil {
			full.Roles = u.Roles
		}
		if full.Groups == nil {
			full.Groups = u.Groups
		}
		*u = full
		u.fixImmutable()
	}
}

// homeChoices lists shared folders that can hold home folders.
func homeChoices(c *web.Ctx) []HomeChoice {
	var ds []struct {
		ID         string `json:"id"`
		Mountpoint string `json:"mountpoint"`
	}
	out := []HomeChoice{}
	if c.Call("pool.dataset.query", &ds, []any{}, map[string]any{"select": []string{"id", "mountpoint"}}) != nil {
		return out
	}
	for _, d := range ds {
		if d.Mountpoint == "" || !strings.HasPrefix(d.Mountpoint, "/mnt/") || strings.Contains(d.ID, "/ix-") ||
			strings.Contains(d.ID, "/.") || strings.Contains(d.ID, "ix-applications") {
			continue
		}
		out = append(out, HomeChoice{Path: d.Mountpoint, Label: d.ID})
	}
	return out
}

type personIn struct {
	FullName string `json:"full_name"`
	Username string `json:"username"`
	Password string `json:"password"`
	Email    string `json:"email"`
	Admin    bool   `json:"admin"`
	SMB      *bool  `json:"smb"`
}

func createPerson(c *web.Ctx) (any, error) {
	var in personIn
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	in.FullName = strings.TrimSpace(in.FullName)
	in.Username = strings.TrimSpace(in.Username)
	in.Email = strings.TrimSpace(in.Email)
	st, err := load(c, false)
	if err != nil {
		return nil, err
	}
	for _, msg := range []string{CheckFullName(in.FullName), CheckUsername(in.Username, st.takenName),
		CheckPassword(in.Password, in.Username), CheckEmail(in.Email)} {
		if msg != "" {
			return nil, web.Fail(http.StatusBadRequest, msg)
		}
	}
	smb := in.SMB == nil || *in.SMB
	groups := []int{}
	if in.Admin {
		if st.adminGroup == nil {
			return nil, web.Fail(http.StatusConflict, "TrueNAS has no administrators group, so this person can't be made an administrator here.")
		}
		groups = append(groups, st.adminGroup.ID)
	}
	var email any
	if in.Email != "" {
		email = in.Email
	}
	var out tnUser
	err = c.Call("user.create", &out, map[string]any{
		"username": in.Username, "full_name": in.FullName, "password": in.Password, "email": email,
		"group_create": true, "smb": smb, "groups": groups,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "username": in.Username, "id": out.ID}, nil
}

type updateIn struct {
	FullName *string `json:"full_name"`
	Email    *string `json:"email"`
	Password *string `json:"password"`
	Locked   *bool   `json:"locked"`
	Admin    *bool   `json:"admin"`
	SMB      *bool   `json:"smb"`
	SSHKey   *string `json:"ssh_key"`
	Home     *string `json:"home"`
}

func updatePerson(c *web.Ctx) (any, error) {
	var in updateIn
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	st, err := load(c, false)
	if err != nil {
		return nil, err
	}
	u, err := st.person(c.Path("username"))
	if err != nil {
		return nil, err
	}
	if in.SSHKey != nil || in.Home != nil {
		fillUser(c, u)
	}
	me := u.Username == c.User
	admin := st.isAdmin(u)
	upd := map[string]any{}

	if in.FullName != nil {
		name := strings.TrimSpace(*in.FullName)
		if msg := CheckFullName(name); msg != "" {
			return nil, web.Fail(http.StatusBadRequest, msg)
		}
		upd["full_name"] = name
	}
	if in.Email != nil {
		e := strings.TrimSpace(*in.Email)
		if msg := CheckEmail(e); msg != "" {
			return nil, web.Fail(http.StatusBadRequest, msg)
		}
		if e == "" {
			upd["email"] = nil
		} else {
			upd["email"] = e
		}
	}
	if in.Password != nil {
		if me {
			return nil, web.Fail(http.StatusBadRequest, "To change your own password, use My account. It asks for your current password first.")
		}
		if msg := CheckPassword(*in.Password, u.Username); msg != "" {
			return nil, web.Fail(http.StatusBadRequest, msg)
		}
		upd["password"] = *in.Password
	}
	if in.SMB != nil && *in.SMB != u.SMB {
		if u.Immutable {
			return nil, web.Fail(http.StatusBadRequest, "File sharing can't be changed for TrueNAS's own administrator account.")
		}
		if *in.SMB && in.Password == nil {
			return nil, web.Fail(http.StatusBadRequest, "To let this person open shared folders, also set a new password for them. TrueNAS needs it to make the file-sharing sign-in.")
		}
		upd["smb"] = *in.SMB
	}
	losesAdmin := false
	if in.Admin != nil && *in.Admin != admin {
		if !*in.Admin && me {
			return nil, web.Fail(http.StatusBadRequest, "You can't take away your own right to manage this NAS. Ask another administrator to do it.")
		}
		if st.adminGroup == nil {
			return nil, web.Fail(http.StatusConflict, "TrueNAS has no administrators group, so administrator rights can't be changed here.")
		}
		groups := []int{}
		for _, g := range u.Groups {
			if g != st.adminGroup.ID {
				groups = append(groups, g)
			}
		}
		if *in.Admin {
			groups = append(groups, st.adminGroup.ID)
		} else {
			losesAdmin = true
		}
		upd["groups"] = groups
	}
	if in.Locked != nil && *in.Locked != u.Locked {
		if *in.Locked && me {
			return nil, web.Fail(http.StatusBadRequest, "You can't lock your own account while you are using it.")
		}
		if *in.Locked && admin {
			losesAdmin = true
		}
		upd["locked"] = *in.Locked
	}
	if losesAdmin && admin && st.otherActiveAdmins(u) == 0 {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("%s is the only person who can manage this NAS. Give someone else that right first, or nobody could manage it any more.", u.Username))
	}
	home := u.Home
	if in.Home != nil && *in.Home != "" && *in.Home != u.Home {
		if keyAllowed(u, u.Home) {
			return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("%s already has a home folder at %s. It can't be moved here.", u.Username, u.Home))
		}
		ok := false
		for _, h := range homeChoices(c) {
			if h.Path == *in.Home {
				ok = true
			}
		}
		if !ok {
			return nil, web.Fail(http.StatusBadRequest, "Pick one of your shared folders for the home folder.")
		}
		upd["home"] = *in.Home
		upd["home_create"] = true
		home = *in.Home + "/" + u.Username
	}
	if in.SSHKey != nil {
		keys, msg := CleanSSHKeys(*in.SSHKey)
		if msg != "" {
			return nil, web.Fail(http.StatusBadRequest, msg)
		}
		if keys != "" && !keyAllowed(u, home) {
			return nil, web.Fail(http.StatusBadRequest, "An SSH key needs a home folder on one of your pools. Pick where it goes under Home folder.")
		}
		if keys != deref(u.SSHPubKey) {
			if keys == "" {
				upd["sshpubkey"] = nil
			} else {
				upd["sshpubkey"] = keys
			}
		}
	}
	if len(upd) == 0 {
		return map[string]any{"ok": true, "changed": false}, nil
	}
	if err := c.Call("user.update", nil, u.ID, upd); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "changed": true}, nil
}

func deletePerson(c *web.Ctx) (any, error) {
	var in struct {
		Confirm     string `json:"confirm"`
		DeleteGroup *bool  `json:"delete_group"`
	}
	if c.R.ContentLength != 0 {
		if err := c.Decode(&in); err != nil {
			return nil, err
		}
	}
	st, err := load(c, false)
	if err != nil {
		return nil, err
	}
	u, err := st.person(c.Path("username"))
	if err != nil {
		return nil, err
	}
	if in.Confirm != u.Username {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("Type %s to confirm.", u.Username))
	}
	if u.Username == c.User {
		return nil, web.Fail(http.StatusBadRequest, "You can't remove your own account while you are using it. Ask another administrator.")
	}
	if u.Immutable {
		return nil, web.Fail(http.StatusForbidden, fmt.Sprintf("%s is TrueNAS's own administrator account and can't be removed. You can lock it instead once someone else can manage the NAS.", u.Username))
	}
	if st.isAdmin(u) && st.otherActiveAdmins(u) == 0 {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("%s is the only person who can manage this NAS. Give someone else that right first.", u.Username))
	}
	delGroup := in.DeleteGroup == nil || *in.DeleteGroup
	if err := c.Call("user.delete", nil, u.ID, map[string]any{"delete_group": delGroup}); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// ---- groups ----

type groupIn struct {
	Name    *string  `json:"name"`
	Members []string `json:"members"`
	Confirm string   `json:"confirm"`
}

func (st *state) memberIDs(names []string) ([]int, error) {
	ids := []int{}
	for _, n := range names {
		u, err := st.user(n)
		if err != nil {
			return nil, err
		}
		if u.Builtin {
			return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("%s is an account TrueNAS uses for itself and can't be put in a group here.", n))
		}
		if !hasInt(ids, u.ID) {
			ids = append(ids, u.ID)
		}
	}
	return ids, nil
}

func (st *state) takenGroup(name string) string {
	for _, g := range st.groups {
		if strings.EqualFold(g.Name, name) {
			return fmt.Sprintf("There is already a group called %q.", name)
		}
	}
	for _, u := range st.users {
		if strings.EqualFold(u.Username, name) {
			return fmt.Sprintf("%q is someone's username. Pick another group name.", name)
		}
	}
	return ""
}

func createGroup(c *web.Ctx) (any, error) {
	var in groupIn
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	st, err := load(c, false)
	if err != nil {
		return nil, err
	}
	name := ""
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
	}
	if msg := CheckGroupName(name, st.takenGroup); msg != "" {
		return nil, web.Fail(http.StatusBadRequest, msg)
	}
	ids, err := st.memberIDs(in.Members)
	if err != nil {
		return nil, err
	}
	var id int
	if err := c.Call("group.create", &id, map[string]any{"name": name, "smb": true, "users": ids}); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "id": id}, nil
}

func (st *state) editableGroup(c *web.Ctx) (*tnGroup, error) {
	id, err := strconv.Atoi(c.Path("id"))
	if err != nil {
		return nil, web.Fail(http.StatusBadRequest, "Bad group id")
	}
	g := st.group(id)
	if g == nil {
		return nil, web.Fail(http.StatusNotFound, "That group no longer exists.")
	}
	if g.Builtin || !g.Local || st.personalGroup(*g) {
		return nil, web.Fail(http.StatusForbidden, fmt.Sprintf("%s is a group TrueNAS manages itself. It can't be changed here.", g.Name))
	}
	return g, nil
}

func updateGroup(c *web.Ctx) (any, error) {
	var in groupIn
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	st, err := load(c, false)
	if err != nil {
		return nil, err
	}
	g, err := st.editableGroup(c)
	if err != nil {
		return nil, err
	}
	upd := map[string]any{}
	if in.Name != nil && strings.TrimSpace(*in.Name) != g.Name {
		name := strings.TrimSpace(*in.Name)
		if msg := CheckGroupName(name, st.takenGroup); msg != "" {
			return nil, web.Fail(http.StatusBadRequest, msg)
		}
		upd["name"] = name
	}
	if in.Members != nil {
		ids, err := st.memberIDs(in.Members)
		if err != nil {
			return nil, err
		}
		// Keep members this page does not show (such as TrueNAS's own accounts).
		for _, id := range g.Users {
			for _, u := range st.users {
				if u.ID == id && u.Builtin && !hasInt(ids, id) {
					ids = append(ids, id)
				}
			}
		}
		upd["users"] = ids
	}
	if len(upd) == 0 {
		return map[string]any{"ok": true}, nil
	}
	if err := c.Call("group.update", nil, g.ID, upd); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func deleteGroup(c *web.Ctx) (any, error) {
	var in groupIn
	if c.R.ContentLength != 0 {
		if err := c.Decode(&in); err != nil {
			return nil, err
		}
	}
	st, err := load(c, false)
	if err != nil {
		return nil, err
	}
	g, err := st.editableGroup(c)
	if err != nil {
		return nil, err
	}
	if in.Confirm != g.Name {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("Type %s to confirm.", g.Name))
	}
	if err := c.Call("group.delete", nil, g.ID, map[string]any{"delete_users": false}); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// ---- my account ----

type meInfo struct {
	Name      string `json:"pw_name"`
	Gecos     string `json:"pw_gecos"`
	Privilege struct {
		Roles rolesList `json:"roles"`
	} `json:"privilege"`
	TwoFactor *struct {
		Configured bool `json:"secret_configured"`
	} `json:"two_factor_config"`
}

// rolesList decodes roles sent as a list or as {"$set": [...]}.
type rolesList []string

func (r *rolesList) UnmarshalJSON(b []byte) error {
	var list []string
	if err := json.Unmarshal(b, &list); err == nil {
		*r = list
		return nil
	}
	var set struct {
		Set []string `json:"$set"`
	}
	if err := json.Unmarshal(b, &set); err != nil {
		return nil // unknown shape: no roles
	}
	*r = set.Set
	return nil
}

func myInfo(c *web.Ctx) (meInfo, bool, error) {
	var me meInfo
	if err := c.Call("auth.me", &me); err != nil {
		return me, false, err
	}
	if me.Name == "" {
		me.Name = c.User
	}
	admin := hasString(me.Privilege.Roles, fullAdminRole)
	return me, admin, nil
}

// myTwoFactor says whether the signed-in account has two-step sign-in set up.
func myTwoFactor(c *web.Ctx, me meInfo) bool {
	if me.TwoFactor != nil {
		return me.TwoFactor.Configured
	}
	var rows []tnUser
	if c.Call("user.query", &rows, [][]any{{"username", "=", me.Name}}) != nil || len(rows) != 1 {
		return false
	}
	if rows[0].TwoFactor != nil {
		return *rows[0].TwoFactor
	}
	var full tnUser
	if c.Call("user.get_instance", &full, rows[0].ID) == nil && full.TwoFactor != nil {
		return *full.TwoFactor
	}
	return false
}

// nasRequiresTwoFactor reads the system-wide setting. nil means it could not be read.
func nasRequiresTwoFactor(c *web.Ctx) *bool {
	var cfg struct {
		Enabled bool `json:"enabled"`
	}
	if c.Call("auth.twofactor.config", &cfg) != nil {
		return nil
	}
	return &cfg.Enabled
}

func getMe(c *web.Ctx) (any, error) {
	me, admin, err := myInfo(c)
	if err != nil {
		return nil, err
	}
	full := me.Gecos
	if me.Name == mainAdminName && (full == "" || full == "Local Administrator") {
		full = "Administrator"
	}
	return map[string]any{
		"username": me.Name, "full_name": full, "admin": admin,
		"twofactor": map[string]any{
			"configured": myTwoFactor(c, me), "nas_requires": nasRequiresTwoFactor(c), "can_turn_off": admin,
			"can_change_policy": admin,
		},
	}, nil
}

func changeMyPassword(c *web.Ctx) (any, error) {
	var in struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	if in.Current == "" {
		return nil, web.Fail(http.StatusBadRequest, "Enter your current password.")
	}
	if msg := CheckPassword(in.New, c.User); msg != "" {
		return nil, web.Fail(http.StatusBadRequest, msg)
	}
	if in.New == in.Current {
		return nil, web.Fail(http.StatusBadRequest, "The new password is the same as the current one.")
	}
	err := c.Call("user.set_password", nil, map[string]any{"username": c.User, "old_password": in.Current, "new_password": in.New})
	if err != nil {
		if strings.Contains(err.Error(), "failed to validate password") {
			return nil, web.Fail(http.StatusBadRequest, "Your current password is not right.")
		}
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func startTwoFactor(c *web.Ctx) (any, error) {
	var out struct {
		Config struct {
			URI      *string `json:"provisioning_uri"`
			Interval int     `json:"interval"`
			Digits   int     `json:"otp_digits"`
		} `json:"twofactor_config"`
	}
	if err := c.Call("user.renew_2fa_secret", &out, c.User, map[string]any{"otp_digits": 6, "interval": 30}); err != nil {
		return nil, err
	}
	uri := deref(out.Config.URI)
	secret := SecretFromURI(uri)
	if secret == "" {
		return nil, web.Fail(http.StatusBadGateway, "TrueNAS did not hand back a code to set up. Try again.")
	}
	if out.Config.Digits == 0 {
		out.Config.Digits = 6
	}
	if out.Config.Interval == 0 {
		out.Config.Interval = 30
	}
	return map[string]any{"uri": uri, "secret": secret, "digits": out.Config.Digits, "interval": out.Config.Interval}, nil
}

func verifyTwoFactor(c *web.Ctx) (any, error) {
	var in struct {
		Secret   string `json:"secret"`
		Code     string `json:"code"`
		Digits   int    `json:"digits"`
		Interval int    `json:"interval"`
		Require  bool   `json:"require"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Code) == "" {
		return nil, web.Fail(http.StatusBadRequest, "Enter the code your authenticator app shows.")
	}
	if !VerifyTOTP(in.Secret, in.Code, in.Digits, in.Interval, time.Now()) {
		return nil, web.Fail(http.StatusBadRequest, "That code did not match. Check that your phone's clock is right and enter the newest code.")
	}
	_, admin, err := myInfo(c)
	if err != nil {
		return nil, err
	}
	req := nasRequiresTwoFactor(c)
	if in.Require && admin && req != nil && !*req {
		if err := c.Call("auth.twofactor.update", nil, map[string]any{"enabled": true}); err != nil {
			return nil, err
		}
		t := true
		req = &t
	}
	return map[string]any{"ok": true, "nas_requires": req}, nil
}

func turnOffTwoFactor(c *web.Ctx) (any, error) {
	if err := c.Call("user.unset_2fa_secret", nil, c.User); err != nil {
		if isDenied(err) {
			return nil, web.Fail(http.StatusForbidden, "Only an administrator can turn off two-step sign-in. Ask one to do it for you.")
		}
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func setTwoFactorPolicy(c *web.Ctx) (any, error) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	me, admin, err := myInfo(c)
	if err != nil {
		return nil, err
	}
	if !admin {
		return nil, web.Fail(http.StatusForbidden, "Only an administrator can change this.")
	}
	if in.Enabled && !myTwoFactor(c, me) {
		return nil, web.Fail(http.StatusBadRequest, "Set up two-step sign-in for your own account first, so you know it works before you require it.")
	}
	if err := c.Call("auth.twofactor.update", nil, map[string]any{"enabled": in.Enabled}); err != nil {
		if isDenied(err) {
			return nil, web.Fail(http.StatusForbidden, "Your account is not allowed to change this.")
		}
		return nil, err
	}
	return map[string]any{"ok": true, "nas_requires": in.Enabled}, nil
}

// ---- small helpers ----

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func hasInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func hasString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
