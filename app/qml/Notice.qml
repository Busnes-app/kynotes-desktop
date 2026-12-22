import QtQuick
import com.kysecurity.notes

// A message in the page: what is wrong and what to do. tone: info, warning or danger.
Rectangle {
    id: root
    property string text
    property string tone: "info"
    property string glyph: tone === "info" ? "info" : "warning"
    default property alias actions: slot.data
    readonly property color front: tone === "danger" ? Theme.danger : tone === "warning" ? Theme.warning : Theme.accent
    width: parent ? parent.width : 0
    implicitHeight: visible ? column.implicitHeight + 20 : 0
    height: implicitHeight
    radius: 8
    color: Theme.panel
    border.color: front
    Glyph { id: mark; name: root.glyph; colour: root.front; size: 18; x: 12; y: 12 }
    Column {
        id: column
        x: mark.x + mark.width + 10
        y: 10
        width: root.width - x - 12
        spacing: 6
        Txt { width: parent.width; text: root.text; size: 14; wrapMode: Text.Wrap }
        Flow { id: slot; width: parent.width; spacing: 8; visible: children.length > 0 }
    }
}
