# Compared with KyNotes for Android

Android is the reference. **Done** works here, **partial** says what is missing, **missing** is not
in the app and has no control for it.

| Feature | Linux | Notes |
| --- | --- | --- |
| Self-hosted sign-in with a password | done | in both brands; password stays on the device; Krotri Notes refuses krotri.app addresses here |
| Which server the account belongs to | done | next to its name, in Settings and when its password is asked |
| Krotri sign-in (hosted) | missing | see below |
| QR device pairing | missing | Android pairs a phone from the web app; no Linux design |
| Company sign-in (OIDC) on a self-hosted server | missing | needs the same decision as hosted sign-in |
| Create, rename, delete notebooks | done | the server may ask for the password again |
| Section groups, sections, colours, order | done | |
| Pages: create, rename, move, indent, reorder, delete | done | menus, no dragging |
| Block editor: text, headings, lists, checklist, quote, code, divider | done | |
| Bold, italic, underline, strikethrough, code, links | done | |
| Tables, mentions, callouts and unknown blocks | partial | shown and kept; edited in the web app |
| Pictures in a page | done | attach a file, then "Show in the page" |
| Undo and redo | done | |
| Ink: view, pen, highlighter, eraser, pressure, zoom | done | |
| Offline changes and sync | done | a sync every 30 seconds while open; no background sync |
| Conflicts | done | changes to different things merge; when both changed the text, yours moves to a "(conflicting copy)" page, with your title |
| Search on the device | done | |
| Attachments: add, save, remove | partial | files attached in the web app are listed but do not open, see below |
| Share links: create, copy, list, turn off | done | |
| Open a share link in the app | missing | opens in the browser |
| Colleague keys, safety numbers, verified marks | done | |
| Read and write a notebook shared by a colleague | partial | engine tests only; not tried with two real accounts |
| Invite members, hand a notebook's key to a new device or member | missing | use the web app |
| Colour pairs, light, dark, system | done | |
| Encrypted notes on disk | done | needs a Secret Service |
| App lock (fingerprint or PIN) | missing | use the desktop's lock screen |
| Save a page as text | done | |

## Waiting for a decision: Krotri sign-in

A Krotri Account signs in through a browser, and the browser hands the encryption keys to the
app. On Android a verified web link carries them. Linux has no equal: any program can claim a
custom URL scheme or a loopback port. Until a design is approved, `signin.Hosted` reports that
sign-in is not available, and nothing listens for it. Until then Krotri Notes works with a
self-hosted server or as a demo.

## Known limits

- Messages from the core are English only. The window's texts are ready for translation; there
  are no translations yet.
- An attachment sent by the web app does not open here yet, as in KyNotes for Android. The app says
  so and offers to remove it. Open it in the web app.
- Somebody who can write to this device's data folder can put back an older copy of a sealed note
  or of the key trust. That is not noticed. Changed and foreign records are.
- When the Secret Service does not answer at sign-out, a stored sign-in stays in it. The app says so,
  does not use it again, and deletes it at a later start.
- When neither the Secret Service nor the notes folder can be written at sign-out, nothing on the
  device can prevent the stored sign-in from being read at a later start. The app ends the session on
  the server first, says that the sign-out is not finished and keeps trying while it runs.
- A server that says twice, a day apart, that a notebook is gone is believed, and the notebook is
  erased from this device.
- Pictures in a "(conflicting copy)" belong to the original page and do not show in the copy.
- A conflict another app left open on the server is not resolved here.
