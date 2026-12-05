import QtQuick
import QtQuick.Layouts

// Settings, Displays: for each connected display its scale (the main
// item), resolution, refresh rate and orientation, whether it is on, and
// how several displays are arranged. Choices are collected on the page
// and applied together with Apply; the daemon (displays.apply, shell UI
// only) checks them, applies them through the compositor at once, and a
// change that can leave a screen dark or unreadable waits on a sheet to
// be kept: without an answer the previous settings come back by
// themselves (the daemon's timer, not the page's). Kept settings are
// saved per set of monitors (~/.config/basalt/displays.json) and come
// back when those monitors are connected again.
ColumnLayout {
    id: dp
    spacing: Theme.s4

    property var info: null
    // The page's choices: { displays: { name: { enabled, width, height,
    // refresh, scale, transform } }, direction, order: [names] }.
    property var draft: null
    property var base: null
    property string status: ""
    property bool statusError: false
    property bool busy: false
    property bool deciding: false
    property int secondsLeft: 0
    property var showAll: ({})          // name: true when every resolution is listed

    readonly property var list: info ? (info.displays || []) : []
    readonly property var pending: info ? (info.pending || null) : null
    readonly property bool live: info !== null && info.live === true
    readonly property bool dirty: draft !== null && base !== null && JSON.stringify(draft) !== JSON.stringify(base)
    readonly property int enabledCount: {
        if (!draft) return 0;
        let n = 0;
        for (const k in draft.displays) if (draft.displays[k].enabled) n++;
        return n;
    }

    function load() {
        Bus.call("displays.state", {}, (ok, res) => {
            if (ok) dp.setInfo(res); else { dp.status = String(res); dp.statusError = true; }
        });
    }
    function draftOf(inf) {
        const out = { displays: {}, direction: "row", order: [] };
        if (!inf) return out;
        const ds = inf.displays || [];
        for (let i = 0; i < ds.length; i++) {
            const d = ds[i];
            out.displays[d.name] = { enabled: d.enabled, width: d.mode.width, height: d.mode.height, refresh: d.mode.refresh,
                                     scale: d.scale, transform: d.transform || "normal" };
        }
        const arr = inf.arrangement || { direction: "row", order: [] };
        out.direction = arr.direction === "column" ? "column" : "row";
        out.order = (arr.order || []).slice();
        for (let i = 0; i < ds.length; i++)
            if (out.order.indexOf(ds[i].name) < 0) out.order.push(ds[i].name);
        return out;
    }
    function setInfo(res) {
        const wasPending = dp.pending !== null;
        dp.info = res;
        dp.base = dp.draftOf(res);
        dp.draft = dp.draftOf(res);
        if (res && res.pending) {
            dp.secondsLeft = res.pending.seconds;
            countdown.restart();
        } else {
            countdown.stop();
            if (wasPending && !dp.deciding) {
                dp.status = Tr.t("Not kept in time: the previous display settings are back.");
                dp.statusError = false;
            }
        }
    }
    Connections {
        target: Bus
        function onDisplaysChanged(data) { if (data) dp.setInfo(data); }
    }
    Timer {
        id: countdown
        interval: 1000; repeat: true
        onTriggered: { if (dp.secondsLeft > 0) dp.secondsLeft--; }
    }

    function cur(name) { return dp.draft && dp.draft.displays[name] ? dp.draft.displays[name] : null; }
    function edit(name, change) {
        const d = JSON.parse(JSON.stringify(dp.draft));
        Object.assign(d.displays[name], change);
        dp.draft = d;
        dp.status = "";
    }
    function setDirection(dir) {
        const d = JSON.parse(JSON.stringify(dp.draft));
        d.direction = dir;
        dp.draft = d;
    }
    // The displays in use, in the order of the arrangement.
    readonly property var onOrder: draft ? draft.order.filter(n => draft.displays[n] && draft.displays[n].enabled) : []
    function move(name, delta) {
        const d = JSON.parse(JSON.stringify(dp.draft));
        const on = d.order.filter(n => d.displays[n] && d.displays[n].enabled);
        const i = on.indexOf(name), j = i + delta;
        if (i < 0 || j < 0 || j >= on.length) return;
        on[i] = on[j]; on[j] = name;
        d.order = on.concat(d.order.filter(n => on.indexOf(n) < 0));
        dp.draft = d;
        // The focus follows the moved display (its other button at an end).
        const key = delta < 0 ? (j === 0 ? "displays-later-0" : "displays-earlier-" + j)
                              : (j === on.length - 1 ? "displays-earlier-" + j : "displays-later-" + j);
        Qt.callLater(() => dp.focusOn(key));
    }
    function resolutionsOf(d) { return d.resolutions || []; }
    function resolutionOf(d) {
        const c = dp.cur(d.name);
        if (!c) return null;
        return dp.resolutionsOf(d).find(r => r.width === c.width && r.height === c.height) || null;
    }
    function pickResolution(d, r) {
        const c = dp.cur(d.name);
        const change = { width: r.width, height: r.height, refresh: (r.refreshes || [0])[0] };
        // A scale this size cannot use goes to the largest it can.
        const scales = r.scales || [1];
        if (c && scales.indexOf(c.scale) < 0 && c.scale > scales[scales.length - 1]) change.scale = scales[scales.length - 1];
        dp.edit(d.name, change);
    }
    function scalesOf(d) {
        const r = dp.resolutionOf(d);
        const out = (r && r.scales ? r.scales : (d.scales || [1])).slice();
        const c = dp.cur(d.name);
        if (c && out.indexOf(c.scale) < 0) { out.push(c.scale); out.sort((a, b) => a - b); }
        return out;
    }
    // A display's number, the same on every page (the daemon's: 1 is the
    // main display, the others left to right).
    function numOf(name) {
        const d = dp.list.find(x => x.name === name);
        return d && d.number ? d.number : dp.list.indexOf(d) + 1;
    }
    // The main display: the person's choice, or "" for automatic.
    function setMain(key) {
        dp.status = ""; dp.statusError = false;
        Bus.call("displays.main", { key: key }, (ok, res) => {
            // The numbers change; a change being drafted stays as it is.
            if (ok) dp.info = res;
            else { dp.status = String(res); dp.statusError = true; }
        });
    }
    function nameOf(d) {
        // The daemon's name (display.Labels), the same on every page.
        if (d.label) return d.label;
        if (d.internal) return Tr.t("Built-in display");
        const parts = [d.make, d.model].filter(x => x && x !== "Unknown");
        return parts.length > 0 ? parts.join(" ") : d.name;
    }
    function detailOf(d) {
        const bits = [d.name];
        if (d.diagonal > 0) bits.push(Tr.t("%1 inches").arg((d.diagonal / 10).toLocaleString(Qt.locale(), "f", 1)));
        if (d.ppi > 0) bits.push(Tr.t("%1 pixels per inch").arg(d.ppi));
        return bits.join("  ·  ");
    }
    function pct(s) { return Math.round(s * 100); }
    function hz(mhz) {
        if (!mhz) return Tr.t("Default rate");
        const v = Math.round(mhz / 10) / 100;
        return Tr.t("%1 Hz").arg(v.toLocaleString(Qt.locale(), "f", v === Math.round(v) ? 0 : 2));
    }
    function orientText(t) {
        switch (t) {
        case "90": return Tr.t("Portrait, turned right");
        case "270": return Tr.t("Portrait, turned left");
        case "180": return Tr.t("Landscape, upside down");
        default: return Tr.t("Landscape");
        }
    }
    function focusOn(key) {
        const it = Nav.find(dp, key);
        if (it) it.forceActiveFocus(Qt.TabFocusReason);
    }

    function apply() {
        if (!dp.draft) return;
        const req = { displays: [], arrangement: { direction: dp.draft.direction, order: [] } };
        for (let i = 0; i < dp.list.length; i++) {
            const n = dp.list[i].name;
            req.displays.push(Object.assign({ name: n }, dp.draft.displays[n]));
        }
        req.arrangement.order = dp.draft.order.filter(n => dp.draft.displays[n] && dp.draft.displays[n].enabled);
        dp.busy = true; dp.status = ""; dp.statusError = false;
        Bus.call("displays.apply", req, (ok, res) => {
            dp.busy = false;
            if (ok) {
                dp.setInfo(res);
                if (!res.pending) dp.status = Tr.t("Saved. The displays changed at once.");
            } else { dp.status = String(res); dp.statusError = true; }
        });
    }
    function decide(keep) {
        dp.busy = true; dp.deciding = true;
        Bus.call(keep ? "displays.keep" : "displays.revert", {}, (ok, res) => {
            dp.busy = false;
            if (ok) {
                dp.setInfo(res);
                dp.status = keep ? Tr.t("Kept. These settings come back whenever these displays are connected.")
                                 : Tr.t("The previous display settings are back.");
                dp.statusError = false;
            } else { dp.status = String(res); dp.statusError = true; dp.load(); }
            dp.deciding = false;
            Qt.callLater(dp.focusScale);
        });
    }
    // The first display's scale: where the focus goes when the sheet
    // closes (kept, reverted, or the time ran out while it held the focus).
    function focusScale() {
        const d = dp.list.length > 0 ? dp.cur(dp.list[0].name) : null;
        dp.focusOn("displays-scale-0-" + dp.pct(d ? d.scale : 1));
    }

    onVisibleChanged: if (visible) load()

    Txt { text: Tr.t("Displays"); role: "display" }
    Txt {
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted
        text: Tr.t("Make text and everything else bigger or smaller, and choose the resolution, refresh rate and orientation of each display. These settings are yours: other people on this computer keep theirs.")
    }
    Txt {
        visible: dp.info !== null && !dp.live
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.warning
        text: Tr.t("This compositor (%1) cannot change displays from Settings.").arg(dp.info ? dp.info.compositor : "")
    }
    Repeater {
        model: dp.info ? (dp.info.problems || []).concat(dp.info.apply_error ? [dp.info.apply_error] : []).concat(dp.info.error ? [dp.info.error] : []) : []
        delegate: Txt { required property var modelData; text: modelData; color: Theme.warning; Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone }
    }
    Txt {
        visible: dp.status !== ""
        text: dp.status
        color: dp.statusError ? Theme.danger : Theme.success
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
        Accessible.role: Accessible.AlertMessage
        Accessible.name: dp.status
    }

    // Apply and Reset, while the page has choices not applied yet.
    Rectangle {
        visible: dp.dirty && dp.pending === null
        Layout.fillWidth: true
        implicitHeight: applyRow.implicitHeight + Theme.s2 * 2
        radius: Theme.radiusMd; color: Theme.alpha(Theme.accent, 0.10); border.width: 1; border.color: Theme.accent
        RowLayout {
            id: applyRow
            anchors.left: parent.left; anchors.right: parent.right; anchors.verticalCenter: parent.verticalCenter
            anchors.leftMargin: Theme.s3; anchors.rightMargin: Theme.s2
            spacing: Theme.s2
            Txt { Layout.fillWidth: true; text: Tr.t("Your choices are not applied yet."); wrapMode: Text.Wrap; elide: Text.ElideNone }
            NavRow {
                spacing: Theme.s2
                Accessible.name: Tr.t("Apply the display settings")
                Btn { text: Tr.t("Reset"); variant: "ghost"; e2e: "displays-reset"; enabled: !dp.busy; onClicked: { dp.draft = dp.draftOf(dp.info); dp.status = ""; } }
                Btn { text: Tr.t("Apply"); icon: "check"; variant: "primary"; e2e: "displays-apply"; enabled: !dp.busy; onClicked: dp.apply() }
            }
        }
    }

    // ---- Arrangement (two displays or more) --------------------------
    Section { visible: dp.list.length > 1; title: Tr.t("Arrangement") }
    Txt {
        visible: dp.list.length > 1
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted
        text: Tr.t("The displays join into one desktop: the pointer and windows move from one to the next. Mirroring the same picture on two displays is not available with this compositor.")
    }
    // A drawing of the arrangement as it will be (logical sizes, in order).
    Item {
        id: preview
        visible: dp.list.length > 1 && dp.enabledCount > 0
        Layout.fillWidth: true
        implicitHeight: 150
        readonly property var boxes: {
            const out = [];
            if (!dp.draft) return out;
            let x = 0, y = 0, maxW = 0;
            const on = dp.draft.order.filter(n => dp.draft.displays[n] && dp.draft.displays[n].enabled);
            const sizes = on.map(n => {
                const c = dp.draft.displays[n];
                const rot = c.transform.endsWith("90") || c.transform.endsWith("270");
                return { w: (rot ? c.height : c.width) / c.scale, h: (rot ? c.width : c.height) / c.scale };
            });
            sizes.forEach(s => maxW = Math.max(maxW, s.w));
            on.forEach((n, i) => {
                const s = sizes[i];
                if (dp.draft.direction === "column") { out.push({ name: n, x: (maxW - s.w) / 2, y: y, w: s.w, h: s.h }); y += s.h; }
                else { out.push({ name: n, x: x, y: 0, w: s.w, h: s.h }); x += s.w; }
            });
            return out;
        }
        readonly property real totalW: boxes.reduce((m, b) => Math.max(m, b.x + b.w), 1)
        readonly property real totalH: boxes.reduce((m, b) => Math.max(m, b.y + b.h), 1)
        readonly property real k: Math.min((width - 8) / totalW, (height - 8) / totalH)
        Repeater {
            model: preview.boxes
            delegate: Rectangle {
                required property var modelData
                readonly property int num: dp.numOf(modelData.name)
                x: (preview.width - preview.totalW * preview.k) / 2 + modelData.x * preview.k
                y: 4 + modelData.y * preview.k
                width: Math.max(8, modelData.w * preview.k - 3)
                height: Math.max(8, modelData.h * preview.k - 3)
                radius: Theme.radiusSm
                color: Theme.alpha(Theme.accent, 0.16); border.width: 1.5; border.color: Theme.accent
                Txt { anchors.centerIn: parent; text: parent.num; role: "large"; font.weight: Font.DemiBold; color: Theme.accent }
            }
        }
    }
    NavRow {
        visible: dp.list.length > 1
        spacing: Theme.s2
        Accessible.name: Tr.t("Arrangement")
        Btn { text: Tr.t("Next to each other"); variant: "outline"; checkable: true; e2e: "displays-dir-row"
              active: !!dp.draft && dp.draft.direction === "row"; enabled: !dp.busy; onClicked: dp.setDirection("row") }
        Btn { text: Tr.t("One above the other"); variant: "outline"; checkable: true; e2e: "displays-dir-column"
              active: !!dp.draft && dp.draft.direction === "column"; enabled: !dp.busy; onClicked: dp.setDirection("column") }
    }
    // A count, not the list: the rows (and the focus on their buttons)
    // stay while the order changes.
    Repeater {
        model: dp.list.length > 1 ? dp.onOrder.length : 0
        delegate: RowLayout {
            id: ordRow
            required property int index
            readonly property string modelData: dp.onOrder[index] || ""
            readonly property var disp: dp.list.find(d => d.name === modelData) || ({ name: modelData })
            readonly property int count: dp.onOrder.length
            Layout.fillWidth: true
            spacing: Theme.s3
            Txt { text: dp.numOf(ordRow.modelData) + "  " + dp.nameOf(ordRow.disp); Layout.fillWidth: true; elide: Text.ElideRight } // i18n: not text (a number and a name)
            NavRow {
                spacing: Theme.s1
                Accessible.name: Tr.t("Move %1").arg(dp.nameOf(ordRow.disp))
                Btn {
                    text: dp.draft.direction === "column" ? Tr.t("Move up") : Tr.t("Move left")
                    variant: "ghost"; e2e: "displays-earlier-" + ordRow.index
                    enabled: ordRow.index > 0 && !dp.busy
                    onClicked: dp.move(ordRow.modelData, -1)
                }
                Btn {
                    text: dp.draft.direction === "column" ? Tr.t("Move down") : Tr.t("Move right")
                    variant: "ghost"; e2e: "displays-later-" + ordRow.index
                    enabled: ordRow.index < ordRow.count - 1 && !dp.busy
                    onClicked: dp.move(ordRow.modelData, 1)
                }
            }
        }
    }

    // ---- The main display ------------------------------------------------
    // Number 1: where the login screen shows its card, and the suggestion
    // where the panel or the dock goes on one display. Automatic: the
    // built-in display when it is in use, else the largest. Kept with
    // these displays, by monitor.
    Section { visible: dp.list.length > 1; title: Tr.t("Main display") }
    Txt {
        visible: dp.list.length > 1
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"; color: Theme.textMuted
        text: Tr.t("Display 1. The login screen shows its card there. Automatic uses the built-in display when it is in use, else the largest one.")
    }
    NavFlow {
        visible: dp.list.length > 1
        Layout.fillWidth: true
        spacing: Theme.s2
        Accessible.name: Tr.t("Main display")
        Btn {
            text: Tr.t("Automatic"); variant: "outline"; checkable: true; e2e: "displays-main-auto"
            active: !!dp.info && !dp.info.main_choice
            enabled: !dp.busy
            onClicked: dp.setMain("")
        }
        Repeater {
            model: dp.list
            delegate: Btn {
                required property var modelData
                text: dp.nameOf(modelData)
                variant: "outline"; checkable: true; e2e: "displays-main-" + modelData.name
                active: !!dp.info && dp.info.main_choice === modelData.key
                enabled: !dp.busy && modelData.enabled
                onClicked: dp.setMain(modelData.key)
            }
        }
    }

    // ---- Each display --------------------------------------------------
    Repeater {
        model: dp.list
        delegate: ColumnLayout {
            id: card
            required property var modelData
            required property int index
            readonly property var c: dp.cur(modelData.name)
            readonly property bool on: c !== null && c.enabled
            readonly property var res: dp.resolutionOf(modelData)
            // The choices, read by index: the Repeaters below take counts,
            // so their buttons (and the keyboard focus) stay while the
            // page's choices change.
            readonly property var scaleList: on ? dp.scalesOf(modelData) : []
            readonly property var resList: {
                const all = dp.resolutionsOf(modelData);
                if (dp.showAll[modelData.name] || all.length <= 6) return all;
                const top = all.slice(0, 6);
                if (res && !top.some(r => r.width === res.width && r.height === res.height)) top.push(res);
                return top;
            }
            readonly property var rateList: res ? (res.refreshes || []) : []
            Layout.fillWidth: true
            spacing: Theme.s3

            RowLayout {
                Layout.fillWidth: true
                Layout.topMargin: Theme.s2
                spacing: Theme.s3
                Rectangle {
                    implicitWidth: Theme.fontSize * 2.4; implicitHeight: implicitWidth; radius: Theme.radiusSm
                    color: Theme.alpha(Theme.accent, 0.14)
                    Txt { anchors.centerIn: parent; text: dp.numOf(card.modelData.name); font.weight: Font.DemiBold; color: Theme.accent }
                }
                ColumnLayout {
                    Layout.fillWidth: true
                    spacing: 0
                    Txt { text: dp.nameOf(card.modelData); role: "large"; font.weight: Font.DemiBold; Layout.fillWidth: true; elide: Text.ElideRight }
                    Txt { text: dp.detailOf(card.modelData); role: "small"; color: Theme.textMuted; Layout.fillWidth: true; elide: Text.ElideRight }
                }
                Txt { visible: dp.list.length > 1; text: card.on ? Tr.t("In use") : Tr.t("Not in use"); color: Theme.textMuted }
                Toggle {
                    visible: dp.list.length > 1
                    e2e: "displays-enable-" + card.index
                    label: Tr.t("Use %1").arg(dp.nameOf(card.modelData))
                    checked: card.on
                    // The last display on cannot be turned off.
                    enabled: !dp.busy && !(card.on && dp.enabledCount <= 1)
                    onToggled: dp.edit(card.modelData.name, { enabled: !card.on })
                }
            }

            // Scale: the main item.
            Txt { visible: card.on; text: Tr.t("Scale"); font.weight: Font.Medium }
            Txt {
                visible: card.on
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"; color: Theme.textMuted
                text: card.modelData.default_scale > 1
                      ? Tr.t("Makes text, windows and the panel bigger. Recommended for this display: %1%.").arg(dp.pct(card.modelData.default_scale))
                      : Tr.t("Makes text, windows and the panel bigger.")
            }
            NavFlow {
                visible: card.on
                Layout.fillWidth: true
                spacing: Theme.s2
                Accessible.name: Tr.t("Scale of %1").arg(dp.nameOf(card.modelData))
                Repeater {
                    model: card.scaleList.length
                    delegate: Btn {
                        required property int index
                        readonly property real modelData: card.scaleList[index] || 1
                        text: modelData === card.modelData.default_scale && card.modelData.default_scale > 1
                              ? Tr.t("%1% (recommended)").arg(dp.pct(modelData)) : Tr.t("%1%").arg(dp.pct(modelData))
                        variant: "outline"; checkable: true
                        e2e: "displays-scale-" + card.index + "-" + dp.pct(modelData)
                        active: !!card.c && Math.abs(card.c.scale - modelData) < 0.001
                        enabled: !dp.busy
                        onClicked: dp.edit(card.modelData.name, { scale: modelData })
                    }
                }
            }

            // Resolution.
            Txt { visible: card.on; text: Tr.t("Resolution"); font.weight: Font.Medium }
            NavFlow {
                visible: card.on
                Layout.fillWidth: true
                spacing: Theme.s2
                Accessible.name: Tr.t("Resolution of %1").arg(dp.nameOf(card.modelData))
                Repeater {
                    model: card.resList.length
                    delegate: Btn {
                        required property int index
                        readonly property var modelData: card.resList[index] || ({ width: 0, height: 0, preferred: false })
                        text: modelData.preferred ? Tr.t("%1 (native)").arg(modelData.width + " × " + modelData.height) : modelData.width + " × " + modelData.height // i18n: not text (a size)
                        variant: "outline"; checkable: true
                        e2e: "displays-res-" + card.index + "-" + modelData.width + "x" + modelData.height
                        active: !!card.c && card.c.width === modelData.width && card.c.height === modelData.height
                        enabled: !dp.busy
                        onClicked: dp.pickResolution(card.modelData, modelData)
                    }
                }
                Btn {
                    visible: dp.resolutionsOf(card.modelData).length > 6 && !dp.showAll[card.modelData.name]
                    text: Tr.t("More resolutions"); variant: "ghost"; e2e: "displays-res-more-" + card.index
                    onClicked: { const s = Object.assign({}, dp.showAll); s[card.modelData.name] = true; dp.showAll = s; }
                }
            }

            // Refresh rate, for the chosen resolution.
            Txt { visible: card.on && card.rateList.length > 1; text: Tr.t("Refresh rate"); font.weight: Font.Medium }
            NavFlow {
                visible: card.on && card.rateList.length > 1
                Layout.fillWidth: true
                spacing: Theme.s2
                Accessible.name: Tr.t("Refresh rate of %1").arg(dp.nameOf(card.modelData))
                Repeater {
                    model: card.rateList.length
                    delegate: Btn {
                        required property int index
                        readonly property int modelData: card.rateList[index] || 0
                        text: dp.hz(modelData); variant: "outline"; checkable: true
                        e2e: "displays-rate-" + card.index + "-" + modelData
                        active: !!card.c && card.c.refresh === modelData
                        enabled: !dp.busy
                        onClicked: dp.edit(card.modelData.name, { refresh: modelData })
                    }
                }
            }

            // Orientation.
            Txt { visible: card.on; text: Tr.t("Orientation"); font.weight: Font.Medium }
            NavFlow {
                visible: card.on
                Layout.fillWidth: true
                spacing: Theme.s2
                Accessible.name: Tr.t("Orientation of %1").arg(dp.nameOf(card.modelData))
                Repeater {
                    model: ["normal", "90", "270", "180"] // i18n: not text (transform values, labeled by dp.orientText)
                    delegate: Btn {
                        required property var modelData
                        text: dp.orientText(modelData); variant: "outline"; checkable: true
                        e2e: "displays-orient-" + card.index + "-" + modelData
                        active: !!card.c && card.c.transform === modelData
                        enabled: !dp.busy
                        onClicked: dp.edit(card.modelData.name, { transform: modelData })
                    }
                }
            }
        }
    }

    // ---- Keep or revert: a sheet over the window. It opens on Revert (a
    // stray Return never keeps a change the person cannot see); Escape is
    // Revert; the daemon reverts by itself when the time runs out.
    Item {
        id: sheetHolder
        Layout.preferredWidth: 0
        Layout.preferredHeight: 0
        Item {
            id: sheet
            visible: dp.pending !== null && dp.visible
            parent: dp.Window.window ? dp.Window.window.contentItem : sheetHolder
            anchors.fill: parent
            z: 1000
            focus: visible
            onVisibleChanged: {
                if (visible) Qt.callLater(() => { Ui.focusVisible = true; revertBtn.forceActiveFocus(Qt.TabFocusReason); });
                // Never leave the keyboard on a hidden button.
                else if (revertBtn.activeFocus || keepBtn.activeFocus || sheet.activeFocus) Qt.callLater(dp.focusScale);
            }
            Keys.onEscapePressed: if (!dp.busy) dp.decide(false)
            Rectangle { anchors.fill: parent; color: Theme.scrim }
            MouseArea { anchors.fill: parent; hoverEnabled: true }
            Rectangle {
                anchors.centerIn: parent
                width: Math.min(520, parent.width - Theme.s4 * 2)
                height: sheetCol.implicitHeight + Theme.s4 * 2
                radius: Theme.radiusLg; color: Theme.surface; border.width: 1; border.color: Theme.border
                Accessible.role: Accessible.Dialog
                Accessible.name: Tr.t("Keep these display settings?")
                ColumnLayout {
                    id: sheetCol
                    anchors.left: parent.left; anchors.right: parent.right; anchors.top: parent.top; anchors.margins: Theme.s4
                    spacing: Theme.s3
                    Row {
                        spacing: Theme.s2
                        Rectangle {
                            width: Theme.fontSize * 3; height: width; radius: Theme.radiusMd
                            color: Theme.alpha(Theme.accent, 0.16)
                            Icon { anchors.centerIn: parent; name: "screen"; color: Theme.accent; size: Theme.fontSize * 1.6 }
                        }
                        Txt { text: Tr.t("Keep these display settings?"); role: "title"; anchors.verticalCenter: parent.verticalCenter }
                    }
                    Txt {
                        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
                        text: Tr.n("If you do nothing, the previous settings come back in %1 second.", "If you do nothing, the previous settings come back in %1 seconds.", dp.secondsLeft)
                        Accessible.role: Accessible.AlertMessage
                    }
                    Flow {
                        Layout.fillWidth: true
                        layoutDirection: Qt.RightToLeft
                        spacing: Theme.s2
                        Btn { id: keepBtn; text: Tr.t("Keep changes"); icon: "check"; variant: "primary"; e2e: "displays-keep"; enabled: !dp.busy; onClicked: dp.decide(true) }
                        Btn { id: revertBtn; text: Tr.t("Revert"); icon: "undo"; variant: "outline"; e2e: "displays-revert"; enabled: !dp.busy; onClicked: dp.decide(false) }
                    }
                }
            }
        }
    }

    component Section: Txt {
        property string title
        text: title
        role: "large"
        font.weight: Font.DemiBold
        topPadding: Theme.s2
    }
}
