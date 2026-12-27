#!/bin/bash
# upload-sourceforge.sh: put an installer ISO on SourceForge as one file.
#
#     deploy/iso/upload-sourceforge.sh <SourceForge user> v0.3.0 openhex-25.10.9.iso
#
# Run it before the GitHub release is published: the release notes link to
# https://sourceforge.net/projects/openhex/files/<tag>/<ISO>/download.
# It asks for your SourceForge password unless your SSH key is on your account
# (https://sourceforge.net/auth/shell_services). The first time, compare the
# server's fingerprint with SourceForge's "SSH Key Fingerprints" page.
# An interrupted upload carries on where it stopped when you run it again.
#
# OPENHEX_SOURCEFORGE_PROJECT  the project's URL name (default openhex)
set -euo pipefail

[ $# -eq 3 ] || { echo "usage: upload-sourceforge.sh <user> <tag> <iso>" >&2; exit 2; }
user=$1
tag=$2
iso=$3
project=${OPENHEX_SOURCEFORGE_PROJECT:-openhex}
[[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || { echo "upload-sourceforge: $tag is not a version like v0.3.0" >&2; exit 1; }
[ -f "$iso" ] && [ -f "$iso.sha256" ] || { echo "upload-sourceforge: need $iso and $iso.sha256" >&2; exit 1; }
[ "$(cut -d' ' -f1 "$iso.sha256")" = "$(sha256sum "$iso" | cut -d' ' -f1)" ] || { echo "upload-sourceforge: $iso does not match its checksum" >&2; exit 1; }

# A folder named after the version, made by rsync from an empty local one.
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/$tag"
dest=$user@frs.sourceforge.net:/home/frs/project/$project
rsync -rv -e ssh "$work/$tag" "$dest/"
rsync -v --partial --progress -e ssh "$iso" "$iso.sha256" "$dest/$tag/"
echo "Uploaded: https://sourceforge.net/projects/$project/files/$tag/"
