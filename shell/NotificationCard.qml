import QtQuick
import QtQuick.Layouts
import Quickshell
import Quickshell.Widgets
import "notifs.js" as N

// One notification: the app's icon and name, summary, body, buttons,
// dismiss. The gestures, the same in the popups and the notification
// center:
// - a click on the notification (or Return, Enter or Space on it) opens
//   it: its default action and the app's window brought forward
//   (Notifs.activate). It looks clickable (hover, hand cursor) only when
//   it does something (notifs.js canActivate);
// - the chevron shows a long body in full, and folds it again; it never
//   opens the notification;
// - the buttons are the app's actions with a label (never the default
//   action);
// - the close button, or Delete on the notification, dismisses it (in a
//   popup: the popup only; the notification center keeps it).
Pressable {
    id: c
    property var entry
    property bool popup: false
    property bool expanded: false
    readonly property bool clickable: N.canActivate(c.entry, Bus.dock.items)
    readonly property string bigIcon: entry ? (entry.image || entry.appIcon || "") : ""
    // The app's own icon next to its name, when the big one is the
    // notification's picture (a sender's avatar).
    readonly property string smallIcon: entry && entry.image && entry.appIcon ? entry.appIcon : ""

    implicitHeight: col.implicitHeight + Theme.s3 * 2
    radius: Theme.radiusMd
    e2e: "notification"
    navKey: entry ? "notification-" + entry.key : ""
    color: {
        const base = popup ? Theme.surfaceAlt : Theme.alpha(Theme.text, 0.04);
        if (!clickable) return base;
        return pressed ? Qt.tint(base, Theme.pressed) : (hovered ? Qt.tint(base, Theme.hover) : base);
    }
    border.width: 1
    border.color: entry && entry.urgency === "critical" ? Theme.danger : Theme.border
    cursorShape: clickable ? Qt.PointingHandCursor : Qt.ArrowCursor
    accessibleRole: Accessible.Notification
    accessibleName: entry ? (entry.appName ? entry.appName + ": " : "") + entry.summary : ""
    accessibleDescription: entry ? (entry.body + (clickable ? (entry.body ? "\n" : "") + Tr.t("Press Enter to open it.") : "")) : ""

    onClicked: if (c.clickable) Notifs.activate(c.entry.key)
    function dismiss() {
        if (!c.entry) return;
        if (c.popup) Notifs.dismissPopup(c.entry.key);
        else Notifs.remove(c.entry.key);
    }
    Keys.onDeletePressed: e => { c.dismiss(); e.accepted = true; }

    // For the lab (ipc popupRects): the centers of the card's buttons in
    // its own coordinates, "action:X,Y close:X,Y expand:X,Y".
    function points(): string {
        const out = [];
        const walk = it => {
            for (let i = 0; i < it.children.length; i++) {
                const k = it.children[i];
                if (!k.visible) continue;
                const e2e = String(k.e2e || "");
                if (e2e === "notification-action" || e2e === "notification-dismiss" || e2e === "notification-expand") {
                    const p = k.mapToItem(c, k.width / 2, k.height / 2);
                    out.push(e2e.slice(13) + ":" + Math.round(p.x) + "," + Math.round(p.y));
                }
                walk(k);
            }
        };
        walk(c);
        return out.join(" ");
    }

    RowLayout {
        id: col
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.top: parent.top
        anchors.margins: Theme.s3
        spacing: Theme.s3

        Item {
            Layout.alignment: Qt.AlignTop
            implicitWidth: Theme.fontLarge * 2.4
            implicitHeight: implicitWidth
            Rectangle {
                anchors.fill: parent
                radius: Theme.radiusSm
                color: Theme.accentSoft
                visible: !appImg.visible
                Icon { anchors.centerIn: parent; name: c.entry && c.entry.agent ? "spark" : "bell"; color: Theme.accent; size: parent.width * 0.55 }
            }
            IconImage {
                id: appImg
                anchors.fill: parent
                visible: status === Image.Ready
                source: c.bigIcon === "" ? "" : (c.bigIcon.indexOf("/") >= 0 || c.bigIcon.indexOf(":") >= 0 ? c.bigIcon : Quickshell.iconPath(c.bigIcon, true))
            }
        }
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 2
            RowLayout {
                Layout.fillWidth: true
                spacing: Theme.s1
                IconImage {
                    id: smallImg
                    visible: c.smallIcon !== "" && status === Image.Ready
                    implicitSize: Theme.fontSmall * 1.6
                    source: c.smallIcon === "" ? "" : (c.smallIcon.indexOf("/") >= 0 || c.smallIcon.indexOf(":") >= 0 ? c.smallIcon : Quickshell.iconPath(c.smallIcon, true))
                }
                Txt { text: c.entry ? c.entry.appName : ""; role: "small"; color: Theme.textMuted; Layout.fillWidth: true }
                Txt { text: c.entry ? Qt.formatDateTime(c.entry.time, "HH:mm") : ""; role: "small"; color: Theme.textMuted }
                Btn {
                    visible: bodyTxt.truncated || c.expanded
                    icon: c.expanded ? "up" : "chevron"; iconSize: Theme.fontSize * 1.1
                    e2e: "notification-expand"
                    accessibleName: c.expanded ? Tr.t("Show less") : Tr.t("Show the whole notification")
                    onClicked: c.expanded = !c.expanded
                }
                Btn { icon: "close"; iconSize: Theme.fontSize * 1.1; e2e: "notification-dismiss"; accessibleName: Tr.t("Dismiss notification"); onClicked: c.dismiss() }
            }
            Txt { Layout.fillWidth: true; text: c.entry ? c.entry.summary : ""; font.weight: Font.DemiBold; wrapMode: Text.Wrap; elide: Text.ElideRight; maximumLineCount: c.expanded ? 6 : 2 }
            Txt {
                id: bodyTxt
                Layout.fillWidth: true
                visible: text !== ""
                text: c.entry ? c.entry.body : ""
                color: Theme.textMuted
                wrapMode: Text.Wrap
                elide: Text.ElideRight
                maximumLineCount: c.expanded ? 40 : (c.popup ? 3 : 6)
                textFormat: Text.PlainText
            }
            Row {
                visible: !!(c.entry && c.entry.actions && c.entry.actions.length > 0)
                spacing: Theme.s2
                topPadding: Theme.s1
                Repeater {
                    model: c.entry ? c.entry.actions : []
                    delegate: Btn {
                        required property var modelData
                        visible: String(modelData.text || "") !== ""
                        text: modelData.text
                        variant: "outline"
                        e2e: "notification-action"
                        onClicked: Notifs.invoke(c.entry.key, modelData)
                    }
                }
            }
        }
    }
}
