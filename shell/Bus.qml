pragma Singleton

import QtQuick
import Quickshell
import Quickshell.Io
import "build.js" as Build
import "shellupdate.js" as SU

// Connection to the basalt-shell daemon (newline-delimited JSON over a
// Unix socket). The UI takes the "ui" role: it receives events (desktop,
// theme, proposals, activity) and is the only client allowed to confirm
// proposals or act directly. In Settings (App.settings) the same QML takes
// the "settings" role: the events its pages show and the person's own
// settings changes; what needs a confirmation goes to the shell UI's
// sheet through the daemon (settings.confirm).
Singleton {
    id: bus

    property bool connected: false
    property bool ready: false
    // The role the daemon gave this connection ("ui", "settings"; "agent"
    // when it refused the one asked for).
    property string role: ""
    property var desktop: ({ compositor: "", windows: [], workspaces: [], outputs: [], caps: {} })
    property var themeState: null
    property var tokens: themeState ? themeState.tokens : ({})
    property var pending: []          // shell proposals waiting for a decision
    property var activity: []         // audit records, newest last
    property var actions: []
    property bool assistantAvailable: false
    property bool translatorAvailable: false
    property var assistantPending: []
    // Problem reports waiting for an answer, and whether the notice is on
    // (crashes.go: {enabled, reports}).
    property var crash: ({ enabled: true, reports: [] })
    property string version: ""
    property var control: null        // an agent's control session, or null
    property var uiCheck: null        // how the daemon recognizes this UI (selinux, exe)
    property var agentIO: ({})        // last-resort capabilities (screen capture, input)
    property var lastAgentActivity: null
    property var voice: ({ state: "idle", enabled: false })   // push to talk state
    property var grants: []           // scopes the person gave the read-only skills
    // Model downloads (zero setup): offers waiting for Download or Not
    // now, and the downloads the person agreed to.
    property var models: ({ offers: [], jobs: [], ask: "person" })
    // The person's catalog voice downloads (voices.add): their progress.
    property var voices: ({ jobs: [] })
    property bool skillsAvailable: false
    // The approval gate (basalt-gate): present, which paths it decides.
    // Where it decides, this UI sends the person's decisions to it
    // (GateBus), and the daemon runs what the gate allowed.
    property var gate: ({ present: false, enforce: [] })
    // Referencing the gate connection creates it (singletons are lazy):
    // it must be connected before the person decides.
    // Settings never talks to the gate (it is not one of its deciders).
    readonly property bool gateReady: App.settings ? false : GateBus.ready
    // The UI's language is the session's (uiCatalog translates it, see
    // Tr.qml); the voice and the answers follow the person's own
    // settings (Settings, Voice and assistant).
    property string uiLang: "en"
    property var uiCatalog: ({})
    // The panel's keyboard layout indicator: the labels of the layouts in
    // use ("BR", "US") and the active one (keyboard.indicator).
    property var keyboard: ({ labels: [], current: 0, live: false, names: [] })
    // The dock (Dock.qml): settings, pins and items, from the daemon.
    // The window grid's hint while a keypad sequence goes on (GridOverlay.qml).
    property var grid: ({ active: false })
    // Where the panel shows (panel.state: outputs, the person's choice and
    // the displays to choose from, with their names).
    property var panel: ({ display: "", outputs: [], choices: [], fallback: false })
    // The shell was upgraded under the running session, or this UI and
    // the daemon come from different packages (shellupdate.js): the
    // update notice asks for a restart (basalt-shell-ui restart).
    property var update: null
    // The plan an agent's request runs now (AgentFrame.qml: its step and a
    // Stop button), or null.
    property var runningPlan: null
    property bool unknownOpSeen: false
    readonly property string uiVersion: Build.version
    readonly property bool restartNeeded: SU.pending(uiVersion, version, update, unknownOpSeen)
    // The one message for a UI newer than its daemon, in place of the
    // daemon's raw "unknown op" error.
    readonly property string restartMessage: Tr.t("Basalt shell was updated. Restart the shell to finish.")
    property var dock: ({ visibility: "off", position: "bottom", icon_size: 48, display: "", items: [], pins: [], frequent: [] })
    // The touchpad (quick settings' tile): whether there is one and
    // whether it is on (pointer.status, the "pointer" event).
    property var pointer: ({ touchpad: false, touchpad_on: false })

    signal notify(var data)           // notification.show from an agent
    signal openRequested(string surface, string page)
    signal askRequested()             // an app's question for the command bar (Ui.commandAsk)
    signal proposalChanged(var proposal)
    signal chooseRequested(var req)
    signal chooseDone(string id)
    signal agentActivity(var data)    // a screenshot or an input step by an agent
    signal voiceResult(var data)      // the answer to a spoken request
    signal voiceSettings(var data)    // the person's voice and assistant settings changed
    signal displaysChanged(var data)  // Settings, Displays: a change applied, kept or reverted, a monitor connected
    signal event(string name, var data) // every event, for singletons that follow one (Net.qml)

    property int _next: 1
    property var _callbacks: ({})

    readonly property string socketPath: {
        const p = Quickshell.env("BASALT_SHELL_SOCKET");
        if (p) return p;
        return Quickshell.env("XDG_RUNTIME_DIR") + "/basalt-shell/shell.sock";
    }

    function call(op, args, cb) {
        if (!bus.sock || !bus.sock.connected) {
            if (cb) cb(false, "not connected to basalt-shell");
            return;
        }
        const id = bus._next++;
        // An older daemon than this UI does not know the operation: ask
        // for a restart instead of showing its raw error.
        bus._callbacks[id] = (ok, res) => {
            if (!ok && SU.unknownOp(res)) {
                console.warn("basalt-shell:", res, "(the daemon is older than the UI)");
                bus.unknownOpSeen = true;
                res = bus.restartMessage;
            }
            if (cb) cb(ok, res);
        };
        bus.sock.write(JSON.stringify({ id: id, op: op, args: args || {} }) + "\n");
        bus.sock.flush();
    }

    // The daemon went away (a restart, a crash its user unit brings back):
    // the calls it had not answered never will be. Their callers hear so
    // at once, or a surface waiting on an answer (the screenshot tool
    // between Print and its frozen frame) would wait forever.
    function _failPending() {
        const cbs = bus._callbacks;
        bus._callbacks = ({});
        for (const k of Object.keys(cbs)) {
            try { cbs[k](false, Tr.t("The shell's daemon restarted. Try again.")); } catch (e) { console.warn("basalt-shell:", e); }
        }
    }

    // Direct actions started by the person in the UI (no proposal).
    function execute(calls, cb) { call("execute", { calls: calls }, cb); }
    function act(action, args, cb) { execute([{ action: action, args: args || {} }], cb); }
    function _proposal(id) {
        for (const p of bus.pending) if (p.id === id) return p;
        return null;
    }
    // A proposal the approval gate decides: the decision goes to the gate
    // from this UI (the desktop decider), then the daemon's final state
    // comes back (it runs what the gate allowed).
    function _gateDecide(p, approve, remember, cb) {
        GateBus.decide(p.gate.id, approve, remember, (ok, res) => {
            if (!ok) { if (cb) cb(false, res); return; }
            call("wait", { id: p.id, wait: 120 }, cb);
        });
    }
    function decide(id, approve, cb) {
        const p = bus._proposal(id);
        if (p && p.settings) { bus._settingsDecide(p, approve, cb); return; }
        // At the gate the request's preview carries a plan's hash, and the
        // daemon's claim must match it.
        if (p && p.gate_mode === "enforce" && p.gate && p.gate.id) { bus._gateDecide(p, approve, false, cb); return; }
        // A plan is approved with the hash of what the sheet showed.
        call("decide", { id: id, approve: approve, plan_hash: p && p.plan_hash ? p.plan_hash : "" }, cb);
    }
    // "Approve and remember": only where the gate offers it (a rule that
    // asks once and then remembers).
    function decideRemember(id, cb) {
        const p = bus._proposal(id);
        if (p && p.settings) { bus._settingsDecide(p, true, cb); return; }
        // Never for a plan: it always needs the person's own decision.
        if (p && !p.plan && p.gate && p.gate.id && p.gate.remember) bus._gateDecide(p, true, true, cb);
        else decide(id, true, cb);
    }
    // Confirm with the person's edits of the editable fields (an e-mail
    // draft's text). Where the gate decides, the edited draft becomes the
    // request first, so the approval covers exactly what is sent.
    function decideEdited(id, edits, cb) {
        const p = bus._proposal(id);
        if (p && p.gate_mode === "enforce") {
            call("edit", { id: id, edits: edits }, (ok, np) => {
                if (!ok || !np.gate || !np.gate.id) { if (cb) cb(false, ok ? Tr.t("The edited draft could not be sent for approval.") : np); return; }
                bus._gateDecide(np, true, false, cb);
            });
            return;
        }
        call("decide", { id: id, approve: true, edits: edits }, cb);
    }
    // A confirmation Settings asked for (settings.confirm), shown on the
    // confirmation sheet like an agent's request. The shell UI runs what
    // the person confirmed (the assistant's apply, the gate's approval)
    // and the daemon passes the result back to Settings.
    function _settingsRequest(r) {
        const steps = [r.summary].concat(r.steps || []).filter(x => !!x);
        return { id: "settings:" + r.id, status: "pending", origin: "settings", from: Tr.t("Settings"),
                 steps: steps, calls: [], expires: r.expires, settings: r };
    }
    function _settingsDecide(p, approve, cb) {
        const r = p.settings;
        // Off the sheet at once: an apply may take minutes.
        bus.pending = bus.pending.filter(x => x.id !== p.id);
        const answer = (yes, result) => call("settings.confirmed", { id: r.id, approve: yes, result: result || null }, cb || (() => {}));
        if (!approve) { answer(false, null); return; }
        // Confirmed: the daemon records that it is being applied (Settings
        // may close meanwhile; the result is recorded when it comes).
        call("settings.confirmed", { id: r.id, approve: true, applying: true }, () => {});
        if (r.kind === "assistant") {
            bus.assistantApply(r.target, r.code, (ok, res) => answer(true, ok ? res : { ok: false, output: String(res) }));
        } else if (r.kind === "snapshot-keep") {
            // Started from a snapshot of the boot menu: keep it (the
            // daemon checks it is this start's snapshot; polkit asks).
            call("snapshots.keep", { snapshot: Number(r.target) }, (ok, res) => answer(true, ok ? res : { ok: false, output: String(res) }));
        } else if (r.kind === "gate") {
            GateBus.decide(r.target, true, false, (ok, res) => answer(true, ok ? { ok: true } : { ok: false, output: String(res) }));
        } else {
            answer(false, null);
        }
    }

    // The dictation shown on the voice card: type it, or drop it.
    function dictationDecide(approve) {
        const id = bus.voice ? bus.voice.proposal : "";
        if (id) bus.decide(id, approve, null);
    }
    // The dictation waiting on the card goes to the assistant instead (the
    // same words, nothing typed).
    function dictationAskInstead() {
        if (bus.voice && bus.voice.proposal) call("voice.ask", {});
    }
    // Apply a system assistant proposal the person accepted. Where the gate
    // decides those (path "apply"), the proposal is queued there, this UI
    // approves it (an administrator's password, through polkit) and the
    // gate's executor applies it; else the assistant's own confirmation
    // (pkexec, the code) as before. cb(ok, { ok, output }).
    function assistantApply(id, code, cb) {
        if (App.settings) {
            // Settings asks; the person confirms on the shell's sheet,
            // where the shell UI applies it as below. cb(ok, { ok, output }).
            call("settings.confirm", { kind: "assistant", id: id, code: code || "" }, cb);
            return;
        }
        if (!GateBus.enforced("apply") || !GateBus.connected) {
            call("assistant.apply", { id: id, code: code }, cb);
            return;
        }
        call("assistant.submit", { id: id }, (ok, s) => {
            if (!ok) { cb(false, s); return; }
            const follow = () => GateBus.follow(s.id, (fok, v) => {
                const good = fok && typeof v === "object" && String(v.result).indexOf("exit code 0") === 0;
                cb(true, { ok: good, output: fok ? (v.result || "") : String(v), gate: s.id });
            });
            if (s.decision === "refused") { cb(true, { ok: false, output: Tr.t("Refused: %1").arg(s.reason) }); return; }
            if (s.decision === "allowed") { follow(); return; }
            GateBus.decide(s.id, true, false, (dok, r) => {
                if (!dok) { cb(true, { ok: false, output: String(r) }); return; }
                follow();
            });
        });
    }
    function ask(text, cb) { call("ask", { text: text }, cb); }
    // Push to talk: only this UI may open the microphone. The daemon
    // decides what a press means (open, or close in "press to start and
    // stop"); latch says no release will follow (niri's key binding).
    function voicePress(latch) { call("voice.press", { commandbar: Ui.commandBar, latch: !!latch }, (ok, res) => { if (!ok) bus.voice = { state: "error", error: res, enabled: bus.voice.enabled }; }); }
    function voiceRelease() { call("voice.release", {}); }
    function voiceCancel() { call("voice.cancel", {}); }
    // The person's voice and assistant settings: the whole settings with
    // one change, through voice.settings.set (shell UI only; the daemon
    // checks it against the administrator's policy). The Settings page
    // and the quick settings tile both save through here.
    function saveVoiceSettings(prefs, change, cb) {
        const p = Object.assign({}, prefs, change);
        p.voices = Object.assign({}, prefs.voices || {}, change.voices || {});
        call("voice.settings.set", p, cb);
    }
    // The next keyboard layout (the panel's indicator).
    function switchLayout() {
        call("keyboard.switch", {}, (ok, res) => { if (ok && res) bus.keyboard = res; });
    }
    // The dock: what a click does is the daemon's (dock.activate); these
    // answer with the new dock state.
    function dockCall(op, args, cb) {
        call(op, args || {}, (ok, res) => {
            if (ok && res && res.items) bus.dock = res;
            if (!ok) console.warn("basalt-shell:", op, res);
            if (cb) cb(ok, res);
        });
    }
    function revokeGrant(id) { call("grant.revoke", { id: id || "" }); }
    // Model downloads: only this UI agrees to one (models.download) or
    // removes a model; the daemon refuses them from anyone else.
    // Where the approval gate decides model downloads, the daemon answers
    // with the request: the person's Download is the approval, sent from
    // here; the download then starts (the models state shows it).
    function _modelsGate(cb) {
        return (ok, res) => {
            if (ok && res && res.gate && res.gate.decision === "asked" && App.settings) {
                // Settings cannot approve at the gate: the shell's sheet asks.
                call("settings.confirm", { kind: "gate", id: res.gate.id }, (cok, r) => {
                    const good = cok && r && r.ok;
                    if (cb) cb(good, good ? res : (cok ? (r.output || Tr.t("Nothing was changed.")) : r));
                });
                return;
            }
            if (ok && res && res.gate && res.gate.decision === "asked") {
                GateBus.decide(res.gate.id, true, false, (dok, r) => { if (cb) cb(dok, dok ? res : r); });
                return;
            }
            if (cb) cb(ok, res);
        };
    }
    function modelsDownload(id, cb) { call("models.download", { id: id }, bus._modelsGate(cb)); }
    function modelsStart(kind, target, cb) { call("models.download", { kind: kind, target: target }, bus._modelsGate(cb)); }
    function modelsDismiss(id) { call("models.dismiss", { id: id }); }
    function modelsRetry(id) { call("models.retry", { id: id }); }
    function modelsCancel(id) { call("models.cancel", { id: id }); }
    function modelsRemove(kind, name, cb) { call("models.remove", { kind: kind, target: name }, cb); }
    // The person's voices (Settings, Voice): a catalog voice for them only
    // (after the license sheet; the gate asks where it decides models), a
    // voice file they have, removing one they added, a test sentence.
    function voicesAdd(key, cb) { call("voices.add", { key: key }, bus._modelsGate(cb)); }
    function voicesCancel(key, cb) { call("voices.cancel", { key: key }, cb); }
    function voicesImport(path, cb) { call("voices.import", { path: path }, cb); }
    function voicesRemove(name, cb) { call("voices.remove", { name: name }, cb); }
    function voicesTest(name, cb) { call("voices.test", { name: name }, cb); }
    function setTokens(obj) { act("theme.set_tokens", { tokens: obj }); }
    function setToken(key, value) { const t = {}; t[key] = value; setTokens(t); }
    // Whether the person overrides a token (colors: in the current mode).
    function overridden(key) {
        const s = themeState ? themeState.settings : null;
        if (!s) return false;
        const o = s.overrides || {}, l = s.light || {}, d = s.dark || {};
        return key in o || (s.mode === "dark" ? key in d : key in l);
    }

    function refreshAssistant() {
        if (!assistantAvailable) return;
        call("assistant.pending", {}, (ok, res) => {
            if (ok && Array.isArray(res)) bus.assistantPending = res;
        });
    }

    function _upsertPending(p) {
        let list = bus.pending.filter(x => x.id !== p.id);
        if (p.status === "pending") list.push(p);
        bus.pending = list;
        bus.proposalChanged(p);
    }

    function _handle(line) {
        let m;
        try { m = JSON.parse(line); } catch (e) { console.warn("basalt-shell: bad message", e); return; }
        if (m.event !== undefined) {
            bus.event(m.event, m.data);
            switch (m.event) {
            case "desktop": bus.desktop = m.data; break;
            case "theme": bus.themeState = m.data; break;
            case "proposal":
                bus._upsertPending(m.data);
                // A plan running now: the banner with its step and Stop.
                if (m.data.plan && m.data.status === "running") bus.runningPlan = m.data;
                else if (bus.runningPlan && bus.runningPlan.id === m.data.id) bus.runningPlan = null;
                break;
            case "activity": {
                let a = bus.activity.slice();
                a.push(m.data);
                if (a.length > 200) a = a.slice(a.length - 200);
                bus.activity = a;
                break;
            }
            case "notify": bus.notify(m.data); break;
            case "assistant-pending": if (Array.isArray(m.data)) bus.assistantPending = m.data; break;
            case "crash": if (m.data) bus.crash = m.data; break;
            case "window-menu": if (m.data && !App.settings) Ui.openWindowMenu(m.data.window, m.data.x, m.data.y); break;
            case "ui": bus.openRequested(m.data.open || "", m.data.page || ""); break;
            case "ask":
                // An app asks: open the command bar with its question (no
                // confirmation: opening the bar changes nothing).
                Ui.commandAsk = m.data;
                Ui.commandText = m.data.text || "";
                Ui.focusVisible = true;
                if (Ui.commandBar) bus.askRequested(); else Ui.open("commandbar", "");
                break;
            case "choose": bus.chooseRequested(m.data); break;
            case "choice-done": bus.chooseDone(m.data.id); break;
            case "control": bus.control = m.data; break;
            case "agent-activity": bus.lastAgentActivity = m.data; bus.agentActivity(m.data); break;
            case "voice": bus.voice = m.data; break;
            case "voice-result": bus.voiceResult(m.data); break;
            case "grants": bus.grants = m.data || []; break;
            case "voice-settings": bus.voiceSettings(m.data); break;
            case "displays": bus.displaysChanged(m.data); break;
            case "models": bus.models = m.data || ({ offers: [], jobs: [], ask: "person" }); break;
            case "voices": bus.voices = m.data || ({ jobs: [] }); break;
            case "translator": bus.translatorAvailable = !!(m.data && m.data.available); break;
            case "keyboard": bus.keyboard = m.data || ({ labels: [], current: 0, live: false, names: [] }); break;
            case "dock": if (m.data) bus.dock = m.data; break;
            case "grid": bus.grid = m.data || ({ active: false }); break;
            case "panel": if (m.data) bus.panel = m.data; break;
            case "pointer": if (m.data) bus.pointer = { touchpad: m.data.touchpads > 0, touchpad_on: m.data.touchpad_on === true }; break;
            case "update": bus.update = m.data || null; break;
            // The shell UI: whether Settings runs, its confirmations, and
            // a shortcut it records (the key bindings tell it the key).
            case "settings-app":
                if (App.settings) break;
                Ui.settings = !!(m.data && m.data.open);
                if (m.data && m.data.page) Ui.settingsPage = m.data.page;
                break;
            case "settings-confirm": if (!App.settings) bus._upsertPending(bus._settingsRequest(m.data)); break;
            case "settings-confirm-done":
                bus.pending = bus.pending.filter(x => x.id !== "settings:" + m.data.id);
                break;
            case "settings-recorder":
                if (App.settings) break;
                Ui.keyRecorder = m.data && m.data.on ? (what => bus.call("ui.relay", { kind: "recorded", key: what })) : null;
                break;
            // Settings: the page to show, close, a key a binding saw.
            case "settings-page": Ui.settingsPage = m.data.page || Ui.settingsPage; Ui.focusVisible = true; break;
            case "settings-close": Qt.quit(); break;
            case "settings-recorded": if (Ui.keyRecorder) Ui.keyRecorder(m.data.key); break;
            }
            return;
        }
        const cb = bus._callbacks[m.id];
        if (cb) {
            delete bus._callbacks[m.id];
            cb(m.ok, m.ok ? m.result : m.error);
        }
    }

    function _onConnected() {
        bus.unknownOpSeen = false;
        call("hello", { role: App.settings ? "settings" : "ui", client: App.settings ? "basalt-settings" : "quickshell", version: bus.uiVersion }, (ok, res) => {
            bus.role = ok && res ? (res.role || "") : "agent";
            // Settings tells the (maybe restarted) daemon and shell UI
            // which page it shows.
            if (ok && App.settings) call("settings.relay", { kind: "page", page: Ui.settingsPage });
            if (!ok) {
                // Without the ui role the shell cannot confirm anything:
                // reconnect and ask again in a moment.
                console.warn("basalt-shell: hello refused:", res);
                helloRetry.start();
            }
        });
        call("state", {}, (ok, s) => {
            if (!ok) return;
            bus.desktop = s.desktop;
            bus.themeState = s.theme;
            bus.pending = s.pending || [];
            bus.activity = s.activity || [];
            bus.actions = s.actions || [];
            bus.assistantAvailable = s.assistant;
            bus.translatorAvailable = s.translator;
            bus.version = s.version;
            bus.control = s.control || null;
            bus.uiCheck = s.ui_check || null;
            bus.agentIO = s.agent_io || ({});
            bus.voice = s.voice || ({ state: "idle", enabled: false });
            bus.grants = s.grants || [];
            bus.models = s.models || ({ offers: [], jobs: [], ask: "person" });
            bus.skillsAvailable = !!s.skills;
            bus.uiLang = s.ui_lang || "en";
            bus.uiCatalog = s.ui_catalog || ({});
            bus.gate = s.gate || ({ present: false, enforce: [] });
            bus.keyboard = s.keyboard || ({ labels: [], current: 0, live: false, names: [] });
            if (s.dock) bus.dock = s.dock;
            if (s.pointer) bus.pointer = s.pointer;
            bus.panel = s.panel || ({ display: "", outputs: [], choices: [], fallback: false });
            bus.update = s.update || null;
            bus.runningPlan = s.running_plan || null;
            if (!App.settings) {
                Ui.settings = !!s.settings_open;
                if (s.settings_page) Ui.settingsPage = s.settings_page;
            }
            bus.ready = true;
            bus.refreshAssistant();
            if (App.settings) return;
            // Connect to the approval gate now, not on the first decision.
            GateBus.ensure();
            // What Settings still waits for the person to confirm (this UI
            // restarted while it was on the sheet), and a key shortcut it
            // records.
            for (const r of (s.settings_confirms || [])) bus._upsertPending(bus._settingsRequest(r));
            Ui.keyRecorder = s.settings_recorder ? (what => bus.call("ui.relay", { kind: "recorded", key: what })) : null;
            bus.reportUi();
        });
    }

    // The connection to the daemon. A new Socket object for every attempt:
    // Quickshell's Socket did not try again after a connection the daemon
    // refused (it was not listening yet: its user unit restarts it two
    // seconds after a crash), so the UI stayed without its daemon.
    property var sock: null
    property int _sockGen: 0
    Component {
        id: sockComp
        Socket {
            id: s
            // Which attempt this is: it may connect before createObject
            // returns, so it is matched by number, not by bus.sock.
            property int gen: 0
            path: bus.socketPath
            connected: true
            onConnectedChanged: {
                if (s.gen !== bus._sockGen) return;     // an old attempt going away
                bus.sock = s;
                bus.connected = connected;
                if (connected) bus._onConnected();
                else bus._failPending();
            }
            parser: SplitParser {
                onRead: data => { if (s.gen === bus._sockGen) bus._handle(data); }
            }
        }
    }
    function _reconnect() {
        const old = bus.sock;
        bus._sockGen++;
        const s = sockComp.createObject(bus, { gen: bus._sockGen });
        if (s && s.gen === bus._sockGen) bus.sock = s;
        if (old && old !== s) old.destroy();
    }
    Component.onCompleted: _reconnect()

    // The daemon refuses agent input while the person has a dialog open,
    // and push to talk and agent input while the screen is locked.
    Connections {
        target: Ui
        enabled: !App.settings
        function onModalChanged() { bus.reportUi(); }
        function onConfirmActiveChanged() { bus.reportUi(); }
        function onDialogModalChanged() { bus.reportUi(); }
        function onKeyboardSurfaceChanged() { bus.reportUi(); }
        function onLockedChanged() { bus.reportUi(); }
    }
    // The confirmation sheet apart from the other dialogs (ui.state).
    function reportUi() {
        bus.call("ui.state", { modal: Ui.modal, locked: Ui.locked, sheet: Ui.confirmActive, dialog: Ui.dialogModal, surface: Ui.keyboardSurface });
    }

    function stopControl() { call("control.stop", {}); }

    Timer { id: helloRetry; interval: 3000; onTriggered: bus._reconnect() }

    // Reconnect when the daemon restarts (basalt-shell-ui restart, or a
    // crash its user unit brings back): a new attempt every 1.5 s while
    // there is no connection.
    Timer {
        interval: 1500
        running: true
        repeat: true
        onTriggered: if (!bus.sock || !bus.sock.connected) bus._reconnect()
    }

    // The gate may be installed, started or reconfigured while the shell runs.
    function refreshGate() {
        bus.call("gate", {}, (ok, g) => { if (ok && JSON.stringify(g) !== JSON.stringify(bus.gate)) bus.gate = g; });
    }
    Timer {
        interval: 30000
        running: bus.connected
        repeat: true
        onTriggered: bus.refreshGate()
    }

    // An auto-hiding dock needs to know where windows are, and sway sends
    // no event when a floating window is dragged or resized: while one
    // hides, the desktop state is asked for again (the daemon sends it
    // when it changed).
    Timer {
        interval: 800
        running: !App.settings && bus.connected && bus.dock.visibility === "autohide"
        repeat: true
        onTriggered: bus.call("desktop", {})
    }

    // No timer for the assistant's pending list: the daemon watches it
    // and sends "assistant-pending" when it changes (assistantwatch.go).
}
