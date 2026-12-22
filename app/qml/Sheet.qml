import QtQuick
import QtQuick.Controls.Basic as C
import com.kysecurity.notes

// A dialog: centred, never wider or taller than the window, scrolling when it must. It stays
// above the on-screen keyboard.
C.Popup {
    id: sheet
    property string title
    property real wide: 420
    default property alias content: body.data
    readonly property real keyboard: Qt.inputMethod.visible ? Qt.inputMethod.keyboardRectangle.height / Screen.devicePixelRatio : 0
    parent: C.Overlay.overlay
    modal: true
    focus: true
    width: Math.min(parent ? parent.width - 24 : wide, Theme.px(wide))
    height: Math.min(implicitHeight, (parent ? parent.height : 600) - keyboard - 24)
    x: parent ? Math.round((parent.width - width) / 2) : 0
    y: parent ? Math.max(12, Math.round((parent.height - keyboard - height) / 2)) : 0
    padding: 20
    closePolicy: C.Popup.CloseOnEscape | C.Popup.CloseOnPressOutside
    background: Rectangle { color: Theme.panel; radius: 14; border.color: Theme.line }
    C.Overlay.modal: Rectangle { color: "#66000000" }
    contentItem: Flickable {
        implicitHeight: column.implicitHeight
        contentHeight: column.implicitHeight
        clip: true
        boundsBehavior: Flickable.StopAtBounds
        Column {
            id: column
            width: parent.width
            spacing: 16
            Txt {
                width: parent.width
                text: sheet.title
                visible: text !== ""
                size: 19
                font.weight: Font.DemiBold
                wrapMode: Text.WordWrap
                Accessible.role: Accessible.Heading
            }
            Column {
                id: body
                width: parent.width
                spacing: 14
            }
        }
    }
}
