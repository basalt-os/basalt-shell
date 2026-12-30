package shell

// Settings as its own program (basalt-settings, docs/design.md "Settings,
// a program of its own"). The pages run in a Quickshell process that
// starts when Settings opens and ends when its window closes, in the
// SELinux domain basalt_settings_t. On the daemon's socket it takes the
// settings role: it may read what the pages show and make the person's
// own settings changes (theme, keyboard, displays, network, dock, voice),
// as the shell UI did when the pages lived there. It may not confirm
// anything: decisions on proposals, the system assistant's Apply, the
// approval gate, the network's secret answers and push to talk stay with
// the shell UI (basalt_shell_ui_t). Where a page needs one of those (an
// assistant proposal to apply, a model download the gate asks about), it
// asks the daemon, the daemon asks the shell UI, and the person confirms
// on the shell's own sheet (settings.confirm, settings.confirmed).

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/host"
	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// RoleSettings is the Settings program's role (see above).
const RoleSettings = "settings"

// DefaultSettingsTypes are the SELinux domains of the Settings program.
var DefaultSettingsTypes = []string{"basalt_settings_t"}

// SettingsProgram is the command that starts Settings (bin/basalt-settings),
// found in PATH; a variable for tests.
var SettingsProgram = "basalt-settings"

// SettingsAppID is the desktop entry (and dock pin) of Settings.
const SettingsAppID = "org.basalt.Settings"

// settingsEvents are the events the Settings program receives: what its
// pages show. Not proposals, the activity log, notifications, choices,
// agent activity, push to talk or the network's secret requests: those
// are the shell UI's.
var settingsEvents = map[string]bool{
	"desktop": true, "theme": true, "displays": true, "keyboard": true, "dock": true, "panel": true,
	"voice-settings": true, "models": true, "voices": true, "translator": true, "update": true, "network": true,
	"grants": true, "pointer": true, "bluetooth": true, "assistant-pending": true, "crash": true, "datetime": true, "idle": true,
}

// settingsExecActions are the typed actions the Settings program may run
// directly (execute): the appearance and windows pages' own controls.
var settingsExecActions = map[string]bool{
	"theme.set_tokens": true, "theme.switch": true, "theme.reset": true, "motion.set": true,
	"windows.arrange": true,
}

// settingsApp is the daemon's side of the Settings program.
type settingsApp struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
	// pid is the connected Settings program's process (0: not running).
	pid int
	// reqs are confirmations waiting for the person on the shell's sheet.
	reqs map[string]*settingsReq
	seq  int
	// gates are the approval gate's requests the Settings program may ask
	// the shell to approve: those the daemon made for its model downloads.
	gates map[string]string
	// recorder: Settings records a key shortcut (the shell's key bindings
	// tell it instead of running).
	recorder bool
	// page is the page Settings shows (the shell UI's surfaces, the lab).
	page string
	// finishing: confirmed requests still being applied when Settings went
	// away; their result is recorded when it comes.
	finishing map[string]*settingsReq
}

// settingsReq is one confirmation asked by the Settings program.
type settingsReq struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"` // assistant, gate
	Target  string    `json:"target"`
	Code    string    `json:"code,omitempty"`
	Summary string    `json:"summary"`
	Steps   []string  `json:"steps,omitempty"`
	Expires time.Time `json:"expires"`
	done    chan settingsAnswer
	seq     int
	// gone is closed when the Settings program that asked goes away.
	gone chan struct{}
	// applying: the person confirmed and the shell UI is applying it (its
	// result comes later, settingsConfirmed).
	applying bool
}

type settingsAnswer struct {
	Approve bool           `json:"approve"`
	Result  map[string]any `json:"result"`
}

// settingsConfirmWait is how long a confirmation asked by Settings waits
// for the person (an assistant apply may then still run, with its own
// password prompt, for as long as it takes).
var settingsConfirmWait = 10 * time.Minute

func (c *Core) settingsState() *settingsApp {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sapp == nil {
		c.sapp = &settingsApp{subs: map[chan Event]struct{}{}, reqs: map[string]*settingsReq{}, gates: map[string]string{}, finishing: map[string]*settingsReq{}}
	}
	return c.sapp
}

// subscribeSettings delivers the Settings program's events (settingsEvents
// and those sent to it alone) until cancel.
func (c *Core) subscribeSettings() (chan Event, func()) {
	sa := c.settingsState()
	ch := make(chan Event, 64)
	sa.mu.Lock()
	sa.subs[ch] = struct{}{}
	sa.mu.Unlock()
	return ch, func() {
		sa.mu.Lock()
		if _, ok := sa.subs[ch]; ok {
			delete(sa.subs, ch)
			close(ch)
		}
		sa.mu.Unlock()
	}
}

// sendSettings sends an event to the Settings program only.
func (c *Core) sendSettings(name string, data any) {
	sa := c.settingsState()
	sa.mu.Lock()
	defer sa.mu.Unlock()
	for ch := range sa.subs {
		select {
		case ch <- Event{Event: name, Data: data}:
		default:
		}
	}
}

// broadcastSettings passes a broadcast event on to the Settings program
// when its pages show it (called by Broadcast).
func (c *Core) broadcastSettings(name string, data any) {
	if !settingsEvents[name] {
		return
	}
	c.mu.Lock()
	sa := c.sapp
	c.mu.Unlock()
	if sa == nil {
		return
	}
	sa.mu.Lock()
	defer sa.mu.Unlock()
	for ch := range sa.subs {
		select {
		case ch <- Event{Event: name, Data: data}:
		default:
		}
	}
}

// SettingsPage is the page the running Settings shows ("" when closed or
// not told yet).
func (c *Core) SettingsPage() string {
	sa := c.settingsState()
	sa.mu.Lock()
	defer sa.mu.Unlock()
	if sa.pid == 0 {
		return ""
	}
	return sa.page
}

// SettingsOpen reports whether the Settings program is running (connected).
func (c *Core) SettingsOpen() bool {
	sa := c.settingsState()
	sa.mu.Lock()
	defer sa.mu.Unlock()
	return sa.pid != 0
}

// setSettingsPID records the connected Settings program (0: it went away)
// and tells the shell UI, which shows Settings as open in its own state
// (the Super+comma toggle). A Settings program that ends while it records
// a key shortcut stops the recording, and its confirmations still waiting
// on the shell's sheet are withdrawn.
func (c *Core) setSettingsPID(pid int) {
	sa := c.settingsState()
	sa.mu.Lock()
	sa.pid = pid
	sa.page = ""
	rec := sa.recorder
	var gone []*settingsReq
	if pid == 0 {
		sa.recorder = false
		for id, r := range sa.reqs {
			gone = append(gone, r)
			delete(sa.reqs, id)
			if r.applying {
				sa.finishing[id] = r
			}
		}
		sa.gates = map[string]string{}
	}
	sa.mu.Unlock()
	c.Broadcast("settings-app", map[string]any{"open": pid != 0})
	if pid == 0 && rec {
		c.Broadcast("settings-recorder", map[string]any{"on": false})
	}
	for _, r := range gone {
		close(r.gone)
		c.Broadcast("settings-confirm-done", map[string]any{"id": r.ID})
	}
	if pid != 0 {
		// Its window is about to map and take the keyboard.
		c.holdInput("Settings opened")
	}
}

// settingsConfirmPending reports a confirmation of Settings waiting on
// the shell's sheet (agent input waits for it, as for any request).
func (c *Core) settingsConfirmPending() bool {
	c.mu.Lock()
	sa := c.sapp
	c.mu.Unlock()
	if sa == nil {
		return false
	}
	sa.mu.Lock()
	defer sa.mu.Unlock()
	return len(sa.reqs) > 0
}

// SettingsConfirms are the confirmations Settings waits for, oldest
// first: a shell UI that (re)connects shows them again (its state).
func (c *Core) SettingsConfirms() []settingsReq {
	sa := c.settingsState()
	sa.mu.Lock()
	defer sa.mu.Unlock()
	out := make([]settingsReq, 0, len(sa.reqs))
	for _, r := range sa.reqs {
		cp := *r
		cp.done, cp.gone = nil, nil
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].seq < out[j].seq })
	return out
}

// settingsConfirmsFor: the confirmations of Settings for the shell UI,
// nothing for anyone else.
func (ss *session) settingsConfirmsFor() any {
	if ss.role != RoleUI {
		return nil
	}
	return ss.s.Core.SettingsConfirms()
}

// settingsRecording reports Settings recording a key shortcut.
func (c *Core) settingsRecording() bool {
	sa := c.settingsState()
	sa.mu.Lock()
	defer sa.mu.Unlock()
	return sa.recorder
}

// settingsPage records the page Settings shows and tells the shell UI.
func (c *Core) settingsPage(page string) error {
	if page == "" || !validPage(page) {
		return fmt.Errorf("unknown page %q", page)
	}
	sa := c.settingsState()
	sa.mu.Lock()
	open := sa.pid != 0
	sa.page = page
	sa.mu.Unlock()
	c.Broadcast("settings-app", map[string]any{"open": open, "page": page})
	return nil
}

// pages accepted by settings.launch (actions.go: every page of Settings).
func validPage(p string) bool { return p == "" || oneOf(p, pages...) }

// OpenSettings shows Settings on a page: the running program goes to it
// (and its window gets the focus), else the program starts, as a service
// of the user manager like any application (launch.go), never as a child
// of the daemon or of the shell UI (a restart of the shell would end it).
func (c *Core) OpenSettings(ctx context.Context, page string) error {
	if !validPage(page) {
		return fmt.Errorf("unknown page %q", page)
	}
	if c.SettingsOpen() {
		if page != "" {
			c.sendSettings("settings-page", map[string]any{"page": page})
		}
		c.holdInput("Settings is coming to the front")
		c.focusSettings(ctx)
		return nil
	}
	argv := []string{SettingsProgram}
	if page != "" {
		argv = append(argv, page)
	}
	if _, err := host.LookPath(SettingsProgram); err != nil {
		return errors.New(i18n.G("Settings (basalt-settings) is not installed"))
	}
	// Its window maps in a moment and takes the keyboard: agent input
	// waits (InputHold), and again once it connects (setSettingsPID).
	c.holdInput("Settings is opening")
	return c.Launch(ctx, SettingsAppID, argv)
}

// CloseSettings asks the Settings program to close its window (it ends).
func (c *Core) CloseSettings() {
	c.sendSettings("settings-close", map[string]any{})
}

// focusSettings gives the focus to the Settings program's window: the
// window of its process (a Wayland window cannot take the focus itself).
func (c *Core) focusSettings(ctx context.Context) {
	sa := c.settingsState()
	sa.mu.Lock()
	pid := sa.pid
	sa.mu.Unlock()
	if pid == 0 {
		return
	}
	wins, err := c.Comp.Windows(ctx)
	if err != nil {
		return
	}
	for _, w := range wins {
		if w.PID == pid {
			_ = c.Comp.Focus(ctx, w.ID)
			return
		}
	}
}

// settingsConfirm asks the person, on the shell UI's sheet, to confirm
// what the Settings program cannot: the system assistant's proposal id
// (with its code) or an approval gate request the daemon made for this
// program's model download. It waits for the decision, and for the shell
// UI's result of the apply, and returns that result.
func (c *Core) settingsConfirm(ctx context.Context, kind, target, code string) (map[string]any, error) {
	sa := c.settingsState()
	r := &settingsReq{Kind: kind, Target: target, Code: code, Expires: time.Now().Add(settingsConfirmWait), done: make(chan settingsAnswer, 1), gone: make(chan struct{})}
	switch kind {
	case "assistant":
		if c.Assistant == nil || !c.Assistant.Available() {
			return nil, errors.New("the system assistant is not installed")
		}
		// The sheet shows the assistant's own description of the
		// proposal, not a text from the Settings program, and the apply
		// uses the assistant's code for it.
		p, err := c.Assistant.Show(ctx, target)
		if err != nil {
			return nil, err
		}
		if p.ReportOnly {
			return nil, errors.New("nothing to apply")
		}
		r.Summary = p.TitleLocal
		if r.Summary == "" {
			r.Summary = p.Title
		}
		if err := c.checkMOK(p); err != nil {
			return nil, err
		}
		r.Steps = append(append(append([]string{}, p.Evidence...), driverSheetLines(p)...), snapshotSheetLines(p)...)
		if p.Code != "" {
			r.Code = p.Code
		}
	case "snapshot-keep":
		// Started read-only from the boot menu's snapshot: keep it. Not a
		// proposal (the store is read-only); the target must be the
		// snapshot this start really uses, and the texts are the daemon's.
		n, err := strconv.Atoi(target)
		if err != nil || n <= 0 || n != bootedSnapshot() {
			return nil, errors.New("this start does not use that snapshot from the boot menu")
		}
		r.Summary = i18n.G("Keep snapshot %d as the system", n)
		r.Steps = keepSheetLines(n)
	case "gate":
		sa.mu.Lock()
		what, ok := sa.gates[target]
		sa.mu.Unlock()
		if !ok {
			return nil, errors.New("not a request of Settings")
		}
		r.Summary = what
	default:
		return nil, errors.New("unknown confirmation")
	}
	if !c.hasSubscribers() {
		return nil, errors.New(i18n.G("The shell is not running: nothing was changed."))
	}
	sa.mu.Lock()
	if sa.pid == 0 {
		// Settings went away while its request was prepared.
		sa.mu.Unlock()
		return nil, errors.New("Settings is not running")
	}
	sa.seq++
	r.seq = sa.seq
	r.ID = "s-" + strconv.Itoa(sa.seq)
	sa.reqs[r.ID] = r
	sa.mu.Unlock()
	defer func() {
		sa.mu.Lock()
		delete(sa.reqs, r.ID)
		sa.mu.Unlock()
	}()
	_, _ = c.Audit.Append(actSettingsConfirm, "request", "settings", "Settings asks to confirm: "+r.Summary, map[string]any{"kind": kind, "target": target, "id": r.ID})
	c.Broadcast("settings-confirm", r)
	c.modalOpened()
	t := time.NewTimer(time.Until(r.Expires))
	defer t.Stop()
	isApplying := func() bool {
		sa.mu.Lock()
		defer sa.mu.Unlock()
		return r.applying
	}
	ended := func(why string) (map[string]any, error) {
		if isApplying() {
			// Confirmed and being applied by the shell UI: not withdrawn.
			// Its result is recorded when it ends (settingsConfirmed).
			_, _ = c.Audit.Append(actSettingsConfirm, "apply", "settings", why+" while the confirmed change was being applied; its result is recorded when it ends: "+r.Summary, map[string]any{"id": r.ID, "kind": kind})
			return nil, errors.New(why + ": the confirmed change is still being applied")
		}
		_, _ = c.Audit.Append(actSettingsConfirm, "expire", "settings", "Settings request withdrawn ("+why+"), nothing was changed: "+r.Summary, map[string]any{"id": r.ID, "kind": kind})
		c.Broadcast("settings-confirm-done", map[string]any{"id": r.ID})
		return nil, errors.New(why + ": nothing was changed")
	}
	for {
		select {
		case a := <-r.done:
			if !a.Approve {
				return map[string]any{"ok": false, "declined": true, "output": i18n.G("Declined: nothing was changed.")}, nil
			}
			if a.Result == nil {
				return map[string]any{"ok": false, "output": ""}, nil
			}
			return a.Result, nil
		case <-t.C:
			if isApplying() {
				continue // confirmed in time; the apply takes as long as it takes
			}
			c.Broadcast("settings-confirm-done", map[string]any{"id": r.ID})
			return map[string]any{"ok": false, "output": i18n.G("Not confirmed in time: nothing was changed.")}, nil
		case <-r.gone:
			return ended("Settings closed")
		case <-ctx.Done():
			sa.mu.Lock()
			if r.applying {
				sa.finishing[r.ID] = r
			}
			sa.mu.Unlock()
			return ended("Settings' connection ended")
		}
	}
}

// settingsConfirmed is the shell UI's answer to a confirmation of the
// Settings program: declined, or confirmed with the result of what the
// shell UI then ran (the assistant's apply, the gate's approval).
// dismissRetries are the waits before each try to close a declined
// proposal (variable for tests).
var dismissRetries = []time.Duration{0, 2 * time.Second, 10 * time.Second}

func (c *Core) settingsConfirmed(id string, approve bool, result map[string]any) error {
	return c.settingsAnswered(id, approve, false, result)
}

// settingsAnswered: the shell UI's answer. applying (with approve): the
// person confirmed and the shell UI starts applying it; the result
// follows in a second answer. A result for a request whose Settings went
// away meanwhile is recorded as it is.
func (c *Core) settingsAnswered(id string, approve, applying bool, result map[string]any) error {
	sa := c.settingsState()
	sa.mu.Lock()
	r, ok := sa.reqs[id]
	late := false
	if !ok {
		if r, ok = sa.finishing[id]; ok && !applying {
			delete(sa.finishing, id)
			late = true
		}
	}
	if ok && applying && approve {
		r.applying = true
	}
	sa.mu.Unlock()
	if !ok {
		return errors.New("no such request")
	}
	if applying && approve {
		_, _ = c.Audit.Append(actSettingsConfirm, "confirm", "ui", "Settings request confirmed, being applied: "+r.Summary, map[string]any{"id": id, "kind": r.Kind})
		return nil
	}
	if late {
		okRes, _ := result["ok"].(bool)
		_, _ = c.Audit.Append(actSettingsConfirm, "apply", "ui", "Settings request applied after Settings closed: "+r.Summary, map[string]any{"id": id, "kind": r.Kind, "ok": okRes})
		c.Broadcast("settings-confirm-done", map[string]any{"id": id})
		return nil
	}
	verb := "decline"
	if approve {
		verb = "confirm"
		if r.applying {
			verb = "apply"
		}
	}
	data := map[string]any{"id": id, "kind": r.Kind}
	if approve {
		okRes, _ := result["ok"].(bool)
		data["ok"] = okRes
	}
	_, _ = c.Audit.Append(actSettingsConfirm, verb, "ui", "Settings request: "+r.Summary, data)
	if !approve && r.Kind == "assistant" && c.Assistant != nil && c.Assistant.Available() {
		// Declined: the stored proposal is closed, never applied later.
		// A failure is tried again (the helper may be busy); a proposal that
		// still cannot be closed is said in the audit log, and it expires on
		// its own (the assistant's guard refuses it after its "until").
		go func(id string) {
			var err error
			for i, wait := range dismissRetries {
				time.Sleep(wait)
				ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				err = c.Assistant.Dismiss(ctx, id)
				cancel()
				if err == nil {
					_, _ = c.Audit.Append(actAssistant, "ignore", "ui", "declined in Settings: proposal closed",
						map[string]any{"assistant_proposal": id, "tries": i + 1})
					return
				}
			}
			_, _ = c.Audit.Append(actAssistant, "ignore", "ui", "declined in Settings: the proposal could not be closed; it expires on its own",
				map[string]any{"assistant_proposal": id, "error": err.Error(), "tries": len(dismissRetries)})
		}(r.Target)
	}
	select {
	case r.done <- settingsAnswer{Approve: approve, Result: result}:
	default:
	}
	c.Broadcast("settings-confirm-done", map[string]any{"id": id})
	return nil
}

// noteSettingsGate records an approval gate request the daemon made for
// the Settings program (a model download): the program may then ask the
// shell to approve exactly that request, with this description.
func (c *Core) noteSettingsGate(id, what string) {
	if id == "" {
		return
	}
	sa := c.settingsState()
	sa.mu.Lock()
	sa.gates[id] = what
	sa.mu.Unlock()
}

// settingsRecorder: Settings starts or stops recording a key shortcut.
// The shell UI's key bindings then tell the page which key was pressed
// (settings-recorded) instead of running their action.
func (c *Core) settingsRecorder(on bool) {
	sa := c.settingsState()
	sa.mu.Lock()
	sa.recorder = on
	sa.mu.Unlock()
	c.Broadcast("settings-recorder", map[string]any{"on": on})
}
