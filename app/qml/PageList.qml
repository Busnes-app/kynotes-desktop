import QtQuick
import com.kysecurity.notes

Rectangle {
    id: root
    property var app
    readonly property var folder: app.folders.find(f => f.id === app.section) || null
    readonly property bool canWrite: app.book !== null && app.book.canWrite
    property var collapsed: ({})
    color: Theme.bg

    // Pages under a collapsed page are left out.
    readonly property var rows: {
        const out = []
        let hide = 99
        for (const p of app.pages) {
            if (p.level > hide) continue
            hide = 99
            out.push(p)
            if (collapsed[p.id] && p.children) hide = p.level
        }
        return out
    }

    Item {
        id: head
        width: parent.width
        height: 60
        IconBtn { id: backBtn; objectName: "pagesBack"; visible: !root.app.wide; glyph: "back"; label: i18n("Notebooks"); x: 4; anchors.verticalCenter: parent.verticalCenter; onClicked: root.app.pane = "nav" }
        Txt {
            anchors.verticalCenter: parent.verticalCenter
            x: backBtn.visible ? backBtn.x + backBtn.width + 4 : 16
            width: parent.width - x - add.width - 8
            text: root.folder ? root.folder.title : ""
            size: 17
            font.weight: Font.DemiBold
            elide: Text.ElideRight
            Accessible.role: Accessible.Heading
        }
        IconBtn { id: add; objectName: "newPage"; visible: root.canWrite && root.folder !== null; anchors.right: parent.right; anchors.rightMargin: 4; anchors.verticalCenter: parent.verticalCenter; glyph: "page-plus"; colour: Theme.accent; label: i18n("New page"); onClicked: root.app.newPage() }
    }
    ListView {
        id: list
        objectName: "pageList"
        anchors.top: head.bottom
        anchors.bottom: parent.bottom
        x: 8
        width: parent.width - 16
        clip: true
        spacing: 2
        boundsBehavior: Flickable.StopAtBounds
        model: root.rows
        delegate: ListRow {
            id: row
            required property var modelData
            width: list.width
            text: modelData.title !== "" ? modelData.title : i18n("Untitled page")
            note: modelData.problem !== "" ? i18n("Not saved on the server") : modelData.snippet
            strong: true
            indent: modelData.level
            current: modelData.id === root.app.page
            onClicked: root.app.openPage(modelData.id)
            onPressAndHold: menu.show(modelData, row)
            IconBtn {
                visible: row.modelData.children
                glyph: root.collapsed[row.modelData.id] ? "chevron-right" : "chevron-down"
                label: i18n("Show or hide subpages")
                onClicked: { const c = Object.assign({}, root.collapsed); c[row.modelData.id] = !c[row.modelData.id]; root.collapsed = c }
            }
            IconBtn {
                id: moreBtn
                visible: root.canWrite
                glyph: "more"
                label: i18n("Options for %1", row.text)
                onClicked: menu.show(row.modelData, moreBtn)
            }
        }
        footer: Column {
            width: list.width
            visible: list.count === 0
            topPadding: 24
            spacing: 14
            Txt {
                width: parent.width
                horizontalAlignment: Text.AlignHCenter
                text: root.folder ? i18n("No pages here yet.") : ""
                color: Theme.ink
                wrapMode: Text.WordWrap
            }
            PushBtn { anchors.horizontalCenter: parent.horizontalCenter; visible: root.canWrite && root.folder !== null && list.count === 0; glyph: "page-plus"; text: i18n("New page"); onClicked: root.app.newPage() }
        }
    }
    AppMenu {
        id: menu
        property var row: ({})
        function show(page, item) { row = page; openAt(item) }
        function shift(how) { root.app.ask("shiftPage", { id: row.id, how: how }, () => root.app.refresh()) }
        AppMenuItem { text: i18n("Move up"); glyph: "up"; onTriggered: menu.shift("up") }
        AppMenuItem { text: i18n("Move down"); glyph: "down"; onTriggered: menu.shift("down") }
        AppMenuItem { text: i18n("Make subpage"); glyph: "indent"; visible: (menu.row.level || 0) < 2; onTriggered: menu.shift("in") }
        AppMenuItem { text: i18n("Promote subpage"); glyph: "outdent"; visible: (menu.row.level || 0) > 0; onTriggered: menu.shift("out") }
        AppMenuItem { text: i18n("Move to section…"); glyph: "folder"; onTriggered: root.movePage(menu.row.id) }
        AppMenuItem { text: i18n("Delete page"); glyph: "trash"; danger: true; onTriggered: root.deletePage(menu.row.id, menu.row.title) }
    }
    function forget() {
        menu.close()
        menu.row = {}
        collapsed = {}
    }
    function movePage(id) {
        app.picker.ask({ title: i18n("Move page to"), selected: app.section,
            options: app.folders.filter(f => f.type !== "group").map(f => ({ id: f.id, title: f.title, depth: f.depth, dot: Theme.section(f.color) })),
            done: to => app.ask("movePage", { id: id, section: to }, () => app.refresh()) })
    }
    function deletePage(id, title) {
        app.confirm.ask({ title: i18n("Delete “%1”?", title !== "" ? title : i18n("Untitled page")), message: i18n("The page is deleted for everyone in this notebook."), action: i18n("Delete page"),
            done: () => app.ask("delete", { id: id }, () => { if (app.page === id) app.closePage(); app.refresh() }) })
    }
    Rectangle { visible: !root.app.narrow; anchors.right: parent.right; width: 1; height: parent.height; color: Theme.line }
}
