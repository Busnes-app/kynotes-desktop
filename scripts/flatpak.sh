#!/bin/sh
# Builds the Flatpak bundle: scripts/flatpak.sh <ky|krotri> <file.flatpak> [krotri domain]
# Uses the flatpak-builder on PATH, or org.flatpak.Builder. Work files stay in FLATPAK_WORK
# (default ~/.cache/kynotes-flatpak), so a second build is quick.
set -eu
brand=$1 out=$(realpath -m "$2") domain=${3:-krotri.app}
root=$(cd "$(dirname "$0")/.." && pwd)
work=${FLATPAK_WORK:-$HOME/.cache/kynotes-flatpak}
case $brand in ky | krotri) ;; *) echo "brand must be ky or krotri" >&2; exit 2 ;; esac
mkdir -p "$work" "$(dirname "$out")"
manifest=$work/$brand.yaml
sed -e "s|-DKY_BRAND=ky .*|-DKY_BRAND=$brand\n      - -DKROTRI_DOMAIN=$domain|" -e "s|path: \.\./\.\.|path: $root|" \
  -e "s|- go-sources.json|- $root/packaging/flatpak/go-sources.json|" \
  "$root/packaging/flatpak/com.kysecurity.notes.yaml" >"$manifest"
grep -q -- "-DKY_BRAND=$brand\$" "$manifest"
if command -v flatpak-builder >/dev/null; then
  builder=flatpak-builder
else
  install=${FLATPAK_USER_DIR:-$HOME/.local/share/flatpak}
  builder="flatpak run --filesystem=$root --filesystem=$work --filesystem=$install --env=FLATPAK_USER_DIR=$install --command=flatpak-builder org.flatpak.Builder" # its default command resets FLATPAK_USER_DIR
fi
# shellcheck disable=SC2086 # the command is words
$builder --user --force-clean --disable-rofiles-fuse --jobs="${JOBS:-6}" --state-dir="$work/state" --repo="$work/repo-$brand" "$work/build-$brand" "$manifest"
"$root/scripts/check-core.sh" "$work/build-$brand/files/bin/kynotes-core"
flatpak build-bundle --runtime-repo=https://dl.flathub.org/repo/flathub.flatpakrepo "$work/repo-$brand" "$out" com.kysecurity.notes
sha256sum "$out"
