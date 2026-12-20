package storage

// Encrypted pools and folders: see which are locked, unlock them with a
// passphrase or a key file, lock passphrase-protected ones, download keys
// and change the passphrase or key. TrueNAS methods: pool.dataset.query,
// pool.dataset.encryption_summary, pool.dataset.unlock, pool.dataset.lock,
// pool.dataset.export_key and pool.dataset.change_key (all but the query
// are jobs). The key file format is TrueNAS's own ({"<dataset>": "<hex key>"}),
// so a file saved here also unlocks the pool in TrueNAS's own web UI.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Aditya190803/openhex/internal/web"
)

func init() {
	web.Handle("GET /api/storage/encryption", listEncryption)
	web.Handle("GET /api/storage/encryption/summary", encryptionSummary)
	web.Handle("POST /api/storage/encryption/unlock", unlockEncrypted)
	web.Handle("POST /api/storage/encryption/lock", lockEncrypted)
	web.Handle("GET /api/storage/encryption/key", downloadKey)
	web.Handle("POST /api/storage/encryption/key", changeKey)
	web.Handle("GET /api/storage/encryption/new-key", newKey)
}

// MinPassphrase is TrueNAS's shortest passphrase.
const MinPassphrase = 8

var hexKeyRE = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// NewSecret is the passphrase or key for a new encryption root.
type NewSecret struct {
	Passphrase string `json:"passphrase"`
	Key        string `json:"key"`
	// Saved says the person ticked that they saved the key or passphrase.
	Saved bool `json:"saved"`
}

// Check explains what is wrong in plain words, or returns "".
func (n *NewSecret) Check() string {
	n.Key = strings.ToLower(strings.TrimSpace(n.Key))
	switch {
	case n.Passphrase != "" && n.Key != "":
		return "Choose a passphrase or a key file, not both."
	case n.Passphrase == "" && n.Key == "":
		return "Choose a passphrase, or make a key file."
	case n.Key != "" && !hexKeyRE.MatchString(n.Key):
		return "That key is not valid. Make a new key file and try again."
	case n.Passphrase != "" && len([]rune(n.Passphrase)) < MinPassphrase:
		return fmt.Sprintf("Use a passphrase of at least %d characters.", MinPassphrase)
	case n.Passphrase != "" && strings.TrimSpace(n.Passphrase) != n.Passphrase:
		return "The passphrase cannot start or end with a space."
	case !n.Saved && n.Key != "":
		return "Download the key file and tick that you saved it first. Without it the files cannot be read again."
	case !n.Saved:
		return "Tick that you saved the passphrase first. Without it the files cannot be read again."
	}
	return ""
}

// Options are pool.create's and pool.dataset.create's encryption_options.
func (n NewSecret) Options() map[string]any {
	o := map[string]any{"algorithm": "AES-256-GCM", "generate_key": false}
	if n.Key != "" {
		o["key"] = n.Key
	} else {
		o["passphrase"] = n.Passphrase
	}
	return o
}

// ---- reading the state ----

type encDS struct {
	ID             string  `json:"id"`
	Pool           string  `json:"pool"`
	Encrypted      bool    `json:"encrypted"`
	EncryptionRoot *string `json:"encryption_root"`
	Locked         bool    `json:"locked"`
	KeyFormat      *struct {
		Value *string `json:"value"`
	} `json:"key_format"`
}

func (d encDS) root() string {
	if d.EncryptionRoot != nil {
		return *d.EncryptionRoot
	}
	return ""
}

func (d encDS) kind() string {
	if d.KeyFormat != nil && d.KeyFormat.Value != nil && strings.EqualFold(*d.KeyFormat.Value, "PASSPHRASE") {
		return "passphrase"
	}
	return "key"
}

func under(id, root string) bool { return id == root || strings.HasPrefix(id, root+"/") }

// encWorld is every encrypted dataset, by id.
type encWorld map[string]encDS

func loadEnc(c *web.Ctx) (encWorld, error) {
	var rows []encDS
	if err := c.Call("pool.dataset.query", &rows, [][]any{{"encrypted", "=", true}},
		map[string]any{"extra": map[string]any{"flat": true, "retrieve_children": false}}); err != nil {
		return nil, err
	}
	w := encWorld{}
	for _, r := range rows {
		if r.Encrypted {
			w[r.ID] = r
		}
	}
	return w, nil
}

// target is the encryption root to unlock or lock for a dataset: its own
// root, or the highest locked root above it (TrueNAS unlocks parents first).
func (w encWorld) target(id string) (string, error) {
	d, ok := w[id]
	if !ok {
		return "", web.Fail(http.StatusBadRequest, fmt.Sprintf("%s is not encrypted.", id))
	}
	t := d.root()
	if t == "" {
		t = id
	}
	for cur := path.Dir(t); cur != "." && cur != "/"; cur = path.Dir(cur) {
		if p, ok := w[cur]; ok && p.root() == cur && p.Locked {
			t = cur
		}
	}
	return t, nil
}

// EncRoot is one encryption root as the pages show it.
type EncRoot struct {
	Name    string   `json:"name"`
	Pool    string   `json:"pool"`
	IsPool  bool     `json:"is_pool"`
	Kind    string   `json:"kind"` // passphrase | key
	Locked  bool     `json:"locked"`
	Folders []string `json:"folders"` // datasets under it with the same lock
	Uses
}

// Uses is what stops while a root is locked: shared folders and apps.
type Uses struct {
	Shares []string `json:"shares"`
	NFS    int      `json:"nfs"`
	Apps   []string `json:"apps"`
}

func (w encWorld) roots() []EncRoot {
	out := []EncRoot{}
	for id, d := range w {
		if d.root() != id {
			continue
		}
		r := EncRoot{Name: id, Pool: strings.SplitN(id, "/", 2)[0], IsPool: !strings.Contains(id, "/"), Kind: d.kind(), Locked: d.Locked, Folders: []string{}}
		for other, o := range w {
			if other != id && o.root() == id {
				r.Folders = append(r.Folders, other)
			}
		}
		sort.Strings(r.Folders)
		out = append(out, r)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out
}

// usesOf lists the shares and apps that keep their files under root.
func usesOf(c *web.Ctx, root string) Uses {
	u := Uses{Shares: []string{}, Apps: []string{}}
	mount := "/mnt/" + root
	var smb []struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	if c.Call("sharing.smb.query", &smb) == nil {
		for _, s := range smb {
			if under(path.Clean(s.Path), mount) {
				u.Shares = append(u.Shares, s.Name)
			}
		}
	}
	var nfs []struct {
		Path string `json:"path"`
	}
	if c.Call("sharing.nfs.query", &nfs) == nil {
		for _, s := range nfs {
			if under(path.Clean(s.Path), mount) {
				u.NFS++
			}
		}
	}
	var dc struct {
		Dataset *string `json:"dataset"`
	}
	if c.Call("docker.config", &dc) == nil && dc.Dataset != nil && under(*dc.Dataset, root) {
		var apps []struct {
			Name string `json:"name"`
		}
		if c.Call("app.query", &apps, []any{}, map[string]any{"select": []any{"name"}}) == nil {
			for _, a := range apps {
				u.Apps = append(u.Apps, a.Name)
			}
		}
	}
	sort.Strings(u.Shares)
	sort.Strings(u.Apps)
	return u
}

func listEncryption(c *web.Ctx) (any, error) {
	w, err := loadEnc(c)
	if err != nil {
		return nil, err
	}
	roots := w.roots()
	locked := 0
	for i := range roots {
		roots[i].Uses = usesOf(c, roots[i].Name)
		if roots[i].Locked {
			locked++
		}
	}
	return map[string]any{"roots": roots, "locked": locked}, nil
}

// summaryRow is one row of pool.dataset.encryption_summary.
type summaryRow struct {
	Name             string  `json:"name"`
	KeyFormat        string  `json:"key_format"`
	KeyInDB          bool    `json:"key_present_in_database"`
	ValidKey         bool    `json:"valid_key"`
	Locked           bool    `json:"locked"`
	UnlockError      *string `json:"unlock_error"`
	UnlockSuccessful bool    `json:"unlock_successful"`
}

func runSummary(c *web.Ctx, id string, datasets []map[string]any) ([]summaryRow, error) {
	opts := map[string]any{"key_file": false, "force": false, "datasets": datasets}
	j, err := c.TN.RunJob(c.Context, "pool.dataset.encryption_summary", id, opts)
	if err != nil {
		return nil, web.Fail(http.StatusBadRequest, "TrueNAS could not check the lock: "+web.Friendly(err.Error()))
	}
	var rows []summaryRow
	if err := json.Unmarshal(j.Result, &rows); err != nil {
		return nil, web.Fail(http.StatusBadGateway, "TrueNAS gave an unexpected answer about the lock.")
	}
	return rows, nil
}

func datasetParam(c *web.Ctx) (string, error) {
	ds := strings.Trim(strings.TrimSpace(c.R.URL.Query().Get("dataset")), "/")
	if ds == "" {
		return "", web.Fail(http.StatusBadRequest, "Say which pool or folder.")
	}
	return ds, nil
}

// LockChild is an encryption root under the one being unlocked.
type LockChild struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Locked bool   `json:"locked"`
	// Ready: TrueNAS already holds its key, so it unlocks with the parent.
	Ready bool `json:"ready"`
}

func encryptionSummary(c *web.Ctx) (any, error) {
	ds, err := datasetParam(c)
	if err != nil {
		return nil, err
	}
	w, err := loadEnc(c)
	if err != nil {
		return nil, err
	}
	t, err := w.target(ds)
	if err != nil {
		return nil, err
	}
	rows, err := runSummary(c, t, []map[string]any{})
	if err != nil {
		return nil, err
	}
	out := map[string]any{"dataset": ds, "root": t, "is_pool": !strings.Contains(t, "/"), "kind": w[t].kind(), "locked": w[t].Locked}
	needs := "nothing"
	children := []LockChild{}
	for _, r := range rows {
		kind := "key"
		if strings.EqualFold(r.KeyFormat, "PASSPHRASE") {
			kind = "passphrase"
		}
		if r.Name == t {
			out["kind"], out["locked"] = kind, r.Locked
			switch {
			case !r.Locked:
				needs = "nothing"
			case kind == "passphrase":
				needs = "passphrase"
			case r.KeyInDB && r.ValidKey:
				needs = "nothing"
			default:
				needs = "key"
			}
			continue
		}
		children = append(children, LockChild{Name: r.Name, Kind: kind, Locked: r.Locked, Ready: r.KeyInDB && r.ValidKey})
	}
	out["needs"] = needs
	out["children"] = children
	folders := []string{}
	for id, d := range w {
		if id != t && d.root() == t {
			folders = append(folders, id)
		}
	}
	sort.Strings(folders)
	out["folders"] = folders
	out["uses"] = usesOf(c, t)
	return out, nil
}

// ---- unlock ----

type unlockIn struct {
	Dataset    string `json:"dataset"`
	Passphrase string `json:"passphrase"`
	Key        string `json:"key"`
	// KeyFile is the text of a key file saved from TrueNAS or OpenHex.
	KeyFile string `json:"key_file"`
	Force   bool   `json:"force"`
}

// parseKeyFile reads {"<dataset>": "<hex key>", ...}, or a bare hex key for root.
func parseKeyFile(text, root string) (map[string]string, error) {
	text = strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	if hexKeyRE.MatchString(text) {
		return map[string]string{root: strings.ToLower(text)}, nil
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(text), &m); err != nil || len(m) == 0 {
		return nil, web.Fail(http.StatusBadRequest, "That file is not a key file. Choose the .json file you downloaded when you made the pool.")
	}
	out := map[string]string{}
	for name, key := range m {
		if under(name, root) && hexKeyRE.MatchString(strings.TrimSpace(key)) {
			out[name] = strings.ToLower(strings.TrimSpace(key))
		}
	}
	if len(out) == 0 {
		names := make([]string, 0, len(m))
		for n := range m {
			names = append(names, n)
		}
		sort.Strings(names)
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("That key file is for %s, not for %s.", strings.Join(names, ", "), root))
	}
	return out, nil
}

func unlockEncrypted(c *web.Ctx) (any, error) {
	var in unlockIn
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	in.Dataset = strings.Trim(strings.TrimSpace(in.Dataset), "/")
	if in.Dataset == "" {
		return nil, web.Fail(http.StatusBadRequest, "Say which pool or folder to unlock.")
	}
	w, err := loadEnc(c)
	if err != nil {
		return nil, err
	}
	t, err := w.target(in.Dataset)
	if err != nil {
		return nil, err
	}
	if !w[t].Locked {
		return nil, web.Fail(http.StatusConflict, fmt.Sprintf("%s is already unlocked.", t))
	}
	given := 0
	for _, v := range []string{in.Passphrase, in.Key, in.KeyFile} {
		if strings.TrimSpace(v) != "" {
			given++
		}
	}
	if given > 1 {
		return nil, web.Fail(http.StatusBadRequest, "Give the passphrase or the key file, not both.")
	}
	var check, send []map[string]any
	switch {
	case in.Passphrase != "":
		check = []map[string]any{{"name": t, "passphrase": in.Passphrase, "force": in.Force}}
		send = []map[string]any{{"name": t, "passphrase": in.Passphrase, "force": in.Force, "recursive": true}}
	case strings.TrimSpace(in.Key) != "":
		k := strings.ToLower(strings.TrimSpace(in.Key))
		if !hexKeyRE.MatchString(k) {
			return nil, web.Fail(http.StatusBadRequest, "That is not a valid key. A key is 64 letters and numbers (0-9, a-f).")
		}
		check = []map[string]any{{"name": t, "key": k, "force": in.Force}}
		send = []map[string]any{{"name": t, "key": k, "force": in.Force, "recursive": true}}
	case strings.TrimSpace(in.KeyFile) != "":
		keys, err := parseKeyFile(in.KeyFile, t)
		if err != nil {
			return nil, err
		}
		names := make([]string, 0, len(keys))
		for n := range keys {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			check = append(check, map[string]any{"name": n, "key": keys[n], "force": in.Force})
			send = append(send, map[string]any{"name": n, "key": keys[n], "force": in.Force, "recursive": false})
		}
	default:
		check, send = []map[string]any{}, []map[string]any{}
	}

	rows, err := runSummary(c, t, check)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.Name != t {
			continue
		}
		if !r.ValidKey && r.Locked {
			switch {
			case in.Passphrase != "":
				return nil, web.Fail(http.StatusBadRequest, "That passphrase is not right. Check for typos and Caps Lock, then try again.")
			case given > 0:
				return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("That key does not unlock %s. Choose the key file saved for it.", t))
			case strings.EqualFold(r.KeyFormat, "PASSPHRASE"):
				return nil, web.Fail(http.StatusBadRequest, "Type the passphrase to unlock it.")
			default:
				return nil, web.Fail(http.StatusBadRequest, "Choose the key file you saved for it.")
			}
		}
		if r.UnlockError != nil && *r.UnlockError != "" && !in.Force {
			return nil, web.Fail(http.StatusConflict, fmt.Sprintf("%s can be unlocked, but something is already in its place on the NAS (%s). Unlock it again with \"Move it out of the way\" ticked.", t, web.Friendly(*r.UnlockError)))
		}
	}
	return c.StartJob("pool.dataset.unlock", t, map[string]any{
		"recursive": true, "force": in.Force, "key_file": false, "toggle_attachments": true, "datasets": send,
	})
}

// ---- lock ----

func lockEncrypted(c *web.Ctx) (any, error) {
	var in struct {
		Dataset string `json:"dataset"`
		Force   bool   `json:"force"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	in.Dataset = strings.Trim(strings.TrimSpace(in.Dataset), "/")
	w, err := loadEnc(c)
	if err != nil {
		return nil, err
	}
	d, ok := w[in.Dataset]
	if !ok {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("%s is not encrypted, so it cannot be locked.", in.Dataset))
	}
	root := d.root()
	if root == "" {
		root = in.Dataset
	}
	r := w[root]
	switch {
	case r.Locked:
		return nil, web.Fail(http.StatusConflict, fmt.Sprintf("%s is already locked.", root))
	case r.kind() != "passphrase":
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("%s uses a key file, and TrueNAS unlocks it by itself when it starts. Only pools and folders with a passphrase can be locked.", root))
	}
	return c.StartJob("pool.dataset.lock", root, map[string]any{"force_umount": in.Force})
}

// ---- keys ----

func exportKey(c *web.Ctx, id string) (string, error) {
	j, err := c.TN.RunJob(c.Context, "pool.dataset.export_key", id, false)
	if err != nil {
		return "", err
	}
	var key string
	if err := json.Unmarshal(j.Result, &key); err != nil || !hexKeyRE.MatchString(key) {
		return "", fmt.Errorf("TrueNAS gave no key for %s", id)
	}
	return strings.ToLower(key), nil
}

// downloadKey serves the keys TrueNAS holds for a dataset and the
// encryption roots under it, as one key file.
func downloadKey(c *web.Ctx) (any, error) {
	ds, err := datasetParam(c)
	if err != nil {
		return nil, err
	}
	w, err := loadEnc(c)
	if err != nil {
		return nil, err
	}
	if _, ok := w[ds]; !ok {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("%s is not encrypted, so it has no key.", ds))
	}
	keys := map[string]string{}
	for _, r := range w.roots() {
		if !under(r.Name, ds) && r.Name != w[ds].root() {
			continue
		}
		if r.Kind != "key" {
			continue
		}
		k, err := exportKey(c, r.Name)
		if err != nil {
			continue
		}
		keys[r.Name] = k
	}
	if len(keys) == 0 {
		return nil, web.Fail(http.StatusNotFound, fmt.Sprintf("%s is locked with a passphrase, so there is no key file to download.", ds))
	}
	body, _ := json.MarshalIndent(keys, "", "  ")
	name := strings.ReplaceAll(ds, "/", "-") + "-key-" + time.Now().Format("2006-01-02") + ".json"
	h := c.W.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	h.Set("Cache-Control", "no-store")
	c.W.WriteHeader(http.StatusOK)
	_, _ = c.W.Write(append(body, '\n'))
	return web.Written, nil
}

func changeKey(c *web.Ctx) (any, error) {
	var in struct {
		Dataset string `json:"dataset"`
		NewSecret
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	in.Dataset = strings.Trim(strings.TrimSpace(in.Dataset), "/")
	if msg := in.NewSecret.Check(); msg != "" {
		return nil, web.Fail(http.StatusBadRequest, msg)
	}
	w, err := loadEnc(c)
	if err != nil {
		return nil, err
	}
	d, ok := w[in.Dataset]
	switch {
	case !ok:
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("%s is not encrypted.", in.Dataset))
	case d.root() != in.Dataset:
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("%s uses the lock of %s. Change it there.", in.Dataset, d.root()))
	case d.Locked:
		return nil, web.Fail(http.StatusConflict, fmt.Sprintf("Unlock %s first.", in.Dataset))
	}
	if in.Key != "" {
		for cur := path.Dir(in.Dataset); cur != "." && cur != "/"; cur = path.Dir(cur) {
			if p, ok := w[cur]; ok && p.root() == cur && p.kind() == "passphrase" {
				return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("%s is inside %s, which uses a passphrase, so it needs a passphrase too.", in.Dataset, cur))
			}
		}
	}
	opts := map[string]any{"generate_key": false, "key_file": false}
	if in.Key != "" {
		opts["key"] = in.Key
	} else {
		opts["passphrase"] = in.Passphrase
	}
	return c.StartJob("pool.dataset.change_key", in.Dataset, opts)
}

// newKey makes a random 256-bit key for a new pool or a key change. The
// browser offers it as a file before anything is changed.
func newKey(c *web.Ctx) (any, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return map[string]any{"key": hex.EncodeToString(b)}, nil
}
