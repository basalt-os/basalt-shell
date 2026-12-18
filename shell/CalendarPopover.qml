import QtQuick
import QtQuick.Layouts
import Quickshell
import Quickshell.Wayland
import "calendar.js" as Cal

// The panel clock's calendar: today's date, the time zone, a month in the
// session's locale (its first day of the week, its day and month names)
// with today marked, the previous and next months, back to today, and
// "Date and time settings" (Settings, Date and time). It only shows the
// calendar: no events, no accounts.
// Built only while open (shell.qml loads it lazily); it hangs under the
// clock in the middle of the panel. A click outside or Escape closes it,
// and the focus goes back to the clock when it was opened from the
// keyboard.
// Keyboard: the month is one Tab stop holding the chosen day: the arrows
// move a day or a week, Home and End to the week's ends, Page Up and Page
// Down a month (with Shift a year); Page Up and Page Down work anywhere
// in the card. Tab goes on to the buttons.
PanelWindow {
    id: win
    screen: Ui.screenNamed(Ui.anchorScreen)
    Component.onCompleted: {
        Ui.registerSurface("calendar", win, card);
        win.loadZone();
        card.opacity = 1;
        Qt.callLater(() => { Nav.initial(col, Ui.focusKey || "calendar-grid"); Ui.focusKey = ""; });
    }
    anchors { top: true; bottom: true; left: true; right: true }
    color: "transparent"
    exclusionMode: ExclusionMode.Normal
    WlrLayershell.layer: WlrLayer.Overlay
    WlrLayershell.namespace: "basalt-calendar"
    WlrLayershell.keyboardFocus: !Ui.modal ? WlrKeyboardFocus.Exclusive : WlrKeyboardFocus.None

    // The session's locale: names, first day of the week, direction.
    readonly property var loc: Qt.locale()
    readonly property int firstDay: loc.firstDayOfWeek
    readonly property bool rtl: Qt.application.layoutDirection === Qt.RightToLeft
    SystemClock { id: clock; precision: SystemClock.Minutes; onDateChanged: win.now = date }
    // Today: the clock's day, or right away after a change of the date or
    // the time zone (the daemon's "datetime" event).
    property date now: new Date()
    Connections {
        target: Bus
        function onEvent(name, data) { if (name === "datetime") { win.now = new Date(); win.loadZone(); } }
    }
    readonly property int today: Cal.today(win.now)
    // The chosen day and the month shown (the chosen day's month, unless
    // the arrows of the header moved it).
    property int sel: today
    property int shownY: Cal.fromNum(today).y
    property int shownM: Cal.fromNum(today).m
    readonly property var cells: Cal.monthGrid(shownY, shownM, firstDay)
    readonly property bool atToday: sel === today && shownY === Cal.fromNum(today).y && shownM === Cal.fromNum(today).m

    function choose(n) {
        win.sel = n;
        const p = Cal.fromNum(n);
        win.shownY = p.y;
        win.shownM = p.m;
    }
    function month(k) { win.choose(Cal.addMonths(win.sel, k)); }
    function longDate(n) { return Cal.toLocal(n).toLocaleDateString(win.loc, Locale.LongFormat); }
    function dayName(n) { return n === win.today ? Tr.t("%1, today").arg(win.longDate(n)) : win.longDate(n); }

    // The time zone under today's date (the daemon's datetime.state).
    property string zoneLine: ""
    function loadZone() {
        Bus.call("datetime.state", {}, (ok, res) => {
            if (ok && res && res.available && res.timezone)
                win.zoneLine = Tr.t("Time zone: %1 (%2)").arg(res.timezone.replace(/_/g, " ")).arg(Cal.offsetText(res.offset));
        });
    }

    MouseArea { anchors.fill: parent; onClicked: Ui.calendar = false }

    Surface {
        id: card
        width: Math.min(col.implicitWidth + Theme.s4 * 2, parent.width - Theme.popoverGap * 2)
        height: Math.min(col.implicitHeight + Theme.s4 * 2, parent.height - Theme.popoverGap * 2)
        // Under the clock, in the middle of the panel's display.
        x: Math.round((parent.width - width) / 2)
        y: Theme.panelPosition === "bottom" ? parent.height - height - Theme.popoverGap : Theme.popoverGap
        opacity: 0
        Behavior on opacity { NumberAnimation { duration: Theme.normal; easing.type: Theme.easing } }
        MouseArea { anchors.fill: parent }
        Keys.onEscapePressed: Ui.dismiss()
        // Page Up and Page Down change the month from anywhere in the card.
        Keys.onPressed: e => {
            // Anything else goes on (Tab moves the focus).
            const page = e.key === Qt.Key_PageUp || e.key === Qt.Key_PageDown;
            if (!page || (e.modifiers & (Qt.ControlModifier | Qt.AltModifier | Qt.MetaModifier))) { e.accepted = false; return; }
            const shift = (e.modifiers & Qt.ShiftModifier) !== 0;
            win.month((e.key === Qt.Key_PageUp ? -1 : 1) * (shift ? 12 : 1));
            Ui.focusVisible = true;
            e.accepted = true;
        }

        ColumnLayout {
            id: col
            x: Theme.s4
            y: Theme.s4
            spacing: Theme.s3
            Accessible.role: Accessible.Pane
            Accessible.name: Tr.t("Calendar")

            // Today, and the time zone.
            ColumnLayout {
                spacing: 0
                Layout.fillWidth: true
                Txt {
                    text: win.longDate(win.today)
                    role: "large"; font.weight: Font.DemiBold
                    Layout.preferredWidth: grid.implicitWidth; wrapMode: Text.Wrap; elide: Text.ElideNone
                }
                Txt {
                    visible: win.zoneLine !== ""
                    text: win.zoneLine
                    role: "small"; color: Theme.textMuted
                    Layout.preferredWidth: grid.implicitWidth; wrapMode: Text.Wrap; elide: Text.ElideNone
                }
            }

            // The month and its arrows.
            RowLayout {
                Layout.fillWidth: true
                spacing: Theme.s1
                Txt {
                    Layout.fillWidth: true
                    text: new Date(win.shownY, win.shownM, 15).toLocaleDateString(win.loc, Tr.t("MMMM yyyy"))
                    font.weight: Font.DemiBold
                    Accessible.role: Accessible.Heading
                    Accessible.name: text
                }
                Btn {
                    icon: win.rtl ? "right" : "left"; variant: "ghost"
                    e2e: "calendar-prev"
                    accessibleName: Tr.t("Previous month")
                    implicitWidth: implicitHeight
                    onClicked: win.month(-1)
                }
                Btn {
                    icon: win.rtl ? "left" : "right"; variant: "ghost"
                    e2e: "calendar-next"
                    accessibleName: Tr.t("Next month")
                    implicitWidth: implicitHeight
                    onClicked: win.month(1)
                }
            }

            // The week's days, in the locale's order.
            Row {
                spacing: 0
                Repeater {
                    model: Cal.weekdays(win.firstDay)
                    delegate: Txt {
                        required property var modelData
                        width: grid.cell; height: Theme.fontSize * 2
                        horizontalAlignment: Text.AlignHCenter
                        text: win.loc.standaloneDayName(modelData, Locale.ShortFormat)
                        role: "small"; color: Theme.textMuted
                        Accessible.ignored: true
                    }
                }
            }

            // The month: one Tab stop; the chosen day carries the focus ring.
            Item {
                id: grid
                readonly property real cell: Math.max(36, Theme.fontSize * 3.2)
                readonly property string e2e: "calendar-grid"
                readonly property string navKey: "calendar-grid"
                readonly property bool navigable: visible && enabled
                objectName: "e2e:calendar-grid"
                implicitWidth: cell * 7
                implicitHeight: cell * 6
                activeFocusOnTab: true
                Accessible.role: Accessible.Table
                Accessible.name: win.dayName(win.sel)
                Accessible.description: Tr.t("Arrows move by day and week, Page Up and Page Down by month.")
                Accessible.focusable: true
                Accessible.focused: activeFocus
                onActiveFocusChanged: {
                    Ui.noteFocused("calendar-grid", activeFocus, grid);
                    if (activeFocus) Nav.reveal(grid);
                }
                Keys.onPressed: e => {
                    const names = { [Qt.Key_Left]: "Left", [Qt.Key_Right]: "Right", [Qt.Key_Up]: "Up", [Qt.Key_Down]: "Down",
                                    [Qt.Key_Home]: "Home", [Qt.Key_End]: "End" };
                    const k = names[e.key];
                    // Other keys go on to the card (Page Up and Page Down,
                    // Escape, Tab).
                    if (!k || (e.modifiers & (Qt.ControlModifier | Qt.AltModifier | Qt.MetaModifier))) { e.accepted = false; return; }
                    const n = Cal.keyMove(win.sel, k, win.firstDay, win.rtl, false);
                    win.choose(n);
                    Ui.focusVisible = true;
                    e.accepted = true;
                }

                Grid {
                    columns: 7
                    Repeater {
                        model: win.cells
                        delegate: Item {
                            id: cellItem
                            required property var modelData
                            readonly property bool isToday: modelData.n === win.today
                            readonly property bool isSel: modelData.n === win.sel
                            objectName: "e2e:calendar-day:" + Cal.isoDate(modelData.n)
                            width: grid.cell; height: grid.cell
                            Accessible.ignored: true
                            Rectangle {
                                id: dot
                                anchors.centerIn: parent
                                width: grid.cell - Theme.s1; height: width
                                radius: width / 2
                                color: cellItem.isToday ? Theme.accent : (dayMa.containsMouse ? Theme.hover : "transparent")
                                border.width: cellItem.isSel && !cellItem.isToday ? 1.5 : 0
                                border.color: Theme.accentFg
                            }
                            Txt {
                                anchors.centerIn: parent
                                text: String(cellItem.modelData.d)
                                color: cellItem.isToday ? Theme.accentText : (cellItem.modelData.inMonth ? Theme.text : Theme.textMuted)
                                opacity: cellItem.modelData.inMonth || cellItem.isToday ? 1 : 0.7
                                font.weight: cellItem.isToday ? Font.DemiBold : Font.Normal
                            }
                            FocusRing { target: dot; shown: grid.activeFocus && cellItem.isSel && Ui.focusVisible }
                            MouseArea {
                                id: dayMa
                                anchors.fill: parent
                                hoverEnabled: true
                                cursorShape: Qt.PointingHandCursor
                                onPressed: { Ui.focusVisible = false; grid.forceActiveFocus(Qt.MouseFocusReason); }
                                onClicked: win.choose(cellItem.modelData.n)
                            }
                        }
                    }
                }
            }

            // Back to today, and the settings.
            NavFlow {
                Layout.preferredWidth: grid.implicitWidth
                spacing: Theme.s2
                Accessible.name: Tr.t("Calendar")
                Btn {
                    text: Tr.t("Today"); variant: "outline"
                    e2e: "calendar-today"
                    enabled: !win.atToday
                    onClicked: { win.choose(win.today); grid.forceActiveFocus(Qt.TabFocusReason); }
                }
                Btn {
                    text: Tr.t("Date and time settings"); icon: "clock"; variant: "ghost"
                    e2e: "calendar-settings"
                    onClicked: {
                        Ui.calendar = false;
                        Ui.open("settings", "datetime");
                    }
                }
            }
        }
    }
}
