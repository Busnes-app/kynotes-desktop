import QtQuick
import QtQuick.Controls.Basic as C
import com.kysecurity.notes

// The page as it lies in the web editor: text boxes where they were put, ink over them. A pen, a
// finger or a mouse draws; the hand tool scrolls.
Item {
    id: root
    property var editor
    readonly property var view: editor.page ? editor.page.view : null
    property string tool: "hand"
    property string colour: "ink"
    property real size: 4
    property real manual: 0 // zoom chosen by the user, or 0 to fit the width
    readonly property real pageWidth: Math.max(340, ink.extent.width + 24, ...(view ? view.boxes.map(b => b.x + b.width + 24) : []))
    readonly property real zoom: manual > 0 ? manual : Math.min(1, width / pageWidth)
    readonly property var colours: ["ink", "blue", "red", "green", "orange", "yellow"]
    function inkColour(name) { return name === "ink" ? Theme.inkStrong : Theme.section(name) }
    onVisibleChanged: if (visible) { manual = 0; tool = "hand" }

    Flickable {
        id: flick
        objectName: "drawArea"
        anchors.top: parent.top
        anchors.bottom: bar.visible ? bar.top : parent.bottom
        width: parent.width
        clip: true
        interactive: root.tool === "hand"
        boundsBehavior: Flickable.StopAtBounds
        contentWidth: Math.max(width, root.pageWidth * root.zoom)
        contentHeight: Math.max(height, (Math.max(boxes.childrenRect.height + boxes.childrenRect.y, ink.extent.height) + 400) * root.zoom)
        C.ScrollBar.vertical: C.ScrollBar {}
        C.ScrollBar.horizontal: C.ScrollBar {}
        Item {
            id: boxes
            transformOrigin: Item.TopLeft
            scale: root.zoom
            Repeater {
                model: root.visible && root.view ? root.view.boxes : []
                Column {
                    id: box
                    required property var modelData
                    x: modelData.x
                    y: modelData.y
                    width: modelData.width
                    Repeater {
                        model: root.view.blocks.filter(b => b.box === box.modelData.box)
                        BlockRow {
                            required property var modelData
                            width: box.width
                            b_path: modelData.path
                            b_depth: modelData.depth
                            b_type: modelData.type
                            b_text: modelData.text
                            b_spans: modelData.spans
                            b_editable: modelData.editable
                            b_level: modelData.level || 0
                            b_checked: modelData.checked === true
                            b_ordinal: modelData.ordinal || 0
                            b_language: modelData.language || ""
                            b_url: modelData.url || ""
                            b_name: modelData.name || ""
                        }
                    }
                }
            }
        }
    }
    InkItem {
        id: ink
        objectName: "ink"
        anchors.fill: flick
        clip: true
        zoom: root.zoom
        origin: Qt.point(flick.contentX / root.zoom, flick.contentY / root.zoom)
        strokes: root.view ? root.view.strokes : []
        colours: { const c = {}; for (const n of root.colours) c[n] = inkColour(n); return c }
        HoverHandler { enabled: root.tool !== "hand"; cursorShape: Qt.CrossCursor }
        PointHandler {
            id: pen
            objectName: "pen"
            enabled: root.tool !== "hand"
            acceptedButtons: Qt.LeftButton
            // A mouse has no pressure, and many touch screens report none.
            function pressure() {
                const p = point.pressure
                return point.device && point.device.type === PointerDevice.Stylus && p > 0 ? p : p > 0 && p < 1 ? p : 0.5
            }
            function at() { return Qt.point(ink.origin.x + point.position.x / root.zoom, ink.origin.y + point.position.y / root.zoom) }
            property var erased: []
            function erase() {
                const p = at()
                const more = ink.at(p.x, p.y, 10 / root.zoom).filter(id => !erased.includes(id))
                if (more.length > 0) {
                    erased = erased.concat(more)
                    root.editor.apply({ op: "erase", ids: more })
                }
            }
            onActiveChanged: {
                if (active) {
                    erased = []
                    if (root.tool === "eraser") { erase(); return }
                    const p = at()
                    ink.begin(root.tool, root.colour, root.tool === "highlighter" ? root.size * 4.5 : root.size, p.x, p.y, pressure())
                } else if (root.tool === "pen" || root.tool === "highlighter") {
                    const stroke = ink.finish()
                    if (stroke.points.length > 0)
                        root.editor.apply({ op: "stroke", stroke: stroke })
                }
            }
            onPointChanged: {
                if (!active) return
                if (root.tool === "eraser") { erase(); return }
                const p = at()
                ink.extend(p.x, p.y, pressure())
            }
        }
    }

    Rectangle {
        id: bar
        visible: root.editor.canWrite
        anchors.bottom: parent.bottom
        width: parent.width
        height: tools.implicitHeight + 8
        color: Theme.panel
        Rectangle { width: parent.width; height: 1; color: Theme.line }
        Flow {
            id: tools
            y: 4
            x: Math.max(0, (parent.width - width) / 2)
            readonly property real cell: Math.max(44, Theme.px(44))
            readonly property int count: root.tool === "pen" || root.tool === "highlighter" ? 15 : 6
            width: cell * Math.min(count, Math.max(1, Math.floor(parent.width / cell)))
            IconBtn { glyph: "hand"; label: i18n("Scroll"); checked: root.tool === "hand"; onClicked: root.tool = "hand" }
            IconBtn { objectName: "penTool"; glyph: "pen"; label: i18n("Pen"); checked: root.tool === "pen"; onClicked: root.tool = "pen" }
            IconBtn { glyph: "highlighter"; label: i18n("Highlighter"); checked: root.tool === "highlighter"; onClicked: { root.tool = "highlighter"; if (root.colour === "ink") root.colour = "yellow" } }
            IconBtn { glyph: "eraser"; label: i18n("Eraser"); checked: root.tool === "eraser"; onClicked: root.tool = "eraser" }
            IconBtn { glyph: "zoom-out"; label: i18n("Smaller"); onClicked: root.manual = Math.max(0.25, root.zoom / 1.25) }
            IconBtn { glyph: "zoom-in"; label: i18n("Larger"); onClicked: root.manual = Math.min(3, root.zoom * 1.25) }
            Repeater {
                model: root.tool === "pen" || root.tool === "highlighter" ? root.colours : []
                Swatch {
                    required property string modelData
                    colour: root.inkColour(modelData)
                    label: modelData === "ink" ? i18n("Ink") : modelData
                    checked: root.colour === modelData
                    onClicked: root.colour = modelData
                }
            }
            Repeater {
                model: root.tool === "pen" || root.tool === "highlighter" ? [2, 4, 8] : []
                IconBtn {
                    required property int modelData
                    checked: root.size === modelData
                    label: i18n("Width %1", modelData)
                    onClicked: root.size = modelData
                    Rectangle { anchors.centerIn: parent; width: parent.modelData + 6; height: width; radius: width / 2; color: parent.checked ? Theme.accent : Theme.ink }
                }
            }
        }
    }
}
