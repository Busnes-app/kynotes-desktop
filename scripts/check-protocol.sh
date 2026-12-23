#!/bin/bash
# Compares the copied protocol code and vectors with a KyNotes-server checkout (docs/PROTOCOL.md).
set -euo pipefail
server=${1:?usage: check-protocol.sh <KyNotes-server checkout> [revision]}
rev=${2:-origin/HEAD}
cd "$(dirname "$0")/../core"
bad=0
# shellcheck disable=SC2329 # called by name, see the last call of same
without_binary_test() { # and without the empty line before it
  sed -e '/^\t"os\/exec"$/d' -e '/^\/\/ Content keys never reach the server/,/^}$/d' | sed -e :a -e '/^\n*$/{$d;N;ba' -e '}'
}
same() { # <server path> <file here> [filter for the server's file]
  if ! diff -q <(git -C "$server" show "$rev:$1" | sed 's#Busnes-app/kynotes-server/internal#Busnes-app/kynotes-desktop/core/internal#' | "${3:-cat}") "$2" >/dev/null; then
    echo "differs: $2 ($1)"; bad=1
  fi
}
for f in $(git -C "$server" ls-tree --name-only "$rev" testdata/protocol/); do same "$f" "$f"; done
for f in $(git -C "$server" ls-tree --name-only "$rev" internal/teamkeys/); do same "$f" "$f"; done
same internal/keyprotocol/protocol.go internal/keyprotocol/protocol.go
same internal/notecrypto/notecrypto.go internal/notecrypto/notecrypto.go
# The server's test of its own binary has no place here. Everything else in that file must be the same.
same internal/notecrypto/notecrypto_test.go internal/notecrypto/notecrypto_test.go without_binary_test
[ $bad = 0 ] && echo "protocol copies match $rev"
exit $bad
