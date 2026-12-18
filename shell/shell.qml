//@ pragma UseQApplication
//@ pragma Env QT_QUICK_FLICKABLE_WHEEL_DECELERATION=10000

import QtQuick
import Quickshell

// Basalt shell: panel, dock, launcher, command bar, notifications, quick
// settings, activity, confirmation sheets and the lock screen, all drawn
// from the design tokens served by the basalt-shell daemon. Settings is a
// program of its own (settings.qml, basalt-settings): it runs only while
// its window is open.
ShellRoot {
    Variants {
        model: Quickshell.screens
        delegate: Wallpaper {}
    }
    Variants {
        model: Quickshell.screens
        delegate: Bar {}
    }
    // After the panels: the dock takes its space inside what they leave.
    Variants {
        model: Quickshell.screens
        delegate: Dock {}
    }
    Launcher {}
    CommandBar {}
    QuickSettings {}
    Drawer {}
    Popups {}
    ConfirmSheet {}
    ChooserSheet {}
    PolkitDialog {}
    NetworkPopover {}
    SecretDialog {}
    // Bluetooth's popover and pairing questions are built only while they
    // show: the always-on shell holds neither (docs/performance.md).
    LazyLoader { active: Ui.bluetooth; BluetoothPopover {} }
    LazyLoader { active: Bt.questions.length > 0; BluetoothPrompt {} }
    // The panel clock's calendar, built only while open.
    LazyLoader { active: Ui.calendar; CalendarPopover {} }
    // A problem report, built only while one is reviewed.
    LazyLoader { active: Ui.crashId !== ""; CrashSheet {} }
    WindowMenu {}
    GridOverlay {}
    DockMenu {}
    PowerMenu {}
    AgentFrame {}
    VoiceHud {}
    ModelCard {}
    Lock {}
    // The screenshot tool (Print): one frozen overlay per display (they
    // also start the Shot singleton, whose IPC the key bindings call).
    Variants {
        model: Quickshell.screens
        delegate: ShotOverlay {}
    }
    UpdateNotice {}

    // Make sure the singletons start with the shell. Quickshell reloads
    // its configuration when a file of it changes; an installed shell must
    // not: dnf replaces the QML under a running session, and the new UI
    // then talked to the old daemon. The launcher sets
    // BASALT_SHELL_WATCH=1 only for a development tree (or
    // BASALT_SHELL_DEV=1); the installed shell restarts as a whole
    // (basalt-shell-ui restart, the update notice).
    Component.onCompleted: {
        Quickshell.watchFiles = Quickshell.env("BASALT_SHELL_WATCH") === "1";
        Bus.connected; Notifs.unread; Ui.launcher; Bt.on;
    }
}
