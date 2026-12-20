package fake

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
)

// Accounts and groups for the people feature: user.create/update/delete,
// user.get_instance, user.set_password, two-step sign-in
// (user.renew_2fa_secret, user.unset_2fa_secret, auth.twofactor.*) and
// group.create/update/delete. Shapes follow TrueNAS 25.10 / 27
// (api/v25_10_5/user.py, group.py, auth_two_factor.py).
//
// Feature state lives in s.Ext under "people." keys. A locked account's
// password is parked in "people.locked" so auth.login_ex refuses it.

// peopleExtra holds user fields that fake.User does not carry.
type peopleExtra struct {
	SSHKey   *string
	Secret   string
	Digits   int
	Interval int
	// Set by user.create when given (backup buddy sign-ins).
	Shell        string
	SudoNoPasswd []string
	PwDisabled   bool
	HomeMode     string
}

const peopleDefaultHome = "/var/empty"

var (
	peopleUserRE  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
	peopleGroupRE = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_.-]*$`)
)

func (s *Server) peopleExtras() map[int]*peopleExtra {
	m, ok := s.Ext["people.extra"].(map[int]*peopleExtra)
	if !ok {
		m = map[int]*peopleExtra{}
		s.Ext["people.extra"] = m
	}
	return m
}

func (s *Server) peopleExtra(id int) *peopleExtra {
	m := s.peopleExtras()
	if m[id] == nil {
		m[id] = &peopleExtra{Digits: 6, Interval: 30}
	}
	return m[id]
}

func (s *Server) peopleLocked() map[string]string {
	m, ok := s.Ext["people.locked"].(map[string]string)
	if !ok {
		m = map[string]string{}
		s.Ext["people.locked"] = m
	}
	return m
}

func (s *Server) peopleUserByID(id int) *User {
	for _, u := range s.Users {
		if u.ID == id {
			return u
		}
	}
	return nil
}

func (s *Server) peopleGroupByID(id int) *Group {
	for _, g := range s.Groups {
		if g.ID == id {
			return g
		}
	}
	return nil
}

func (s *Server) peopleGroupByName(name string) *Group {
	for _, g := range s.Groups {
		if g.Name == name {
			return g
		}
	}
	return nil
}

// peopleIsAdmin: member of builtin_administrators (which maps to FULL_ADMIN).
func (s *Server) peopleIsAdmin(u *User) bool {
	g := s.peopleGroupByName("builtin_administrators")
	return g != nil && containsInt(groupsOf(s, u), g.ID)
}

func (s *Server) peopleSetRoles(u *User) {
	if s.peopleIsAdmin(u) {
		u.Roles = []string{"FULL_ADMIN"}
	} else {
		u.Roles = []string{}
	}
}

// peopleActiveAdmins counts unlocked administrators other than skip.
func (s *Server) peopleActiveAdmins(skip *User) int {
	n := 0
	for _, u := range s.Users {
		if u != skip && !u.Locked && s.peopleIsAdmin(u) {
			n++
		}
	}
	return n
}

// peopleEntry renders a user the way user.get_instance / user.create do.
func (s *Server) peopleEntry(u *User) map[string]any {
	u.Groups = groupsOf(s, u)
	raw, _ := json.Marshal(u)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	x := s.peopleExtra(u.ID)
	var grp any
	if g := s.peopleGroupByID(u.Group); g != nil {
		grp = map[string]any{"id": g.ID, "bsdgrp_gid": g.GID, "bsdgrp_group": g.Name, "bsdgrp_builtin": g.Builtin}
	}
	m["group"] = grp
	m["sshpubkey"] = x.SSHKey
	m["twofactor_auth_configured"] = x.Secret != ""
	m["immutable"] = peopleImmutable(u)
	m["password_disabled"] = x.PwDisabled
	m["shell"] = "/usr/bin/zsh"
	if x.Shell != "" {
		m["shell"] = x.Shell
	}
	m["sid"] = nil
	m["api_keys"] = []any{}
	m["unixhash"] = "********"
	m["smbhash"] = "********"
	m["password_change_required"] = false
	m["sudo_commands"] = []any{}
	m["sudo_commands_nopasswd"] = []any{}
	if len(x.SudoNoPasswd) > 0 {
		m["sudo_commands_nopasswd"] = x.SudoNoPasswd
	}
	m["userns_idmap"] = nil
	if m["roles"] == nil {
		m["roles"] = []any{}
	}
	return m
}

// peopleSetMembership puts u in exactly the groups listed (secondary groups).
// peopleImmutable: built-in accounts and truenas_admin (uid 950), as in TrueNAS.
func peopleImmutable(u *User) bool { return u.Builtin || u.UID == 950 }

func (s *Server) peopleSetMembership(u *User, ids []int) error {
	for _, id := range ids {
		if s.peopleGroupByID(id) == nil {
			return Errorf("groups: group %d not found", id)
		}
	}
	for _, g := range s.Groups {
		keep := g.Users[:0]
		for _, m := range g.Users {
			if m != u.ID {
				keep = append(keep, m)
			}
		}
		g.Users = keep
		if containsInt(ids, g.ID) {
			g.Users = append(g.Users, u.ID)
		}
	}
	return nil
}

func peopleNextXID(used []int) int {
	n := 3000
	for _, v := range used {
		if v >= n {
			n = v + 1
		}
	}
	return n
}

func peopleCheckFullName(schema, name string) error {
	if strings.TrimSpace(name) == "" {
		return Errorf("%s.full_name: This field is required", schema)
	}
	if strings.ContainsAny(name, ":\n") {
		return Errorf("%s.full_name: The ':' character is not allowed.", schema)
	}
	if len(name) > 120 {
		return Errorf("%s.full_name: Cannot exceed 120 characters", schema)
	}
	return nil
}

func (s *Server) peopleSetPassword(u *User, pw string) {
	if u.Locked {
		s.peopleLocked()[u.Username] = pw
		delete(s.Passwords, u.Username)
		return
	}
	s.Passwords[u.Username] = pw
}

func (s *Server) peopleSetLocked(u *User, locked bool) {
	if locked == u.Locked {
		return
	}
	u.Locked = locked
	park := s.peopleLocked()
	if locked {
		if pw, ok := s.Passwords[u.Username]; ok {
			park[u.Username] = pw
			delete(s.Passwords, u.Username)
		}
		return
	}
	if pw, ok := park[u.Username]; ok {
		s.Passwords[u.Username] = pw
		delete(park, u.Username)
	}
}

// ---- two-step sign-in ----

func peopleTOTP(secret string, digits, interval int, t time.Time) string {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(secret))
	if err != nil {
		return ""
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(t.Unix()/int64(interval)))
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	mod := uint32(1)
	for i := 0; i < digits; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, v%mod)
}

func (s *Server) peopleTwoFactorOn() bool {
	on, _ := s.Ext["people.2fa.enabled"].(bool)
	return on
}

// peopleSyncOTP keeps s.OTP (what auth.login_ex_continue checks) equal to the
// current code of every account with a secret, while the NAS requires
// two-step sign-in. It only touches accounts it manages. Call with Mu held.
// It reports whether any code is live, and starts a ticker that keeps the
// codes fresh while one is.
func (s *Server) peopleSyncOTP() bool {
	managed, _ := s.Ext["people.otp-managed"].(map[string]bool)
	if managed == nil {
		managed = map[string]bool{}
		s.Ext["people.otp-managed"] = managed
	}
	live := false
	now := time.Now()
	seen := map[string]bool{}
	for id, x := range s.peopleExtras() {
		u := s.peopleUserByID(id)
		if u == nil || x.Secret == "" || !s.peopleTwoFactorOn() {
			continue
		}
		s.OTP[u.Username] = peopleTOTP(x.Secret, x.Digits, x.Interval, now)
		managed[u.Username] = true
		seen[u.Username] = true
		live = true
	}
	for name := range managed {
		if !seen[name] {
			delete(s.OTP, name)
			delete(managed, name)
		}
	}
	if live {
		if running, _ := s.Ext["people.otp-ticker"].(bool); !running {
			s.Ext["people.otp-ticker"] = true
			go func() {
				t := time.NewTicker(time.Second)
				defer t.Stop()
				for range t.C {
					s.Mu.Lock()
					if !s.peopleSyncOTP() {
						delete(s.Ext, "people.otp-ticker")
						s.Mu.Unlock()
						return
					}
					s.Mu.Unlock()
				}
			}()
		}
	}
	return live
}

func peopleSecret() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b) // 32 characters, like pyotp.random_base32
}

func (s *Server) peopleTwoFactorConfig(u *User) map[string]any {
	x := s.peopleExtra(u.ID)
	var uri any
	if x.Secret != "" {
		label := url.PathEscape("TrueNAS:" + u.Username + "-" + s.Hostname + "@TrueNAS")
		q := url.Values{"secret": {x.Secret}, "issuer": {"TrueNAS"}}
		if x.Digits != 6 {
			q.Set("digits", fmt.Sprint(x.Digits))
		}
		if x.Interval != 30 {
			q.Set("period", fmt.Sprint(x.Interval))
		}
		uri = "otpauth://totp/" + label + "?" + q.Encode()
	}
	return map[string]any{"provisioning_uri": uri, "secret_configured": x.Secret != "", "interval": x.Interval, "otp_digits": x.Digits}
}

func (s *Server) peopleCaller(sess *Session) (*User, bool) {
	u := s.FindUser(sess.User)
	return u, u != nil && s.peopleIsAdmin(u)
}

func init() {
	Register("user.get_instance", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		if err := Arg(p, 0, &id); err != nil {
			return nil, err
		}
		u := s.peopleUserByID(id)
		if u == nil {
			return nil, Errorf("User %d does not exist", id)
		}
		return s.peopleEntry(u), nil
	})

	Register("user.create", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			Username       string   `json:"username"`
			FullName       string   `json:"full_name"`
			Email          *string  `json:"email"`
			Password       *string  `json:"password"`
			RandomPassword bool     `json:"random_password"`
			PwDisabled     bool     `json:"password_disabled"`
			GroupCreate    bool     `json:"group_create"`
			Group          *int     `json:"group"`
			Groups         []int    `json:"groups"`
			SMB            *bool    `json:"smb"`
			Home           string   `json:"home"`
			HomeCreate     bool     `json:"home_create"`
			HomeMode       string   `json:"home_mode"`
			Locked         bool     `json:"locked"`
			SSHPubKey      *string  `json:"sshpubkey"`
			Shell          string   `json:"shell"`
			SudoNoPasswd   []string `json:"sudo_commands_nopasswd"`
		}
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		// user.shell_choices: /etc/shells entries under /usr/bin, and nologin.
		switch a.Shell {
		case "", "/usr/bin/bash", "/usr/bin/sh", "/usr/bin/zsh", "/usr/bin/dash", "/usr/bin/rbash", "/usr/sbin/nologin":
		default:
			return nil, Errorf("user_create.shell: Please select a valid shell.")
		}
		// validate_sudo_commands: ALL alone, or absolute, normalised executables.
		for i, cmd := range a.SudoNoPasswd {
			exe := strings.Fields(cmd)
			if len(exe) == 0 || (exe[0] != "ALL" && (!strings.HasPrefix(exe[0], "/") || path.Clean(exe[0]) != exe[0])) {
				return nil, Errorf("user_create.sudo_commands_nopasswd.%d: Executable must be an absolute path", i)
			}
			if exe[0] == "ALL" && len(a.SudoNoPasswd) != 1 {
				return nil, Errorf("user_create.sudo_commands_nopasswd.%d: ALL cannot be used with other commands", i)
			}
		}
		if a.Username == "" || len(a.Username) > 32 || !peopleUserRE.MatchString(a.Username) {
			return nil, Errorf("user_create.username: Valid characters are: letters, digits, '_', '-', '.'; cannot start with '-' or '.'")
		}
		if s.FindUser(a.Username) != nil {
			return nil, Errorf("user_create.username: The username %q already exists.", a.Username)
		}
		if err := peopleCheckFullName("user_create", a.FullName); err != nil {
			return nil, err
		}
		if a.Email != nil && !strings.Contains(*a.Email, "@") {
			return nil, Errorf("user_create.email: value is not a valid email address")
		}
		smb := a.SMB == nil || *a.SMB
		pw := ""
		switch {
		case a.PwDisabled:
			if smb {
				return nil, Errorf("user_create.smb: Password authentication may not be disabled for SMB users.")
			}
		case a.Password != nil && *a.Password != "":
			pw = *a.Password
		case a.RandomPassword:
			pw = peopleSecret()[:20]
		default:
			return nil, Errorf("user_create.password: Password is required")
		}
		if a.Home == "" {
			a.Home = peopleDefaultHome
		} else if a.HomeCreate && a.Home != peopleDefaultHome {
			// setup_homedir makes <home>/<username>.
			a.Home = path.Clean(a.Home) + "/" + a.Username
		}
		if a.SSHPubKey != nil && *a.SSHPubKey != "" && !strings.HasPrefix(a.Home, "/mnt") {
			return nil, Errorf("user_create.sshpubkey: %s: the user home directory must be set to a writable path located within a data pool.", a.Home)
		}
		groups := append([]int{}, a.Groups...)
		for _, id := range groups {
			if s.peopleGroupByID(id) == nil {
				return nil, Errorf("user_create.groups: Group %d not found", id)
			}
		}
		uids := []int{}
		for _, u := range s.Users {
			uids = append(uids, u.UID)
		}
		uid := peopleNextXID(uids)
		var primary *Group
		if a.GroupCreate {
			if s.peopleGroupByName(a.Username) != nil {
				return nil, Errorf("user_create.group: Group %s already exists", a.Username)
			}
		} else {
			if a.Group == nil || s.peopleGroupByID(*a.Group) == nil {
				return nil, Errorf("user_create.group: Enter either a group name or create a new group to continue.")
			}
			primary = s.peopleGroupByID(*a.Group)
		}
		if a.GroupCreate {
			gids := []int{}
			for _, g := range s.Groups {
				gids = append(gids, g.GID)
			}
			primary = &Group{ID: s.NextID("group"), GID: peopleNextXID(append(gids, uid-1)), Name: a.Username, Local: true}
			s.Groups = append(s.Groups, primary)
		}
		if smb {
			if bu := s.peopleGroupByName("builtin_users"); bu != nil && !containsInt(groups, bu.ID) {
				groups = append(groups, bu.ID)
			}
		}
		u := &User{ID: s.NextID("user"), UID: uid, Username: a.Username, FullName: a.FullName, Email: a.Email,
			Local: true, SMB: smb, Home: a.Home, Group: primary.ID}
		s.Users = append(s.Users, u)
		_ = s.peopleSetMembership(u, groups)
		s.peopleSetRoles(u)
		if !a.PwDisabled {
			s.Passwords[u.Username] = pw
		}
		if a.Locked {
			s.peopleSetLocked(u, true)
		}
		if a.SSHPubKey != nil && *a.SSHPubKey != "" {
			s.peopleExtra(u.ID).SSHKey = a.SSHPubKey
		}
		x := s.peopleExtra(u.ID)
		x.Shell, x.SudoNoPasswd, x.PwDisabled, x.HomeMode = a.Shell, a.SudoNoPasswd, a.PwDisabled, a.HomeMode
		e := s.peopleEntry(u)
		e["password"] = nil
		if a.RandomPassword {
			e["password"] = pw
		}
		return e, nil
	})

	Register("user.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		var a map[string]json.RawMessage
		if err := Arg(p, 0, &id); err != nil {
			return nil, err
		}
		if err := Arg(p, 1, &a); err != nil {
			return nil, err
		}
		u := s.peopleUserByID(id)
		if u == nil {
			return nil, Errorf("User %d does not exist", id)
		}
		if u.Builtin {
			return nil, Errorf("user_update: %s is an immutable user and may not be changed", u.Username)
		}
		get := func(k string, out any) (bool, error) {
			raw, ok := a[k]
			if !ok {
				return false, nil
			}
			if err := json.Unmarshal(raw, out); err != nil {
				return true, Errorf("user_update.%s: bad value", k)
			}
			return true, nil
		}
		var fullName, password, home string
		var email, sshkey *string
		var locked, smb, homeCreate bool
		var groups []int
		hasName, err := get("full_name", &fullName)
		if err != nil {
			return nil, err
		}
		if hasName {
			if err := peopleCheckFullName("user_update", fullName); err != nil {
				return nil, err
			}
		}
		hasEmail, _ := get("email", &email)
		if hasEmail && email != nil && !strings.Contains(*email, "@") {
			return nil, Errorf("user_update.email: value is not a valid email address")
		}
		hasPW, _ := get("password", &password)
		if hasPW && password == "" {
			return nil, Errorf("user_update.password: Empty value not allowed")
		}
		hasLocked, _ := get("locked", &locked)
		hasSMB, _ := get("smb", &smb)
		hasGroups, err := get("groups", &groups)
		if err != nil {
			return nil, err
		}
		hasKey, _ := get("sshpubkey", &sshkey)
		hasHome, _ := get("home", &home)
		_, _ = get("home_create", &homeCreate)

		if peopleImmutable(u) && ((hasSMB && smb != u.SMB) || (hasHome && home != "" && home != u.Home)) {
			return nil, Errorf("user_update: This attribute cannot be changed")
		}
		if hasSMB && smb && !u.SMB && !hasPW {
			return nil, Errorf("user_update.smb: Password must be changed in order to enable SMB authentication")
		}
		admin := s.peopleIsAdmin(u)
		if hasLocked && locked && admin && s.peopleActiveAdmins(u) == 0 {
			return nil, Errorf("user_update.locked: After locking this user no local users will have FULL_ADMIN role")
		}
		if hasGroups {
			for _, gid := range groups {
				if s.peopleGroupByID(gid) == nil {
					return nil, Errorf("user_update.groups: Group %d not found", gid)
				}
			}
			ag := s.peopleGroupByName("builtin_administrators")
			if admin && ag != nil && !containsInt(groups, ag.ID) && s.peopleActiveAdmins(u) == 0 {
				return nil, Errorf("user_update.groups: After removing this user no local user will have built-in privilege 'Local Administrator'.")
			}
		}
		newHome := u.Home
		if hasHome && home != "" && home != u.Home {
			if !strings.HasPrefix(home, "/mnt/") {
				return nil, Errorf("user_update.home: The path for the home directory must begin with /mnt")
			}
			if homeCreate {
				home = strings.TrimRight(home, "/") + "/" + u.Username
			}
			newHome = home
		}
		if hasKey && sshkey != nil && *sshkey != "" && !strings.HasPrefix(newHome, "/mnt") && u.UID != 0 && u.UID != 950 {
			return nil, Errorf("user_update.sshpubkey: %s: the user home directory must be set to a writable path located within a data pool.", newHome)
		}

		// All checks passed: apply.
		if hasName {
			u.FullName = fullName
		}
		if hasEmail {
			u.Email = email
		}
		u.Home = newHome
		if hasKey {
			if sshkey != nil && *sshkey == "" {
				sshkey = nil
			}
			s.peopleExtra(u.ID).SSHKey = sshkey
		}
		if hasGroups {
			_ = s.peopleSetMembership(u, groups)
		}
		if hasSMB {
			u.SMB = smb
			if bu := s.peopleGroupByName("builtin_users"); bu != nil {
				cur := groupsOf(s, u)
				if smb && !containsInt(cur, bu.ID) {
					_ = s.peopleSetMembership(u, append(cur, bu.ID))
				} else if !smb && containsInt(cur, bu.ID) {
					keep := []int{}
					for _, g := range cur {
						if g != bu.ID {
							keep = append(keep, g)
						}
					}
					_ = s.peopleSetMembership(u, keep)
				}
			}
		}
		if hasLocked {
			s.peopleSetLocked(u, locked)
		}
		if hasPW {
			s.peopleSetPassword(u, password)
		}
		s.peopleSetRoles(u)
		e := s.peopleEntry(u)
		e["password"] = nil
		return e, nil
	})

	Register("user.delete", func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
		var id int
		o := struct {
			DeleteGroup *bool `json:"delete_group"`
		}{}
		if err := Arg(p, 0, &id); err != nil {
			return nil, err
		}
		_ = Arg(p, 1, &o)
		u := s.peopleUserByID(id)
		if u == nil {
			return nil, Errorf("User %d does not exist", id)
		}
		if u.Username == sess.User {
			return nil, Errorf("Cannot delete the currently active user")
		}
		if u.Builtin {
			return nil, Errorf("Cannot delete a built-in user")
		}
		if peopleImmutable(u) {
			return nil, Errorf("Cannot delete an immutable user")
		}
		if s.peopleIsAdmin(u) && s.peopleActiveAdmins(u) == 0 {
			return nil, Errorf("After deleting this user no local user will have built-in privilege 'Local Administrator'.")
		}
		_ = s.peopleSetMembership(u, nil)
		keep := s.Users[:0]
		for _, x := range s.Users {
			if x != u {
				keep = append(keep, x)
			}
		}
		s.Users = keep
		if o.DeleteGroup == nil || *o.DeleteGroup {
			if g := s.peopleGroupByID(u.Group); g != nil && !g.Builtin && len(g.Users) == 0 {
				used := false
				for _, x := range s.Users {
					if x.Group == g.ID {
						used = true
					}
				}
				if !used {
					gs := s.Groups[:0]
					for _, x := range s.Groups {
						if x != g {
							gs = append(gs, x)
						}
					}
					s.Groups = gs
				}
			}
		}
		delete(s.Passwords, u.Username)
		delete(s.peopleLocked(), u.Username)
		delete(s.peopleExtras(), u.ID)
		s.peopleSyncOTP()
		return id, nil
	})

	Register("user.set_password", func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
		var a struct {
			Username    string  `json:"username"`
			OldPassword *string `json:"old_password"`
			NewPassword string  `json:"new_password"`
		}
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		_, full := s.peopleCaller(sess)
		if !full && sess.User != a.Username {
			return nil, Errorf("%s: currently authenticated credential may not reset password for this user.", a.Username)
		}
		u := s.FindUser(a.Username)
		if u == nil {
			return nil, Errorf("user.set_password.username: %s: user does not exist.", a.Username)
		}
		if u.Locked {
			return nil, Errorf("user.set_password.username: %s: user account is locked.", a.Username)
		}
		if a.NewPassword == "" {
			return nil, Errorf("user.set_password.new_password: Empty value not allowed")
		}
		if !full {
			if a.OldPassword == nil {
				return nil, Errorf("user.set_password.old_password: FULL_ADMIN role is required in order to bypass check for current password.")
			}
			if s.Passwords[a.Username] != *a.OldPassword {
				return nil, Errorf("user.set_password.old_password: %s: failed to validate password.", a.Username)
			}
		}
		s.Passwords[a.Username] = a.NewPassword
		return nil, nil
	})

	Register("user.renew_2fa_secret", func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
		var name string
		o := struct {
			Digits   int `json:"otp_digits"`
			Interval int `json:"interval"`
		}{6, 30}
		if err := Arg(p, 0, &name); err != nil {
			return nil, err
		}
		_ = Arg(p, 1, &o)
		if _, full := s.peopleCaller(sess); !full && sess.User != name {
			return nil, Errorf("%s: currently authenticated credential may not renew two-factor authentication for this user.", name)
		}
		u := s.FindUser(name)
		if u == nil {
			return nil, Errorf("User %q does not exist", name)
		}
		if o.Digits < 6 || o.Digits > 8 {
			return nil, Errorf("twofactor_options.otp_digits: Input should be between 6 and 8")
		}
		if o.Interval != 30 && o.Interval != 60 {
			return nil, Errorf("twofactor_options.interval: Only 30 or 60 are supported")
		}
		x := s.peopleExtra(u.ID)
		x.Secret, x.Digits, x.Interval = peopleSecret(), o.Digits, o.Interval
		s.peopleSyncOTP()
		e := s.peopleEntry(u)
		e["twofactor_config"] = s.peopleTwoFactorConfig(u)
		return e, nil
	})

	Register("user.unset_2fa_secret", func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
		var name string
		if err := Arg(p, 0, &name); err != nil {
			return nil, err
		}
		if _, full := s.peopleCaller(sess); !full {
			return nil, Errorf("Not authorized")
		}
		u := s.FindUser(name)
		if u == nil {
			return nil, Errorf("User %q does not exist", name)
		}
		s.peopleExtra(u.ID).Secret = ""
		s.peopleSyncOTP()
		return nil, nil
	})

	twofactorConfig := func(s *Server) map[string]any {
		return map[string]any{"id": 1, "enabled": s.peopleTwoFactorOn(), "window": 0, "services": map[string]any{"ssh": false}}
	}
	Register("auth.twofactor.config", func(s *Server, sess *Session, _ []json.RawMessage) (any, error) {
		if sess.User == "" {
			return nil, Errorf("Not authenticated")
		}
		return twofactorConfig(s), nil
	})
	Register("auth.twofactor.update", func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
		if sess.User == "" {
			return nil, Errorf("Not authenticated")
		}
		if _, full := s.peopleCaller(sess); !full {
			return nil, Errorf("Not authorized")
		}
		var a struct {
			Enabled *bool `json:"enabled"`
		}
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		if a.Enabled != nil {
			s.Ext["people.2fa.enabled"] = *a.Enabled
		}
		s.peopleSyncOTP()
		return twofactorConfig(s), nil
	})

	Register("group.create", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			Name  string `json:"name"`
			GID   *int   `json:"gid"`
			SMB   *bool  `json:"smb"`
			Users []int  `json:"users"`
		}
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		if a.Name == "" || !peopleGroupRE.MatchString(a.Name) {
			return nil, Errorf("group_create.name: Valid characters are: letters, digits, '_', '-', '.'")
		}
		if s.peopleGroupByName(a.Name) != nil {
			return nil, Errorf("group_create.name: A Group with the name %q already exists.", a.Name)
		}
		for _, id := range a.Users {
			if s.peopleUserByID(id) == nil {
				return nil, Errorf("group_create.users: User %d does not exist", id)
			}
		}
		gids := []int{}
		for _, g := range s.Groups {
			gids = append(gids, g.GID)
		}
		gid := peopleNextXID(gids)
		if a.GID != nil {
			gid = *a.GID
		}
		g := &Group{ID: s.NextID("group"), GID: gid, Name: a.Name, Local: true, SMB: a.SMB == nil || *a.SMB,
			Users: append([]int{}, a.Users...)}
		s.Groups = append(s.Groups, g)
		for _, id := range a.Users {
			s.peopleSetRoles(s.peopleUserByID(id))
		}
		return g.ID, nil
	})

	Register("group.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		var a struct {
			Name  *string `json:"name"`
			SMB   *bool   `json:"smb"`
			Users *[]int  `json:"users"`
		}
		if err := Arg(p, 0, &id); err != nil {
			return nil, err
		}
		if err := Arg(p, 1, &a); err != nil {
			return nil, err
		}
		g := s.peopleGroupByID(id)
		if g == nil {
			return nil, Errorf("Group %d does not exist", id)
		}
		if a.Name != nil && *a.Name != g.Name {
			if g.Builtin {
				return nil, Errorf("group_update.name: Renaming a builtin group is not permitted")
			}
			if !peopleGroupRE.MatchString(*a.Name) {
				return nil, Errorf("group_update.name: Valid characters are: letters, digits, '_', '-', '.'")
			}
			if s.peopleGroupByName(*a.Name) != nil {
				return nil, Errorf("group_update.name: A Group with the name %q already exists.", *a.Name)
			}
		}
		if a.Users != nil {
			for _, uid := range *a.Users {
				if s.peopleUserByID(uid) == nil {
					return nil, Errorf("group_update.users: User %d does not exist", uid)
				}
			}
			if g.Name == "builtin_administrators" {
				left := 0
				for _, uid := range *a.Users {
					if u := s.peopleUserByID(uid); u != nil && !u.Locked {
						left++
					}
				}
				if left == 0 {
					return nil, Errorf("group_update.users: After this change no local user will have built-in privilege 'Local Administrator'.")
				}
			}
		}
		if a.Name != nil {
			g.Name = *a.Name
		}
		if a.SMB != nil {
			g.SMB = *a.SMB
		}
		if a.Users != nil {
			old := g.Users
			g.Users = append([]int{}, (*a.Users)...)
			for _, uid := range append(old, g.Users...) {
				if u := s.peopleUserByID(uid); u != nil {
					s.peopleSetRoles(u)
				}
			}
		}
		return g.ID, nil
	})

	Register("group.delete", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		if err := Arg(p, 0, &id); err != nil {
			return nil, err
		}
		g := s.peopleGroupByID(id)
		if g == nil {
			return nil, Errorf("Group %d does not exist", id)
		}
		if g.Builtin {
			return nil, Errorf("Delete of a builtin group is not permitted")
		}
		for _, u := range s.Users {
			if u.Group == g.ID {
				return nil, Errorf("Group %s is the primary group of user %s", g.Name, u.Username)
			}
		}
		keep := s.Groups[:0]
		for _, x := range s.Groups {
			if x != g {
				keep = append(keep, x)
			}
		}
		s.Groups = keep
		for _, uid := range g.Users {
			if u := s.peopleUserByID(uid); u != nil {
				s.peopleSetRoles(u)
			}
		}
		return id, nil
	})

	Seed(func(s *Server) {
		// A second person and a family group, so the demo has something to show.
		g := s.peopleGroupByName("builtin_users")
		fam := &Group{ID: s.NextID("group"), GID: 3001, Name: "family", Local: true, SMB: true}
		jg := &Group{ID: s.NextID("group"), GID: 3000, Name: "jamie", Local: true, SMB: true}
		email := "jamie@example.com"
		j := &User{ID: s.NextID("user"), UID: 3000, Username: "jamie", FullName: "Jamie Rivera", Email: &email,
			Local: true, SMB: true, Home: peopleDefaultHome, Group: jg.ID, Roles: []string{}}
		s.Groups = append(s.Groups, jg, fam)
		s.Users = append(s.Users, j)
		fam.Users = []int{j.ID}
		if g != nil {
			g.Users = append(g.Users, j.ID)
		}
		s.Passwords["jamie"] = "demo-jamie"
	})
}
