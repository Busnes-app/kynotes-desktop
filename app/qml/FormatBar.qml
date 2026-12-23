import QtQuick
import com.kysecurity.notes

// Formatting for the block and selection last worked in. Eight buttons fit a 360 px window.
Rectangle {
    id: root
    property var editor
    readonly property var now: editor.current
    readonly property bool text: now !== null && now.b_editable
    height: Math.max(52, Theme.px(44) + 8)
    color: Theme.panel
    Rectangle { y: root.editor.app.narrow ? 0 : parent.height - 1; width: parent.width; height: 1; color: Theme.line }
    Row {
        x: root.editor.app.narrow ? Math.max(0, (parent.width - width) / 2) : 16
        anchors.verticalCenter: parent.verticalCenter
        IconBtn { id: typeBtn; objectName: "blockType"; glyph: root.glyphFor(root.now); label: i18n("Block type"); focusPolicy: Qt.NoFocus; onClicked: types.openAt(typeBtn) }
        IconBtn { glyph: "bold"; label: i18n("Bold"); focusPolicy: Qt.NoFocus; checked: root.text && root.editor.has("bold"); onClicked: root.editor.style("bold") }
        IconBtn { glyph: "italic"; label: i18n("Italic"); focusPolicy: Qt.NoFocus; checked: root.text && root.editor.has("italic"); onClicked: root.editor.style("italic") }
        IconBtn { glyph: "underline"; label: i18n("Underline"); focusPolicy: Qt.NoFocus; checked: root.text && root.editor.has("underline"); onClicked: root.editor.style("underline") }
        IconBtn { glyph: "strikethrough"; label: i18n("Strikethrough"); focusPolicy: Qt.NoFocus; checked: root.text && root.editor.has("strike"); onClicked: root.editor.style("strike") }
        IconBtn { glyph: "code"; label: i18n("Code"); focusPolicy: Qt.NoFocus; checked: root.text && root.editor.has("code"); onClicked: root.editor.style("code") }
        IconBtn { glyph: "link"; label: i18n("Link"); focusPolicy: Qt.NoFocus; checked: root.text && root.editor.has("href"); onClicked: root.editor.link() }
        IconBtn { id: blockBtn; objectName: "blockMenu"; glyph: "plus"; label: i18n("Add or move blocks"); focusPolicy: Qt.NoFocus; onClicked: blocks.openAt(blockBtn) }
    }
    readonly property var kinds: [
        { type: "paragraph", level: 0, glyph: "paragraph", text: i18n("Text") },
        { type: "heading", level: 1, glyph: "heading", text: i18n("Heading 1") },
        { type: "heading", level: 2, glyph: "heading", text: i18n("Heading 2") },
        { type: "heading", level: 3, glyph: "heading", text: i18n("Heading 3") },
        { type: "bulletListItem", level: 0, glyph: "list", text: i18n("Bullet list") },
        { type: "numberedListItem", level: 0, glyph: "list-ordered", text: i18n("Numbered list") },
        { type: "checkListItem", level: 0, glyph: "list-checks", text: i18n("Checklist") },
        { type: "quote", level: 0, glyph: "quote", text: i18n("Quote") },
        { type: "codeBlock", level: 0, glyph: "codeblock", text: i18n("Code block") }
    ]
    function glyphFor(row) {
        const kind = row ? kinds.find(k => k.type === row.b_type) : null
        return kind ? kind.glyph : row && row.b_type === "toggleListItem" ? "toggle" : "paragraph"
    }
    AppMenu {
        id: types
        Repeater {
            model: root.kinds
            AppMenuItem {
                required property var modelData
                text: modelData.text
                glyph: modelData.glyph
                checked: root.now !== null && root.now.b_type === modelData.type && (modelData.level === 0 || root.now.b_level === modelData.level)
                onTriggered: root.editor.setType(modelData.type, modelData.level)
            }
        }
    }
    // now is read when it is this edit's turn: blocks may be moving when the menu is used.
    function on(op) { editor.later(() => { if (now) editor.structure({ op: op, path: now.b_path, end: now.input.cursorPosition }) }) }
    function add(type) { editor.later(() => editor.structure(now ? { op: "insert", path: now.b_path, type: type } : { op: "append", type: type })) }
    AppMenu {
        id: blocks
        AppMenuItem { text: root.now ? i18n("Add text below") : i18n("Add text at the end"); glyph: "plus"; onTriggered: root.add("paragraph") }
        AppMenuItem { text: i18n("Add divider below"); glyph: "divider"; enabled: root.now !== null; onTriggered: root.add("divider") }
        AppMenuItem { text: i18n("Move block up"); glyph: "up"; enabled: root.now !== null; onTriggered: root.on("up") }
        AppMenuItem { text: i18n("Move block down"); glyph: "down"; enabled: root.now !== null; onTriggered: root.on("down") }
        AppMenuItem { text: i18n("Indent"); glyph: "indent"; enabled: root.now !== null; onTriggered: root.on("indent") }
        AppMenuItem { text: i18n("Outdent"); glyph: "outdent"; enabled: root.now !== null && root.now.b_depth > 0; onTriggered: root.on("outdent") }
        AppMenuItem { text: i18n("Remove block"); glyph: "trash"; danger: true; enabled: root.now !== null; onTriggered: root.on("remove") }
    }
}
