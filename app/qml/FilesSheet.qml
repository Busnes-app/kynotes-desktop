import QtQuick
import QtQuick.Dialogs
import com.kysecurity.notes

Sheet {
    id: sheet
    property var editor
    property var files: []
    property string busy
    property string problem
    property int seq: 0 // an answer for a page looked at before is not shown
    readonly property bool demo: editor.app.info.demo === true
    title: i18n("Attachments")
    function clear() {
        seq++
        files = []
        problem = ""
        busy = ""
    }
    function forget() {
        close()
        clear()
        fileMenu.close()
        fileMenu.file = { type: "", name: "" }
        opener.close()
        saver.close()
        saver.what = ""
        saver.selectedFile = ""
    }
    function show() {
        clear()
        open()
        if (!demo) reload()
    }
    function reload() { run(i18n("Loading…"), "files", { id: editor.pageId }, r => files = r) }
    function run(text, method, params, done) {
        const mine = ++seq
        busy = text
        problem = ""
        Core.call(method, params, (r, e) => {
            if (mine !== seq)
                return
            busy = ""
            if (e) problem = e.message; else done(r)
        })
    }
    function path(url) { return decodeURIComponent(url.toString().replace(/^file:\/\//, "")) }
    function size(n) { return n < 1024 ? i18n("%1 bytes", n) : n < 1048576 ? i18n("%1 KB", Math.round(n / 1024)) : i18n("%1 MB", (n / 1048576).toFixed(1)) }
    function saveText(name) { saver.what = "text"; saver.selectedFile = saver.currentFolder + "/" + encodeURIComponent(name); saver.open() }

    Txt {
        width: parent.width
        visible: sheet.files.length === 0 && sheet.busy === ""
        text: sheet.demo ? i18n("The demo has no server, so it cannot keep files.") : i18n("No encrypted attachments on this page yet.")
        color: Theme.ink
        wrapMode: Text.WordWrap
    }
    Txt { visible: text !== ""; width: parent.width; text: sheet.busy; color: Theme.ink }
    Notice { visible: text !== ""; tone: "danger"; text: sheet.problem }
    Column {
        width: parent.width
        Repeater {
            model: sheet.files
            ListRow {
                id: row
                required property var modelData
                text: modelData.name
                readonly property string why: modelData.problem || "" // it cannot be opened here
                readonly property bool usable: why === "" || sheet.editor.canWrite
                note: why !== "" ? why : sheet.size(modelData.size)
                wholeNote: why !== ""
                glyph: modelData.type.startsWith("image/") ? "image" : "page"
                onClicked: if (usable) { fileMenu.file = modelData; fileMenu.openAt(row) }
                Glyph { visible: row.usable; name: "more"; anchors.verticalCenter: parent.verticalCenter }
            }
        }
    }
    AppMenu {
        id: fileMenu
        property var file: ({ type: "", name: "" })
        readonly property bool opens: !file.problem
        AppMenuItem { text: i18n("Save to this device"); glyph: "download"; visible: fileMenu.opens; onTriggered: { saver.what = fileMenu.file.id; saver.selectedFile = saver.currentFolder + "/" + encodeURIComponent(fileMenu.file.name); saver.open() } }
        AppMenuItem { text: i18n("Show in the page"); glyph: "image"; visible: fileMenu.opens && sheet.editor.canWrite && fileMenu.file.type.startsWith("image/")
            onTriggered: { const at = sheet.editor.current; sheet.close(); sheet.editor.apply({ op: "image", path: at ? at.b_path : "", href: "attachment://" + fileMenu.file.id, text: fileMenu.file.name }) } }
        AppMenuItem { text: i18n("Remove attachment"); glyph: "trash"; danger: true; visible: sheet.editor.canWrite
            onTriggered: { const f = fileMenu.file; sheet.editor.app.confirm.ask({ title: i18n("Remove “%1”?", f.name), message: i18n("The file is removed from this page for everyone."), action: i18n("Remove"),
                done: () => sheet.run(i18n("Removing…"), "removeFile", { id: sheet.editor.pageId, file: f.id }, () => sheet.reload()) }) } }
    }
    Buttons {
        PushBtn { visible: !sheet.demo && sheet.editor.canWrite; kind: "primary"; enabled: sheet.busy === ""; glyph: "attach"; text: i18n("Attach file"); onClicked: opener.open() }
        PushBtn { text: i18n("Close"); onClicked: sheet.close() }
    }
    FileDialog {
        id: opener
        title: i18n("Attach file")
        onAccepted: sheet.run(i18n("Encrypting and sending…"), "addFile", { id: sheet.editor.pageId, path: sheet.path(selectedFile) }, () => sheet.reload())
    }
    FileDialog {
        id: saver
        property string what
        fileMode: FileDialog.SaveFile
        title: i18n("Save to this device")
        onAccepted: {
            const to = sheet.path(selectedFile)
            const done = () => sheet.editor.app.say(i18n("Saved."))
            if (what === "text")
                sheet.editor.app.ask("exportText", { id: sheet.editor.pageId, path: to }, done)
            else
                sheet.run(i18n("Downloading…"), "saveFile", { id: sheet.editor.pageId, file: what, path: to }, done)
        }
    }
}
