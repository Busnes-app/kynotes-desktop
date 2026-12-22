import QtQuick
import QtQuick.Controls.Basic as C
import com.kysecurity.notes

C.Menu {
    id: menu
    // Opens at a button, inside the window.
    function openAt(item) { popup(item, 0, item.height) }
    margins: 8
    padding: 6
    implicitWidth: Math.max(Theme.px(220), contentItem.childrenRect.width)
    background: Rectangle { color: Theme.panel; radius: 10; border.color: Theme.line }
    delegate: AppMenuItem {}
}
