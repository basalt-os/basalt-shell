import QtQuick
import Quickshell
import Quickshell.Wayland
import Quickshell.Widgets
import "apps.js" as A

// Application launcher: desktop entries from the daemon (same list the
// app.launch action and the MCP apps_list tool use), fuzzy search,
// keyboard first: type, Up and Down (Page Up, Page Down, and Home and End
// with Ctrl) move the selection, Return starts it, Escape closes. Before
// anything is typed it lists the apps used most (launch counts kept by
// the daemon, then the dock's pins), then every app under its first
// letter (A.firstScreen).
PanelWindow {
    id: win
    visible: Ui.launcher || card.opacity > 0
    anchors { top: true; bottom: true; left: true; right: true }
    color: "transparent"
    exclusionMode: ExclusionMode.Ignore
    WlrLayershell.layer: WlrLayer.Overlay
    // On the display whose panel or dock was clicked, else the focused
    // display (Ui.workScreen).
    screen: Ui.screenNamed(Ui.workScreen)
    Component.onCompleted: Ui.registerSurface("launcher", win, card)
    WlrLayershell.namespace: "basalt-launcher"
    WlrLayershell.keyboardFocus: Ui.launcher && !Ui.modal ? WlrKeyboardFocus.Exclusive : WlrKeyboardFocus.None

    property var apps: []
    property var results: []
    property int sel: 0
    property string queryText: ""

    // The ranking is shell/apps.js (the same tiers as the daemon's
    // app.launch): the name, the generic name and the kind of app before
    // letters in order, so "text editor" finds a text editor, never a
    // terminal. Text the input method still composes counts too.
    function query() { return (search.text + (search.input.preeditText || "")).trim(); }
    function update() {
        const q = query();
        win.queryText = q;
        win.results = q === "" ? A.firstScreen(win.apps, Bus.dock.frequent || [], Bus.dock.pins || [], 6, Tr.t("Frequently used"))
                               : A.rank(win.apps, q).slice(0, 40);
        // With an empty query nothing is chosen yet: Return does not start
        // the first app of the alphabet; Down picks it.
        win.sel = q === "" ? -1 : 0;
    }
    function launch(a) {
        if (!a) return;
        Bus.act("app.launch", { app: a.id });
        Ui.launcher = false;
    }

    onVisibleChanged: if (Ui.launcher) {
        search.text = "";
        win.update();
        Bus.call("apps", {}, (ok, list) => { if (ok) { win.apps = list || []; win.update(); } });
        search.focusInput();
    }

    MouseArea { anchors.fill: parent; onClicked: Ui.launcher = false }

    // Rows of 48 px (about 4.4 times the body size at 11 pt).
    readonly property real rowHeight: Math.max(48, Theme.fontSize * 4.4)
    Surface {
        id: card
        width: Math.min(640, parent.width - Theme.popoverGap * 2)
        height: Math.min(560, parent.height * 0.7, search.height + Theme.s4 * 2 + Theme.s3 + Math.max(1, win.results.length) * (win.rowHeight + 2))
        anchors.horizontalCenter: parent.horizontalCenter
        y: parent.height * 0.12 + (Ui.launcher ? 0 : Theme.s6)
        opacity: Ui.launcher ? 1 : 0
        Behavior on opacity { NumberAnimation { duration: Theme.normal; easing.type: Theme.easing } }
        Behavior on y { NumberAnimation { duration: Theme.normal; easing.type: Theme.easing } }
        MouseArea { anchors.fill: parent }

        Column {
            anchors.fill: parent
            anchors.margins: Theme.s4
            spacing: Theme.s3
            Field {
                id: search
                width: parent.width
                icon: "search"
                e2e: "launcher-search"
                placeholder: Tr.t("Search applications")
                accessibleName: Tr.t("Search applications")
                onEdited: win.update()
                Connections { target: search.input; function onPreeditTextChanged() { win.update(); } }
                onEscapePressed: Ui.dismiss()
                onDownPressed: win.sel = Math.min(win.results.length - 1, win.sel + 1)
                onUpPressed: win.sel = Math.max(0, win.sel - 1)
                onAccepted: if (win.sel >= 0) win.launch(win.results[win.sel])
                // Long lists: a page at a time, or to the ends.
                onKeyPressed: e => {
                    const page = Math.max(1, Math.floor(list.height / (win.rowHeight + 2)) - 1);
                    const ctrl = (e.modifiers & Qt.ControlModifier) !== 0;
                    if (e.key === Qt.Key_PageDown) win.sel = Math.min(win.results.length - 1, win.sel + page);
                    else if (e.key === Qt.Key_PageUp) win.sel = Math.max(0, win.sel - page);
                    else if (ctrl && e.key === Qt.Key_End) win.sel = Math.max(0, win.results.length - 1);
                    else if (ctrl && e.key === Qt.Key_Home) win.sel = 0;
                    else { e.accepted = false; return; }
                    e.accepted = true;
                }
            }
            // Nothing matches: say so; no other app is offered in its place.
            Txt {
                id: noMatch
                visible: win.queryText !== "" && win.results.length === 0 && win.apps.length > 0
                width: parent.width
                height: win.rowHeight
                horizontalAlignment: Text.AlignHCenter
                color: Theme.textMuted
                text: Tr.t("No application matches \"%1\".").arg(win.queryText)
            }
            ListView {
                id: list
                visible: !noMatch.visible
                width: parent.width
                height: parent.height - search.height - Theme.s3
                clip: true
                model: win.results
                currentIndex: win.sel
                spacing: 2
                highlightMoveDuration: Theme.fast
                Accessible.role: Accessible.List
                Accessible.name: Tr.t("Applications")
                delegate: Item {
                    id: row
                    required property var modelData
                    required property int index
                    // The first app of a group carries its heading
                    // (Frequently used, a letter) above it.
                    readonly property string heading: modelData.section && (index === 0 || win.results[index - 1].section !== modelData.section) ? modelData.section : ""
                    readonly property real headingHeight: heading !== "" ? Theme.fontSize * 2.4 : 0
                    width: list.width
                    height: win.rowHeight + headingHeight
                    Accessible.role: Accessible.ListItem
                    Accessible.name: modelData.name
                    Accessible.selected: index === win.sel
                    Txt {
                        visible: row.heading !== ""
                        x: Theme.s3
                        height: row.headingHeight
                        verticalAlignment: Text.AlignBottom
                        bottomPadding: Theme.s1
                        text: row.heading
                        role: "small"
                        font.weight: Font.DemiBold
                        color: Theme.textMuted
                    }
                    // The selection is where Return goes: the accent tint
                    // and the focus ring's 2 px edge, so it is seen without
                    // color.
                    Rectangle {
                        y: row.headingHeight
                        width: parent.width
                        height: win.rowHeight
                        radius: Theme.radiusMd
                        color: win.sel === row.index ? Theme.accentSoft : (rowMa.containsMouse ? Theme.hover : "transparent")
                        border.width: win.sel === row.index ? Theme.focusWidth : 0
                        border.color: Theme.focusRing
                    }
                    IconImage {
                        id: appIcon
                        anchors.left: parent.left
                        anchors.leftMargin: Theme.s3
                        y: row.headingHeight + (win.rowHeight - height) / 2
                        implicitSize: win.rowHeight * 0.62
                        source: Quickshell.iconPath(modelData.icon || "", "application-x-executable")
                    }
                    Column {
                        anchors.left: appIcon.right
                        anchors.leftMargin: Theme.s3
                        anchors.right: parent.right
                        anchors.rightMargin: Theme.s3
                        y: row.headingHeight + (win.rowHeight - height) / 2
                        Txt { width: parent.width; text: modelData.name; font.weight: Font.Medium }
                        Txt { width: parent.width; text: modelData.comment || modelData.generic || modelData.id; role: "small"; color: Theme.textMuted; visible: text !== "" }
                    }
                    MouseArea {
                        id: rowMa
                        anchors.fill: parent
                        anchors.topMargin: row.headingHeight
                        hoverEnabled: true
                        onClicked: win.launch(modelData)
                        onEntered: win.sel = index
                    }
                }
            }
        }
    }
}
