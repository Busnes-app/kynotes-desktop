import QtQuick
import QtQuick.Controls.Basic as C
import com.kysecurity.notes

Rectangle {
    id: root
    property var app
    property string pageId
    property var page: null
    property alias blocks: blockModel
    property Item current: null // the BlockRow last worked in
    property bool drawing: false
    property int seq: 0 // only the answer to the newest question is shown
    property bool waiting: false // for the answer to structure(): blocks are moving, the keyboard is held
    property bool expecting: false // a new page is on its way, and its title will take the keyboard
    property bool showing: false // an answer: the cursor moves by itself
    property int since: 0 // answers to questions up to this one are about another page
    property var aim: null // where the newest answer that was not shown wanted the cursor
    property bool naming: false // put the cursor in the title once the page is here
    readonly property bool canWrite: page !== null && page.canWrite
    readonly property bool formatting: canWrite && !drawing
    color: Theme.panel

    BlockModel { id: blockModel }
    // Let go only after the page shows the answer.
    InputHold { id: hold; holding: false }
    function settle() { hold.holding = waiting || expecting }
    onWaitingChanged: if (waiting) settle()
    onExpectingChanged: if (expecting) settle()

    // The page closes once what was typed on it is on it.
    function clear() {
        if (waiting)
            hold.later(clearNow)
        else
            clearNow()
    }
    function clearNow() {
        saveTitle()
        seq++
        pageId = ""
        page = null
        current = null
        aim = null
        drawing = waiting = naming = expecting = false
        title.text = ""
        blockModel.replace([])
        settle()
    }
    function forget() {
        hold.clear()
        waiting = false
        titleTimer.stop()
        title.dirty = false // there is no account left to save it to
        clear()
        menu.close()
        for (const sheet of [files, share, links])
            sheet.forget()
    }
    function load(id, toName) {
        const fresh = id !== pageId
        if (waiting) {
            if (fresh)
                hold.later(() => load(id, toName))
            return // or the answer on its way shows the same page
        }
        if (fresh) {
            aim = null
            since = seq
            if (toName !== true)
                expecting = false
            saveTitle()
            current = null
            page = null // read-only until the new page is here
            pageId = id
            naming = toName === true
        }
        ask("openPage", { id: id })
    }
    // The first look at a page just opened, whichever question brought it.
    function arrived() {
        drawing = page.view.strokes.length > 0
        list.contentY = list.originY
        if (naming) {
            title.forceActiveFocus()
            expecting = false
        } else
            root.forceActiveFocus() // not a cursor left from the page before
        naming = false
    }
    function ask(method, params) {
        const mine = ++seq
        Core.call(method, params, (p, error) => {
            const last = mine === seq
            if (error) {
                if (error.code !== "gone" || method !== "openPage")
                    app.fail(error)
                if (method !== "openPage" && pageId !== "") {
                    ask("openPage", { id: pageId }) // show what the page really holds
                } else if (last) { // no page to type on
                    hold.clear()
                    waiting = expecting = false
                    settle()
                    if (error.code === "gone")
                        app.closePage()
                }
                return
            }
            if (p.focus && p.focus.path && mine > since)
                aim = p.focus
            if (!last)
                return
            const first = page === null
            show(p)
            if (first)
                arrived()
            waiting = false
            settle()
        })
    }
    function show(p) {
        showing = true
        const canvas = p.view
        page = p
        if (!title.dirty && title.text !== p.title)
            title.text = p.title
        blockModel.replace(canvas.blocks)
        for (let i = 0; i < blockModel.count; i++) {
            const row = list.itemAtIndex(i)
            if (row)
                row.sync()
        }
        if (aim)
            focusBlock(aim.path, aim.offset)
        aim = null
        showing = false
    }
    // A change to a block's text that did not come from the keyboard while blocks were moving: old
    // is the text it was made in, from..to what it replaced. The block may be split now, or joined to
    // the one above, where the cursor is.
    function put(item, old, from, to, text) {
        const at = current ? blockModel.find(current.b_path) : 0
        for (const row of [item ? blockModel.find(item.b_path) : -1, at, at - 1, at + 1]) {
            const now = blockModel.get(row).text
            if (now === undefined || !blockModel.get(row).editable)
                continue
            const shift = old.startsWith(now) ? 0 : now.length - old.length
            const joined = now.endsWith(old), tail = old.endsWith(now)
            if (shift !== 0 && !joined && !tail || from + shift < 0 || to + shift > now.length)
                continue
            focusBlock(blockModel.get(row).path, from + shift)
            const input = list.itemAtIndex(row).input
            input.select(from + shift, to + shift)
            input.remove(from + shift, to + shift)
            input.insert(from + shift, text)
            return
        }
        app.say(i18n("The page changed at that moment. Do that once more."))
    }
    function focusBlock(path, offset) {
        const row = blockModel.find(path)
        if (row < 0)
            return
        list.forceLayout()
        list.positionViewAtIndex(row, ListView.Contain)
        const item = list.itemAtIndex(row)
        if (item)
            item.focusAt(offset)
    }

    // Edits. apply() is for typing and never waits. structure() moves blocks about; until they are in
    // their new places nothing can name one, so buttons say what they do through later().
    function apply(edit) { ask("edit", { id: pageId, edit: edit }) }
    function structure(edit) {
        if (waiting) {
            later(() => structure(edit))
            return
        }
        waiting = true
        apply(edit)
    }
    function later(step) { hold.later(step) }
    function undo(redo) { later(() => ask(redo ? "redo" : "undo", { id: pageId })) }
    function selected() {
        if (!current || !current.b_editable) {
            app.say(i18n("Tap the text you want to format first."))
            return null
        }
        const input = current.input
        if (input.selectionStart === input.selectionEnd)
            input.selectWord()
        if (input.selectionStart === input.selectionEnd) {
            app.say(i18n("Select some text first."))
            return null
        }
        return { path: current.b_path, start: input.selectionStart, end: input.selectionEnd }
    }
    function has(style) {
        if (!current || !current.b_spans)
            return false
        const at = current.input.selectionStart, end = Math.max(at + 1, current.input.selectionEnd)
        return current.b_spans.some(s => s[style] && s.start <= at && s.end >= Math.min(end, current.input.length))
    }
    function style(name) {
        later(() => {
            const s = selected()
            if (s)
                apply({ op: "style", path: s.path, start: s.start, end: s.end, style: name, on: !has(name) })
        })
    }
    function link() {
        later(() => {
            const s = selected()
            if (s)
                links.ask(s, has("href") ? current.b_spans.find(x => x.href && x.start <= s.start).href : "")
        })
    }
    function setType(type, level) {
        later(() => {
            if (current && current.b_editable)
                structure({ op: "type", path: current.b_path, type: type, level: level || 0 })
            else
                structure({ op: "append", type: type, level: level || 0 })
        })
    }
    function step(delta) {
        for (let row = blockModel.find(current.b_path) + delta; row >= 0 && row < blockModel.count; row += delta) {
            if (blockModel.get(row).editable) {
                focusBlock(blockModel.get(row).path, delta < 0 ? 1e9 : 0)
                return true
            }
        }
        if (delta < 0) {
            title.forceActiveFocus()
            return true
        }
        return false
    }
    // Keeps the cursor in sight, also when the on-screen keyboard opens.
    function follow(row) {
        const r = row.input.cursorRectangle
        const top = row.input.mapToItem(list.contentItem, r.x, r.y).y
        if (top - 12 < list.contentY)
            list.contentY = Math.max(list.originY, top - 12)
        else if (top + r.height + 12 > list.contentY + list.height)
            list.contentY = top + r.height + 12 - list.height
    }
    function saveTitle() {
        if (!title.dirty || pageId === "")
            return
        title.dirty = false
        titleTimer.stop()
        app.ask("rename", { id: pageId, name: title.text }, () => app.refresh())
    }

    // Also when nothing has the focus, as while drawing.
    Shortcut { sequences: [StandardKey.Undo]; enabled: root.visible && root.canWrite && root.page.canUndo; onActivated: root.undo(false) }
    Shortcut { sequences: [StandardKey.Redo]; enabled: root.visible && root.canWrite && root.page.canRedo; onActivated: root.undo(true) }

    Item {
        id: head
        width: parent.width
        height: 60
        visible: root.pageId !== ""
        IconBtn { id: backBtn; objectName: "editorBack"; visible: !root.app.wide; x: 4; anchors.verticalCenter: parent.verticalCenter; glyph: "back"; label: i18n("Pages"); onClicked: { root.saveTitle(); root.app.narrow ? root.app.pane = "pages" : root.app.pane = root.app.pane === "nav" ? "pages" : "nav" } }
        Txt {
            x: backBtn.visible ? backBtn.width + 8 : 24
            width: Math.max(0, tools.x - x - 4)
            anchors.verticalCenter: parent.verticalCenter
            size: 13
            color: root.page && root.page.problem ? Theme.danger : Theme.inkMuted
            elide: Text.ElideRight
            text: !root.page ? "" : root.page.problem ? i18n("Not saved on the server") : root.app.info.demo ? i18n("Demo") : root.page.pending ? (root.app.status.online ? i18n("Saving…") : i18n("Saved on this device")) : i18n("Saved")
        }
        Row {
            id: tools
            anchors.right: parent.right
            anchors.rightMargin: 4
            anchors.verticalCenter: parent.verticalCenter
            IconBtn { objectName: "undo"; visible: root.canWrite; enabled: root.page !== null && root.page.canUndo; glyph: "undo"; label: i18n("Undo"); onClicked: root.undo(false) }
            IconBtn { visible: root.canWrite; enabled: root.page !== null && root.page.canRedo; glyph: "redo"; label: i18n("Redo"); onClicked: root.undo(true) }
            IconBtn {
                objectName: "drawToggle"
                visible: root.canWrite || root.page !== null && root.page.view.strokes.length > 0
                glyph: root.drawing ? "type" : "draw"
                label: root.drawing ? i18n("Edit text") : i18n("Draw")
                onClicked: { root.drawing = !root.drawing; root.forceActiveFocus() }
            }
            IconBtn { id: moreBtn; objectName: "pageMenu"; glyph: "more"; label: i18n("Page options"); onClicked: menu.openAt(moreBtn) }
        }
        Rectangle { anchors.bottom: parent.bottom; width: parent.width; height: 1; color: Theme.line }
    }

    FormatBar {
        id: bar
        editor: root
        visible: root.formatting && root.pageId !== ""
        width: parent.width
        y: root.app.narrow ? parent.height - height : head.height
    }

    ListView {
        id: list
        objectName: "blockList"
        readonly property real side: Math.max(root.app.narrow ? 16 : 24, (width - Theme.px(760)) / 2)
        anchors.top: parent.top
        anchors.bottom: parent.bottom
        anchors.topMargin: head.height + (bar.visible && !root.app.narrow ? bar.height : 0)
        anchors.bottomMargin: bar.visible && root.app.narrow ? bar.height : 0
        width: parent.width
        visible: root.pageId !== "" && !root.drawing
        clip: true
        cacheBuffer: 2000
        currentIndex: -1 // a current row would take the focus from the title
        keyNavigationEnabled: false
        boundsBehavior: Flickable.StopAtBounds
        // The keyboard shortens the list; keep what is being typed above it.
        onHeightChanged: if (root.current && root.current.input.activeFocus) root.follow(root.current)
        C.ScrollBar.vertical: C.ScrollBar { visible: list.contentHeight > list.height && !root.app.narrow }
        model: blockModel
        header: Column {
            width: list.width
            topPadding: 14
            bottomPadding: 14
            leftPadding: list.side
            rightPadding: list.side
            spacing: 12
            Item {
                id: titleSlot
                width: list.width - 2 * list.side
                height: title.height
                Component.onCompleted: title.parent = titleSlot
                Component.onDestruction: title.parent = root
            }
            Notice {
                width: list.width - 2 * list.side
                visible: root.page !== null && root.page.view.readOnly !== ""
                text: root.page ? root.page.view.readOnly : ""
            }
            Notice {
                width: list.width - 2 * list.side
                visible: root.page !== null && root.page.problem !== ""
                tone: "danger"
                text: root.page ? root.page.problem : ""
                PushBtn { text: i18n("Copy text"); glyph: "copy"; onClicked: root.copyText() }
                PushBtn {
                    text: i18n("Discard change"); kind: "danger"
                    onClicked: root.app.confirm.ask({ title: i18n("Discard this change?"), message: i18n("The page goes back to what the server has. If it was never on the server, it is gone."), action: i18n("Discard"),
                        done: () => root.app.ask("discard", { id: root.pageId }, () => { root.load(root.pageId); root.app.refresh() }) })
                }
            }
        }
        delegate: BlockRow {
            width: list.width
            side: list.side
            editor: root
        }
        footer: Item {
            width: list.width
            height: Math.max(120, list.height * 0.4)
            TapHandler {
                enabled: root.canWrite
                onTapped: root.later(() => {
                    const last = blockModel.get(blockModel.count - 1)
                    if (last.editable && last.type === "paragraph")
                        root.focusBlock(last.path, 1e9)
                    else
                        root.structure({ op: "append", type: "paragraph" })
                })
            }
        }
    }

    // Lives in the list's header; kept here so that its text outlives the header.
    TextEdit {
        id: title
        objectName: "pageTitle"
        property bool dirty: false
        width: parent ? parent.width : 0
        color: Theme.inkStrong
        selectionColor: Theme.accent
        selectedTextColor: Theme.buttonText
        font.family: Theme.sans
        font.pixelSize: Theme.px(30)
        font.weight: Font.Bold
        wrapMode: TextEdit.Wrap
        selectByMouse: true
        textFormat: TextEdit.PlainText
        readOnly: !root.canWrite
        Accessible.role: Accessible.EditableText
        Accessible.name: i18n("Page title")
        onTextChanged: {
            if (!root.page || text === root.page.title)
                return
            if (text.includes("\n")) { // from an on-screen keyboard or a paste
                text = text.replace(/\n+/g, " ")
                return
            }
            dirty = true
            titleTimer.restart()
        }
        onActiveFocusChanged: if (!activeFocus) root.saveTitle()
        Keys.onPressed: event => {
            if ([Qt.Key_Return, Qt.Key_Enter, Qt.Key_Down].includes(event.key)) {
                event.accepted = true
                root.saveTitle()
                if (blockModel.count > 0)
                    root.focusBlock(blockModel.get(0).path, 0)
            }
        }
        Timer { id: titleTimer; interval: 700; onTriggered: root.saveTitle() }
        Txt { visible: title.length === 0; text: i18n("Untitled page"); font: title.font; color: Theme.inkMuted }
    }

    DrawView {
        id: draw
        editor: root
        visible: root.drawing && root.pageId !== ""
        anchors.top: head.bottom
        anchors.bottom: parent.bottom
        width: parent.width
    }

    Column {
        anchors.centerIn: parent
        visible: root.pageId === ""
        width: Math.min(parent.width - 48, Theme.px(320))
        spacing: 14
        Glyph { name: "page"; size: 40; colour: Theme.inkMuted; anchors.horizontalCenter: parent.horizontalCenter }
        Txt { width: parent.width; text: i18n("Select a page or create a new one."); color: Theme.ink; horizontalAlignment: Text.AlignHCenter; wrapMode: Text.WordWrap }
    }

    AppMenu {
        id: menu
        AppMenuItem { text: i18n("Attachments"); glyph: "attach"; onTriggered: files.show() }
        AppMenuItem { text: i18n("Share link"); glyph: "share"; onTriggered: share.show() }
        AppMenuItem { text: i18n("Save as text file"); glyph: "download"; onTriggered: root.app.ask("exportName", { id: root.pageId }, r => files.saveText(r.name)) }
        AppMenuItem { text: i18n("Copy text"); glyph: "copy"; onTriggered: root.copyText() }
        AppMenuItem { text: i18n("Move to section…"); glyph: "folder"; visible: root.canWrite; onTriggered: list_.movePage(root.pageId) }
        AppMenuItem { text: i18n("Delete page"); glyph: "trash"; danger: true; visible: root.canWrite; onTriggered: list_.deletePage(root.pageId, title.text) }
    }
    property var list_: null // the PageList, for the actions both offer
    FilesSheet { id: files; editor: root }
    ShareSheet { id: share; editor: root }
    LinkSheet { id: links; editor: root }
    function copy(text, message) {
        Core.copy(text)
        app.say(message)
    }
    function copyText() { app.ask("pageText", { id: pageId }, r => copy(r.text, i18n("Text copied."))) }
}
