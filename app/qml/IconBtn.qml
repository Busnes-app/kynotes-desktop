import QtQuick
import QtQuick.Templates as T
import com.kysecurity.notes

// A 44 px icon button. label is read aloud and shown on hover.
T.AbstractButton {
    id: control
    property string glyph
    property string label
    property color colour: Theme.ink
    implicitWidth: Math.max(44, Theme.px(44))
    implicitHeight: implicitWidth
    focusPolicy: Qt.TabFocus
    hoverEnabled: true
    opacity: enabled ? 1 : 0.45
    Accessible.role: Accessible.Button
    Accessible.name: label
    background: Rectangle {
        radius: 8
        color: control.checked ? Theme.accentSoft : control.down || control.hovered ? Theme.panelHover : "transparent"
        border.width: control.visualFocus ? 2 : 0
        border.color: Theme.accent
    }
    contentItem: Item {
        Glyph {
            anchors.centerIn: parent
            name: control.glyph
            colour: control.checked ? Theme.accent : control.colour
        }
    }
    Tip { visible: control.hovered && control.label !== ""; text: control.label }
}
