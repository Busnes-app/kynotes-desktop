import QtQuick

// The buttons at the foot of a sheet: side by side, or stacked when they do not fit.
Flow {
    width: parent ? parent.width : implicitWidth
    layoutDirection: Qt.RightToLeft
    spacing: 8
}
