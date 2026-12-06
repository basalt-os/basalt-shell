import QtQuick
import QtQuick.Layouts
import Quickshell
import "snapshots.js" as S

// Settings, Snapshots: the system's snapshots, one entry per change (a
// package transaction's before and after snapshots are one entry), what
// made each, which one the system runs from and which one the next start
// uses, the space they hold, and what differs between one of them and
// the system now. From here the person can roll the system back, delete
// snapshots, clean up old ones and take one by hand.
//
// The page decides nothing: the system assistant's report (basalt
// snapshots page) gives the entries, the keep rules and the cleanup
// list, and every change is the assistant's proposal, stored through the
// daemon and confirmed on the shell's own sheet (Settings never
// confirms), then applied by the assistant's executor or the approval
// gate. Sizes come from btrfs quota groups, measured by the assistant's
// unit in the background: the list shows at once, the sizes follow.
// Settings loads this page only while it is shown.
ColumnLayout {
    id: sp
    spacing: Theme.s4

    property var info: null
    property bool loading: false
    property bool refreshing: false
    property string sizeError: ""
    property string status: ""
    property bool statusError: false
    property string busy: ""            // the change being applied: rollback, delete, cleanup, create
    // What the page shows below the summary: "" (the list), create,
    // cleanup, delete, rollback (with target).
    property string mode: ""
    property var target: null           // the entry a rollback returns to
    property var selected: ({})         // entry number -> true
    property int selectedCount: 0
    property int expanded: 0            // the entry whose details are open
    property var changes: ({})          // "packages-N" or "files-N" -> the report, or { loading: true }
    property int changesRev: 0

    readonly property string view: S.view(info)
    readonly property var entries: S.entries(info)
    readonly property bool measured: S.sizesMeasured(info)

    Binding {
        target: Ui; property: "snapshotsView"; when: sp.visible
        value: S.labView(sp.info, sp.refreshing, sp.mode) + " busy-change=" + (sp.busy || "-")
    }

    property bool measuring: false
    // Measure space: one bounded measurement of the kept snapshots by the
    // assistant's unit (quotas stay off); the page comes back as an event.
    function measure() {
        measuring = true;
        Bus.call("snapshots.state", { measure: true }, (ok, res) => {
            if (!ok) { measuring = false; status = sp.firstLine(String(res)); statusError = true; }
        });
    }

    function load(refresh) {
        loading = true;
        Bus.call("snapshots.state", { refresh: !!refresh }, (ok, res) => {
            loading = false;
            if (!ok) { status = sp.firstLine(String(res)); statusError = true; return; }
            if (res.coming_soon) { info = { coming_soon: true }; return; }
            info = res.page;
            refreshing = !!res.refreshing;
        });
    }
    Component.onCompleted: load(false)
    // The assistant's unit measured the snapshots again.
    Connections {
        target: Bus
        function onEvent(name, data) {
            if (name !== "snapshots" || !data) return;
            sp.refreshing = !!data.refreshing;
            if (data.measured !== undefined) sp.measuring = false;
            if (data.page) { sp.info = data.page; sp.sizeError = ""; }
            if (data.error) sp.sizeError = sp.firstLine(String(data.error));
        }
    }

    function firstLine(s) { const i = s.indexOf("\n"); return i > 0 ? s.substring(0, i) : s; }
    function size(n) {
        if (typeof n !== "number" || n < 0) return "";
        if (n >= 1e9) return Tr.t("%1 GB").arg((n / 1e9).toLocaleString(Qt.locale(), "f", 1));
        if (n >= 1e6) return Tr.t("%1 MB").arg((n / 1e6).toLocaleString(Qt.locale(), "f", 1));
        return Tr.t("%1 kB").arg(Math.max(n > 0 ? 1 : 0, Math.round(n / 1e3)));
    }
    function when(iso) {
        if (!iso) return "";
        return Qt.formatDateTime(new Date(iso), Qt.locale().dateTimeFormat(Locale.ShortFormat));
    }
    function kindText(e) {
        switch (e.kind) {
        case "packages": return Tr.t("Software change");
        case "assistant": return Tr.t("Change applied by the system assistant");
        case "manual": return Tr.t("Taken by hand");
        case "timeline": return Tr.t("Scheduled snapshot");
        case "rollback": return Tr.t("Kept by a rollback");
        case "initial": return Tr.t("First snapshot of the system");
        }
        return Tr.t("Snapshot");
    }
    // The line under the title: what changed, or the person's words.
    function detailText(e) {
        const s = S.summaryParts(e);
        if (s) {
            const parts = [];
            if (s.installed > 0) parts.push(Tr.n("%1 installed", "%1 installed", s.installed));
            if (s.updated > 0) parts.push(Tr.n("%1 updated", "%1 updated", s.updated));
            if (s.removed > 0) parts.push(Tr.n("%1 removed", "%1 removed", s.removed));
            if (parts.length === 0) return Tr.t("No package changed");
            return parts.join(", ") + (s.names.length > 0 ? ": " + s.names.join(", ") : "");
        }
        if (e.unfinished) return Tr.t("A package change that did not finish, or is still running");
        if ((e.kind === "packages" || e.kind === "assistant") && e.post) return Tr.t("Counting the packages that changed.");
        return e.description || "";
    }
    function keepText(k) {
        switch (k) {
        case "running": return Tr.t("The system runs from it");
        case "default": return Tr.t("Used at the next start");
        case "booted": return Tr.t("Started from the boot menu");
        case "newest": return Tr.t("One of the newest");
        case "important": return Tr.t("Marked important");
        case "initial": return Tr.t("The first snapshot");
        case "undo": return Tr.t("Undoes the last update");
        case "driver": return Tr.t("Rolls back the NVIDIA driver");
        case "manual": return Tr.t("Taken by hand");
        case "running-transaction": return Tr.t("A package change is running");
        case "unfinished": return Tr.t("A change that never finished");
        }
        return "";
    }
    function reasonText() {
        switch (S.reason(info)) {
        case "no_btrfs": return Tr.t("This system's files are not on btrfs, so it cannot keep snapshots. Basalt OS installs on btrfs by default.");
        case "no_snapper": return Tr.t("Snapshots are not set up on this system (snapper has no configuration for the system). An administrator can set them up with basalt-snapshots-setup.");
        }
        return Tr.t("The list of snapshots could not be read: %1").arg(info && info.detail ? info.detail : Tr.t("only administrators can see it."));
    }

    function toggle(e) {
        const m = Object.assign({}, selected);
        if (m[e.number]) delete m[e.number]; else m[e.number] = true;
        selected = m;
        selectedCount = Object.keys(m).length;
    }
    function clearSelection() { selected = ({}); selectedCount = 0; }
    function openDetails(e) {
        expanded = expanded === e.number ? 0 : e.number;
        if (expanded !== 0) loadChanges(e.number, false);
    }
    function changeOf(n, files) { changesRev; return changes[(files ? "files-" : "packages-") + n]; }
    function loadChanges(n, files) {
        const key = (files ? "files-" : "packages-") + n;
        if (changes[key] && !changes[key].error) return;
        const m = Object.assign({}, changes); m[key] = { loading: true }; changes = m; changesRev++;
        Bus.call("snapshots.changes", { snapshot: n, files: files }, (ok, res) => {
            const mm = Object.assign({}, sp.changes);
            mm[key] = ok ? res : { error: sp.firstLine(String(res)) };
            sp.changes = mm; sp.changesRev++;
        });
    }

    // Started read-only from the boot menu's snapshot: keep it. Not a
    // proposal (the store is read-only then): the shell's sheet confirms,
    // polkit asks for an administrator's password.
    function keepBooted() {
        status = Tr.t("Confirm the change on the sheet the shell shows."); statusError = false; busy = "keep";
        Bus.call("settings.confirm", { kind: "snapshot-keep", id: String(info.booted_number) }, (ok, res) => {
            busy = "";
            const good = ok && res && res.ok;
            statusError = !good;
            status = good ? String(res.output || "") : (ok && res && res.declined ? Tr.t("Declined: nothing was changed.") : sp.firstLine(ok && res ? String(res.output || "") : String(res)));
            load(false);
        });
    }

    // A change: store the assistant's proposal, then the shell's sheet
    // asks the person; the shell UI applies it and the result comes back.
    function change(req, kind) {
        status = ""; statusError = false; busy = kind;
        Bus.call("snapshots.propose", req, (ok, p) => {
            if (!ok) { busy = ""; status = sp.firstLine(String(p)); statusError = true; return; }
            status = Tr.t("Confirm the change on the sheet the shell shows.");
            Bus.assistantApply(p.id, p.code, (aok, res) => {
                const good = aok && res && res.ok;
                busy = "";
                statusError = !good;
                if (good) {
                    mode = ""; target = null; clearSelection();
                    status = kind === "rollback" ? Tr.t("The rollback is ready: it takes effect when the computer restarts.")
                           : (kind === "create" ? Tr.t("The snapshot was taken.") : Tr.t("The snapshots were deleted."));
                } else if (aok && res && res.declined) {
                    status = Tr.t("Declined: nothing was changed.");
                } else {
                    const out = aok && res ? String(res.output || "") : String(res);
                    status = out !== "" ? sp.firstLine(out) : Tr.t("Nothing was changed, or not everything worked.");
                }
                load(true);
            });
        });
    }

    Txt { text: Tr.t("Snapshots"); role: "display" }
    Para {
        color: Theme.textMuted
        text: Tr.t("Basalt OS takes a snapshot of the system before and after every software change. You can bring the system back to one of them, or delete old ones to free space. Your files in /home are never part of a snapshot and are never changed here.")
    }
    Txt { visible: sp.view === "loading"; text: Tr.t("Reading the snapshots."); color: Theme.textMuted }

    Card {
        visible: sp.view === "coming-soon"
        property string e2e: "snapshots-coming-soon"
        Para { text: Tr.t("The system assistant on this computer does not offer this page yet. Update the system to get it.") }
    }
    Card {
        visible: sp.view === "unavailable"
        property string e2e: "snapshots-unavailable"
        Para { text: sp.reasonText() }
    }

    // A rollback waits for the restart.
    Card {
        visible: sp.view === "list" && sp.info.rollback_pending === true
        accent: Theme.accent
        property string e2e: "snapshots-pending"
        Row {
            spacing: Theme.s2
            Icon { name: "restart"; color: Theme.accent; size: Theme.fontSize * 1.4 }
            Txt { text: Tr.t("A rollback waits for the restart"); font.weight: Font.DemiBold }
        }
        Para { text: Tr.t("The computer starts in the state of the snapshot you chose. Until then nothing changes. Your files in /home stay as they are.") }
        Para {
            color: Theme.warning
            property string e2e: "snapshots-pending-no-updates"
            text: Tr.t("Do not install updates before restarting: they would be lost at the restart, and a new kernel could stop the rolled-back system from starting. Updates wait until then.")
        }
        Para {
            color: Theme.textMuted
            text: Tr.t("If the computer does not start: choose \"Basalt OS snapshots\" in the boot menu, then the newest snapshot, and roll back to it from this page.")
        }
        Btn {
            text: Tr.t("Restart now"); icon: "restart"; variant: "primary"; focusable: true; e2e: "snapshots-restart"
            onClicked: Ui.restartConfirm()
        }
    }
    // Started read-only from the boot menu.
    Card {
        visible: sp.view === "list" && (sp.info.booted_number || 0) > 0
        accent: Theme.warning
        property string e2e: "snapshots-booted"
        Para { text: Tr.t("This start uses snapshot %1 from the boot menu. It is read only: nothing you change now is kept.").arg(sp.info ? sp.info.booted_number : 0) }
        Para { color: Theme.textMuted; text: Tr.t("Keep this state to make it the system again, or restart without keeping it to go back to the system as it was.") }
        Para { color: Theme.textMuted; role: "small"; text: Tr.t("From a terminal it is: sudo basalt-rollback, then restart.") }
        Btn {
            text: Tr.t("Keep this state"); icon: "undo"; variant: "primary"; focusable: true; e2e: "snapshots-keep-booted"
            enabled: sp.busy === ""
            onClicked: sp.keepBooted()
        }
    }
    Card {
        visible: sp.view === "list" && sp.info.busy === true
        accent: Theme.warning
        property string e2e: "snapshots-busy"
        Para { text: Tr.t("A software change is running. Rolling back and deleting wait until it ends.") }
        Para { visible: !!sp.info && !!sp.info.busy_reason; color: Theme.textMuted; role: "small"; text: sp.info && sp.info.busy_reason ? sp.info.busy_reason : "" }
    }

    Card {
        visible: sp.view === "list" && !!sp.info.unsupported
        accent: Theme.warning
        property string e2e: "snapshots-unsupported"
        Para { text: Tr.t("Rolling back cannot work on this system's layout, so it is not offered. The list and deleting still work.") }
        Para { color: Theme.textMuted; role: "small"; text: sp.info && sp.info.unsupported ? sp.info.unsupported : "" }
    }

    // What the system did on its own (basalt-rollback, its units).
    Card {
        visible: sp.view === "list" && !!sp.info.notices && sp.info.notices.length > 0
        property string e2e: "snapshots-notices"
        Txt { text: Tr.t("Notices from the system"); font.weight: Font.DemiBold }
        Repeater {
            model: sp.info && sp.info.notices ? sp.info.notices : []
            delegate: Para { required property var modelData; role: "small"; text: sp.when(modelData.time) + "  " + modelData.text }
        }
    }

    // Space and the page's actions.
    Card {
        visible: sp.view === "list"
        property string e2e: "snapshots-summary"
        Txt {
            Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
            font.weight: Font.DemiBold
            text: sp.info ? Tr.n("%1 snapshot", "%1 snapshots", sp.entries.reduce((a, e) => a + (e.numbers || [0]).length, 0))
                            + (sp.measured ? ", " + Tr.t("holding %1").arg(sp.size(sp.info.space.total_bytes)) : "") : ""
        }
        Para {
            visible: !!sp.info && !!sp.info.space && sp.info.space.size_bytes > 0
            property string e2e: "snapshots-free"
            text: sp.info && sp.info.space ? Tr.t("%1 free of %2 on the system disk").arg(sp.size(sp.info.space.free_bytes)).arg(sp.size(sp.info.space.size_bytes)) : ""
        }
        Para {
            visible: sp.info !== null && sp.info.space !== undefined && sp.info.space.state === "quota_off"
            color: Theme.textMuted
            text: Tr.t("Sizes are not measured on this system: btrfs quotas are off. Deleting snapshots still frees space. The first snapshot, the ones taken by hand and the ones Undo and the driver need are never deleted by a cleanup: Measure space tells what they hold.")
        }
        Para {
            visible: !!sp.info && !!sp.info.space && !!sp.info.space.measured
            color: Theme.textMuted; role: "small"
            text: sp.info && sp.info.space && sp.info.space.measured
                  ? (sp.info.space.measured.partial ? Tr.t("Measured %1, in part: it stopped at its time limit.") : Tr.t("Measured %1.")).arg(sp.when(sp.info.space.measured.time)) : ""
        }
        Para {
            visible: sp.info !== null && sp.info.space !== undefined && sp.info.space.state === "inconsistent"
            color: Theme.textMuted
            text: Tr.t("The sizes may be off until btrfs finishes counting them again.")
        }
        Para {
            visible: sp.refreshing || (sp.info !== null && sp.info.space !== undefined && sp.info.space.state === "unknown" && sp.sizeError === "")
            color: Theme.textMuted
            text: sp.refreshing ? Tr.t("Measuring the space each snapshot holds. The list works meanwhile.") : Tr.t("Sizes are not measured yet.")
        }
        Para { visible: sp.sizeError !== ""; color: Theme.warning; text: Tr.t("The sizes could not be measured: %1").arg(sp.sizeError) }
        Flow {
            Layout.fillWidth: true
            spacing: Theme.s2
            Btn {
                text: Tr.t("Take a snapshot now"); icon: "plus"; variant: "outline"; focusable: true; e2e: "snapshots-create"
                enabled: sp.busy === "" && S.changesOffered(sp.info)
                active: sp.mode === "create"
                onClicked: { sp.mode = sp.mode === "create" ? "" : "create"; if (sp.mode === "create") descField.input.forceActiveFocus(); }
            }
            Btn {
                text: Tr.t("Clean up"); icon: "box"; variant: "outline"; focusable: true; e2e: "snapshots-cleanup"
                enabled: sp.busy === "" && !!sp.info && !sp.info.busy && !sp.info.read_only
                active: sp.mode === "cleanup"
                onClicked: sp.mode = sp.mode === "cleanup" ? "" : "cleanup"
            }
            Btn {
                visible: sp.selectedCount > 0
                text: Tr.n("Delete %1 selected", "Delete %1 selected", sp.selectedCount); icon: "close"; variant: "danger"; focusable: true; e2e: "snapshots-delete-selected"
                enabled: sp.busy === ""
                onClicked: sp.mode = "delete"
            }
            Btn {
                visible: !!sp.info && !!sp.info.space && sp.info.space.state !== "measured"
                text: sp.measuring ? Tr.t("Measuring") : Tr.t("Measure space"); icon: "box"; variant: "ghost"; focusable: true; e2e: "snapshots-measure"
                enabled: !sp.measuring && !sp.refreshing && !sp.loading
                onClicked: sp.measure()
            }
            Btn {
                text: Tr.t("Check again"); icon: "restart"; variant: "ghost"; focusable: true; e2e: "snapshots-refresh"
                enabled: !sp.refreshing && !sp.loading
                onClicked: sp.load(true)
            }
        }
    }

    // Take a snapshot now, with a description.
    Card {
        visible: sp.view === "list" && sp.mode === "create"
        accent: Theme.accent
        property string e2e: "snapshots-create-card"
        Para { text: Tr.t("Describe it in a few words, so you know later what it was for.") }
        Field {
            id: descField
            Layout.fillWidth: true
            e2e: "snapshots-description"
            placeholder: Tr.t("For example: before trying a new desktop")
            accessibleName: Tr.t("Description of the snapshot")
            Component.onCompleted: input.maximumLength = 80
        }
        Connections {
            target: descField.input
            function onAccepted() {
                if (S.descriptionError(descField.text) === "" && sp.busy === "") sp.change({ op: "create", description: descField.text }, "create");
            }
        }
        Para {
            readonly property string err: S.descriptionError(descField.text)
            visible: descField.text !== "" && err !== ""
            color: Theme.warning; role: "small"
            text: err === "long" ? Tr.t("At most 80 characters.")
                : (err === "dash" ? Tr.t("It cannot start with a dash.")
                : (err === "spaces" ? Tr.t("It cannot start or end with a space.")
                : Tr.t("Use letters, numbers, spaces and common punctuation.")))
        }
        Para { color: Theme.textMuted; role: "small"; text: Tr.t("A snapshot taken by hand stays until you delete it: neither a cleanup nor snapper removes it.") }
        Para { color: Theme.textMuted; role: "small"; text: sp.info ? Tr.t("%1 of %2 snapshots taken by hand.").arg(sp.info.manual || 0).arg(sp.info.manual_limit || 10) : "" }
        Flow {
            Layout.fillWidth: true
            spacing: Theme.s2
            Btn {
                text: Tr.t("Take the snapshot"); icon: "check"; variant: "primary"; focusable: true; e2e: "snapshots-create-confirm"
                enabled: sp.busy === "" && S.descriptionError(descField.text) === ""
                onClicked: sp.change({ op: "create", description: descField.text }, "create")
            }
            Btn { text: Tr.t("Cancel"); variant: "outline"; focusable: true; e2e: "snapshots-create-cancel"; onClicked: sp.mode = "" }
        }
    }

    // Clean up: the preview of the assistant's plan.
    Card {
        id: cleanupCard
        visible: sp.view === "list" && sp.mode === "cleanup"
        accent: Theme.warning
        property string e2e: "snapshots-cleanup-card"
        readonly property var plan: S.cleanupEntries(sp.info)
        Txt { text: Tr.t("Clean up old snapshots"); font.weight: Font.DemiBold }
        Para {
            text: Tr.t("Kept: the snapshot the system runs from, the one the next start uses, the newest %1 changes, the first snapshot, snapshots marked important, the ones taken by hand, and those that undo the last update or the NVIDIA driver.").arg(sp.info ? sp.info.keep_newest : 5)
        }
        Para { visible: cleanupCard.plan.length === 0; text: Tr.t("Nothing to clean up: every snapshot is kept by one of these rules.") }
        Repeater {
            model: cleanupCard.plan
            delegate: Txt {
                required property var modelData
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
                text: sp.when(modelData.time) + "  " + sp.kindText(modelData) + (modelData.exclusive_bytes >= 0 ? "  (" + sp.size(modelData.exclusive_bytes) + ")" : "")
            }
        }
        Para {
            visible: cleanupCard.plan.length > 0
            font.weight: Font.DemiBold
            text: sp.info && sp.info.cleanup.frees_bytes >= 0 ? Tr.t("Frees at least %1. Deleted snapshots cannot be brought back.").arg(sp.size(sp.info.cleanup.frees_bytes))
                                                               : Tr.t("Deleted snapshots cannot be brought back.")
        }
        Flow {
            Layout.fillWidth: true
            spacing: Theme.s2
            Btn {
                visible: cleanupCard.plan.length > 0
                text: Tr.n("Delete %1 snapshot", "Delete %1 snapshots", sp.info && sp.info.cleanup ? sp.info.cleanup.snapshots.length : 0)
                icon: "close"; variant: "danger"; focusable: true; e2e: "snapshots-cleanup-confirm"
                enabled: sp.busy === ""
                onClicked: sp.change({ op: "cleanup", snapshots: sp.info.cleanup.snapshots }, "cleanup")
            }
            Btn { text: Tr.t("Cancel"); variant: "outline"; focusable: true; e2e: "snapshots-cleanup-cancel"; onClicked: sp.mode = "" }
        }
    }

    // Delete the selected entries.
    Card {
        id: deleteCard
        visible: sp.view === "list" && sp.mode === "delete"
        accent: Theme.danger
        property string e2e: "snapshots-delete-card"
        readonly property var nums: { sp.selectedCount; return S.selectionNumbers(sp.info, sp.selected); }
        Txt { text: Tr.n("Delete %1 snapshot", "Delete %1 snapshots", deleteCard.nums.length); font.weight: Font.DemiBold }
        Para {
            readonly property real bytes: { sp.selectedCount; return S.selectionBytes(sp.info, sp.selected); }
            text: bytes >= 0 ? Tr.t("Frees at least %1. Deleted snapshots cannot be brought back, and the system can no longer go back to them.").arg(sp.size(bytes))
                             : Tr.t("Deleted snapshots cannot be brought back, and the system can no longer go back to them.")
        }
        Flow {
            Layout.fillWidth: true
            spacing: Theme.s2
            Btn {
                text: Tr.t("Delete"); icon: "close"; variant: "danger"; focusable: true; e2e: "snapshots-delete-confirm"
                enabled: sp.busy === "" && deleteCard.nums.length > 0
                onClicked: sp.change({ op: "delete", snapshots: deleteCard.nums }, "delete")
            }
            Btn { text: Tr.t("Cancel"); variant: "outline"; focusable: true; e2e: "snapshots-delete-cancel"; onClicked: sp.mode = "" }
        }
    }

    // Roll back: what happens, in plain words, before the shell's sheet.
    Card {
        visible: sp.view === "list" && sp.mode === "rollback" && sp.target !== null
        accent: Theme.warning
        property string e2e: "snapshots-rollback-card"
        Txt {
            Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
            font.weight: Font.DemiBold
            text: sp.target ? (sp.target.post ? Tr.t("Go back to the state before the change of %1").arg(sp.when(sp.target.time))
                                              : Tr.t("Go back to the snapshot of %1").arg(sp.when(sp.target.time))) : ""
        }
        Bullet { text: Tr.t("The computer restarts into that state. The rollback takes effect at the next start; until then nothing changes.") }
        Bullet { text: Tr.t("Your files in /home are not touched, nor are other data volumes such as containers and databases.") }
        Bullet { text: Tr.t("The current state is kept as a snapshot, so you can undo the rollback from this page.") }
        Bullet { text: Tr.t("Software installed or updated after that snapshot is gone from the system once it restarts.") }
        Bullet { text: Tr.t("/etc goes back too: passwords, users and groups, Wi-Fi and VPN connections, fstab and crypttab, the kernel command line.") }
        Bullet { text: Tr.t("Databases, containers and other data volumes stay as they are now: data written by newer software may not work with the older software.") }
        Bullet { text: Tr.t("The next screen names the kernel it starts with. When that snapshot has another SELinux policy, the data volumes are relabeled at the next start.") }
        Para {
            color: Theme.textMuted
            text: Tr.t("If the computer does not start afterwards: in the boot menu choose \"Basalt OS snapshots\", then a snapshot from before the rollback.")
        }
        Flow {
            Layout.fillWidth: true
            spacing: Theme.s2
            Btn {
                text: Tr.t("Roll back"); icon: "undo"; variant: "primary"; focusable: true; e2e: "snapshots-rollback-confirm"
                enabled: sp.busy === ""
                onClicked: sp.change({ op: "rollback", snapshot: sp.target.number }, "rollback")
            }
            Btn { text: Tr.t("Cancel"); variant: "outline"; focusable: true; e2e: "snapshots-rollback-cancel"; onClicked: { sp.mode = ""; sp.target = null; } }
        }
    }

    Para {
        visible: sp.status !== ""
        color: sp.statusError ? Theme.danger : Theme.textMuted
        text: sp.status
    }

    // The entries, newest first.
    Repeater {
        model: sp.view === "list" ? sp.entries : []
        delegate: Card {
            id: row
            required property var modelData
            readonly property var e: modelData
            readonly property bool open: sp.expanded === e.number
            accent: e.running || e["default"] ? Theme.accent : Theme.border
            RowLayout {
                Layout.fillWidth: true
                spacing: Theme.s2
                Btn {
                    visible: !!sp.selected[row.e.number] || S.selectableWith(sp.info, sp.selected, row.e)
                    icon: sp.selected[row.e.number] ? "check" : ""
                    variant: "outline"; checkable: true; active: !!sp.selected[row.e.number]
                    accessibleRole: Accessible.CheckBox
                    accessibleName: Tr.t("Select the snapshot of %1").arg(sp.when(row.e.time))
                    focusable: true; e2e: "snapshots-select-" + row.e.number
                    implicitWidth: Theme.fontSize * 2.2
                    onClicked: sp.toggle(row.e)
                    Layout.alignment: Qt.AlignTop
                }
                ColumnLayout {
                    Layout.fillWidth: true
                    spacing: Theme.s1
                    Txt {
                        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
                        font.weight: Font.DemiBold
                        text: sp.kindText(row.e) + "  " + sp.when(row.e.time)
                    }
                    Txt {
                        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
                        visible: text !== ""
                        text: sp.detailText(row.e)
                    }
                    Flow {
                        Layout.fillWidth: true
                        spacing: Theme.s2
                        Tag { visible: !!row.e.running; text: Tr.t("Running now"); tone: Theme.accent }
                        Tag { visible: !!row.e["default"] && !row.e.running; text: Tr.t("Next start"); tone: Theme.accent }
                        Tag { visible: !!row.e.booted; text: Tr.t("Started from the boot menu"); tone: Theme.warning }
                        Tag { visible: row.e.keep !== "" && row.e.keep !== undefined && !row.e.running && !row.e["default"]; text: Tr.t("Kept: %1").arg(sp.keepText(row.e.keep)); tone: Theme.textMuted }
                        Tag { visible: row.e.exclusive_bytes >= 0; text: sp.size(row.e.exclusive_bytes); tone: Theme.textMuted }
                        Tag { visible: row.e.exclusive_bytes < 0 && row.e.kind === "manual" && row.e.measured_bytes === undefined; text: Tr.t("Size not measured"); tone: Theme.textMuted }
                        Tag { visible: row.e.exclusive_bytes < 0 && row.e.measured_bytes !== undefined; text: Tr.t("Holds %1").arg(sp.size(row.e.measured_bytes)); tone: Theme.textMuted }
                        Tag { visible: !!row.e.old_release; text: Tr.t("A whole older system (release %1)").arg(row.e.old_release || ""); tone: Theme.warning }
                        Tag {
                            // The page's keep rules do not stop snapper's own number cleanup.
                            visible: !!row.e.keep && row.e.auto_cleanup === "number" && !row.e.running && !row.e["default"] && !!sp.info.number_limit
                            text: Tr.t("snapper removes it once more than %1 snapshots exist").arg(sp.info.number_limit || ""); tone: Theme.textMuted
                        }
                    }
                }
                Btn {
                    text: row.open ? Tr.t("Hide details") : Tr.t("Details"); icon: "list"; variant: "ghost"; focusable: true
                    e2e: "snapshots-details-" + row.e.number
                    Layout.alignment: Qt.AlignTop
                    onClicked: sp.openDetails(row.e)
                }
                Btn {
                    visible: S.rollbackable(sp.info, row.e)
                    text: Tr.t("Roll back"); icon: "undo"; variant: "outline"; focusable: true
                    e2e: "snapshots-rollback-" + row.e.number
                    Layout.alignment: Qt.AlignTop
                    enabled: sp.busy === ""
                    onClicked: { sp.target = row.e; sp.mode = "rollback"; }
                }
            }
            // Details: the packages that differ from the system now; the
            // changed files only when asked (capped by the assistant).
            ColumnLayout {
                id: det
                visible: row.open
                Layout.fillWidth: true
                spacing: Theme.s1
                readonly property var pk: { sp.changesRev; return row.open ? sp.changeOf(row.e.number, false) : null; }
                readonly property var fl: { sp.changesRev; return row.open ? sp.changeOf(row.e.number, true) : null; }
                Txt { role: "small"; color: Theme.textMuted; text: row.e.description ? Tr.t("Description: %1").arg(row.e.description) : "" ; visible: text !== ""; Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone }
                Txt { visible: !!det.pk && !!det.pk.loading; text: Tr.t("Comparing with the system now."); color: Theme.textMuted }
                Txt { visible: !!det.pk && !!det.pk.error; text: det.pk ? String(det.pk.error || "") : ""; color: Theme.warning; Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone }
                Txt {
                    readonly property var d: det.pk && det.pk.packages ? det.pk.packages : null
                    visible: d !== null
                    Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
                    text: d === null ? "" : (d.error ? d.error
                        : Tr.t("Since this snapshot: %1 installed, %2 removed, %3 in another version.").arg((d.added || []).length).arg((d.removed || []).length).arg((d.changed || []).length))
                }
                Txt {
                    readonly property var d: det.pk && det.pk.packages ? det.pk.packages : null
                    visible: d !== null && !d.error && text !== ""
                    role: "mono"; color: Theme.textMuted
                    Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
                    text: d === null ? "" : [].concat((d.added || []).slice(0, 40).map(x => "+ " + x), (d.removed || []).slice(0, 40).map(x => "- " + x),
                                                     (d.changed || []).slice(0, 40).map(x => "~ " + x)).join("\n")
                }
                Btn {
                    visible: !det.fl
                    text: Tr.t("Show the changed files"); icon: "list"; variant: "ghost"; focusable: true; e2e: "snapshots-files-" + row.e.number
                    onClicked: sp.loadChanges(row.e.number, true)
                }
                Txt { visible: !!det.fl && !!det.fl.loading; text: Tr.t("Comparing the files. This can take a while."); color: Theme.textMuted }
                Txt {
                    readonly property var f: det.fl && det.fl.files ? det.fl.files : null
                    visible: (f !== null) || (!!det.fl && !!det.fl.error)
                    Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
                    text: det.fl && det.fl.error ? String(det.fl.error)
                        : (f === null ? "" : (f.error ? f.error : Tr.n("%1 file differs", "%1 files differ", f.total) + (f.total > (f.lines || []).length ? " " + Tr.t("(the first %1 below)").arg((f.lines || []).length) : "")))
                }
                Txt {
                    readonly property var f: det.fl && det.fl.files ? det.fl.files : null
                    visible: f !== null && !f.error
                    role: "mono"; color: Theme.textMuted
                    Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
                    text: f === null ? "" : (f.lines || []).join("\n")
                }
            }
        }
    }

    // A paragraph that wraps.
    component Para: Txt {
        Layout.fillWidth: true
        wrapMode: Text.Wrap
        elide: Text.ElideNone
    }
    component Bullet: RowLayout {
        id: bullet
        property string text
        Layout.fillWidth: true
        spacing: Theme.s2
        Icon { name: "check"; color: Theme.textMuted; size: Theme.fontSize * 1.2; Layout.alignment: Qt.AlignTop }
        Txt { text: bullet.text; Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone }
    }
    // A small label.
    component Tag: Rectangle {
        id: tag
        property string text
        property color tone: Theme.textMuted
        implicitWidth: tagText.implicitWidth + Theme.s2 * 2
        implicitHeight: tagText.implicitHeight + Theme.s1 * 2
        radius: Theme.radiusSm; color: Theme.alpha(tone, 0.12)
        Txt { id: tagText; anchors.centerIn: parent; text: tag.text; role: "small"; color: tag.tone }
    }
    // A card: surface, 1 px border (the accent says what kind), content.
    component Card: Rectangle {
        default property alias content: inner.data
        property color accent: Theme.border
        Layout.fillWidth: true
        implicitHeight: inner.implicitHeight + Theme.s3 * 2
        radius: Theme.radiusMd; color: Theme.bg; border.width: 1; border.color: accent
        ColumnLayout {
            id: inner
            anchors.left: parent.left; anchors.right: parent.right; anchors.top: parent.top
            anchors.margins: Theme.s3
            spacing: Theme.s2
        }
    }
}
