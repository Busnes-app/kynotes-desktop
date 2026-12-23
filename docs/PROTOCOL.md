# Protocol code and its drift check

KyNotes-server owns the wire formats. This app copies the server's client-side Go code and vectors
instead of writing its own.

| Here | From KyNotes-server | Changed |
| --- | --- | --- |
| `core/internal/teamkeys` | `internal/teamkeys` | import paths |
| `core/internal/keyprotocol/protocol.go` | `internal/keyprotocol` | import paths |
| `core/internal/notecrypto/notecrypto.go`, `notecrypto_test.go` | `internal/notecrypto` | import paths; `TestNotLinkedIntoServer` removed, it checks the server's own binary; the script compares the rest |
| `core/testdata/protocol/*.json` | `testdata/protocol` | nothing: byte for byte |
| `openKeyring` in `core/internal/engine/trust.go` | `cmd/kynotes-mcp/trust.go`, itself a port of `web/src/keyring.ts` | in-memory identity only |

Copied at server commit `346d6ab`. Both repositories are MIT.

This app's own files, which define no format:

- `core/internal/notecrypto/raw.go`: entry points that keep unknown JSON fields, and the rule that an
  attachment opens only with the digest its metadata names.
- `core/internal/keyprotocol/ids.go`: which IDs are well formed.
- `core/internal/teamkeys/authority.go`: what an opened key envelope does not prove, and what its
  caller has to check.

## Attachments

The metadata of an attachment carries `ciphertextDigest`, the SHA-256 of the encrypted bytes. This
app writes it and opens an attachment only with it, as KyNotes for Android does. A file without it
is listed, but does not open here yet.

## When the server changes

```sh
scripts/check-protocol.sh ~/git/KyNotes-server
```

It fails when a copied file differs from the server's `origin/HEAD`. Copy the server's file again,
rewrite the import path, and run the tests. Never edit a copy or a vector to make a test pass.
