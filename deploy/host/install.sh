#!/bin/sh
# install.sh: add OpenHex to a TrueNAS box you already have (TrueNAS 25.04+).
#
# Run as root in TrueNAS's Linux shell (console menu "Open Linux Shell", or SSH
# and `sudo -i`):
#
#     sh install.sh                          # download the latest release binary
#     sh install.sh --binary /path/openhex   # use a binary you built or copied
#
# Options:
#     --binary PATH     install this openhex binary (linux/amd64, static)
#     --url URL         download the binary from URL instead of the default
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
#   3. Starts OpenHex now. Open http://<this box>:8080 and sign in with your
#      TrueNAS account.
#
# No API key or password is stored: OpenHex signs each browser in with that
# person's own TrueNAS account. Run uninstall.sh to remove everything again.
set -eu

DEFAULT_URL=https://github.com/Aditya190803/openhex/releases/latest/download/openhex-linux-amd64
SRC_BASE=${OPENHEX_SRC_BASE:-https://raw.githubusercontent.com/Aditya190803/openhex/main/deploy/host}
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
sha=
listen=
start=1
while [ $# -gt 0 ]; do
	case $1 in
	--binary) binary=${2:?--binary needs a path}; shift 2 ;;
	--url) url=${2:?--url needs a URL}; shift 2 ;;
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
x86_64 | amd64) ;;
*) say "warning: $(uname -m) is not tested; make sure the binary is built for it" ;;
esac

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM

# ---- get the binary ----------------------------------------------------------
if [ -n "$binary" ]; then
	[ -f "$binary" ] || die "no such file: $binary"
	cp "$binary" "$tmp/openhex"
else
	[ -n "$url" ] || url=$DEFAULT_URL
	say "Downloading $url"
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
	say ""
	say "OpenHex is running. Open one of these in a web browser on your network:"
	addrs=$(ip -4 -o addr show scope global 2>/dev/null | awk '{sub(/\/.*/, "", $4); print $4}')
	for a in $addrs; do say "    http://$a:$port"; done
	[ -n "$addrs" ] || say "    http://<this TrueNAS box>:$port"
	say "Sign in with your TrueNAS account. Logs: journalctl -u openhex"
else
	say "Not started (--no-start). It starts at the next boot, or now with: sh $OPENHEX_DIR/openhex-start.sh"
fi
