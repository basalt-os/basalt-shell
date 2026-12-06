import QtQuick
import QtQuick.Layouts

// Settings, About: GNOME as the fallback session. Shown when GNOME is
// installed (basalt-desktop-gnome-fallback). GNOME cannot lock the screen
// when the Basalt login screen (greetd) starts the sessions, so while the
// person uses GNOME, GNOME's own login screen (GDM) should start instead.
// The switch is a system change: the system assistant stores the
// desktop.fallback proposal, it is shown here, and the person applies it
// with an administrator's password (or the approval gate). It takes
// effect at the next restart and goes back the same way (here, or
// `basalt fallback basalt` in a terminal from GNOME).
ColumnLayout {
    id: fb
    spacing: Theme.s2

    property var info: null
    property var proposal: null
    property string target: ""
    property bool busy: false
    property string status: ""
    property bool statusError: false

    readonly property bool gdmActive: info !== null && info.display_manager === "gdm"
    // The login screen of the next start is not Basalt's (GDM after
    // basalt fallback gnome, or another display manager): said at the top
    // of the section, with the way back. The daemon also tells it once in
    // a notification that opens this page.
    readonly property string backCommand: "sudo basalt fallback basalt --apply"
    readonly property bool otherLogin: info !== null && (info.display_manager || "") !== "" && info.display_manager !== "greetd"

    function load() {
        Bus.call("fallback.state", {}, (ok, res) => { if (ok) fb.info = res; });
    }
    function propose(t) {
        fb.busy = true; fb.status = ""; fb.statusError = false; fb.target = t;
        Bus.call("fallback.propose", { target: t }, (ok, res) => {
            fb.busy = false;
            if (ok) fb.proposal = res;
            else { fb.status = String(res); fb.statusError = true; }
        });
    }
    function decide(apply) {
        if (!fb.proposal) return;
        if (!apply) { fb.proposal = null; return; }
        fb.busy = true; fb.statusError = false;
        fb.status = Tr.t("Waiting for your password.");
        Bus.assistantApply(fb.proposal.id, fb.proposal.code, (ok, res) => {
            fb.busy = false;
            const good = ok && res.ok;
            fb.statusError = !good;
            fb.status = good ? (fb.target === "gnome"
                                ? Tr.t("Done. GNOME's login screen starts from the next restart. To come back, use this page or run basalt fallback basalt.")
                                : Tr.t("Done. The Basalt login screen starts from the next restart."))
                             : Tr.t("Nothing was changed, or not everything worked: %1").arg(ok && res.output ? res.output : String(res));
            fb.proposal = null;
            Bus.refreshAssistant();
            fb.load();
        });
    }
    // Read again each time About is shown (GNOME may have been installed
    // since); the section itself is hidden until GNOME is there.
    Connections {
        target: Ui
        function onSettingsPageChanged() { if (Ui.settingsPage === "about") fb.load(); }
        function onSettingsChanged() { if (Ui.settings && Ui.settingsPage === "about") fb.load(); }
    }
    Component.onCompleted: load()

    visible: info !== null && (info.gnome || otherLogin)

    Txt { text: fb.info !== null && fb.info.gnome ? Tr.t("GNOME as a fallback") : Tr.t("Login screen"); role: "large"; font.weight: Font.DemiBold; topPadding: Theme.s2 }

    // Next start: not the Basalt login screen.
    Rectangle {
        visible: fb.otherLogin
        objectName: "e2e:fallback-next-start"
        Layout.fillWidth: true
        implicitHeight: nextCol.implicitHeight + Theme.s3 * 2
        radius: Theme.radiusMd
        color: Theme.alpha(Theme.warning, 0.10)
        border.width: 1
        border.color: Theme.alpha(Theme.warning, 0.55)
        ColumnLayout {
            id: nextCol
            anchors.left: parent.left; anchors.right: parent.right; anchors.top: parent.top
            anchors.margins: Theme.s3
            spacing: Theme.s2
            RowLayout {
                spacing: Theme.s2
                Icon { name: "warning"; color: Theme.warning; size: Theme.fontSize * 1.4 }
                Txt {
                    Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; font.weight: Font.DemiBold
                    text: fb.gdmActive ? Tr.t("At the next start, GNOME's login screen opens, not Basalt's.")
                                       : Tr.t("At the next start, the login screen of %1 opens, not Basalt's.").arg(fb.info ? fb.info.display_manager : "")
                }
            }
            Txt {
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
                text: fb.gdmActive ? Tr.t("It was switched with basalt fallback gnome (or on this page) so that GNOME can lock its screen. Basalt still starts from there: choose Basalt in that screen's session list. Nothing changes until the computer restarts.")
                                   : Tr.t("Basalt may still start from there if that screen lists its sessions. Nothing changes until the computer restarts.")
            }
            Txt {
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted
                text: fb.gdmActive ? Tr.t("To go back: Use the Basalt login screen again, below (it asks for an administrator's password), or in a terminal:")
                                   : Tr.t("To go back, in a terminal:")
            }
            Txt {
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "mono"
                // A command, the same in every language.
                text: fb.backCommand
            }
        }
    }
    Txt {
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted
        text: Tr.t("GNOME is installed next to Basalt. It cannot lock the screen when the Basalt login screen starts it: while you use GNOME, let GNOME's login screen (GDM) start instead. The change takes effect at the next restart, and you can switch back the same way.")
    }
    Txt {
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
        text: fb.gdmActive ? Tr.t("Login screen now: GNOME's (GDM).") : Tr.t("Login screen now: Basalt's.")
    }
    Txt {
        visible: fb.info !== null && !fb.info.gdm
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.warning
        text: Tr.t("GNOME's login screen (GDM) is not installed.")
    }
    Btn {
        visible: fb.proposal === null
        enabled: !fb.busy && (fb.gdmActive || (fb.info !== null && fb.info.gdm))
        icon: "shield"; variant: "outline"
        e2e: fb.gdmActive ? "fallback-basalt" : "fallback-gnome"
        text: fb.gdmActive ? Tr.t("Use the Basalt login screen again") : Tr.t("Use GNOME's login screen")
        onClicked: fb.propose(fb.gdmActive ? "basalt" : "gnome")
    }

    // The stored proposal, confirmed here.
    Rectangle {
        visible: fb.proposal !== null
        Layout.fillWidth: true
        implicitHeight: confirmCol.implicitHeight + Theme.s3 * 2
        radius: Theme.radiusMd; color: Theme.bg; border.width: 1; border.color: Theme.border
        ColumnLayout {
            id: confirmCol
            anchors.left: parent.left; anchors.right: parent.right; anchors.top: parent.top
            anchors.margins: Theme.s3
            spacing: Theme.s2
            Txt {
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; font.weight: Font.DemiBold
                text: fb.target === "gnome" ? Tr.t("Use GNOME's login screen (GDM) from the next restart?")
                                            : Tr.t("Use the Basalt login screen from the next restart?")
            }
            Txt {
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"; color: Theme.textMuted
                text: Tr.t("This changes the whole computer, so it needs an administrator's password. Nothing changes in the sessions running now.")
            }
            Txt {
                visible: fb.proposal !== null && !!fb.proposal.report
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "mono"; color: Theme.textMuted
                text: fb.proposal ? fb.proposal.report : ""
                maximumLineCount: 12
            }
            Flow {
                Layout.fillWidth: true
                layoutDirection: Qt.RightToLeft
                spacing: Theme.s2
                Btn { text: Tr.t("Switch at the next restart"); icon: "check"; variant: "primary"; e2e: "fallback-confirm"; enabled: !fb.busy; onClicked: fb.decide(true) }
                Btn { text: Tr.t("Not now"); variant: "outline"; e2e: "fallback-cancel"; enabled: !fb.busy; onClicked: fb.decide(false) }
            }
        }
    }

    Txt {
        visible: fb.status !== ""
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
        color: fb.statusError ? Theme.danger : Theme.textMuted
        text: fb.status
    }
}
