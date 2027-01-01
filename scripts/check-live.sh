#!/bin/sh
set -eu
V=${1:?usage: scripts/check-live.sh vX.Y.Z}
SITE=${V2_SITE:-https://v2.video}
T=$(mktemp -d)
# The release's downloads, as scripts/release.sh uploads them.
FILES="v2-macos.zip v2-linux-amd64 v2-linux-arm64 v2-windows-amd64.zip"
trap 'rm -rf "$T"' EXIT

installer() {
  page=$1 holds=$2 otherwise=$3
  if ! curl -fsSL -o "$T/$page" "$SITE/$page" || ! grep -qF "$holds" "$T/$page"; then
    echo "$SITE/$page $otherwise: deploy the site first" >&2
    exit 1
  fi
}
installer install.sh v2-linux- "is the one from before Linux"
installer install.sh install.ps1 "is the one from before Windows"
installer install.ps1 v2-windows-amd64.zip "is missing or isn't the Windows installer"
for f in checksums.txt $FILES; do
  curl -fsSL -o "$T/$f" "$SITE/releases/$V/$f" || {
    echo "$f of $V doesn't download from $SITE" >&2
    exit 1
  }
done
(cd "$T" && shasum -a 256 -c checksums.txt >/dev/null) || {
  echo "a file of $V from $SITE doesn't match checksums.txt" >&2
  exit 1
}
echo "$V downloads and checks out on every platform. To make it live, set the server's latest version to $V."
