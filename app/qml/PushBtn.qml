import QtQuick
import QtQuick.Templates as T
import com.kysecurity.notes

// kind: primary, secondary or danger.
T.AbstractButton {
    id: control
    property string kind: "secondary"
    property string glyph
    readonly property color front: kind === "primary" ? Theme.buttonText : kind === "danger" ? Theme.danger : Theme.inkStrong
    implicitWidth: Math.max(implicitContentWidth + leftPadding + rightPadding, 88)
    implicitHeight: Math.max(44, implicitContentHeight + topPadding + bottomPadding)
    leftPadding: 16
    rightPadding: 16
    topPadding: 8
    bottomPadding: 8
    hoverEnabled: true
    Accessible.role: Accessible.Button
    Accessible.name: text
    background: Rectangle {
        radius: 8
        color: !control.enabled ? Theme.panelHover
             : control.kind === "primary" ? (control.down || control.hovered ? Qt.darker(Theme.accent, Theme.dark ? 0.92 : 1.12) : Theme.accent)
             : control.down || control.hovered ? Theme.panelHover : Theme.panel
        border.width: control.visualFocus ? 3 : control.kind === "primary" && control.enabled ? 0 : 1
        border.color: control.visualFocus ? Theme.inkStrong : control.kind === "danger" ? Theme.danger : Theme.fieldBorder
    }
    contentItem: Item {
        implicitWidth: label.implicitWidth + (control.glyph !== "" ? Theme.px(18) + 8 : 0)
        implicitHeight: label.implicitHeight
        Row {
            id: row
            anchors.centerIn: parent
            spacing: 8
            Glyph {
                visible: control.glyph !== ""
                name: control.glyph
                size: 18
                colour: label.color
                anchors.verticalCenter: parent.verticalCenter
            }
            Txt {
                id: label
                width: Math.min(implicitWidth, control.availableWidth - (control.glyph !== "" ? Theme.px(18) + 8 : 0))
                text: control.text
                wrapMode: Text.WordWrap
                horizontalAlignment: Text.AlignHCenter
                font.weight: Font.DemiBold
                color: control.enabled ? control.front : Theme.ink
                anchors.verticalCenter: parent.verticalCenter
            }
        }
    }
}
