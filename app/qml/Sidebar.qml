import QtQuick
import com.kysecurity.notes

// Notebooks, their sections, and the account.
Rectangle {
    id: root
    property var app
    color: Theme.sidebar

    function forget() {
        books.close()
        menu.close()
        menu.folder = {}
    }
    function folderMenu(folder, item) {
        menu.folder = folder
        menu.openAt(item)
    }

    Item {
        id: head
        width: parent.width
        height: 60
        ListRow {
            id: chooser
            objectName: "notebookChooser"
            x: 8
            width: parent.width - 8 - tools.width - 4
            anchors.verticalCenter: parent.verticalCenter
            visible: root.app.notebooks.length > 0
            glyph: "notebook"
            strong: true
            text: root.app.book ? root.app.book.name : ""
            Accessible.role: Accessible.ComboBox
            onClicked: books.openAt(chooser)
            Glyph { name: "chevron-down"; size: 16; anchors.verticalCenter: parent.verticalCenter }
        }
        Txt {
            visible: !chooser.visible
            x: 16
            text: i18n("Notebooks")
            font.weight: Font.DemiBold
            anchors.verticalCenter: parent.verticalCenter
        }
        Row {
            id: tools
            anchors.right: parent.right
            anchors.rightMargin: 4
            anchors.verticalCenter: parent.verticalCenter
            IconBtn { objectName: "searchButton"; glyph: "search"; label: i18n("Search"); onClicked: root.app.view = "search" }
        }
    }

    Flickable {
        id: scroll
        anchors.top: head.bottom
        anchors.bottom: foot.top
        width: parent.width
        contentHeight: rows.height + 16
        clip: true
        boundsBehavior: Flickable.StopAtBounds
        Column {
            id: rows
            x: 8
            width: parent.width - 16
            spacing: 2
            Notice {
                visible: text !== ""
                tone: "warning"
                text: root.app.book ? root.app.book.problem : ""
            }
            Txt {
                visible: root.app.notebooks.length === 0
                width: parent.width
                topPadding: 12
                bottomPadding: 12
                leftPadding: 8
                text: i18n("No notebooks yet. Create one to start taking encrypted notes.")
                color: Theme.ink
                wrapMode: Text.WordWrap
            }
            Repeater {
                model: root.app.folders
                ListRow {
                    id: row
                    required property var modelData
                    readonly property bool group: modelData.type === "group"
                    objectName: "folder-" + modelData.title
                    text: modelData.title
                    indent: modelData.depth
                    glyph: group ? "folder" : ""
                    dot: group ? null : Theme.section(modelData.color)
                    glyphColour: Theme.section(modelData.color)
                    current: !group && modelData.id === root.app.section
                    onClicked: group ? root.folderMenu(modelData, row) : root.app.selectSection(modelData.id)
                    Txt {
                        visible: !row.group
                        text: row.modelData.pages
                        size: 13
                        color: Theme.inkMuted
                        rightPadding: moreBtn.visible ? 0 : 12
                        anchors.verticalCenter: parent.verticalCenter
                    }
                    IconBtn {
                        id: moreBtn
                        visible: row.modelData.type !== "quick" && root.app.book !== null && root.app.book.canWrite
                        glyph: "more"
                        label: i18n("Options for %1", row.modelData.title)
                        onClicked: root.folderMenu(row.modelData, moreBtn)
                    }
                }
            }
            ListRow {
                visible: root.app.book !== null && root.app.book.canWrite
                objectName: "newSection"
                glyph: "plus"
                text: i18n("New section")
                onClicked: root.addFolder("createSection", "")
            }
            ListRow {
                visible: root.app.book !== null && root.app.book.canWrite
                glyph: "folder-plus"
                text: i18n("New section group")
                onClicked: root.addFolder("createGroup", "")
            }
            ListRow {
                visible: root.app.notebooks.length === 0
                glyph: "book-plus"
                text: i18n("New notebook")
                onClicked: root.app.newNotebook()
            }
        }
    }
    function addFolder(method, group) {
        const section = method === "createSection"
        app.names.ask({
            title: section ? i18n("New section") : i18n("New section group"),
            label: section ? i18n("Section name") : i18n("Group name"),
            action: i18n("Create"), colours: true,
            done: (name, colour) => app.ask(method, { notebook: app.notebook, group: group, name: name, color: colour }, made => {
                if (section) {
                    app.section = made.id
                    app.closePage()
                }
                app.refresh()
            })
        })
    }

    Rectangle {
        id: foot
        anchors.bottom: parent.bottom
        width: parent.width
        height: account.y + account.height + 4
        color: Theme.sidebar
        Rectangle { width: parent.width; height: 1; color: Theme.line }
        Txt { id: place; objectName: "serverLine"; visible: text !== ""; x: 16; y: 10; width: parent.width - 32; text: root.app.server; elide: Text.ElideMiddle; size: 12; color: Theme.ink }
        Item {
            id: account
            y: place.visible ? place.y + place.height : 4
            width: parent.width
            height: Math.max(52, names.implicitHeight + 12)
            Column {
                id: names
                x: 16
                width: parent.width - 16 - buttons.width - 8
                anchors.verticalCenter: parent.verticalCenter
                spacing: 1
                Txt { objectName: "accountLine"; width: parent.width; text: root.app.info.demo ? i18n("Demo mode") : root.app.info.username || ""; elide: Text.ElideRight; font.weight: Font.DemiBold; size: 14 }
                Txt { objectName: "syncLine"; width: parent.width; text: root.syncText(); elide: Text.ElideRight; size: 12; color: root.app.status.expired ? Theme.danger : Theme.inkMuted }
            }
            Row {
                id: buttons
                anchors.right: parent.right
                anchors.rightMargin: 4
                anchors.verticalCenter: parent.verticalCenter
                IconBtn { visible: root.app.info.signedIn === true; glyph: "sync"; label: i18n("Sync now"); onClicked: Core.call("sync", {}, (r, e) => { if (e) root.app.say(e.message) }) }
                IconBtn { objectName: "settingsButton"; glyph: "settings"; label: i18n("Settings"); onClicked: root.app.view = "settings" }
                IconBtn { objectName: "signOutButton"; glyph: "log-out"; label: root.app.info.demo ? i18n("Exit demo") : i18n("Sign out"); onClicked: root.app.signOut() }
            }
        }
    }
    function syncText() {
        const s = app.status
        if (app.info.demo) return i18n("Sample data, nothing is saved")
        if (s.expired) return i18n("Signed out by the server")
        if (s.refused > 0) return i18np("One change was refused", "%1 changes were refused", s.refused)
        if (!s.online) return s.unsent > 0 ? i18np("Offline, one change waiting", "Offline, %1 changes waiting", s.unsent) : i18n("Offline")
        if (s.unsent > 0) return i18n("Saving…")
        return s.lastSync ? i18n("Up to date") : i18n("Syncing…")
    }

    AppMenu {
        id: books
        Repeater {
            model: root.app.notebooks
            AppMenuItem {
                required property var modelData
                text: modelData.name
                glyph: modelData.id === root.app.notebook ? "check" : "notebook"
                checked: modelData.id === root.app.notebook
                onTriggered: root.app.selectNotebook(modelData.id)
            }
        }
        AppMenuItem { text: i18n("New notebook"); glyph: "book-plus"; onTriggered: root.app.newNotebook() }
        AppMenuItem {
            text: i18n("Rename notebook"); glyph: "edit"
            enabled: root.app.book !== null && root.app.book.canWrite
            onTriggered: root.app.names.ask({ title: i18n("Rename notebook"), label: i18n("Notebook name"), action: i18n("Rename"), text: root.app.book.name,
                done: name => root.app.ask("renameNotebook", { notebook: root.app.notebook, name: name }, () => root.app.refresh()) })
        }
        AppMenuItem {
            text: i18n("Delete notebook"); glyph: "trash"; danger: true
            visible: root.app.book !== null && root.app.book.canDelete
            onTriggered: root.app.confirm.ask({ title: i18n("Delete “%1”?", root.app.book.name), message: i18n("Every page in it is deleted, for everyone who shares it."), action: i18n("Delete notebook"),
                done: () => root.app.ask("deleteNotebook", { notebook: root.app.notebook }, () => root.app.refresh()) })
        }
    }

    AppMenu {
        id: menu
        property var folder: ({})
        readonly property bool group: folder.type === "group"
        AppMenuItem { visible: menu.group; text: i18n("New section here"); glyph: "plus"; onTriggered: root.addFolder("createSection", menu.folder.id) }
        AppMenuItem { visible: menu.group; text: i18n("New group here"); glyph: "folder-plus"; onTriggered: root.addFolder("createGroup", menu.folder.id) }
        AppMenuItem {
            text: i18n("Rename and colour"); glyph: "edit"
            onTriggered: {
                const f = menu.folder
                root.app.names.ask({ title: i18n("Rename “%1”", f.title), label: i18n("Name"), action: i18n("Save"), text: f.title, colours: true, colour: f.color,
                    done: (name, colour) => {
                        if (name !== f.title) root.app.ask("rename", { id: f.id, name: name }, () => root.app.refresh())
                        if (colour !== f.color) root.app.ask("color", { id: f.id, color: colour }, () => root.app.refresh())
                    } })
            }
        }
        AppMenuItem { text: i18n("Move up"); glyph: "up"; onTriggered: root.app.ask("shiftFolder", { id: menu.folder.id, delta: -1 }, () => root.app.refresh()) }
        AppMenuItem { text: i18n("Move down"); glyph: "down"; onTriggered: root.app.ask("shiftFolder", { id: menu.folder.id, delta: 1 }, () => root.app.refresh()) }
        AppMenuItem {
            text: i18n("Move to group…"); glyph: "folder"
            visible: root.app.folders.some(f => f.type === "group" && f.id !== menu.folder.id)
            onTriggered: {
                const f = menu.folder
                const groups = root.app.folders.filter(g => g.type === "group" && g.id !== f.id).map(g => ({ id: g.id, title: g.title, depth: g.depth, glyph: "folder" }))
                root.app.picker.ask({ title: i18n("Move “%1” to", f.title), selected: f.group, options: [{ id: "", title: i18n("Top level"), glyph: "notebook" }].concat(groups),
                    done: id => root.app.ask("moveFolder", { id: f.id, group: id }, () => root.app.refresh()) })
            }
        }
        AppMenuItem {
            text: i18n("Delete"); glyph: "trash"; danger: true
            onTriggered: {
                const f = menu.folder
                root.app.confirm.ask({ title: i18n("Delete “%1”?", f.title),
                    message: f.type === "group" ? i18n("The sections in it move to the top level.") : i18n("The pages in it move to Quick Notes."), action: i18n("Delete"),
                    done: () => root.app.ask("delete", { id: f.id }, () => root.app.refresh()) })
            }
        }
    }
    Rectangle { visible: !root.app.narrow; anchors.right: parent.right; width: 1; height: parent.height; color: Theme.line }
}
