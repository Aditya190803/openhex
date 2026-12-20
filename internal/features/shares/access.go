package shares

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"path"
	"strings"

	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

// Who may do what in the file browser.
//
// TrueNAS lets only a full administrator read or write file contents:
// filesystem.get (opening, previews, downloads) and filesystem.put (uploads)
// both need the FULL_ADMIN role (plugins/filesystem.py), while listing needs
// FILESYSTEM_ATTRS_READ and new folders FILESYSTEM_DATA_WRITE. OpenHex reads
// the signed-in account's roles from auth.me and offers only what will work.
//
// Writes (new folders, uploads) are also refused when the shared folder is
// marked read-only, when its access list lets this person only read it, and
// when the folder's dataset is mounted read-only.

const onlyFullAdmin = "Only a full administrator can open or upload files here."

// roleNames decodes roles sent as a list or as {"$set": [...]}.
type roleNames []string

func (r *roleNames) UnmarshalJSON(b []byte) error {
	var list []string
	if json.Unmarshal(b, &list) == nil {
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

// fullAdmin says whether the signed-in account has TrueNAS's FULL_ADMIN
// role. If TrueNAS does not say, it assumes yes and lets TrueNAS refuse.
func fullAdmin(c *web.Ctx) bool {
	var me struct {
		Privilege *struct {
			Roles roleNames `json:"roles"`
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

// denied reports whether TrueNAS refused a call for lack of rights.
func denied(err error) bool {
	var te *truenas.Error
	if !errors.As(err, &te) {
		return false
	}
	m := te.Error() + " " + te.Message + " " + te.Data.Errname
	return strings.Contains(m, "Not authorized") || strings.Contains(m, "not authorized") || strings.Contains(m, "EACCES") || strings.Contains(m, "EPERM")
}

// shareAccessFor reads the share's access list for the signed-in person:
// "write", "read", "none" (an entry blocks them), or "" when no entry names
// them (the list then says nothing about how an administrator uses the
// browser). As in Samba, a DENIED entry wins over an ALLOWED one.
func shareAccessFor(c *web.Ctx, s tnShare) string {
	acl, err := getACL(c, s.Name)
	if err != nil || len(acl) == 0 {
		return "" // no list stored: Samba's default, everyone may change files
	}
	var me []struct {
		UID      int    `json:"uid"`
		Username string `json:"username"`
		Group    *struct {
			GID int `json:"bsdgrp_gid"`
		} `json:"group"`
		Groups []int `json:"groups"`
	}
	gids := map[int]bool{}
	uid := -1
	if c.Call("user.query", &me, [][]any{{"username", "=", c.User}}) == nil && len(me) == 1 {
		uid = me[0].UID
		if me[0].Group != nil {
			gids[me[0].Group.GID] = true
		}
		if len(me[0].Groups) > 0 {
			var groups []struct {
				GID int `json:"gid"`
			}
			if c.Call("group.query", &groups, [][]any{{"id", "in", me[0].Groups}}) == nil {
				for _, g := range groups {
					gids[g.GID] = true
				}
			}
		}
	}
	best, blocked := "", false
	for _, e := range acl {
		match := false
		switch {
		case e.SID != nil && *e.SID == everyoneSID:
			match = true
		case e.WhoID != nil && (e.WhoID.IDType == "USER" || e.WhoID.IDType == "BOTH") && e.WhoID.ID == uid:
			match = true
		case e.WhoID != nil && (e.WhoID.IDType == "GROUP" || e.WhoID.IDType == "BOTH") && gids[e.WhoID.ID]:
			match = true
		case e.WhoID != nil && e.WhoID.IDType == "USER" && e.WhoStr != nil && *e.WhoStr == c.User:
			match = true
		}
		if !match {
			continue
		}
		if e.Type == "DENIED" {
			blocked = true
			continue
		}
		if e.Perm == "READ" {
			if best == "" {
				best = "read"
			}
		} else {
			best = "write"
		}
	}
	if blocked {
		return "none"
	}
	return best
}

type statfsInfo struct {
	Flags []string `json:"flags"`
	Avail *int64   `json:"avail_bytes"`
}

// writeCheck is the result of checking a folder before writing into it.
type writeCheck struct {
	fs   statfsInfo
	real string // the folder's real path; equal to its path below the share
}

// whyReadOnly says why files cannot be added to the shared folder at all,
// or "".
func whyReadOnly(c *web.Ctx, s tnShare) string {
	if s.Readonly {
		return "This shared folder is set to read-only, so nothing can be added to it here."
	}
	switch shareAccessFor(c, s) {
	case "read":
		return "You can only read this shared folder, so you cannot add to it."
	case "none":
		return "This shared folder's access list blocks you, so you cannot add to it."
	}
	return ""
}

// checkWritable checks a folder just before OpenHex writes into it:
//   - the share and the person may write (whyReadOnly);
//   - the folder's real path is exactly its path below the shared folder, so
//     no part of it is a link, not even one that stays inside the share;
//   - filesystem.statfs opens the folder with RESOLVE_NO_SYMLINKS, so it
//     fails if a link appeared in the path since, and its flags say whether
//     the dataset is mounted read-only.
func checkWritable(c *web.Ctx, pl *place) (*writeCheck, error) {
	if msg := whyReadOnly(c, pl.share); msg != "" {
		return nil, web.Fail(http.StatusForbidden, msg)
	}
	if pl.st.Type != "DIRECTORY" {
		return nil, web.Fail(http.StatusBadRequest, "That is a file, not a folder.")
	}
	want := pl.rootReal
	if pl.rel != "" {
		want += "/" + pl.rel
	}
	if pl.st.Realpath != "" && path.Clean(pl.st.Realpath) != want {
		return nil, web.Fail(http.StatusForbidden, "This folder is reached through a link, so nothing can be added to it from the browser.")
	}
	var fs statfsInfo
	if err := c.Call("filesystem.statfs", &fs, pl.full); err != nil {
		if strings.Contains(err.Error(), "ELOOP") || strings.Contains(err.Error(), "Symlinks are not permitted") {
			return nil, web.Fail(http.StatusForbidden, "This folder is reached through a link, so nothing can be added to it from the browser.")
		}
		return nil, web.Fail(http.StatusNotFound, "That folder cannot be reached right now: "+reason(err))
	}
	for _, f := range fs.Flags {
		if f == "RO" {
			return nil, web.Fail(http.StatusForbidden, "This folder's dataset is read-only, so nothing can be added to it.")
		}
	}
	return &writeCheck{fs: fs, real: want}, nil
}

// checkWritten looks at what a write made: its real path must be exactly
// where OpenHex meant to write, and it must be of the kind written. If a
// folder on the way was swapped for a link while TrueNAS wrote (TrueNAS runs
// these calls as root), it says so. TrueNAS's API has no call to remove a
// file or folder, so OpenHex cannot take the write back; it reports it and
// logs where it went.
func checkWritten(c *web.Ctx, dest, wantReal, kind, name string) error {
	var st tnStat
	err := c.Call("filesystem.stat", &st, dest)
	if err == nil && st.Type == kind && (st.Realpath == "" || path.Clean(st.Realpath) == wantReal) {
		return nil
	}
	got := st.Realpath
	if err != nil {
		got = "(cannot be read: " + reason(err) + ")"
	}
	log.Printf("files: %s for %s was written to %s, not %s; a folder on the way may have been replaced by a link", kind, c.User, got, wantReal)
	return fail(http.StatusConflict, "The folder changed while %s was being saved, so it may not be where you see it. Check the shared folder from a computer.", name)
}
