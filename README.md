# OpenHex

**A friendly, fully local web interface for TrueNAS.** Open source, free, and
no cloud account.

OpenHex is one small Go program with its interface built in. You run it on
your own network, sign in with your **TrueNAS** username and password, and
manage your storage, shared folders, people, apps, backups and virtual
machines in plain language. It talks only to your TrueNAS box, through
TrueNAS's own API (JSON-RPC over WebSocket at `/api/current`, TrueNAS 25.04
and later; aimed at 25.10 and 27). Nothing leaves your network.

The goal is that you never need to open TrueNAS's own web interface for
everyday work, and that OpenHex can do everything HexOS does.

> **Status: early version.** OpenHex is tested against a built-in stand-in
> TrueNAS (the `--demo` mode below), not yet on real hardware. Try it on a
> box whose data is backed up, and please report anything that goes wrong.

## What it does

These are the goals for each area. Storage is the most complete; the other
areas are being built now.

| Area | Goal |
|---|---|
| **Storage** | A setup wizard that suggests a disk layout for the disks you have; pool health at a glance; automatic integrity checks on a schedule; replacing a failing disk, growing a pool and adding spare disks; disk details and health; wiping, exporting and importing, each behind clear warnings. |
| **Shared folders** | Create folders and share them on your network for Windows, Mac and Linux computers, with simple permissions. |
| **People** | Add the people in your home or office, set who can see which shared folders, and manage their passwords. |
| **Apps** | Install and run apps from a friendly catalogue, and reach them safely from outside your home (remote access). |
| **Backup** | Snapshots and backup tasks, backing up to a friend's box ("buddy backup"), and importing data from other disks and computers. |
| **System and dashboard** | A home page with the state of the box, plus updates, settings, alerts and power. |
| **Virtual machines** | Create, start, stop and remove virtual machines. |

## Quick start (try it with no TrueNAS)

You need [Go](https://go.dev/dl/) 1.26 or later.

```sh
go run ./cmd/openhex --demo
```

Open <http://localhost:8080> and sign in as **truenas_admin** / **demo**.
The demo runs a stand-in TrueNAS in memory with a few disks; nothing you do
touches real hardware, and everything resets when you stop it.

To point it at a real TrueNAS box:

```sh
go build -o openhex ./cmd/openhex
./openhex --show-fingerprint --truenas 192.168.1.10   # compare with the TrueNAS console
./openhex --truenas 192.168.1.10 --fingerprint <sha256 from above>
```

## Install

See **[docs/install.md](docs/install.md)** for the full instructions. There are
three ways:

- **Installer ISO**: put OpenHex and TrueNAS on a new box in one go.
- **One command on TrueNAS**: add OpenHex to a TrueNAS box you already have.
- **Docker**: run OpenHex on any computer on the same network. A
  [`docker-compose.yml`](deploy/docker/docker-compose.yml) and a TrueNAS
  ["Install via YAML" custom app](deploy/docker/truenas-custom-app.yaml) are in
  [`deploy/docker`](deploy/docker). No image is published yet, so build it
  from this repository with `docker build .` or `make docker`.

## Configuration

Every option is a command-line flag, and most can also be set with an
environment variable (handy for Docker). Flags win over variables.

| Flag | Environment variable | Default | What it does |
|---|---|---|---|
| `--listen` | `OPENHEX_LISTEN` | `:8080` | Address and port to serve the web interface on. |
| `--truenas` | `OPENHEX_TRUENAS_URL` | (none) | TrueNAS address: an IP or host name such as `192.168.1.10`, or a full `wss://host/api/current` URL. `https://` and `http://` are turned into `wss://` and `ws://`. Required unless `--demo`. |
| `--fingerprint` | `OPENHEX_TRUENAS_FINGERPRINT` | (none) | SHA-256 fingerprint of TrueNAS's certificate (hex, colons optional). This is how OpenHex safely trusts TrueNAS's self-signed certificate. |
| `--insecure` | `OPENHEX_TRUENAS_INSECURE=1` | off | Accept any TrueNAS certificate. Not recommended; use `--fingerprint` instead. |
| `--secure-cookies` | `OPENHEX_SECURE_COOKIES=1` | off | Mark the sign-in cookie HTTPS-only. Turn on when OpenHex is served over HTTPS (for example behind a reverse proxy). |
| `--demo` | `OPENHEX_DEMO=1` | off | Run against a built-in stand-in TrueNAS. Sign in as `truenas_admin` / `demo`. |
| `--show-fingerprint` | | | Print the certificate fingerprint of the `--truenas` address and exit. |
| `--version` | | | Print the version and exit. |

## Security model

- **No OpenHex account and no cloud.** You sign in with your TrueNAS account.
  OpenHex never contacts any service outside your network.
- **One TrueNAS session per browser sign-in.** Each signed-in browser gets its
  own authenticated connection to TrueNAS, so TrueNAS's own permissions apply
  to everything you do. Two-step sign-in codes work.
- **No stored passwords.** Your password is passed to TrueNAS once at sign-in
  and not kept. Sessions live in memory and end after 12 hours idle, on
  sign-out, or when OpenHex restarts.
- **Hardened web layer.** Random `HttpOnly`, `SameSite=Strict` session cookie
  (`Secure` with `--secure-cookies`); a strict Content-Security-Policy with no
  inline scripts or third-party hosts; every change request must carry an
  `X-OpenHex: 1` header; sign-in attempts are rate limited per address.
- **Certificate pinning.** TrueNAS's self-signed certificate is trusted by its
  SHA-256 fingerprint rather than by turning checks off.

Details, and how to report a problem privately, are in [SECURITY.md](SECURITY.md).

## How it compares

| | TrueNAS web interface | HexOS | OpenHex |
|---|---|---|---|
| Source | Open source | Closed source | Open source (MIT) |
| Price | Free | Paid | Free |
| Sign-in | Your TrueNAS account | An online HexOS account | Your TrueNAS account, fully local |

OpenHex is not affiliated with iXsystems (TrueNAS) or HexOS.

## Development

- [ARCHITECTURE.md](ARCHITECTURE.md) explains how OpenHex is built: the Go
  server, the TrueNAS client, feature packages, the stand-in TrueNAS and the
  plain-JavaScript interface.
- [CONTRIBUTING.md](CONTRIBUTING.md) covers conventions, adding API routes,
  stand-in TrueNAS methods and pages, and running the tests.

```sh
make build   # ./openhex
make test    # gofmt check, go vet, go test -race
make smoke   # render every page in jsdom against --demo (needs Node.js)
```

## License

[MIT](LICENSE). Copyright (c) 2026 Aditya.
