#!/bin/bash
# Compares the copied protocol code and vectors with a KyNotes-server checkout (docs/PROTOCOL.md).
set -euo pipefail
server=${1:?usage: check-protocol.sh <KyNotes-server checkout> [revision]}
rev=${2:-origin/HEAD}
cd "$(dirname "$0")/../core"
bad=0
same() { # <server path> <file here>
  if ! diff -q <(git -C "$server" show "$rev:$1" | sed 's#Busnes-app/kynotes-server/internal#Busnes-app/kynotes-desktop/core/internal#') "$2" >/dev/null; then
    echo "differs: $2 ($1)"; bad=1
  fi
}
for f in $(git -C "$server" ls-tree --name-only "$rev" testdata/protocol/); do same "$f" "$f"; done
for f in $(git -C "$server" ls-tree --name-only "$rev" internal/teamkeys/); do same "$f" "$f"; done
same internal/keyprotocol/protocol.go internal/keyprotocol/protocol.go
same internal/notecrypto/notecrypto.go internal/notecrypto/notecrypto.go
[ $bad = 0 ] && echo "protocol copies match $rev"
exit $bad
