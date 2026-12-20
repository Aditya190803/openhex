#!/bin/sh
# uninstall.sh: remove OpenHex from this TrueNAS box.
#
# Run as root in TrueNAS's Linux shell:
#
#     sh /path/to/uninstall.sh
#
# Stops OpenHex, removes the TrueNAS init script that starts it at boot, and
# deletes /data/openhex (the binary and its settings). Your pools, shares,
# users and TrueNAS settings are not touched; TrueNAS's own web interface
# keeps working as before.
#
# Options:
#     --keep-settings   keep /data/openhex/openhex.env and OpenHex's own HTTPS
#                       certificate (for a later reinstall)
set -eu

OPENHEX_DIR=${OPENHEX_DIR:-/data/openhex}
MIDCLT=${MIDCLT:-midclt}
RUN_DIR=${OPENHEX_RUN_DIR:-/run/openhex}
FALLBACK_DIR=${OPENHEX_FALLBACK_DIR:-/var/lib/openhex}
START_CMD="sh $OPENHEX_DIR/openhex-start.sh"

say() { printf '%s\n' "$*"; }
die() {
	printf 'uninstall.sh: %s\n' "$*" >&2
	exit 1
}

keep=
while [ $# -gt 0 ]; do
	case $1 in
	--keep-settings) keep=1; shift ;;
	-h | --help) awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0"; exit 0 ;;
	*) die "unknown option $1 (try --help)" ;;
	esac
done

[ "$(id -u)" = 0 ] || die "run this as root (in TrueNAS's shell: sudo -i, then run it again)"
command -v "$MIDCLT" >/dev/null 2>&1 || die "midclt not found: this does not look like a TrueNAS system"

# 1. Remove the boot-time start command (also the one the installer ISO adds).
existing=$("$MIDCLT" call initshutdownscript.query "[[\"command\", \"=\", \"$START_CMD\"]]") ||
	die "could not read TrueNAS's init scripts"
ids=$(printf '%s' "$existing" | python3 -c 'import json, sys; print(" ".join(str(s["id"]) for s in json.load(sys.stdin)))')
for id in $ids; do
	"$MIDCLT" call initshutdownscript.delete "$id" >/dev/null || die "could not delete init script $id"
	say "Removed TrueNAS init script $id"
done
[ -n "$ids" ] || say "No OpenHex init script was registered"

# 2. Stop the running service.
if systemctl is-active --quiet openhex.service 2>/dev/null; then
	systemctl stop openhex.service
	say "Stopped OpenHex"
fi
systemctl reset-failed openhex.service >/dev/null 2>&1 || true

# 3. Remove the files.
rm -rf "$RUN_DIR" "$FALLBACK_DIR"
if [ -d "$OPENHEX_DIR" ]; then
	if [ -n "$keep" ] && [ -f "$OPENHEX_DIR/openhex.env" ]; then
		find "$OPENHEX_DIR" -mindepth 1 -maxdepth 1 ! -name openhex.env ! -name tls -exec rm -rf {} +
		say "Removed $OPENHEX_DIR (kept openhex.env and OpenHex's own certificate, if any)"
	else
		rm -rf "$OPENHEX_DIR"
		say "Removed $OPENHEX_DIR"
	fi
fi
say "OpenHex is uninstalled. TrueNAS's own web interface is unchanged."
