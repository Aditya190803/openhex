package system

import (
	"strings"

	"github.com/Aditya190803/openhex/internal/web"
)

// Updates. Showing the page contacts nothing; only "Check for updates"
// (update.status) and "Install" (update.run) reach TrueNAS's update server.
//
// TrueNAS 25.10 and 27 use update.status / update.run. 25.04 used
// update.check_available / update.update; OpenHex falls back to those when
// the newer methods do not exist.

// UpdateCheck is the answer to "is there an update?".
type UpdateCheck struct {
	State    string `json:"state"` // available | current | restart | offline | error
	Current  string `json:"current"`
	Version  string `json:"version,omitempty"`
	NotesURL string `json:"notes_url,omitempty"`
	Message  string `json:"message"`
	// Downloaded is the percent already downloaded in the background, if any.
	Downloaded *float64 `json:"downloaded,omitempty"`
}

func getUpdate(c *web.Ctx) (any, error) {
	var info tnInfo
	var cfg struct {
		Autocheck bool   `json:"autocheck"`
		Profile   string `json:"profile"`
	}
	var g group
	g.run("info", func() error { return c.Call("system.info", &info) })
	g.run("config", func() error { return c.Call("update.config", &cfg) })
	if failed := g.wait(); len(failed) == 2 {
		return nil, web.Fail(502, "TrueNAS did not send its update settings. Try again.")
	}
	return map[string]any{"current": shortVersion(info.Version), "autocheck": cfg.Autocheck, "profile": cfg.Profile}, nil
}

var offlineErrs = map[string]bool{"ENETUNREACH": true, "ECONNRESET": true, "ETIMEDOUT": true, "ECONNREFUSED": true,
	"EHOSTUNREACH": true, "ENONET": true, "EAI_AGAIN": true}

func checkUpdate(c *web.Ctx) (any, error) {
	var info tnInfo
	_ = c.Call("system.info", &info)
	out := UpdateCheck{Current: shortVersion(info.Version)}
	var st struct {
		Code   string `json:"code"`
		Status *struct {
			New *struct {
				Version  string  `json:"version"`
				NotesURL *string `json:"release_notes_url"`
			} `json:"new_version"`
		} `json:"status"`
		Error *struct {
			Errname string `json:"errname"`
			Reason  string `json:"reason"`
		} `json:"error"`
		Progress *struct {
			Percent float64 `json:"percent"`
			Version string  `json:"version"`
		} `json:"update_download_progress"`
	}
	err := c.Call("update.status", &st)
	if methodMissing(err) {
		return checkUpdateOld(c, out)
	}
	if err != nil {
		return nil, err
	}
	if st.Code == "ERROR" && st.Error != nil {
		return describeUpdateError(out, st.Error.Errname, st.Error.Reason), nil
	}
	if st.Status == nil || st.Status.New == nil {
		out.State, out.Message = "current", "Your NAS is up to date."
		return out, nil
	}
	out.State, out.Version = "available", st.Status.New.Version
	if st.Status.New.NotesURL != nil {
		out.NotesURL = *st.Status.New.NotesURL
	}
	out.Message = "TrueNAS " + out.Version + " is available."
	if st.Progress != nil && st.Progress.Version == out.Version {
		p := st.Progress.Percent
		out.Downloaded = &p
	}
	return out, nil
}

func describeUpdateError(out UpdateCheck, errname, reason string) UpdateCheck {
	switch {
	case errname == "EREBOOTREQUIRED":
		out.State, out.Message = "restart", "An update is installed. Restart the NAS to finish it."
	case offlineErrs[errname] || strings.Contains(strings.ToLower(reason), "connect") || strings.Contains(strings.ToLower(reason), "timeout"):
		out.State, out.Message = "offline", "TrueNAS could not reach its update server. Check that the NAS can reach the internet (its router and DNS settings), then try again."
	case errname == "ENOPKG":
		out.State, out.Message = "current", "There is no newer version for your update channel."
	default:
		out.State, out.Message = "error", "TrueNAS could not check for updates: "+web.Friendly(reason)
	}
	return out
}

// checkUpdateOld uses the TrueNAS 25.04 method.
func checkUpdateOld(c *web.Ctx, out UpdateCheck) (any, error) {
	var st struct {
		Status  string `json:"status"`
		Version string `json:"version"`
		Notes   any    `json:"notes"`
	}
	if err := c.Call("update.check_available", &st); err != nil {
		return describeUpdateError(out, "", err.Error()), nil
	}
	switch st.Status {
	case "AVAILABLE":
		out.State, out.Version, out.Message = "available", shortVersion(st.Version), "TrueNAS "+shortVersion(st.Version)+" is available."
	case "REBOOT_REQUIRED":
		out.State, out.Message = "restart", "An update is installed. Restart the NAS to finish it."
	default:
		out.State, out.Message = "current", "Your NAS is up to date."
	}
	return out, nil
}

func installUpdate(c *web.Ctx) (any, error) {
	var in struct {
		Restart bool `json:"restart"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	// update.run downloads (if needed), installs and, with reboot, restarts.
	job, err := c.StartJob("update.run", map[string]any{"reboot": in.Restart})
	if methodMissing(err) {
		job, err = c.StartJob("update.update", map[string]any{"reboot": in.Restart})
	}
	if err != nil {
		return nil, err
	}
	return job, nil
}
