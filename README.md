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

Everything below is built and tested against the stand-in TrueNAS.

| Area | What you can do |
|---|---|
| **Home** | See at a glance whether all is well: live CPU, memory and network, space per pool, disk temperatures, alerts you can dismiss, running apps and VMs. |
| **Storage** | A setup wizard that suggests a disk layout for the disks you have and says how many disks can fail; pool and disk health in plain words; integrity checks now and on a schedule; replacing a failing disk, growing a pool, spare disks; importing a pool from another box; disconnecting, deleting and wiping behind typed confirmations. |
| **Shared folders** | Create folders shared to Windows, Mac, Linux, iPhone and Android with per-person read or read-write access, size limits and Mac Time Machine; a file browser with picture previews; NFS for Linux machines. |
| **People** | Add, edit, lock and remove people, decide who can manage the NAS, groups, your own password and two-step sign-in, SSH keys. |
| **Apps** | Browse and search the TrueNAS app catalogue, install with a short form (secrets made for you, app folders created automatically, your shared folders mapped in), open, update, restart and remove apps, custom Docker Compose apps, and access from anywhere with Tailscale or WireGuard that you host yourself. |
| **Backups** | Automatic undo points (snapshots) with simple schedules, restore as a copy or roll back; buddy backup to a friend's or your own second TrueNAS over SSH, optionally locked with a passphrase; copies to a second pool or USB pool; restoring from a buddy; "Bring over" to copy data in from another NAS, computer or TrueNAS. |
| **Virtual machines** | A wizard with Windows and Linux presets that installs from your own ISO file, start and stop, an on-screen console link, USB and graphics card passthrough. |
| **Settings** | NAS name, time zone, network (with TrueNAS's automatic undo if you lose contact), updates, services, UPS, email alerts, settings backup download, restart and shut down. |
| **Several boxes** | Manage more than one TrueNAS from one OpenHex and pick the box when you sign in (`--more`). |

## Screenshots

These are real screenshots of OpenHex running in a headless Chromium against
the built-in stand-in TrueNAS (`--demo`), so the disks, files and apps are made
up. They are taken by [`scripts/screenshots.mjs`](scripts/screenshots.mjs).
OpenHex follows your device's light or dark setting, or you can pick one with
the button at the bottom of the sidebar.

| | |
|---|---|
| **Sign in**<br>![Sign in](docs/screenshots/01-sign-in.png) | **First-time setup**<br>![Setup wizard](docs/screenshots/02-setup-wizard.png) |
| **Home**<br>![Home](docs/screenshots/03-home.png) | **Storage**<br>![Storage](docs/screenshots/04-storage.png) |
| **Disks**<br>![Disks](docs/screenshots/05-disks.png) | **Shared folders**<br>![Shared folders](docs/screenshots/06-shared-folders.png) |
| **File browser with picture previews**<br>![File browser](docs/screenshots/07-file-browser.png) | **People**<br>![People](docs/screenshots/08-people.png) |
| **Apps**<br>![Apps](docs/screenshots/09-apps.png) | **App catalogue**<br>![App catalogue](docs/screenshots/10-app-catalog.png) |
| **Access from anywhere**<br>![Remote access](docs/screenshots/11-remote-access.png) | **Backups**<br>![Backups](docs/screenshots/12-backups.png) |
| **Bring over data from another NAS**<br>![Bring over](docs/screenshots/13-bring-over.png) | **Virtual machines**<br>![Virtual machines](docs/screenshots/14-virtual-machines.png) |
| **New virtual machine**<br>![New VM](docs/screenshots/15-new-vm.png) | **Settings**<br>![Settings](docs/screenshots/16-settings.png) |
| **Network settings**<br>![Network](docs/screenshots/17-network.png) | **On a phone**<br>![Home on a phone](docs/screenshots/18-phone-home.png) |
| **Home in dark mode**<br>![Home, dark](docs/screenshots/19-home-dark.png) | **App catalog in dark mode**<br>![App catalog, dark](docs/screenshots/20-app-catalog-dark.png) |
| **Activity**<br>![Activity](docs/screenshots/21-activity.png) | **Search (Ctrl+K)**<br>![Search](docs/screenshots/22-search.png) |
| **Install in one tap**<br>![Installing Jellyfin: nothing to fill in](docs/screenshots/23-install-one-tap.png) | **Only what is needed**<br>![Installing Paperless-ngx: only an email is asked](docs/screenshots/24-install-one-question.png) |
| **Choices that matter: drive, photos, processor and memory**<br>![Installing Immich: where the app lives and where photos go](docs/screenshots/25-install-immich-choices.png) | **Virtual machine size**<br>![Choosing cores, memory and disk for a new VM](docs/screenshots/26-vm-size.png) |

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
| `--name` | `OPENHEX_NAME` | `This NAS` | Name shown for the TrueNAS box when OpenHex manages more than one. |
| `--more` | `OPENHEX_MORE_SERVERS` | (none) | More TrueNAS boxes to manage from the same OpenHex, as `Name=address` or `Name=address#fingerprint`, separated by `;`. People pick the box when they sign in. |
| `--secure-cookies` | `OPENHEX_SECURE_COOKIES=1` | off | Mark the sign-in cookie HTTPS-only. Turn on when OpenHex is served over HTTPS (for example behind a reverse proxy). |
| `--demo` | `OPENHEX_DEMO=1` | off | Run against a built-in stand-in TrueNAS. Two stand-in boxes (Home NAS and Office NAS) are started. Sign in as `truenas_admin` / `demo`. |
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

To retake the screenshots, start the demo and run the script (it needs
`puppeteer-core`, plus either `@sparticuz/chromium` or `CHROME=/path/to/chrome`):

```sh
go run ./cmd/openhex --demo --listen 127.0.0.1:8090 &
node scripts/screenshots.mjs http://127.0.0.1:8090 docs/screenshots
```

## Credits

- Fonts: [Geist and Geist Mono](https://vercel.com/font) by Vercel (SIL Open Font
  License).
- Interface icons: [Lucide](https://lucide.dev) (ISC licence).
- App logos: [Dashboard Icons](https://github.com/homarr-labs/dashboard-icons)
  (Apache-2.0); brand names and marks belong to their owners.

## License

[MIT](LICENSE). Copyright (c) 2026 Aditya.
