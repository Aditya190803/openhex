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

// Uploads: the browser sends one file as the raw body of
// POST /api/shares/{name}/files/upload?path=<folder>&name=<file>[&replace=1]
// and OpenHex streams it on to TrueNAS (filesystem.put through /_upload)
// without holding it in memory. The folder must be inside the shared
// folder, as for listing, and the name must be a plain file name.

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
	full := pl.full + "/" + name
	var st tnStat
	if err := c.Call("filesystem.stat", &st, full); err == nil {
		switch {
		case st.Type == "DIRECTORY":
			return nil, fail(http.StatusConflict, "There is already a folder called %s here.", name)
		case st.Type != "FILE" || (st.Realpath != "" && path.Clean(st.Realpath) != full):
			return nil, fail(http.StatusConflict, "%s here is a link, so it cannot be replaced from the browser.", name)
		case q.Get("replace") != "1":
			return nil, fail(http.StatusConflict, "There is already a file called %s here.", name)
		}
	}
	var fs struct {
		Avail *int64 `json:"avail_bytes"`
	}
	if c.Call("filesystem.statfs", &fs, pl.full) == nil && fs.Avail != nil && size > *fs.Avail {
		return nil, fail(http.StatusInsufficientStorage, "There is not enough free space for %s (%s free).", name, sizeText(*fs.Avail))
	}
	// The upload may outlast the usual time limit for a request; it still
	// stops when the browser stops sending.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Context), uploadTime)
	defer cancel()
	if err := sendFile(c, ctx, full, c.R.Body, size); err != nil {
		if errors.Is(err, truenas.ErrShortUpload) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, fail(http.StatusBadRequest, "The upload of %s stopped before the whole file arrived.", name)
		}
		return nil, fail(http.StatusBadGateway, "TrueNAS did not save %s: %s.", name, strings.TrimSuffix(reason(err), "."))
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
