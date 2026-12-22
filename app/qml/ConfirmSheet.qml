import QtQuick
import com.kysecurity.notes

Sheet {
    id: sheet
    property string message
    property string action
    property bool danger: true
    property var done
    function ask(options) {
        title = options.title
        message = options.message
        action = options.action
        danger = options.danger !== false
        done = options.done
        open()
    }
    function forget() {
        close()
        title = message = action = ""
        done = null
    }
    Txt { width: parent.width; text: sheet.message; color: Theme.ink; wrapMode: Text.WordWrap }
    Buttons {
        PushBtn { objectName: "confirmAction"; kind: sheet.danger ? "danger" : "primary"; text: sheet.action; onClicked: { sheet.close(); sheet.done() } }
        PushBtn { text: i18n("Cancel"); onClicked: sheet.close() }
    }
}
