# KyNotes Desktop

Linux client for [KyNotes](https://github.com/Busnes-app/KyNotes-server): end-to-end encrypted
notebooks on the desktop and on Linux phones, part of the [busnes.app](https://busnes.app) suite.
The same source builds **KyNotes**, for a server you run, and **Krotri Notes**, for krotri.app or a server you run.

This is pre-release software. No version has been published yet.

## What it does

- Notebooks, sections, section groups and pages, with a block editor.
- Works offline. Changes are kept on the device and sent when the server is back. If two devices
  change the same text, both versions are kept.
- Search on the device, encrypted attachments, encrypted share links, ink by pen, finger or mouse.
- Keys and session in the Secret Service (KWallet, GNOME Keyring). Without one, nothing of
  the account is written to disk and the app says so.

Both apps sign in to a KyNotes server you run, with a password. **Krotri Notes cannot sign in with
a Krotri Account yet**: how the encryption keys reach a Linux app from there is not decided. Both
offer an offline demo. [docs/PARITY.md](docs/PARITY.md) compares it with the Android app.

## Build

As a Flatpak, with `flatpak` and `flatpak-builder` (or `org.flatpak.Builder`):

```sh
flatpak install --user flathub org.kde.Sdk//6.11 org.kde.Platform//6.11 org.freedesktop.Sdk.Extension.golang//25.08
scripts/flatpak.sh ky kynotes.flatpak        # or: krotri krotri-notes.flatpak
flatpak install --user kynotes.flatpak
```

From source, with Qt 6.8, KDE Frameworks 6 (Kirigami, I18n, DBusAddons) and Go 1.27:

```sh
cmake -B build -G Ninja -DKY_BRAND=ky
cmake --build build && ctest --test-dir build
build/bin/kynotes
```

[docs/TESTING.md](docs/TESTING.md) covers the tests and the screenshots.

## Licence

MIT, see [LICENSE](LICENSE). Space Grotesk is under the SIL Open Font License (`app/fonts/OFL.txt`),
the icons are from Lucide (`app/icons/LICENSE.md`).
