# KyNotes desktop

Native Linux client for KyNotes-server: one Qt 6 / Kirigami window (`app/`) over a Go core
(`core/`) that runs as a child process. It ships as KyNotes (`ky`) and Krotri Notes (`krotri`).
Before editing a file, read each `AGENTS.md` between here and it.

## Contracts

- **The core decides, the window shows.** Keys, sessions, sync, merging and page edits live in
  `core/`. The window calls methods and draws the answers; `core/cmd/kynotes-core/main.go` is
  the list of methods.
- **Looking is not editing.** Opening a page must send nothing. The window test checks it.
- **Nothing is lost.** An edit is on disk before it is sent, and stays until the server has it or
  the user discards it. A page keeps every block, field and ink stroke this app does not know.
- **Wire formats belong to KyNotes-server.** `docs/PROTOCOL.md` says which files are copies and
  how to check them. Change the server first; then copy.
- **Secrets live in the Secret Service**, service `com.kysecurity.notes`. Without one, session
  and notes stay in memory and the window says so. A sign-out that cannot delete its item there
  says so and leaves the empty file `signed-out`; that item is never used again. If the file cannot
  be written either, the sign-out is unfinished: the window says so, and nobody signs in until it is
  done. Notes on disk are sealed; an older copy put back by somebody who can write there is not
  noticed.
- **An account is its encryption key**, not its name, user ID or server. On another key the old notes
  stay closed until the person says whether they are theirs.
- **Missing is not deleted.** Notes go from the device only at sign-out, by the user's choice, or
  after the server said twice, a day apart, that a notebook is gone. An outage, a suspended
  organisation or an ended session never erases.
- **Plain HTTP exists only for tests**, behind the Go tag `kynotes_loopback` and the CMake option
  `KYNOTES_LOOPBACK`. CMake takes the option only in a `Debug` build of the ky brand, never for a
  Flatpak. `scripts/check-core.sh` keeps a core with the tag from being installed or bundled.
- **Hosted Krotri sign-in has no approved Linux design.** The krotri build says it is not
  available. It needs an owner decision before any code (`docs/PARITY.md`).
- **Both brands sign in to self-hosted servers.** In a krotri build that is the second choice,
  after Krotri Account. `api.NewSelfHosted`, the only way to a client, refuses krotri.app and every
  name under it there, before a password can be typed or anything is sent. The window shows the
  account's server next to its name, and with every question for its password.
- **Brand is a build input** (`KY_BRAND`). Names come from `packaging/brand/*.json`, copies of
  ky-ui's brand files; colours in `app/src/Theme.cpp` are copies of its `themes.js`. The
  application ID, binary names, D-Bus name, keyring service and data folder stay the same in
  both brands.
- **One window for every size.** Everything works at 360x720 by touch: targets of 44 px, no
  function behind hover or right click.
- A control that cannot work is not shown.

## Verification

`docs/TESTING.md` has the commands. Before hand-back: both brands build without warnings, `ctest`
passes in each, `scripts/check-protocol.sh` passes, and you have looked at new screenshots of any
screen you changed. A change to sign-in, sync or files also needs the real-server test.

## Keep in step

- The version: `CMakeLists.txt` and a release entry in the metainfo (`ctest -R metadata`).
- `core/go.mod` and `packaging/flatpak/go-sources.json` (`scripts/go-flatpak-sources.py`).
- `CHANGELOG.md` for changes a user notices; `docs/PARITY.md` when a feature lands.

## Index

- `core/AGENTS.md`: the engine's rules for edits, conflicts and trust.
- `app/AGENTS.md`: QML and C++ conventions of the window.
