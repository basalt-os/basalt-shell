pragma Singleton

import QtQuick
import Quickshell
import Quickshell.Io
import "panel.js" as P
import "notifs.js" as NJ

// Which shell surfaces are open. Keybindings reach it through
// `qs ipc call shell <function>` (see the compositor configs).
Singleton {
    id: ui

    property bool launcher: false
    property bool commandBar: false
    property bool quickSettings: false
    // The panel's network popover (NetworkPopover.qml).
    property bool network: false
    property bool bluetooth: false       // the panel's Bluetooth popover
    property bool calendar: false        // the panel clock's calendar
    property bool drawer: false          // notifications and activity
    property string drawerTab: "notifications"
    // Settings is open: in the shell UI, the Settings program runs (the
    // daemon's settings-app event); in Settings itself, always.
    property bool settings: false
    // The power menu (lock, log out, suspend, restart, power off).
    property bool powerMenu: false
    // Opens the power menu straight on a countdown: "update" is the
    // restart into a staged offline update (Settings, Updates).
    property string powerStart: ""
    property string settingsPage: "appearance"
    property string commandText: ""
    // An app's question for the command bar ({ id, text, from }): it opens
    // with the text and runs it in the daemon's narrow mode for apps
    // (internal/shell/appask.go) unless the person changes the text.
    property var commandAsk: null
    // The window menu: { win: window id, x, y: global position, mode } or
    // null. mode "pointer": x, y is where a right click was (the menu
    // opens there, flipped to stay on the display); "anchor": a point to
    // open at (keyboard); "wait": a right click on a sway title bar, whose
    // position sway does not tell, so the menu takes it from the pointer
    // entering its surface, and opens at x, y only if none comes.
    property var windowMenu: null
    // Where the window menu's card is: "x y width height" in the global
    // layout (logical pixels), "" when closed (ipc windowMenuRect, the lab).
    property string windowMenuRect: ""
    // The dock (Dock.qml). dockFocus: the dock of the screen with the
    // focused workspace holds the keyboard (Ctrl+Alt+Tab from the panel).
    // dockMenu: an icon's menu, { app, screen, offset: the icon's center
    // from the dock's center along its edge, key: the icon's navKey } or
    // null. dockStates: each screen's dock, "shown", "hidden" or "off"
    // (ipc docks, for the lab).
    property bool dockFocus: false
    property var dockMenu: null
    property var dockStates: ({})
    // Settings, Additional drivers as it shows now, for the lab
    // (lab/drivers/page.sh): its view, the reason, the change it follows.
    property string driversView: ""
    property string snapshotsView: ""
    // The dock windows by screen (ipc dockIcons).
    property var dockWindows: ({})
    // Each screen's panel, for the lab (ipc panelChips).
    property var barWindows: ({})
    // The notification popups' window (ipc popupRects).
    property var popupWindow: null

    // The panel's displays (Settings, Appearance; panel.js): the screens
    // that show it, the focused screen, and where a surface that hangs
    // from the panel opens (the focused screen when it has a panel, else
    // the first one that has).
    readonly property var screenNames: {
        const list = Quickshell.screens, out = [];
        for (let i = 0; i < list.length; i++) out.push(list[i].name);
        return out;
    }
    readonly property var panelScreens: P.showOn(screenNames, Bus.panel.outputs)
    readonly property string focusedScreen: P.focusedScreen(screenNames, Bus.desktop.workspaces)
    readonly property string panelScreen: P.panelScreen(screenNames, panelScreens, focusedScreen)
    function hasPanel(name) { return panelScreens.indexOf(name) >= 0; }
    // Where a surface opens. A pointer click on the panel or the dock
    // names its screen (clickedOn, just before Ui.open): the surface opens
    // there, on the display that was clicked, not on the one that holds
    // the focused window. Anything else (a key binding, ipc, another
    // surface) opens on the focused display (anchorScreen: the one with a
    // panel when the focused display has none). originScreen is the
    // clicked screen of the surface open now ("" when not opened by a click).
    property string originScreen: ""
    property string _pendingOrigin: ""
    function clickedOn(name) { _pendingOrigin = name || ""; }
    // Surfaces that hang from the panel (quick settings, the notification
    // center, the power menu, popups, the update notice).
    readonly property string anchorScreen: originScreen !== "" && screenNames.indexOf(originScreen) >= 0 ? originScreen : panelScreen
    // Surfaces where the person works (the launcher, the command bar).
    readonly property string workScreen: originScreen !== "" && screenNames.indexOf(originScreen) >= 0 ? originScreen : focusedScreen
    // The surface windows by name, for the lab (ipc surfaceAt).
    property var surfaceWindows: ({})
    function registerSurface(name, win, card) { const m = surfaceWindows; m[name] = { win: win, card: card }; }
    function screenNamed(name) {
        const list = Quickshell.screens;
        for (let i = 0; i < list.length; i++) if (list[i].name === name) return list[i];
        return list.length > 0 ? list[0] : null;
    }
    // A display's name for people, the same on every page ("LG
    // ULTRAWIDE", "Built-in display"; the daemon's display.Labels).
    function screenLabel(name) {
        const o = (Bus.desktop.outputs || []).find(o => o.name === name);
        return o && o.label ? o.label : name;
    }
    // Its number, the same on every page (1 is the main display; the
    // daemon's internal/display Order), and whether it is the main one.
    function screenNumber(name) {
        const o = (Bus.desktop.outputs || []).find(o => o.name === name);
        return o && o.number ? o.number : 99;
    }
    function screenMain(name) {
        const o = (Bus.desktop.outputs || []).find(o => o.name === name);
        return !!(o && o.main);
    }
    // A choice of one display (the panel, the dock): the main display is
    // the suggestion, first and marked.
    function screenChoiceLabel(name, label) {
        return screenMain(name) ? Tr.t("%1 (main display)").arg(label) : label;
    }
    // The update notice (UpdateNotice.qml): hidden with Later until the
    // next change of what the daemon reports.
    property bool updateLater: false
    Connections {
        target: Bus
        function onUpdateChanged() { ui.updateLater = false; }
    }
    // Restart the shell (daemon and UI) without logging out: the new
    // ones start, windows stay. basalt-shell-ui restart runs outside this
    // UI (it stops it).
    function restartShell() {
        Quickshell.execDetached(["basalt-shell-ui", "restart"]);
    }

    // Keyboard and focus (docs/design.md, Keyboard and focus).
    //
    // focusVisible: the last input was the keyboard, so the focused
    // control shows its focus ring (the focus-visible rule of the web: a
    // click focuses without a ring, Tab or an arrow shows it). Any key a
    // control sees turns it on, a mouse press on a control turns it off,
    // and a surface opened by a key binding starts with it on.
    property bool focusVisible: false
    // The panel holds the keyboard (Ctrl+Alt+Tab or Super+B): Left and
    // Right move along it, Escape gives the keyboard back to the window.
    property bool panelFocus: false
    // The control to focus when a surface opens: its e2e name (set when a
    // surface is opened from another one, or when focus returns to it).
    property string focusKey: ""
    // Where focus goes back when a surface is dismissed with Escape:
    // { surface, key } (surface "panel" is the panel itself).
    property var returnTo: null
    // The name of the control that holds the keyboard (navKey, e2e or its
    // label), for screen reader checks and the keyboard tests (ipc focused).
    property string focusedControl: ""
    // The control itself, when its caller passes it (for ipc focusedRect).
    property var focusedItem: null
    function noteFocused(name, on, item) {
        if (on) { focusedControl = name; focusedItem = item || null; }
        else if (focusedControl === name) { focusedControl = ""; focusedItem = null; }
    }

    // Modal surfaces (authentication, confirmation, choice). While one is
    // up, the others give up keyboard focus: compositors differ in which
    // of several exclusive-focus surfaces gets the keyboard (in the lab,
    // sway gave it to the newest and niri to an older one), so the
    // shell makes sure there is only one.
    property bool polkitActive: false
    property bool confirmActive: false
    property bool chooserActive: false
    // A network password or code asked for NetworkManager (SecretDialog.qml).
    property bool secretActive: false
    property bool btQuestionActive: false   // a Bluetooth pairing question (BluetoothPrompt.qml)
    // A problem report on screen (CrashSheet.qml): crashId is the
    // problem's signature, "" when no report is shown.
    property string crashId: ""
    property bool crashActive: false
    // The dialogs other than the confirmation sheet: the daemon refuses
    // agent input while one is up, and waits a moment for a sheet that is
    // closing after the person's decision.
    readonly property bool dialogModal: polkitActive || chooserActive || secretActive || btQuestionActive || crashActive
    readonly property bool modal: dialogModal || confirmActive
    // The lock screen holds the session (Lock.qml): the daemon refuses
    // push to talk and agent input while it does.
    property bool locked: false
    // Settings, Keyboard, Shortcuts while it records a key: a key the
    // compositor already binds (the screenshot tool's, the window grid's,
    // the dock's) never reaches the page, so its action tells the page
    // instead of running: recorder("region" | "display" | "window" |
    // "grid" | "dock").
    property var keyRecorder: null
    // In Settings, the recorder lives in this program and the key bindings
    // in the shell UI: the daemon passes the state and the keys between
    // them (settings.relay, ui.relay).
    onKeyRecorderChanged: if (App.settings) Bus.call("settings.relay", { kind: "recorder", on: keyRecorder !== null })
    // The screenshot tool holds the screen (Shot.qml sets it): its frozen
    // frame is on the overlay layer, and the compositor still runs key
    // bindings under it. Keys that would open a surface over it or move
    // windows under the frozen picture (the launcher, the panel and dock
    // focus, the dock's icons, window states and the window menu, the
    // window grid and its hint) do nothing until it closes.
    property bool shotActive: false
    // For the lab: the window grid's hint as GridOverlay maps it,
    // "SCREEN" while its surface is mapped, "" when it is not.
    property string gridOverlayOn: ""
    // A surface the person opened holds the keyboard: cards that ask
    // something on their own (a model download offer) wait for it to close
    // before they take the keyboard.
    // A panel, popover or menu of the shell holds the keyboard (the daemon
    // refuses agent input then: the compositor still names the app window
    // as focused). The screenshot tool too.
    readonly property bool keyboardSurface: surfaceOpen || shotActive
    readonly property bool surfaceOpen: launcher || commandBar || quickSettings || drawer || powerMenu || windowMenu !== null || panelFocus
                                        || dockFocus || dockMenu !== null || network || bluetooth || calendar

    // Opens a problem report's sheet (the notice's Review button).
    function openCrash(id) {
        if (!/^[0-9a-f]{12}$/.test(String(id))) return;
        closeAll();
        crashId = String(id);
    }

    function closeAll() {
        launcher = false; commandBar = false; quickSettings = false; drawer = false; windowMenu = null; powerMenu = false;
        panelFocus = false; dockFocus = false; dockMenu = null;
        network = false; bluetooth = false; calendar = false;
    }

    // The panel takes the keyboard (on the screen with the focused
    // workspace); focus starts on its first control, or on key.
    function focusPanel(key) {
        closeAll();
        returnTo = null;
        focusKey = key || "";
        focusVisible = true;
        panelFocus = true;
    }
    // Escape on a surface: close it and put the focus back where the
    // surface was opened from (a panel button, a quick settings button).
    // Without an opener the keyboard simply goes back to the window that
    // had it (the compositor does that when the surface closes).
    // The restart into the staged offline update: the power menu's 60
    // second countdown, focused on Cancel (which keeps it staged).
    function restartForUpdate() {
        // In Settings: the shell UI's power menu does it.
        if (App.settings) { Bus.call("settings.relay", { kind: "power-update" }); return; }
        originScreen = "";
        powerStart = "update";
        powerMenu = true;
    }
    // Restart now (Settings, Snapshots: a rollback waits for it): the
    // power menu's own restart confirmation, focused on Cancel.
    function restartConfirm() {
        if (App.settings) { Bus.call("settings.relay", { kind: "power-restart" }); return; }
        originScreen = "";
        powerStart = "restart";
        powerMenu = true;
    }
    function dismiss() {
        const back = returnTo;
        returnTo = null;
        closeAll();
        if (!back) return;
        focusKey = back.key || "";
        if (back.surface === "panel") panelFocus = true;
        else if (back.surface === "dock") dockFocus = true;
        else open(back.surface, "");
    }
    // The dock takes the keyboard (on the screen with the focused
    // workspace); focus starts on its first icon, or on key.
    readonly property bool dockOn: Bus.ready && (Bus.dock.visibility || "off") !== "off"
    function focusDock(key) {
        closeAll();
        returnTo = null;
        focusKey = key || "";
        focusVisible = true;
        dockFocus = true;
    }
    // An icon's menu (right click, Menu or Shift+F10 on the icon).
    function openDockMenu(app, screen, offset, key) {
        const fromDock = dockFocus;
        launcher = false; commandBar = false; quickSettings = false; drawer = false; powerMenu = false;
        windowMenu = null; panelFocus = false; dockFocus = false;
        returnTo = fromDock ? { surface: "dock", key: key || "" } : null;
        dockMenu = { app: app, screen: screen, offset: Math.round(offset), key: key || "" };
    }
    function setDockState(screen, state) {
        if (dockStates[screen] === state) return;
        const m = Object.assign({}, dockStates);
        if (state === "") delete m[screen]; else m[screen] = state;
        dockStates = m;
    }
    function isOpen(surface) {
        return ({ launcher: launcher, commandbar: commandBar, quicksettings: quickSettings,
                  activity: drawer && drawerTab === "activity", notifications: drawer && drawerTab === "notifications",
                  settings: settings, power: powerMenu, network: network, bluetooth: bluetooth, calendar: calendar })[surface] === true;
    }
    // A surface opened from a control of another one: Escape comes back to
    // that control (from: "panel", "quicksettings"; key: its e2e name).
    function openFrom(surface, page, from, key) {
        const back = from ? { surface: from, key: key || "" } : null;
        open(surface, page);
        returnTo = back;
    }
    function toggleFrom(surface, from, key) {
        if (isOpen(surface)) toggle(surface);
        else openFrom(surface, "", from, key);
    }

    function windowById(id) {
        return (Bus.desktop.windows || []).find(w => w.id === id) || null;
    }
    function focusedWindow() {
        return (Bus.desktop.windows || []).find(w => w.focused) || null;
    }
    // Window states from keys, the panel and the window menu. Toggles
    // look at the state the daemon reports (maximized, left, right,
    // minimized) so a second press puts the window back.
    function windowOp(op, id) {
        const w = id ? windowById(id) : focusedWindow();
        if (!w) return;
        const st = w.state || "";
        const set = s => Bus.act("window.set_state", { window: w.id, state: s });
        switch (op) {
        case "minimize": set("minimized"); break;
        case "maximize": set(st === "maximized" ? "normal" : "maximized"); break;
        case "left": set(st === "left" ? "normal" : "left"); break;
        case "right": set(st === "right" ? "normal" : "right"); break;
        // Super+Down: a maximized or snapped window goes back to its size,
        // a normal one is minimized (as on GNOME and Windows).
        case "restore": set(st === "" ? "minimized" : "normal"); break;
        case "normal": set("normal"); break;
        case "close": Bus.act("window.close", { window: w.id }); break;
        case "float": Bus.act("window.set_floating", { window: w.id, floating: !w.floating }); break;
        case "menu":
        case "pointermenu": {
            // From the keyboard: under the window's title bar. From a right
            // click on a sway title bar: at the pointer (mode "wait"), with
            // the title bar as the fallback. The rectangle comes fresh from
            // the compositor: sway sends no event when a floating window is
            // dragged, so the last known one may be old.
            const mode = op === "pointermenu" ? "wait" : "anchor";
            const at = win => {
                const r = win.rect || { x: 0, y: 0, width: 0, height: 0 };
                openWindowMenu(win.id, r.x + Theme.s2, r.y + Theme.s6 + Theme.s2, "", "", mode);
            };
            Bus.call("desktop", {}, (ok, d) => {
                const fresh = ok && d ? (d.windows || []).find(x => x.id === w.id) : null;
                at(fresh || w);
            });
            break;
        }
        }
    }
    // from, key: the panel's window list entry it was opened from (Escape
    // goes back there), or nothing.
    // mode: "anchor" (default), "pointer" or "wait" (see windowMenu).
    function openWindowMenu(id, x, y, from, key, mode) {
        launcher = false; commandBar = false; quickSettings = false; drawer = false; powerMenu = false;
        panelFocus = false; dockFocus = false; dockMenu = null;
        returnTo = from ? { surface: from, key: key || "" } : null;
        windowMenu = { win: id, x: Math.round(x), y: Math.round(y), mode: mode || "anchor" };
    }
    function open(surface, page) {
        closeAll();
        returnTo = null;
        originScreen = _pendingOrigin;
        _pendingOrigin = "";
        switch (surface) {
        case "launcher": launcher = true; break;
        case "commandbar": commandBar = true; break;
        case "quicksettings": quickSettings = true; break;
        case "activity": drawerTab = "activity"; drawer = true; break;
        case "notifications": drawerTab = "notifications"; drawer = true; break;
        // Settings is its own program: the daemon starts it, or the
        // running one goes to the page (settings.launch).
        case "settings":
            if (App.settings) { if (page) settingsPage = page; break; }
            Bus.call("settings.launch", { page: page || "" }, (ok, res) => { if (!ok) console.warn("basalt-shell: Settings:", res); });
            break;
        case "power-update": restartForUpdate(); break;
        case "power-restart": restartConfirm(); break;
        case "power": powerMenu = true; break;
        case "network": network = true; break;
        case "bluetooth": bluetooth = true; break;
        case "calendar": calendar = true; break;
        }
    }
    function toggle(surface) {
        if (isOpen(surface)) {
            if (surface === "settings") Bus.call("settings.close", {}); else closeAll();
        } else {
            open(surface, "");
        }
    }

    Connections {
        target: Bus
        function onOpenRequested(surface, page) { ui.open(surface, page); }
    }

    // Settings answers its own IPC (settings.qml): only the shell UI
    // answers the shell's.
    IpcHandler {
        target: "shell"
        enabled: !App.settings
        // Key bindings: the surface they open shows the focus ring at once.
        function toggle(surface: string): void { if (ui.shotActive) return; ui.focusVisible = true; ui.focusKey = ""; ui.toggle(surface); }
        function open(surface: string): void { if (ui.shotActive) return; ui.focusVisible = true; ui.focusKey = ""; ui.open(surface, ""); }
        function close(): void { ui.closeAll(); }
        function ask(text: string): void { if (ui.shotActive) return; ui.commandText = text; ui.focusVisible = true; ui.open("commandbar", ""); }
        function settingsPage(page: string): void { if (ui.shotActive) return; ui.focusVisible = true; ui.open("settings", page); }
        function dismissPopups(): void { Notifs.popups = []; }
        // The touchpad keys and the "Turn the touchpad on or off" shortcut:
        // toggle, on, off (the daemon keeps it and says how to come back
        // when no mouse is left). While Settings records a shortcut, the
        // key is told to it instead.
        function touchpad(op: string): void {
            if (ui.keyRecorder) { ui.keyRecorder("touchpad"); return; }
            Bus.call("pointer.touchpad", { op: op }, (ok, res) => { if (ok && res) Bus.pointer = { touchpad: res.touchpads > 0, touchpad_on: res.touchpad_on }; });
        }
        // The panel takes the keyboard (Ctrl+Alt+Tab, Super+B). Pressed
        // again while the panel has it, the dock takes it (as GNOME's
        // Ctrl+Alt+Tab goes from the top bar to the dash); once more, the
        // keyboard goes back to the window.
        function focusPanel(): void {
            if (ui.shotActive) return;
            if (ui.panelFocus && ui.dockOn) ui.focusDock("");
            else if (ui.dockFocus) ui.closeAll();
            else ui.focusPanel("");
        }
        // The dock takes the keyboard.
        function focusDock(): void { if (ui.dockOn && !ui.shotActive) ui.focusDock(""); }
        // Super+Alt+1 to 9: the dock's Nth icon, as a click on it (start
        // the app, or focus, cycle or minimize its windows).
        function dockItem(n: int): void {
            if (ui.keyRecorder) { ui.keyRecorder("dock"); return; }
            if (ui.dockOn && !ui.shotActive) Bus.call("dock.activate", { index: n });
        }
        // For the lab: where the panels are and where the surfaces open
        // ("panels=A,B focused=A popovers=A"), the panel's display as the
        // Settings button sets it, this UI's and the daemon's versions,
        // the update notice, and its Restart button.
        function panels(): string {
            return "panels=" + ui.panelScreens.join(",") + " focused=" + ui.focusedScreen + " popovers=" + ui.panelScreen;
        }
        function setPanelDisplay(name: string): void { Bus.call("panel.set", { display: name }, (ok, res) => { if (ok && res) Bus.panel = res; }); }
        function version(): string { return "ui=" + Bus.uiVersion + " daemon=" + Bus.version; }
        // Where an open surface is: "SCREEN X Y W H", its card in the
        // global layout (logical pixels).
        function surfaceAt(name: string): string {
            const s = ui.surfaceWindows[name];
            if (!s || !s.win || !s.win.visible || !s.win.screen) return "";
            const o = (Bus.desktop.outputs || []).find(o => o.name === s.win.screen.name);
            const p = s.card.mapToItem(null, 0, 0);
            return [s.win.screen.name].concat([(o ? o.rect.x : 0) + p.x, (o ? o.rect.y : 0) + p.y, s.card.width, s.card.height].map(v => Math.round(v))).join(" ");
        }
        function updateNotice(): string { return Bus.restartNeeded && !ui.updateLater ? "shown" : "hidden"; }
        function restartShell(): void { ui.restartShell(); }
        // For the lab: each screen's dock, "NAME:shown" or "NAME:hidden".
        function docks(): string { return Object.keys(ui.dockStates).sort().map(k => k + ":" + ui.dockStates[k]).join(" "); }
        // For the lab: one line per icon of every shown dock, "SCREEN ID X Y",
        // its center in the global layout (logical pixels), where a pointer
        // click lands on it.
        function dockIcons(): string {
            const out = [];
            for (const k of Object.keys(ui.dockWindows).sort()) {
                const w = ui.dockWindows[k];
                if (w && w.visible) for (const l of w.iconCenters()) out.push(k + " " + l);
            }
            return out.join("\n");
        }
        // For the lab: the name each dock shows beside an icon now,
        // "SCREEN NAME" per dock showing one.
        function dockTip(): string {
            const out = [];
            for (const k of Object.keys(ui.dockWindows).sort()) {
                const w = ui.dockWindows[k];
                const t = w && w.visible ? w.tipShown() : "";
                if (t) out.push(k + " " + t);
            }
            return out.join("\n");
        }
        // For the lab: the icons showing the hover highlight, "SCREEN ID"
        // per icon, on every shown dock.
        function dockHovered(): string {
            const out = [];
            for (const k of Object.keys(ui.dockWindows).sort()) {
                const w = ui.dockWindows[k];
                if (w && w.visible) for (const id of w.hoveredIcons()) out.push(k + " " + id);
            }
            return out.join("\n");
        }
        // For the lab: one line per workspace chip of every shown panel,
        // "SCREEN NUMBER X Y", its center in the global layout.
        function panelChips(): string {
            const out = [];
            for (const k of Object.keys(ui.barWindows).sort()) {
                const b = ui.barWindows[k];
                if (b && b.visible) for (const l of b.chipCenters()) out.push(k + " " + l);
            }
            return out.join("\n");
        }
        // For the lab: one line per window list entry of every shown
        // panel, "SCREEN WINDOW-ID X Y", its center in the global layout.
        function panelTasks(): string {
            const out = [];
            for (const k of Object.keys(ui.barWindows).sort()) {
                const b = ui.barWindows[k];
                if (b && b.visible) for (const l of b.taskCenters()) out.push(k + " " + l);
            }
            return out.join("\n");
        }
        // For the lab (lab/notifications): one line per notification of
        // the notification center, newest first: "KEY app=ID name=NAME
        // icon=yes|no buttons=N empty=N default=yes|no live=yes|no
        // clickable=yes|no popup=yes|no". What the shell resolved and shows,
        // never the notification's text.
        function notifications(): string {
            const yn = b => b ? "yes" : "no";
            const pops = Notifs.popups.map(p => p.key);
            return Notifs.list.map(e => [e.key, "app=" + (e.appId || "-"), "name=" + JSON.stringify(e.appName || ""),
                "icon=" + yn(!!e.appIcon), "buttons=" + (e.actions || []).length,
                "empty=" + (e.actions || []).filter(a => String(a.text || "").trim() === "").length,
                "default=" + yn(e.hasDefault), "live=" + yn(e.live), "clickable=" + yn(NJ.canActivate(e, Bus.dock.items)),
                "popup=" + yn(pops.indexOf(e.key) >= 0)].join(" ")).join("\n");
        }
        // For the lab: one line per notification popup, "KEY SCREEN X Y W H"
        // in the global layout (logical pixels).
        function popupRects(): string { return ui.popupWindow ? ui.popupWindow.rects() : ""; }
        // For the keyboard tests (lab/keyboard): the control with the
        // keyboard focus, and the surfaces that are open.
        function focused(): string { return ui.focusedControl; }
        // Where that control is drawn in its window: "x y width height"
        // (the panel's window list must stay clear of the clock).
        function focusedRect(): string {
            const it = ui.focusedItem;
            if (!it) return "";
            const r = it.mapToItem(null, 0, 0);
            return [r.x, r.y, it.width, it.height].map(v => Math.round(v)).join(" ");
        }
        // For the lab: Settings, Additional drivers ("VIEW REASON BUSY
        // install=shown|hidden").
        function driversView(): string { return ui.driversView; }
        // For the lab: the Bluetooth question shown ("KIND CODE" or "").
        function btQuestion(): string { const q = Bt.questions.length > 0 ? Bt.questions[0] : null; return q ? q.kind + " " + (q.code || "") : ""; }
        // For the lab: Bluetooth as the shell shows it ("on|off connected=N paired=N").
        function btState(): string { return (Bt.on ? "on" : "off") + " connected=" + Bt.connected.length + " paired=" + Bt.paired.length; }
        // For the lab: the touchpad tile ("present on|off" or "absent").
        function touchpadTile(): string { return Bus.pointer.touchpad ? "present " + (Bus.pointer.touchpad_on ? "on" : "off") : "absent"; }
        // sway's report on its config (basalt-shell-ui config-errors, the
        // swaynag_command of the shipped config): the daemon shows a
        // notification naming each file and line. "ok" once it is passed
        // on, "wait" while the UI is not connected to the daemon yet (the
        // session's first seconds: the command tries again).
        function configErrors(text: string): string {
            if (!Bus.connected || Bus.role !== "ui") return "wait";
            Bus.call("config.errors", { text: text });
            return "ok";
        }
        // The window grid's Super+Ctrl keys (Settings, Windows), as its
        // switch there does: for the labs.
        function setGridLetterKeys(on: bool): void { Bus.setToken("window.gridLetterKeys", on); }
        // For the lab: the panel's keyboard indicator as the shell UI has
        // it from the daemon (an agent's connection gets a coarse view).
        function keyboardIndicator(): string { return JSON.stringify(Bus.keyboard); }
        // For the lab: the output whose grid hint surface is mapped, or "".
        function gridOverlay(): string { return ui.gridOverlayOn; }
        function surfaces(): string {
            return ["launcher", "commandbar", "quicksettings", "activity", "notifications", "settings", "power", "network", "bluetooth", "calendar"]
                .filter(s => ui.isOpen(s)).concat(ui.windowMenu ? ["windowmenu"] : []).concat(ui.panelFocus ? ["panel"] : [])
                .concat(ui.dockFocus ? ["dock"] : []).concat(ui.dockMenu ? ["dockmenu"] : [])
                .concat(ui.settings ? ["page:" + ui.settingsPage] : []).join(" ");
        }
        // minimize, maximize, left, right, restore, close, float, menu;
        // pointerMenu: the window menu at the pointer (a right click on a
        // sway title bar).
        function window(op: string): void {
            if (ui.shotActive) return;
            if (op === "menu") ui.focusVisible = true;
            if (op === "pointerMenu") { ui.focusVisible = false; ui.windowOp("pointermenu", ""); return; }
            ui.windowOp(op, "");
        }
        // The window grid's keys (docs/design.md, Window grid): "1" to "9",
        // "0", "enter", "add", "sub", "end"; the daemon keeps the sequence.
        // While Settings records a shortcut the key is refused there and
        // the sequence ends at once (sway leaves the grid's mode).
        function grid(key: string): void {
            if (ui.keyRecorder && key !== "end") { ui.keyRecorder("grid"); Bus.call("grid.key", { key: "end" }); return; }
            // Under the screenshot tool the sequence ends at once: no hint
            // over the frozen frame, no window moved under it.
            if (ui.shotActive && key !== "end") { Bus.call("grid.key", { key: "end" }); return; }
            Bus.call("grid.key", { key: key });
        }
        // For the lab: where the window menu's card is, "x y width height"
        // in the global layout, or "" when it is closed.
        function windowMenuRect(): string { return ui.windowMenu ? ui.windowMenuRect : ""; }
        // Push to talk from the key binding: press, release, cancel.
        // "toggle" is a press with no release to follow (niri has no
        // key-release bindings): the same path as press, and the daemon
        // treats that utterance as "press to start and stop".
        function voice(op: string): void {
            if (op === "press") Bus.voicePress(false);
            else if (op === "release") Bus.voiceRelease();
            else if (op === "cancel") Bus.voiceCancel();
            else if (op === "toggle") Bus.voicePress(true);
            // Dictation waiting on the card: Super+Shift+Return types it,
            // Super+Shift+BackSpace drops it, Super+Shift+A sends the same
            // words to the assistant instead.
            else if (op === "insert") Bus.dictationDecide(true);
            else if (op === "discard") Bus.dictationDecide(false);
            else if (op === "ask") Bus.dictationAskInstead();
        }
    }
}
