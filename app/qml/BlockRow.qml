import QtQuick
import QtQuick.Templates as T
import com.kysecurity.notes

// One block of a page. Text blocks are edited in place; everything else is shown and kept.
Item {
    id: root
    required property string b_path
    required property int b_depth
    required property string b_type
    required property string b_text
    required property var b_spans
    required property bool b_editable
    required property int b_level
    required property bool b_checked
    required property int b_ordinal
    required property string b_language
    required property string b_url
    required property string b_name
    property real side: 0 // margin left and right
    property var editor: null // the Editor, or null to only show the block
    readonly property bool live: editor !== null && editor.canWrite
    readonly property bool textual: b_editable || ["paragraph", "heading", "bulletListItem", "numberedListItem", "checkListItem", "toggleListItem", "quote", "codeBlock"].includes(b_type)
    readonly property bool code: b_type === "codeBlock"
    readonly property bool marked: ["bulletListItem", "numberedListItem", "checkListItem", "toggleListItem"].includes(b_type)
    readonly property real gutter: marked ? (b_type === "checkListItem" ? 40 : 28) : b_type === "quote" ? 16 : 0
    readonly property alias input: edit
    readonly property bool hasItems: (b_spans || []).some(s => s.item)

    implicitHeight: (textual ? (b_type === "checkListItem" ? Math.max(36, edit.y + edit.implicitHeight) : edit.implicitHeight + (code ? 24 : 0)) + (items.visible ? items.height + 2 : 0) : other.height) + (b_type === "heading" ? 18 : 8)

    function focusAt(offset) {
        edit.forceActiveFocus()
        edit.cursorPosition = Math.max(0, Math.min(offset, edit.length))
    }

    Item {
        id: line
        x: root.side + root.b_depth * 24
        width: root.width - root.side - x
        height: root.height
        visible: root.textual

        Rectangle { // code background
            visible: root.code
            width: parent.width
            height: edit.implicitHeight + 24
            radius: 8
            color: Theme.panel
            border.color: Theme.line
        }
        Rectangle { visible: root.b_type === "quote"; width: 3; radius: 1.5; height: edit.implicitHeight; color: Theme.accent }
        Txt {
            visible: root.b_type === "bulletListItem" || root.b_type === "numberedListItem"
            width: root.gutter - 8
            horizontalAlignment: Text.AlignRight
            text: root.b_type === "numberedListItem" ? root.b_ordinal + "." : "•"
            color: Theme.ink
            size: 16
        }
        Glyph { visible: root.b_type === "toggleListItem"; name: "chevron-down"; size: 16; y: 4; x: 4 }
        T.AbstractButton {
            id: check
            visible: root.b_type === "checkListItem"
            x: -4
            width: 44; height: 44
            enabled: root.live
            checked: root.b_checked
            Accessible.role: Accessible.CheckBox
            Accessible.name: root.b_text
            Accessible.checked: root.b_checked
            contentItem: Item {
                Rectangle {
                    anchors.centerIn: parent
                    width: 20; height: 20; radius: 5
                    color: root.b_checked ? Theme.accent : "transparent"
                    border.width: check.visualFocus ? 3 : root.b_checked ? 0 : 2
                    border.color: check.visualFocus ? Theme.inkStrong : Theme.fieldBorder
                    Glyph { visible: root.b_checked; anchors.centerIn: parent; name: "check"; size: 15; colour: Theme.buttonText }
                }
            }
            onClicked: root.editor.later(() => root.editor.apply({ op: "check", path: root.b_path, on: !root.b_checked }))
        }

        TextEdit {
            id: edit
            property string sent // the text the core knows
            property bool loading: true // changes come from the core, not from the user
            x: root.gutter + (root.code ? 12 : 0)
            y: root.code ? 12 : root.b_type === "heading" ? 8 : check.visible ? (44 - Theme.px(20)) / 2 : 0
            width: parent.width - x - (root.code ? 12 : 0)
            readOnly: !root.live || !root.b_editable
            enabled: root.editor !== null
            textFormat: TextEdit.PlainText
            wrapMode: TextEdit.Wrap
            selectByMouse: true
            persistentSelection: true
            color: root.b_type === "checkListItem" && root.b_checked ? Theme.inkMuted : Theme.inkStrong
            selectionColor: Theme.accent
            selectedTextColor: Theme.buttonText
            font.family: root.code ? Theme.mono : Theme.sans
            font.pixelSize: Theme.px(root.b_type === "heading" ? [27, 22, 19, 17, 16, 16][Math.max(1, root.b_level) - 1] : root.code ? 14 : 16)
            font.weight: root.b_type === "heading" ? Font.Bold : Font.Normal
            font.italic: root.b_type === "quote"
            Accessible.role: Accessible.EditableText
            Accessible.name: root.b_type === "heading" ? i18n("Heading") : root.code ? i18n("Code block") : i18n("Text")

            function load() {
                sent = root.b_text
                if (styles.raw() === sent)
                    return
                loading = true
                const at = cursorPosition
                text = sent
                cursorPosition = Math.min(at, length)
                loading = false
            }
            Component.onCompleted: {
                loading = false
                load()
            }
            onTextChanged: {
                if (loading || readOnly)
                    return
                const now = styles.raw()
                if (now === sent)
                    return
                // What changed: old text from..to became more.
                const old = sent
                let from = 0, same = 0
                while (from < Math.min(old.length, now.length) && now[from] === old[from]) from++
                while (same < Math.min(old.length, now.length) - from && now[now.length - 1 - same] === old[old.length - 1 - same]) same++
                const to = old.length - same, more = now.slice(from, now.length - same)
                const back = () => {
                    loading = true
                    text = old
                    cursorPosition = from
                    loading = false
                }
                if (root.editor.waiting) { // the keyboard is held then; this is a paste with the mouse, or another program
                    back()
                    const e = root.editor
                    e.later(() => e.put(root, old, from, to, more))
                    return
                }
                // On-screen keyboards send Enter as text.
                if (!root.code && more === "\n") {
                    back()
                    root.editor.structure({ op: "split", path: root.b_path, start: from, end: to })
                    return
                }
                sent = now
                root.editor.apply({ op: "text", path: root.b_path, text: now })
            }
            onActiveFocusChanged: {
                if (!activeFocus || !root.editor)
                    return
                const e = root.editor
                e.current = root
                if (e.waiting && !e.showing) // tapped while blocks move: what is typed next belongs here
                    e.later(() => { if (root) e.focusBlock(root.b_path, edit.cursorPosition) })
            }
            onCursorRectangleChanged: if (activeFocus && root.editor) root.editor.follow(root)

            Keys.onPressed: event => {
                if (!root.live || !root.b_editable)
                    return
                const e = root.editor, path = root.b_path
                const plain = selectionStart === selectionEnd
                event.accepted = true
                if (event.matches(StandardKey.Undo)) e.undo(false)
                else if (event.matches(StandardKey.Redo) || event.key === Qt.Key_Y && event.modifiers === Qt.ControlModifier) e.undo(true)
                else if (event.matches(StandardKey.Bold)) e.style("bold")
                else if (event.matches(StandardKey.Italic)) e.style("italic")
                else if (event.matches(StandardKey.Underline)) e.style("underline")
                else if (event.key === Qt.Key_K && event.modifiers === Qt.ControlModifier) e.link()
                else if ((event.key === Qt.Key_Return || event.key === Qt.Key_Enter) && event.modifiers === Qt.ControlModifier) e.structure({ op: "insert", path: path, type: "paragraph" })
                else if ((event.key === Qt.Key_Return || event.key === Qt.Key_Enter) && !root.code && !(event.modifiers & Qt.ShiftModifier)) e.structure({ op: "split", path: path, start: selectionStart, end: selectionEnd })
                else if (event.key === Qt.Key_Backspace && plain && cursorPosition === 0 && (length > 0 || e.blocks.count > 1 || root.b_type !== "paragraph")) e.structure({ op: "merge", path: path })
                else if (event.key === Qt.Key_Tab && !event.modifiers && !root.code) e.structure({ op: "indent", path: path, end: cursorPosition })
                else if (event.key === Qt.Key_Backtab) e.structure({ op: "outdent", path: path, end: cursorPosition })
                else if (event.key === Qt.Key_Up && !event.modifiers && cursorRectangle.y < cursorRectangle.height / 2) event.accepted = e.step(-1)
                else if (event.key === Qt.Key_Down && !event.modifiers && cursorRectangle.y + cursorRectangle.height * 1.5 > contentHeight) event.accepted = e.step(1)
                else event.accepted = false
            }
            SpanHighlighter {
                id: styles
                target: edit.textDocument
                spans: root.b_spans || []
                linkColour: Theme.accent
                softColour: Theme.accentSoft
                mono: Theme.mono
            }
            Txt {
                visible: edit.length === 0 && root.live && (edit.activeFocus || root.editor.blocks.count === 1)
                text: root.b_type === "heading" ? i18n("Heading") : root.b_type === "paragraph" ? i18n("Write something") : ""
                font: edit.font
                color: Theme.inkMuted
            }
        }
        Txt {
            id: items
            visible: root.hasItems && root.editor !== null
            x: edit.x
            y: edit.y + edit.implicitHeight + 2
            width: edit.width
            text: i18n("The marked character is a mention or another item this app shows but does not edit.")
            color: Theme.inkMuted
            size: 12
            wrapMode: Text.WordWrap
        }
    }
    onB_textChanged: sync()
    // Also when b_text stays the same: a row keeps its place when blocks move, and its own typing.
    function sync() { if (!edit.loading) edit.load() }

    // Everything that is not text.
    Column {
        id: other
        visible: !root.textual
        x: root.side + root.b_depth * 24
        width: root.width - root.side - x
        spacing: 6
        Rectangle { visible: root.b_type === "divider"; width: parent.width; height: 1; color: Theme.fieldBorder }
        Image {
            id: picture
            property string why // it does not show, in the core's words
            readonly property string file: root.b_type === "image" ? root.b_url.replace("attachment://", "") : ""
            visible: status === Image.Ready
            width: Math.min(parent.width, implicitWidth)
            height: implicitWidth > 0 ? width * implicitHeight / implicitWidth : 0
            asynchronous: true
            cache: false // Core keeps the picture, and drops it with the account
            fillMode: Image.PreserveAspectFit
            Accessible.role: Accessible.Graphic
            Accessible.name: root.b_name
            onFileChanged: fetch()
            Component.onCompleted: fetch()
            function fetch() {
                if (file === "" || root.editor === null)
                    return
                const wanted = file
                why = ""
                Core.call("fileData", { id: root.editor.pageId, file: wanted }, (r, error) => {
                    if (!picture || picture.file !== wanted)
                        return
                    if (error)
                        why = error.message
                    else if (Core.putPicture(wanted, r.data))
                        source = "image://picture/" + wanted
                })
            }
        }
        Rectangle {
            visible: root.b_type !== "divider" && !picture.visible
            width: parent.width
            height: kept.height + 20
            radius: 8
            color: Theme.panel
            border.color: Theme.line
            Column {
                id: kept
                x: 12; y: 10
                width: parent.width - 24
                spacing: 4
                Txt {
                    width: parent.width
                    text: root.b_type === "image" ? (root.b_name !== "" ? root.b_name : i18n("Picture")) : root.b_type === "table" ? i18n("Table") : i18n("“%1” block", root.b_type)
                    font.weight: Font.DemiBold
                    size: 14
                    wrapMode: Text.Wrap
                }
                Txt { visible: text !== ""; width: parent.width; text: root.b_text; wrapMode: Text.Wrap; size: 14; color: Theme.ink }
                Txt { width: parent.width; text: root.b_type === "image" ? picture.why !== "" ? picture.why : i18n("The picture shows once it can be downloaded.") : i18n("Kept as it is. Edit it in the web app."); size: 12; color: Theme.inkMuted; wrapMode: Text.WordWrap }
            }
        }
        TapHandler { onTapped: if (root.editor) root.editor.current = root }
    }
}
