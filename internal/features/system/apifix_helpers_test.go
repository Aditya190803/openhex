package system

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
)

func newRawPost(url string, body []byte) (*http.Request, error) {
	r, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	r.Header.Set("X-OpenHex", "1")
	r.Header.Set("Content-Type", "application/octet-stream")
	return r, nil
}

func decodeJSON(r io.Reader, out any) error { return json.NewDecoder(r).Decode(out) }
