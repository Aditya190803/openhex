# Installing OpenHex

OpenHex is one small program. It runs either on your TrueNAS box itself or on
any other computer on the same network, and you sign in to it with your
TrueNAS account. There are three ways to install it, simplest first:

1. [The OpenHex installer ISO](#1-the-openhex-installer-iso): a new box,
   TrueNAS and OpenHex in one go. You never need TrueNAS's own web interface.
2. [One command on a TrueNAS box you already have](#2-one-command-on-an-existing-truenas).
3. [Docker on any computer](#3-docker-on-any-computer) that can reach your TrueNAS.

> **How much of this is tested?** See [What has been tested](#what-has-been-tested)
> at the end. In short: the pieces are checked automatically, but none of
> the three ways has yet been tried end to end on a real TrueNAS box.

---

## 1. The OpenHex installer ISO

The ISO is **TrueNAS's own installer with OpenHex added**. Installing works
exactly like installing TrueNAS, and afterwards OpenHex is already running.

You need a computer to become your NAS (64-bit Intel or AMD, 8 GB of memory
or more), a small drive for the system (TrueNAS uses this drive for itself
only), and a USB stick of 4 GB or more.

1. **Get the ISO.** No ready-made ISO is published yet. Build it yourself
   (see [Building the ISO](#building-the-iso)) or download it from the
   "Installer ISO" workflow run in the repository's Actions tab (artifact
   `openhex-installer-iso`).
2. **Write it to the USB stick** with [balenaEtcher](https://etcher.balena.io)
   (Windows, macOS, Linux) or [Rufus](https://rufus.ie) (Windows; choose
   "DD image" mode if it asks). This erases the stick.
3. **Boot the new computer from the stick** (often F12, F11 or Esc at power-on
   opens the boot menu).
4. **Install.** Choose *Install/Upgrade*, pick the system drive, confirm, and
   choose a password for the `truenas_admin` account. This is the account
   you will sign in to OpenHex with, so keep it safe.
5. **Reboot and remove the stick.** When the console shows the box's address
   (for example `http://192.168.1.50`), open
   **`http://192.168.1.50:8080`** (the same address, port 8080) in a web
   browser on another computer. Sign in as `truenas_admin` and OpenHex walks
   you through setting up your storage.

TrueNAS's own web interface stays at the plain address (ports 80 and 443) in
case you ever need it.

### What the ISO changes

Only the installer's own live system. It adds the OpenHex program and its
start script to `/data/openhex` (TrueNAS copies `/data` into the new system),
registers a TrueNAS startup task that starts OpenHex, always asks for the
`truenas_admin` password, and says where to open OpenHex when it is done. The
TrueNAS system that gets installed is the official one, unchanged. The full
list is in [`deploy/iso/OPENHEX-README.txt`](../deploy/iso/OPENHEX-README.txt),
which is also on the ISO.

The ISO is TrueNAS plus OpenHex. TrueNAS is free software from iXsystems
under the GPL and LGPL (and other free licences), and its notices are kept as
they are; OpenHex is under the MIT licence. This image is not made or
supported by iXsystems.

### Building the ISO

On a Linux computer (Debian or Ubuntu) with about 10 GB free:

```sh
sudo apt-get install xorriso squashfs-tools golang curl
CGO_ENABLED=0 go build -trimpath -o openhex ./cmd/openhex
sudo deploy/iso/build-iso.sh --sha256 <SHA-256 from truenas.com> 25.10.9 ./openhex
```

This downloads the official TrueNAS ISO, checks its SHA-256 (against the
value you give and the one TrueNAS publishes next to the download), and writes
`openhex-25.10.9.iso` and `openhex-25.10.9.iso.sha256`. It needs root because
it unpacks and repacks the installer's live system and must keep file owners.
If the download address is not found for your version, pass
`--iso-url <address from truenas.com>`, or `--iso <file>` for an ISO you
already have.

To check the result boots (needs `qemu-system-x86` and `ovmf`):

```sh
deploy/iso/test-iso.sh openhex-25.10.9.iso
```

It boots the image as a USB stick with UEFI and with BIOS, waits for the
TrueNAS installer menu, then opens the installer's shell and checks that the
OpenHex files are there.

---

## 2. One command on an existing TrueNAS

For TrueNAS 25.04 or later. Open TrueNAS's Linux shell: on the console menu
choose *Open Linux Shell*, or connect with SSH and run `sudo -i`. Then:

```sh
curl -fsSLo /tmp/openhex-install.sh https://raw.githubusercontent.com/Aditya190803/openhex/main/deploy/host/install.sh && sh /tmp/openhex-install.sh
```

Open `http://<your TrueNAS address>:8080` and sign in with your TrueNAS
account.

> No release binary is published yet, so for now copy a binary you built
> (`CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o openhex ./cmd/openhex`)
> to the box, for example with `scp`, and run
> `sh /tmp/openhex-install.sh --binary /path/to/openhex`.
> Add `--sha256 <value>` to have the script check it.

What it does:

- Puts OpenHex in **`/data/openhex`**. TrueNAS keeps `/data` when it updates,
  so OpenHex survives TrueNAS updates.
- Adds a **TrueNAS startup task** (*System > Advanced > Init/Shutdown
  Scripts*: "OpenHex web interface", runs `sh /data/openhex/openhex-start.sh`
  after boot). It lives in TrueNAS's settings database, which updates keep.
- Starts OpenHex as a background service (`openhex`) under a throwaway user
  with no special rights. It is restarted automatically if it stops.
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
| remove it | `sh uninstall.sh` from [`deploy/host`](../deploy/host/uninstall.sh) |

Removing OpenHex does not touch your pools, shares, users or TrueNAS
settings.

### Why port 8080?

TrueNAS's own web interface uses ports 80 and 443, and it stays there: it is
your way back in if anything goes wrong, and TrueNAS's updates expect it. So
OpenHex uses 8080. If you would rather have OpenHex at the plain address,
move TrueNAS's interface first (*System > General > GUI*, for example to
8081 and 8443), then set `OPENHEX_LISTEN=:80` and restart OpenHex.

If one of your apps already uses port 8080, set another port the same way.

### Good to know

- **How OpenHex reaches TrueNAS here:** over HTTPS on the box itself
  (`wss://127.0.0.1:<TrueNAS's HTTPS port>/api/current`). The certificate is
  read and pinned each time OpenHex starts, so after you change TrueNAS's
  certificate, restart OpenHex.
- **TrueNAS sees OpenHex sign-ins as coming from `127.0.0.1`**, so its audit
  log shows that address rather than your computer's.
- **If you set an allowed-address list** in TrueNAS (*System > General > GUI
  > Allowed IP Addresses*), include `127.0.0.1`, or OpenHex is turned away.
- **If you restore a TrueNAS settings backup** taken before OpenHex was
  installed, the startup task goes with it. Run the install command again.
- **Plain HTTP:** like TrueNAS's own port 80, OpenHex on 8080 is not
  encrypted. Use it on a network you trust, or put it behind a reverse proxy
  with HTTPS and set `OPENHEX_SECURE_COOKIES=1`.

---

## 3. Docker on any computer

OpenHex can also run on any other machine on your network and talk to
TrueNAS over the network. No image is published yet, so Docker builds one
from this repository:

```sh
git clone https://github.com/Aditya190803/openhex && cd openhex/deploy/docker
# Read your TrueNAS's certificate fingerprint and compare it with the one the
# TrueNAS console shows before you trust it:
OPENHEX_TRUENAS_URL=192.168.1.10 docker compose run --rm --build openhex --show-fingerprint
OPENHEX_TRUENAS_URL=192.168.1.10 OPENHEX_TRUENAS_FINGERPRINT=<fingerprint> docker compose up -d --build
```

Then open `http://<that computer>:8080`. See
[`deploy/docker/docker-compose.yml`](../deploy/docker/docker-compose.yml)
for the settings. On another computer this works from the start. Running it
as an app on the TrueNAS box itself
([`truenas-custom-app.yaml`](../deploy/docker/truenas-custom-app.yaml)) needs
a pool first, because TrueNAS keeps apps on a pool; that is why the ISO and
the one-command install run OpenHex directly on the box instead.

---

## What has been tested

Honestly, so you know what you are trying:

| Part | How it is checked | Real TrueNAS? |
|---|---|---|
| `install.sh`, `openhex-start.sh`, `uninstall.sh` | `deploy/host/test-host.sh` runs them against stand-ins for TrueNAS's `midclt` and systemd (install, reinstall, settings, checks, uninstall) | No |
| Installer changes | `patch-installer.py` applied to TrueNAS's installer source for 25.04.2, 25.10.1, 25.10.9 and 27.0.1; the startup-task SQL run against a copy of the table layout | No |
| ISO build | the full script run with a stand-in for `xorriso`; the "Installer ISO" workflow builds a real one | Not yet run |
| ISO boot | `test-iso.sh` boots it in QEMU (UEFI and BIOS) to the installer menu and checks the files from the installer's shell | Not yet run |
| A full install from the ISO, then OpenHex at first boot | not automated | No |
| Docker | not covered by these installer tests | No |

If you try any of these on real hardware, please say how it went in an issue.
