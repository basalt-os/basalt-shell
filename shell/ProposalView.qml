import QtQuick

// Shows what a proposal would do: the steps and, for theme changes, the
// token diff (color swatches or values, before and after).
Column {
    id: pv
    property var proposal: null
    property int maxDiffRows: 14
    // A plan's steps run in this order: they show their number.
    property bool numbered: false
    spacing: Theme.s2

    readonly property var diff: proposal && proposal.diff ? proposal.diff : []

    function isColor(v) { return typeof v === "string" && /^#[0-9a-fA-F]{6}([0-9a-fA-F]{2})?$/.test(v); }
    function fmt(v) {
        if (v === undefined || v === null) return "-";
        if (typeof v === "number") return (Math.round(v * 100) / 100).toString();
        return "" + v;
    }
    // QML colors want #AARRGGBB; tokens use #RRGGBBAA.
    function qcolor(v) { return v.length === 9 ? "#" + v.substr(7, 2) + v.substr(1, 6) : v; }

    // Each step: the shell's words (at most two lines in a plan, the
    // second one indented under the text, so nothing can wrap into what
    // looks like another step), a mark on a step that closes
    // something, and an agent's own words apart, quoted, on a line of their
    // own (step_info: the daemon refuses line breaks and invisible or
    // direction changing characters in them).
    // How many steps are drawn (the sheet measures the list once they all
    // are), and where each one is (its "more steps below" line).
    readonly property int stepCount: stepsRep.count
    function rows() {
        const out = [];
        for (let i = 0; i < stepsRep.count; i++) {
            const it = stepsRep.itemAt(i);
            if (it) out.push({ y: it.y, h: it.height });
        }
        return out;
    }

    // The rows are built again for each new request (generation: its
    // epoch), even when its steps read like the last one's, so the sheet
    // always measures this request's own layout.
    property int generation: 0
    Repeater {
        id: stepsRep
        model: pv.proposal && pv.proposal.steps ? pv.proposal.steps.map(t => ({ text: t, gen: pv.generation })) : []
        delegate: Column {
            id: stepRow
            required property var modelData
            required property int index
            readonly property var info: pv.proposal && pv.proposal.step_info && pv.proposal.step_info[index] ? pv.proposal.step_info[index] : ({})
            readonly property bool destructive: info.destructive === true
            width: pv.width
            spacing: Theme.s1
            Accessible.role: Accessible.StaticText
            Accessible.name: (pv.numbered ? (index + 1) + ". " : "") + modelData.text + (destructive ? ", " + Tr.t("closes a window") : "")
                             + (info.quote ? ". " + Tr.t("In the assistant's words:") + " " + info.quote : "")
            Row {
                spacing: Theme.s2
                Icon { id: stepIcon; name: "arrow"; size: Theme.fontSize * 1.3; color: stepRow.destructive ? Theme.warning : Theme.accent; anchors.verticalCenter: parent.verticalCenter }
                Txt {
                    id: stepNum
                    visible: pv.numbered
                    width: visible ? Theme.fontSize * 2.2 : 0
                    horizontalAlignment: Text.AlignRight
                    text: (stepRow.index + 1) + "."
                    color: Theme.textMuted
                }
                Txt {
                    text: stepRow.modelData.text
                    width: pv.width - stepIcon.width - stepNum.width - (tag.visible ? tag.width + Theme.s2 : 0) - Theme.s2 * 2
                    // A plan's step: at most two lines, the second one in the
                    // text's column (never under the numbers), so it cannot
                    // pass for a step of its own.
                    wrapMode: Text.Wrap
                    elide: pv.numbered ? Text.ElideRight : Text.ElideNone
                    maximumLineCount: pv.numbered ? 2 : 100
                }
                Txt { id: tag; visible: stepRow.destructive; text: Tr.t("closes a window"); color: Theme.warning; role: "small"; font.weight: Font.DemiBold }
            }
            Repeater {
                model: [stepRow.info.quote || "", stepRow.info.detail || ""].filter(t => t !== "")
                delegate: Rectangle {
                    required property var modelData
                    required property int index
                    x: stepIcon.width + stepNum.width + Theme.s2 * 2
                    width: pv.width - x
                    height: quoteTxt.implicitHeight + Theme.s1 * 2
                    radius: Theme.radiusSm
                    color: Theme.bg
                    border.width: 1
                    border.color: Theme.border
                    Rectangle { width: 3; color: Theme.textMuted; anchors { left: parent.left; top: parent.top; bottom: parent.bottom } }
                    Txt {
                        id: quoteTxt
                        anchors { left: parent.left; right: parent.right; verticalCenter: parent.verticalCenter; leftMargin: Theme.s3; rightMargin: Theme.s2 }
                        role: "small"
                        font.italic: true
                        maximumLineCount: 1
                        wrapMode: Text.NoWrap
                        text: (index === 0 ? Tr.t("In the assistant's words:") + " " : "") + "\u201c" + modelData + "\u201d"
                    }
                }
            }
        }
    }

    Rectangle {
        visible: pv.diff.length > 0
        width: parent.width
        height: diffCol.implicitHeight + Theme.s3 * 2
        radius: Theme.radiusMd
        color: Theme.bg
        border.width: 1
        border.color: Theme.border
        Column {
            id: diffCol
            anchors.fill: parent
            anchors.margins: Theme.s3
            spacing: Theme.s1
            Txt { text: Tr.t("Token changes (%1)").arg(pv.diff.length); role: "small"; color: Theme.textMuted }
            Repeater {
                model: pv.diff.slice(0, pv.maxDiffRows)
                delegate: Row {
                    required property var modelData
                    spacing: Theme.s2
                    height: Theme.fontSize * 2
                    Txt { text: modelData.key; role: "mono"; width: diffCol.width * 0.38; anchors.verticalCenter: parent.verticalCenter }
                    Rectangle {
                        visible: pv.isColor(modelData.from)
                        width: Theme.fontSize * 1.4; height: width; radius: Theme.radiusSm / 2
                        color: visible ? pv.qcolor(modelData.from) : "transparent"
                        border.width: 1; border.color: Theme.border
                        anchors.verticalCenter: parent.verticalCenter
                    }
                    Txt { text: pv.fmt(modelData.from); role: "mono"; color: Theme.textMuted; width: diffCol.width * 0.2; anchors.verticalCenter: parent.verticalCenter }
                    Icon { name: "arrow"; size: Theme.fontSize; color: Theme.textMuted; anchors.verticalCenter: parent.verticalCenter }
                    Rectangle {
                        visible: pv.isColor(modelData.to)
                        width: Theme.fontSize * 1.4; height: width; radius: Theme.radiusSm / 2
                        color: visible ? pv.qcolor(modelData.to) : "transparent"
                        border.width: 1; border.color: Theme.border
                        anchors.verticalCenter: parent.verticalCenter
                    }
                    Txt { text: pv.fmt(modelData.to); role: "mono"; font.weight: Font.DemiBold; anchors.verticalCenter: parent.verticalCenter }
                }
            }
            Txt {
                visible: pv.diff.length > pv.maxDiffRows
                text: Tr.t("and %1 more").arg(pv.diff.length - pv.maxDiffRows)
                role: "small"; color: Theme.textMuted
            }
        }
    }
}
