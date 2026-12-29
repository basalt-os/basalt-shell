package shell

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/assistant"
)

// settingsWriteOps are the ops the Settings program may run that change
// something, with what they do right after agent input: refused, or why
// not (they take power away, change nothing, or what they start is
// refused later on its own).
var settingsWriteOps = map[string]string{
	"execute":            "refused",
	"theme.save_as":      "refused",
	"reload":             "refused",
	"dock.set":           "refused",
	"panel.set":          "refused",
	"pointer.set":        "refused",
	"pointer.touchpad":   "refused",
	"keyboard.set":       "refused",
	"keyboard.system":    "refused",
	"displays.apply":     "refused",
	"displays.main":      "refused",
	"displays.keep":      "refused",
	"displays.revert":    "takes a pending display change back (only safer)",
	"voice.settings.set": "refused",
	"shortcuts.set":      "refused",
	"models.download":    "refused",
	"models.remove":      "refused",
	"models.retry":       "refused",
	"models.dismiss":     "declines an offer (nothing starts)",
	"models.cancel":      "stops a download (takes power away)",
	"voices.add":         "refused",
	"voices.import":      "refused",
	"voices.remove":      "refused",
	"voices.test":        "speaks a fixed sentence with an installed voice (changes nothing)",
	"voices.cancel":      "stops a download (takes power away)",
	"drivers.mok":        "refused",
	"drivers.propose":    "refused",
	"drivers.rollback":   "refused",
	"drivers.remove":     "refused",
	"updates.check":      "refused",
	"updates.propose":    "refused",
	"updates.rollback":   "refused",
	"channels.propose":   "refused",
	"fallback.propose":   "refused",
	"network.connect":    "refused", "network.disconnect": "refused", "network.forget": "refused",
	"network.autoconnect": "refused", "network.wifi.connect": "refused", "network.wifi.radio": "refused",
	"network.airplane": "refused", "network.import": "refused",
	"network.wifi.scan": "a scan changes nothing",
	"network.settings":  "opens the network settings program, where the person acts",
	"bluetooth.power":   "refused", "bluetooth.discoverable": "refused", "bluetooth.pair": "refused",
	"bluetooth.connect": "refused", "bluetooth.disconnect": "refused", "bluetooth.forget": "refused",
	"bluetooth.trust": "refused", "bluetooth.untrust": "refused", "bluetooth.cancel": "refused",
	"bluetooth.scan": "a scan changes nothing",
	"datetime.ntp":   "refused", "datetime.timezone": "refused", "datetime.time": "refused",
	"idle.set":         "refused",
	"settings.confirm": "asks the person on the shell's sheet, whose decision is refused right after agent input",
	"settings.relay":   "tells the shell UI the page, the shortcut recorder (key bindings then do nothing) or opens the restart countdown (the restart is refused right after agent input)",
	"settings.focus":   "brings Settings' own window to the front",
	"crash.report":     "refused", "crash.save": "refused", "crash.later": "refused", "crash.never": "refused",
	"crash.link": "refused", "crash.settings": "refused",
}

// Every write op of the Settings role is refused right after agent
// input, or the table says why not.
func TestSettingsWritesAfterAgentInput(t *testing.T) {
	c, _, _ := newCore(t)
	ss := &session{s: &Server{Core: c}, role: RoleSettings, pid: 99, client: "basalt-settings"}
	for op, rule := range settingsWriteOps {
		if rule != "refused" {
			continue
		}
		c.mu.Lock()
		c.lastInput = time.Now()
		c.mu.Unlock()
		args := map[string]any{"calls": []Call{{Action: "motion.set", Args: map[string]any{"motion": "reduced"}}}}
		_, err := netCall(ss, op, args)
		if err == nil || !strings.Contains(err.Error(), "agent input") {
			t.Errorf("%s from Settings right after agent input: %v", op, err)
		}
	}
	// Every other op only reads, belongs to agents (and is a proposal or
	// their own session), or does not run from Settings at all.
	others := map[string]bool{"ping": true, "state": true, "desktop": true, "theme": true, "actions": true, "apps": true,
		"activity": true, "pending": true, "proposal": true, "wait": true, "propose": true, "plan": true, "choose": true,
		"ask.open": true, "assistant.pending": true, "assistant.show": true, "drivers.progress": true, "updates.progress": true,
		"keyboard.layouts": true, "keyboard.indicator": true, "toplevels": true, "capture": true, "input": true, "control": true,
		"control.stop": true, "voice.settings": true, "grants": true, "audit.verify": true, "gate": true, "models": true,
		"models.list": true, "voices": true, "voices.list": true, "voices.catalog": true, "update.state": true, "grid.state": true, "crash.list": true, "crash.preview": true,
		"datetime.zones": true}
	for _, op := range dispatchedOps(t) {
		if _, ok := settingsWriteOps[op]; ok || others[op] || strings.HasSuffix(op, ".state") || strings.HasSuffix(op, ".status") {
			continue
		}
		c.mu.Lock()
		c.lastInput = time.Time{}
		c.mu.Unlock()
		if _, err := netCall(ss, op, map[string]any{}); err == nil {
			t.Errorf("%s runs from Settings: add it to settingsWriteOps with its rule", op)
		}
	}
}

// Proposals prepared in Settings are recorded as Settings', not as the
// shell UI's.
func TestSettingsProposalsActor(t *testing.T) {
	c, _, dir := newCore(t)
	t.Setenv("BASALT_SHELL_STATE_DIR", filepath.Join(dir, "st"))
	fake := filepath.Join(dir, "basalt")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho '{\"id\":\"p-0a1b2c\",\"title\":\"t\",\"status\":\"pending\"}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c.Assistant = &assistant.Bridge{Basalt: fake, Helper: filepath.Join(dir, "no-helper")}
	ss := &session{s: &Server{Core: c}, role: RoleSettings, pid: 99, client: "basalt-settings"}
	for _, op := range []string{"updates.propose", "updates.check", "drivers.rollback", "keyboard.system"} {
		_, _ = netCall(ss, op, map[string]any{})
	}
	n := 0
	for _, r := range c.Audit.Tail(0) {
		if r.Kind == actSystemChange || r.Kind == actUpdateCheck {
			n++
			if r.Actor != "settings" {
				t.Errorf("%s recorded as %q", r.Text, r.Actor)
			}
		}
	}
	if n < 3 {
		t.Fatalf("%d records", n)
	}
}
