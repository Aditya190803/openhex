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
#   * It serves HTTPS with the same certificate as TrueNAS's own web
#     interface (read from TrueNAS's web server settings), handed to the
#     service through systemd credentials, so the unprivileged service never
#     reads /etc/certificates itself. If there is none, OpenHex's own
#     self-signed certificate, kept in /data/openhex/tls, is used. http://
#     on the same port redirects to https://.
#   * TrueNAS's "Allowed IP addresses" are passed on, so OpenHex applies
#     them to browsers (TrueNAS itself only sees 127.0.0.1).
#
# Settings live in /data/openhex/openhex.env (KEY=VALUE lines, see install.sh).
set -eu

OPENHEX_DIR=${OPENHEX_DIR:-/data/openhex}
RUN_DIR=${OPENHEX_RUN_DIR:-/run/openhex}
FALLBACK_DIR=${OPENHEX_FALLBACK_DIR:-/var/lib/openhex}
UNIT=openhex
MIDCLT=${MIDCLT:-midclt}
NGINX_CONF=${OPENHEX_NGINX_CONF:-/etc/nginx/nginx.conf}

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
TLS=
TLS_CERT=
TLS_KEY=
REDIRECT_LISTEN=
TRUSTED_PROXIES=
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
		OPENHEX_TLS) TLS=$val ;;
		OPENHEX_TLS_CERT) TLS_CERT=$val ;;
		OPENHEX_TLS_KEY) TLS_KEY=$val ;;
		OPENHEX_REDIRECT_LISTEN) REDIRECT_LISTEN=$val ;;
		OPENHEX_TRUSTED_PROXIES) TRUSTED_PROXIES=$val ;;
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

# ---- TrueNAS's web settings -------------------------------------------------
# Ask the middleware (local socket, as root) for the HTTPS port, the
# addresses the web server listens on and the allowed IP addresses. Wait for
# it during boot.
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
ALLOWLIST=
if [ -n "$conf" ]; then
	ALLOWLIST=$(printf '%s' "$conf" | python3 -c '
import json, sys
print(",".join(str(a) for a in (json.load(sys.stdin).get("ui_allowlist") or [])))
') || die "could not read TrueNAS's allowed IP addresses"
else
	[ -n "$TRUENAS_URL" ] || die "TrueNAS's middleware did not answer (midclt call system.general.config)"
	log "TrueNAS's middleware did not answer; starting without its allowed IP addresses"
fi

# ---- where is TrueNAS's API? ----------------------------------------------
if [ -z "$TRUENAS_URL" ]; then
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

# ---- the HTTPS certificate ------------------------------------------------
# OPENHEX_TLS=truenas (default): TrueNAS's own web certificate (the one its
# web server serves, so a certificate set up in TrueNAS is used here too).
# OPENHEX_TLS=self: OpenHex's own self-signed certificate.
# OPENHEX_TLS=off: plain HTTP, only behind a reverse proxy that serves HTTPS.
# OPENHEX_TLS_CERT / OPENHEX_TLS_KEY: these PEM files instead.
TLS_DIR=$RUN_DIR/tls
rm -rf "$TLS_DIR"
cert_src=
key_src=
case $TLS in
'' | truenas | self | off) ;;
*) log "unknown OPENHEX_TLS=$TLS, using truenas"; TLS=truenas ;;
esac
if [ "$TLS" != off ]; then
	if [ -n "$TLS_CERT" ] || [ -n "$TLS_KEY" ]; then
		[ -r "$TLS_CERT" ] && [ -r "$TLS_KEY" ] || die "OPENHEX_TLS_CERT and OPENHEX_TLS_KEY must both name readable files"
		cert_src=$TLS_CERT key_src=$TLS_KEY
	elif [ "$TLS" != self ]; then
		# The first ssl_certificate / ssl_certificate_key pair TrueNAS's web
		# server is set up with.
		pair=
		[ -r "$NGINX_CONF" ] && pair=$(python3 - "$NGINX_CONF" <<'PY' || true
import re, sys
text = open(sys.argv[1]).read()
c = re.search(r"^\s*ssl_certificate\s+([^\s;]+)\s*;", text, re.M)
k = re.search(r"^\s*ssl_certificate_key\s+([^\s;]+)\s*;", text, re.M)
if c and k:
    print(c.group(1).strip("\"'"))
    print(k.group(1).strip("\"'"))
PY
)
		c=$(printf '%s\n' "$pair" | sed -n 1p)
		k=$(printf '%s\n' "$pair" | sed -n 2p)
		if [ -z "$c" ] && [ -n "$conf" ]; then
			# Otherwise ask the middleware where the web certificate's files are.
			id=$(printf '%s' "$conf" | python3 -c '
import json, sys
c = json.load(sys.stdin).get("ui_certificate")
print(c.get("id", "") if isinstance(c, dict) else "")
' 2>/dev/null || true)
			case $id in
			'' | *[!0-9]*) ;;
			*)
				pair=$("$MIDCLT" call certificate.get_instance "$id" 2>/dev/null | python3 -c '
import json, sys
c = json.load(sys.stdin)
print(c.get("certificate_path") or "")
print(c.get("privatekey_path") or "")
' 2>/dev/null || true)
				c=$(printf '%s\n' "$pair" | sed -n 1p)
				k=$(printf '%s\n' "$pair" | sed -n 2p)
				;;
			esac
		fi
		if [ -n "$c" ] && [ -r "$c" ] && [ -r "$k" ]; then
			cert_src=$c key_src=$k
		else
			log "TrueNAS's web certificate was not found; using OpenHex's own self-signed certificate"
		fi
	fi
	if [ -z "$cert_src" ]; then
		# OpenHex's own certificate, kept in /data so it survives upgrades.
		if "$RUN_DIR/openhex" --make-cert "$OPENHEX_DIR/tls" >/dev/null 2>&1 &&
			[ -r "$OPENHEX_DIR/tls/cert.pem" ] && [ -r "$OPENHEX_DIR/tls/key.pem" ]; then
			cert_src=$OPENHEX_DIR/tls/cert.pem key_src=$OPENHEX_DIR/tls/key.pem
		else
			log "could not make a certificate in $OPENHEX_DIR/tls; OpenHex makes one in memory instead (it changes at every start)"
		fi
	fi
	if [ -n "$cert_src" ]; then
		mkdir -p "$TLS_DIR"
		chmod 0700 "$TLS_DIR"
		install -m 0600 "$cert_src" "$TLS_DIR/cert.pem"
		install -m 0600 "$key_src" "$TLS_DIR/key.pem"
	fi
fi

# ---- the service's own start script ---------------------------------------
# Runs as the unprivileged service user at every (re)start: it reads the
# certificate fingerprint of the local TrueNAS web server (unless one is
# pinned in openhex.env), so a renewed certificate is picked up on restart.
cat >"$RUN_DIR/run.sh.new" <<'EOF'
#!/bin/sh
set -eu
bin=$(dirname "$0")/openhex
# The HTTPS certificate arrives as systemd credentials (see openhex-start.sh).
if [ -n "${CREDENTIALS_DIRECTORY:-}" ] && [ -r "$CREDENTIALS_DIRECTORY/tls-cert" ] && [ -r "$CREDENTIALS_DIRECTORY/tls-key" ]; then
	OPENHEX_TLS_CERT=$CREDENTIALS_DIRECTORY/tls-cert
	OPENHEX_TLS_KEY=$CREDENTIALS_DIRECTORY/tls-key
	export OPENHEX_TLS_CERT OPENHEX_TLS_KEY
fi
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
[ -n "$ALLOWLIST" ] && set -- "$@" --setenv=OPENHEX_TRUENAS_ALLOWLIST="$ALLOWLIST"
[ -n "$REDIRECT_LISTEN" ] && set -- "$@" --setenv=OPENHEX_REDIRECT_LISTEN="$REDIRECT_LISTEN"
[ -n "$TRUSTED_PROXIES" ] && set -- "$@" --setenv=OPENHEX_TRUSTED_PROXIES="$TRUSTED_PROXIES"
if [ "$TLS" = off ]; then
	set -- "$@" --setenv=OPENHEX_HTTP=1
	log "WARNING: OPENHEX_TLS=off: OpenHex serves plain HTTP; only use this behind a reverse proxy that serves HTTPS"
elif [ -f "$TLS_DIR/cert.pem" ]; then
	set -- "$@" -p LoadCredential=tls-cert:"$TLS_DIR/cert.pem" -p LoadCredential=tls-key:"$TLS_DIR/key.pem"
	if command -v openssl >/dev/null 2>&1; then
		fp=$(openssl x509 -noout -fingerprint -sha256 -in "$TLS_DIR/cert.pem" 2>/dev/null | sed 's/^.*=//')
		[ -n "$fp" ] && log "HTTPS certificate SHA-256 fingerprint: $fp"
	fi
fi

systemd-run "$@" /bin/sh "$RUN_DIR/run.sh" >/dev/null ||
	die "systemd-run could not start OpenHex"

scheme=https
[ "$TLS" = off ] && scheme=http
log "started OpenHex on $scheme port ${port:-8080} (TrueNAS API: $TRUENAS_URL); logs: journalctl -u $UNIT"
