import QtQuick
import QtQuick.Controls.Basic as C
import com.kysecurity.notes

// A labelled text field.
Column {
    id: root
    property alias text: input.text
    property alias input: input
    property string label
    property string placeholder
    property bool secret: false
    signal accepted
    spacing: 6
    opacity: enabled ? 1 : 0.45
    Txt {
        text: root.label
        size: 13
        visible: text !== ""
    }
    C.TextField {
        id: input
        width: root.width
        height: Math.max(44, implicitHeight)
        leftPadding: 12
        rightPadding: 12
        color: Theme.inkStrong
        placeholderText: root.placeholder
        placeholderTextColor: Theme.inkMuted
        selectionColor: Theme.accent
        selectedTextColor: Theme.buttonText
        font.family: Theme.sans
        font.pixelSize: Theme.px(15)
        echoMode: root.secret ? TextInput.Password : TextInput.Normal
        inputMethodHints: root.secret ? Qt.ImhSensitiveData | Qt.ImhNoPredictiveText | Qt.ImhNoAutoUppercase : Qt.ImhNone
        Accessible.name: root.label !== "" ? root.label : root.placeholder
        onAccepted: root.accepted()
        background: Rectangle {
            radius: 8
            color: Theme.panel
            border.width: input.activeFocus ? 2 : 1
            border.color: input.activeFocus ? Theme.accent : Theme.fieldBorder
        }
    }
}
