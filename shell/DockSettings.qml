import QtQuick
import QtQuick.Layouts
import Quickshell
import Quickshell.Widgets

// Settings, Dock: whether the dock is always shown, hides while a window
// overlaps it, or is off; its edge (bottom, left, right); the size of its
// icons; every display or one; and the pinned applications, in order
// (moved and unpinned here with the keyboard as well as on the dock).
// Every choice applies at once: the daemon (dock.set, dock.move,
// dock.unpin; shell UI only) saves it in ~/.config/basalt/dock.json.
ColumnLayout {
    id: page
    spacing: Theme.s4

    readonly property var st: Bus.dock || ({})
    readonly property var pins: st.pins || []
    property string status: ""
    property bool statusError: false

    function set(change, key) {
        Bus.dockCall("dock.set", change, (ok, res) => {
            page.status = ok ? "" : String(res);
            page.statusError = !ok;
        });
    }
    function pinOp(op, args, key) {
        Bus.dockCall(op, args, (ok, res) => {
            page.status = ok ? "" : String(res);
            page.statusError = !ok;
            // The focus stays with the moved application.
            if (ok && key) Qt.callLater(() => { const it = Nav.find(page, key); if (it) it.forceActiveFocus(Qt.TabFocusReason); });
        });
    }
    // An application's name and icon, from the dock's items (pins are
    // always there while installed).
    function itemOf(id) { return (st.items || []).find(i => i.id === id) || ({ id: id, name: id, icon: "" }); }
    // The displays by connector, named like Settings, Displays and the
    // panel's choice (the daemon's labels: Quickshell's screen model is
    // the wl_output's, which sway reports as "Unknown").
    readonly property var screenList: {
        const list = Quickshell.screens, out = [];
        for (let i = 0; i < list.length; i++) out.push({ name: list[i].name, label: Ui.screenLabel(list[i].name) });
        // By number: the main display first, the suggestion for one display.
        out.sort((a, b) => Ui.screenNumber(a.name) - Ui.screenNumber(b.name));
        return out;
    }

    Txt { text: Tr.t("Dock"); role: "display" }
    Txt {
        text: Tr.t("Your pinned applications, then the ones running. Click an icon to open the app or go to its window, middle click for a new window, right click for its menu. Drag a pinned icon along the dock to move it. Super+Alt+1 to 9 press the first nine icons.")
        color: Theme.textMuted
        wrapMode: Text.Wrap
        Layout.fillWidth: true
    }

    Section { title: Tr.t("Visibility") }
    NavFlow {
        Layout.fillWidth: true
        spacing: Theme.s2
        Accessible.name: Tr.t("Visibility")
        Btn { text: Tr.t("Always visible"); variant: "outline"; checkable: true; e2e: "dock-vis-always"; active: page.st.visibility === "always"; onClicked: page.set({ visibility: "always" }) }
        Btn { text: Tr.t("Hide when a window covers it"); variant: "outline"; checkable: true; e2e: "dock-vis-autohide"; active: page.st.visibility === "autohide"; onClicked: page.set({ visibility: "autohide" }) }
        Btn { text: Tr.t("Off"); variant: "outline"; checkable: true; e2e: "dock-vis-off"; active: page.st.visibility === "off"; onClicked: page.set({ visibility: "off" }) }
    }
    Txt {
        text: page.st.visibility === "autohide"
            ? Tr.t("The dock comes back when no window covers it, or when the pointer reaches the screen edge under it.")
            : (page.st.visibility === "off" ? Tr.t("The applications stay in the launcher (Super+Space).")
                                            : Tr.t("Windows keep clear of the dock, as they do of the panel."))
        role: "small"
        color: Theme.textMuted
        wrapMode: Text.Wrap
        Layout.fillWidth: true
    }

    Section { title: Tr.t("Position"); visible: page.st.visibility !== "off" }
    NavRow {
        visible: page.st.visibility !== "off"
        spacing: Theme.s2
        Accessible.name: Tr.t("Position")
        Btn { text: Tr.t("Bottom"); variant: "outline"; checkable: true; e2e: "dock-pos-bottom"; active: page.st.position === "bottom"; onClicked: page.set({ position: "bottom" }) }
        Btn { text: Tr.t("Left"); variant: "outline"; checkable: true; e2e: "dock-pos-left"; active: page.st.position === "left"; onClicked: page.set({ position: "left" }) }
        Btn { text: Tr.t("Right"); variant: "outline"; checkable: true; e2e: "dock-pos-right"; active: page.st.position === "right"; onClicked: page.set({ position: "right" }) }
    }

    Section { title: Tr.t("Icon size"); visible: page.st.visibility !== "off" }
    NavFlow {
        visible: page.st.visibility !== "off"
        Layout.fillWidth: true
        spacing: Theme.s2
        Accessible.name: Tr.t("Icon size")
        Repeater {
            model: [20, 24, 32, 40, 48, 56, 64]
            delegate: Btn {
                required property int modelData
                text: Tr.t("%1 px").arg(modelData)
                variant: "outline"
                checkable: true
                e2e: "dock-size-" + modelData
                active: page.st.icon_size === modelData
                onClicked: page.set({ icon_size: modelData })
            }
        }
    }

    // The gap between the dock and the screen edge: 0 puts it flush
    // against the edge (its corners there square).
    Section { title: Tr.t("Distance from the screen edge"); visible: page.st.visibility !== "off" }
    NavRow {
        visible: page.st.visibility !== "off"
        spacing: Theme.s2
        Accessible.name: Tr.t("Distance from the screen edge")
        Repeater {
            model: [0, 4, 8, 16]
            delegate: Btn {
                required property int modelData
                text: modelData === 0 ? Tr.t("None (flush)") : Tr.t("%1 px").arg(modelData)
                variant: "outline"
                checkable: true
                e2e: "dock-gap-" + modelData
                active: (page.st.edge_gap !== undefined ? page.st.edge_gap : 8) === modelData
                onClicked: page.set({ edge_gap: modelData })
            }
        }
    }

    Section { title: Tr.t("Show on"); visible: page.st.visibility !== "off" }
    NavFlow {
        visible: page.st.visibility !== "off"
        Layout.fillWidth: true
        spacing: Theme.s2
        Accessible.name: Tr.t("Show on")
        Btn { text: Tr.t("Every display"); variant: "outline"; checkable: true; e2e: "dock-display-all"; active: (page.st.display || "") === ""; onClicked: page.set({ display: "" }) }
        Repeater {
            model: page.screenList
            delegate: Btn {
                required property var modelData
                text: Ui.screenChoiceLabel(modelData.name, modelData.label)
                variant: "outline"
                checkable: true
                e2e: "dock-display-" + modelData.name
                active: page.st.display === modelData.name
                onClicked: page.set({ display: modelData.name })
            }
        }
    }

    Section { title: Tr.t("Pinned applications") }
    Txt {
        visible: page.pins.length === 0
        text: Tr.t("Nothing is pinned. Right click a running application on the dock and choose Pin to the dock.")
        color: Theme.textMuted
        wrapMode: Text.Wrap
        Layout.fillWidth: true
    }
    Repeater {
        model: page.pins
        delegate: RowLayout {
            id: pinRow
            required property string modelData
            required property int index
            readonly property var it: page.itemOf(modelData)
            Layout.fillWidth: true
            spacing: Theme.s3
            IconImage {
                implicitSize: 28
                source: Quickshell.iconPath(pinRow.it.icon || "", "application-x-executable")
            }
            Txt { text: pinRow.it.name; Layout.fillWidth: true; elide: Text.ElideRight }
            NavRow {
                spacing: Theme.s1
                Accessible.name: pinRow.it.name
                Btn {
                    icon: "up"
                    e2e: "dock-pin-earlier-" + pinRow.index
                    accessibleName: Tr.t("Move %1 earlier").arg(pinRow.it.name)
                    enabled: pinRow.index > 0
                    onClicked: page.pinOp("dock.move", { app: pinRow.modelData, index: pinRow.index - 1 }, "dock-pin-earlier-" + Math.max(1, pinRow.index - 1))
                }
                Btn {
                    icon: "chevron"
                    e2e: "dock-pin-later-" + pinRow.index
                    accessibleName: Tr.t("Move %1 later").arg(pinRow.it.name)
                    enabled: pinRow.index < page.pins.length - 1
                    onClicked: page.pinOp("dock.move", { app: pinRow.modelData, index: pinRow.index + 1 }, "dock-pin-later-" + Math.min(page.pins.length - 2, pinRow.index + 1))
                }
                Btn {
                    icon: "close"
                    e2e: "dock-pin-remove-" + pinRow.index
                    accessibleName: Tr.t("Unpin %1").arg(pinRow.it.name)
                    onClicked: page.pinOp("dock.unpin", { app: pinRow.modelData }, "")
                }
            }
        }
    }

    Txt {
        visible: page.status !== ""
        text: page.status
        // A daemon older than this page is not an error of the person's.
        color: page.statusError && page.status !== Bus.restartMessage ? Theme.danger : Theme.textMuted
        wrapMode: Text.Wrap
        Layout.fillWidth: true
    }
    Btn {
        visible: page.status === Bus.restartMessage
        text: Tr.t("Restart the shell")
        icon: "restart"
        variant: "primary"
        e2e: "dock-restart-shell"
        onClicked: Ui.restartShell()
    }

    component Section: Txt {
        property string title
        text: title
        role: "large"
        font.weight: Font.DemiBold
        topPadding: Theme.s2
    }
}
