package system

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/Aditya190803/openhex/internal/web"
)

// Settings restore: config.upload takes a settings file (the database, or a
// tar of the database and the secret seed, as config.save writes it),
// replaces every TrueNAS setting with it and restarts the NAS ten seconds
// later (plugins/config.py). It needs the FULL_ADMIN role, like config.save.
//
// config.upload reads the file from a job pipe, so it can only be called
// through TrueNAS's HTTP upload endpoint (POST /_upload/ with a "data" part
// {"method": "config.upload", "params": []} and a "file" part). The
// TrueNAS client offers that when it has a method
//
//	Upload(ctx, method string, params []any, filename string, body io.Reader, size int64) (jobID int64, err error)
//
// Until it does, the route reports restore_supported=false and the page
// explains it.

// Uploader sends a file to a TrueNAS job method through /_upload/.
type Uploader interface {
	Upload(ctx context.Context, method string, params []any, filename string, body io.Reader, size int64) (int64, error)
}

// uploaderFor finds the uploader for a request. Tests replace it.
var uploaderFor = func(c *web.Ctx) (Uploader, bool) {
	u, ok := any(c.TN).(Uploader)
	return u, ok
}

// maxRestoreBytes is the biggest settings file TrueNAS takes (10 MB).
const maxRestoreBytes = 10 << 20

const onlyFullAdmin = "Only a full administrator can download or restore the settings file. Sign in with an account that has the Local Administrator (full admin) role."

// roleList decodes TrueNAS roles sent as a list or as {"$set": [...]}.
type roleList []string

func (r *roleList) UnmarshalJSON(b []byte) error {
	var list []string
	if err := json.Unmarshal(b, &list); err == nil {
		*r = list
		return nil
	}
	var set struct {
		Set []string `json:"$set"`
	}
	if json.Unmarshal(b, &set) == nil {
		*r = set.Set
	}
	return nil
}

// isFullAdmin says whether the signed-in account has TrueNAS's FULL_ADMIN
// role (auth.me privilege.roles). If TrueNAS does not say, it assumes yes
// and lets TrueNAS refuse.
func isFullAdmin(c *web.Ctx) bool {
	var me struct {
		Privilege *struct {
			Roles roleList `json:"roles"`
		} `json:"privilege"`
	}
	if c.Call("auth.me", &me) != nil || me.Privilege == nil {
		return true
	}
	for _, r := range me.Privilege.Roles {
		if r == "FULL_ADMIN" {
			return true
		}
	}
	return false
}

// SettingsFileKind says what a settings file looks like: "db" for a TrueNAS
// settings database, "tar" for the database with its secret seed, "" for
// anything else.
func SettingsFileKind(head []byte) string {
	if bytes.HasPrefix(head, []byte("SQLite format 3\x00")) {
		return "db"
	}
	if len(head) >= 262 && string(head[257:262]) == "ustar" {
		return "tar"
	}
	return ""
}

// restoreBackup takes the settings file as the raw request body
// (POST /api/system/config-backup/restore?name=<file>&confirm=<nas name>).
func restoreBackup(c *web.Ctx) (any, error) {
	u, ok := uploaderFor(c)
	if !ok {
		return nil, web.Fail(http.StatusNotImplemented, "This build of OpenHex cannot send a settings file to TrueNAS yet.")
	}
	if !isFullAdmin(c) {
		return nil, web.Fail(http.StatusForbidden, onlyFullAdmin)
	}
	q := c.R.URL.Query()
	var info tnInfo
	_ = c.Call("system.info", &info)
	if want := strings.TrimSpace(info.Hostname); want != "" && strings.TrimSpace(q.Get("confirm")) != want {
		return nil, bad("Type the NAS's name, " + want + ", to confirm.")
	}
	size := c.R.ContentLength
	if size <= 0 {
		return nil, bad("Choose a settings file first.")
	}
	if size > maxRestoreBytes {
		return nil, bad("That file is too big to be a TrueNAS settings file (10 MB at most).")
	}
	data, err := io.ReadAll(io.LimitReader(c.R.Body, maxRestoreBytes+1))
	if err != nil || int64(len(data)) != size {
		return nil, bad("The file did not arrive completely. Try again.")
	}
	kind := SettingsFileKind(data)
	if kind == "" {
		return nil, bad("This is not a TrueNAS settings file. Pick the .db or .tar file that Download settings file saved.")
	}
	name := path.Base(strings.TrimSpace(q.Get("name")))
	if name == "" || name == "." || name == "/" {
		name = "settings." + kind
	}
	id, err := u.Upload(c.Context, "config.upload", []any{}, name, bytes.NewReader(data), size)
	if err != nil {
		return nil, web.Fail(http.StatusBadGateway, "TrueNAS did not take the settings file: "+web.Friendly(err.Error()))
	}
	return web.Job{ID: id}, nil
}
