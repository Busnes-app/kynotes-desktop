# Window

`src/` holds what QML cannot do: `Core` (the child process), `Theme` (colours and settings),
`BlockModel` (block list that keeps its rows across updates), `SpanHighlighter` (styles on plain
text), `InkItem` (strokes), `InputHold` (typing while blocks move), `Images` (icons and decrypted pictures). `qml/` is everything else;
`Main.qml` holds where the user is and passes itself down as `app`.

- Use this folder's own components (`Txt`, `IconBtn`, `PushBtn`, `Field`, `ListRow`, `Sheet`,
  `AppMenu`) and `Theme` colours. Sizes that follow the text go through `Theme.px()`.
- Read a block's text with `SpanHighlighter.raw()`: `TextEdit.text` turns no-break spaces into
  spaces.
- `BlockRow` sends text only once `loading` is false. Qt sets text during creation, and each of
  those changes would otherwise be saved as an edit.
- `Editor.ask()` shows only the answer to its newest question. `structure()` moves paths: until its
  answer shows, `InputHold` keeps the keyboard's events and plays them back in order. What a button
  does to a block goes through `Editor.later()`, and reads the block's path only then.
- Which account is open, `state.session` says. Names and addresses can be the same for two people.
- Qt's cache of compiled screens stays off (`Setup.cpp`): in a Flatpak it survives an update.
- Whatever keeps something of an account, seen or not, clears it in its own `forget()`, and
  `Main.forget()` calls that. `tests/accounts_test.cpp` looks through every property of the window
  for what a former account left; fill the new part there too.
- A dialog shows only the answer to its newest question (`seq`): by then the page may be another.
- ListView sets `x` on its rows; give a row a margin inside itself.
- User text goes through `i18n`. Messages from the core are English.
- Give a control the test needs an `objectName`.
