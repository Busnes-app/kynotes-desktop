import QtQuick
import com.kysecurity.notes

Sheet {
    id: sheet
    property var editor
    property var range: null
    property string before
    title: before === "" ? i18n("Add link") : i18n("Edit link")
    function ask(selection, href) {
        range = selection
        before = href
        field.text = href
        open()
        field.input.forceActiveFocus()
    }
    function forget() {
        close()
        range = null
        before = field.text = ""
    }
    function save(href) {
        close()
        if (href !== "" && !/^[a-z]+:/i.test(href))
            href = "https://" + href
        editor.apply({ op: "link", path: range.path, start: range.start, end: range.end, href: href })
    }
    Field { id: field; width: parent.width; label: i18n("Link address"); placeholder: "https://"; input.inputMethodHints: Qt.ImhUrlCharactersOnly | Qt.ImhNoAutoUppercase; onAccepted: if (text.trim() !== "") sheet.save(text.trim()) }
    Buttons {
        PushBtn { kind: "primary"; text: i18n("Save"); enabled: field.text.trim() !== ""; onClicked: sheet.save(field.text.trim()) }
        PushBtn { visible: sheet.before !== ""; text: i18n("Open"); glyph: "open"; onClicked: { if (/^(https?|mailto):/i.test(sheet.before)) Qt.openUrlExternally(sheet.before); sheet.close() } }
        PushBtn { visible: sheet.before !== ""; text: i18n("Remove link"); kind: "danger"; onClicked: sheet.save("") }
        PushBtn { text: i18n("Cancel"); onClicked: sheet.close() }
    }
}
