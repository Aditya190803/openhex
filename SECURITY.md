# Security

OpenHex controls a storage server, so we take security problems seriously.

## Reporting a problem

Please **do not open a public issue** for a security problem. Instead, report
it privately through GitHub: on the repository, open the **Security** tab and
choose **Report a vulnerability**. If that is not available, contact the
maintainer privately through GitHub and ask for a private channel.

Please include what you found, how to reproduce it (the `--demo` mode is
usually enough), and which OpenHex and TrueNAS versions you used. We aim to
answer within a week and will credit you in the fix unless you'd rather not.

OpenHex is an early version, so only the latest release is supported.

## Security model

OpenHex is a web interface for TrueNAS that runs on your own network. It has
no accounts of its own and no cloud service.

### What OpenHex contacts

- Your TrueNAS box (or boxes), over its API.
- **TrueNAS's app-icon server** (`https://media.sys.truenas.net`), the same
  host TrueNAS's own web interface loads app icons from: when a catalogue app
  has no logo bundled with OpenHex, its icon is fetched once from there and
  cached on the machine OpenHex runs on. Nothing about you or your box is
  sent beyond the request for that picture. This is the only outside service
  OpenHex itself contacts.
- TrueNAS itself still contacts its update and app-catalogue servers as it
  always does; OpenHex only asks TrueNAS to do so when you check for updates
  or browse apps.

### HTTPS

- OpenHex serves **HTTPS by default** (TLS 1.2 or later). Plain `http://`
  requests to the same port are redirected to `https://`; an optional extra
  plain-HTTP port (`--redirect-listen`, for example `:80`) only redirects too.
- **Certificate.** The one-command install on TrueNAS uses TrueNAS's own web
  certificate, so a certificate you set up in TrueNAS (for example from
  Let's Encrypt) is used for OpenHex too. Otherwise OpenHex makes its own
  self-signed certificate on first start (ECDSA P-256, valid 825 days, for the
  machine's host name, `<host name>.local`, `localhost` and its addresses)
  and keeps it in its state folder, so it stays the same across restarts. Use
  `--cert` and `--key` for a certificate of your own.
- A self-signed certificate makes the browser warn the first time. Before
  you continue, compare the certificate's **SHA-256 fingerprint** with the one
  OpenHex prints in its log at every start (and shows in Settings > About once
  you are signed in). The host install also prints it when it finishes.
- `--http` turns HTTPS off. Use it **only behind a reverse proxy that serves
  HTTPS**; OpenHex logs a warning. Then also set `--trusted-proxies` (the
  proxy's address) so OpenHex sees the browser's real address and marks the
  cookie Secure when the proxy says the request was HTTPS, or set
  `--secure-cookies`.
- OpenHex sends no `Strict-Transport-Security` header: HSTS applies to every
  port of a host, so it would force the plain-HTTP apps on your NAS onto
  HTTPS too, and with a self-signed certificate it would remove the
  browser's option to continue.

### Sign-in and sessions

- People sign in with their **TrueNAS** username and password; TrueNAS's
  two-step codes are supported. OpenHex forwards the password to TrueNAS
  once, to sign in, and **stores no passwords or API keys**.
- **One TrueNAS session per browser sign-in.** Each signed-in browser gets its
  own authenticated WebSocket connection to TrueNAS, so TrueNAS's own
  permissions decide what that person can do. OpenHex has no all-powerful
  service account.
- Sessions are held in memory only. They end after 12 hours without
  activity, **7 days after sign-in** however active, on sign-out, when the
  TrueNAS connection drops, or when OpenHex restarts. A two-step sign-in that
  is not finished within 5 minutes is dropped, and one account can have at
  most 3 unfinished ones at a time. Signing in again in the same browser ends
  its earlier session, and finishing the two-step code gives the browser a
  new session token.
- When a password is changed through OpenHex, that account's other sessions
  end (`web.EndSessionsFor` / `Ctx.EndOtherSessions` for feature code).

### Browser protections

- The session cookie holds 32 random bytes and is `HttpOnly` and
  `SameSite=Strict`. Over HTTPS it is `Secure` and named
  `__Host-openhex_session`: the `__Host-` prefix makes browsers refuse it
  unless it is Secure, for the whole site and set by OpenHex itself, so no
  other site or subdomain can plant or overwrite it.
- Every API request that changes something (anything but GET and HEAD), the
  sign-in requests and sign-out must carry the header `X-OpenHex: 1`.
  Browsers cannot add that header to cross-site form posts, so this blocks
  cross-site request forgery.
- A strict **Content-Security-Policy**: scripts, styles and connections only
  from OpenHex itself, no inline scripts or styles, no framing
  (`frame-ancestors 'none'`), `base-uri 'none'`. Also `X-Frame-Options: DENY`,
  `X-Content-Type-Options: nosniff` and `Referrer-Policy: no-referrer`.
- The interface builds pages with DOM calls and never parses text as HTML.
- Folders of the interface's own files are not listed.
- **Guessing is slowed down.** Sign-in and two-step attempts are counted per
  address and per account. After 5 failures from one address (10 for one
  account, from anywhere) within 15 minutes, each further try waits 15
  seconds, then 30, 60 and so on, up to 15 minutes. Tries are reserved before
  TrueNAS is asked, so parallel requests cannot slip past the count, and a
  correct password does not reset the count while its two-step code is still
  missing. Other checks of a secret (such as the current password before a
  change) use the same limiter (`web.RateLimit`). Because accounts are
  counted too, someone who keeps guessing an account's password can make its
  owner wait before signing in; the wait never exceeds 15 minutes.
- One-time download tokens are kept out of logs and error messages.

### Apps on the same NAS share its address

Browsers keep cookies per host name, not per port. Every app you open at
`http://<nas>:<port>` is the same site to the browser as OpenHex at
`https://<nas>:8080`. What this means:

- Because OpenHex's cookie is `Secure`, the browser never sends it to an
  app's plain-HTTP port, so a malicious or compromised app cannot read it
  from its own requests.
- An app served over **HTTPS on the same host name** (any port) does receive
  the cookie. Only run apps you trust, or open OpenHex under a host name no
  app uses (for example its own DNS name, or the NAS's IP address while apps
  use the name, or the other way round).
- `SameSite=Strict` does not separate ports either, so the `X-OpenHex`
  header check is what stops such an app's pages from making changes through
  your session; a page from the same site that can run scripts in your
  browser can still read OpenHex's public pages. The Content-Security-Policy
  keeps OpenHex from being framed by it.
- With `--http` behind a reverse proxy, put OpenHex on its own host name.

### TrueNAS's "Allowed IP addresses"

TrueNAS can limit which addresses may use its web interface and API (System
> General > Allowed IP addresses, `ui_allowlist`). TrueNAS checks the
address of the connection to its API. When OpenHex runs on the NAS itself it
connects from `127.0.0.1`, so that check would no longer see your browser.
OpenHex therefore applies the list itself:

- The host install reads the list when OpenHex starts, and OpenHex reads it
  again with each sign-in (people whose TrueNAS role may not read system
  settings keep the last list read). A browser whose address is not on the
  list cannot sign in, and a signed-in browser is refused on every request.
  An empty list allows everyone, as in TrueNAS.
- Like TrueNAS, which applies a changed list when its web server restarts,
  OpenHex picks up a changed list at the next sign-in or restart.
- **TrueNAS's audit log** records OpenHex's sign-ins as coming from OpenHex's
  address (`127.0.0.1` on the host install), not the browser's. TrueNAS only
  believes a forwarded client address (`X-Real-Remote-Addr`) from its own
  web server's processes, so OpenHex cannot pass the real address on. OpenHex
  logs each failed sign-in's address in its own log instead
  (`journalctl -u openhex`).
- OpenHex running elsewhere (Docker, the custom app) connects from its own
  address, which then has to be on the list too.
- Behind a reverse proxy, set `--trusted-proxies` so the list is checked
  against the browser's address rather than the proxy's.

### Connection to TrueNAS

- OpenHex talks to TrueNAS's JSON-RPC API over WebSocket (`wss://` by
  default), at the API version it was written for (`/api/v25.10.0`), which
  TrueNAS keeps offering after upgrades; boxes without it get
  `/api/current`, with a log line.
- TrueNAS ships with a self-signed certificate. OpenHex trusts it safely by
  **pinning its SHA-256 fingerprint** (`--fingerprint`), checked on every
  connection. Get it with `openhex --show-fingerprint --truenas <address>` and
  compare it with what the TrueNAS console shows before you trust it. The
  host install reads it on the box itself at every start; the TrueNAS custom
  app reads it from its own host at start (`--fingerprint auto`), which is
  only safe for the TrueNAS the app runs on.
- A `ws://` (unencrypted) address to anything but this machine logs a
  warning: passwords would cross the network in clear text.
- `--insecure` turns certificate checks off. Use it only for testing.

### What a TrueNAS account can do through OpenHex

OpenHex acts with the signed-in person's own TrueNAS session, so it can do
what that account can do in TrueNAS. Some actions run as root inside
TrueNAS's middleware: the file browser can read and write every file in a
shared folder regardless of the folder's permissions (only for accounts
TrueNAS lets use its file API), and a custom Docker Compose app can take
over the box, exactly as in TrueNAS's own interface. Give people the least
TrueNAS role they need.

### Deployment advice

- Keep OpenHex on your local network; don't expose it to the internet. For
  access from elsewhere, use a VPN (Tailscale or WireGuard).
- The host install runs OpenHex as a throwaway unprivileged user under
  systemd (`DynamicUser`, read-only system, no capabilities); the HTTPS
  certificate is handed to it as a systemd credential, so it cannot read
  TrueNAS's certificate folder.
- The container image runs as a non-root user on a minimal base with no
  shell, and the example Compose files run it read-only with all
  capabilities dropped; only the certificate folder (`/data`) is writable.
- Releases come with `SHA256SUMS` and signed build provenance; check a
  download with `gh attestation verify openhex-linux-amd64 --repo
  Aditya190803/openhex`.
