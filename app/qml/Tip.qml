import QtQuick
import QtQuick.Controls.Basic as C
import com.kysecurity.notes

C.ToolTip {
    id: tip
    delay: 700
    padding: 8
    contentItem: Txt { text: tip.text; size: 13 }
    background: Rectangle { color: Theme.panel; border.color: Theme.line; radius: 6 }
}
