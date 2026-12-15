#!/bin/sh
# openhex-start.sh: start (or restart) OpenHex on this TrueNAS box.
#
# TrueNAS runs this at every boot through a POSTINIT init script:
#
#     sh /data/openhex/openhex-start.sh
#
# (install.sh and the OpenHex installer ISO register that command.) You can also
# run it by hand as root to restart OpenHex after changing openhex.env.
#
# How it works:
#   * The binary lives in /data/openhex, which TrueNAS keeps across upgrades.
#     /data is mounted noexec, so the binary is copied to /run/openhex (memory)
#     and run from there.
#   * OpenHex runs as a transient systemd service ("openhex") under a throwaway
#     unprivileged user (DynamicUser), restarted if it ever stops. It needs no
#     root rights, no API key and no stored password: people sign in with their
#     own TrueNAS account and TrueNAS's permissions apply.
#   * It reaches TrueNAS's API over HTTPS on this machine
#     (wss://127.0.0.1:<TrueNAS HTTPS port>/api/current) and pins the
#     certificate fingerprint it reads there each time it starts.
#
# Settings live in /data/openhex/openhex.env (KEY=VALUE lines, see install.sh).
set -eu

OPENHEX_DIR=${OPENHEX_DIR:-/data/openhex}
RUN_DIR=${OPENHEX_RUN_DIR:-/run/openhex}
FALLBACK_DIR=${OPENHEX_FALLBACK_DIR:-/var/lib/openhex}
UNIT=openhex
MIDCLT=${MIDCLT:-midclt}

log() {
	printf 'openhex: %s\n' "$*" >&2
	command -v logger >/dev/null 2>&1 && logger -t openhex -- "$*" 2>/dev/null || true
}
die() {
	log "error: $*"
	exit 1
}

[ "$(id -u)" = 0 ] || die "run this as root"
[ -f "$OPENHEX_DIR/openhex" ] || die "$OPENHEX_DIR/openhex is missing; run install.sh again"

# ---- settings -------------------------------------------------------------
LISTEN=:8080
TRUENAS_URL=
FINGERPRINT=
SECURE_COOKIES=
if [ -f "$OPENHEX_DIR/openhex.env" ]; then
	# Read KEY=VALUE lines without running the file as shell code.
	while IFS= read -r line || [ -n "$line" ]; do
		case $line in '' | '#'*) continue ;; esac
		key=${line%%=*}
		val=${line#*=}
		# Strip one pair of surrounding quotes.
		case $val in
		\"*\") val=${val#\"} val=${val%\"} ;;
		\'*\') val=${val#\'} val=${val%\'} ;;
		esac
		case $key in
		OPENHEX_LISTEN) LISTEN=$val ;;
		OPENHEX_TRUENAS_URL) TRUENAS_URL=$val ;;
		OPENHEX_TRUENAS_FINGERPRINT) FINGERPRINT=$val ;;
		OPENHEX_SECURE_COOKIES) SECURE_COOKIES=$val ;;
		*) log "ignoring unknown setting $key in openhex.env" ;;
		esac
	done <"$OPENHEX_DIR/openhex.env"
fi
[ -n "$LISTEN" ] || LISTEN=:8080

# ---- copy the binary somewhere it may run ---------------------------------
# /data is noexec. /run is a tmpfs that allows running programs; if a future
# TrueNAS mounts it noexec, fall back to /var/lib (rebuilt from /data at boot).
install_bin() {
	mkdir -p "$1"
	chmod 0755 "$1"
	cp "$OPENHEX_DIR/openhex" "$1/openhex.new"
	chmod 0755 "$1/openhex.new"
	mv -f "$1/openhex.new" "$1/openhex"
	"$1/openhex" --version >/dev/null 2>&1
}
if ! install_bin "$RUN_DIR"; then
	log "cannot run programs from $RUN_DIR, using $FALLBACK_DIR"
	RUN_DIR=$FALLBACK_DIR
	install_bin "$RUN_DIR" || die "the OpenHex binary does not run on this system"
fi

# ---- where is TrueNAS's API? ----------------------------------------------
if [ -z "$TRUENAS_URL" ]; then
	# Ask the middleware (local socket, as root) for the HTTPS port and the
	# addresses the web server listens on. Wait for it during boot.
	conf=
	i=0
	while [ $i -lt 30 ]; do
		if conf=$("$MIDCLT" call system.general.config 2>/dev/null) && [ -n "$conf" ]; then
			break
		fi
		conf=
		i=$((i + 1))
		sleep 1
	done
	[ -n "$conf" ] || die "TrueNAS's middleware did not answer (midclt call system.general.config)"
	hostport=$(printf '%s' "$conf" | python3 -c '
import json, sys
c = json.load(sys.stdin)
port = c.get("ui_httpsport") or 443
addrs = c.get("ui_address") or ["0.0.0.0"]
# The web server listens on every address when 0.0.0.0 is set; otherwise
# use the first address it was told to listen on.
host = "127.0.0.1" if "0.0.0.0" in addrs else addrs[0]
print("%s:%d" % (host, int(port)))
') || die "could not read TrueNAS's web settings"
	TRUENAS_URL="wss://$hostport/api/current"
fi

# ---- the service's own start script ---------------------------------------
# Runs as the unprivileged service user at every (re)start: it reads the
# certificate fingerprint of the local TrueNAS web server (unless one is
# pinned in openhex.env), so a renewed certificate is picked up on restart.
cat >"$RUN_DIR/run.sh.new" <<'EOF'
#!/bin/sh
set -eu
bin=$(dirname "$0")/openhex
case $OPENHEX_TRUENAS_URL in
wss://*)
	if [ -z "${OPENHEX_TRUENAS_FINGERPRINT:-}" ]; then
		i=0
		until OPENHEX_TRUENAS_FINGERPRINT=$("$bin" --show-fingerprint --truenas "$OPENHEX_TRUENAS_URL" 2>/dev/null) &&
			[ -n "$OPENHEX_TRUENAS_FINGERPRINT" ]; do
			i=$((i + 1))
			if [ $i -ge 60 ]; then
				echo "openhex: TrueNAS's web server at $OPENHEX_TRUENAS_URL did not answer" >&2
				exit 1
			fi
			sleep 2
		done
		export OPENHEX_TRUENAS_FINGERPRINT
	fi
	;;
esac
exec "$bin"
EOF
chmod 0755 "$RUN_DIR/run.sh.new"
mv -f "$RUN_DIR/run.sh.new" "$RUN_DIR/run.sh"

# ---- (re)start the service --------------------------------------------------
systemctl stop "$UNIT.service" >/dev/null 2>&1 || true
systemctl reset-failed "$UNIT.service" >/dev/null 2>&1 || true

port=${LISTEN##*:}
set -- \
	--unit="$UNIT" \
	--description="OpenHex web interface" \
	--collect \
	-p DynamicUser=yes \
	-p Restart=always \
	-p RestartSec=5 \
	-p NoNewPrivileges=yes \
	-p ProtectSystem=strict \
	-p ProtectHome=yes \
	-p PrivateTmp=yes \
	-p PrivateDevices=yes \
	-p ProtectKernelTunables=yes \
	-p ProtectKernelModules=yes \
	-p ProtectControlGroups=yes \
	-p RestrictAddressFamilies="AF_INET AF_INET6 AF_UNIX" \
	--setenv=OPENHEX_LISTEN="$LISTEN" \
	--setenv=OPENHEX_TRUENAS_URL="$TRUENAS_URL"
case $port in
'' | *[!0-9]*) ;;
*)
	if [ "$port" -lt 1024 ]; then
		# Ports below 1024 (for example 80) need this one capability.
		set -- "$@" -p AmbientCapabilities=CAP_NET_BIND_SERVICE -p CapabilityBoundingSet=CAP_NET_BIND_SERVICE
	else
		set -- "$@" -p CapabilityBoundingSet=
	fi
	;;
esac
[ -n "$FINGERPRINT" ] && set -- "$@" --setenv=OPENHEX_TRUENAS_FINGERPRINT="$FINGERPRINT"
[ -n "$SECURE_COOKIES" ] && set -- "$@" --setenv=OPENHEX_SECURE_COOKIES="$SECURE_COOKIES"

systemd-run "$@" /bin/sh "$RUN_DIR/run.sh" >/dev/null ||
	die "systemd-run could not start OpenHex"

log "started OpenHex on port ${port:-8080} (TrueNAS API: $TRUENAS_URL); logs: journalctl -u $UNIT"
