#!/bin/bash
# build-iso.sh: make an OpenHex installer ISO from the official TrueNAS ISO.
#
#     sudo deploy/iso/build-iso.sh [options] <truenas-version> <openhex-binary>
#     sudo deploy/iso/build-iso.sh 25.10.1 ./openhex
#
# Result: openhex-<truenas-version>.iso (and .sha256) in the current directory.
# Write it to a USB stick, boot it and install as usual: it is TrueNAS's own
# installer, and the installed system starts OpenHex on port 8080 from the
# first boot. See deploy/iso/OPENHEX-README.txt (also put on the ISO) for the
# exact list of changes.
#
# Options:
#   --iso FILE        use this TrueNAS ISO instead of downloading it
#   --iso-url URL     download the TrueNAS ISO from URL (its SHA-256 is read
#                     from URL.sha256 unless --sha256 is given)
#   --sha256 HEX      expected SHA-256 of the TrueNAS ISO (copy it from
#                     truenas.com). Checked in addition to the published file.
#   --out FILE        output path (default ./openhex-<truenas-version>.iso)
#   --work DIR        scratch directory, needs about 8 GB (default ./iso-work)
#   --keep-work       keep the scratch directory afterwards
#
# Needs root (unpacking TrueNAS's live system has to keep file owners, device
# files and extended attributes), xorriso, squashfs-tools, python3, curl.
set -euo pipefail

die() {
	echo "build-iso: $*" >&2
	exit 1
}
step() { echo "==> $(date +%H:%M:%S) $*"; }

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
host_dir=$here/../host

iso=
iso_url=
want_sha=
out=
work=
keep_work=
args=()
while [ $# -gt 0 ]; do
	case $1 in
	--iso) iso=${2:?}; shift 2 ;;
	--iso-url) iso_url=${2:?}; shift 2 ;;
	--sha256) want_sha=$(tr 'A-F' 'a-f' <<<"${2:?}"); shift 2 ;;
	--out) out=${2:?}; shift 2 ;;
	--work) work=${2:?}; shift 2 ;;
	--keep-work) keep_work=1; shift ;;
	-h | --help) awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0"; exit 0 ;;
	-*) die "unknown option $1 (try --help)" ;;
	*) args+=("$1"); shift ;;
	esac
done
[ ${#args[@]} -eq 2 ] || die "usage: build-iso.sh [options] <truenas-version> <openhex-binary> (try --help)"
version=${args[0]}
binary=${args[1]}
[[ $version =~ ^[0-9]+\.[0-9]+(\.[0-9]+)*(-[A-Za-z0-9.]+)?$ ]] || die "odd TrueNAS version: $version"

[ "$(id -u)" = 0 ] || die "run as root (sudo): unpacking TrueNAS's live system must keep file owners"
for c in xorriso unsquashfs mksquashfs python3 sha256sum curl; do
	command -v "$c" >/dev/null || die "$c is needed (apt-get install xorriso squashfs-tools python3 curl)"
done
[ -f "$binary" ] || die "no such file: $binary"
# A Linux x86-64 program: ELF magic, then e_machine 0x3e at offset 18.
[ "$(head -c 4 "$binary" | od -An -c | tr -d ' \n')" = '177ELF' ] || die "$binary is not a Linux program"
[ "$(od -An -tx1 -j18 -N2 "$binary" | tr -d ' \n')" = 3e00 ] || die "$binary is not built for x86-64 (GOARCH=amd64)"
for f in "$host_dir/openhex-start.sh" "$host_dir/openhex.env" "$here/patch-installer.py" "$here/OPENHEX-README.txt"; do
	[ -f "$f" ] || die "missing $f"
done

out=${out:-$PWD/openhex-$version.iso}
mkdir -p "$(dirname "$out")"
out=$(cd "$(dirname "$out")" && pwd)/$(basename "$out")
work=${work:-$PWD/iso-work}
mkdir -p "$work"
work=$(cd "$work" && pwd)
cleanup() {
	rm -rf "$work/root" "$work/check"
	[ -n "$keep_work" ] || rm -rf "$work"
}
trap cleanup EXIT

# ---- 1. the official TrueNAS ISO, checked ------------------------------------------
codename() {
	case $1 in
	24.04*) echo Dragonfish ;;
	24.10*) echo ElectricEel ;;
	25.04*) echo Fangtooth ;;
	25.10*) echo Goldeye ;;
	*) echo "" ;;
	esac
}
published_sha=
fetch_sha() { # URL -> prints the first hex field of URL.sha256, or fails
	curl -fsSL --proto '=https' --retry 3 "$1.sha256" | awk 'NR == 1 { print tolower($1) }' | grep -E '^[0-9a-f]{64}$'
}
if [ -z "$iso" ]; then
	if [ -z "$iso_url" ]; then
		cn=$(codename "$version")
		[ -n "$cn" ] || die "no download address known for TrueNAS $version; pass --iso-url (from truenas.com) or --iso"
		# TrueNAS's download server. The file name has carried "SCALE" in some
		# releases and not in others, so try both.
		for name in "TrueNAS-SCALE-$version.iso" "TrueNAS-$version.iso"; do
			u="https://download.sys.truenas.net/TrueNAS-SCALE-$cn/$version/$name"
			if published_sha=$(fetch_sha "$u"); then
				iso_url=$u
				break
			fi
		done
		[ -n "$iso_url" ] || die "could not find TrueNAS $version on download.sys.truenas.net; pass --iso-url (from truenas.com) or --iso"
	else
		published_sha=$(fetch_sha "$iso_url") || published_sha=
	fi
	# Kept next to the output, so a rebuild needs no second download.
	iso=$(dirname "$out")/$(basename "${iso_url%%\?*}")
	step "Downloading $iso_url"
	curl -fL --proto '=https' --retry 3 -C - -o "$iso" "$iso_url" || die "download failed"
fi
[ -f "$iso" ] || die "no such file: $iso"
if [ -z "$published_sha" ] && [ -f "$iso.sha256" ]; then
	published_sha=$(awk 'NR == 1 { print tolower($1) }' "$iso.sha256")
fi

step "Checking the TrueNAS ISO's SHA-256"
got_sha=$(sha256sum "$iso" | cut -d' ' -f1)
[ -n "$want_sha$published_sha" ] || die "no SHA-256 to check $iso against: pass --sha256 (from truenas.com)"
if [ -n "$want_sha" ] && [ "$got_sha" != "$want_sha" ]; then
	die "SHA-256 of $iso is $got_sha, expected $want_sha"
fi
if [ -n "$published_sha" ] && [ "$got_sha" != "$published_sha" ]; then
	die "SHA-256 of $iso is $got_sha, but TrueNAS publishes $published_sha"
fi
echo "    $got_sha OK"

# ---- 2. unpack the installer's live system ------------------------------------------
step "Reading the ISO"
xorriso -indev "$iso" -ls / 2>/dev/null >"$work/ls.txt" || die "xorriso could not read $iso"
grep -qE "TrueNAS(-SCALE)?\.update" "$work/ls.txt" || die "$iso does not look like a TrueNAS installer (no TrueNAS update file)"
rm -f "$work/filesystem.squashfs"
xorriso -osirrox on -indev "$iso" -extract /live/filesystem.squashfs "$work/filesystem.squashfs" 2>/dev/null ||
	die "no /live/filesystem.squashfs in $iso"
chmod u+w "$work/filesystem.squashfs"
comp=$(unsquashfs -s "$work/filesystem.squashfs" | awk '/^Compression/ { print $2; exit }')
block=$(unsquashfs -s "$work/filesystem.squashfs" | awk '/^Block size/ { print $3; exit }')
[ -n "$comp" ] && [ -n "$block" ] || die "could not read the live system's squashfs settings"

step "Unpacking the live system ($comp, block size $block)"
rm -rf "$work/root"
unsquashfs -no-progress -d "$work/root" "$work/filesystem.squashfs" >/dev/null
[ -d "$work/root/data" ] || die "the live system has no /data; this TrueNAS installer works differently, see deploy/iso/patch-installer.py"

# ---- 3. add OpenHex ---------------------------------------------------------------
step "Adding OpenHex"
# truenas_install copies the live /data into the new system on a fresh install.
install -d -m 0700 "$work/root/data/openhex"
install -m 0700 "$binary" "$work/root/data/openhex/openhex"
install -m 0600 "$host_dir/openhex-start.sh" "$work/root/data/openhex/openhex-start.sh"
install -m 0600 "$host_dir/openhex.env" "$work/root/data/openhex/openhex.env"
install -m 0644 "$here/OPENHEX-README.txt" "$work/root/data/openhex/OPENHEX-README.txt"
python3 -I "$here/patch-installer.py" "$work/root"

step "Packing the live system (this takes a while)"
rm -f "$work/filesystem.squashfs.new"
mksquashfs "$work/root" "$work/filesystem.squashfs.new" -noappend -comp "$comp" -b "$block" -no-progress >/dev/null
rm -rf "$work/root"

# ---- 4. write the new ISO with the same boot records ----------------------------------
# "-boot_image any replay" copies the original El Torito (BIOS and UEFI) boot
# images, the hybrid MBR/GPT and the appended EFI partition, so the result
# boots the same ways as the original, from DVD or USB stick.
# The one part left out is the HFS+ entry that lets old Intel Macs show the
# image as a Mac volume: xorriso cannot replay it ("GPT partitions 1 and 2
# overlap"). PCs, and Macs that boot through EFI, do not use it.
step "Writing $out"
rm -f "$out" "$out.sha256"
xorriso -indev "$iso" -outdev "$out" \
	-boot_image any replay \
	-hfsplus off \
	-map "$work/filesystem.squashfs.new" /live/filesystem.squashfs \
	-map "$here/OPENHEX-README.txt" /OPENHEX-README.txt \
	-end 2>"$work/xorriso.log" || {
	cat "$work/xorriso.log" >&2
	die "xorriso failed"
}

# ---- 5. check the result -------------------------------------------------------------
step "Checking the boot records"
# Boil the boot records down to what must not change: the El Torito boot
# platforms and image paths, the MBR partition types and the GPT partition
# types. (Sizes and block addresses do change.)
# The HFS+ partition is left out on purpose (see step 4).
hfs_type=005346480000aa11aa1100306543ecac
report() {
	local r
	r=$(xorriso -indev "$1" -report_el_torito plain -report_system_area plain 2>/dev/null) || return 1
	{
		grep '^El Torito boot img' <<<"$r" | grep -oE '\b(BIOS|UEFI)\b' | sed 's/^/el-torito platform /' || true
		grep '^El Torito img path' <<<"$r" | grep -oE '/[^ ]*' | sed 's/^/el-torito image /' || true
		grep -E '^MBR partition +:' <<<"$r" | grep -oE '0x[0-9a-fA-F]{2}\b' | sed 's/^/mbr /' || true
		grep -iE '^GPT type GUID' <<<"$r" | grep -oiE '[0-9a-f]{32}|[0-9a-f-]{36}' | grep -vix "$hfs_type" | sed 's/^/gpt type /' || true
	} | sort
	printf '%s\n' "$r" >"$work/$(basename "$1").boot-report.txt"
}
report "$iso" >"$work/boot-orig.txt" || die "xorriso could not report the original boot records"
report "$out" >"$work/boot-new.txt" || die "xorriso could not report the new boot records"
grep -q 'el-torito platform BIOS' "$work/boot-orig.txt" || echo "    note: the original has no BIOS El Torito entry" >&2
grep -q 'el-torito platform UEFI' "$work/boot-orig.txt" || echo "    note: the original has no UEFI El Torito entry" >&2
if ! diff -u "$work/boot-orig.txt" "$work/boot-new.txt"; then
	die "the new ISO's boot records differ from the original's (see the diff above)"
fi
cat "$work/boot-new.txt"
for f in "$iso" "$out"; do
	printf '    %s: %s\n' "$(basename "$f")" "$(grep -m1 '^System area summary' "$work/$(basename "$f").boot-report.txt" || echo '?')"
done

step "Checking the live system on the new ISO"
mkdir -p "$work/check"
xorriso -osirrox on -indev "$out" -extract /live/filesystem.squashfs "$work/check/fs.squashfs" 2>/dev/null
cmp -s "$work/check/fs.squashfs" "$work/filesystem.squashfs.new" || die "the live system on the new ISO is not the one just built"
unsquashfs -l "$work/check/fs.squashfs" >"$work/check/list.txt"
for f in data/openhex/openhex data/openhex/openhex-start.sh truenas_installer/openhex.py; do
	grep -q "$f\$" "$work/check/list.txt" || die "$f is missing from the new live system"
done

sha256sum "$out" | sed "s#  .*#  $(basename "$out")#" >"$out.sha256"
if [ -n "${SUDO_UID:-}" ]; then chown "$SUDO_UID:${SUDO_GID:-$SUDO_UID}" "$out" "$out.sha256"; fi
step "Done: $out"
cat "$out.sha256"
