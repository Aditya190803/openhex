#!/bin/bash
# release-files.sh: get a tested installer ISO ready for a GitHub release.
#
#     deploy/iso/release-files.sh v0.3.0 <folder with the ISO> <release folder>
#
# Splits the ISO in two (GitHub takes at most 2 GiB a file) and puts the parts
# and the whole ISO's checksum in the release folder. Checks that the parts
# join back to the same file. Prints the release notes: the warning, what's new
# from .github/release-notes/<tag>.md when it is there, and how to join the ISO.
set -euo pipefail

[ $# -eq 3 ] || { echo "usage: release-files.sh <tag> <iso folder> <release folder>" >&2; exit 2; }
tag=$1
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
out=$3
mapfile -t isos < <(find "$2" -name 'openhex-*.iso' -type f)
[ ${#isos[@]} -eq 1 ] || { echo "release-files: expected one ISO in $2, found ${#isos[@]}" >&2; exit 1; }
iso=${isos[0]}
name=$(basename "$iso")
truenas=${name#openhex-}
truenas=${truenas%.iso}
part=${OPENHEX_PART_SIZE:-1258291200}

size=$(stat -c %s "$iso")
[ "$size" -gt "$part" ] && [ "$size" -le $((part * 2)) ] || { echo "release-files: $name is $size bytes, which does not make two parts" >&2; exit 1; }
sum=$(sha256sum "$iso" | cut -d' ' -f1)
if [ -f "$iso.sha256" ]; then
	[ "$(cut -d' ' -f1 "$iso.sha256")" = "$sum" ] || { echo "release-files: $name does not match its checksum" >&2; exit 1; }
fi
head -c "$part" "$iso" > "$out/$name.part1"
tail -c +$((part + 1)) "$iso" > "$out/$name.part2"
[ "$(cat "$out/$name.part1" "$out/$name.part2" | sha256sum | cut -d' ' -f1)" = "$sum" ] || { echo "release-files: the parts do not join back" >&2; exit 1; }
printf '%s  %s\n' "$sum" "$name" > "$out/$name.sha256"

cat <<NOTES
> [!WARNING]
> **OpenHex can erase drives, and this version hasn't been tested on real hardware.** It has run only on a built-in practice NAS, and its installer has been started only in a virtual machine. Try it on a spare machine, not on one with files you care about.

NOTES
if [ -f "$root/.github/release-notes/$tag.md" ]; then
	printf "## What's new\n\n"
	cat "$root/.github/release-notes/$tag.md"
	echo
fi
cat <<NOTES
## Installer ISO

TrueNAS $truenas's own installer with OpenHex $tag added. It is not made or supported by iXsystems. **Installing erases the disk you pick.**

GitHub limits files to 2 GiB, so the ISO comes in two parts. Download both and join them:

- Windows (Command Prompt): \`copy /b $name.part1+$name.part2 $name\`
- Linux or Mac: \`cat $name.part1 $name.part2 > $name\`

SHA-256 of the joined file: \`$sum\`

Already have OpenHex? You don't need the ISO: run the install command again, and your settings are kept.

NOTES
