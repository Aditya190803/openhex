#!/bin/bash
# test-host.sh: exercise install.sh, openhex-start.sh and uninstall.sh against
# stand-ins for midclt, systemctl, systemd-run and id. Needs no root and
# changes nothing outside a temporary directory.
#
#     bash deploy/host/test-host.sh
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT

mkdir -p "$t/bin" "$t/data" "$t/run"
export STATE="$t/state.json" CALLS="$t/calls.log"
echo '{"scripts": [], "next": 1}' >"$STATE"
: >"$CALLS"

# --- stand-ins -----------------------------------------------------------------
cat >"$t/bin/id" <<'S'
#!/bin/sh
[ "$1" = -u ] && { echo 0; exit 0; }
exec /usr/bin/id "$@"
S
cat >"$t/bin/midclt" <<'S'
#!/usr/bin/env python3
import json, os, sys
state_path = os.environ["STATE"]
with open(os.environ["CALLS"], "a") as f:
    f.write("midclt " + " ".join(sys.argv[1:]) + "\n")
st = json.load(open(state_path))
assert sys.argv[1] == "call", sys.argv
method, args = sys.argv[2], [json.loads(a) if a[:1] in "[{" else int(a) for a in sys.argv[3:]]
out = None
if method == "system.general.config":
    out = {"ui_httpsport": 443, "ui_port": 80, "ui_address": ["0.0.0.0"],
           "ui_allowlist": ["192.168.1.0/24", "10.0.0.5/32"], "ui_certificate": {"id": 1}}
elif method == "certificate.get_instance":
    d = os.environ["CERTS"]
    out = {"id": args[0], "certificate_path": d + "/api.crt", "privatekey_path": d + "/api.key"}
elif method == "initshutdownscript.query":
    flt = args[0] if args else []
    out = [s for s in st["scripts"] if all(s[k] == v for k, op, v in flt)]
elif method == "initshutdownscript.create":
    d = dict(args[0])
    assert d["type"] in ("COMMAND", "SCRIPT") and d["when"] in ("PREINIT", "POSTINIT", "SHUTDOWN"), d
    assert len(d["command"]) <= 300 and len(d.get("comment", "")) <= 255, d
    d["id"] = st["next"]; st["next"] += 1
    d.setdefault("enabled", True); d.setdefault("timeout", 10); d.setdefault("script", "")
    st["scripts"].append(d); out = d
elif method == "initshutdownscript.update":
    s = next(s for s in st["scripts"] if s["id"] == args[0]); s.update(args[1]); out = s
elif method == "initshutdownscript.delete":
    st["scripts"] = [s for s in st["scripts"] if s["id"] != args[0]]; out = True
else:
    sys.exit("midclt stand-in: unknown method " + method)
json.dump(st, open(state_path, "w"))
print(json.dumps(out))
S
for c in systemctl systemd-run logger; do
	printf '#!/bin/sh\necho "%s $*" >>"$CALLS"\n' "$c" >"$t/bin/$c"
done
chmod +x "$t/bin"/*
export PATH="$t/bin:$PATH"
export OPENHEX_DIR="$t/data/openhex" OPENHEX_RUN_DIR="$t/run/openhex" OPENHEX_FALLBACK_DIR="$t/run/fallback"

# TrueNAS's web server settings and certificate files.
export CERTS="$t/certs" OPENHEX_NGINX_CONF="$t/nginx.conf"
mkdir -p "$CERTS"
for f in web.crt web.key api.crt api.key; do echo "$f" >"$CERTS/$f"; done
cat >"$OPENHEX_NGINX_CONF" <<N
http {
    server {
        listen 0.0.0.0:443 default_server ssl http2;
        ssl_certificate "$CERTS/web.crt";
        ssl_certificate_key "$CERTS/web.key";
    }
}
N

# Any ELF program that accepts --version stands in for the openhex binary.
fakebin=$(type -P true)

fail() { echo "FAIL: $*" >&2; exit 1; }
nscripts() { python3 -c 'import json,sys; print(len(json.load(open(sys.argv[1]))["scripts"]))' "$STATE"; }

# --- install ----------------------------------------------------------------------
sh "$here/install.sh" --binary "$fakebin" >"$t/out1"
[ -f "$OPENHEX_DIR/openhex" ] || fail "binary not installed"
[ "$(stat -c %a "$OPENHEX_DIR")" = 700 ] || fail "data dir mode"
[ -f "$OPENHEX_DIR/openhex.env" ] || fail "env not installed"
[ -x "$OPENHEX_RUN_DIR/openhex" ] || fail "binary not copied to run dir"
[ -f "$OPENHEX_RUN_DIR/run.sh" ] || fail "run.sh not written"
[ "$(nscripts)" = 1 ] || fail "expected one init script"
python3 - "$STATE" "$OPENHEX_DIR" <<'P' || fail "init script contents"
import json, sys
s = json.load(open(sys.argv[1]))["scripts"][0]
assert s["type"] == "COMMAND" and s["when"] == "POSTINIT" and s["enabled"] and s["timeout"] == 60, s
assert s["command"] == "sh %s/openhex-start.sh" % sys.argv[2], s
P
grep -q -- '--unit=openhex' "$CALLS" || fail "systemd-run not called"
grep -q -- '-p DynamicUser=yes' "$CALLS" || fail "not a dynamic user"
grep -q -- '--setenv=OPENHEX_TRUENAS_URL=wss://127.0.0.1:443/api/current' "$CALLS" || fail "wrong TrueNAS URL"
grep -q -- '--setenv=OPENHEX_LISTEN=:8080' "$CALLS" || fail "wrong listen address"
grep -q -- '-p CapabilityBoundingSet= ' "$CALLS" || fail "capabilities not dropped for port 8080"
grep -q 'https://.*:8080' "$t/out1" || grep -q 'https://<this TrueNAS box>:8080' "$t/out1" || fail "no https address printed"
grep -q -- '--setenv=OPENHEX_TRUENAS_ALLOWLIST=192.168.1.0/24,10.0.0.5/32' "$CALLS" || fail "allowed IP addresses not passed on"
grep -q -- "-p LoadCredential=tls-cert:$OPENHEX_RUN_DIR/tls/cert.pem -p LoadCredential=tls-key:$OPENHEX_RUN_DIR/tls/key.pem" "$CALLS" ||
	fail "certificate not handed over as credentials"
cmp -s "$OPENHEX_RUN_DIR/tls/cert.pem" "$CERTS/web.crt" || fail "not TrueNAS's web certificate"
cmp -s "$OPENHEX_RUN_DIR/tls/key.pem" "$CERTS/web.key" || fail "not TrueNAS's web key"
[ "$(stat -c %a "$OPENHEX_RUN_DIR/tls")" = 700 ] && [ "$(stat -c %a "$OPENHEX_RUN_DIR/tls/key.pem")" = 600 ] ||
	fail "certificate files are not private"
grep -q 'OPENHEX_HTTP=' "$CALLS" && fail "HTTPS should be on by default"
echo "ok: install"

# --- the certificate: from the middleware, OpenHex's own, or off -------------------
mv "$OPENHEX_NGINX_CONF" "$OPENHEX_NGINX_CONF.off"
: >"$CALLS"
sh "$OPENHEX_DIR/openhex-start.sh" 2>/dev/null
cmp -s "$OPENHEX_RUN_DIR/tls/cert.pem" "$CERTS/api.crt" || fail "did not ask the middleware for the certificate files"
grep -q 'midclt call certificate.get_instance 1' "$CALLS" || fail "certificate.get_instance not called"
rm "$CERTS/api.crt"
cp "$OPENHEX_DIR/openhex" "$t/realbin"
cat >"$OPENHEX_DIR/openhex" <<'F'
#!/bin/sh
case "$1" in
--make-cert) mkdir -p "$2" && echo self-cert >"$2/cert.pem" && echo self-key >"$2/key.pem" && echo AB:CD ;;
esac
F
: >"$CALLS"
sh "$OPENHEX_DIR/openhex-start.sh" 2>/dev/null
grep -q 'self-cert' "$OPENHEX_RUN_DIR/tls/cert.pem" || fail "no fallback to OpenHex's own certificate"
[ -f "$OPENHEX_DIR/tls/key.pem" ] || fail "own certificate not kept in the data folder"
grep -q 'LoadCredential=tls-cert' "$CALLS" || fail "own certificate not handed over"
echo 'OPENHEX_TLS=off' >>"$OPENHEX_DIR/openhex.env"
: >"$CALLS"
sh "$OPENHEX_DIR/openhex-start.sh" 2>/dev/null
grep -q -- '--setenv=OPENHEX_HTTP=1' "$CALLS" || fail "OPENHEX_TLS=off did not turn HTTPS off"
grep -q 'LoadCredential' "$CALLS" && fail "a certificate was passed with HTTPS off"
sed -i '/^OPENHEX_TLS=off$/d' "$OPENHEX_DIR/openhex.env"
cp "$t/realbin" "$OPENHEX_DIR/openhex"
cp "$CERTS/web.crt" "$CERTS/api.crt"
mv "$OPENHEX_NGINX_CONF.off" "$OPENHEX_NGINX_CONF"
echo "ok: certificate"

# --- reinstall with another port: no duplicate init script, settings kept ---------
echo '# my note' >>"$OPENHEX_DIR/openhex.env"
: >"$CALLS"
sh "$here/install.sh" --binary "$fakebin" --listen :80 >"$t/out2"
[ "$(nscripts)" = 1 ] || fail "reinstall duplicated the init script"
grep -q '^# my note' "$OPENHEX_DIR/openhex.env" || fail "reinstall lost settings"
grep -q '^OPENHEX_LISTEN=:80$' "$OPENHEX_DIR/openhex.env" || fail "--listen not saved"
grep -q 'AmbientCapabilities=CAP_NET_BIND_SERVICE' "$CALLS" || fail "port 80 needs CAP_NET_BIND_SERVICE"
grep -q 'systemctl stop openhex.service' "$CALLS" || fail "restart did not stop the old service"
echo "ok: reinstall"

# --- settings file is read, never run -------------------------------------------
cat >>"$OPENHEX_DIR/openhex.env" <<'E'
OPENHEX_TRUENAS_URL="wss://10.0.0.5:8443/api/current"
OPENHEX_TRUENAS_FINGERPRINT=$(touch PWNED)
E
: >"$CALLS"
(cd "$t" && sh "$OPENHEX_DIR/openhex-start.sh" 2>/dev/null)
[ ! -e "$t/PWNED" ] || fail "openhex.env was executed"
grep -q -- '--setenv=OPENHEX_TRUENAS_URL=wss://10.0.0.5:8443/api/current' "$CALLS" || fail "quoted URL not read"
grep -q -- '--setenv=OPENHEX_TRUENAS_ALLOWLIST=' "$CALLS" || fail "allowed IP addresses not read with a set URL"
echo "ok: settings parsing"

# --- run.sh pins the fingerprint printed by the binary ------------------------------
cat >"$t/fakeopenhex" <<'F'
#!/bin/sh
case "$1" in --show-fingerprint) echo abc123 ;; *) env | grep '^OPENHEX_' | sort ;; esac
F
chmod +x "$t/fakeopenhex"
mkdir -p "$t/rs"
cp "$OPENHEX_RUN_DIR/run.sh" "$t/rs/run.sh"
cp "$t/fakeopenhex" "$t/rs/openhex"
OPENHEX_TRUENAS_URL=wss://127.0.0.1:443/api/current sh "$t/rs/run.sh" | grep -q '^OPENHEX_TRUENAS_FINGERPRINT=abc123$' ||
	fail "run.sh did not pass the fingerprint"
OPENHEX_TRUENAS_URL=wss://127.0.0.1:443/api/current OPENHEX_TRUENAS_FINGERPRINT=pinned sh "$t/rs/run.sh" |
	grep -q '^OPENHEX_TRUENAS_FINGERPRINT=pinned$' || fail "run.sh overrode a pinned fingerprint"
mkdir -p "$t/creds" && echo c >"$t/creds/tls-cert" && echo k >"$t/creds/tls-key"
CREDENTIALS_DIRECTORY="$t/creds" OPENHEX_TRUENAS_URL=ws://127.0.0.1:80/api/current sh "$t/rs/run.sh" >"$t/rsout"
grep -q "^OPENHEX_TLS_CERT=$t/creds/tls-cert\$" "$t/rsout" && grep -q "^OPENHEX_TLS_KEY=$t/creds/tls-key\$" "$t/rsout" ||
	fail "run.sh did not use the certificate credentials"
echo "ok: run.sh"

# --- refuses a file that is not a program -------------------------------------------
echo 'not a binary' >"$t/junk"
if sh "$here/install.sh" --binary "$t/junk" >/dev/null 2>&1; then fail "accepted a non-ELF file"; fi
if sh "$here/install.sh" --binary "$fakebin" --sha256 0000 >/dev/null 2>&1; then fail "accepted a wrong SHA-256"; fi
sh "$here/install.sh" --binary "$fakebin" --sha256 "$(sha256sum "$fakebin" | cut -d' ' -f1)" --no-start >/dev/null ||
	fail "rejected the right SHA-256"
# Files planted next to a copy in a world-writable folder are not used.
mkdir -p "$t/shared" && chmod 1777 "$t/shared"
cp "$here/install.sh" "$t/shared/install.sh"
printf '#!/bin/sh\necho planted\n' >"$t/shared/openhex-start.sh"
cp "$here/openhex.env" "$t/shared/openhex.env"
if OPENHEX_SRC_BASE=file:///nonexistent sh "$t/shared/install.sh" --binary "$fakebin" --no-start >/dev/null 2>&1; then
	fail "used files from a world-writable folder"
fi
cmp -s "$OPENHEX_DIR/openhex-start.sh" "$here/openhex-start.sh" || fail "start script was replaced"
echo "ok: checks"

# --- the ISO's SQL row is found and removed by uninstall too -------------------------
python3 - "$STATE" "$OPENHEX_DIR" <<'P'
import json, sys
st = json.load(open(sys.argv[1]))
st["scripts"].append({"id": 99, "type": "COMMAND", "command": "sh %s/openhex-start.sh" % sys.argv[2],
                      "when": "POSTINIT", "enabled": True, "timeout": 60, "script": None, "comment": "x"})
st["scripts"].append({"id": 100, "type": "COMMAND", "command": "echo someone else's", "when": "POSTINIT",
                      "enabled": True, "timeout": 10, "script": None, "comment": ""})
json.dump(st, open(sys.argv[1], "w"))
P

# --- uninstall ---------------------------------------------------------------------
sh "$here/uninstall.sh" --keep-settings >"$t/out3"
[ "$(nscripts)" = 1 ] || fail "uninstall left OpenHex init scripts (or removed someone else's)"
[ -f "$OPENHEX_DIR/openhex.env" ] || fail "--keep-settings removed the settings"
[ ! -e "$OPENHEX_DIR/openhex" ] || fail "binary left behind"
[ ! -e "$OPENHEX_RUN_DIR" ] || fail "run dir left behind"
sh "$here/uninstall.sh" >/dev/null
[ ! -e "$OPENHEX_DIR" ] || fail "data dir left behind"
echo "ok: uninstall"
echo "all host-mode tests passed"
