import QtQuick
import QtQuick.Controls.Basic as C
import org.kde.kirigami as Kirigami
import com.kysecurity.notes

Kirigami.AbstractApplicationWindow {
    id: win
    objectName: "app"

    // What the core last said.
    property var info: ({})
    property var notebooks: []
    property var folders: []
    property var pages: []
    readonly property var status: info.status || ({})
    // The server the account belongs to, as people read it.
    readonly property string server: (info.origin || "").replace("https://", "")
    readonly property bool inside: info.signedIn === true || info.demo === true

    // Where the user is.
    property string view: "notes"  // notes, search, settings
    property string pane: "nav"    // nav, pages, editor: which one shows when not all fit
    property string notebook
    property string section
    property string page
    property bool ready: false

    readonly property bool wide: width >= Theme.px(980)
    readonly property bool medium: !wide && width >= Theme.px(620)
    readonly property bool narrow: !wide && !medium
    readonly property var book: notebooks.find(n => n.id === notebook) || null

    title: Theme.appName
    width: 1280
    height: 800
    minimumWidth: 320
    minimumHeight: 320
    visible: true
    color: Theme.bg
    font.family: Theme.sans

    // Kirigami's own pieces, and Qt's Basic controls, follow the chosen colours.
    Kirigami.Theme.inherit: false
    Kirigami.Theme.backgroundColor: Theme.bg
    Kirigami.Theme.textColor: Theme.inkStrong
    Kirigami.Theme.highlightColor: Theme.accent
    Kirigami.Theme.highlightedTextColor: Theme.buttonText
    palette {
        window: Theme.bg
        windowText: Theme.inkStrong
        base: Theme.panel
        text: Theme.inkStrong
        button: Theme.panel
        buttonText: Theme.inkStrong
        highlight: Theme.accent
        highlightedText: Theme.buttonText
        mid: Theme.fieldBorder
        dark: Theme.ink
        light: Theme.panelHover
        placeholderText: Theme.inkMuted
    }

    function ask(method, params, done) {
        Core.call(method, params || {}, (result, error) => {
            if (error)
                fail(error)
            else if (done)
                done(result)
        })
    }
    function fail(error) {
        toast.show(error.message, true)
    }
    function say(text) {
        toast.show(text, false)
    }

    function refreshState(done) {
        // The core's number for the person. Names and addresses can be the same for two of them.
        const who = i => i.signedIn || i.demo ? i.session : 0
        Core.call("state", {}, result => {
            const changed = who(result) !== who(info)
            if (changed && inside)
                forget()
            info = result
            ready = true
            if (changed)
                refresh()
            if (done) done()
        })
    }
    // The account ended or is another one. Whatever the window holds of it goes here, seen or not:
    // each part that keeps something has its own forget().
    function forget() {
        Core.forget()
        soon.stop()
        for (const part of [names, confirm, picker, toast, signInForm, sidebar, list, editor])
            part.forget()
        notebooks = []; folders = []; pages = []
        notebook = section = page = ""
        view = "notes"; pane = "nav"
    }
    // Reads the lists again and keeps the user where they are, or as near as still exists.
    function refresh(done) {
        if (!inside)
            return
        ask("notebooks", {}, list => {
            notebooks = list
            if (!list.some(n => n.id === notebook)) {
                notebook = list.length > 0 ? list[0].id : ""
                section = ""
                closePage()
            }
            if (notebook === "") {
                folders = []; pages = []
                if (done) done()
                return
            }
            ask("folders", { notebook: notebook }, rows => {
                folders = rows
                if (!rows.some(f => f.id === section && f.type !== "group")) {
                    const first = rows.find(f => f.type === "section") || rows[rows.length - 1]
                    section = first ? first.id : ""
                }
                ask("pages", { notebook: notebook, section: section }, found => { pages = found; if (done) done() })
            })
        })
    }
    function selectNotebook(id) {
        if (id !== notebook) {
            closePage()
            notebook = id
            section = ""
        }
        refresh()
    }
    function selectSection(id) {
        section = id
        if (pane === "nav")
            pane = "pages"
        refresh()
    }
    function openPage(id, naming) {
        page = id
        pane = "editor"
        view = "notes"
        editor.load(id, naming === true)
    }
    function closePage() {
        page = ""
        editor.clear()
        if (pane === "editor")
            pane = "pages"
    }
    // Shows a page wherever it is: from search, or a copy made after a conflict.
    function reveal(where) {
        notebook = where.notebook
        section = where.section
        openPage(where.page)
        refresh()
    }
    function back() {
        if (view !== "notes")
            view = "notes"
        else if (pane === "editor" && !wide)
            pane = "pages"
        else if (pane === "pages" && !wide)
            pane = "nav"
    }
    function newPage() {
        editor.expecting = true // what is typed from now on is its title
        Core.call("createPage", { notebook: notebook, section: section }, (made, error) => {
            if (error) {
                editor.expecting = false
                editor.settle()
                fail(error)
                return
            }
            refresh()
            openPage(made.id, true)
        })
    }
    function newNotebook(password, name) {
        const create = (value, secret) => Core.call("createNotebook", { name: value, password: secret || "" }, (made, error) => {
            if (error && error.code === "password") {
                names.ask({ title: i18n("Enter your password"), hint: i18n("%1\n%2 on %3", error.message, info.username, server), label: i18n("Password"), action: i18n("Create notebook"), secret: true, done: typed => create(value, typed) })
            } else if (error) {
                fail(error)
            } else {
                notebook = made.id
                section = ""
                closePage()
                refresh()
            }
        })
        names.ask({ title: i18n("New notebook"), label: i18n("Notebook name"), action: i18n("Create"), done: value => create(value) })
    }
    // Signs in. When this device holds notes that the new sign-in cannot be shown to own, the core
    // opens nothing and the person is asked. done gets the error, or null, and whether they were asked.
    function signIn(params, done) {
        const go = how => Core.call("signIn", Object.assign({ how: how }, params), (result, error) => {
            if (!error || !["identity", "other"].includes(error.code)) {
                done(error || null, false)
                return
            }
            done(error, true)
            const own = error.code === "identity"
            confirm.ask({
                title: own ? i18n("Is this your account?") : i18n("Erase the other account?"),
                message: error.message + "\n\n" + (own
                    ? i18n("If you replaced your encryption key, this is your account: the notes and unsent changes on this device stay. If you did not, cancel and ask whoever runs the server.") + "\n\n" : "")
                    + i18n("Erasing deletes the other account's notes, unsent changes and trusted keys from this device."),
                also: own ? { action: i18n("It is my account"), done: () => go("mine") } : null,
                action: i18n("Erase and sign in"),
                done: () => go("erase")
            })
        })
        go("")
    }
    function signOut() {
        if (info.demo) {
            leave()
            return
        }
        editor.saveTitle() // or it would not be counted
        ask("unsent", {}, r => confirm.ask({
            title: i18n("Sign out?"),
            message: r.count > 0
                ? i18np("One change has not reached the server and will be lost. Notes on this device are deleted; the rest stay on the server.",
                        "%1 changes have not reached the server and will be lost. Notes on this device are deleted; the rest stay on the server.", r.count)
                : i18n("Notes on this device are deleted. They stay on the server."),
            action: i18n("Sign out"),
            done: leave
        }))
    }
    // Also after an error the account is closed. The sign-in page shows the error, as the problem in the state.
    function leave() { Core.call("signOut", {}, () => refreshState()) }

    Component.onCompleted: {
        if (C.Overlay.overlay)
            C.Overlay.overlay.visible = false // until its first use, or covered would be true from the start
        refreshState()
    }

    Timer { id: soon; interval: 60; onTriggered: win.refresh() }
    Connections {
        target: Core
        function onEvent(kind, id, to, text) {
            if (!win.inside && kind !== "status" && kind !== "session")
                return
            switch (kind) {
            case "tree":
                soon.restart()
                break
            case "status":
            case "session":
                win.refreshState()
                break
            case "page":
            case "saved":
                if (id === win.page)
                    editor.load(id)
                break
            case "renamed":
                if (id === win.page) {
                    win.page = to
                    editor.pageId = to
                }
                if (id === win.section)
                    win.section = to
                soon.restart()
                break
            case "conflict":
                soon.restart()
                if (id === win.page)
                    editor.load(id)
                toast.show(text, true, i18n("Show copy"), () => {
                    win.ask("openPage", { id: to }, p => win.reveal({ notebook: p.notebook, section: p.section, page: p.id }))
                })
                break
            }
        }
        function onRunningChanged() { stopped.visible = !Core.running }
    }
    Shortcut { sequences: [StandardKey.Find]; enabled: win.inside; onActivated: win.view = "search" }
    Shortcut { sequences: [StandardKey.New]; enabled: win.inside && win.view === "notes" && win.book !== null && win.book.canWrite; onActivated: win.newPage() }
    // An open dialog or menu takes Escape and Back itself.
    readonly property bool covered: C.Overlay.overlay !== null && C.Overlay.overlay.visible
    Shortcut { sequences: ["Escape", StandardKey.Back]; enabled: win.inside && !win.covered && (win.view !== "notes" || !win.wide); onActivated: win.back() }

    NameSheet { id: names }
    ConfirmSheet { id: confirm }
    PickSheet { id: picker }
    property alias names: names
    property alias confirm: confirm
    property alias picker: picker
    property alias editorView: editor

    Item {
        id: content
        anchors.fill: parent
        // A compositor that does not resize the window for its keyboard reports the rectangle.
        anchors.bottomMargin: Qt.inputMethod.visible ? Math.min(parent.height / 2, Qt.inputMethod.keyboardRectangle.height / Screen.devicePixelRatio) : 0

        SignIn {
            id: signInForm
            anchors.fill: parent
            app: win
            visible: win.ready && !win.inside
        }

        Item {
            id: notes
            anchors.fill: parent
            visible: win.inside && win.view === "notes"

            Sidebar {
                id: sidebar
                app: win
                height: parent.height
                width: win.wide ? Theme.px(250) : win.medium ? Theme.px(280) : parent.width
                visible: win.wide || win.pane === "nav" || win.medium && win.pane === "nav"
            }
            PageList {
                id: list
                app: win
                height: parent.height
                x: win.wide ? sidebar.width : 0
                width: win.wide ? Theme.px(290) : win.medium ? Theme.px(280) : parent.width
                visible: win.wide || win.pane === "pages" || win.medium && win.pane === "editor"
            }
            Editor {
                id: editor
                app: win
                height: parent.height
                x: win.narrow ? 0 : win.wide ? list.x + list.width : Theme.px(280)
                width: parent.width - x
                list_: list
                visible: !win.narrow || win.pane === "editor"
            }
        }
        Loader {
            anchors.fill: parent
            active: win.inside && win.view === "search"
            sourceComponent: SearchView { app: win }
        }
        Loader {
            anchors.fill: parent
            active: win.inside && win.view === "settings"
            sourceComponent: SettingsView { app: win }
        }
        Toast { id: toast; objectName: "toast"; anchors.bottom: parent.bottom; anchors.bottomMargin: 12 }
    }

    Rectangle {
        id: stopped
        anchors.fill: parent
        visible: false
        z: 200
        color: Theme.bg
        Notice {
            anchors.centerIn: parent
            width: Math.min(parent.width - 24, Theme.px(420))
            tone: "danger"
            text: i18n("Part of the app stopped working. Everything typed up to a moment ago is saved. Close the app and open it again.")
            PushBtn { text: i18n("Close the app"); onClicked: Qt.quit() }
        }
    }
}
