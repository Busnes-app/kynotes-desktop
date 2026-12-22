import QtQuick
import QtQuick.Controls.Basic as C
import com.kysecurity.notes

C.MenuItem {
    id: control
    property string glyph
    property bool danger: false
    implicitWidth: Theme.px(220)
    implicitHeight: visible ? Math.max(44, label.implicitHeight + 16) : 0
    height: implicitHeight
    leftPadding: 10
    rightPadding: 10
    opacity: enabled ? 1 : 0.5
    background: Rectangle { radius: 6; color: control.highlighted || control.down ? Theme.panelHover : "transparent" }
    indicator: null
    arrow: null
    contentItem: Item {
        Glyph {
            id: mark
            visible: control.glyph !== ""
            name: control.glyph
            size: 18
            colour: control.danger ? Theme.danger : control.checked ? Theme.accent : Theme.ink
            anchors.verticalCenter: parent.verticalCenter
        }
        Txt {
            id: label
            anchors.verticalCenter: parent.verticalCenter
            anchors.left: parent.left
            anchors.leftMargin: control.glyph !== "" ? mark.width + 12 : 0
            anchors.right: parent.right
            text: control.text
            wrapMode: Text.WordWrap
            color: control.danger ? Theme.danger : Theme.inkStrong
            font.weight: control.checked ? Font.DemiBold : Font.Normal
        }
    }
}
