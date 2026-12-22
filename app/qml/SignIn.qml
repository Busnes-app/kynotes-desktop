import QtQuick
import com.kysecurity.notes

Flickable {
    id: root
    property var app
    readonly property bool hosted: app.info.hosted === true
    property bool busy: false
    property string problem
    contentHeight: column.height
    boundsBehavior: Flickable.StopAtBounds
    clip: true

    function signIn() {
        if (busy)
            return
        busy = true
        problem = ""
        Core.call("signIn", { origin: server.text, username: user.text.trim(), password: password.text }, (result, error) => {
            busy = false
            if (error) {
                problem = error.message
                return
            }
            password.text = ""
            root.app.refreshState()
        })
    }
    // Keeps the field being typed in above the keyboard.
    function show(item) {
        const y = item.mapToItem(column, 0, 0).y
        if (y + item.height + 24 > contentY + height || y < contentY)
            contentY = Math.max(0, Math.min(contentHeight - height, y - height / 3))
    }
    onHeightChanged: {
        for (const f of [server, user, password])
            if (f.input.activeFocus)
                show(f)
    }

    Item {
        id: column
        width: root.width
        height: Math.max(root.height, form.implicitHeight + foot.implicitHeight + 72)
        Column {
            id: form
            width: Math.min(parent.width - 40, Theme.px(380))
            anchors.horizontalCenter: parent.horizontalCenter
            y: Math.max(28, (column.height - foot.implicitHeight - 24 - implicitHeight) / 2)
            spacing: 18
            Image {
                source: "qrc:/artwork/app.png"
                width: 72; height: 72
                sourceSize: Qt.size(144, 144)
                anchors.horizontalCenter: parent.horizontalCenter
            }
            Txt {
                width: parent.width
                text: Theme.appName
                size: 28
                font.weight: Font.Bold
                horizontalAlignment: Text.AlignHCenter
                Accessible.role: Accessible.Heading
            }
            Txt {
                width: parent.width
                text: i18n("End-to-end encrypted notebooks that sync privately across your devices.")
                color: Theme.ink
                wrapMode: Text.WordWrap
                horizontalAlignment: Text.AlignHCenter
            }
            Notice { visible: !root.hosted && text !== ""; tone: "warning"; text: root.app.info.problem || "" }

            Column {
                width: parent.width
                spacing: 14
                visible: !root.hosted
                Field { id: server; objectName: "serverField"; width: parent.width; label: i18n("Server address"); placeholder: "https://notes.example.com"; input.inputMethodHints: Qt.ImhUrlCharactersOnly | Qt.ImhNoAutoUppercase; onAccepted: user.input.forceActiveFocus() }
                Field { id: user; objectName: "userField"; width: parent.width; label: i18n("Email or username"); input.inputMethodHints: Qt.ImhNoAutoUppercase | Qt.ImhNoPredictiveText; onAccepted: password.input.forceActiveFocus() }
                Field { id: password; objectName: "passwordField"; width: parent.width; label: i18n("Password"); secret: true; onAccepted: root.signIn() }
                Notice { objectName: "signInProblem"; visible: text !== ""; tone: "danger"; text: root.problem }
                PushBtn {
                    width: parent.width
                    kind: "primary"
                    enabled: !root.busy && server.text.trim() !== "" && user.text.trim() !== "" && password.text !== ""
                    text: root.busy ? i18n("Signing in…") : i18n("Sign in")
                    onClicked: root.signIn()
                }
            }
            Column {
                width: parent.width
                spacing: 14
                visible: root.hosted
                PushBtn {
                    objectName: "hostedSignIn"
                    width: parent.width
                    kind: "primary"
                    enabled: false
                    text: i18n("Sign-in on Linux is not available yet")
                }
                Txt {
                    width: parent.width
                    text: i18n("Signing in with your %1 is not ready on Linux. Until then you can look around in the demo.", Theme.accountName)
                    color: Theme.ink
                    size: 14
                    wrapMode: Text.WordWrap
                    horizontalAlignment: Text.AlignHCenter
                }
            }
            PushBtn {
                objectName: "tryDemo"
                width: parent.width
                text: i18n("Try demo")
                onClicked: root.app.ask("demo", {}, () => root.app.refreshState())
            }
        }
        LegalFooter {
            id: foot
            width: Math.min(parent.width - 32, Theme.px(420))
            anchors.horizontalCenter: parent.horizontalCenter
            anchors.bottom: parent.bottom
            anchors.bottomMargin: 14
        }
    }
}
