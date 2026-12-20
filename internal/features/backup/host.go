package backup

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

// Being someone's buddy: keep a friend's backups on this NAS. OpenHex makes
// a receiving folder and turns on SSH. For a friend who should not get this
// box's admin password, it makes a sign-in for them that only works with
// their key.
//
// How much that sign-in can do, and why. The friend's TrueNAS pushes with
// TrueNAS replication (zettarepl), which logs in over SSH and runs zfs list,
// zfs get, zfs receive, zfs destroy (to prune old snapshots) and zfs set on
// this NAS. Receiving a ZFS stream needs root, or "zfs allow" delegation on
// the receiving dataset. TrueNAS's API has no call for zfs allow (pool.dataset
// and zfs.* expose no delegation), so the only way TrueNAS replication itself
// supports for a non-root account is the one keychaincredential.
// remote_ssh_semiautomatic_setup uses: a real login shell plus password-less
// sudo for /usr/sbin/zfs, with "sudo" set on the replication task. We looked
// at the narrower options and none works:
//   - sudo rules with arguments ("/usr/sbin/zfs receive * pool/...") are not a
//     boundary: sudo's * also matches "-o mountpoint=/etc" or a second
//     dataset, and zettarepl's exact command lines vary by task options.
//   - a forced command in authorized_keys runs every replication command
//     through one fixed program; zettarepl needs several different commands,
//     and OpenHex cannot install a checking program on the NAS.
//   - the nologin shell (or rbash, which "sh -c" escapes) stops replication.
// So the account keeps sudo for zfs, which means whoever holds the friend's
// key controls every pool on this NAS. OpenHex therefore takes away
// everything else it can, and the page says plainly what is left:
//   - the key is written with "restrict" (no port, agent or X11 forwarding,
//     no terminal), so the account cannot reach this NAS's web interface or
//     other machines on this network through SSH;
//   - no password at all, SSH by key only, no file sharing (SMB) access;
//   - its home is its own private folder (mode 700) inside the receiving
//     folder, not the receiving folder itself;
//   - the person must tick that they trust the friend with this NAS.
// Pairing instead (the friend's OpenHex signs in here once with this NAS's
// admin password) puts their key on the admin account with the same sudo for
// zfs, so it is no narrower; a buddy sign-in at least is an account of its
// own that can be locked or removed without touching the admin.

// buddyFullName starts a buddy sign-in's full name. TrueNAS refuses ':' in
// full names (account.py common_validation), so it is a dash.
const buddyFullName = "Backup buddy - "

type sshState struct {
	Enabled bool `json:"enabled"`
	Running bool `json:"running"`
}

func sshService(c *web.Ctx) sshState {
	var rows []struct {
		Enable bool   `json:"enable"`
		State  string `json:"state"`
	}
	if c.Call("service.query", &rows, [][]any{{"service", "=", "ssh"}}) != nil || len(rows) == 0 {
		return sshState{}
	}
	return sshState{Enabled: rows[0].Enable, Running: rows[0].State == "RUNNING"}
}

func hostInfo(c *web.Ctx) (any, error) {
	pools, err := poolNames(c)
	if err != nil {
		return nil, err
	}
	ds, err := loadDatasets(c)
	if err != nil {
		return nil, err
	}
	type recv struct {
		ID   string `json:"id"`
		Used int64  `json:"used"`
	}
	receiving := []recv{}
	guests := []recv{}
	for _, d := range ds {
		parts := strings.Split(d.ID, "/")
		if len(parts) == 2 && parts[1] == backupsFolder {
			receiving = append(receiving, recv{ID: d.ID, Used: d.used()})
		}
		if len(parts) == 3 && parts[1] == backupsFolder {
			guests = append(guests, recv{ID: d.ID, Used: d.used()})
		}
	}
	var users []struct {
		Username string `json:"username"`
		FullName string `json:"full_name"`
	}
	buddies := []map[string]string{}
	if c.Call("user.query", &users, [][]any{{"local", "=", true}}) == nil {
		for _, u := range users {
			if strings.HasPrefix(u.FullName, buddyFullName) {
				buddies = append(buddies, map[string]string{"username": u.Username, "name": strings.TrimPrefix(u.FullName, buddyFullName)})
			}
		}
	}
	return map[string]any{"pools": pools, "has_pools": len(pools) > 0, "ssh": sshService(c), "receiving": receiving,
		"guests": guests, "buddies": buddies, "hostname": hostname(c)}, nil
}

// ensureReceiving makes <pool>/openhex-backups and turns SSH on.
func ensureReceiving(c *web.Ctx, pool string) (string, error) {
	pools, err := poolNames(c)
	if err != nil {
		return "", err
	}
	found := false
	for _, p := range pools {
		found = found || p == pool
	}
	if !found {
		return "", bad("Pick the pool to keep your buddy's backups on.")
	}
	ds, err := loadDatasets(c)
	if err != nil {
		return "", err
	}
	folder := pool + "/" + backupsFolder
	if findDataset(ds, folder) == nil {
		if err := c.Call("pool.dataset.create", nil, map[string]any{"name": folder, "share_type": "GENERIC",
			"comments": "Backups that friends keep on this NAS (OpenHex buddy backup)"}); err != nil {
			return "", err
		}
	}
	st := sshService(c)
	if !st.Enabled {
		if err := c.Call("service.update", nil, "ssh", map[string]any{"enable": true}); err != nil {
			return "", err
		}
	}
	if !st.Running {
		if err := startSSH(c); err != nil {
			return "", web.Fail(http.StatusBadGateway, "The receiving folder is ready, but SSH did not start: "+web.Friendly(err.Error()))
		}
	}
	return folder, nil
}

// runJob runs a TrueNAS job and waits for it. Tests replace it.
var runJob = func(c *web.Ctx, ctx context.Context, method string, params ...any) (truenas.Job, error) {
	return c.TN.RunJob(ctx, method, params...)
}

// startSSH starts the SSH service and checks that it really started.
// service.control's options default to silent, which turns a failed start
// into a job result of false instead of an error (api/v25_10_5/service.py
// ServiceOptions), so OpenHex asks for silent: false and checks the result.
func startSSH(c *web.Ctx) error {
	job, err := runJob(c, c.Context, "service.control", "START", "ssh", map[string]any{"silent": false})
	if methodMissing(err) {
		// TrueNAS before 25.04 started services directly.
		var ok bool
		if err := c.Call("service.start", &ok, "ssh", map[string]any{"silent": false}); err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("TrueNAS could not start it; see the SSH service in TrueNAS for why")
		}
		return nil
	}
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(job.Result)) == "false" {
		return fmt.Errorf("TrueNAS could not start it; see the SSH service in TrueNAS for why")
	}
	return nil
}

func hostFolder(c *web.Ctx) (any, error) {
	var in struct {
		Pool string `json:"pool"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	folder, err := ensureReceiving(c, strings.TrimSpace(in.Pool))
	if err != nil {
		return nil, err
	}
	return map[string]any{"folder": folder, "ssh": sshService(c)}, nil
}

var buddyUserRE = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
var pubKeyRE = regexp.MustCompile(`^(ssh-(rsa|ed25519|dss)|ecdsa-sha2-nistp(256|384|521)|sk-(ssh-ed25519|ecdsa-sha2-nistp256)@openssh\.com) [A-Za-z0-9+/=]+( [^\r\n]*)?$`)

// buddyKeyOptions limit what the friend's key may be used for (sshd
// AUTHORIZED_KEYS FILE FORMAT): "restrict" turns off port, agent and X11
// forwarding, the terminal and ~/.ssh/rc. Replication needs none of them.
const buddyKeyOptions = "restrict"

// BuddyKeyLine is the authorized_keys line OpenHex writes for a buddy's key.
func BuddyKeyLine(key string) string { return buddyKeyOptions + " " + key }

// BuddyUserPayload is the user.create payload for a buddy's sign-in. See the
// comment at the top of this file for why it has sudo for zfs and no less.
func BuddyUserPayload(user, name, folder, key string) map[string]any {
	return map[string]any{
		"username": user, "full_name": buddyFullName + name, "group_create": true,
		// No password at all: SSH with their key only, no SMB.
		"password_disabled": true, "ssh_password_enabled": false, "smb": false,
		// Their own private folder inside the receiving folder.
		"home": "/mnt/" + folder, "home_create": true, "home_mode": "700",
		// TrueNAS replication runs its zfs commands through the login shell
		// (a forced command or nologin breaks it), with sudo for zfs only.
		"shell": "/usr/bin/bash", "sudo_commands": []string{}, "sudo_commands_nopasswd": []string{"/usr/sbin/zfs"},
		"sshpubkey": BuddyKeyLine(key),
	}
}

// hostUser makes a sign-in for a friend that only works with their SSH key.
func hostUser(c *web.Ctx) (any, error) {
	var in struct {
		Pool      string `json:"pool"`
		Username  string `json:"username"`
		Name      string `json:"name"`
		PublicKey string `json:"public_key"`
		// Trusted is the person's tick that they trust the friend with this
		// NAS: the sign-in can run zfs as an administrator.
		Trusted bool `json:"trusted"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	user := strings.TrimSpace(in.Username)
	if !buddyUserRE.MatchString(user) {
		return nil, bad("Pick a short username in lower case, such as sam_backup.")
	}
	key := strings.TrimSpace(in.PublicKey)
	if !pubKeyRE.MatchString(key) {
		return nil, bad("Paste your buddy's public key. It is one line that starts with ssh-ed25519 or ssh-rsa.")
	}
	if !in.Trusted {
		return nil, bad("Tick that you trust your buddy with this NAS. Their backups need to run storage commands as an administrator here.")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = user
	}
	if len(name) > 60 {
		name = name[:60]
	}
	var existing []struct {
		ID int `json:"id"`
	}
	if err := c.Call("user.query", &existing, [][]any{{"username", "=", user}}); err == nil && len(existing) > 0 {
		return nil, web.Fail(http.StatusConflict, fmt.Sprintf("There is already a user called %s. Pick another name.", user))
	}
	folder, err := ensureReceiving(c, strings.TrimSpace(in.Pool))
	if err != nil {
		return nil, err
	}
	var out any
	if err := c.Call("user.create", &out, BuddyUserPayload(user, name, folder, key)); err != nil {
		if methodMissing(err) {
			return nil, web.Fail(http.StatusNotImplemented, "This TrueNAS version does not let OpenHex make users.")
		}
		return nil, err
	}
	return map[string]any{"username": user, "folder": folder, "hostname": hostname(c)}, nil
}
