package shares

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

// The file browser's writes: new folders and uploads.
//
// Uploads: the browser sends one file as the raw body of
// POST /api/shares/{name}/files/upload?path=<folder>&name=<file>[&replace=1]
// and OpenHex streams it on to TrueNAS (filesystem.put through /_upload)
// without holding it in memory. The folder must be inside the shared
// folder, as for listing, and the name must be a plain file name.
//
// TrueNAS runs filesystem.mkdir and filesystem.put as root, and OpenHex can
// only reach the files through those calls, so it cannot hold a folder open
// with O_NOFOLLOW itself. Instead every write:
//  1. refuses read-only shares, people who may only read the share and
//     read-only datasets, and accounts without FULL_ADMIN for uploads
//     (checkWritable, access.go);
//  2. requires the target folder's real path to be exactly its path below
//     the shared folder (no link anywhere on the way, not even one that
//     stays inside), and checks again with filesystem.statfs, which opens the
//     path with RESOLVE_NO_SYMLINKS, right before writing;
//  3. relies on TrueNAS's own no-follow open for the file (filesystem.put
//     uses safe_open with RESOLVE_NO_SYMLINKS on current versions);
//  4. checks afterwards that what was made is where it was meant to be
//     (checkWritten), and reports it if not.

const uploadTime = 6 * time.Hour

// uploadLimit is the biggest file taken (10 GB); bigger files are better
// copied over the network share. Tests lower it.
var uploadLimit int64 = 10_000_000_000

// sendFile writes size bytes from body to dest on the NAS and waits until
// TrueNAS has finished writing. Tests replace it.
var sendFile = func(c *web.Ctx, ctx context.Context, dest string, body io.Reader, size int64) error {
	id, err := c.TN.Put(ctx, dest, truenas.PutOptions{}, body, size)
	if err != nil {
		return err
	}
	_, err = c.TN.WaitJob(ctx, id)
	return err
}

// validFileName checks the name of an uploaded file.
func validFileName(n string) string {
	switch {
	case n == "":
		return "The file has no name."
	case n == "." || n == "..":
		return "That name cannot be used for a file."
	case len(n) > 255:
		return "That file name is too long (255 bytes at most)."
	case strings.ContainsAny(n, "/\\"):
		return "A file name cannot contain / or \\."
	case strings.IndexFunc(n, unicode.IsControl) >= 0:
		return "That file name contains characters that cannot be used."
	case strings.HasPrefix(n, "."):
		return "Names that start with a dot are hidden on the NAS. Rename the file first."
	case strings.TrimSpace(n) != n:
		return "The name cannot start or end with a space."
	}
	return ""
}

// validNewFolderName checks a name for a new folder: the shared folder
// rules plus no control characters and no leading dot (hidden on the NAS).
func validNewFolderName(n string) string {
	if msg := validFolderName(n); msg != "" {
		return msg
	}
	switch {
	case strings.IndexFunc(n, unicode.IsControl) >= 0:
		return "That folder name contains characters that cannot be used."
	case strings.HasPrefix(n, "."):
		return "Names that start with a dot are hidden on the NAS. Pick another name."
	}
	return ""
}

func makeFolder(c *web.Ctx) (any, error) {
	var in struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	if msg := validNewFolderName(in.Name); msg != "" {
		return nil, web.Fail(http.StatusBadRequest, msg)
	}
	pl, err := resolve(c, c.Path("name"), in.Path)
	if err != nil {
		return nil, err
	}
	if pl.st.Type != "DIRECTORY" {
		return nil, web.Fail(http.StatusBadRequest, "New folders go inside a folder.")
	}
	wc, err := checkWritable(c, pl)
	if err != nil {
		return nil, err
	}
	full := pl.full + "/" + in.Name
	if err := c.Call("filesystem.mkdir", nil, map[string]any{"path": full, "options": map[string]any{"mode": "775", "raise_chmod_error": false}}); err != nil {
		switch {
		case strings.Contains(err.Error(), "exists"):
			return nil, fail(http.StatusConflict, "There is already something called %s here.", in.Name)
		case denied(err):
			return nil, web.Fail(http.StatusForbidden, "Your account is not allowed to make folders here.")
		}
		return nil, err
	}
	if err := checkWritten(c, full, wc.real+"/"+in.Name, "DIRECTORY", in.Name); err != nil {
		return nil, err
	}
	rel := in.Name
	if pl.rel != "" {
		rel = pl.rel + "/" + in.Name
	}
	return map[string]any{"ok": true, "path": rel}, nil
}

func uploadFile(c *web.Ctx) (any, error) {
	q := c.R.URL.Query()
	name := q.Get("name")
	if msg := validFileName(name); msg != "" {
		return nil, web.Fail(http.StatusBadRequest, msg)
	}
	size := c.R.ContentLength
	if size < 0 {
		return nil, web.Fail(http.StatusLengthRequired, "The upload did not say how big the file is.")
	}
	if size > uploadLimit {
		return nil, fail(http.StatusRequestEntityTooLarge, "%s is too big to upload here (%s at most). Copy it from a computer through the shared folder instead.", name, sizeText(uploadLimit))
	}
	pl, err := resolve(c, c.Path("name"), q.Get("path"))
	if err != nil {
		return nil, err
	}
	if pl.st.Type != "DIRECTORY" {
		return nil, web.Fail(http.StatusBadRequest, "Files are uploaded into a folder.")
	}
	if !fullAdmin(c) {
		return nil, web.Fail(http.StatusForbidden, onlyFullAdmin)
	}
	wc, err := checkWritable(c, pl)
	if err != nil {
		return nil, err
	}
	full := pl.full + "/" + name
	wantReal := wc.real + "/" + name
	var st tnStat
	if err := c.Call("filesystem.stat", &st, full); err == nil {
		switch {
		case st.Type == "DIRECTORY":
			return nil, fail(http.StatusConflict, "There is already a folder called %s here.", name)
		case st.Type != "FILE" || (st.Realpath != "" && path.Clean(st.Realpath) != wantReal):
			return nil, fail(http.StatusConflict, "%s here is a link, so it cannot be replaced from the browser.", name)
		case q.Get("replace") != "1":
			return nil, fail(http.StatusConflict, "There is already a file called %s here.", name)
		}
	}
	if wc.fs.Avail != nil && size > *wc.fs.Avail {
		return nil, fail(http.StatusInsufficientStorage, "There is not enough free space for %s (%s free).", name, sizeText(*wc.fs.Avail))
	}
	// The upload may outlast the usual time limit for a request; it still
	// stops when the browser stops sending.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Context), uploadTime)
	defer cancel()
	if err := sendFile(c, ctx, full, c.R.Body, size); err != nil {
		if errors.Is(err, truenas.ErrShortUpload) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, fail(http.StatusBadRequest, "The upload of %s stopped before the whole file arrived.", name)
		}
		if denied(err) {
			return nil, web.Fail(http.StatusForbidden, onlyFullAdmin)
		}
		return nil, fail(http.StatusBadGateway, "TrueNAS did not save %s: %s.", name, strings.TrimSuffix(reason(err), "."))
	}
	if err := checkWritten(c, full, wantReal, "FILE", name); err != nil {
		return nil, err
	}
	rel := name
	if pl.rel != "" {
		rel = pl.rel + "/" + name
	}
	return map[string]any{"ok": true, "name": name, "path": rel, "size": size}, nil
}

// sizeText is a short decimal size such as "1.5 GB".
func sizeText(n int64) string {
	units := []string{"bytes", "KB", "MB", "GB", "TB", "PB"}
	v := float64(n)
	i := 0
	for v >= 1000 && i < len(units)-1 {
		v /= 1000
		i++
	}
	if i == 0 || v >= 10 {
		return strconv.FormatFloat(v, 'f', 0, 64) + " " + units[i]
	}
	return strconv.FormatFloat(v, 'f', 1, 64) + " " + units[i]
}
