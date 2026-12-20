package system

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Aditya190803/openhex/internal/web"
)

// Configuration backup: TrueNAS writes its settings file through
// core.download("config.save", ...), which starts a job and returns a URL
// path such as /_download/12?auth_token=... on the TrueNAS host. OpenHex
// fetches that path from TrueNAS itself and hands the file to the browser.
//
// Fetching needs an HTTP request to TrueNAS with the same address and
// pinned certificate as the API connection. The TrueNAS client offers that
// when it has a method
//
//	Fetch(ctx context.Context, path string) (*http.Response, error)
//
// Until it does, the route reports supported=false and the page explains it.

// Fetcher fetches a path (like /_download/12?auth_token=...) from the TrueNAS host.
type Fetcher interface {
	Fetch(ctx context.Context, path string) (*http.Response, error)
}

// fetcherFor finds the fetcher for a request. Tests replace it.
var fetcherFor = func(c *web.Ctx) (Fetcher, bool) {
	f, ok := any(c.TN).(Fetcher)
	return f, ok
}

const maxBackupBytes = 256 << 20

func backupInfo(c *web.Ctx) (any, error) {
	_, ok := fetcherFor(c)
	_, canUpload := uploaderFor(c)
	return map[string]any{"supported": ok, "restore_supported": canUpload, "full_admin": isFullAdmin(c)}, nil
}

var downloadPathRE = regexp.MustCompile(`^/_download/\d+(\?[A-Za-z0-9_=&.%-]*)?$`)

func downloadBackup(c *web.Ctx) (any, error) {
	var in struct {
		Secrets bool `json:"include_secrets"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	f, ok := fetcherFor(c)
	if !ok {
		return nil, web.Fail(http.StatusNotImplemented, "This build of OpenHex cannot download the settings file yet.")
	}
	if !isFullAdmin(c) {
		return nil, web.Fail(http.StatusForbidden, onlyFullAdmin)
	}
	var info tnInfo
	_ = c.Call("system.info", &info)
	host := regexp.MustCompile(`[^A-Za-z0-9-]`).ReplaceAllString(info.Hostname, "")
	if host == "" {
		host = "truenas"
	}
	ext := "db"
	if in.Secrets {
		ext = "tar" // the settings database plus the secret seed
	}
	name := fmt.Sprintf("%s-settings-%s.%s", host, time.Now().Format("2006-01-02"), ext)
	opts := map[string]any{"secretseed": in.Secrets, "root_authorized_keys": in.Secrets}
	var reply []any
	if err := c.Call("core.download", &reply, "config.save", []any{opts}, name, false); err != nil {
		return nil, err
	}
	if len(reply) != 2 {
		return nil, web.Fail(http.StatusBadGateway, "TrueNAS gave an unexpected answer. Try again.")
	}
	path, _ := reply[1].(string)
	if !downloadPathRE.MatchString(path) {
		return nil, web.Fail(http.StatusBadGateway, "TrueNAS gave an unexpected download address. Try again.")
	}
	resp, err := f.Fetch(c.Context, path)
	if err != nil {
		return nil, web.Fail(http.StatusBadGateway, "OpenHex could not fetch the settings file from TrueNAS. Try again.")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, web.Fail(http.StatusBadGateway, fmt.Sprintf("TrueNAS refused to hand over the settings file (%d). Try again.", resp.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBackupBytes+1))
	if err != nil {
		return nil, web.Fail(http.StatusBadGateway, "The settings file did not arrive completely. Try again.")
	}
	if len(data) > maxBackupBytes {
		return nil, web.Fail(http.StatusBadGateway, "The settings file is unexpectedly large.")
	}
	if id, ok := reply[0].(float64); ok {
		// The job finishes once its output was read; report a failure if it had one.
		ctx, cancel := context.WithTimeout(c.Context, 30*time.Second)
		defer cancel()
		if j, err := c.TN.WaitJob(ctx, int64(id)); err != nil && j.State == "FAILED" {
			return nil, web.Fail(http.StatusBadGateway, "TrueNAS could not save its settings: "+web.Friendly(strings.TrimSpace(j.Error)))
		}
	}
	mime := "application/octet-stream"
	if ext == "tar" {
		mime = "application/x-tar"
	}
	return map[string]any{"filename": name, "size": len(data), "type": mime, "data": base64.StdEncoding.EncodeToString(data)}, nil
}
