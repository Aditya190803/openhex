# Installing OpenHex

OpenHex is one small program. It runs either on your TrueNAS box itself or on
any other computer on the same network, and you sign in to it with your
TrueNAS account. There is nothing to configure: OpenHex finds TrueNAS, its
certificate and its settings by itself.

1. [One command on your TrueNAS box](#1-one-command-on-your-truenas-box)
   (recommended).
2. [As a TrueNAS app](#2-as-a-truenas-app) ("Install via YAML", no shell
   needed; needs a pool for apps).
3. [Docker on another computer](#3-docker-on-another-computer).

Downloads come from the project's
[releases](https://github.com/Aditya190803/openhex/releases): binaries for
`linux/amd64` and `linux/arm64` (`openhex-linux-amd64`, `openhex-linux-arm64`),
their checksums (`SHA256SUMS`), the install scripts of the same release, and
the container image `ghcr.io/aditya190803/openhex`.

> **How much of this is tested?** See [What has been tested](#what-has-been-tested)
> at the end. In short: the pieces are checked automatically, but none of the
> ways has yet been tried end to end on a real TrueNAS box.

---

## Opening OpenHex the first time (HTTPS)

OpenHex always uses HTTPS, so your TrueNAS password never crosses the network
in clear text. Open **`https://<your TrueNAS address>:8080`** (typing
`http://` works too: it is redirected).

Home servers usually have a *self-signed* certificate, so the browser warns
the first time, just as it does for TrueNAS's own page. Before you continue:

1. In the warning, open the certificate details (Chrome and Edge: *Advanced*,
   then the certificate; Firefox: *Advanced > View Certificate*; Safari:
   *Show Certificate*) and find its **SHA-256 fingerprint**.
2. Compare it with the fingerprint the install printed at the end (or run
   `journalctl -u openhex | grep fingerprint` on the box). If they match,
   continue. Once you are signed in, *Settings > About* shows it too.

On the one-command install, OpenHex uses **TrueNAS's own web certificate**.
If you give TrueNAS a real certificate (*System > Certificates*, for example
from Let's Encrypt), OpenHex uses it as well after a restart, and the warning
goes away.

---

## 1. One command on your TrueNAS box

For TrueNAS 25.04 or later. Open TrueNAS's Linux shell: on the console menu
choose *Open Linux Shell*, or in TrueNAS's web interface *System > Shell*, or
connect with SSH and run `sudo -i`. Then:

```sh
curl -fsSL https://github.com/Aditya190803/openhex/releases/latest/download/install.sh | sh
```

When it finishes it prints the addresses to open and the certificate's
fingerprint. Open `https://<your TrueNAS address>:8080` and sign in with your
TrueNAS account.

To install a particular release, or to check the script before running it:

```sh
curl -fsSLo /tmp/openhex-install.sh https://github.com/Aditya190803/openhex/releases/latest/download/install.sh
less /tmp/openhex-install.sh
sh /tmp/openhex-install.sh --release v0.2.0
```

Every file comes from the same release, and the binary is checked against
the release's SHA-256. To check that a download was built from this
repository's source by its release workflow:
`gh attestation verify openhex-linux-amd64 --repo Aditya190803/openhex`.
You can also install a binary you built yourself:
`sh install.sh --binary ./openhex` from a copy of
[`deploy/host`](../deploy/host).

What it does:

- Puts OpenHex in **`/data/openhex`**. TrueNAS keeps `/data` when it updates,
  so OpenHex survives TrueNAS updates.
- Adds a **TrueNAS startup task** (*System > Advanced > Init/Shutdown
  Scripts*: "OpenHex web interface", runs `sh /data/openhex/openhex-start.sh`
  after boot). It lives in TrueNAS's settings database, which updates keep.
- Starts OpenHex as a background service (`openhex`) under a throwaway user
  with no special rights. It is restarted automatically if it stops.
- Finds everything itself at every start: TrueNAS's HTTPS port, its
  certificate (pinned), its web certificate for OpenHex's own HTTPS, and its
  *Allowed IP addresses*.
- Stores **no password and no API key**. Everyone signs in with their own
  TrueNAS account, and TrueNAS's own permissions apply.

Everyday things:

| To... | Run (as root) |
|---|---|
| see if it is running | `systemctl status openhex` |
| read its log | `journalctl -u openhex` |
| restart it | `sh /data/openhex/openhex-start.sh` |
| use another port | edit `OPENHEX_LISTEN` in `/data/openhex/openhex.env`, then restart |
| update OpenHex | run the install command again (your settings are kept) |
| remove it | `curl -fsSL https://github.com/Aditya190803/openhex/releases/latest/download/uninstall.sh \| sh` |

Removing OpenHex does not touch your pools, shares, users or TrueNAS
settings.

### Ports

| Port | What |
|---|---|
| 8080 | OpenHex (HTTPS; `http://` on the same port redirects to `https://`) |
| 80, 443 | TrueNAS's own web interface, unchanged |

TrueNAS's own web interface stays on 80 and 443: it is your way back in if
anything goes wrong, and TrueNAS's updates expect it. If you would rather
have OpenHex at the plain address, move TrueNAS's interface first (*System >
General > GUI*, for example to 8081 and 8443), then set `OPENHEX_LISTEN=:443`
and `OPENHEX_REDIRECT_LISTEN=:80` in `/data/openhex/openhex.env` and restart
OpenHex. If one of your apps already uses port 8080, set another port the
same way.

### Settings

`/data/openhex/openhex.env` holds the few settings there are (none are
needed). Besides the port:

| Setting | What it does |
|---|---|
| `OPENHEX_TLS=self` | Use OpenHex's own self-signed certificate instead of TrueNAS's (kept in `/data/openhex/tls`). |
| `OPENHEX_TLS_CERT`, `OPENHEX_TLS_KEY` | Use these certificate and key files (PEM). |
| `OPENHEX_TLS=off` | Plain HTTP. Only behind a reverse proxy that serves HTTPS; then also set `OPENHEX_TRUSTED_PROXIES` to the proxy's address. |

### Good to know

- **How OpenHex reaches TrueNAS here:** over HTTPS on the box itself
  (`wss://127.0.0.1:<TrueNAS's HTTPS port>`). The certificate is read and
  pinned each time OpenHex starts, so after you change TrueNAS's certificate,
  restart OpenHex.
- **Allowed IP addresses:** if you set a list in TrueNAS (*System > General >
  GUI > Allowed IP Addresses*), OpenHex applies the same list to browsers.
  TrueNAS itself sees OpenHex's sign-ins as coming from `127.0.0.1`, so its
  audit log shows that address; OpenHex's own log shows the browser's.
- **If you restore a TrueNAS settings backup** taken before OpenHex was
  installed, the startup task goes with it. Run the install command again.

---

## 2. As a TrueNAS app

No shell needed, but TrueNAS needs a pool for apps first (*Apps >
Configuration > Choose Pool*). In TrueNAS: *Apps > Discover Apps > Custom App
> Install via YAML*, paste
[`deploy/docker/truenas-custom-app.yaml`](../deploy/docker/truenas-custom-app.yaml)
as it is, and save. There is nothing to fill in: the app finds the TrueNAS
it runs on by itself.

Then open `https://<your TrueNAS address>:30443`. The app makes its own
self-signed certificate; its fingerprint is in the app's logs (*Apps >
OpenHex > Logs*).

| Port | What |
|---|---|
| 30443 | OpenHex (HTTPS; `http://` on the same port redirects) |

If you use TrueNAS's *Allowed IP addresses*, add the apps network
(`172.16.0.0/12` by default), because TrueNAS sees the app's sign-ins as
coming from there.

---

## 3. Docker on another computer

OpenHex can also run on any other machine on your network and talk to
TrueNAS over the network:

```sh
curl -fsSLO https://github.com/Aditya190803/openhex/releases/latest/download/docker-compose.yml
# Read your TrueNAS's certificate fingerprint and compare it with the one the
# TrueNAS console shows before you trust it:
OPENHEX_TRUENAS_URL=192.168.1.10 docker compose run --rm openhex --show-fingerprint
OPENHEX_TRUENAS_URL=192.168.1.10 OPENHEX_TRUENAS_FINGERPRINT=<fingerprint> docker compose up -d
```

Then open `https://<that computer>:8080`. The fingerprint of OpenHex's own
certificate is in `docker compose logs openhex`. See
[`deploy/docker/docker-compose.yml`](../deploy/docker/docker-compose.yml) for
the settings. To build the image from source instead, clone the repository
and run `docker compose up -d --build` in `deploy/docker`.

| Port | What |
|---|---|
| 8080 | OpenHex (HTTPS; `http://` on the same port redirects) |

---

## Appendix: an installer ISO

If you want TrueNAS and OpenHex on a new box in one go, use the installer ISO.
It is one file, on
[SourceForge](https://sourceforge.net/projects/openhex/files/), in the folder
named after the version, and each
[release](https://github.com/Aditya190803/openhex/releases) gives its SHA-256.
You can also build it yourself. **Installing erases the disk you pick.**

The ISO is **TrueNAS's own installer with OpenHex added**, and the TrueNAS
system it installs is the official one, unchanged.
After installing, OpenHex is at `https://<the address on the console>:8080`.
See [`deploy/iso/OPENHEX-README.txt`](../deploy/iso/OPENHEX-README.txt) for
what it changes.

To build it, on a Linux computer (Debian or Ubuntu) with about 10 GB free:

```sh
sudo apt-get install xorriso squashfs-tools golang curl
CGO_ENABLED=0 go build -trimpath -o openhex ./cmd/openhex
sudo deploy/iso/build-iso.sh --sha256 <SHA-256 from truenas.com> 25.10.9 ./openhex
deploy/iso/test-iso.sh openhex-25.10.9.iso   # boots it in QEMU (needs qemu-system-x86 and ovmf)
```

TrueNAS is free software from iXsystems under the GPL and LGPL (and other
free licences), and its notices are kept as they are; OpenHex is under the
MIT licence. Such an image is not made or supported by iXsystems.

---

## What has been tested

Honestly, so you know what you are trying:

| Part | How it is checked | Real TrueNAS? |
|---|---|---|
| `install.sh`, `openhex-start.sh`, `uninstall.sh` | `deploy/host/test-host.sh` (in CI) runs them against stand-ins for TrueNAS's `midclt`, its web server settings and systemd: install, certificate (TrueNAS's, OpenHex's own, off), allowed addresses, reinstall, settings, checks, uninstall | No |
| HTTPS, redirect, cookies | Go tests, and CI starts OpenHex with HTTPS and checks the certificate, the redirect and the cookie | n/a |
| Container image | CI builds it and checks it starts and serves HTTPS | No |
| Release (binaries, checksums, image) | `.github/workflows/release.yml` runs the tests and boots the ISO before it publishes anything | n/a |
| Installer ISO | `patch-installer.py` applied to TrueNAS's installer source; `build-iso.sh` and `test-iso.sh` in the "Installer ISO" workflow, on every release | TrueNAS 25.10.9 in a virtual machine (UEFI and legacy BIOS): install, first boot, sign-in, storage setup. Not yet on real hardware |

If you try any of these on real hardware, please say how it went in an issue.
