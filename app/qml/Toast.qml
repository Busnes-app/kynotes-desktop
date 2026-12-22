import QtQuick
import com.kysecurity.notes

// A short message at the foot of the window. An error or a decision stays until dismissed.
Rectangle {
    id: root
    property string message
    property string action
    property var act: null
    function show(text, stay, label, done) {
        message = text
        action = label || ""
        act = done || null
        visible = true
        if (stay)
            timer.stop()
        else
            timer.restart()
    }
    function forget() {
        visible = false
        timer.stop()
        message = action = ""
        act = null
    }
    visible: false
    z: 100
    width: Math.min(parent.width - 24, Theme.px(460))
    height: Math.max(52, row.implicitHeight + 12)
    anchors.horizontalCenter: parent.horizontalCenter
    radius: 10
    color: Theme.panel
    border.color: Theme.fieldBorder
    Accessible.role: Accessible.AlertMessage
    Accessible.name: message
    Timer { id: timer; interval: 5000; onTriggered: root.visible = false }
    Row {
        id: row
        x: 14
        width: parent.width - 18
        anchors.verticalCenter: parent.verticalCenter
        spacing: 6
        Txt {
            width: parent.width - close.width - (go.visible ? go.width + 6 : 0) - 6
            text: root.message
            size: 14
            wrapMode: Text.Wrap
            anchors.verticalCenter: parent.verticalCenter
        }
        PushBtn {
            id: go
            visible: root.action !== ""
            text: root.action
            anchors.verticalCenter: parent.verticalCenter
            onClicked: { root.visible = false; if (root.act) root.act() }
        }
        IconBtn { id: close; glyph: "close"; label: i18n("Dismiss"); anchors.verticalCenter: parent.verticalCenter; onClicked: root.visible = false }
    }
}
