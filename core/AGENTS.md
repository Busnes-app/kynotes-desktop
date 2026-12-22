# Core

`cmd/kynotes-core` speaks JSON lines on stdin and stdout; the packages behind it know nothing of
the window. Network methods are in the `slow` map and run beside each other; the rest answer in
order.

| Package | Owns |
| --- | --- |
| `keyprotocol`, `teamkeys`, `notecrypto` | copies of the server's code, see `docs/PROTOCOL.md` |
| `doc` | a page body: view, edits, text; keeps what it does not know |
| `api` | HTTPS client, TLS floor, no redirects |
| `signin` | the `Method` port: `Password` and `Hosted`; `SelfHosted` checks a typed address |
| `account` | Secret Service items and which notes folder belongs to whom |
| `store` | sealed records on disk |
| `engine` | sync, outbox, conflicts, trust, files, share links, demo |
| `realserver` | the test against a real server |

## Rules

- A save that may have arrived is sent again **unchanged, with the same idempotency key**.
- Conflicts merge field by field. When both sides changed the text, the server's text stays and
  this device's becomes a "(conflicting copy)" page, saved before the conflict is closed.
- A changed colleague key closes the notebook until the user accepts it. A verified mark belongs
  to one key.
- Paths in edits are `<box>.<index>...`; offsets are UTF-16 units, as Qt counts.
- Unknown JSON goes through `json.RawMessage`; round-trip tests in `doc` prove it.
- The keyring service and item names stay as they are: changing one signs everybody out.
