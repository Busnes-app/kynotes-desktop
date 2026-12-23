#!/bin/sh
# Fails unless the file is a kynotes-core built without the tag that allows plain HTTP:
# scripts/check-core.sh <kynotes-core>
# The Go linker writes the package and its build tags into every program as plain text, also when it is stripped.
set -eu
if ! grep -aq "github.com/Busnes-app/kynotes-desktop/core/cmd/kynotes-core" "$1"; then
  echo "$1 is not a kynotes-core" >&2
  exit 1
fi
if grep -aq kynotes_loopback "$1"; then
  echo "$1 was built with KYNOTES_LOOPBACK, which is for tests: it is not installed or shipped" >&2
  exit 1
fi
