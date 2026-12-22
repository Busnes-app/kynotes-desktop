import QtQuick
import QtQuick.Templates as T
import com.kysecurity.notes

T.AbstractButton {
    id: control
    property color colour
    property string label
    implicitWidth: 44
    implicitHeight: 44
    focusPolicy: Qt.TabFocus
    Accessible.role: Accessible.RadioButton
    Accessible.name: label
    Accessible.checked: checked
    contentItem: Item {
        Rectangle {
            anchors.centerIn: parent
            width: 32; height: 32; radius: 16
            color: "transparent"
            border.width: control.checked || control.visualFocus ? 2 : 0
            border.color: Theme.inkStrong
        }
        Rectangle { anchors.centerIn: parent; width: 24; height: 24; radius: 12; color: control.colour }
    }
}
