#!/bin/bash
# test-iso.sh: boot an OpenHex installer ISO in QEMU without a screen and check
# that TrueNAS's installer menu comes up on the serial console, then check from
# the installer's shell that the OpenHex files and installer changes are there.
#
#     deploy/iso/test-iso.sh openhex-25.10.1.iso            # UEFI and BIOS, as a USB stick
#     deploy/iso/test-iso.sh --firmware uefi --media cdrom openhex-25.10.1.iso
#
# Options:
#   --firmware bios|uefi|both   default both (UEFI needs OVMF: apt-get install ovmf)
#   --media usb|cdrom           default usb (the image written to a USB stick)
#   --timeout SECONDS           per boot, default 1200
#   --menu-only                 stop at the installer menu
#   --logs DIR                  keep the serial console logs here (default .)
#
# Needs qemu-system-x86_64 and python3; uses KVM when /dev/kvm is usable. It
# does not install TrueNAS (that needs answers typed into the installer); see
# docs/install.md for what is and is not tested.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
firmware=both
media=usb
timeout=1200
extra=()
logs=.
iso=
while [ $# -gt 0 ]; do
	case $1 in
	--firmware) firmware=${2:?}; shift 2 ;;
	--media) media=${2:?}; shift 2 ;;
	--timeout) timeout=${2:?}; shift 2 ;;
	--menu-only) extra+=(--no-shell); shift ;;
	--logs) logs=${2:?}; shift 2 ;;
	-h | --help) awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0"; exit 0 ;;
	-*) echo "test-iso: unknown option $1" >&2; exit 2 ;;
	*) iso=$1; shift ;;
	esac
done
[ -n "$iso" ] || { echo "usage: test-iso.sh [options] <iso>" >&2; exit 2; }
[ -f "$iso" ] || { echo "test-iso: no such file: $iso" >&2; exit 2; }
command -v qemu-system-x86_64 >/dev/null || { echo "test-iso: qemu-system-x86_64 is needed" >&2; exit 2; }
case $firmware in
both) firmwares=(uefi bios) ;;
bios | uefi) firmwares=("$firmware") ;;
*) echo "test-iso: --firmware must be bios, uefi or both" >&2; exit 2 ;;
esac
mkdir -p "$logs"

failed=()
for fw in "${firmwares[@]}"; do
	echo "=== $fw, $media"
	if python3 -I "$here/boot-check.py" --iso "$iso" --firmware "$fw" --media "$media" \
		--timeout "$timeout" --log "$logs/serial-$fw-$media.log" "${extra[@]}"; then
		echo "=== $fw, $media: passed"
	else
		echo "=== $fw, $media: FAILED (serial log: $logs/serial-$fw-$media.log)"
		failed+=("$fw")
	fi
done
[ ${#failed[@]} -eq 0 ] || { echo "test-iso: failed: ${failed[*]}" >&2; exit 1; }
echo "test-iso: all boots passed"
