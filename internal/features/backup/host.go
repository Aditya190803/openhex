package backup

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/Aditya190803/openhex/internal/web"
)

// Being someone's buddy: keep a friend's backups on this NAS. OpenHex makes
// a receiving folder and turns on SSH. For a friend who should not get this
// box's admin password, it makes a limited sign-in for them with their key.

const buddyFullName = "Backup buddy: "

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
		_, err := c.TN.RunJob(c.Context, "service.control", "START", "ssh")
		if methodMissing(err) {
			err = c.Call("service.start", nil, "ssh")
		}
		if err != nil {
			return "", web.Fail(http.StatusBadGateway, "The receiving folder is ready, but SSH did not start: "+web.Friendly(err.Error()))
		}
	}
	return folder, nil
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

// hostUser makes a sign-in for a friend that only works with their SSH key.
func hostUser(c *web.Ctx) (any, error) {
	var in struct {
		Pool      string `json:"pool"`
		Username  string `json:"username"`
		Name      string `json:"name"`
		PublicKey string `json:"public_key"`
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
	payload := map[string]any{
		"username": user, "full_name": buddyFullName + name, "group_create": true, "password_disabled": true,
		"home": "/mnt/" + folder, "home_create": true, "shell": "/usr/bin/bash", "sshpubkey": key,
		// zfs receive needs root rights; TrueNAS replication runs it through sudo.
		"sudo_commands_nopasswd": []string{"/usr/sbin/zfs"}, "smb": false,
	}
	var out any
	if err := c.Call("user.create", &out, payload); err != nil {
		if methodMissing(err) {
			return nil, web.Fail(http.StatusNotImplemented, "This TrueNAS version does not let OpenHex make users.")
		}
		return nil, err
	}
	return map[string]any{"username": user, "folder": folder, "hostname": hostname(c)}, nil
}
