import QtQuick
import QtQuick.Layouts
import "shot.js" as S

// Settings, Keyboard, Shortcuts: the keys that open the screenshot tool
// (Print, Shift+Print and Alt+Print by default) and the one that turns the
// touchpad on or off (none by default: the touchpad key does it). A row's keys button
// records the next key combination; Backspace turns the shortcut off,
// Escape keeps it. The daemon checks the keys (shortcuts.set: not a key
// the desktop already uses, not plain typing, not twice), keeps them in
// ~/.config/basalt/shortcuts.conf and binds them at once (sway) or
// through niri's include.
ColumnLayout {
    id: sc
    spacing: Theme.s3

    property var info: null
    property string recording: ""
    property string status: ""
    property bool statusError: false
    readonly property var rows: info ? (info.shortcuts || []) : []
    readonly property var titles: ({
        "screenshot.region": Tr.t("Screenshot of an area, with drawing tools"),
        "screenshot.display": Tr.t("Screenshot of the whole display"),
        "screenshot.window": Tr.t("Screenshot of the focused window"),
        "touchpad.toggle": Tr.t("Turn the touchpad on or off")
    })

    function load() {
        Bus.call("shortcuts.state", {}, (ok, res) => { if (ok) sc.info = res; });
    }
    Component.onCompleted: load()
    Component.onDestruction: if (sc.recording !== "") Ui.keyRecorder = null

    function save(id, keys) {
        const s = {};
        for (const r of sc.rows) s[r.id] = r.keys;
        s[id] = keys;
        Bus.call("shortcuts.set", s, (ok, res) => {
            if (ok) {
                sc.info = res;
                sc.status = keys === "" ? Tr.t("Turned off.") : Tr.t("Saved. %1 works at once.").arg(S.comboLabel(keys));
                sc.statusError = false;
            } else {
                sc.status = String(res);
                sc.statusError = true;
            }
        });
    }
    function startRecording(id) {
        sc.recording = id;
        sc.status = "";
        // A key the compositor already binds (the screenshot tool's, the
        // window grid's, the dock's) never reaches this page: its action
        // hears it and tells the page instead (Ui.keyRecorder).
        Ui.keyRecorder = what => {
            const id = sc.recording;
            sc.stopRecording();
            sc.statusError = true;
            if (what === "grid") { sc.status = Tr.t("Those keys place windows on the window grid. Choose others."); return; }
            if (what === "dock") { sc.status = Tr.t("Those keys open the dock's icons. Choose others."); return; }
            const taken = what === "touchpad" ? "touchpad.toggle" : "screenshot." + what;
            if (taken === id) { sc.status = Tr.t("That is already this shortcut."); sc.statusError = false; }
            else if (what === "touchpad") sc.status = Tr.t("Those keys already turn the touchpad on or off. Choose others.");
            else sc.status = Tr.t("Those keys already open the screenshot tool (%1). Choose others.").arg(sc.titles[taken] || taken);
        };
        catcher.forceActiveFocus(Qt.OtherFocusReason);
    }
    function stopRecording() {
        const id = sc.recording;
        sc.recording = "";
        Ui.keyRecorder = null;
        const b = Nav.find(sc, "shortcut-keys-" + id);
        if (b) b.forceActiveFocus(Qt.TabFocusReason);
    }

    Txt { text: Tr.t("Shortcuts"); role: "large"; font.weight: Font.DemiBold; topPadding: Theme.s2 }
    Txt {
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"; color: Theme.textMuted
        text: Tr.t("Choose a row's keys, then press the new ones. Backspace turns a shortcut off, Escape keeps it.")
    }

    // Takes the next key combination while a row records.
    Item {
        id: catcher
        Layout.preferredWidth: 0
        Layout.preferredHeight: 0
        Accessible.role: Accessible.EditableText
        Accessible.name: Tr.t("Press the new keys")
        onActiveFocusChanged: if (!activeFocus && sc.recording !== "") { sc.recording = ""; Ui.keyRecorder = null; }
        Keys.onPressed: e => {
            e.accepted = true;
            if (sc.recording === "") return;
            const plain = !(e.modifiers & (Qt.ControlModifier | Qt.AltModifier | Qt.MetaModifier | Qt.ShiftModifier));
            if (plain && e.key === Qt.Key_Escape) { sc.stopRecording(); return; }
            if (plain && (e.key === Qt.Key_Backspace || e.key === Qt.Key_Delete)) {
                const id = sc.recording; sc.stopRecording(); sc.save(id, ""); return;
            }
            const combo = S.comboFromKey(e.key, e.modifiers);
            if (combo === "") return;        // a modifier alone: wait for the key
            const id = sc.recording;
            sc.stopRecording();
            sc.save(id, combo);
        }
    }

    Repeater {
        model: sc.rows
        delegate: RowLayout {
            required property var modelData
            Layout.fillWidth: true
            spacing: Theme.s3
            Txt {
                text: sc.titles[modelData.id] || modelData.title
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
            }
            Btn {
                readonly property bool rec: sc.recording === modelData.id
                text: rec ? Tr.t("Press the new keys") : (modelData.keys !== "" ? S.comboLabel(modelData.keys) : Tr.t("Off"))
                variant: rec ? "primary" : "outline"
                e2e: "shortcut-keys-" + modelData.id
                navKey: "shortcut-keys-" + modelData.id
                accessibleName: (sc.titles[modelData.id] || modelData.title) + ": " + text
                Layout.preferredWidth: Math.max(implicitWidth, Theme.fontSize * 12)
                onClicked: rec ? sc.stopRecording() : sc.startRecording(modelData.id)
            }
            Btn {
                text: Tr.t("Default")
                variant: "ghost"
                e2e: "shortcut-default-" + modelData.id
                visible: modelData.keys !== modelData.default
                accessibleName: modelData.default === "" ? Tr.t("Back to no shortcut") : Tr.t("Back to %1").arg(S.comboLabel(modelData.default))
                onClicked: sc.save(modelData.id, modelData.default)
            }
        }
    }
    Txt {
        visible: sc.status !== ""
        text: sc.status
        color: sc.statusError ? Theme.danger : Theme.success
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
        Accessible.role: Accessible.AlertMessage
        Accessible.name: sc.status
    }
    Txt {
        visible: sc.info !== null && sc.info.apply_error !== undefined
        text: sc.info && sc.info.apply_error ? Tr.t("The compositor did not take them: %1").arg(sc.info.apply_error) : ""
        color: Theme.danger
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
    }
}
