import QtQuick
import QtQuick.Layouts

// Settings, Mouse and touchpad: the touchpad on or off (and off while a
// mouse is connected), tap to click, natural scrolling, speed, disable
// while typing, scroll and click methods; the mouse's speed, acceleration,
// natural scrolling and left handed. A control shows only when a device
// reports the setting (sway's libinput capabilities); niri reports no
// devices' settings, so there every control shows. Every change applies at
// once: the daemon (pointer.set) keeps it in ~/.config/basalt/pointer.json
// and sets it through the compositor, never in the person's own config.
ColumnLayout {
    id: page
    spacing: Theme.s4

    property var info: null
    property string status: ""
    property bool statusError: false
    readonly property var st: info ? info.settings : null
    readonly property var tp: st ? st.touchpad : ({})
    readonly property var ms: st ? st.mouse : ({})
    readonly property bool detailed: info !== null && info.detailed === true
    readonly property var devices: info ? (info.devices || []) : []
    // The first touchpad and the first mouse the compositor reports: what
    // they support, and their values while the person kept the default.
    readonly property var pad: devices.find(d => d.kind === "touchpad") || null
    readonly property var mouse: devices.find(d => d.kind === "mouse" && d.speed !== undefined) || devices.find(d => d.kind === "mouse") || null
    readonly property bool hasPad: info !== null && info.touchpads > 0
    readonly property bool hasMouse: info !== null && (info.mice > 0 || (!detailed && mouse !== null))

    function load() { Bus.call("pointer.state", {}, (ok, res) => { if (ok) page.info = res; }); }
    Component.onCompleted: load()
    Connections {
        target: Bus
        function onEvent(name, data) { if (name === "pointer") page.info = data; }
        function onReadyChanged() { if (Bus.ready) page.load(); }
    }

    function set(change) {
        Bus.call("pointer.set", change, (ok, res) => {
            if (ok) { page.info = res; page.status = ""; page.statusError = false; }
            else { page.status = String(res); page.statusError = true; }
        });
    }
    // A setting's value: the person's choice, else what the device uses,
    // else def.
    function val(mine, dev, def) { return mine !== undefined && mine !== null ? mine : (dev !== undefined && dev !== null ? dev : def); }
    // Whether a device supports a setting (always, without the details).
    function can(dev, key) { return !page.detailed || (dev !== null && dev[key] !== undefined); }

    Txt { text: Tr.t("Mouse and touchpad"); role: "display" }
    Txt {
        visible: page.info !== null && page.info.available === false
        text: Tr.t("This compositor does not offer mouse and touchpad settings.")
        color: Theme.textMuted
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
    }
    Txt {
        visible: page.info !== null && !page.detailed && page.info.available !== false
        text: Tr.t("niri does not report what each device supports, so every setting is shown; one your device does not have changes nothing.")
        role: "small"; color: Theme.textMuted
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
    }

    // ---- Touchpad --------------------------------------------------------
    Section { title: Tr.t("Touchpad"); visible: page.hasPad }
    Row2 {
        visible: page.hasPad
        label: Tr.t("Touchpad")
        sub: page.info && page.info.kept_on ? Tr.t("Left on: no mouse was connected when the session started.") : ""
        Toggle {
            e2e: "pointer-touchpad"
            label: Tr.t("Touchpad")
            checked: page.info !== null && page.info.touchpad_on
            onToggled: page.set({ touchpad: { off: checked } })
        }
    }
    Row2 {
        visible: page.hasPad
        label: Tr.t("Turn the touchpad off while a mouse is connected")
        Toggle {
            e2e: "pointer-off-with-mouse"
            label: Tr.t("Turn the touchpad off while a mouse is connected")
            checked: page.tp.off_with_mouse === true
            onToggled: page.set({ touchpad: { off_with_mouse: !checked } })
        }
    }
    Row2 {
        visible: page.hasPad && page.can(page.pad, "tap")
        label: Tr.t("Tap to click")
        Toggle {
            e2e: "pointer-tap"
            label: Tr.t("Tap to click")
            checked: page.val(page.tp.tap, page.pad ? page.pad.tap : undefined, true)
            onToggled: page.set({ touchpad: { tap: !checked } })
        }
    }
    Row2 {
        visible: page.hasPad && page.can(page.pad, "natural_scroll")
        label: Tr.t("Natural scrolling")
        sub: Tr.t("The content follows your fingers.")
        Toggle {
            e2e: "pointer-tp-natural"
            label: Tr.t("Natural scrolling")
            checked: page.val(page.tp.natural_scroll, page.pad ? page.pad.natural_scroll : undefined, true)
            onToggled: page.set({ touchpad: { natural_scroll: !checked } })
        }
    }
    Row2 {
        visible: page.hasPad && page.can(page.pad, "dwt")
        label: Tr.t("Disable while typing")
        Toggle {
            e2e: "pointer-dwt"
            label: Tr.t("Disable while typing")
            checked: page.val(page.tp.dwt, page.pad ? page.pad.dwt : undefined, true)
            onToggled: page.set({ touchpad: { dwt: !checked } })
        }
    }
    SpeedRow {
        visible: page.hasPad && page.can(page.pad, "speed")
        label: Tr.t("Touchpad speed")
        e2e: "pointer-tp-speed"
        value: page.val(page.tp.speed, page.pad ? page.pad.speed : undefined, 0)
        onCommitted: v => page.set({ touchpad: { speed: v } })
    }
    Txt { visible: page.hasPad && page.can(page.pad, "scroll_method"); text: Tr.t("Scrolling"); font.weight: Font.Medium }
    NavRow {
        visible: page.hasPad && page.can(page.pad, "scroll_method")
        spacing: Theme.s2
        Accessible.name: Tr.t("Scrolling")
        readonly property string cur: page.val(page.tp.scroll_method, page.pad ? page.pad.scroll_method : undefined, "two_finger")
        Btn { text: Tr.t("Two fingers"); variant: "outline"; checkable: true; e2e: "pointer-scroll-two"; active: parent.cur === "two_finger"; onClicked: page.set({ touchpad: { scroll_method: "two_finger" } }) }
        Btn { text: Tr.t("Along the edge"); variant: "outline"; checkable: true; e2e: "pointer-scroll-edge"; active: parent.cur === "edge"; onClicked: page.set({ touchpad: { scroll_method: "edge" } }) }
    }
    Txt { visible: page.hasPad && page.can(page.pad, "click_method"); text: Tr.t("Secondary click"); font.weight: Font.Medium }
    NavRow {
        visible: page.hasPad && page.can(page.pad, "click_method")
        spacing: Theme.s2
        Accessible.name: Tr.t("Secondary click")
        readonly property string cur: page.val(page.tp.click_method, page.pad ? page.pad.click_method : undefined, "button_areas")
        Btn { text: Tr.t("Bottom right corner"); variant: "outline"; checkable: true; e2e: "pointer-click-areas"; active: parent.cur === "button_areas"; onClicked: page.set({ touchpad: { click_method: "button_areas" } }) }
        Btn { text: Tr.t("Two fingers"); variant: "outline"; checkable: true; e2e: "pointer-click-fingers"; active: parent.cur === "clickfinger"; onClicked: page.set({ touchpad: { click_method: "clickfinger" } }) }
    }
    Txt {
        visible: page.hasPad
        text: page.info && page.info.shortcut
            ? Tr.t("Without a mouse, turn the touchpad back on with %1, the touchpad key, or quick settings (Super+S).").arg(page.info.shortcut)
            : Tr.t("Without a mouse, turn the touchpad back on with the touchpad key or quick settings (Super+S). A key of your own: Keyboard, Shortcuts.")
        role: "small"; color: Theme.textMuted
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
    }

    // ---- Mouse -----------------------------------------------------------
    Section { title: Tr.t("Mouse") }
    Txt {
        visible: !page.hasMouse
        text: Tr.t("No mouse is connected. Its settings show here when one is.")
        color: Theme.textMuted
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
    }
    SpeedRow {
        visible: page.hasMouse && page.can(page.mouse, "speed")
        label: Tr.t("Mouse speed")
        e2e: "pointer-mouse-speed"
        value: page.val(page.ms.speed, page.mouse ? page.mouse.speed : undefined, 0)
        onCommitted: v => page.set({ mouse: { speed: v } })
    }
    Txt { visible: page.hasMouse && page.can(page.mouse, "accel_profile"); text: Tr.t("Acceleration"); font.weight: Font.Medium }
    NavRow {
        visible: page.hasMouse && page.can(page.mouse, "accel_profile")
        spacing: Theme.s2
        Accessible.name: Tr.t("Acceleration")
        readonly property string cur: page.val(page.ms.accel_profile, page.mouse ? page.mouse.accel_profile : undefined, "adaptive")
        Btn { text: Tr.t("Adaptive: faster moves go further"); variant: "outline"; checkable: true; e2e: "pointer-accel-adaptive"; active: parent.cur === "adaptive"; onClicked: page.set({ mouse: { accel_profile: "adaptive" } }) }
        Btn { text: Tr.t("Flat: the same for every move"); variant: "outline"; checkable: true; e2e: "pointer-accel-flat"; active: parent.cur === "flat"; onClicked: page.set({ mouse: { accel_profile: "flat" } }) }
    }
    Row2 {
        visible: page.hasMouse && page.can(page.mouse, "natural_scroll")
        label: Tr.t("Natural scrolling")
        Toggle {
            e2e: "pointer-mouse-natural"
            label: Tr.t("Natural scrolling")
            checked: page.val(page.ms.natural_scroll, page.mouse ? page.mouse.natural_scroll : undefined, false)
            onToggled: page.set({ mouse: { natural_scroll: !checked } })
        }
    }
    Row2 {
        visible: page.hasMouse && page.can(page.mouse, "left_handed")
        label: Tr.t("Left handed")
        sub: Tr.t("The main button is the right one.")
        Toggle {
            e2e: "pointer-left-handed"
            label: Tr.t("Left handed")
            checked: page.val(page.ms.left_handed, page.mouse ? page.mouse.left_handed : undefined, false)
            onToggled: page.set({ mouse: { left_handed: !checked } })
        }
    }

    // ---- Devices -----------------------------------------------------------
    Section { title: Tr.t("Devices"); visible: page.devices.length > 0 }
    Repeater {
        model: page.devices
        delegate: RowLayout {
            required property var modelData
            Layout.fillWidth: true
            spacing: Theme.s2
            Icon { name: modelData.kind === "touchpad" ? "touchpad" : "mouse"; color: Theme.textMuted }
            Txt { text: modelData.name; Layout.fillWidth: true; elide: Text.ElideRight }
            Txt {
                text: modelData.kind === "touchpad" ? Tr.t("Touchpad") : Tr.t("Pointer")
                role: "small"; color: Theme.textMuted
            }
        }
    }

    Txt {
        visible: page.status !== ""
        text: page.status
        color: page.statusError ? Theme.danger : Theme.success
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
        Accessible.role: Accessible.AlertMessage
        Accessible.name: page.status
    }
    Repeater {
        model: page.info ? (page.info.problems || []) : []
        delegate: Txt { required property var modelData; text: modelData; color: Theme.warning; Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone }
    }
    Txt {
        visible: page.info !== null && !!page.info.error
        text: page.info && page.info.error ? Tr.t("The compositor did not take every setting: %1").arg(page.info.error) : ""
        color: Theme.danger
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
    }

    // A label (and an optional line under it) with a control on the right.
    component Row2: RowLayout {
        id: r2
        property string label
        property string sub: ""
        default property alias control: holder.data
        Layout.fillWidth: true
        spacing: Theme.s3
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 0
            Txt { text: r2.label; Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone }
            Txt { visible: r2.sub !== ""; text: r2.sub; role: "small"; color: Theme.textMuted; Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone }
        }
        Item {
            id: holder
            implicitWidth: childrenRect.width
            implicitHeight: childrenRect.height
        }
    }

    // Speed from slower (-1) to faster (1), saved when the slider rests.
    component SpeedRow: RowLayout {
        id: sr
        property string label
        property string e2e: ""
        property real value
        property real live: value
        signal committed(real v)
        Layout.fillWidth: true
        spacing: Theme.s3
        onValueChanged: live = value
        Txt { text: sr.label; Layout.preferredWidth: 200; wrapMode: Text.Wrap; elide: Text.ElideNone }
        Txt { text: Tr.t("Slower"); role: "small"; color: Theme.textMuted }
        Slider {
            Layout.fillWidth: true
            accessibleName: sr.label
            e2e: sr.e2e
            from: -1; to: 1; stepSize: 0.05; value: sr.live
            onMoved: v => { sr.live = v; commit.restart(); }
        }
        Txt { text: Tr.t("Faster"); role: "small"; color: Theme.textMuted }
        Timer { id: commit; interval: 400; onTriggered: sr.committed(Math.round(sr.live * 100) / 100) }
    }

    component Section: Txt {
        property string title
        text: title
        role: "large"
        font.weight: Font.DemiBold
        topPadding: Theme.s2
    }
}
