import QtQuick
import QtQuick.Templates as T
import com.kysecurity.notes

// One of a few choices, all visible.
T.AbstractButton {
    id: control
    implicitWidth: label.implicitWidth + 28
    implicitHeight: 44
    hoverEnabled: true
    Accessible.role: Accessible.RadioButton
    Accessible.name: text
    Accessible.checked: checked
    background: Rectangle {
        radius: 8
        color: control.checked ? Theme.accentSoft : control.hovered ? Theme.panelHover : Theme.panel
        border.width: control.checked || control.visualFocus ? 2 : 1
        border.color: control.checked ? Theme.accent : control.visualFocus ? Theme.inkStrong : Theme.fieldBorder
    }
    contentItem: Txt {
        id: label
        text: control.text
        font.weight: control.checked ? Font.DemiBold : Font.Normal
        horizontalAlignment: Text.AlignHCenter
        verticalAlignment: Text.AlignVCenter
    }
}
