import QtQuick
import com.kysecurity.notes

Image {
    property string name
    property color colour: Theme.ink
    property real size: 20
    width: Theme.px(size)
    height: width
    sourceSize: Qt.size(width * Screen.devicePixelRatio, height * Screen.devicePixelRatio)
    source: name === "" ? "" : Theme.icon(name, colour)
}
