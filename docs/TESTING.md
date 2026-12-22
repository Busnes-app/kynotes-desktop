# Testing

```sh
ctest --test-dir build --output-on-failure   # everything below but the real server
```

| Test | What it covers |
| --- | --- |
| `core` | server vectors, page round trips, storage, keyring, TLS floor, order keys, demo |
| `core-loopback` | the engine against a fake server: lost answers, conflicts, key changes, rollback |
| `window` | the real window over the demo, off screen: typing, drawing, search, three sizes, touch targets |
| `metadata` | desktop file, metainfo, phone support, version |

`qmllint`: `cmake --build build --target kynotesapp_qmllint`. It reports `i18n` as unqualified
because Ki18n sets it on the engine; other warnings need a fix or a reason.

## Real server

Build a server from its repository, then point the test at it. The test starts it on a free
loopback port with push relays off, data in a temporary folder and made-up accounts, and removes
all of it at the end. Without the variable the test is skipped.

```sh
(cd ../KyNotes-server && go build -o /tmp/kynotes-server ./cmd/kynotes-server)
cd core && KYNOTES_SERVER_BIN=/tmp/kynotes-server go test -count=1 -v -tags kynotes_loopback ./internal/realserver
```

Set `KYNOTES_WINDOW_TEST` to the `bin/window_test` of a build with `-DKYNOTES_LOOPBACK=ON` to have the
window sign in to the same server and write a page as well.

To use the window with such a server, build it with `-DKYNOTES_LOOPBACK=ON` and sign in to
`http://127.0.0.1:<port>`. CMake refuses that option for the krotri brand.

## Screenshots

```sh
cd build && KYNOTES_SCREENS=$PWD/screens QT_QPA_PLATFORM=offscreen QT_QUICK_BACKEND=software bin/window_test
```

Writes `notes-<desktop|phone|landscape>-<screen>-<light|dark>.png` at 1280x800, 360x720 and
720x360.
