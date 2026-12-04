pragma Singleton

import QtQuick
import Quickshell

// Which program this QML runs in: the shell UI (shell.qml, through
// basalt-shell-ui-launch) or Settings (settings.qml, through
// basalt-settings-launch, which sets BASALT_APP=settings; the shell UI's
// launcher removes it). The shared singletons (Bus, Ui) behave by it: the
// daemon role Bus asks for, and which IPC each program answers.
Singleton {
    readonly property bool settings: Quickshell.env("BASALT_APP") === "settings"
}
