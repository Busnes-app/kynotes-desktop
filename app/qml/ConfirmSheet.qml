import QtQuick
import com.kysecurity.notes

Sheet {
    id: sheet
    property string message
    property string action
    property bool danger: true
    property var done
    property var also: null // a second way on: { action, done }
    function ask(options) {
        title = options.title
        message = options.message
        action = options.action
        danger = options.danger !== false
        done = options.done
        also = options.also || null
        open()
    }
    function choose(what) {
        close()
        what()
    }
    onClosed: done = also = null // they may hold a password
    function forget() {
        close()
        title = message = action = ""
        done = also = null
    }
    Txt { width: parent.width; text: sheet.message; color: Theme.ink; wrapMode: Text.WordWrap }
    Buttons {
        PushBtn { objectName: "confirmAlso"; visible: sheet.also !== null; kind: "primary"; text: sheet.also ? sheet.also.action : ""; onClicked: sheet.choose(sheet.also.done) }
        PushBtn { objectName: "confirmAction"; kind: sheet.danger ? "danger" : "primary"; text: sheet.action; onClicked: sheet.choose(sheet.done) }
        PushBtn { text: i18n("Cancel"); onClicked: sheet.close() }
    }
}
