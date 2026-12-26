// Package truenas is a small JSON-RPC 2.0 over WebSocket client for the
// TrueNAS middleware API (TrueNAS 25.04 and later).
//
// When given the address /api/current, the client first tries the API
// version OpenHex was built against (PinnedAPIVersion, /api/v25.10.5), so a
// TrueNAS upgrade that renames or reshapes methods in its newest API does not
// change what OpenHex talks to. Boxes that do not offer that version (25.04, early 25.10)
// get /api/current, with a log line.
//
// It talks to the TrueNAS box directly on your network. Nothing goes through
// any cloud service.
package truenas

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// Options controls how OpenHex connects to TrueNAS.
type Options struct {
	// URL of the TrueNAS API, for example wss://192.168.1.10/api/current.
	URL string
	// Fingerprint pins the TrueNAS certificate by its SHA-256 fingerprint
	// (hex, colons optional). This is the safe way to accept the self-signed
	// certificate TrueNAS ships with.
	Fingerprint string
	// InsecureSkipVerify accepts any certificate. Only for testing.
	InsecureSkipVerify bool
	// Timeout for a single call. Defaults to 30 seconds.
	Timeout time.Duration
}

// Error is an error returned by the TrueNAS middleware.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Error   int    `json:"error"`
		Errname string `json:"errname"`
		Reason  string `json:"reason"`
		Extra   any    `json:"extra"`
	} `json:"data"`
}

func (e *Error) Error() string {
	if e.Data.Reason != "" {
		return strings.TrimSpace(e.Data.Reason)
	}
	return e.Message
}

// ErrClosed is returned when the connection to TrueNAS has gone away.
var ErrClosed = errors.New("connection to TrueNAS closed")

type response struct {
	ID     *int64          `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *Error          `json:"error"`
	Method string          `json:"method"`
}

// Client is one authenticated (or not yet authenticated) connection.
type Client struct {
	conn    *websocket.Conn
	timeout time.Duration

	nextID  atomic.Int64
	mu      sync.Mutex
	pending map[int64]chan response
	closed  chan struct{}
	err     error
	writeMu sync.Mutex

	// httpBase and http reach the same TrueNAS over HTTP(S) with the same
	// TLS settings, for file downloads (core.download URLs).
	httpBase string
	http     *http.Client
}

// Dial opens a connection to TrueNAS. Call Login before anything else.
func Dial(ctx context.Context, o Options) (*Client, error) {
	if o.URL == "" {
		return nil, errors.New("no TrueNAS address set")
	}
	tlsConf, err := tlsConfig(o)
	if err != nil {
		return nil, err
	}
	hc := &http.Client{Transport: &http.Transport{TLSClientConfig: tlsConf, Proxy: http.ProxyFromEnvironment}}
	conn, err := dialPinned(ctx, o.URL, hc)
	if err != nil {
		return nil, fmt.Errorf("could not reach TrueNAS at %s: %w", o.URL, err)
	}
	conn.SetReadLimit(64 << 20)
	t := o.Timeout
	if t == 0 {
		t = 30 * time.Second
	}
	c := &Client{conn: conn, timeout: t, pending: map[int64]chan response{}, closed: make(chan struct{}), http: hc}
	if u, err := url.Parse(o.URL); err == nil {
		scheme := "https"
		if u.Scheme == "ws" {
			scheme = "http"
		}
		c.httpBase = scheme + "://" + u.Host
	}
	go c.readLoop()
	return c, nil
}

// PinnedAPIVersion is the TrueNAS API version OpenHex was written against.
// TrueNAS keeps serving older API versions at /api/<version> after an
// upgrade, translating calls to and from their frozen shapes. Not v25.10.0:
// TrueNAS 25.10.9 cannot translate interface.query back to it ("Failed to
// JSON serialize server message"), which broke the network settings.
const PinnedAPIVersion = "v25.10.5"

// pinnedPaths remembers, per /api/current address, which path worked last
// time, so a box without the pinned version is not asked again at every
// sign-in.
var pinnedPaths sync.Map // address -> URL to dial

// dialPinned opens the WebSocket, trying the pinned API version first when
// the address ends in /api/current.
func dialPinned(ctx context.Context, raw string, hc *http.Client) (*websocket.Conn, error) {
	opts := &websocket.DialOptions{HTTPClient: hc}
	u, err := url.Parse(raw)
	if err != nil || u.Path != "/api/current" {
		conn, _, err := websocket.Dial(ctx, raw, opts)
		return conn, err
	}
	target := raw
	if v, ok := pinnedPaths.Load(raw); ok {
		target = v.(string)
	} else {
		pinned := *u
		pinned.Path = "/api/" + PinnedAPIVersion
		target = pinned.String()
	}
	conn, resp, err := websocket.Dial(ctx, target, opts)
	if err == nil {
		pinnedPaths.Store(raw, target)
		return conn, nil
	}
	if target == raw || resp == nil || resp.StatusCode != http.StatusNotFound {
		return nil, err
	}
	// This TrueNAS has no such API version (older than 25.10.5).
	conn, _, err = websocket.Dial(ctx, raw, opts)
	if err == nil {
		log.Printf("TrueNAS at %s has no API %s; using /api/current, which may change shape after a TrueNAS upgrade", u.Host, PinnedAPIVersion)
		pinnedPaths.Store(raw, raw)
	}
	return conn, err
}

func tlsConfig(o Options) (*tls.Config, error) {
	conf := &tls.Config{MinVersion: tls.VersionTLS12}
	fp := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(o.Fingerprint), ":", ""))
	switch {
	case fp != "":
		want, err := hex.DecodeString(fp)
		if err != nil || len(want) != sha256.Size {
			return nil, errors.New("certificate fingerprint must be a SHA-256 hex string")
		}
		// We check the pinned certificate ourselves instead of the CA chain.
		conf.InsecureSkipVerify = true
		conf.VerifyPeerCertificate = func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 {
				return errors.New("TrueNAS sent no certificate")
			}
			got := sha256.Sum256(raw[0])
			if !equalBytes(got[:], want) {
				return fmt.Errorf("TrueNAS certificate fingerprint %x does not match the pinned one", got)
			}
			return nil
		}
	case o.InsecureSkipVerify:
		conf.InsecureSkipVerify = true
	}
	return conf, nil
}

func equalBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var v byte
	for i := range a {
		v |= a[i] ^ b[i]
	}
	return v == 0
}

func (c *Client) readLoop() {
	ctx := context.Background()
	for {
		_, data, err := c.conn.Read(ctx)
		if err != nil {
			c.shutdown(err)
			return
		}
		var r response
		if json.Unmarshal(data, &r) != nil || r.ID == nil {
			c.handleNotification(data) // events from subscriptions (events.go)
			continue
		}
		c.mu.Lock()
		ch, ok := c.pending[*r.ID]
		delete(c.pending, *r.ID)
		c.mu.Unlock()
		if ok {
			ch <- r
		}
	}
}

func (c *Client) shutdown(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-c.closed:
		return
	default:
	}
	c.err = err
	close(c.closed)
}

// Closed reports whether the connection has ended.
func (c *Client) Closed() bool {
	select {
	case <-c.closed:
		return true
	default:
		return false
	}
}

// Close ends the connection.
func (c *Client) Close() error {
	c.shutdown(ErrClosed)
	return c.conn.Close(websocket.StatusNormalClosure, "bye")
}

// Call runs one middleware method and decodes its result into out (which may be nil).
func (c *Client) Call(ctx context.Context, method string, out any, params ...any) error {
	raw, err := c.CallRaw(ctx, method, params...)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("unexpected reply from %s: %w", method, err)
	}
	return nil
}

// CallRaw runs one middleware method and returns the raw JSON result.
func (c *Client) CallRaw(ctx context.Context, method string, params ...any) (json.RawMessage, error) {
	if params == nil {
		params = []any{}
	}
	id := c.nextID.Add(1)
	msg, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err != nil {
		return nil, err
	}
	ch := make(chan response, 1)
	c.mu.Lock()
	if c.Closed() {
		c.mu.Unlock()
		return nil, ErrClosed
	}
	c.pending[id] = ch
	c.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	c.writeMu.Lock()
	err = c.conn.Write(ctx, websocket.MessageText, msg)
	c.writeMu.Unlock()
	if err != nil {
		c.forget(id)
		return nil, err
	}
	select {
	case r := <-ch:
		if r.Error != nil {
			return nil, r.Error
		}
		return r.Result, nil
	case <-c.closed:
		return nil, ErrClosed
	case <-ctx.Done():
		c.forget(id)
		return nil, fmt.Errorf("TrueNAS did not answer %s in time", method)
	}
}

func (c *Client) forget(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

// Job is a long-running TrueNAS task.
type Job struct {
	ID       int64           `json:"id"`
	Method   string          `json:"method"`
	State    string          `json:"state"`
	Error    string          `json:"error"`
	Result   json.RawMessage `json:"result"`
	Progress struct {
		Percent     float64 `json:"percent"`
		Description string  `json:"description"`
	} `json:"progress"`
}

// Done reports whether the job has finished either way.
func (j Job) Done() bool {
	return j.State == "SUCCESS" || j.State == "FAILED" || j.State == "ABORTED"
}

// StartJob runs a method that TrueNAS treats as a job and returns the job id.
func (c *Client) StartJob(ctx context.Context, method string, params ...any) (int64, error) {
	var id int64
	if err := c.Call(ctx, method, &id, params...); err != nil {
		return 0, err
	}
	return id, nil
}

// GetJob reads the current state of a job.
func (c *Client) GetJob(ctx context.Context, id int64) (Job, error) {
	var jobs []Job
	if err := c.Call(ctx, "core.get_jobs", &jobs, [][]any{{"id", "=", id}}); err != nil {
		return Job{}, err
	}
	if len(jobs) == 0 {
		return Job{}, fmt.Errorf("TrueNAS has no job %d", id)
	}
	return jobs[0], nil
}

// WaitJob polls a job until it finishes or ctx ends.
func (c *Client) WaitJob(ctx context.Context, id int64) (Job, error) {
	tick := 250 * time.Millisecond
	for {
		j, err := c.GetJob(ctx, id)
		if err != nil {
			return j, err
		}
		if j.Done() {
			if j.State != "SUCCESS" {
				msg := strings.TrimSpace(j.Error)
				if msg == "" {
					msg = "the task " + j.State
				}
				return j, errors.New(msg)
			}
			return j, nil
		}
		select {
		case <-ctx.Done():
			return j, ctx.Err()
		case <-time.After(tick):
		}
		if tick < 2*time.Second {
			tick *= 2
		}
	}
}

// RunJob starts a job and waits for it.
func (c *Client) RunJob(ctx context.Context, method string, params ...any) (Job, error) {
	id, err := c.StartJob(ctx, method, params...)
	if err != nil {
		return Job{}, err
	}
	return c.WaitJob(ctx, id)
}

// LoginResult is the outcome of a login attempt.
type LoginResult string

const (
	LoginOK          LoginResult = "SUCCESS"
	LoginOTPRequired LoginResult = "OTP_REQUIRED"
)

// Login signs in with a TrueNAS username and password. If the account uses
// two-factor sign-in, it returns LoginOTPRequired; call LoginOTP next.
func (c *Client) Login(ctx context.Context, username, password string) (LoginResult, error) {
	var r struct {
		ResponseType string `json:"response_type"`
	}
	err := c.Call(ctx, "auth.login_ex", &r, map[string]any{
		"mechanism": "PASSWORD_PLAIN", "username": username, "password": password,
	})
	if err != nil {
		return "", err
	}
	return loginOutcome(r.ResponseType)
}

// LoginOTP finishes a two-factor sign-in.
func (c *Client) LoginOTP(ctx context.Context, code string) error {
	var r struct {
		ResponseType string `json:"response_type"`
	}
	if err := c.Call(ctx, "auth.login_ex_continue", &r, map[string]any{"mechanism": "OTP_TOKEN", "otp_token": code}); err != nil {
		return err
	}
	res, err := loginOutcome(r.ResponseType)
	if err == nil && res != LoginOK {
		err = errors.New("that code did not work")
	}
	return err
}

// LoginAPIKey signs in with a TrueNAS API key.
func (c *Client) LoginAPIKey(ctx context.Context, username, key string) error {
	var r struct {
		ResponseType string `json:"response_type"`
	}
	if err := c.Call(ctx, "auth.login_ex", &r, map[string]any{
		"mechanism": "API_KEY_PLAIN", "username": username, "api_key": key,
	}); err != nil {
		return err
	}
	res, err := loginOutcome(r.ResponseType)
	if err == nil && res != LoginOK {
		err = errors.New("API key login needs no second step")
	}
	return err
}

func loginOutcome(t string) (LoginResult, error) {
	switch t {
	case "SUCCESS":
		return LoginOK, nil
	case "OTP_REQUIRED":
		return LoginOTPRequired, nil
	case "EXPIRED":
		return "", errors.New("this account's password has expired; change it in TrueNAS first")
	case "DENIED":
		return "", errors.New("this account is not allowed to use the TrueNAS API")
	case "REDIRECT":
		return "", errors.New("sign in on the active storage controller instead")
	default:
		return "", errors.New("wrong username or password")
	}
}

// Fetch GETs a download path that TrueNAS handed out through core.download
// (always /_download/...), using the same address and TLS pinning as the
// API connection. The caller closes the body. Other paths are refused so the
// client can't be used to reach arbitrary URLs.
func (c *Client) Fetch(ctx context.Context, path string) (*http.Response, error) {
	if !strings.HasPrefix(path, "/_download/") || strings.Contains(path, "..") || c.httpBase == "" {
		return nil, errors.New("not a TrueNAS download path")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.httpBase+path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// The URL carries a one-time auth_token; keep it out of the error,
		// which may be logged or shown.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("could not download from TrueNAS: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("TrueNAS refused the download (%s)", resp.Status)
	}
	return resp, nil
}

// Download is Fetch returning only the body.
func (c *Client) Download(ctx context.Context, path string) (io.ReadCloser, error) {
	resp, err := c.Fetch(ctx, path)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}
