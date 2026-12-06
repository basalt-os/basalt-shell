import QtQuick
import QtQuick.Layouts
import Quickshell
import "drivers.js" as D

// Settings, Additional drivers: the graphics hardware and the driver that
// fits it, today the NVIDIA driver of Basalt OS's basalt-nonfree
// repositories for GPUs of the Turing generation and newer. The page
// drives the same flow as `basalt drivers` on the command line and
// decides nothing itself: the system assistant's report (its "page"
// block) says what fits, whether an install can work now and why not,
// what the person can do about it, and the state of an installed driver
// (waiting for the restart, on trial, in use, fell back). The page shows
// it in the person's language.
//
// Every change is a proposal of the assistant, stored through the
// daemon and applied the way every other privileged change of the shell
// is: the confirmation sheet here, the administrator's password in the
// shell's own dialog (polkit), and the approval gate where it decides.
// The changes: turning the testing channel on (with the consent to
// preview builds), enrolling the Basalt kernel module CA for Secure Boot
// (a one-time password the assistant makes, shown here once and kept
// nowhere), the install (with the SHA-256 of the NVIDIA license the
// person read here and accepted), removing the driver, and rolling back
// to the snapshot taken before the install. Agents read the state but
// none of these: the daemon takes them only from this UI.
ColumnLayout {
    id: ds
    spacing: Theme.s4

    property var info: null
    property bool loading: false
    property string status: ""
    property bool statusError: false
    property bool accepted: false
    property string busy: ""            // the change being applied from here: install, remove, rollback, mok, channel
    property string done: ""            // a change applied in this session that waits for the restart
    property var proposal: null         // the stored proposal waiting for the sheet
    property string pkind: ""           // its kind (as busy)
    property var running: null          // basalt drivers progress while a change runs
    property bool applyOK: false
    property string result: ""          // the assistant's report of the last apply
    property bool showResult: false
    // The one-time password of the key enrollment: in memory only, for
    // as long as this page lives; never written anywhere.
    property string otp: ""
    // The check code of that enrollment (an assistant since basalt-os
    // PR #33): shown next to the number; the daemon refuses to apply a
    // stored enrollment that carries another code.
    property string otpCheck: ""
    property bool otpNoted: false
    // The consent to preview builds of the driver, asked every time the
    // report says the install comes from the preview channel
    // (page.install_consent); never kept between installs.
    property bool previewConsent: false
    readonly property string consentToken: pg !== null && typeof pg.install_consent === "string" ? pg.install_consent : ""
    property bool mokQueued: false

    readonly property var pg: D.pageOf(info)
    readonly property var rec: info ? info.recommendation : null
    readonly property var st: info ? info.state : null
    readonly property var gpus: info ? (info.gpus || []) : []
    readonly property bool geforce: gpus.some(g => g.geforce)
    readonly property string view: D.view(info, busy, done)
    readonly property string mok: D.mokPhase(pg, info ? info.mok_attempt : null, otp, mokQueued)
    readonly property bool mokStep: pg !== null && pg.state === "ready" && mok !== "not-needed"
    // What the page shows, for the lab (Ui.driversView).
    Binding {
        target: Ui; property: "driversView"; when: ds.visible
        value: [ds.view, ds.pg && ds.pg.reason ? ds.pg.reason : "-", ds.busy || "-",
                "install=" + (ds.view === "ready" ? "shown" : "hidden"),
                "consent=" + (ds.view === "ready" && ds.consentToken !== "" ? (ds.previewConsent ? "given" : "asked") : "-"),
                "check=" + (ds.otp !== "" && ds.otpCheck !== "" ? ds.otpCheck : "-"),
                "error=" + (ds.statusError ? "yes" : "no")].join(" ")
    }
    readonly property bool testingChannel: pg !== null && pg.channel === "basalt-nonfree-testing"

    function load() {
        loading = true;
        previewConsent = false;
        Bus.call("drivers.state", {}, (ok, res) => {
            loading = false;
            if (ok) { info = res; }
            else { status = String(res); statusError = true; }
        });
        resume();
    }
    // A change the assistant is still applying when the page opens: the
    // shell restarted under it (the update notice's Restart, a crash),
    // or the page was closed. The apply runs in the system, not in the
    // shell, so the page shows its steps again and follows it to the end.
    // An assistant without drivers progress answers an error: nothing.
    property bool resumed: false
    function resume() {
        if (busy !== "") return;
        Bus.call("drivers.progress", {}, (ok, res) => {
            if (!ok || !res || !res.running || ds.busy !== "") return;
            const k = D.changeKind(res.kind);
            if (k === "") return;
            ds.busy = k; ds.running = res; ds.resumed = true;
        });
    }
    // Store a proposal; the sheet shows it.
    function propose(op, args, kind) {
        status = ""; statusError = false; showResult = false;
        Bus.call(op, args, (ok, res) => {
            if (!ok) { status = ds.firstLine(String(res)); statusError = true; return; }
            if (op === "drivers.mok") {
                otp = res.one_time_password || "";
                otpCheck = res.check || "";
                otpNoted = false; mokQueued = false;
                proposal = res.proposal;
                pkind = "mok";
                // "Get the number" is gone now: the keyboard goes to the
                // next step instead of falling back to the sidebar.
                Qt.callLater(() => mokNoted.forceActiveFocus(Qt.TabFocusReason));
                return;     // the sheet opens once the number is written down
            }
            proposal = res; pkind = kind;
            sheetOpen = true;
        });
    }
    property bool sheetOpen: false
    // A plain message: the first line of the assistant's answer.
    function firstLine(s) { const i = s.indexOf("\n"); return i > 0 ? s.substring(0, i) : s; }
    function decide(apply) {
        if (!proposal) return;
        if (!apply) {
            // Not now: the stored proposal stays pending and is never
            // applied without a confirmation.
            sheetOpen = false; proposal = null;
            if (pkind === "mok") { otp = ""; otpCheck = ""; otpNoted = false; }
            if (pkind === "install") previewConsent = false;
            pkind = "";
            return;
        }
        sheetOpen = false;
        const kind = pkind;
        if (kind === "install") previewConsent = false;
        busy = kind; running = null; applyOK = false; statusError = false;
        // The progress card says it for the install, remove and rollback.
        status = kind === "mok" || kind === "channel" ? Tr.t("Waiting for your password.") : "";
        Bus.assistantApply(proposal.id, proposal.code, (ok, res) => {
            const good = ok && res.ok;
            busy = ""; proposal = null; pkind = "";
            result = ok && res.output ? res.output : (ok ? "" : String(res));
            applyOK = good;
            statusError = !good;
            if (!good) {
                status = Tr.t("Nothing was changed, or not everything worked. The assistant's report is below.");
                // A refused enrollment (another check code, declined): its
                // number is useless now; the step offers a new one.
                if (kind === "mok") { otp = ""; otpCheck = ""; otpNoted = false; }
            }
            else {
                status = "";
                if (kind === "mok") mokQueued = true;
                if (kind === "install" || kind === "remove" || kind === "rollback") done = kind;
                if (kind === "channel") status = Tr.t("Preview builds of the drivers are on. The page checked the driver again.");
            }
            Bus.refreshAssistant();
            load();
        });
    }

    function supportText(g) {
        if (g.vendor !== "nvidia") return g.driver ? Tr.t("Driver in use: %1").arg(g.driver) : Tr.t("No driver in use");
        switch (g.support) {
        case "supported": return Tr.t("Supported by the NVIDIA driver %1 (open kernel modules)").arg(ds.rec ? ds.rec.version || "" : "");
        case "legacy-580": return Tr.t("Needs NVIDIA's 580 legacy driver (Maxwell, Pascal, Volta)");
        case "unsupported": return Tr.t("Only NVIDIA's old %1 driver supports it; nouveau drives it").arg(g.branch);
        default: return Tr.t("Not in the list of this NVIDIA driver version");
        }
    }
    // Why an install cannot work now, in one sentence.
    function reasonText() {
        if (!pg) return "";
        const ch = pg.channel || "basalt-nonfree";
        switch (pg.reason) {
        case "repo-not-published": return Tr.t("The %1 channel, where the driver comes from, is not published yet.").arg(ch);
        case "repo-unreachable": return Tr.t("The %1 channel did not answer, so the page cannot tell whether the driver is there.").arg(ch);
        case "packages-missing": return Tr.t("The %1 channel does not have everything the driver needs (missing: %2).").arg(ch).arg((pg.missing || []).join(", "));
        case "no-module": return Tr.t("There is no NVIDIA module yet for the kernel this computer runs (%1).").arg(pg.kernel);
        case "kernel-newer": return Tr.t("Kernel %1 is installed and newer than the kernel the driver follows (%2), so the install cannot go ahead now.").arg((pg.newer_kernels || []).join(", ")).arg(pg.follows || "");
        case "assistant-old": return Tr.t("This computer's system assistant is older than this page, so the driver cannot be installed from here yet.");
        default: return Tr.t("Driver installation is not available on this computer yet: the driver channels are not published.");
        }
    }
    function remedyText(r) {
        switch (r) {
        case "wait-module": return Tr.t("Each new kernel gets its signed NVIDIA module a little after Fedora publishes it. Check again in a day or two; the open driver keeps the screen working until then.");
        case "older-kernel": return Tr.t("Advanced: kernel %1, also installed, already has a module. Start it from the boot menu, remove the newer kernel (%2), then install from here.").arg(pg.older_kernel).arg((pg.newer_kernels || []).join(", "));
        case "remove-newer": return Tr.t("Advanced: remove kernel %1 first, then install from here.").arg((pg.newer_kernels || []).join(", "));
        case "wait-publish": return Tr.t("Wait until it is published: this page offers the driver then, and the open driver keeps your hardware working meanwhile.");
        case "check-network": return Tr.t("Check the internet connection, then check again.");
        case "report-packaging": return Tr.t("This is a problem of Basalt OS's packages, not of this computer. Check again later.");
        case "enable-testing": return Tr.t("Use the preview builds of the driver, below.");
        case "update-assistant": return Tr.t("Install the system's updates (Settings, Updates and channels), then check again.");
        }
        return "";
    }
    function fallbackText() {
        switch (pg ? pg.fallback_kind : "") {
        case "no-gpu": return Tr.t("No NVIDIA GPU that this driver supports answered. When the GPU is switched off in the firmware settings, or missing, the driver cannot start.");
        case "signature": return Tr.t("The kernel refused the driver's signature: Secure Boot does not trust Basalt OS's key on this computer yet.");
        case "no-module": return Tr.t("The kernel that started has no NVIDIA module.");
        case "mismatch": return Tr.t("The driver's kernel module and its other parts are of different versions.");
        case "hung": return Tr.t("The start with the NVIDIA driver did not finish: it froze, or the computer was switched off.");
        case "check": return Tr.t("The driver loaded, but its check failed (the display or nvidia-smi).");
        }
        return Tr.t("The driver's check at the start failed.");
    }
    function stepText(key) {
        switch (key) {
        case "snapshot": return Tr.t("Taking a snapshot of the system");
        case "check": return Tr.t("Checking the driver's channel");
        case "definition": return Tr.t("Adding the driver channels");
        case "channel": return Tr.t("Turning the channel on");
        case "packages": return busy === "remove" ? Tr.t("Removing the driver") : Tr.t("Downloading and installing the driver (a few minutes)");
        case "arm": return Tr.t("Preparing the check at the next start");
        case "channels-off": return Tr.t("Turning the driver channels off");
        case "rollback": return Tr.t("Choosing the snapshot for the next start");
        case "queue": return Tr.t("Asking the firmware to enroll the key");
        case "checks": return Tr.t("Checking that everything is in place");
        }
        return key;
    }
    function sheetTitle() {
        switch (pkind) {
        case "install": return Tr.t("Install the NVIDIA driver?");
        case "mok": return Tr.t("Prepare the Secure Boot key?");
        case "channel": return Tr.t("Turn on preview builds of the drivers?");
        case "remove": return Tr.t("Remove the NVIDIA driver?");
        default: return Tr.t("Roll back to the snapshot?");
        }
    }
    function sheetText() {
        switch (pkind) {
        case "install": return Tr.t("A snapshot of the system is taken first. The driver is downloaded and installed, which takes a few minutes; then restart the computer to finish. Approving the install on the next screen accepts the NVIDIA Driver License Agreement shown on this page.");
        case "mok": return Tr.t("The computer's firmware is asked to trust Basalt OS's key for kernel modules. Nothing changes until you confirm it on the blue screen at the next start, with the number on this page.");
        case "channel": return Tr.t("The basalt-nonfree-testing channel has the preview builds of the drivers, tested on real hardware before they reach everyone. Preview builds can break things, the display included. A snapshot is taken before each update, so you can go back.");
        case "remove": return Tr.t("The NVIDIA driver and its kernel modules are removed, and the open driver (nouveau) drives the GPU again from the next start. A snapshot is taken first.");
        default: return Tr.t("The system goes back to the snapshot taken just before the driver was installed, at the next start. Your files in your home folder stay as they are.");
        }
    }
    function sheetVerb() {
        switch (pkind) {
        case "install": return Tr.t("Install");
        case "mok": return Tr.t("Prepare the key");
        case "channel": return Tr.t("Turn on preview builds");
        case "remove": return Tr.t("Remove the driver");
        default: return Tr.t("Roll back");
        }
    }

    onVisibleChanged: if (visible) load()
    // While a change runs: its step, from the assistant.
    Timer {
        interval: 2000; repeat: true
        running: ds.visible && ds.busy !== ""
        onTriggered: Bus.call("drivers.progress", {}, (ok, res) => {
            if (ok && res && res.running) { ds.running = res; return; }
            // A change picked up after a restart ended: this page has no
            // answer of its own to wait for, so the assistant's report says
            // what follows (the restart to finish, or why it failed).
            if (ok && res && ds.resumed) {
                ds.busy = ""; ds.running = null; ds.resumed = false;
                ds.load();
            }
        })
    }
    // The trial start: the check runs after the login screen; look again.
    Timer {
        interval: 10000; repeat: true
        running: ds.visible && ds.view === "trial"
        onTriggered: ds.load()
    }

    Txt { text: Tr.t("Additional drivers"); role: "display" }
    Para {
        color: Theme.textMuted
        text: Tr.t("Drivers that are not free software but make your hardware work better. Nothing is installed until you read what changes and confirm.")
    }
    Txt { visible: ds.loading && ds.info === null; text: Tr.t("Looking at the hardware."); color: Theme.textMuted }

    // The assistant is older than this page.
    Card {
        visible: ds.view === "coming-soon"
        property string e2e: "drivers-coming-soon"
        Row {
            spacing: Theme.s2
            Icon { name: "info"; color: Theme.textMuted; size: Theme.fontSize * 1.4 }
            Txt { text: Tr.t("Driver installation is coming soon"); font.weight: Font.DemiBold }
        }
        Para { text: Tr.t("A coming update of Basalt OS installs drivers such as NVIDIA's from this page. Until then the open drivers in use keep your hardware working, and nothing needs to be done.") }
    }

    Para {
        visible: ds.status !== ""
        text: ds.status
        color: ds.statusError ? Theme.danger : Theme.success
    }

    // The hardware.
    Section { visible: ds.gpus.length > 0; title: Tr.t("Graphics hardware") }
    Repeater {
        model: ds.gpus
        delegate: Card {
            required property var modelData
            Txt { text: modelData.name; font.weight: Font.DemiBold; Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone }
            Para {
                color: Theme.textMuted; role: "small"
                text: modelData.vendor_id + ":" + modelData.device_id + "  " + (modelData.boot_vga ? Tr.t("shows the boot screen") + "  " : "") + ds.supportText(modelData)
            }
        }
    }

    Txt {
        visible: ds.info !== null && ds.view !== "coming-soon" && ds.gpus.length === 0
        text: Tr.t("No display controller was found.")
        color: Theme.textMuted
    }

    // Nothing to do, or nothing this driver covers.
    Para {
        visible: ds.view === "none"
        text: Tr.t("No NVIDIA GPU: the drivers in use are the right ones.")
    }
    ColumnLayout {
        visible: ds.view === "unsupported" || ds.view === "unchecked"
        Layout.fillWidth: true
        spacing: Theme.s2
        Para {
            text: !ds.rec ? "" : (ds.view === "unchecked" ? Tr.t("The driver's state could not be read on this computer. Open this page again in a moment.")
                  : (ds.rec.action === "guided" ? Tr.t("%1 needs NVIDIA's 580 legacy driver, made for Maxwell, Pascal and Volta GPUs. Basalt OS does not package it: the system assistant will guide that install step by step in a later version. Until then nouveau drives this GPU.").arg(ds.rec.gpu)
                  : (ds.rec.action === "unsupported" ? Tr.t("This NVIDIA GPU is supported only by an old NVIDIA driver that no longer gets updates. nouveau drives it.")
                  : Tr.t("This NVIDIA GPU is not in the list of the NVIDIA driver Basalt OS ships; it may be newer than that driver. Nothing is recommended."))))
        }
        Btn { visible: ds.info !== null && !!ds.info.docs; text: Tr.t("Read more"); icon: "info"; variant: "outline"; focusable: true; e2e: "drivers-docs"; onClicked: Qt.openUrlExternally(ds.info.docs) }
    }

    // The install cannot work now: why, and what to do. Never an Install button.
    Card {
        visible: ds.view === "unavailable"
        accent: Theme.warning
        property string e2e: "drivers-unavailable"
        Row {
            spacing: Theme.s2
            Icon { name: "info"; color: Theme.warning; size: Theme.fontSize * 1.4 }
            Txt { text: Tr.t("The NVIDIA driver cannot be installed right now"); font.weight: Font.DemiBold }
        }
        Para { text: ds.reasonText() }
        Para {
            visible: ds.pg !== null && ds.pg.reason === "no-module" && (ds.pg.module_kernels || []).length > 0
            color: Theme.textMuted; role: "small"
            text: ds.pg ? Tr.t("Kernels with a module now: %1").arg((ds.pg.module_kernels || []).join(", ")) : ""
        }
        Para {
            visible: ds.pg !== null && !!ds.pg.detail && ds.pg.reason === "repo-unreachable"
            color: Theme.textMuted; role: "mono"
            text: ds.pg && ds.pg.detail ? ds.pg.detail : ""
        }
        Txt { visible: ds.pg !== null && (ds.pg.remedies || []).length > 0; text: Tr.t("What you can do"); font.weight: Font.DemiBold }
        Repeater {
            model: ds.pg && ds.view === "unavailable" ? ds.pg.remedies || [] : []
            delegate: Bullet { required property var modelData; text: ds.remedyText(modelData) }
        }
        Btn { text: Tr.t("Check again"); icon: "restart"; variant: "outline"; focusable: true; e2e: "drivers-check-again"; enabled: !ds.loading; onClicked: ds.load() }
    }
    // The driver is on the testing channel only: turn that channel on here.
    Card {
        visible: ds.view === "unavailable" && ds.pg !== null && ds.pg.testing_offer === true
        accent: Theme.accent
        property string e2e: "drivers-testing-offer"
        Txt { text: Tr.t("Preview builds of the driver are available"); font.weight: Font.DemiBold }
        Para { text: Tr.t("The driver is published in the basalt-nonfree-testing channel, where every new build is tested on real hardware before it reaches everyone. Preview builds can break things, the display included. A snapshot is taken before each update, so you can go back.") }
        Para { color: Theme.textMuted; role: "small"; text: Tr.t("Turning it on needs an administrator's password. You can turn it off again in Settings, Updates and channels.") }
        Btn {
            text: Tr.t("Turn on preview builds of the drivers"); icon: "download"; variant: "primary"; focusable: true; e2e: "drivers-enable-testing"
            enabled: ds.busy === "" && ds.proposal === null
            onClicked: ds.propose("channels.propose", { op: "enable", repo: "basalt-nonfree-testing", consent: ds.pg.consent || "preview-builds-1" }, "channel")
        }
    }

    // Ready: the steps, in order. 1 Secure Boot (when it needs the key),
    // 2 the license, 3 install.
    Section { visible: ds.view === "ready"; title: ds.rec ? Tr.t("Recommended: NVIDIA driver %1 (proprietary)").arg(ds.rec.version) : "" }
    Card {
        visible: ds.view === "ready" && ds.rec !== null && ds.rec.hybrid && ds.rec.variant === "display"
        Para { text: ds.rec ? Tr.t("Laptop with two GPUs: %1 stays the display GPU and saves power. Programs run on %2 when they ask for it (PRIME offload, basalt-nvidia-run PROGRAM), and CUDA works on it.").arg(ds.rec.primary).arg(ds.rec.gpu) : "" }
    }

    // Step: Secure Boot.
    Card {
        visible: ds.mokStep || ds.mok === "enrolled-now"
        accent: ds.mok === "enrolled-now" ? Theme.success : (ds.mok === "not-confirmed" ? Theme.danger : Theme.accent)
        property string e2e: "drivers-mok"
        Row {
            spacing: Theme.s2
            Icon { name: ds.mok === "enrolled-now" ? "check" : "key"; color: ds.mok === "enrolled-now" ? Theme.success : Theme.accent; size: Theme.fontSize * 1.4 }
            Txt { text: Tr.t("Step 1: let Secure Boot trust Basalt's drivers"); font.weight: Font.DemiBold }
        }
        Para {
            visible: ds.mok === "enrolled-now"
            text: Tr.t("Done: Secure Boot now trusts the kernel modules Basalt OS signs, the NVIDIA driver included.")
        }
        Para {
            visible: ds.mok === "needed" || ds.mok === "not-confirmed"
            text: Tr.t("Secure Boot is on, so the computer only loads drivers signed by keys it trusts. Basalt OS signs the NVIDIA driver with its own key, and the computer needs to learn that key once. You confirm it at the next start, on a blue screen, with a number this page gives you.")
        }
        Para {
            visible: ds.mok === "not-confirmed"
            color: Theme.danger
            text: Tr.t("The key was not enrolled at the last start. The blue screen waits only 10 seconds for a key press; when it is missed, nothing changes. Get a new number and try again.")
        }
        Btn {
            visible: ds.mok === "needed" || ds.mok === "not-confirmed"
            text: Tr.t("Get the number"); icon: "key"; variant: "primary"; focusable: true; e2e: "drivers-mok-start"
            enabled: ds.busy === "" && ds.proposal === null
            onClicked: ds.propose("drivers.mok", {}, "mok")
        }
        // The number: once, in memory only.
        ColumnLayout {
            visible: ds.otp !== "" && (ds.mok === "write-down" || ds.mok === "restart")
            Layout.fillWidth: true
            spacing: Theme.s2
            Txt { text: Tr.t("Your one-time number"); font.weight: Font.DemiBold }
            Rectangle {
                Layout.alignment: Qt.AlignLeft
                implicitWidth: otpText.implicitWidth + Theme.s6 * 2
                implicitHeight: otpText.implicitHeight + Theme.s3 * 2
                radius: Theme.radiusMd; color: Theme.surface; border.width: 1; border.color: Theme.accent
                Txt {
                    id: otpText
                    anchors.centerIn: parent
                    text: D.otpGroups(ds.otp)
                    role: "display"; font.letterSpacing: 4; font.family: "monospace"
                    Accessible.name: Tr.t("One-time number: %1").arg(ds.otp.split("").join(" "))
                }
            }
            Txt {
                visible: ds.otpCheck !== ""
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
                text: Tr.t("Check code: %1. The approval shows the same code; if it shows another one, decline.").arg(ds.otpCheck)
                font.family: "monospace"
            }
            Para {
                text: Tr.t("Write it down or take a picture of it: you type it after the restart, without the space. It is not saved anywhere and is gone once the computer restarts.")
            }
        }
        Btn {
            id: mokNoted
            visible: ds.mok === "write-down"
            text: Tr.t("I wrote the number down")
            icon: ds.otpNoted ? "check" : ""; variant: "outline"; active: ds.otpNoted; checkable: true; accessibleRole: Accessible.CheckBox; e2e: "drivers-mok-noted"
            onClicked: ds.otpNoted = !ds.otpNoted
        }
        Btn {
            visible: ds.mok === "write-down"
            text: Tr.t("Continue"); icon: "check"; variant: "primary"; focusable: true; e2e: "drivers-mok-continue"
            enabled: ds.otpNoted && ds.proposal !== null && ds.busy === ""
            onClicked: ds.sheetOpen = true
        }
        Para {
            visible: ds.busy === "mok"
            color: Theme.textMuted
            text: ds.running && ds.running.key ? ds.stepText(ds.running.key) : Tr.t("Waiting for your password.")
        }
        // What the blue screen asks at the next start.
        ColumnLayout {
            visible: ds.mok === "restart" || ds.mok === "waiting"
            Layout.fillWidth: true
            spacing: Theme.s2
            Para {
                visible: ds.mok === "waiting" && ds.otp === ""
                text: Tr.t("The key waits for its confirmation at the next start. If you no longer have its number, get a new one: the old number stops working.")
            }
            Txt { text: Tr.t("At the next start"); font.weight: Font.DemiBold }
            Repeater {
                model: [
                    Tr.t("Right after the computer's logo, a blue screen appears: Shim UEFI key management. Press any key within 10 seconds."),
                    Tr.t("Choose Enroll MOK, then Continue."),
                    Tr.t("To Enroll the key(s)?, choose Yes."),
                    ds.otp !== "" ? Tr.t("Type the number %1, without the space. Nothing shows while you type. Press Enter.").arg(D.otpGroups(ds.otp))
                                  : Tr.t("Type the number you wrote down, without the space. Nothing shows while you type. Press Enter."),
                    Tr.t("Choose Reboot. Basalt OS starts again, and this page tells you whether it worked.")
                ]
                delegate: Numbered { required property var modelData; required property int index; n: index + 1; text: modelData }
            }
            Para {
                color: Theme.textMuted; role: "small"
                text: Tr.t("If you miss the blue screen, nothing changes and the computer starts as usual. The blue screen uses an English keyboard; numbers are typed the same way.")
            }
            Flow {
                Layout.fillWidth: true
                spacing: Theme.s2
                Btn {
                    text: Tr.t("Restart now"); icon: "restart"; variant: "primary"; focusable: true; e2e: "drivers-mok-restart"
                    onClicked: Quickshell.execDetached(["systemctl", "reboot"])
                }
                Btn {
                    text: Tr.t("Get a new number"); icon: "key"; variant: "outline"; focusable: true; e2e: "drivers-mok-again"
                    enabled: ds.busy === "" && ds.proposal === null
                    onClicked: ds.propose("drivers.mok", {}, "mok")
                }
            }
            Para {
                visible: ds.pg !== null && ds.pg.can_install === true
                color: Theme.textMuted
                text: Tr.t("You can install the driver now too: one restart confirms the key and starts the driver.")
            }
        }
    }

    // Step: the license, in full, and the explicit accept.
    Card {
        visible: ds.view === "ready"
        property string e2e: "drivers-license"
        Txt { text: ds.mokStep ? Tr.t("Step 2: the NVIDIA license") : Tr.t("Step 1: the NVIDIA license"); font.weight: Font.DemiBold }
        Para {
            color: Theme.textMuted
            text: Tr.t("The NVIDIA driver is proprietary software. You may use it with NVIDIA GPUs; it may not be modified, and it comes with this license, in English. Read it before you accept.")
        }
        Rectangle {
            Layout.fillWidth: true
            Layout.preferredHeight: 300
            radius: Theme.radiusMd; color: Theme.surface; border.width: 1; border.color: Theme.border
            clip: true
            Flickable {
                id: lic
                anchors.fill: parent; anchors.margins: Theme.s3
                contentHeight: licText.implicitHeight
                clip: true
                // Read with the keyboard: Tab stops here, Up, Down, Page Up,
                // Page Down, Home and End scroll the license.
                activeFocusOnTab: true
                Accessible.role: Accessible.StaticText
                Accessible.name: Tr.t("NVIDIA Driver License Agreement")
                Accessible.description: licText.text
                Keys.onPressed: e => Nav.scrollKey(lic, e)
                FocusRing { parent: lic; target: lic; inside: true }
                Txt {
                    id: licText
                    width: lic.width
                    role: "small"; wrapMode: Text.Wrap; elide: Text.ElideNone
                    text: ds.info && ds.info.license ? ds.info.license.text || "" : ""
                }
            }
        }
        Btn {
            text: Tr.t("I have read and accept the NVIDIA Driver License Agreement")
            icon: ds.accepted ? "check" : ""; variant: "outline"; active: ds.accepted; checkable: true; accessibleRole: Accessible.CheckBox; e2e: "drivers-license-accept"
            enabled: ds.info !== null && !!ds.info.license && !!ds.info.license.text
            onClicked: ds.accepted = !ds.accepted
        }
        Para {
            visible: ds.geforce
            color: Theme.textMuted; role: "small"
            text: Tr.t("GeForce and Titan software is not licensed for datacenter deployment (NVIDIA Driver License Agreement, section 2.8).")
        }
    }

    // The consent to preview builds: asked for this install, every time.
    Card {
        visible: ds.view === "ready" && ds.consentToken !== ""
        accent: Theme.warning
        property string e2e: "drivers-preview-consent"
        Txt { text: Tr.t("This install is a preview build"); font.weight: Font.DemiBold }
        Para {
            text: Tr.t("The NVIDIA driver for this computer comes from basalt-nonfree-testing, the channel of preview builds. Preview builds are tested on real hardware before they reach everyone, but they can break things, the display included. A snapshot is taken first, so you can go back.")
        }
        Btn {
            text: Tr.t("I agree to install a preview build of the NVIDIA driver")
            icon: ds.previewConsent ? "check" : ""; variant: "outline"; active: ds.previewConsent; checkable: true; accessibleRole: Accessible.CheckBox
            focusable: true; e2e: "drivers-preview-consent-accept"
            onClicked: ds.previewConsent = !ds.previewConsent
        }
    }

    // Step: install, with what changes.
    Card {
        visible: ds.view === "ready"
        property string e2e: "drivers-install-step"
        Txt { text: ds.mokStep ? Tr.t("Step 3: install") : Tr.t("Step 2: install"); font.weight: Font.DemiBold }
        Txt { text: Tr.t("What changes"); color: Theme.textMuted }
        Repeater {
            model: ds.rec && ds.view === "ready" ? [
                ds.testingChannel ? Tr.t("The basalt-nonfree-testing channel is turned on: this system follows the preview builds. Its packages are signed with the OpenBasalt release key, like the other Basalt repositories.")
                                  : Tr.t("The basalt-nonfree repository is turned on. Its packages are signed with the OpenBasalt release key, like the other Basalt repositories."),
                Tr.t("Installed: %1. NVIDIA's software comes unmodified; the open kernel modules are built and signed by Basalt OS for each kernel, so Secure Boot stays on.").arg((ds.rec.packages || []).join(", ")),
                ds.rec.variant === "compute" ? Tr.t("This system starts without a desktop: only the compute part is installed (CUDA, NVML, OpenCL, nvidia-smi), no display packages.")
                                             : Tr.t("nouveau, the open driver in use now, is turned off from the next start."),
                Tr.t("A snapshot is taken first. The next start checks the driver; if it fails, the start after it uses nouveau again and you can return to the snapshot."),
                Tr.t("Kernel updates wait until their signed NVIDIA module is published, so the computer never starts a kernel without it."),
                Tr.t("A restart is needed at the end.")
            ] : []
            delegate: Bullet { required property var modelData; text: modelData }
        }
        Para {
            visible: ds.pg !== null && ds.pg.mok === "needed"
            color: Theme.warning
            text: Tr.t("Do step 1 first: without the key, Secure Boot would refuse the driver.")
        }
        Para {
            visible: ds.pg !== null && ds.pg.mok !== "needed" && !ds.accepted
            color: Theme.textMuted
            text: Tr.t("Accept the license above to install.")
        }
        Para {
            visible: ds.consentToken !== "" && !ds.previewConsent && ds.accepted
            color: Theme.textMuted
            text: Tr.t("Agree to the preview build above to install.")
        }
        Btn {
            text: Tr.t("Install the NVIDIA driver"); icon: "download"; variant: "primary"; focusable: true; e2e: "drivers-install"
            enabled: D.installEnabled(ds.pg, ds.accepted, ds.busy) && ds.proposal === null && (ds.consentToken === "" || ds.previewConsent)
            onClicked: {
                const args = { variant: ds.rec ? ds.rec.variant : "", license: ds.info.license.sha256 };
                if (ds.consentToken !== "") args.consent = ds.consentToken;
                ds.propose("drivers.propose", args, "install");
            }
        }
    }

    // A change being applied: its real steps.
    Card {
        visible: ds.view === "applying"
        accent: Theme.accent
        property string e2e: "drivers-progress"
        Txt {
            font.weight: Font.DemiBold
            text: ds.busy === "install" ? Tr.t("Installing the NVIDIA driver") : (ds.busy === "remove" ? Tr.t("Removing the NVIDIA driver") : Tr.t("Rolling back to the snapshot"))
        }
        Para {
            visible: ds.running === null
            color: Theme.textMuted
            text: Tr.t("Waiting for your password.")
        }
        Repeater {
            model: ds.view === "applying" ? D.stepsFor(ds.busy) : []
            delegate: Row {
                required property var modelData
                required property int index
                readonly property string state_: D.stepStates(ds.busy, ds.running ? ds.running.key : "", false)[index]
                Layout.fillWidth: true
                spacing: Theme.s2
                Icon {
                    name: parent.state_ === "done" ? "check" : (parent.state_ === "now" ? "spinner" : "chevron")
                    color: parent.state_ === "todo" ? Theme.textMuted : Theme.accent; size: Theme.fontSize * 1.2
                }
                Txt {
                    text: ds.stepText(modelData)
                    color: parent.state_ === "todo" ? Theme.textMuted : Theme.text
                    font.weight: parent.state_ === "now" ? Font.DemiBold : Font.Normal
                }
            }
        }
    }

    // Applied in this session, or installed and waiting: restart to finish.
    Card {
        visible: ds.view === "restart" || ds.view === "restart-install" || ds.view === "restart-remove" || ds.view === "restart-rollback"
        accent: Theme.accent
        property string e2e: "drivers-restart-card"
        Row {
            spacing: Theme.s2
            Icon { name: "restart"; color: Theme.accent; size: Theme.fontSize * 1.4 }
            Txt {
                font.weight: Font.DemiBold
                text: ds.view === "restart-remove" ? Tr.t("The NVIDIA driver is removed") : (ds.view === "restart-rollback" ? Tr.t("The rollback is ready") : Tr.t("The NVIDIA driver is installed"))
            }
        }
        Para {
            text: ds.view === "restart-remove" ? Tr.t("Restart the computer to finish: the open driver (nouveau) drives the GPU again from the next start.")
                  : (ds.view === "restart-rollback" ? Tr.t("Restart the computer to finish: it starts from the snapshot taken before the install.")
                  : Tr.t("Restart the computer to finish. The first start checks the driver and goes back to the open driver by itself if it does not work."))
        }
        Para {
            visible: ds.view !== "restart-remove" && ds.view !== "restart-rollback" && ds.pg !== null && !!ds.pg.snapshot
            color: Theme.textMuted
            text: ds.pg ? Tr.t("Snapshot %1 holds the system as it was before the install.").arg(ds.pg.snapshot) : ""
        }
        Para {
            visible: ds.pg !== null && ds.pg.mok === "pending"
            color: Theme.textMuted
            text: Tr.t("At the start, confirm the Secure Boot key on the blue screen first (step 1 above).")
        }
        Flow {
            Layout.fillWidth: true
            spacing: Theme.s2
            Btn {
                text: Tr.t("Restart to finish"); icon: "restart"; variant: "primary"; focusable: true; e2e: "drivers-restart"
                onClicked: Quickshell.execDetached(["systemctl", "reboot"])
            }
            Btn {
                visible: ds.view === "restart" || ds.view === "restart-install"
                text: Tr.t("Roll back to the snapshot"); icon: "undo"; variant: "outline"; focusable: true; e2e: "drivers-restart-rollback"
                enabled: ds.busy === "" && ds.proposal === null && ds.pg !== null && !!ds.pg.snapshot
                onClicked: { ds.done = ""; ds.propose("drivers.rollback", {}, "rollback"); }
            }
        }
    }

    // This start is the trial: the check runs after the login screen.
    Card {
        visible: ds.view === "trial"
        property string e2e: "drivers-trial"
        Row {
            spacing: Theme.s2
            Icon { name: "spinner"; color: Theme.accent; size: Theme.fontSize * 1.4 }
            Txt { text: Tr.t("Checking the NVIDIA driver"); font.weight: Font.DemiBold }
        }
        Para { text: Tr.t("This start is the driver's trial. Its check runs a little after the login screen; the result appears here.") }
    }

    // In use.
    Card {
        visible: ds.view === "active"
        accent: Theme.success
        property string e2e: "drivers-active"
        Row {
            spacing: Theme.s2
            Icon { name: "check"; color: Theme.success; size: Theme.fontSize * 1.4 }
            Txt { text: ds.st ? Tr.t("The NVIDIA driver %1 is in use").arg(ds.st.version || "") : ""; font.weight: Font.DemiBold }
        }
        Para {
            visible: ds.st !== null && ds.st.this_boot === "nouveau"
            color: Theme.warning
            text: ds.st ? Tr.t("This start uses nouveau: %1.").arg(ds.st.this_boot_reason || "") : ""
        }
        Flow {
            Layout.fillWidth: true
            spacing: Theme.s2
            Btn {
                text: Tr.t("Remove the driver"); icon: "close"; variant: "outline"; focusable: true; e2e: "drivers-remove"
                enabled: ds.busy === "" && ds.proposal === null
                onClicked: ds.propose("drivers.remove", {}, "remove")
            }
            Btn {
                visible: ds.pg !== null && !!ds.pg.snapshot
                text: Tr.t("Roll back to the snapshot"); icon: "undo"; variant: "outline"; focusable: true; e2e: "drivers-rollback-active"
                enabled: ds.busy === "" && ds.proposal === null
                onClicked: ds.propose("drivers.rollback", {}, "rollback")
            }
        }
    }

    // Fell back to nouveau: why, and the way back.
    Card {
        visible: ds.view === "fallback"
        accent: Theme.danger
        property string e2e: "drivers-fallback"
        Row {
            spacing: Theme.s2
            Icon { name: "warning"; color: Theme.danger; size: Theme.fontSize * 1.4 }
            Txt { text: Tr.t("The NVIDIA driver did not start"); font.weight: Font.DemiBold }
        }
        Para { text: ds.fallbackText() }
        Para { text: Tr.t("The computer uses the open driver (nouveau) now, so the screen keeps working.") }
        Para {
            visible: ds.pg !== null && !!ds.pg.fallback_detail
            color: Theme.textMuted; role: "small"
            text: ds.pg ? Tr.t("Details: %1").arg(ds.pg.fallback_detail || "") : ""
        }
        Para {
            visible: ds.pg !== null && !!ds.pg.snapshot
            color: Theme.textMuted
            text: ds.pg ? Tr.t("Snapshot %1 holds the system as it was before the install. Rolling back returns to it at the next start; your files in your home folder stay as they are.").arg(ds.pg.snapshot) : ""
        }
        Flow {
            Layout.fillWidth: true
            spacing: Theme.s2
            Btn {
                visible: ds.pg !== null && !!ds.pg.snapshot
                text: Tr.t("Roll back to the snapshot"); icon: "undo"; variant: "primary"; focusable: true; e2e: "drivers-rollback"
                enabled: ds.busy === "" && ds.proposal === null
                onClicked: ds.propose("drivers.rollback", {}, "rollback")
            }
            Btn {
                text: Tr.t("Remove the driver"); icon: "close"; variant: "outline"; focusable: true; e2e: "drivers-remove-fallback"
                enabled: ds.busy === "" && ds.proposal === null
                onClicked: ds.propose("drivers.remove", {}, "remove")
            }
        }
    }

    Para {
        visible: ds.st !== null && !!ds.st.held_kernel
        color: Theme.textMuted
        text: ds.st ? Tr.t("Kernel %1 waits for its signed NVIDIA module; the computer keeps starting the previous kernel until it is published.").arg(ds.st.held_kernel || "") : ""
    }

    // After an apply: the assistant's report, on demand.
    Btn {
        visible: ds.result !== ""
        text: ds.showResult ? Tr.t("Hide the assistant's report") : Tr.t("Show the assistant's report")
        icon: "list"; variant: "ghost"; focusable: true; e2e: "drivers-result"
        onClicked: ds.showResult = !ds.showResult
    }
    Para {
        visible: ds.showResult && ds.result !== ""
        role: "mono"; color: Theme.textMuted
        text: ds.result
    }

    Para {
        visible: ds.rec !== null && ds.rec.action !== "none" && ds.view !== "coming-soon"
        color: Theme.textMuted; role: "small"
        text: Tr.t("Packaged by OpenBasalt, not supported by NVIDIA. NVIDIA, GeForce and CUDA are trademarks of NVIDIA Corporation.")
    }

    // The confirmation sheet: what the assistant will run, then the
    // administrator's password (the shell's own dialog).
    Item {
        id: sheetHolder
        Layout.preferredWidth: 0
        Layout.preferredHeight: 0
        Item {
            id: sheet
            visible: ds.sheetOpen && ds.proposal !== null && ds.visible
            parent: ds.Window.window ? ds.Window.window.contentItem : sheetHolder
            anchors.fill: parent
            z: 1000
            focus: visible
            onVisibleChanged: if (visible) { showDetails = false; cancelBtn.forceActiveFocus(Qt.TabFocusReason); }
            Keys.onEscapePressed: ds.decide(false)
            property bool showDetails: false
            Rectangle { anchors.fill: parent; color: Theme.scrim }
            MouseArea { anchors.fill: parent; hoverEnabled: true }   // the page below takes no input
            Rectangle {
                anchors.centerIn: parent
                width: Math.min(620, parent.width - Theme.s4 * 2)
                height: Math.min(sheetCol.implicitHeight + Theme.s4 * 2, parent.height - Theme.s4 * 2)
                radius: Theme.radiusLg; color: Theme.surface; border.width: 1
                border.color: ds.pkind === "install" || ds.pkind === "mok" ? Theme.border : Theme.warning
                Accessible.role: Accessible.Dialog
                Accessible.name: ds.sheetTitle()
                Flickable {
                    anchors.fill: parent; anchors.margins: Theme.s4
                    contentHeight: sheetCol.implicitHeight
                    clip: true
                    ColumnLayout {
                        id: sheetCol
                        width: parent.width
                        spacing: Theme.s3
                        Txt { text: ds.sheetTitle(); role: "title" }
                        Para { text: ds.sheetText() }
                        Para { color: Theme.textMuted; role: "small"; text: Tr.t("This change needs an administrator's password.") }
                        Btn {
                            text: sheet.showDetails ? Tr.t("Hide details") : Tr.t("Details")
                            icon: "list"; variant: "ghost"; focusable: true; e2e: "drivers-sheet-details"
                            onClicked: sheet.showDetails = !sheet.showDetails
                        }
                        Para {
                            visible: sheet.showDetails
                            role: "mono"; color: Theme.textMuted
                            text: ds.proposal ? ds.proposal.report || "" : ""
                        }
                        Flow {
                            Layout.fillWidth: true
                            layoutDirection: Qt.RightToLeft
                            spacing: Theme.s2
                            Btn { text: ds.sheetVerb(); icon: "check"; variant: "primary"; focusable: true; e2e: "drivers-confirm"; onClicked: ds.decide(true) }
                            Btn { id: cancelBtn; text: Tr.t("Not now"); variant: "outline"; focusable: true; e2e: "drivers-cancel"; onClicked: ds.decide(false) }
                        }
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
    // A paragraph that wraps.
    component Para: Txt {
        Layout.fillWidth: true
        wrapMode: Text.Wrap
        elide: Text.ElideNone
    }
    // A line of a list.
    component Bullet: RowLayout {
        id: bullet
        property string text
        Layout.fillWidth: true
        spacing: Theme.s2
        Icon { name: "check"; color: Theme.textMuted; size: Theme.fontSize * 1.2; Layout.alignment: Qt.AlignTop }
        Txt { text: bullet.text; Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone }
    }
    // A numbered step.
    component Numbered: RowLayout {
        id: num
        property string text
        property int n: 1
        Layout.fillWidth: true
        spacing: Theme.s2
        Rectangle {
            Layout.alignment: Qt.AlignTop
            width: Theme.fontSize * 1.6; height: width; radius: width / 2; color: Theme.alpha(Theme.accent, 0.16)
            Txt { anchors.centerIn: parent; text: String(num.n); color: Theme.accent; font.weight: Font.DemiBold }
        }
        Txt { text: num.text; Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone }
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
