# How OpenHex is built

OpenHex is one Go binary. It serves a web interface and talks to TrueNAS's own
API (JSON-RPC 2.0 over WebSocket at `/api/current`, TrueNAS 25.04 and later)
on your local network. There is no OpenHex account and no cloud service.

```
browser ──HTTP/JSON──▶ openhex (Go) ──WebSocket JSON-RPC──▶ TrueNAS middleware
```

## Sign-in and sessions

People sign in with their **TrueNAS** username and password (two-step codes
work). Each browser session gets its own authenticated WebSocket to TrueNAS,
so TrueNAS's own permissions apply and OpenHex stores no passwords or keys.
Sessions live in memory and end after 12 hours idle, on sign-out, or when
OpenHex restarts.

Safety rails in `internal/web/server.go`:

- Session cookie is random, `HttpOnly`, `SameSite=Strict` (`Secure` with `--secure-cookies`).
- Every non-GET API call must carry the header `X-OpenHex: 1` (blocks cross-site form posts).
- Strict Content-Security-Policy: no inline scripts or styles, no third-party hosts.
- Login attempts are rate limited per IP.
- TrueNAS's self-signed certificate is trusted by pinning its SHA-256 fingerprint (`--fingerprint`).

## Layout

| Path | What it is |
|---|---|
| `cmd/openhex` | The binary: flags, `--demo`, `--show-fingerprint` |
| `internal/truenas` | The JSON-RPC client: `Call`, jobs (`StartJob`, `WaitJob`, `RunJob`), login |
| `internal/web` | HTTP server, sessions, route registry, embedded static files |
| `internal/web/static` | The interface: plain ES modules, no build step, no framework |
| `internal/features/<name>` | API routes for one area (storage, shares, people, apps, backup, system) |
| `internal/fake` | A stand-in TrueNAS (in memory) used by `--demo` and every test |
| `internal/testkit` | Starts fake TrueNAS + OpenHex in a test, already signed in |
| `web-tests` | jsdom smoke test that renders every page against `--demo` |

## Adding an API route

In a feature package, register routes in `init()`:

```go
func init() {
	web.Handle("GET /api/storage/pools", listPools)
	web.Handle("POST /api/storage/pools", createPool)
}

func createPool(c *web.Ctx) (any, error) {
	var in struct{ Name string `json:"name"` }
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	// Long TrueNAS tasks are jobs: start them and hand the id to the browser.
	return c.StartJob("pool.create", map[string]any{"name": in.Name /* ... */})
}
```

- Return `web.Fail(status, "plain-language message")` for errors people should read.
- TrueNAS errors are passed through `web.Friendly` automatically.
- A handler that returns `web.Job{ID}` (what `c.StartJob` returns) lets the
  browser show progress with `followJob(reply)` from `ui.js`.
- Speak plain language in every message. Say "shared folder", not "dataset";
  "disk group", not "vdev", unless a detail view needs the real term.

## Adding to the stand-in TrueNAS

Each feature adds methods in its own file in `internal/fake`, from `init()`:

```go
func init() {
	fake.Register("sharing.smb.query", func(s *fake.Server, _ *fake.Session, p []json.RawMessage) (any, error) { ... })
	fake.Seed(func(s *fake.Server) { /* demo data */ })
}
```

Methods run with `s.Mu` held. Use `fake.Query` for TrueNAS-style filters,
`s.StartJob` for job methods, and `s.Ext["feature:key"]` for feature state.
Keep the reply shapes the same as real TrueNAS (check the API models in
TrueNAS's `middleware` repo, `src/middlewared/middlewared/api/v25_10_*` and `v27_0_0`).

## Adding to the interface

Pages live in `internal/web/static/js/pages/<name>.js` and export
`{ path, title, icon, nav, render(el, ctx) }`. Build DOM with `h()` from
`ui.js` (it never parses strings as HTML). Use `api/get/post/put/del`,
`followJob`, `modal`, `confirmDialog`, `toast`, `field`, `formData`,
`bytes`, `pill`, `meter`, `empty`, `errorBox`, `link`, `go`.
Page-specific CSS goes in `css/<name>.css`. Destructive actions always use
`confirmDialog` and, when data is lost, `typeToConfirm`.

## Tests

```
go test ./...
go run ./cmd/openhex --demo --listen 127.0.0.1:8099 &
cd web-tests && npm install && node smoke.mjs http://127.0.0.1:8099
```
