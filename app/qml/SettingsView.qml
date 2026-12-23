import QtQuick
import com.kysecurity.notes

Rectangle {
    id: root
    property var app
    property var keys: []
    property var shares: []
    color: Theme.bg
    function loadKeys() { app.ask("colleagues", {}, r => keys = r) }
    function loadShares() { Core.call("shares", {}, (r, e) => { if (!e) shares = r }) }
    Component.onCompleted: { loadKeys(); if (!app.info.demo) loadShares() }

    component Section: Column {
        property string heading
        default property alias body: inner.data
        width: parent ? parent.width : 0
        spacing: 10
        Txt { text: parent.heading; size: 17; font.weight: Font.DemiBold; Accessible.role: Accessible.Heading }
        Rectangle {
            width: parent.width
            height: inner.height + 28
            radius: 10
            color: Theme.panel
            border.color: Theme.line
            Column { id: inner; x: 14; y: 14; width: parent.width - 28; spacing: 12 }
        }
    }
    component Fact: Column {
        property string name
        property string value
        width: parent ? parent.width : 0
        visible: value !== ""
        Txt { text: parent.name; size: 13; color: Theme.inkMuted }
        Txt { width: parent.width; text: parent.value; wrapMode: Text.Wrap }
    }

    Item {
        id: head
        width: parent.width
        height: 60
        IconBtn { id: backBtn; objectName: "settingsBack"; x: 4; anchors.verticalCenter: parent.verticalCenter; glyph: "back"; label: i18n("Back"); onClicked: root.app.view = "notes" }
        Txt { x: backBtn.width + 8; anchors.verticalCenter: parent.verticalCenter; text: i18n("Settings"); size: 19; font.weight: Font.DemiBold; Accessible.role: Accessible.Heading }
    }
    Flickable {
        id: flick
        objectName: "settingsScroll"
        anchors.top: head.bottom
        anchors.bottom: parent.bottom
        width: parent.width
        contentHeight: column.height + 32
        clip: true
        boundsBehavior: Flickable.StopAtBounds
        Column {
            id: column
            width: Math.min(parent.width - 24, Theme.px(640))
            anchors.horizontalCenter: parent.horizontalCenter
            topPadding: 8
            spacing: 26

            Section {
                heading: i18n("Account")
                Fact { name: i18n("Signed in as"); value: root.app.info.demo ? i18n("Demo mode, offline sample data") : root.app.info.username || "" }
                Fact { name: i18n("Server"); value: root.app.info.origin || "" }
                Notice { visible: !root.app.info.demo && text !== ""; tone: "warning"; text: root.app.info.problem || "" }
                Notice {
                    visible: root.app.status.expired === true
                    tone: "danger"
                    text: i18n("Your session ended. Sign in again to keep syncing. Unsent changes are kept.")
                    PushBtn { text: i18n("Sign in again"); onClicked: root.app.names.ask({ title: i18n("Sign in again"), hint: i18n("%1 on %2", root.app.info.username, root.app.server), label: i18n("Password"), action: i18n("Sign in"), secret: true,
                        done: typed => root.app.signIn({ origin: root.app.info.origin, username: root.app.info.username, password: typed }, (error, asked) => error ? asked || root.app.fail(error) : root.app.refreshState(() => root.app.refresh())) }) }
                }
                Notice { visible: (root.app.status.problem || "") !== ""; tone: "warning"; text: root.app.status.problem || "" }
                Notice { visible: (root.app.status.damaged || 0) > 0; tone: "danger"; text: i18n("Some unsent changes on this device could not be read. They are still in the app's data folder.") }
                PushBtn { glyph: "log-out"; text: root.app.info.demo ? i18n("Exit demo") : i18n("Sign out"); onClicked: root.app.signOut() }
            }

            Section {
                heading: i18n("Appearance")
                Txt { text: i18n("Colours"); size: 13; color: Theme.inkMuted }
                Flow {
                    width: parent.width
                    spacing: 8
                    Repeater {
                        model: Theme.pairs
                        Choice { required property var modelData; objectName: "pair-" + modelData.id; text: modelData.name; checked: Theme.pair === modelData.id; onClicked: Theme.pair = modelData.id }
                    }
                }
                Txt { text: i18n("Light or dark"); size: 13; color: Theme.inkMuted }
                Flow {
                    width: parent.width
                    spacing: 8
                    Repeater {
                        model: [{ id: "system", name: i18n("Match system") }, { id: "light", name: i18n("Light") }, { id: "dark", name: i18n("Dark") }]
                        Choice { required property var modelData; objectName: "mode-" + modelData.id; text: modelData.name; checked: Theme.mode === modelData.id; onClicked: Theme.mode = modelData.id }
                    }
                }
            }

            Section {
                heading: i18n("Colleague keys")
                Txt { width: parent.width; wrapMode: Text.WordWrap; color: Theme.ink; size: 14; text: i18n("Keys this device trusts in shared notebooks. Fingerprints and safety numbers are computed here, not taken from the server.") }
                Fact { name: i18n("Your fingerprint"); value: root.app.info.ownFingerprint || "" }
                Txt { visible: root.keys.length === 0; width: parent.width; wrapMode: Text.WordWrap; text: i18n("No colleague keys yet. A key is saved the first time you open a notebook someone shares with you.") }
                Repeater {
                    model: root.keys
                    Column {
                        id: key
                        required property var modelData
                        width: parent.width
                        spacing: 8
                        Rectangle { width: parent.width; height: 1; color: Theme.line }
                        Txt { width: parent.width; text: key.modelData.name; font.weight: Font.DemiBold; wrapMode: Text.Wrap }
                        Txt {
                            width: parent.width
                            text: key.modelData.changedTo ? i18n("Encryption key changed") : key.modelData.verified ? i18n("Verified") : i18n("Not verified")
                            color: key.modelData.changedTo ? Theme.danger : key.modelData.verified ? Theme.success : Theme.warning
                            size: 14
                            font.weight: Font.DemiBold
                        }
                        Fact { name: i18n("Fingerprint"); value: key.modelData.fingerprint }
                        Fact { name: i18n("Changed to"); value: key.modelData.changedFingerprint }
                        Fact { visible: !key.modelData.changedTo && value !== ""; name: i18n("Safety number"); value: key.modelData.safetyNumber }
                        PushBtn {
                            visible: !key.modelData.verified && !key.modelData.changedTo
                            text: i18n("Mark as verified")
                            onClicked: root.app.confirm.ask({ title: i18n("Mark %1 as verified?", key.modelData.name), danger: false, action: i18n("Mark as verified"),
                                message: i18n("Safety number: %1\n\nOnly if %2 read you exactly this number, in person or on a call you trust. Their Settings, Colleague keys shows it for you.", key.modelData.safetyNumber, key.modelData.name),
                                done: () => root.app.ask("verify", { user: key.modelData.userId, key: key.modelData.pinned }, () => root.loadKeys()) })
                        }
                        PushBtn {
                            visible: key.modelData.changedTo !== ""
                            kind: "danger"
                            text: i18n("Trust new key")
                            onClicked: root.app.confirm.ask({ title: i18n("Trust the new encryption key of %1?", key.modelData.name), action: i18n("Trust new key"),
                                message: i18n("New: %1\n\nWas: %2\n\nA password reset or account recovery changes it; so would a server substituting its own key. Compare the new fingerprint with %3 in person before trusting it.", key.modelData.changedFingerprint, key.modelData.fingerprint, key.modelData.name),
                                done: () => root.app.ask("trustKey", { user: key.modelData.userId, key: key.modelData.changedTo }, () => root.loadKeys()) })
                        }
                    }
                }
            }

            Section {
                heading: i18n("Shared links")
                visible: root.app.info.signedIn === true
                Txt { visible: root.shares.length === 0; width: parent.width; wrapMode: Text.WordWrap; text: i18n("No share links are active.") }
                Repeater {
                    model: root.shares
                    ListRow {
                        id: share
                        required property var modelData
                        glyph: "link"
                        text: i18n("Made %1", new Date(modelData.createdAt).toLocaleDateString(Qt.locale(), Locale.ShortFormat))
                        note: i18n("Works until %1", new Date(modelData.expiresAt).toLocaleString(Qt.locale(), Locale.ShortFormat))
                        onClicked: revoke()
                        function revoke() {
                            root.app.confirm.ask({ title: i18n("Turn off this link?"), message: i18n("Nobody can open it any more."), action: i18n("Turn off"),
                                done: () => root.app.ask("revokeShare", { id: share.modelData.id }, () => root.loadShares()) })
                        }
                        IconBtn { glyph: "trash"; label: i18n("Turn off link"); onClicked: share.revoke() }
                    }
                }
            }

            Section {
                heading: i18n("About")
                Fact { name: i18n("Version"); value: Theme.version }
            }
            LegalFooter { width: parent.width }
        }
    }
}
