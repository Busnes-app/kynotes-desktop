# Core

`cmd/kynotes-core` speaks JSON lines on stdin and stdout; the packages behind it know nothing of
the window. Network methods are in the `slow` map and run beside each other; the rest answer in
order.

| Package | Owns |
| --- | --- |
| `keyprotocol`, `teamkeys`, `notecrypto` | copies of the server's code, see `docs/PROTOCOL.md` |
| `doc` | a page body: view, edits, text; keeps what it does not know |
| `api` | HTTPS client, TLS floor, no redirects; `NewSelfHosted` checks the address and is the only way to a client |
| `signin` | the `Method` port: `Password` and `Hosted` |
| `account` | Secret Service items and which notes folder belongs to whom |
| `store` | sealed records on disk |
| `engine` | sync, outbox, conflicts, trust, files, share links, demo |
| `realserver` | the test against a real server |

## Rules

- A save that may have arrived is sent again **unchanged, with the same idempotency key**.
- Conflicts merge field by field. When both sides changed the text, the server's text stays and
  this device's becomes a "(conflicting copy)" page, saved before the conflict is closed.
- A key counts only after `openKeyring` checked who sealed it (`teamkeys/authority.go` has the list).
  Trust changes only through `amendTrust`: checked first, then stored, then in force.
- An attachment opens only with the digest in its metadata. Without one it is listed with a
  `problem` and nothing is downloaded.
- The store does not notice an older copy of a record that somebody put back.
- Trust and floors hold only what an accepted key proved. A generation the server merely reports
  lives in `book`, where the next report replaces it.
- Missing is not deleted. A notebook the list leaves out is hidden (`book.Gone`) and erased only
  after two direct answers a day apart (`askAbout`; `docs/PROTOCOL.md` has the answers). A 404 for one
  object changes nothing before the change feed says `deleted`. No error, 401 or 403 ever erases.
- A changed colleague key closes the notebook until the user accepts it. A verified mark belongs
  to one key.
- After a notebook's migration marker, a name that opens without it is a rollback: the notebook
  stops. A name that does not open at all, or only with an older key, is not: a rotation comes
  before the new name. The last name stays and the pages sync.
- An account ends before anything else happens: `close` in `main.go` cancels its calls and waits
  until each is answered, so nothing of it is said or written after the sign-out is answered.
- Who somebody is, the encryption key says that their password opened, with its device ID
  (`account.Relate`). Origin, user ID and name are what a server says. On another key nothing opens:
  the person chooses `mine` or `erase` (`admit` in `main.go`), because the server shows the same
  after a replaced key and after a mix-up.
- While the Secret Service does not answer, its item may be anybody's: a sign-in stays in memory
  and neither writes nor deletes (`Keeper.unseen`).
- Sign-out ends the session on the server, then deletes. When neither the item nor the note about
  it can be written it is `unfinished`: nobody signs in, and `retry` goes on while the app runs. An
  item without its notes folder is not opened.
- Sign-out deletes the session item whatever the last write did, and looks whether it is gone. Until
  it is, the empty file `signed-out` keeps every later start from using it (`account.Forget`, `Load`).
- What leaves the engine's lock is a copy. Return values, not pointers into its maps.
- Refuse before the first upload or save what is certain to fail later: read only, no key, a name
  or file too large. What was typed before a notebook closed is still kept (`record`).
- Paths in edits are `<box>.<index>...`; offsets are UTF-16 units, as Qt counts.
- Unknown JSON goes through `json.RawMessage`; round-trip tests in `doc` prove it.
- The keyring service and item names stay as they are: changing one signs everybody out.
