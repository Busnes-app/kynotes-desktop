import QtQuick
import com.kysecurity.notes

// EULA and privacy policy directly above the operator line. The line stays on one row where it
// fits, shrinks a little on narrow windows, and wraps rather than clipping.
Column {
    id: root
    spacing: 0
    component Link: Txt {
        id: link
        property string url
        color: Theme.accent
        size: 14
        height: 44
        verticalAlignment: Text.AlignVCenter
        activeFocusOnTab: true
        font.underline: hover.hovered || activeFocus
        Accessible.role: Accessible.Link
        Accessible.name: text
        Accessible.onPressAction: Qt.openUrlExternally(url)
        Keys.onReturnPressed: Qt.openUrlExternally(url)
        HoverHandler { id: hover; cursorShape: Qt.PointingHandCursor }
        TapHandler { onTapped: Qt.openUrlExternally(link.url) }
    }
    Row {
        anchors.horizontalCenter: parent.horizontalCenter
        spacing: 8
        Link { visible: Theme.eulaUrl !== ""; text: i18n("EULA"); url: Theme.eulaUrl }
        Txt { visible: Theme.eulaUrl !== ""; text: "·"; size: 14; color: Theme.ink; height: 44; verticalAlignment: Text.AlignVCenter }
        Link { text: i18n("Privacy Policy"); url: Theme.privacyUrl }
    }
    Txt {
        id: line
        objectName: "operatorLine"
        width: root.width
        text: Theme.operatorLine.replace("Ky Technologies", "Ky\u00a0Technologies")
        color: Theme.inkMuted
        horizontalAlignment: Text.AlignHCenter
        size: 12
        fontSizeMode: Text.HorizontalFit
        minimumPixelSize: Theme.px(10)
        wrapMode: Text.WordWrap
        height: implicitHeight
    }
}
