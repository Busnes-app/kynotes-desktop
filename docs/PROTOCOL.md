# Protocol code and its drift check

KyNotes-server owns the wire formats. This app copies the server's client-side Go code and vectors
instead of writing its own.

| Here | From KyNotes-server | Changed |
| --- | --- | --- |
| `core/internal/teamkeys` | `internal/teamkeys` | import paths |
| `core/internal/keyprotocol/protocol.go` | `internal/keyprotocol` | import paths |
| `core/internal/notecrypto/notecrypto.go`, `notecrypto_test.go` | `internal/notecrypto` | import paths; `TestNotLinkedIntoServer` removed, it checks the server's own binary |
| `core/testdata/protocol/*.json` | `testdata/protocol` | nothing: byte for byte |
| `openKeyring` in `core/internal/engine/trust.go` | `cmd/kynotes-mcp/trust.go`, itself a port of `web/src/keyring.ts` | in-memory identity only |

Copied at server commit `346d6ab`. Both repositories are MIT.

`core/internal/notecrypto/raw.go` and `core/internal/keyprotocol/ids.go` are this app's own. They
add entry points that keep unknown JSON fields; they define no format.

## When the server changes

```sh
scripts/check-protocol.sh ~/git/KyNotes-server
```

It fails when a copied file differs from the server's `origin/HEAD`. Copy the server's file again,
rewrite the import path, and run the tests. Never edit a copy or a vector to make a test pass.
