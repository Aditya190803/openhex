package people_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/features/people"
	"github.com/Aditya190803/openhex/internal/testkit"
)

type overviewReply struct {
	Me     string          `json:"me"`
	People []people.Person `json:"people"`
	Groups []struct {
		ID      int      `json:"id"`
		Name    string   `json:"name"`
		Members []string `json:"members"`
	} `json:"groups"`
}

func overview(a *testkit.App) overviewReply {
	a.T.Helper()
	var o overviewReply
	a.Get("/api/people", &o)
	return o
}

func find(o overviewReply, username string) *people.Person {
	for i := range o.People {
		if o.People[i].Username == username {
			return &o.People[i]
		}
	}
	return nil
}

// signIn starts a second browser session against the same OpenHex and
// returns it with the status of the sign-in.
func signIn(a *testkit.App, user, pw string) (*testkit.App, int, map[string]any) {
	jar, _ := cookiejar.New(nil)
	b := &testkit.App{T: a.T, Fake: a.Fake, URL: a.URL, Client: &http.Client{Jar: jar, Timeout: 30 * time.Second}}
	var out map[string]any
	code := b.Do("POST", "/api/login", map[string]string{"username": user, "password": pw}, &out)
	return b, code, out
}

func errOf(a *testkit.App, method, path string, body any, want int) string {
	a.T.Helper()
	var out struct {
		Error string `json:"error"`
	}
	if code := a.Do(method, path, body, &out); code != want {
		a.T.Fatalf("%s %s: got %d (%s), want %d", method, path, code, out.Error, want)
	}
	return out.Error
}

func addPerson(a *testkit.App, body map[string]any) {
	a.T.Helper()
	a.Post("/api/people/users", body, nil)
}

func TestOverview(t *testing.T) {
	a := testkit.Start(t)
	o := overview(a)
	if o.Me != "truenas_admin" {
		t.Fatalf("me = %q", o.Me)
	}
	admin := find(o, "truenas_admin")
	if admin == nil || !admin.Admin || !admin.MainAdmin || !admin.Me || admin.FullName != "Administrator" {
		t.Fatalf("admin row: %+v", admin)
	}
	if find(o, "root") != nil {
		t.Fatal("built-in root account should not be listed")
	}
	j := find(o, "jamie")
	if j == nil || j.Admin || j.Locked || !j.SMB || len(j.Groups) != 1 || j.Groups[0] != "family" {
		t.Fatalf("jamie row: %+v", j)
	}
	if len(o.Groups) != 1 || o.Groups[0].Name != "family" {
		t.Fatalf("groups: %+v (personal and built-in groups must be hidden)", o.Groups)
	}
}

func TestUsernameCheck(t *testing.T) {
	a := testkit.Start(t)
	var r struct {
		OK         bool   `json:"ok"`
		Problem    string `json:"problem"`
		Suggestion string `json:"suggestion"`
	}
	a.Get("/api/people/username-check?full_name="+url.QueryEscape("Jamie Lee"), &r)
	if r.Suggestion != "jamiel" {
		t.Fatalf("suggestion %q", r.Suggestion)
	}
	a.Get("/api/people/username-check?name=jamie", &r)
	if r.OK || !strings.Contains(r.Problem, "taken") {
		t.Fatalf("taken: %+v", r)
	}
	a.Get("/api/people/username-check?name=family", &r)
	if r.OK || !strings.Contains(r.Problem, "group") {
		t.Fatalf("group name: %+v", r)
	}
	a.Get("/api/people/username-check?name=1abc", &r)
	if r.OK {
		t.Fatal("digit start accepted")
	}
	a.Get("/api/people/username-check?name=anna", &r)
	if !r.OK || r.Problem != "" {
		t.Fatalf("anna: %+v", r)
	}
}

func TestCreatePersonAndSignIn(t *testing.T) {
	a := testkit.Start(t)
	base := map[string]any{"full_name": "Anna Berg", "username": "anna", "password": "violet-kettle-42", "email": "anna@example.com"}
	with := func(k string, v any) map[string]any {
		m := map[string]any{}
		for kk, vv := range base {
			m[kk] = vv
		}
		m[k] = v
		return m
	}
	errOf(a, "POST", "/api/people/users", with("username", "has space"), 400)
	errOf(a, "POST", "/api/people/users", with("username", "jamie"), 400)
	errOf(a, "POST", "/api/people/users", with("password", "short"), 400)
	errOf(a, "POST", "/api/people/users", with("password", "password"), 400)
	errOf(a, "POST", "/api/people/users", with("email", "not-an-email"), 400)
	errOf(a, "POST", "/api/people/users", with("full_name", "Anna: Berg"), 400)
	errOf(a, "POST", "/api/people/users", with("full_name", ""), 400)

	var created map[string]any
	a.Post("/api/people/users", base, &created)
	raw, _ := json.Marshal(created)
	if strings.Contains(string(raw), "violet") {
		t.Fatal("password echoed back")
	}
	o := overview(a)
	p := find(o, "anna")
	if p == nil || p.Admin || !p.SMB || p.FullName != "Anna Berg" || p.Email != "anna@example.com" {
		t.Fatalf("anna: %+v", p)
	}
	raw, _ = json.Marshal(o)
	if strings.Contains(string(raw), "violet") || strings.Contains(string(raw), "demo-jamie") {
		t.Fatal("overview leaks a password")
	}
	// TrueNAS made a personal group and put anna in builtin_users for file sharing.
	a.Fake.Mu.Lock()
	u := a.Fake.FindUser("anna")
	personal := false
	for _, g := range a.Fake.Groups {
		if g.Name == "anna" && g.ID == u.Group {
			personal = true
		}
	}
	a.Fake.Mu.Unlock()
	if !personal {
		t.Fatal("no personal group")
	}

	// The new person can sign in to OpenHex with their password.
	b, code, _ := signIn(a, "anna", "violet-kettle-42")
	if code != 200 {
		t.Fatalf("anna could not sign in: %d", code)
	}
	var me map[string]any
	b.Get("/api/people/me", &me)
	if me["username"] != "anna" || me["admin"] != false {
		t.Fatalf("me: %v", me)
	}
	if _, code, _ := signIn(a, "anna", "wrong-password"); code != 401 {
		t.Fatalf("wrong password: %d", code)
	}

	// An administrator from the start.
	addPerson(a, map[string]any{"full_name": "Boss Person", "username": "boss", "password": "copper-lantern-17", "admin": true, "smb": false})
	o = overview(a)
	if p := find(o, "boss"); p == nil || !p.Admin || p.SMB {
		t.Fatalf("boss: %+v", p)
	}
}

func TestEditPerson(t *testing.T) {
	a := testkit.Start(t)
	addPerson(a, map[string]any{"full_name": "Anna Berg", "username": "anna", "password": "violet-kettle-42"})

	var d people.Person
	a.Get("/api/people/users/anna", &d)
	if d.TwoFactor == nil || *d.TwoFactor || d.HasHome || d.SSHKey != "" {
		t.Fatalf("detail: %+v", d)
	}
	errOf(a, "GET", "/api/people/users/nobody", nil, 404)
	errOf(a, "GET", "/api/people/users/root", nil, 403)

	a.Put("/api/people/users/anna", map[string]any{"full_name": "Anna B. Berg", "email": "a@example.org"}, nil)
	errOf(a, "PUT", "/api/people/users/anna", map[string]any{"email": "nope"}, 400)
	a.Put("/api/people/users/anna", map[string]any{"admin": true}, nil)
	p := find(overview(a), "anna")
	if p.FullName != "Anna B. Berg" || p.Email != "a@example.org" || !p.Admin {
		t.Fatalf("after edit: %+v", p)
	}
	a.Put("/api/people/users/anna", map[string]any{"admin": false, "email": ""}, nil)
	if p := find(overview(a), "anna"); p.Admin || p.Email != "" {
		t.Fatalf("after removing admin: %+v", p)
	}

	// Lock and unlock: a locked person can't sign in.
	a.Put("/api/people/users/anna", map[string]any{"locked": true}, nil)
	if p := find(overview(a), "anna"); !p.Locked {
		t.Fatal("not locked")
	}
	if _, code, _ := signIn(a, "anna", "violet-kettle-42"); code == 200 {
		t.Fatal("locked person signed in")
	}
	a.Put("/api/people/users/anna", map[string]any{"locked": false}, nil)
	if _, code, _ := signIn(a, "anna", "violet-kettle-42"); code != 200 {
		t.Fatalf("unlocked person can't sign in: %d", code)
	}

	// Reset the password.
	errOf(a, "PUT", "/api/people/users/anna", map[string]any{"password": "123"}, 400)
	a.Put("/api/people/users/anna", map[string]any{"password": "new-meadow-pass-9"}, nil)
	if _, code, _ := signIn(a, "anna", "new-meadow-pass-9"); code != 200 {
		t.Fatalf("new password refused: %d", code)
	}

	// File sharing: turning it back on needs a new password.
	a.Put("/api/people/users/anna", map[string]any{"smb": false}, nil)
	msg := errOf(a, "PUT", "/api/people/users/anna", map[string]any{"smb": true}, 400)
	if !strings.Contains(msg, "password") {
		t.Fatalf("smb message: %q", msg)
	}
	a.Put("/api/people/users/anna", map[string]any{"smb": true, "password": "another-pass-77"}, nil)
	if p := find(overview(a), "anna"); !p.SMB {
		t.Fatal("smb not on")
	}

	// SSH key needs a home folder on a pool.
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGq1x2y3z4w5v6u7t8s9r0q1p2o3n4m5l6k7j8i9h0g anna@laptop"
	errOf(a, "PUT", "/api/people/users/anna", map[string]any{"ssh_key": "garbage"}, 400)
	msg = errOf(a, "PUT", "/api/people/users/anna", map[string]any{"ssh_key": key}, 400)
	if !strings.Contains(msg, "home folder") {
		t.Fatalf("ssh message: %q", msg)
	}
	a.Fake.Mu.Lock()
	a.Fake.Pools = append(a.Fake.Pools, &fake.Pool{ID: 99, Name: "tank"})
	a.Fake.Datasets = append(a.Fake.Datasets, &fake.Dataset{ID: "tank", Pool: "tank"}, &fake.Dataset{ID: "tank/homes", Pool: "tank"})
	a.Fake.Mu.Unlock()
	a.Get("/api/people/users/anna", &d)
	found := false
	for _, h := range d.HomeChoices {
		found = found || h.Path == "/mnt/tank/homes"
	}
	if !found {
		t.Fatalf("home choices: %+v", d.HomeChoices)
	}
	// With a pool, the shares feature's demo folders appear (when it is built in).
	if p := find(overview(a), "anna"); len(p.Folders) > 0 {
		access := map[string]string{}
		for _, f := range p.Folders {
			access[f.Name] = f.Access
		}
		if access["Family"] != "FULL" || access["Media"] != "READ" {
			t.Fatalf("folders: %+v", p.Folders)
		}
		if admin := find(overview(a), "truenas_admin"); len(admin.Folders) != 0 {
			t.Fatalf("admin without file sharing has folders: %+v", admin.Folders)
		}
	}
	errOf(a, "PUT", "/api/people/users/anna", map[string]any{"ssh_key": key, "home": "/etc"}, 400)
	a.Put("/api/people/users/anna", map[string]any{"ssh_key": key, "home": "/mnt/tank/homes"}, nil)
	d = people.Person{}
	a.Get("/api/people/users/anna", &d)
	if !d.HasHome || d.Home != "/mnt/tank/homes/anna" || d.SSHKey != key || len(d.HomeChoices) != 0 {
		t.Fatalf("after ssh: %+v", d)
	}
	a.Put("/api/people/users/anna", map[string]any{"ssh_key": ""}, nil)
	d = people.Person{}
	a.Get("/api/people/users/anna", &d)
	if d.SSHKey != "" {
		t.Fatal("key not cleared")
	}
	// The main administrator may hold a key without a home folder on a pool.
	a.Put("/api/people/users/truenas_admin", map[string]any{"ssh_key": key}, nil)
	d = people.Person{}
	a.Get("/api/people/users/truenas_admin", &d)
	if d.SSHKey != key || !d.HasHome {
		t.Fatalf("admin key: %+v", d)
	}
	var r map[string]any
	a.Put("/api/people/users/anna", map[string]any{}, &r)
	if r["changed"] != false {
		t.Fatalf("empty update: %v", r)
	}
}

func TestGuards(t *testing.T) {
	a := testkit.Start(t)
	// You can't remove your own admin rights, lock yourself, delete yourself,
	// or reset your own password without the current one.
	if msg := errOf(a, "PUT", "/api/people/users/truenas_admin", map[string]any{"admin": false}, 400); !strings.Contains(msg, "your own") {
		t.Fatalf("own admin: %q", msg)
	}
	errOf(a, "PUT", "/api/people/users/truenas_admin", map[string]any{"locked": true}, 400)
	errOf(a, "PUT", "/api/people/users/truenas_admin", map[string]any{"password": "brand-new-pass-1"}, 400)
	if msg := errOf(a, "DELETE", "/api/people/users/truenas_admin", map[string]any{"confirm": "truenas_admin"}, 400); !strings.Contains(msg, "your own") {
		t.Fatalf("delete self: %q", msg)
	}
	errOf(a, "DELETE", "/api/people/users/root", map[string]any{"confirm": "root"}, 403)
	errOf(a, "PUT", "/api/people/users/root", map[string]any{"full_name": "x"}, 403)

	// Someone else can't remove, lock or demote the last administrator either.
	b, code, _ := signIn(a, "jamie", "demo-jamie")
	if code != 200 {
		t.Fatalf("jamie sign-in: %d", code)
	}
	for _, body := range []map[string]any{{"admin": false}, {"locked": true}} {
		if msg := errOf(b, "PUT", "/api/people/users/truenas_admin", body, 400); !strings.Contains(msg, "only person") {
			t.Fatalf("last admin %v: %q", body, msg)
		}
	}
	errOf(b, "DELETE", "/api/people/users/truenas_admin", map[string]any{"confirm": "truenas_admin"}, 403)

	// With a second administrator, the first can be demoted.
	addPerson(a, map[string]any{"full_name": "Boss", "username": "boss", "password": "copper-lantern-17", "admin": true})
	b.Put("/api/people/users/boss", map[string]any{"locked": true}, nil)
	if msg := errOf(b, "PUT", "/api/people/users/truenas_admin", map[string]any{"admin": false}, 400); !strings.Contains(msg, "only person") {
		t.Fatalf("locked admins don't count: %q", msg)
	}
	b.Put("/api/people/users/boss", map[string]any{"locked": false}, nil)

	// truenas_admin is TrueNAS's own account: it can't be removed, and its
	// file sharing is fixed, even by another administrator.
	bossApp, code, _ := signIn(a, "boss", "copper-lantern-17")
	if code != 200 {
		t.Fatal("boss sign-in")
	}
	errOf(bossApp, "DELETE", "/api/people/users/truenas_admin", map[string]any{"confirm": "truenas_admin"}, 403)
	errOf(bossApp, "PUT", "/api/people/users/truenas_admin", map[string]any{"smb": true, "password": "something-long-1"}, 400)
	if o := overview(a); !find(o, "truenas_admin").System || find(o, "boss").System {
		t.Fatal("system flag")
	}

	// With truenas_admin locked, boss is the last one who can manage the NAS.
	bossApp.Put("/api/people/users/truenas_admin", map[string]any{"locked": true}, nil)
	if msg := errOf(b, "DELETE", "/api/people/users/boss", map[string]any{"confirm": "boss"}, 400); !strings.Contains(msg, "only person") {
		t.Fatalf("delete last admin: %q", msg)
	}
	bossApp.Put("/api/people/users/truenas_admin", map[string]any{"locked": false}, nil)

	b.Put("/api/people/users/boss", map[string]any{"admin": false}, nil)
	if find(overview(a), "boss").Admin {
		t.Fatal("boss still admin")
	}
}

func TestDeletePerson(t *testing.T) {
	a := testkit.Start(t)
	addPerson(a, map[string]any{"full_name": "Anna Berg", "username": "anna", "password": "violet-kettle-42"})
	errOf(a, "DELETE", "/api/people/users/anna", map[string]any{"confirm": "Anna"}, 400)
	errOf(a, "DELETE", "/api/people/users/anna", map[string]any{}, 400)
	a.Delete("/api/people/users/anna", map[string]any{"confirm": "anna"}, nil)
	if find(overview(a), "anna") != nil {
		t.Fatal("still listed")
	}
	if _, code, _ := signIn(a, "anna", "violet-kettle-42"); code == 200 {
		t.Fatal("removed person signed in")
	}
	a.Fake.Mu.Lock()
	for _, g := range a.Fake.Groups {
		if g.Name == "anna" {
			t.Error("personal group left behind")
		}
	}
	a.Fake.Mu.Unlock()
	errOf(a, "DELETE", "/api/people/users/anna", map[string]any{"confirm": "anna"}, 404)
}

func TestGroups(t *testing.T) {
	a := testkit.Start(t)
	addPerson(a, map[string]any{"full_name": "Anna Berg", "username": "anna", "password": "violet-kettle-42"})
	errOf(a, "POST", "/api/people/groups", map[string]any{"name": "has space"}, 400)
	errOf(a, "POST", "/api/people/groups", map[string]any{"name": "family"}, 400)
	errOf(a, "POST", "/api/people/groups", map[string]any{"name": "anna"}, 400)
	errOf(a, "POST", "/api/people/groups", map[string]any{"name": "kids", "members": []string{"nobody"}}, 404)
	errOf(a, "POST", "/api/people/groups", map[string]any{"name": "kids", "members": []string{"root"}}, 400)
	var made struct {
		ID int `json:"id"`
	}
	a.Post("/api/people/groups", map[string]any{"name": "kids", "members": []string{"anna", "jamie"}}, &made)
	o := overview(a)
	var kids *struct {
		ID      int      `json:"id"`
		Name    string   `json:"name"`
		Members []string `json:"members"`
	}
	for i := range o.Groups {
		if o.Groups[i].Name == "kids" {
			kids = &o.Groups[i]
		}
	}
	if kids == nil || kids.ID != made.ID || strings.Join(kids.Members, ",") != "anna,jamie" {
		t.Fatalf("kids: %+v", kids)
	}
	if p := find(o, "anna"); len(p.Groups) != 1 || p.Groups[0] != "kids" {
		t.Fatalf("anna's groups: %v", p.Groups)
	}
	path := "/api/people/groups/" + itoa(made.ID)
	a.Put(path, map[string]any{"members": []string{"jamie"}, "name": "children"}, nil)
	o = overview(a)
	if len(find(o, "anna").Groups) != 0 || !contains(find(o, "jamie").Groups, "children") {
		t.Fatalf("after update: %+v", o.Groups)
	}
	errOf(a, "PUT", path, map[string]any{"name": "family"}, 400)
	errOf(a, "PUT", "/api/people/groups/1", map[string]any{"members": []string{}}, 403) // builtin_users
	a.Fake.Mu.Lock()
	annaGroup := a.Fake.FindUser("anna").Group
	a.Fake.Mu.Unlock()
	errOf(a, "PUT", "/api/people/groups/"+itoa(annaGroup), map[string]any{"members": []string{}}, 403)
	errOf(a, "PUT", "/api/people/groups/9999", map[string]any{}, 404)
	errOf(a, "DELETE", path, map[string]any{"confirm": "kids"}, 400)
	a.Delete(path, map[string]any{"confirm": "children"}, nil)
	for _, g := range overview(a).Groups {
		if g.Name == "children" {
			t.Fatal("group not deleted")
		}
	}
}

func TestMyPassword(t *testing.T) {
	a := testkit.Start(t)
	b, code, _ := signIn(a, "jamie", "demo-jamie")
	if code != 200 {
		t.Fatal("jamie sign-in")
	}
	errOf(b, "POST", "/api/people/me/password", map[string]any{"current": "", "new": "sunny-garden-55"}, 400)
	errOf(b, "POST", "/api/people/me/password", map[string]any{"current": "demo-jamie", "new": "short"}, 400)
	if msg := errOf(b, "POST", "/api/people/me/password", map[string]any{"current": "wrong", "new": "sunny-garden-55"}, 400); !strings.Contains(msg, "current password") {
		t.Fatalf("wrong current: %q", msg)
	}
	// Jamie is also signed in on another browser; changing the password
	// signs that one out but keeps this one.
	other, code, _ := signIn(a, "jamie", "demo-jamie")
	if code != 200 || other.Do("GET", "/api/people/me", nil, nil) != 200 {
		t.Fatal("second jamie session")
	}
	b.Post("/api/people/me/password", map[string]any{"current": "demo-jamie", "new": "sunny-garden-55"}, nil)
	if _, code, _ := signIn(a, "jamie", "sunny-garden-55"); code != 200 {
		t.Fatal("new password refused")
	}
	if code := other.Do("GET", "/api/people/me", nil, nil); code != 401 {
		t.Errorf("the other session should be signed out after a password change: %d", code)
	}
	if code := b.Do("GET", "/api/people/me", nil, nil); code != 200 {
		t.Errorf("the session that changed the password should stay: %d", code)
	}
	a.Post("/api/people/me/password", map[string]any{"current": "demo", "new": "admin-pass-better-1"}, nil)
	if _, code, _ := signIn(a, "truenas_admin", "admin-pass-better-1"); code != 200 {
		t.Fatal("admin's new password refused")
	}
}

func TestTwoFactor(t *testing.T) {
	a := testkit.Start(t)
	type meReply struct {
		Admin     bool `json:"admin"`
		TwoFactor struct {
			Configured  bool  `json:"configured"`
			NASRequires *bool `json:"nas_requires"`
		} `json:"twofactor"`
	}
	var me meReply
	a.Get("/api/people/me", &me)
	if !me.Admin || me.TwoFactor.Configured || me.TwoFactor.NASRequires == nil || *me.TwoFactor.NASRequires {
		t.Fatalf("me: %+v", me)
	}
	// Requiring it before setting it up yourself is refused.
	errOf(a, "PUT", "/api/people/twofactor-policy", map[string]any{"enabled": true}, 400)

	var st struct {
		URI      string `json:"uri"`
		Secret   string `json:"secret"`
		Digits   int    `json:"digits"`
		Interval int    `json:"interval"`
	}
	// Starting needs the current password.
	errOf(a, "POST", "/api/people/me/twofactor/start", nil, 400)
	if msg := errOf(a, "POST", "/api/people/me/twofactor/start", map[string]any{"password": "wrong"}, 400); !strings.Contains(msg, "current password") {
		t.Fatalf("wrong password: %q", msg)
	}
	if fakeSecret(a, "truenas_admin") != "" {
		t.Fatal("a refused start must not change the secret")
	}
	// Cancelling a setup on an account that had none turns it off again.
	a.Post("/api/people/me/twofactor/start", map[string]any{"password": "demo"}, &st)
	var cancel map[string]any
	a.Post("/api/people/me/twofactor/cancel", nil, &cancel)
	if cancel["off"] != true || fakeSecret(a, "truenas_admin") != "" {
		t.Fatalf("cancel: %v", cancel)
	}
	errOf(a, "POST", "/api/people/me/twofactor/verify", map[string]any{"code": "123456"}, 400) // nothing started

	a.Post("/api/people/me/twofactor/start", map[string]any{"password": "demo"}, &st)
	if !strings.HasPrefix(st.URI, "otpauth://totp/") || len(st.Secret) < 16 || st.Digits != 6 || st.Interval != 30 {
		t.Fatalf("start: %+v", st)
	}
	if fakeSecret(a, "truenas_admin") != st.Secret {
		t.Fatal("start should hand back TrueNAS's own secret")
	}
	errOf(a, "POST", "/api/people/me/twofactor/verify", map[string]any{"code": "000000"}, 400)
	// A code for a secret the browser made up is not accepted: the check
	// uses the secret TrueNAS handed this session.
	mine := "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	other, _ := people.TOTP(mine, 6, 30, time.Now())
	errOf(a, "POST", "/api/people/me/twofactor/verify", map[string]any{"secret": mine, "code": other, "digits": 6, "interval": 30}, 400)
	// Another browser of the same person cannot finish this setup.
	b2, _, _ := signIn(a, "truenas_admin", "demo")
	code, _ := people.TOTP(st.Secret, 6, 30, time.Now())
	errOf(b2, "POST", "/api/people/me/twofactor/verify", map[string]any{"code": code}, 400)
	var v struct {
		NASRequires *bool `json:"nas_requires"`
	}
	a.Post("/api/people/me/twofactor/verify", map[string]any{"code": code, "require": true}, &v)
	if v.NASRequires == nil || !*v.NASRequires {
		t.Fatalf("verify: %+v", v)
	}
	errOf(a, "POST", "/api/people/me/twofactor/verify", map[string]any{"code": code}, 400) // used up
	a.Get("/api/people/me", &me)
	if !me.TwoFactor.Configured || !*me.TwoFactor.NASRequires {
		t.Fatalf("after setup: %+v", me)
	}
	var d people.Person
	a.Get("/api/people/users/truenas_admin", &d)
	if d.TwoFactor == nil || !*d.TwoFactor {
		t.Fatal("detail does not show two-step sign-in")
	}

	// Signing in now asks for the code.
	c, status, out := signIn(a, "truenas_admin", "demo")
	if status != 200 || out["otp_required"] != true {
		t.Fatalf("sign-in: %d %v", status, out)
	}
	code, _ = people.TOTP(st.Secret, 6, 30, time.Now())
	if s := c.Do("POST", "/api/login/otp", map[string]string{"code": code}, nil); s != 200 {
		t.Fatalf("otp sign-in: %d", s)
	}
	// Setting up a new phone now also needs the current code.
	if msg := errOf(c, "POST", "/api/people/me/twofactor/start", map[string]any{"password": "demo"}, 400); !strings.Contains(msg, "code") {
		t.Fatalf("new phone without code: %q", msg)
	}
	errOf(c, "POST", "/api/people/me/twofactor/start", map[string]any{"password": "demo", "code": "000000"}, 400)
	if fakeSecret(a, "truenas_admin") != st.Secret {
		t.Fatal("a refused start changed the secret")
	}
	// Other people without it still sign in with a password only.
	if _, status, out := signIn(a, "jamie", "demo-jamie"); status != 200 || out["otp_required"] == true {
		t.Fatalf("jamie: %d %v", status, out)
	}
	// Someone who can't manage the NAS can't turn it off.
	b, _, _ := signIn(a, "jamie", "demo-jamie")
	errOf(b, "DELETE", "/api/people/me/twofactor", nil, 403)
	errOf(b, "PUT", "/api/people/twofactor-policy", map[string]any{"enabled": false}, 403)

	// Turning it off needs the password and the current code.
	errOf(a, "DELETE", "/api/people/me/twofactor", nil, 400)
	errOf(a, "DELETE", "/api/people/me/twofactor", map[string]any{"password": "demo"}, 400)
	code, _ = people.TOTP(st.Secret, 6, 30, time.Now())
	a.Delete("/api/people/me/twofactor", map[string]any{"password": "demo", "code": code}, nil)
	a.Get("/api/people/me", &me)
	if me.TwoFactor.Configured {
		t.Fatal("still configured")
	}
	a.Put("/api/people/twofactor-policy", map[string]any{"enabled": false}, nil)
	if _, status, out := signIn(a, "truenas_admin", "demo"); status != 200 || out["otp_required"] == true {
		t.Fatalf("policy off: %d %v", status, out)
	}
}

// fakeSecret is the two-step secret the stand-in TrueNAS holds for a user.
func fakeSecret(a *testkit.App, user string) string {
	a.Fake.Mu.Lock()
	defer a.Fake.Mu.Unlock()
	return people.SecretFromURI(fmt.Sprint(a.Fake.UserTwoFactorURI(user)))
}

// TestPasswordGuessesAreSlowed runs last: it leaves the shared limiter
// refusing this address for a while.
func TestPasswordGuessesAreSlowed(t *testing.T) {
	a := testkit.Start(t)
	b, code, _ := signIn(a, "jamie", "demo-jamie")
	if code != 200 {
		t.Fatal("jamie sign-in")
	}
	for i := 0; i < 5; i++ {
		errOf(b, "POST", "/api/people/me/password", map[string]any{"current": "guess-" + itoa(i), "new": "sunny-garden-55"}, 400)
	}
	errOf(b, "POST", "/api/people/me/password", map[string]any{"current": "demo-jamie", "new": "sunny-garden-55"}, 429)
	errOf(b, "POST", "/api/people/me/twofactor/start", map[string]any{"password": "demo-jamie"}, 429)
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
