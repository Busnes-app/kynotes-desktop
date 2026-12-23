import QtQuick
import QtQuick.Templates as T
import com.kysecurity.notes

// A row of a list: optional glyph or colour dot, title, second line, and a slot at the end.
T.AbstractButton {
    id: control
    property string glyph
    property color glyphColour: Theme.ink
    property var dot: null
    property string note
    property bool wholeNote: false // on as many lines as it takes
    property int indent: 0
    property bool current: false
    property bool strong: false
    default property alias trailing: slot.data
    width: parent ? parent.width : implicitWidth
    implicitHeight: Math.max(44, body.implicitHeight + 14)
    leftPadding: 12 + indent * 16
    rightPadding: 4
    hoverEnabled: true
    Accessible.role: Accessible.ListItem
    Accessible.name: text + (note !== "" ? ", " + note : "")
    Accessible.selected: current
    background: Rectangle {
        radius: 8
        color: control.current ? Theme.accentSoft : control.down || control.hovered ? Theme.panelHover : "transparent"
        border.width: control.visualFocus ? 2 : 0
        border.color: Theme.accent
    }
    contentItem: Item {
        Glyph {
            id: mark
            visible: control.glyph !== ""
            name: control.glyph
            size: 18
            colour: control.current ? Theme.accent : control.glyphColour
            anchors.verticalCenter: parent.verticalCenter
        }
        Rectangle {
            visible: control.dot !== null
            width: 10; height: 10; radius: 3
            color: control.dot !== null ? control.dot : "transparent"
            anchors.verticalCenter: parent.verticalCenter
            x: 4
        }
        Column {
            id: body
            anchors.verticalCenter: parent.verticalCenter
            anchors.left: parent.left
            anchors.leftMargin: control.glyph !== "" || control.dot !== null ? Theme.px(18) + 10 : 0
            anchors.right: slot.left
            anchors.rightMargin: 4
            spacing: 2
            Txt {
                width: parent.width
                text: control.text
                elide: Text.ElideRight
                font.weight: control.strong || control.current ? Font.DemiBold : Font.Normal
            }
            Txt {
                width: parent.width
                visible: control.note !== ""
                text: control.note
                size: 13
                color: Theme.inkMuted
                elide: control.wholeNote ? Text.ElideNone : Text.ElideRight
                wrapMode: control.wholeNote ? Text.WordWrap : Text.NoWrap
            }
        }
        Row {
            id: slot
            anchors.right: parent.right
            anchors.verticalCenter: parent.verticalCenter
        }
    }
}
