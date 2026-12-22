import QtQuick
import com.kysecurity.notes

// Asks for a name, and a colour when colours is on. done(name, colour) runs on confirm.
Sheet {
    id: sheet
    property string action
    property string label
    property bool colours: false
    property bool secret: false
    property string hint
    property var done
    property string colour: "blue"
    function ask(options) {
        title = options.title
        action = options.action
        label = options.label
        colours = options.colours === true
        secret = options.secret === true
        hint = options.hint || ""
        colour = options.colour || "blue"
        done = options.done
        field.text = options.text || ""
        open()
        field.input.forceActiveFocus()
        field.input.selectAll()
    }
    function forget() {
        close()
        title = action = label = hint = field.text = ""
        done = null
    }
    function submit() {
        if (field.text.trim() === "")
            return
        const value = field.text
        close()
        done(secret ? value : value.trim(), colour)
    }
    onClosed: field.text = ""
    Txt {
        width: parent.width
        visible: text !== ""
        text: sheet.hint
        color: Theme.ink
        wrapMode: Text.WordWrap
    }
    Field {
        id: field
        objectName: "nameField"
        width: parent.width
        label: sheet.label
        secret: sheet.secret
        onAccepted: sheet.submit()
    }
    Flow {
        width: parent.width
        visible: sheet.colours
        Repeater {
            model: ["orange", "blue", "green", "purple", "red", "teal", "yellow", "gray"]
            Swatch {
                required property string modelData
                colour: Theme.section(modelData)
                label: modelData
                checked: sheet.colour === modelData
                onClicked: sheet.colour = modelData
            }
        }
    }
    Buttons {
        PushBtn { kind: "primary"; text: sheet.action; enabled: field.text.trim() !== ""; onClicked: sheet.submit() }
        PushBtn { text: i18n("Cancel"); onClicked: sheet.close() }
    }
}
