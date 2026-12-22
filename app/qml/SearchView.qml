import QtQuick
import com.kysecurity.notes

Rectangle {
    id: root
    property var app
    property var hits: []
    property int seq: 0
    color: Theme.bg
    function run() {
        const mine = ++seq
        Core.call("search", { query: field.text }, (r, e) => { if (mine === seq) hits = e ? [] : r })
    }
    Item {
        id: head
        width: parent.width
        height: 60
        IconBtn { id: backBtn; x: 4; anchors.verticalCenter: parent.verticalCenter; glyph: "back"; label: i18n("Back"); onClicked: root.app.view = "notes" }
        Field {
            id: field
            objectName: "searchField"
            x: backBtn.width + 8
            width: Math.min(parent.width - x - 12, Theme.px(640))
            anchors.verticalCenter: parent.verticalCenter
            placeholder: i18n("Search titles and notes")
            input.onTextChanged: wait.restart()
            onAccepted: root.run()
        }
        Timer { id: wait; interval: 180; onTriggered: root.run() }
    }
    Component.onCompleted: field.input.forceActiveFocus()
    ListView {
        id: list
        anchors.top: head.bottom
        anchors.bottom: parent.bottom
        x: 8
        width: Math.min(parent.width - 16, Theme.px(760))
        clip: true
        spacing: 2
        boundsBehavior: Flickable.StopAtBounds
        model: root.hits
        header: Txt {
            width: list.width
            leftPadding: 12; rightPadding: 12; topPadding: 6; bottomPadding: 12
            size: 13
            color: Theme.inkMuted
            wrapMode: Text.WordWrap
            text: field.text.trim() !== "" && root.hits.length === 0 ? i18n("Nothing found on this device.") : i18n("Searches the notes on this device only. Nothing is sent to the server.")
        }
        delegate: ListRow {
            required property var modelData
            width: list.width
            glyph: "page"
            strong: true
            text: modelData.title !== "" ? modelData.title : i18n("Untitled page")
            note: modelData.notebookName + " › " + modelData.sectionTitle + (modelData.snippet !== "" ? " · " + modelData.snippet : "")
            onClicked: root.app.reveal(modelData)
        }
    }
}
