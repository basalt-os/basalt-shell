import QtQuick
import QtQuick.Layouts
import Quickshell
import "calendar.js" as Cal

// Settings, Date and time: automatic time (NTP) on or off, the time zone
// (a searchable list of the system's zones), the date and time by hand
// while automatic time is off, and how the hardware clock keeps time
// (shown, never changed). Every change goes to the daemon (datetime.*),
// which asks systemd-timedated; timedated asks polkit, and the
// administrator's password is typed on the shell's own dialog, never in
// this program. The clock's format (24 hours or AM/PM) follows the
// session's language and region; there is no separate setting for it.
ColumnLayout {
    id: dt
    spacing: Theme.s4

    property var st: null
    property bool busy: false
    property string status: ""
    property bool statusError: false
    // Which section the status line is shown under: "ntp", "zone" or
    // "hand", the one whose change it is about.
    property string statusAt: ""
    property bool picking: false
    property string query: ""
    property var zones: []
    readonly property bool shown: visible && Ui.settings
    readonly property var loc: Qt.locale()
    readonly property bool ok: dt.st !== null && dt.st.available === true
    // Every match, and the first ones shown (a few hundred rows would slow
    // the page; typing narrows the list).
    readonly property var allMatches: dt.picking ? Cal.matchZones(dt.zones, dt.query, dt.ok ? dt.st.timezone : "", 100000) : []
    readonly property var matches: dt.allMatches.slice(0, 120)

    SystemClock { id: clock; precision: SystemClock.Minutes; onDateChanged: dt.now = date }
    // The time shown: the clock's minute, or right away after a change
    // (the daemon's "datetime" event; the clock alone waits for its minute).
    property date now: new Date()
    Connections {
        target: Bus
        function onEvent(name, data) { if (name === "datetime") { dt.now = new Date(); dt.st = data; } }
    }

    function load() {
        Bus.call("datetime.state", {}, (ok, res) => { if (ok) dt.st = res; });
    }
    // One change: the password prompt may take a while, so the page says
    // what it waits for, under the control that made the change.
    function run(op, args, good, after) {
        dt.busy = true;
        dt.statusAt = op === "datetime.ntp" ? "ntp" : (op === "datetime.timezone" ? "zone" : "hand");
        dt.status = Tr.t("Waiting for the administrator's password.");
        dt.statusError = false;
        Bus.call(op, args, (ok, res) => {
            dt.busy = false;
            if (ok) { dt.st = res; dt.status = good; dt.statusError = false; }
            else { dt.status = String(res); dt.statusError = true; dt.load(); }
            if (after) after(ok);
        });
    }
    function zoneText(id, offset) {
        return Tr.t("%1 (%2)").arg(id.replace(/_/g, " ")).arg(Cal.offsetText(offset));
    }
    function openPicker() {
        dt.picking = true;
        dt.query = "";
        search.text = "";
        if (dt.zones.length === 0)
            Bus.call("datetime.zones", {}, (ok, res) => {
                if (ok) dt.zones = res.zones || [];
                else { dt.status = String(res); dt.statusError = true; dt.statusAt = "zone"; }
            });
        Qt.callLater(() => search.focusInput());
    }
    function closePicker(focus) {
        dt.picking = false;
        dt.query = "";
        search.text = "";
        if (focus) Qt.callLater(() => { const it = Nav.find(dt, "datetime-zone-change"); if (it) it.forceActiveFocus(Qt.TabFocusReason); });
    }
    function pick(z) {
        dt.closePicker(true);
        if (dt.ok && z.id === dt.st.timezone) return;
        dt.run("datetime.timezone", { zone: z.id }, Tr.t("The time zone is now %1.").arg(z.id.replace(/_/g, " ")));
    }
    // The fields by hand start from the clock now.
    property var hand: ({ d: "", M: "", y: "" })
    function fill() {
        const d = new Date();
        dt.hand = { d: String(d.getDate()), M: String(d.getMonth() + 1), y: String(d.getFullYear()) };
        timeField.text = Cal.timeText(d);
    }
    function setByHand() {
        const y = Number(dt.hand.y), m = Number(dt.hand.M), d = Number(dt.hand.d);
        const t = Cal.parseTime(timeField.text);
        if (!Number.isInteger(y) || !Number.isInteger(m) || !Number.isInteger(d) || t === "" || m < 1 || m > 12 || d < 1 || d > 31) {
            dt.status = Tr.t("That date or time is not valid.");
            dt.statusError = true;
            dt.statusAt = "hand";
            return;
        }
        const n = Cal.dayNum(y, m - 1, d);
        const p = Cal.fromNum(n);
        if (p.y !== y || p.m !== m - 1 || p.d !== d) {
            dt.status = Tr.t("That date or time is not valid.");
            dt.statusError = true;
            dt.statusAt = "hand";
            return;
        }
        dt.run("datetime.time", { date: Cal.isoDate(n), time: t }, Tr.t("The date and time were set."));
    }
    // The order of day, month and year in the locale's short date.
    readonly property var dateOrder: {
        const f = dt.loc.dateFormat(Locale.ShortFormat);
        const at = c => { const i = f.indexOf(c); return i < 0 ? 99 : i; };
        return ["d", "M", "y"].sort((a, b) => at(a) - at(b));
    }

    onShownChanged: if (shown) { dt.status = ""; dt.closePicker(false); dt.load(); dt.fill(); }
    // Whether the clock is synchronized changes on its own.
    Timer { running: dt.shown && !dt.busy; interval: 10000; repeat: true; onTriggered: dt.load() }
    // Automatic time just turned off: the fields start from the clock
    // (never while the person types: the state is read again every 10 s).
    property bool lastNtp: true
    Connections {
        target: dt
        function onStChanged() {
            if (!dt.ok) return;
            if (!dt.st.ntp && dt.lastNtp) dt.fill();
            dt.lastNtp = dt.st.ntp;
        }
    }

    Txt { text: Tr.t("Date and time"); role: "display" }
    Txt {
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted
        text: Tr.t("The computer's clock and time zone, for everyone who uses it. Changing them needs an administrator's password.")
    }
    Txt {
        visible: dt.st !== null && !dt.ok
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.warning
        text: dt.st && dt.st.problem ? dt.st.problem : ""
    }

    // Now.
    ColumnLayout {
        Layout.fillWidth: true
        spacing: 0
        Txt {
            text: dt.now.toLocaleTimeString(dt.loc, Locale.ShortFormat)
            role: "title"
            Accessible.name: Tr.t("Time now: %1").arg(text)
        }
        Txt { text: dt.now.toLocaleDateString(dt.loc, Locale.LongFormat); Layout.fillWidth: true }
        Txt {
            Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
            role: "small"; color: Theme.textMuted
            text: Tr.t("The clock shows 24 hours or AM and PM as your language and region write it.")
        }
    }

    // ---- Automatic time ------------------------------------------------
    RowLayout {
        visible: dt.ok
        Layout.fillWidth: true
        spacing: Theme.s3
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 0
            Txt { text: Tr.t("Set the time automatically"); Layout.fillWidth: true }
            Txt {
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
                role: "small"; color: Theme.textMuted
                text: !dt.ok ? "" : (!dt.st.can_ntp ? Tr.t("No time synchronization service is installed.")
                      : (!dt.st.ntp ? Tr.t("Off: the clock keeps the time you set.")
                      : (dt.st.synchronized ? Tr.t("On: synchronized with a time server over the network.")
                      : Tr.t("On: not synchronized yet. It needs the network."))))
            }
        }
        Toggle {
            e2e: "datetime-ntp"
            label: Tr.t("Set the time automatically")
            enabled: dt.ok && (dt.st.can_ntp || dt.st.ntp)
            busy: dt.busy
            checked: dt.ok && dt.st.ntp === true
            onToggled: {
                const on = !checked;
                dt.run("datetime.ntp", { on: on }, on ? Tr.t("Automatic time is on.") : Tr.t("Automatic time is off. You can set the date and time below."));
            }
        }
    }
    Status { at: "ntp" }

    // ---- Time zone -----------------------------------------------------
    Section { title: Tr.t("Time zone"); visible: dt.ok }
    RowLayout {
        visible: dt.ok && !dt.picking
        Layout.fillWidth: true
        spacing: Theme.s3
        Txt {
            Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
            text: dt.ok && dt.st.timezone ? dt.zoneText(dt.st.timezone, dt.st.offset) : Tr.t("Not set")
        }
        Btn {
            text: Tr.t("Change"); variant: "outline"; e2e: "datetime-zone-change"
            accessibleName: Tr.t("Change the time zone")
            enabled: !dt.busy
            onClicked: dt.openPicker()
        }
    }
    // The picker: search, then choose (Return takes the first match).
    Rectangle {
        id: picker
        visible: dt.ok && dt.picking
        Layout.fillWidth: true
        implicitHeight: pickCol.implicitHeight + Theme.s3 * 2
        radius: Theme.radiusMd; color: Theme.bg; border.width: 1; border.color: Theme.accent
        // Escape closes the picker (not the page).
        Keys.onEscapePressed: e => { dt.closePicker(true); e.accepted = true; }
        ColumnLayout {
            id: pickCol
            anchors.left: parent.left; anchors.right: parent.right; anchors.top: parent.top; anchors.margins: Theme.s3
            spacing: Theme.s2
            RowLayout {
                Layout.fillWidth: true
                spacing: Theme.s2
                Field {
                    id: search
                    Layout.fillWidth: true
                    icon: "search"; e2e: "datetime-zone-search"
                    placeholder: Tr.t("Search a city or region, like Sao Paulo or UTC-3")
                    accessibleName: Tr.t("Search time zones")
                    onEdited: t => dt.query = t
                    onAccepted: if (dt.matches.length > 0) dt.pick(dt.matches[0])
                    onDownPressed: { const it = Nav.find(results, "datetime-zone-pick-0"); if (it) it.forceActiveFocus(Qt.TabFocusReason); }
                }
                Btn { text: Tr.t("Cancel"); variant: "ghost"; e2e: "datetime-zone-cancel"; onClicked: dt.closePicker(true) }
            }
            Txt {
                visible: dt.zones.length > 0
                role: "small"; color: Theme.textMuted
                text: dt.allMatches.length === 0 ? Tr.t("No time zone matches.")
                      : (dt.allMatches.length > dt.matches.length ? Tr.t("%1 time zones, the first %2 shown: type to narrow the list.").arg(dt.allMatches.length).arg(dt.matches.length)
                      : Tr.n("%1 time zone", "%1 time zones", dt.allMatches.length))
            }
            NavColumn {
                id: results
                Layout.fillWidth: true
                spacing: 2
                wrap: false
                Accessible.name: Tr.t("Time zones")
                Repeater {
                    model: dt.matches
                    delegate: Pressable {
                        id: zrow
                        required property var modelData
                        required property int index
                        readonly property bool current: dt.ok && modelData.id === dt.st.timezone
                        width: results.width
                        height: zline.implicitHeight + Theme.s2
                        radius: Theme.radiusSm
                        color: hovered ? Theme.hover : (current ? Theme.accentSoft : "transparent")
                        e2e: "datetime-zone-pick-" + index
                        navKey: "datetime-zone-pick-" + index
                        accessibleName: dt.zoneText(modelData.id, modelData.offset) + (current ? ", " + Tr.t("current") : "")
                        onClicked: dt.pick(modelData)
                        Keys.onUpPressed: e => { if (index === 0) { search.focusInput(); e.accepted = true; } else e.accepted = false; }
                        RowLayout {
                            id: zline
                            anchors.left: parent.left; anchors.right: parent.right; anchors.verticalCenter: parent.verticalCenter
                            anchors.leftMargin: Theme.s2; anchors.rightMargin: Theme.s2
                            Txt { text: Cal.zoneCity(zrow.modelData.id); font.weight: zrow.current ? Font.DemiBold : Font.Normal }
                            Txt { Layout.fillWidth: true; text: Cal.zoneRegion(zrow.modelData.id); role: "small"; color: Theme.textMuted }
                            Txt { text: Cal.offsetText(zrow.modelData.offset); role: "small"; color: Theme.textMuted }
                        }
                    }
                }
            }
        }
    }
    Status { at: "zone" }

    // ---- By hand -------------------------------------------------------
    Section { title: Tr.t("Set the date and time"); visible: dt.ok }
    Txt {
        visible: dt.ok && dt.st.ntp
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted
        text: Tr.t("Turn automatic time off to set the date and time by hand.")
    }
    RowLayout {
        visible: dt.ok && !dt.st.ntp
        Layout.fillWidth: true
        spacing: Theme.s2
        // Day, month and year in the order of the locale's short date,
        // each with its name above it.
        Repeater {
            model: dt.dateOrder
            delegate: ColumnLayout {
                id: part
                required property var modelData
                readonly property string label: modelData === "d" ? Tr.t("Day") : (modelData === "M" ? Tr.t("Month") : Tr.t("Year"))
                spacing: Theme.s1
                Txt { text: part.label; role: "small"; color: Theme.textMuted }
                Field {
                    implicitWidth: Theme.fontSize * (part.modelData === "y" ? 6 : 4.5)
                    e2e: "datetime-" + (part.modelData === "d" ? "day" : (part.modelData === "M" ? "month" : "year"))
                    accessibleName: part.label
                    text: dt.hand[part.modelData]
                    onEdited: t => { const h = Object.assign({}, dt.hand); h[part.modelData] = t; dt.hand = h; }
                    onAccepted: dt.setByHand()
                }
            }
        }
        ColumnLayout {
            spacing: Theme.s1
            Txt { text: Tr.t("Time (24 hours)"); role: "small"; color: Theme.textMuted }
            Field {
                id: timeField
                implicitWidth: Theme.fontSize * 7
                e2e: "datetime-time"
                placeholder: "14:30" // i18n: not text (an example of the format)
                accessibleName: Tr.t("Time, 24 hours, like 14:30")
                onAccepted: dt.setByHand()
            }
        }
        Btn {
            Layout.alignment: Qt.AlignBottom
            Layout.preferredHeight: timeField.implicitHeight
            text: Tr.t("Set"); variant: "primary"; e2e: "datetime-set"
            enabled: !dt.busy
            onClicked: dt.setByHand()
        }
        Item { Layout.fillWidth: true }
    }
    Status { at: "hand" }
    // ---- Hardware clock ------------------------------------------------
    Section { title: Tr.t("Hardware clock"); visible: dt.ok }
    Txt {
        visible: dt.ok
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
        text: dt.ok && dt.st.local_rtc ? Tr.t("The computer's hardware clock keeps local time.") : Tr.t("The computer's hardware clock keeps UTC.")
    }
    Txt {
        visible: dt.ok
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"; color: Theme.textMuted
        text: Tr.t("Local time is normal on computers that also start Windows.")
    }

    // The status line, shown under the section its change is about.
    component Status: Txt {
        property string at
        visible: dt.status !== "" && dt.statusAt === at
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
        color: dt.statusError ? Theme.warning : Theme.textMuted
        text: visible ? dt.status : ""
        Accessible.role: Accessible.StaticText
        Accessible.name: text
    }

    component Section: Txt {
        property string title
        text: title
        role: "large"
        font.weight: Font.DemiBold
        topPadding: Theme.s2
    }
}
