package backup

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Aditya190803/openhex/internal/web"
)

// "Bring over": copy files in from another NAS or computer (rsync), from
// another TrueNAS (replication PULL), and advice for USB disks.
//
// Imports are rsync tasks whose description starts with importPrefix, and
// PULL replication tasks named with importPrefix. They are made disabled
// (no schedule) and run once; people can run them again or delete them.

type rsyncTask struct {
	ID             int      `json:"id"`
	Path           string   `json:"path"`
	Mode           string   `json:"mode"`
	RemoteHost     *string  `json:"remotehost"`
	RemoteModule   *string  `json:"remotemodule"`
	RemotePath     string   `json:"remotepath"`
	Direction      string   `json:"direction"`
	Desc           string   `json:"desc"`
	Enabled        bool     `json:"enabled"`
	Locked         bool     `json:"locked"`
	SSHCredentials *sshCred `json:"ssh_credentials"`
	Job            *struct {
		ID           int64           `json:"id"`
		State        string          `json:"state"`
		Error        string          `json:"error"`
		TimeFinished json.RawMessage `json:"time_finished"`
		Progress     struct {
			Percent float64 `json:"percent"`
		} `json:"progress"`
	} `json:"job"`
}

type importView struct {
	Kind     string     `json:"kind"` // rsync or truenas
	ID       int        `json:"id"`
	Title    string     `json:"title"`
	From     string     `json:"from"`
	Folder   string     `json:"folder"`
	Size     int64      `json:"size"`
	State    string     `json:"state"` // never, running, done, failed
	Error    string     `json:"error,omitempty"`
	Finished *time.Time `json:"finished"`
	Job      int64      `json:"job,omitempty"`
}

var hostOnlyRE = regexp.MustCompile(`^([A-Za-z0-9_.-]+@)?[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$|^([A-Za-z0-9_.-]+@)?\[?[0-9a-fA-F:.]+\]?$`)
var moduleRE = regexp.MustCompile(`^[A-Za-z0-9_.-][A-Za-z0-9_. -]*$`)

func listImports(c *web.Ctx) (any, error) {
	ds, err := loadDatasets(c)
	if err != nil {
		return nil, err
	}
	used := map[string]int64{}
	for _, d := range ds {
		used[d.ID] = d.used()
	}
	out := []importView{}
	var tasks []rsyncTask
	err = c.Call("rsynctask.query", &tasks)
	if err != nil && !methodMissing(err) {
		return nil, err
	}
	for _, t := range tasks {
		if !strings.HasPrefix(t.Desc, importPrefix) {
			continue
		}
		folder := strings.TrimPrefix(t.Path, "/mnt/")
		v := importView{Kind: "rsync", ID: t.ID, Title: strings.TrimPrefix(t.Desc, importPrefix), Folder: folder, Size: used[folder], State: "never"}
		if t.Mode == "MODULE" {
			v.From = fmt.Sprintf("%s, folder %s", deref(t.RemoteHost), deref(t.RemoteModule))
		} else {
			host := deref(t.RemoteHost)
			if t.SSHCredentials != nil {
				host = t.SSHCredentials.Name
			}
			v.From = fmt.Sprintf("%s, %s", host, t.RemotePath)
		}
		if t.Job != nil {
			switch t.Job.State {
			case "RUNNING", "WAITING":
				v.State, v.Job = "running", t.Job.ID
			case "SUCCESS":
				v.State = "done"
			case "FAILED", "ABORTED":
				v.State, v.Error = "failed", web.Friendly(t.Job.Error)
			}
			v.Finished = timePtr(tnTime(t.Job.TimeFinished))
		}
		out = append(out, v)
	}
	reps, err := loadReplications(c)
	if err != nil {
		return nil, err
	}
	for _, r := range reps {
		if r.kind() != "import" {
			continue
		}
		v := importView{Kind: "truenas", ID: r.ID, Title: strings.TrimPrefix(r.Name, importPrefix), Folder: r.TargetDataset,
			Size: used[r.TargetDataset], State: "never"}
		from := ""
		if r.SSHCredentials != nil {
			from = r.SSHCredentials.Name
		}
		v.From = strings.TrimSpace(from + ", " + strings.Join(r.SourceDatasets, ", "))
		switch r.State.State {
		case "RUNNING", "WAITING":
			v.State = "running"
			if r.Job != nil {
				v.Job = r.Job.ID
			}
		case "FINISHED":
			v.State = "done"
		case "ERROR":
			v.State, v.Error = "failed", r.State.Error
		}
		if v.State == "done" || v.State == "failed" {
			v.Finished = timePtr(tnTime(r.State.Datetime))
		}
		out = append(out, v)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	pools, err := poolNames(c)
	if err != nil {
		return nil, err
	}
	conns, err := connections(c)
	if err != nil {
		return nil, err
	}
	return map[string]any{"imports": out, "pools": pools, "connections": conns}, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

type importIn struct {
	Source        string `json:"source"` // rsync-module, rsync-ssh, truenas
	Host          string `json:"host"`
	Module        string `json:"module"`
	RemotePath    string `json:"remote_path"`
	Connection    int    `json:"connection"`
	RemoteDataset string `json:"remote_dataset"`
	Pool          string `json:"pool"`
	FolderName    string `json:"folder_name"`
}

func createImport(c *web.Ctx) (any, error) {
	var in importIn
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	switch in.Source {
	case "truenas":
		out, err := createPull(c, planIn{Connection: in.Connection, RemoteDataset: in.RemoteDataset, Pool: in.Pool, FolderName: in.FolderName}, true)
		if err != nil {
			return nil, err
		}
		m := out.(map[string]any)
		m["kind"] = "truenas"
		m["id"] = m["plan"].(planView).ID
		return m, nil
	case "rsync-module", "rsync-ssh":
	default:
		return nil, bad("Choose where the files are coming from.")
	}
	task := map[string]any{
		"user": "root", "direction": "PULL", "enabled": false, "recursive": true, "times": true,
		"compress": true, "archive": true, "delete": false, "preserveperm": false, "preserveattr": false, "delayupdates": true,
		"extra": []string{},
	}
	var title string
	if in.Source == "rsync-module" {
		host := strings.TrimSpace(in.Host)
		mod := strings.Trim(strings.TrimSpace(in.Module), "/")
		if host == "" || !hostOnlyRE.MatchString(host) {
			return nil, bad("Enter the other NAS's address, such as 192.168.1.30.")
		}
		if mod == "" || !moduleRE.MatchString(mod) {
			return nil, bad("Enter the name of the shared folder (rsync module) on the other NAS.")
		}
		task["mode"], task["remotehost"], task["remotemodule"] = "MODULE", host, mod
		title = mod + " from " + host
	} else {
		cred, err := connectionByID(c, in.Connection)
		if err != nil {
			return nil, err
		}
		rp := strings.TrimSpace(in.RemotePath)
		if !strings.HasPrefix(rp, "/") && !strings.HasPrefix(rp, "~") {
			return nil, bad("Enter the full path of the folder on the other computer, such as /Users/sam/Pictures.")
		}
		if strings.ContainsAny(rp, "\n\r\x00") {
			return nil, bad("That path is not valid.")
		}
		task["mode"], task["ssh_credentials"], task["remotepath"] = "SSH", cred.ID, rp
		title = rp + " from " + cred.Name
	}
	target, err := newFolderTarget(c, in.Pool, in.FolderName)
	if err != nil {
		return nil, err
	}
	task["path"] = "/mnt/" + target
	task["desc"] = importPrefix + title
	if err := c.Call("pool.dataset.create", nil, map[string]any{"name": target, "share_type": "GENERIC"}); err != nil {
		return nil, err
	}
	var created rsyncTask
	if err := c.Call("rsynctask.create", &created, task); err != nil {
		_ = c.Call("pool.dataset.delete", nil, target, map[string]any{"recursive": false})
		if methodMissing(err) {
			return nil, web.Fail(http.StatusNotImplemented, "This TrueNAS version cannot copy with rsync.")
		}
		return nil, err
	}
	job, err := c.StartJob("rsynctask.run", created.ID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"kind": "rsync", "id": created.ID, "job": job.ID, "folder": target}, nil
}

func importTarget(c *web.Ctx) (string, int, error) {
	id, err := pathID(c)
	if err != nil {
		return "", 0, err
	}
	kind := c.Path("kind")
	if kind != "rsync" && kind != "truenas" {
		return "", 0, web.Fail(http.StatusNotFound, "Unknown kind of copy.")
	}
	if kind == "rsync" {
		var rows []rsyncTask
		if err := c.Call("rsynctask.query", &rows, [][]any{{"id", "=", id}}); err != nil {
			return "", 0, err
		}
		if len(rows) == 0 || !strings.HasPrefix(rows[0].Desc, importPrefix) {
			return "", 0, web.Fail(http.StatusNotFound, "That copy no longer exists.")
		}
		if rows[0].Job != nil && (rows[0].Job.State == "RUNNING" || rows[0].Job.State == "WAITING") {
			return "", 0, web.Fail(http.StatusConflict, "This copy is running right now.")
		}
		return kind, id, nil
	}
	reps, err := loadReplications(c)
	if err != nil {
		return "", 0, err
	}
	for _, r := range reps {
		if r.ID == id && r.kind() == "import" {
			if r.State.State == "RUNNING" {
				return "", 0, web.Fail(http.StatusConflict, "This copy is running right now.")
			}
			return kind, id, nil
		}
	}
	return "", 0, web.Fail(http.StatusNotFound, "That copy no longer exists.")
}

func runImport(c *web.Ctx) (any, error) {
	kind, id, err := importTarget(c)
	if err != nil {
		return nil, err
	}
	if kind == "rsync" {
		return c.StartJob("rsynctask.run", id)
	}
	return c.StartJob("replication.run", id)
}

func deleteImport(c *web.Ctx) (any, error) {
	kind, id, err := importTarget(c)
	if err != nil {
		return nil, err
	}
	method := "replication.delete"
	if kind == "rsync" {
		method = "rsynctask.delete"
	}
	if err := c.Call(method, nil, id); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": id}, nil
}

// usbImport explains what TrueNAS can do with a USB disk. Older TrueNAS had
// pool.import_disk for FAT/NTFS/ext disks; 25.10 and 27 no longer have it.
func usbImport(c *web.Ctx) (any, error) {
	var locales []string
	err := c.Call("pool.import_disk_msdosfs_locales", &locales)
	legacy := err == nil
	var unused []struct {
		Name  string          `json:"name"`
		Size  json.RawMessage `json:"size"`
		Model string          `json:"model"`
		Bus   string          `json:"bus"`
	}
	_ = c.Call("disk.details", &unused, map[string]any{"type": "UNUSED"})
	disks := []map[string]any{}
	for _, d := range unused {
		disks = append(disks, map[string]any{"name": d.Name, "size": num(d.Size), "model": d.Model, "usb": strings.EqualFold(d.Bus, "USB")})
	}
	msg := "This TrueNAS version cannot copy files straight off a USB disk formatted for Windows or Mac (NTFS, exFAT, FAT or APFS)."
	if legacy {
		msg = "This TrueNAS version still has the old USB import tool, but OpenHex does not drive it. Use one of the ways below."
	}
	return map[string]any{"supported": false, "legacy_tool": legacy, "message": msg, "disks": disks}, nil
}
