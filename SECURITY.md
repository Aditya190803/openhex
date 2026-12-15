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

OpenHex is an early version, so only the latest code on the main branch is
supported.

## Security model

OpenHex is a web interface for TrueNAS that runs on your own network. It has
no accounts of its own and contacts no service outside your network.

### Sign-in and sessions

- People sign in with their **TrueNAS** username and password; TrueNAS's
  two-step codes are supported. OpenHex forwards the password to TrueNAS
  once, to sign in, and **stores no passwords or API keys**.
- **One TrueNAS session per browser sign-in.** Each signed-in browser gets its
  own authenticated WebSocket connection to TrueNAS, so TrueNAS's own
  permissions decide what that person can do. OpenHex has no all-powerful
  service account.
- Sessions are held in memory only. They end after 12 hours without
  activity, on sign-out, when the TrueNAS connection drops, or when OpenHex
  restarts.

### Browser protections

- The session cookie holds 32 random bytes and is `HttpOnly` and
  `SameSite=Strict`. With `--secure-cookies` (`OPENHEX_SECURE_COOKIES=1`) it is
  also `Secure`; turn that on whenever OpenHex is served over HTTPS.
- Every API request that changes something (anything but GET and HEAD), and
  the sign-in requests, must carry the header `X-OpenHex: 1`. Browsers cannot
  add that header to cross-site form posts, so this blocks cross-site request
  forgery.
- A strict **Content-Security-Policy**: scripts, styles and connections only
  from OpenHex itself, no inline scripts or styles, no framing
  (`frame-ancestors 'none'`), `base-uri 'none'`. Also `X-Frame-Options: DENY`,
  `X-Content-Type-Options: nosniff` and `Referrer-Policy: no-referrer`.
- The interface builds pages with DOM calls and never parses text as HTML.
- **Sign-in rate limit**: after 5 failed sign-in or two-step attempts from
  one address within 10 minutes, each further try waits 30 seconds more,
  up to 10 minutes.

### Connection to TrueNAS

- OpenHex talks to TrueNAS's JSON-RPC API over WebSocket (`wss://` by
  default).
- TrueNAS ships with a self-signed certificate. OpenHex trusts it safely by
  **pinning its SHA-256 fingerprint** (`--fingerprint`), checked on every
  connection. Get it with `openhex --show-fingerprint --truenas <address>` and
  compare it with what the TrueNAS console shows before you trust it.
- `--insecure` turns certificate checks off. Use it only for testing.

### Deployment advice

- OpenHex serves plain HTTP. It is meant for your local network; don't
  expose it to the internet. If you need HTTPS, put a reverse proxy in front
  and turn on `--secure-cookies`.
- The rate limit keys on the connecting address. Behind a reverse proxy every
  request comes from the proxy, so failed sign-ins from anyone count together.
- The container image runs as a non-root user on a minimal base with no
  shell, and the example Compose files run it read-only with all
  capabilities dropped.
