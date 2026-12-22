import QtQuick
import com.kysecurity.notes

Sheet {
    id: sheet
    property var editor
    property string url
    property int days: 7
    property bool busy: false
    property string problem
    property int seq: 0 // an answer for a page looked at before is not shown
    readonly property bool demo: editor.app.info.demo === true
    title: i18n("Encrypted share link")
    function clear() { seq++; url = ""; problem = ""; busy = false }
    function show() { clear(); open() }
    function forget() { close(); clear() }
    function create() {
        const mine = ++seq
        busy = true
        problem = ""
        Core.call("share", { id: editor.pageId, days: days }, (r, e) => {
            if (mine !== seq)
                return
            busy = false
            if (e) problem = e.message; else url = r.url
        })
    }
    Txt {
        width: parent.width
        color: Theme.ink
        wrapMode: Text.WordWrap
        text: sheet.demo ? i18n("The demo has no server, so it cannot make links.")
            : i18n("Anyone with the link can read a copy of this page's text as it is now. The key is part of the link and is never sent to the server.")
    }
    Column {
        width: parent.width
        visible: !sheet.demo && sheet.url === ""
        Txt { text: i18n("Works for"); size: 13 }
        Repeater {
            model: [{ days: 1, text: i18n("1 day") }, { days: 7, text: i18n("7 days") }, { days: 30, text: i18n("30 days") }]
            ListRow { required property var modelData; text: modelData.text; glyph: sheet.days === modelData.days ? "check" : ""; indent: glyph === "" ? 2 : 0; current: sheet.days === modelData.days; onClicked: sheet.days = modelData.days }
        }
    }
    Notice { visible: text !== ""; tone: "danger"; text: sheet.problem }
    Txt { visible: sheet.url !== ""; width: parent.width; text: sheet.url; wrapMode: Text.WrapAnywhere; size: 13 }
    Buttons {
        PushBtn { visible: !sheet.demo && sheet.url === ""; kind: "primary"; enabled: !sheet.busy; text: sheet.busy ? i18n("Creating…") : i18n("Create link"); onClicked: sheet.create() }
        PushBtn { visible: sheet.url !== ""; kind: "primary"; glyph: "copy"; text: i18n("Copy link"); onClicked: { sheet.editor.copy(sheet.url, i18n("Link copied.")); sheet.close() } }
        PushBtn { text: i18n("Close"); onClicked: sheet.close() }
    }
}
