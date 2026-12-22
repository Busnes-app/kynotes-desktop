#!/bin/sh
# Validates the desktop file and the metainfo, and checks what phones and stores read from them.
set -eu
desktop-file-validate "$1"
appstreamcli validate --no-net --pedantic "$2"
grep -qx 'X-Purism-FormFactor=Workstation;Mobile;' "$1"
grep -q '<display_length compare="ge">360</display_length>' "$2"
for control in pointing keyboard touch; do grep -q "<control>$control</control>" "$2"; done
grep -q "<release version=\"$3\"" "$2" || { echo "metainfo has no release $3"; exit 1; }
