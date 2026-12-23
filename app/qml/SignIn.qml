import QtQuick
import com.kysecurity.notes

Flickable {
    id: root
    property var app
    readonly property bool hosted: app.info.hosted === true
    // In a Krotri build the address form is the second choice, opened by its own button.
    property bool selfHosted: false
    readonly property bool typing: !unfinished && (!hosted || selfHosted)
    readonly property bool unfinished: app.info.unfinished === true // the last sign-out: nobody signs in before it is
    property bool krotriAddress: false // typed into the self-hosted form, where it must not be used
    property bool busy: false
    property string problem
    contentHeight: column.height
    boundsBehavior: Flickable.StopAtBounds
    clip: true

    function choose(own) {
        selfHosted = own
        problem = ""
        password.text = ""
        contentY = 0
        if (own)
            server.input.forceActiveFocus()
        else
            root.forceActiveFocus()
    }
    function forget() {
        choose(false)
        busy = krotriAddress = false
        server.text = user.text = ""
    }
    // Before a password is typed: is this Krotri's own address?
    function check() {
        problem = ""
        Core.call("checkServer", { origin: server.text }, result => {
            krotriAddress = result !== undefined && result !== null && result.krotri === true
            if (krotriAddress)
                password.text = ""
        })
    }
    function signIn() {
        if (busy || krotriAddress)
            return
        busy = true
        problem = ""
        root.app.signIn({ origin: server.text, username: user.text.trim(), password: password.text }, error => {
            busy = false
            if (error) {
                problem = error.message
                return
            }
            choose(false)
            root.app.refreshState()
        })
    }
    // Keeps the field being typed in above the keyboard.
    function show(item) {
        const y = item.mapToItem(column, 0, 0).y
        if (y + item.height + 24 > contentY + height || y < contentY)
            contentY = Math.max(0, Math.min(contentHeight - height, y - height / 3))
    }
    Shortcut { sequences: ["Escape", StandardKey.Back]; enabled: root.visible && root.hosted && root.selfHosted && !root.busy && !root.app.covered; onActivated: root.choose(false) }
    onHeightChanged: {
        for (const f of [server, user, password])
            if (typing && f.input.activeFocus)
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
                objectName: "appIcon"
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
            Notice { objectName: "coreProblem"; visible: text !== ""; tone: root.unfinished ? "danger" : "warning"; text: root.app.info.problem || "" }
            PushBtn {
                objectName: "finishSignOut"
                visible: root.unfinished
                width: parent.width
                kind: "primary"
                enabled: !root.busy
                text: root.busy ? i18n("Signing out…") : i18n("Try to sign out again")
                onClicked: {
                    root.busy = true
                    Core.call("signOut", {}, () => { root.busy = false; root.app.refreshState() })
                }
            }

            Column {
                width: parent.width
                spacing: 14
                visible: root.typing
                Txt {
                    visible: root.hosted
                    width: parent.width
                    text: i18n("Sign in to a KyNotes server that you or your organisation runs. Your %1 does not work here.", Theme.accountName)
                    color: Theme.ink
                    size: 14
                    wrapMode: Text.WordWrap
                    horizontalAlignment: Text.AlignHCenter
                }
                Field { id: server; objectName: "serverField"; enabled: !root.busy; onTextChanged: root.check(); width: parent.width; label: i18n("Server address"); placeholder: "https://notes.example.com"; input.inputMethodHints: Qt.ImhUrlCharactersOnly | Qt.ImhNoAutoUppercase; onAccepted: user.input.forceActiveFocus() }
                Notice { objectName: "krotriAddress"; visible: root.krotriAddress; tone: "danger"; text: i18n("That address belongs to Krotri. Go back and use your %1. Never type its password here.", Theme.accountName) }
                Field { id: user; objectName: "userField"; enabled: !root.krotriAddress; width: parent.width; label: i18n("Email or username"); input.inputMethodHints: Qt.ImhNoAutoUppercase | Qt.ImhNoPredictiveText; onAccepted: password.input.forceActiveFocus() }
                Field { id: password; objectName: "passwordField"; enabled: !root.krotriAddress; width: parent.width; label: i18n("Password"); secret: true; onAccepted: root.signIn() }
                Notice { objectName: "signInProblem"; visible: text !== ""; tone: "danger"; text: root.problem }
                PushBtn {
                    objectName: "signInButton"
                    width: parent.width
                    kind: "primary"
                    enabled: !root.busy && !root.krotriAddress && server.text.trim() !== "" && user.text.trim() !== "" && password.text !== ""
                    text: root.busy ? i18n("Signing in…") : i18n("Sign in")
                    onClicked: root.signIn()
                }
                PushBtn {
                    objectName: "backToAccount"
                    visible: root.hosted
                    width: parent.width
                    enabled: !root.busy
                    text: i18n("Back to %1", Theme.accountName)
                    onClicked: root.choose(false)
                }
            }
            Column {
                width: parent.width
                spacing: 14
                visible: !root.typing && !root.unfinished
                PushBtn {
                    objectName: "hostedSignIn"
                    width: parent.width
                    kind: "primary"
                    enabled: false
                    text: i18n("Sign-in on Linux is not available yet")
                }
                Txt {
                    width: parent.width
                    text: i18n("Signing in with your %1 is not ready on Linux yet.", Theme.accountName)
                    color: Theme.ink
                    size: 14
                    wrapMode: Text.WordWrap
                    horizontalAlignment: Text.AlignHCenter
                }
                PushBtn {
                    objectName: "useSelfHosted"
                    width: parent.width
                    text: i18n("Use a self-hosted server")
                    onClicked: root.choose(true)
                }
            }
            PushBtn {
                objectName: "tryDemo"
                visible: !root.unfinished && (!root.hosted || !root.selfHosted)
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
