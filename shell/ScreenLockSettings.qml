import QtQuick
import QtQuick.Layouts
import Quickshell

// Settings, Screen lock: how long the computer waits, unused, before it
// locks the screen and before it turns the screen off; the lock before
// sleep (always on, shown only); and what the session's idle process uses
// right now. Every change goes to the daemon (idle.set: this program and
// the shell UI only, never right after agent input), which saves it in
// ~/.config/basalt/screen-lock.conf and restarts the idle process, so it
// applies at once. A computer may have a policy
// (/etc/basalt/screen-lock.conf) that caps the lock time: the longer
// choices are then shown but cannot be chosen.
ColumnLayout {
    id: page
    spacing: Theme.s4

    property var st: null
    property bool busy: false
    property string status: ""
    property bool statusError: false
    // Which section the status line is shown under: "lock" or "off".
    property string statusAt: ""
    // Why the state could not be read (an older daemon after an update:
    // Bus gives its "restart the shell" message).
    property string loadError: ""
    readonly property bool shown: visible && Ui.settings
    readonly property bool ok: page.st !== null
    readonly property bool policy: page.ok && page.st.policy && page.st.policy.present === true

    Connections {
        target: Bus
        function onEvent(name, data) { if (name === "idle") page.st = data; }
        // A restarted daemon (the shell restarted after an update while
        // this page stayed open): read the state again.
        function onVersionChanged() { if (page.shown) page.load(); }
        function onConnectedChanged() { if (page.shown && Bus.connected) page.load(); }
    }

    function load() {
        Bus.call("idle.state", {}, (ok, res) => {
            if (ok) { page.st = res; page.loadError = ""; }
            else page.loadError = String(res);
        });
    }
    function minutesText(m) {
        return m === 0 ? Tr.t("Never") : Tr.n("%1 minute", "%1 minutes", m);
    }
    function set(change, at, good) {
        page.busy = true;
        page.statusAt = at;
        Bus.call("idle.set", change, (ok, res) => {
            page.busy = false;
            // With another idle process still running (started before an
            // update) the new time is not the whole story: say so.
            if (ok) {
                page.st = res;
                const others = (res && res.others) ? res.others.length : 0;
                page.status = others > 0 ? Tr.t("Saved. Another idle process also runs until you log out and in: see In effect below.") : good;
                page.statusError = others > 0;
            }
            else { page.status = String(res); page.statusError = true; page.load(); }
        });
    }
    // What runs now, in one sentence.
    readonly property string effectiveText: {
        if (!page.ok) return "";
        if (!page.st.session) return Tr.t("This session has no idle lock (a nested or headless session). The times apply to your desktop sessions.");
        const e = page.st.effective;
        if (!page.st.running || !e) return Tr.t("The idle lock is not running right now.");
        const lock = e.lock_seconds > 0 ? Tr.t("locks after %1").arg(page.minutesText(Math.round(e.lock_seconds / 60))) : Tr.t("does not lock on idle");
        const off = e.screen_off_seconds > 0 ? Tr.t("turns the screen off after %1").arg(page.minutesText(Math.round(e.screen_off_seconds / 60))) : Tr.t("does not turn the screen off");
        const sleep = e.lock_before_sleep ? Tr.t("locks before sleep") : Tr.t("does not lock before sleep");
        return Tr.t("In effect now: the session %1, %2, and %3.").arg(lock).arg(off).arg(sleep);
    }

    onShownChanged: if (shown) { page.status = ""; page.load(); }

    Txt { text: Tr.t("Screen lock"); role: "display" }
    Txt {
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted
        text: Tr.t("When the computer is not used for a while, the screen locks and your password is needed to come back.")
    }
    Txt {
        visible: page.loadError !== "" && !page.ok
        objectName: "e2e:screenlock-load-error"
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.warning
        text: page.loadError
    }

    // ---- Lock after ----------------------------------------------------
    Section { title: Tr.t("Lock the screen after"); visible: page.ok }
    NavFlow {
        visible: page.ok
        Layout.fillWidth: true
        spacing: Theme.s2
        Accessible.name: Tr.t("Lock the screen after")
        Repeater {
            model: page.ok ? page.st.lock_choices : []
            delegate: Btn {
                required property var modelData
                text: page.minutesText(modelData.minutes)
                variant: "outline"
                checkable: true
                e2e: "screenlock-lock-" + (modelData.minutes === 0 ? "never" : modelData.minutes)
                active: page.st.settings.lock_minutes === modelData.minutes
                enabled: modelData.allowed && !page.busy
                accessibleName: text + (modelData.allowed ? "" : ", " + Tr.t("limited by this computer's policy"))
                onClicked: page.set({ lock_minutes: modelData.minutes }, "lock",
                                    modelData.minutes === 0 ? Tr.t("The screen no longer locks on idle. It still locks before sleep.")
                                                            : Tr.t("The screen now locks after %1.").arg(page.minutesText(modelData.minutes)))
            }
        }
    }
    Txt {
        visible: page.policy
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"; color: Theme.textMuted
        text: !page.policy ? "" : (page.st.policy.max_lock_minutes > 0
              ? Tr.t("Longer times and Never are limited by this computer's policy (at most %1).").arg(page.minutesText(page.st.policy.max_lock_minutes))
              : Tr.t("Never is limited by this computer's policy."))
    }
    Status { at: "lock" }

    // ---- Screen off after ----------------------------------------------
    // Experimental (0.12.0): a known issue on some laptops with two
    // graphics cards is under investigation; Never stays the default.
    Section { title: Tr.t("Turn the screen off after (experimental)"); visible: page.ok }
    NavFlow {
        visible: page.ok
        Layout.fillWidth: true
        spacing: Theme.s2
        Accessible.name: Tr.t("Turn the screen off after (experimental)")
        Repeater {
            model: page.ok ? page.st.screen_off_choices : []
            delegate: Btn {
                required property var modelData
                text: page.minutesText(modelData.minutes)
                variant: "outline"
                checkable: true
                e2e: "screenlock-off-" + (modelData.minutes === 0 ? "never" : modelData.minutes)
                active: page.st.settings.screen_off_minutes === modelData.minutes
                enabled: !page.busy
                onClicked: page.set({ screen_off_minutes: modelData.minutes }, "off",
                                    modelData.minutes === 0 ? Tr.t("The screen no longer turns off on idle.")
                                                            : Tr.t("The screen now turns off after %1.").arg(page.minutesText(modelData.minutes)))
            }
        }
    }
    Txt {
        visible: page.ok
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"; color: Theme.textMuted
        text: Tr.t("Moving the mouse or pressing a key turns it back on.")
    }
    Txt {
        visible: page.ok
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"; color: Theme.textMuted
        text: Tr.t("Known issue, under investigation: on some laptops with two graphics cards this may not work as expected. Never is the default.")
    }
    Status { at: "off" }

    // ---- Before sleep --------------------------------------------------
    Section { title: Tr.t("Before sleep") }
    RowLayout {
        Layout.fillWidth: true
        spacing: Theme.s3
        Txt {
            Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
            text: Tr.t("Lock the screen before the computer sleeps")
        }
        Txt { text: Tr.t("Always on"); color: Theme.textMuted; objectName: "e2e:screenlock-before-sleep" }
    }
    Txt {
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"; color: Theme.textMuted
        text: Tr.t("This cannot be turned off.")
    }

    // ---- In effect -----------------------------------------------------
    Section { title: Tr.t("In effect"); visible: page.ok }
    Txt {
        visible: page.ok
        objectName: "e2e:screenlock-effective"
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
        text: page.effectiveText
        Accessible.role: Accessible.StaticText
        Accessible.name: text
    }
    Txt {
        visible: page.ok && page.st.session && page.st.running && !page.st.matches && (page.st.others || []).length === 0
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"; color: Theme.warning
        text: Tr.t("The idle lock does not use the saved times yet.")
    }
    // The daemon's problems: the idle lock not running, another idle
    // process outside it, a file it could not read.
    Repeater {
        model: page.ok ? (page.st.problems || []) : []
        delegate: Txt {
            required property var modelData
            required property int index
            objectName: "e2e:screenlock-problem-" + index
            Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"; color: Theme.warning
            text: String(modelData)
        }
    }
    Txt {
        visible: page.ok
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"; color: Theme.textMuted
        text: !page.ok ? "" : (page.policy
              ? Tr.t("This computer's policy applies (%1).").arg("/etc/basalt/screen-lock.conf")
              : Tr.t("No computer policy applies."))
    }

    // The status line, shown under the section its change is about.
    component Status: Txt {
        property string at
        visible: page.status !== "" && page.statusAt === at
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
        color: page.statusError ? Theme.warning : Theme.textMuted
        text: visible ? page.status : ""
        Accessible.role: Accessible.StaticText
        Accessible.name: text
    }

    component Section: Txt {
        property string title
        text: title
        role: "large"
        font.weight: Font.DemiBold
        topPadding: Theme.s2
    }
}
