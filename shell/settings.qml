//@ pragma UseQApplication
//@ pragma Env QT_QUICK_FLICKABLE_WHEEL_DECELERATION=10000

import QtQuick
import Quickshell
import Quickshell.Io

// Settings, a program of its own (basalt-settings; docs/design.md,
// "Settings, a program of its own"): the same QML, theme, translations
// and daemon API as the shell, in a process that starts when Settings
// opens and ends when its window closes. It takes the daemon's settings
// role: the person's own settings changes; what needs a confirmation goes
// to the shell UI's sheet.
ShellRoot {
    id: root
    Settings { id: win }

    // `basalt-settings ipc call settings ...`: a second launch (open PAGE)
    // and the lab's checks.
    IpcHandler {
        target: "settings"
        // Go to a page ("" keeps the page) and ask for the focus.
        function open(page: string): void {
            if (page !== "") Ui.settingsPage = page;
            Ui.focusVisible = true;
            Bus.call("settings.focus", {});
        }
        function page(): string { return Ui.settingsPage; }
        function close(): void { Qt.quit(); }
        // The control with the keyboard focus, and where it is drawn in the
        // window ("x y width height"): the keyboard tests (lab/keyboard).
        function focused(): string { return Ui.focusedControl; }
        function focusedRect(): string {
            const it = Ui.focusedItem;
            if (!it) return "";
            const r = it.mapToItem(null, 0, 0);
            return [r.x, r.y, it.width, it.height].map(v => Math.round(v)).join(" ");
        }
        // Additional drivers as the page shows it ("VIEW REASON BUSY
        // install=shown|hidden", lab/drivers).
        function driversView(): string { return Ui.driversView; }
        // What Settings, Snapshots shows (the lab).
        function snapshotsView(): string { return Ui.snapshotsView; }
        // The daemon role this program got and its process (the lab).
        function role(): string { return Bus.role; }
    }

    // The shell UI shows which page is open (its surfaces, for the lab).
    function tellPage() { if (Bus.ready) Bus.call("settings.relay", { kind: "page", page: Ui.settingsPage }); }
    Connections {
        target: Ui
        function onSettingsPageChanged() { root.tellPage(); }
    }
    Connections {
        target: Bus
        function onReadyChanged() { root.tellPage(); }
    }

    Component.onCompleted: {
        Quickshell.watchFiles = Quickshell.env("BASALT_SHELL_WATCH") === "1";
        const p = Quickshell.env("BASALT_SETTINGS_PAGE");
        if (p) Ui.settingsPage = p;
        Ui.settings = true;
        Bus.connected;
    }
}
