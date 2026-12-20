#!/bin/sh
# install.sh: add OpenHex to a TrueNAS box you already have (TrueNAS 25.04+).
#
# Run as root in TrueNAS's Linux shell (console menu "Open Linux Shell", or SSH
# and `sudo -i`):
#
#     curl -fsSL https://github.com/Aditya190803/openhex/releases/latest/download/install.sh | sh
#     sh install.sh                          # download the latest release
#     sh install.sh --binary /path/openhex   # use a binary you built or copied
#
# Options:
#     --binary PATH     install this openhex binary (linux, static)
#     --release TAG     install this release (e.g. v0.2.0) instead of the latest
#     --url URL         download the binary from URL instead of the release
#     --sha256 HEX      refuse the binary unless its SHA-256 matches
#     --listen ADDR     address for the web interface (default :8080); kept in
#                       /data/openhex/openhex.env
#     --no-start        install and register, but do not start now
#
# What it does:
#   1. Puts the binary, openhex-start.sh and openhex.env in /data/openhex.
#      TrueNAS keeps /data across upgrades (it is cloned into each new boot
#      environment), so OpenHex survives TrueNAS updates.
#   2. Registers a TrueNAS init script (POSTINIT, type COMMAND) that runs
#      `sh /data/openhex/openhex-start.sh` at every boot. It is stored in
#      TrueNAS's configuration database, which upgrades also keep.
#   3. Starts OpenHex now. Open https://<this box>:8080 and sign in with your
#      TrueNAS account. OpenHex serves HTTPS with TrueNAS's own web
#      certificate; the browser shows the same warning as for TrueNAS's
#      own page until that certificate is trusted.
#
# Every file (binary, scripts, checksums) comes from one release, so they
# always match. Releases are published at
# https://github.com/Aditya190803/openhex/releases with SHA256SUMS and build
# provenance you can check with `gh attestation verify`.
#
# No API key or password is stored: OpenHex signs each browser in with that
# person's own TrueNAS account. Run uninstall.sh to remove everything again.
set -eu

REPO=${OPENHEX_REPO:-https://github.com/Aditya190803/openhex}
OPENHEX_DIR=${OPENHEX_DIR:-/data/openhex}
MIDCLT=${MIDCLT:-midclt}
START_CMD="sh $OPENHEX_DIR/openhex-start.sh"
COMMENT="OpenHex web interface"

say() { printf '%s\n' "$*"; }
die() {
	printf 'install.sh: %s\n' "$*" >&2
	exit 1
}

binary=
url=
release=
sha=
listen=
start=1
while [ $# -gt 0 ]; do
	case $1 in
	--binary) binary=${2:?--binary needs a path}; shift 2 ;;
	--url) url=${2:?--url needs a URL}; shift 2 ;;
	--release) release=${2:?--release needs a tag}; shift 2 ;;
	--sha256) sha=${2:?--sha256 needs a value}; shift 2 ;;
	--listen) listen=${2:?--listen needs an address}; shift 2 ;;
	--no-start) start=; shift ;;
	-h | --help) awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0"; exit 0 ;;
	*) die "unknown option $1 (try --help)" ;;
	esac
done

[ "$(id -u)" = 0 ] || die "run this as root (in TrueNAS's shell: sudo -i, then run it again)"
command -v "$MIDCLT" >/dev/null 2>&1 || die "midclt not found: this does not look like a TrueNAS system"
command -v systemd-run >/dev/null 2>&1 || die "systemd-run not found"
command -v python3 >/dev/null 2>&1 || die "python3 not found"
[ -d "$(dirname "$OPENHEX_DIR")" ] || die "$(dirname "$OPENHEX_DIR") does not exist: this does not look like a TrueNAS system"
case $(uname -m) in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) die "$(uname -m) is not supported (OpenHex is built for amd64 and arm64)" ;;
esac

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM

# Use the files next to this script when it is run from a copy of the
# repository (deploy/host/install.sh). Otherwise (piped into sh, or saved
# under another name such as /tmp/openhex-install.sh) download them: files
# that merely sit next to it in a shared folder like /tmp are not trusted.
here=
if [ "$(basename "$0")" = install.sh ]; then
	here=$(cd "$(dirname "$0")" 2>/dev/null && pwd || true)
	if [ -n "$here" ] && [ -n "$(find "$here" -maxdepth 0 -perm -0002 2>/dev/null)" ]; then
		here=
	fi
fi

# ---- which release ------------------------------------------------------------
# Resolve "latest" to its tag once, so every file comes from the same release.
SRC_BASE=${OPENHEX_SRC_BASE:-}
if [ -z "$SRC_BASE" ] && { [ -z "$binary" ] || [ -z "$here" ]; }; then
	case $release in
	v[0-9]*) ;;
	'')
		latest=$(curl -fsSIL --proto '=https' -o /dev/null -w '%{url_effective}' "$REPO/releases/latest") ||
			die "could not find the latest release at $REPO/releases"
		release=${latest##*/tag/}
		case $release in v[0-9]*) ;; *) die "no published release found at $REPO/releases" ;; esac
		;;
	*) die "--release should look like v1.2.3" ;;
	esac
	SRC_BASE=$REPO/releases/download/$release
fi

# ---- get the binary ----------------------------------------------------------
if [ -n "$binary" ]; then
	[ -f "$binary" ] || die "no such file: $binary"
	cp "$binary" "$tmp/openhex"
else
	[ -n "$url" ] || url=$SRC_BASE/openhex-linux-$arch
	say "Downloading OpenHex ${release:-} for $arch"
	curl -fsSL --proto '=https' -o "$tmp/openhex" "$url" || die "download failed: $url"
	if [ -z "$sha" ] && curl -fsSL --proto '=https' -o "$tmp/openhex.sha256" "$url.sha256" 2>/dev/null; then
		sha=$(cut -d' ' -f1 <"$tmp/openhex.sha256")
	fi
	[ -n "$sha" ] || say "warning: no SHA-256 to check the download against (pass --sha256)"
fi
if [ -n "$sha" ]; then
	got=$(sha256sum "$tmp/openhex" | cut -d' ' -f1)
	want=$(printf '%s' "$sha" | tr 'A-F' 'a-f')
	[ "$got" = "$want" ] || die "SHA-256 mismatch: got $got, expected $want"
fi
# A static Linux program starts with the ELF magic bytes.
[ "$(head -c 4 "$tmp/openhex" | od -An -c | tr -d ' \n')" = '177ELF' ] ||
	die "that file is not a Linux program (expected the openhex binary)"

# ---- get openhex-start.sh and the settings template -------------------------------
fetch() {
	if [ -n "$here" ] && [ -f "$here/$1" ]; then
		cp "$here/$1" "$tmp/$1"
	else
		curl -fsSL --proto '=https' -o "$tmp/$1" "$SRC_BASE/$1" ||
			die "could not download $1 from $SRC_BASE"
	fi
}
fetch openhex-start.sh
fetch openhex.env
head -n 1 "$tmp/openhex-start.sh" | grep -q '^#!/bin/sh' || die "openhex-start.sh looks wrong"
grep -q '^OPENHEX_LISTEN=' "$tmp/openhex.env" || die "openhex.env looks wrong"

# ---- put the files in place ----------------------------------------------------
mkdir -p "$OPENHEX_DIR"
chmod 0700 "$OPENHEX_DIR"
install -m 0700 "$tmp/openhex" "$OPENHEX_DIR/openhex"
install -m 0600 "$tmp/openhex-start.sh" "$OPENHEX_DIR/openhex-start.sh"
# Keep the settings of an earlier install.
[ -f "$OPENHEX_DIR/openhex.env" ] || install -m 0600 "$tmp/openhex.env" "$OPENHEX_DIR/openhex.env"
if [ -n "$listen" ]; then
	grep -v '^OPENHEX_LISTEN=' "$OPENHEX_DIR/openhex.env" >"$tmp/env"
	printf 'OPENHEX_LISTEN=%s\n' "$listen" >>"$tmp/env"
	install -m 0600 "$tmp/env" "$OPENHEX_DIR/openhex.env"
fi
say "Installed OpenHex in $OPENHEX_DIR"

# ---- register the boot-time start command ---------------------------------------
existing=$("$MIDCLT" call initshutdownscript.query "[[\"command\", \"=\", \"$START_CMD\"]]") ||
	die "could not read TrueNAS's init scripts"
ids=$(printf '%s' "$existing" | python3 -c 'import json, sys; print(" ".join(str(s["id"]) for s in json.load(sys.stdin)))')
if [ -z "$ids" ]; then
	"$MIDCLT" call initshutdownscript.create "{\"type\": \"COMMAND\", \"command\": \"$START_CMD\", \"when\": \"POSTINIT\", \"enabled\": true, \"timeout\": 60, \"comment\": \"$COMMENT\"}" >/dev/null ||
		die "could not register the init script"
	say "Registered a TrueNAS init script that starts OpenHex at boot"
else
	for id in $ids; do
		"$MIDCLT" call initshutdownscript.update "$id" '{"enabled": true, "when": "POSTINIT", "timeout": 60}' >/dev/null ||
			die "could not update init script $id"
	done
	say "The TrueNAS init script that starts OpenHex at boot is already there"
fi

# ---- start it -------------------------------------------------------------------
port=$(sed -n 's/^OPENHEX_LISTEN=.*:\([0-9][0-9]*\)$/\1/p' "$OPENHEX_DIR/openhex.env" | tail -n 1)
port=${port:-8080}
if [ -n "$start" ]; then
	OPENHEX_DIR=$OPENHEX_DIR MIDCLT=$MIDCLT sh "$OPENHEX_DIR/openhex-start.sh"
	scheme=https
	grep -q '^OPENHEX_TLS=off' "$OPENHEX_DIR/openhex.env" && scheme=http
	say ""
	say "OpenHex is running. Open one of these in a web browser on your network:"
	addrs=$(ip -4 -o addr show scope global 2>/dev/null | awk '{sub(/\/.*/, "", $4); print $4}')
	for a in $addrs; do say "    $scheme://$a:$port"; done
	[ -n "$addrs" ] || say "    $scheme://<this TrueNAS box>:$port"
	if [ "$scheme" = https ]; then
		fp=
		for cert in "${OPENHEX_RUN_DIR:-/run/openhex}/tls/cert.pem" /var/lib/openhex/tls/cert.pem; do
			if [ -r "$cert" ] && command -v openssl >/dev/null 2>&1; then
				fp=$(openssl x509 -noout -fingerprint -sha256 -in "$cert" 2>/dev/null | sed 's/^.*=//')
				break
			fi
		done
		say "The browser warns about the certificate the first time, as it does for"
		say "TrueNAS's own page. Before you continue, check that the certificate's"
		if [ -n "$fp" ]; then
			say "SHA-256 fingerprint is:"
			say "    $fp"
		else
			say "SHA-256 fingerprint matches the one in: journalctl -u openhex | grep fingerprint"
		fi
	fi
	say "Sign in with your TrueNAS account. Logs: journalctl -u openhex"
else
	say "Not started (--no-start). It starts at the next boot, or now with: sh $OPENHEX_DIR/openhex-start.sh"
fi
