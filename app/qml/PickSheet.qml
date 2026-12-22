import QtQuick
import com.kysecurity.notes

// Picks one of a list of {id, title, depth, glyph, dot}.
Sheet {
    id: sheet
    property var options: []
    property string selected
    property var done
    function ask(o) {
        title = o.title
        options = o.options
        selected = o.selected || ""
        done = o.done
        open()
    }
    function forget() {
        close()
        title = selected = ""
        options = []
        done = null
    }
    Column {
        width: parent.width
        Repeater {
            model: sheet.options
            ListRow {
                required property var modelData
                text: modelData.title
                indent: modelData.depth || 0
                glyph: modelData.glyph || ""
                dot: modelData.dot || null
                current: modelData.id === sheet.selected
                onClicked: { sheet.close(); sheet.done(modelData.id) }
            }
        }
    }
    Buttons {
        PushBtn { text: i18n("Cancel"); onClicked: sheet.close() }
    }
}
