# Changelog

## Unreleased

First version, 0.1.0.

- Linux app for the desktop and Linux phones, as KyNotes and as Krotri Notes.
- Sign in to a KyNotes server with a password, in both apps. Krotri Notes offers it as "Use a
  self-hosted server" and does not take krotri.app addresses there. Signing in with a Krotri
  Account is not available yet.
- The server of the account shows next to its name.
- Signing out says so when the password store did not delete the sign-in. The app then does not use it
  again, and deletes it once the store answers. If the app cannot write that down either, it says that
  the sign-out is not finished, keeps trying, and takes no new sign-in until it is.
- When a sign-in brings another encryption key than the notes on the device belong to, the app asks
  whose account it is before it opens or erases anything.
- A notebook that is missing on the server is hidden. It is erased from the device only after the
  server confirmed it twice, a day apart, and never while it has changes that were not sent.
- What you type, delete or paste while a block is being added or moved is kept.
- Signing out also clears a link or text copied from the app from the clipboard.
- A notebook whose current key this device does not have is read only, and says so.
- An offline demo.
- Notebooks, sections, section groups and pages, with a block editor and ink.
- A file attached in the web app is listed, but does not open here yet.
- Offline changes, sync, and a copy of your text when two devices change the same page.
- Search on the device, attachments, share links, colleague keys with safety numbers.
