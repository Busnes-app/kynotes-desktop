# Testing

```sh
ctest --test-dir build --output-on-failure   # everything below but the real server
```

| Test | What it covers |
| --- | --- |
| `core` | server vectors, page round trips, storage, keyring, TLS floor, order keys, demo |
| `core-build-tags` | the core that gets installed was built without the tag that allows plain HTTP |
| `core-loopback` | the engine against a fake server: lost answers, conflicts, key changes, rollback, refusals before anything is sent; sign-out while calls are open |
| `window` | the real window over the demo, off screen: typing, drawing, search, three sizes, touch targets |
| `accounts` | the window over a core of the test's own: account A in every part of it, sign out, account B, answers that come late; nothing of A may be left; a file that does not open says why |
| `metadata` | desktop file, metainfo, phone support, version |
| `no-loopback-in-krotri` | CMake refuses plain HTTP in a krotri build |

`qmllint`: `cmake --build build --target kynotesapp_qmllint`. It reports `i18n` as unqualified
because Ki18n sets it on the engine; other warnings need a fix or a reason.

## Real server

Build a server from its repository, then point the test at it. The test starts it on a free
loopback port with push relays off, data in a private folder under `~/.cache` and made-up accounts,
and removes all of it at the end. It refuses a folder that other users can write to. Without the variable the test is skipped.

```sh
(cd ../KyNotes-server && go build -o ~/.cache/kynotes-server-test ./cmd/kynotes-server)
cd core && KYNOTES_SERVER_BIN=~/.cache/kynotes-server-test go test -count=1 -v -tags kynotes_loopback ./internal/realserver
```

Everything runs twice, side by side, each time with its own server:

- `ky`: a core with the `kynotes_loopback` tag, over plain HTTP.
- `krotri`: a core built as it is released, without the tag. It gets HTTPS from a small proxy in the
  test, whose certificate comes from a throwaway authority named in `SSL_CERT_FILE` for these
  processes only. It also proves that this core refuses plain HTTP, an unknown certificate and
  krotri.app addresses.

To have the window sign in, write a page and sign out as well, set `KYNOTES_WINDOW_TEST` to the
`bin/window_test` of a ky build with `-DKYNOTES_LOOPBACK=ON`, and `KYNOTES_WINDOW_TEST_KROTRI` to
that of a plain krotri build.

To use the window with such a server, build it with `-DKYNOTES_LOOPBACK=ON` and sign in to
`http://127.0.0.1:<port>`. CMake refuses that option for the krotri brand.

## Screenshots

```sh
cd build && KYNOTES_SCREENS=$PWD/screens QT_QPA_PLATFORM=offscreen QT_QUICK_BACKEND=software bin/window_test
```

Writes `notes-<desktop|phone|landscape>-<screen>-<light|dark>.png` at 1280x800, 360x720 and
720x360. The real-server test writes the signed-in ones with the same variable, in a folder for
each brand.
