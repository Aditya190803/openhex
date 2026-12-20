package shares

// Encrypted shared folders: a new folder can share its pool's lock (it
// inherits the pool's encryption) or get a passphrase of its own (its own
// encryption root). Locking and unlocking live in the storage feature
// (/api/storage/encryption/...), which the folder pages call.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/Aditya190803/openhex/internal/features/storage"
	"github.com/Aditya190803/openhex/internal/web"
)

func init() {
	web.Handle("POST /api/shares/encrypted", createEncryptedShare)
}

type encryptedReq struct {
	createReq
	// Lock is "pool" (use the pool's own lock) or "own" (a passphrase of its own).
	Lock       string `json:"lock"`
	Passphrase string `json:"passphrase"`
	Saved      bool   `json:"saved"`
}

type rootState struct {
	ID        string `json:"id"`
	Encrypted bool   `json:"encrypted"`
	Locked    bool   `json:"locked"`
}

// withBody runs another handler of this package on a new JSON body.
func withBody(c *web.Ctx, body any, h web.HandlerFunc) (any, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	r := c.R.Clone(c.Context)
	r.Body = io.NopCloser(bytes.NewReader(b))
	r.ContentLength = int64(len(b))
	c2 := *c
	c2.R = r
	return h(&c2)
}

func createEncryptedShare(c *web.Ctx) (any, error) {
	var in encryptedReq
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	if msg := ValidateShareName(in.Name); msg != "" {
		return nil, web.Fail(http.StatusBadRequest, msg)
	}
	if in.Existing {
		return nil, web.Fail(http.StatusBadRequest, "Only a new folder can be encrypted.")
	}
	var pools []tnPool
	if err := c.Call("pool.query", &pools); err != nil {
		return nil, err
	}
	if in.Pool == "" && len(pools) == 1 {
		in.Pool = pools[0].Name
	}
	var roots []rootState
	if err := c.Call("pool.dataset.query", &roots, [][]any{{"id", "=", in.Pool}},
		map[string]any{"extra": map[string]any{"flat": true, "retrieve_children": false}}); err != nil {
		return nil, err
	}
	if len(roots) == 0 {
		return nil, fail(http.StatusBadRequest, "There is no pool called %q.", in.Pool)
	}
	root := roots[0]
	if root.Locked {
		return nil, fail(http.StatusConflict, "Pool %s is locked. Unlock it first, then make the folder.", in.Pool)
	}

	switch in.Lock {
	case "pool":
		if !root.Encrypted {
			return nil, fail(http.StatusBadRequest, "Pool %s is not encrypted. Give the folder a passphrase of its own instead.", in.Pool)
		}
		// A new folder on an encrypted pool is encrypted with the pool's own lock.
		return withBody(c, in.createReq, createShare)
	case "own":
	default:
		return nil, web.Fail(http.StatusBadRequest, "Choose how to lock the folder.")
	}

	secret := storage.NewSecret{Passphrase: in.Passphrase, Saved: in.Saved}
	if msg := secret.Check(); msg != "" {
		return nil, web.Fail(http.StatusBadRequest, msg)
	}
	if err := validateLimit(in.Limit); err != nil {
		return nil, err
	}
	all, err := smbShares(c)
	if err != nil {
		return nil, err
	}
	for _, s := range all {
		if strings.EqualFold(s.Name, in.Name) {
			return nil, fail(http.StatusConflict, "There is already a shared folder called %s.", s.Name)
		}
	}
	dsName := in.Pool + "/" + in.Name
	dss, err := datasets(c)
	if err != nil {
		return nil, err
	}
	for _, d := range dss {
		if d.ID == dsName {
			return nil, fail(http.StatusConflict, "Pool %s already has a folder called %s. Pick another name.", in.Pool, in.Name)
		}
	}
	args := map[string]any{"name": dsName, "type": "FILESYSTEM", "share_type": "SMB",
		"encryption": true, "inherit_encryption": false, "encryption_options": secret.Options()}
	if in.Limit > 0 {
		args["quota"] = in.Limit
	}
	if err := c.Call("pool.dataset.create", nil, args); err != nil {
		return nil, fail(http.StatusBadRequest, "The folder was not created: %s.", strings.TrimSuffix(reason(err), "."))
	}
	share := in.createReq
	share.Existing, share.Limit = true, 0
	out, err := withBody(c, share, createShare)
	if err != nil {
		msg := reason(err)
		if derr := c.Call("pool.dataset.delete", nil, dsName, map[string]any{"recursive": false}); derr != nil {
			msg += " The encrypted folder " + dsName + " was left on the pool; share it again or delete it in TrueNAS."
		}
		var he *web.HTTPError
		if errors.As(err, &he) {
			return nil, web.Fail(he.Status, msg)
		}
		return nil, web.Fail(http.StatusBadRequest, msg)
	}
	return out, nil
}
