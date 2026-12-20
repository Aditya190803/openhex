package truenas

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path"
	"strings"
)

// PutOptions are the options of filesystem.put.
type PutOptions struct {
	// Append adds to the end of an existing file instead of replacing it.
	Append bool `json:"append,omitempty"`
	// Mode sets Unix permissions; nil keeps what the folder hands down.
	Mode *int `json:"mode,omitempty"`
}

// Put streams size bytes from body to dest on the NAS through TrueNAS's
// HTTP upload endpoint and returns the id of the filesystem.put job that
// writes them. Wait for the job (WaitJob) to know the file is complete.
//
// TrueNAS takes uploads as POST /_upload/ with a multipart form: a "data"
// part {"method": "filesystem.put", "params": [dest, options]} first, then
// the file in a "file" part, authorised by a short-lived single-use token
// (auth.generate_token) in "Authorization: Token ...". It answers
// {"job_id": n}. The body is streamed with an exact Content-Length, never
// held in memory, and only filesystem.put can be called this way.
func (c *Client) Put(ctx context.Context, dest string, opts PutOptions, body io.Reader, size int64) (int64, error) {
	if !strings.HasPrefix(dest, "/") || path.Clean(dest) != dest {
		return 0, errors.New("not a file path for an upload")
	}
	return c.Upload(ctx, "filesystem.put", []any{dest, opts}, path.Base(dest), body, size)
}

// uploadMethods are the job methods that may take a file through /_upload/.
var uploadMethods = map[string]bool{"filesystem.put": true, "config.upload": true}

// Upload streams size bytes from body to a TrueNAS job method that reads a
// file from its input pipe (filesystem.put, config.upload) through
// POST /_upload/, and returns the job's id. See Put.
func (c *Client) Upload(ctx context.Context, method string, params []any, filename string, body io.Reader, size int64) (int64, error) {
	if c.httpBase == "" {
		return 0, errors.New("no TrueNAS address for uploads")
	}
	if !uploadMethods[method] || size < 0 {
		return 0, errors.New("not an upload TrueNAS takes")
	}
	if params == nil {
		params = []any{}
	}
	if filename == "" {
		filename = "upload"
	}
	var token string
	// ttl 300 s, no attributes, same origin only, single use.
	if err := c.Call(ctx, "auth.generate_token", &token, 300, map[string]any{}, true, true); err != nil {
		return 0, fmt.Errorf("TrueNAS did not allow the upload: %w", err)
	}
	if token == "" {
		return 0, errors.New("TrueNAS sent no upload token")
	}
	data, err := json.Marshal(map[string]any{"method": method, "params": params})
	if err != nil {
		return 0, err
	}
	// Build the form's head and tail around the file so the whole body has
	// a known length.
	var head, tail bytes.Buffer
	mw := multipart.NewWriter(&head)
	if err := mw.WriteField("data", string(data)); err != nil {
		return 0, err
	}
	if _, err := mw.CreateFormFile("file", filename); err != nil {
		return 0, err
	}
	headLen := head.Len()
	if err := mw.Close(); err != nil { // writes the closing boundary
		return 0, err
	}
	tail.Write(head.Bytes()[headLen:])
	head.Truncate(headLen)

	file := &exactReader{r: body, left: size}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.httpBase+"/_upload/",
		io.MultiReader(bytes.NewReader(head.Bytes()), file, bytes.NewReader(tail.Bytes())))
	if err != nil {
		return 0, err
	}
	req.ContentLength = int64(head.Len()) + size + int64(tail.Len())
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Token "+token)
	resp, err := c.http.Do(req)
	if err != nil {
		if file.err != nil {
			return 0, file.err
		}
		return 0, fmt.Errorf("could not send the file to TrueNAS: %w", err)
	}
	defer resp.Body.Close()
	reply, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(reply))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		if msg == "" {
			msg = resp.Status
		}
		return 0, fmt.Errorf("TrueNAS refused the upload: %s", msg)
	}
	var out struct {
		JobID *int64 `json:"job_id"`
	}
	if err := json.Unmarshal(reply, &out); err != nil || out.JobID == nil {
		return 0, errors.New("TrueNAS sent an unexpected reply to the upload")
	}
	return *out.JobID, nil
}

// ErrShortUpload is returned by Put when the body ends before size bytes,
// for example because the browser stopped sending.
var ErrShortUpload = errors.New("the file ended early")

// exactReader passes on exactly left bytes of r and reports a short body.
type exactReader struct {
	r    io.Reader
	left int64
	err  error
}

func (e *exactReader) Read(p []byte) (int, error) {
	if e.left <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > e.left {
		p = p[:e.left]
	}
	n, err := e.r.Read(p)
	e.left -= int64(n)
	if err == io.EOF {
		if e.left > 0 {
			e.err = ErrShortUpload
			return n, e.err
		}
		return n, io.EOF
	}
	if err != nil {
		e.err = err
	}
	return n, err
}
