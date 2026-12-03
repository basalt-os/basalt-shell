//@ pragma UseQApplication
//@ pragma Env QT_QUICK_FLICKABLE_WHEEL_DECELERATION=10000

import QtQuick
import Quickshell

// Basalt shell: panel, dock, launcher, command bar, notifications, quick
// settings, activity, settings, confirmation sheets and the lock screen,
// all drawn from the design tokens served by the basalt-shell daemon.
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
    Settings {}
    PolkitDialog {}
    NetworkPopover {}
    SecretDialog {}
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

    // Make sure the singletons start with the shell.
    Component.onCompleted: { Bus.connected; Notifs.unread; Ui.launcher; }
}
