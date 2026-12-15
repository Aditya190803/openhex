# Contributing to OpenHex

Thanks for helping. OpenHex aims to be the friendliest way to run a TrueNAS
box, fully local and open source. Read [ARCHITECTURE.md](ARCHITECTURE.md)
first: it is short and explains how the pieces fit.

## Ground rules

- **No new dependencies.** The Go side uses the standard library plus
  `github.com/coder/websocket`. The interface is plain ES modules with no
  framework and no build step. Ask in an issue before adding anything.
- **Fully local.** OpenHex must never contact a service outside the person's
  network: no analytics, fonts, CDNs or update checks to third parties.
- **Plain language.** Every message a person reads says what happened and what
  to do, in everyday words: "shared folder", not "dataset"; "disk group", not
  "vdev". Use the real TrueNAS term only in a detail view that needs it.
- **Safe by default.** Destructive actions use `confirmDialog`, and when data
  is lost, `typeToConfirm`. Re-check on the server what the browser assumed
  (for example, that a disk is really unused before wiping it).
- **Match real TrueNAS.** OpenHex targets the TrueNAS 25.10 and 27 API
  (`/api/current`, JSON-RPC 2.0 over WebSocket). When a method differs between
  versions, handle both.
- Format Go with `gofmt`; keep `go vet` clean.

## Layout

| Path | What lives there |
|---|---|
| `cmd/openhex` | The binary: flags, `--demo`, `--show-fingerprint` |
| `internal/truenas` | JSON-RPC client: `Call`, jobs, sign-in |
| `internal/web` | HTTP server, sessions, route registry, embedded interface |
| `internal/web/static` | The interface (`js/pages/<name>.js`, `css/<name>.css`) |
| `internal/features/<name>` | API routes for one area |
| `internal/fake` | Stand-in TrueNAS used by `--demo` and every test |
| `internal/testkit` | Starts the stand-in TrueNAS and OpenHex in a test, signed in |
| `web-tests` | jsdom tests that render the interface against `--demo` |

## Adding an API route

Register routes from `init()` in your feature package with `web.Handle`.
Handlers get a `*web.Ctx` and return a JSON-encodable value or an error:

```go
func init() {
	web.Handle("GET /api/shares", listShares)
}

func listShares(c *web.Ctx) (any, error) {
	var out []map[string]any
	if err := c.Call("sharing.smb.query", &out); err != nil {
		return nil, err
	}
	return out, nil
}
```

- `c.Decode(&in)` reads the JSON body (unknown fields are rejected).
- `c.Path("name")` reads `{name}` from the route pattern.
- Return `web.Fail(status, "plain-language message")` for errors people read.
  TrueNAS errors pass through `web.Friendly` automatically.
- For long TrueNAS tasks, `return c.StartJob("pool.create", params)`. The
  browser follows the job with `followJob(reply)`.
- Every non-GET request must carry `X-OpenHex: 1`; `api()` in `ui.js` adds it.

Make sure the feature package is imported in `cmd/openhex/main.go` (they all
are already).

## Adding a method to the stand-in TrueNAS

Each feature has its own file in `internal/fake` (package `fake`). Register
methods and demo data from `init()`:

```go
func init() {
	Register("sharing.smb.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		return Query(s.smbShares(), filters, opts)
	})
	Seed(func(s *Server) { /* demo data */ })
}
```

- Methods run with `s.Mu` held; don't lock it yourself.
- `Query` applies TrueNAS-style filters and options.
- Job methods call `s.StartJob(method, fn)` and return its id; `fn` runs
  without the lock, so it must take `s.Mu` itself if it touches state.
- Keep feature state in `s.Ext["feature:key"]`.
- Return `Errorf(...)` for a TrueNAS-style validation error.
- Keep reply shapes the same as real TrueNAS. Check the API models in the
  TrueNAS `middleware` repository
  (`src/middlewared/middlewared/api/v25_10_*` and `v27_0_0`).

A method that is registered twice panics at start-up, so pick names that
belong to your feature.

## Adding a page

Pages live in `internal/web/static/js/pages/<name>.js` and are listed in
`js/pages/index.js` (sidebar order). Each exports:

```js
import { h, mount, get, loading, errorBox } from '../ui.js';

export default {
  path: '/shares',
  title: 'Shared folders',
  icon: '▤',
  nav: true,
  async render(el, ctx) {
    mount(el, loading());
    try {
      const shares = await get('/api/shares');
      mount(el, h('h1', 'Shared folders'), shares.map((s) => h('div.card', s.name)));
    } catch (err) {
      mount(el, errorBox(err, () => this.render(el, ctx)));
    }
  },
};
```

- Build DOM only with `h()` from `ui.js`; it never parses strings as HTML.
- No inline scripts, inline styles or `on…=` attributes: the
  Content-Security-Policy blocks them. Pass event handlers to `h()` instead.
- `ctx.parts` holds the rest of the path, e.g. `/storage/disks/sda` gives
  `['disks', 'sda']`.
- Page-specific CSS goes in `css/<name>.css`, imported from `css/app.css`.
- Helpers in `ui.js`: `api/get/post/put/del`, `followJob`, `modal`,
  `confirmDialog`, `toast`, `field`, `formData`, `bytes`, `pill`, `meter`,
  `empty`, `errorBox`, `link`, `go`.

## Tests

Go tests use `testkit`, which starts the stand-in TrueNAS and OpenHex and
signs in as `truenas_admin`:

```go
import (
	"testing"

	_ "github.com/Aditya190803/openhex/internal/features/shares"
	"github.com/Aditya190803/openhex/internal/testkit"
)

func TestShares(t *testing.T) {
	app := testkit.Start(t)
	var shares []map[string]any
	app.Get("/api/shares", &shares)
	// app.Post(path, body, &out); app.WaitJob(out) for job replies
}
```

Run everything before you open a pull request:

```sh
make test    # gofmt check, go vet, go test -race ./...
make smoke   # needs Node.js 22: renders every page in jsdom against --demo
```

`make smoke` runs `web-tests/smoke.mjs`, then each other `web-tests/*.mjs`
flow test against its own fresh demo server, because flow tests change the
demo's state. By hand:

```sh
go run ./cmd/openhex --demo --listen 127.0.0.1:8099 &
cd web-tests && npm install && node smoke.mjs http://127.0.0.1:8099
```

A new flow test should take the server address as its first argument, like
`storage.mjs`, so CI picks it up.

## Pull requests

- Keep each pull request to one area or one fix.
- Describe what a person can now do, and how you tested it (demo, real
  TrueNAS version, or both).
- CI runs gofmt, `go vet`, `go test -race`, a build and the jsdom tests.

Security problems: please follow [SECURITY.md](SECURITY.md) instead of
opening a public issue.
