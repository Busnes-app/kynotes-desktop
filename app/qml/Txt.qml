import QtQuick
import com.kysecurity.notes

// Text in the app's font. size is in the design's pixels and follows the user's font size.
Text {
    property real size: 15
    color: Theme.inkStrong
    font.family: Theme.sans
    font.pixelSize: Theme.px(size)
    textFormat: Text.PlainText
    linkColor: Theme.accent
}
