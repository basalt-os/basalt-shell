package shell

import (
	"strings"
	"testing"
	"time"
)

// What sway 1.11 and SwayFX 0.6 write to their swaynag_command: the
// entries glued together, a duplicate binding of the person's own file
// and a line sway cannot read.
const swayReport = "Warning on line 2 (/home/u/.config/basalt-shell/sway.d/a.conf) 'bindsym XF86TouchpadToggle exec foot': " +
	"Overwriting binding'XF86TouchpadToggle' for device '*' to `exec foot` from `exec basalt-shell-ui ipc call shell touchpad toggle`" +
	"Error on line 5 (/home/u/.config/basalt-shell/sway.d/a.conf) 'nonsense_command here': Unknown/invalid command 'nonsense_command'" +
	"Warning on line 9 (/usr/share/basalt-shell/sway/config) 'bindsym Mod4+d exec x': Overwriting binding'Mod4+d' for device '*' to `exec x` from `exec y`"

func TestParseSwayConfigErrors(t *testing.T) {
	got := ParseSwayConfigErrors(swayReport)
	if len(got) != 3 {
		t.Fatalf("%d entries: %+v", len(got), got)
	}
	if got[0].Kind != "warning" || got[0].Line != 2 || got[0].File != "/home/u/.config/basalt-shell/sway.d/a.conf" ||
		got[0].Command != "bindsym XF86TouchpadToggle exec foot" || !strings.HasPrefix(got[0].Message, "Overwriting binding") {
		t.Errorf("first: %+v", got[0])
	}
	if got[1].Kind != "error" || got[1].Line != 5 || got[1].Message != "Unknown/invalid command 'nonsense_command'" {
		t.Errorf("second: %+v", got[1])
	}
	// One per line works the same.
	if n := len(ParseSwayConfigErrors(strings.ReplaceAll(swayReport, "Error on", "\nError on"))); n != 3 {
		t.Errorf("with newlines: %d", n)
	}
}

// Only the person's duplicates are quiet: their own files and the
// managed includes; a duplicate inside the shell's own config is a bug
// worth seeing, and an error is always shown.
func TestQuietDuplicate(t *testing.T) {
	for _, c := range []struct {
		p    ConfigProblem
		want bool
	}{
		{ConfigProblem{Kind: "warning", File: "/home/u/.config/basalt-shell/sway.d/a.conf", Message: "Overwriting binding'x'"}, true},
		{ConfigProblem{Kind: "warning", File: "/home/u/.config/basalt-shell/shortcuts/sway.conf", Message: "Overwriting binding'x'"}, true},
		{ConfigProblem{Kind: "warning", File: "/home/u/.config/basalt-shell/grid/sway.conf", Message: "Overwriting binding'x'"}, false},
		{ConfigProblem{Kind: "warning", File: "/usr/share/basalt-shell/sway/config", Message: "Overwriting binding'x'"}, false},
		{ConfigProblem{Kind: "error", File: "/home/u/.config/basalt-shell/sway.d/a.conf", Message: "Unknown/invalid command"}, false},
		{ConfigProblem{Kind: "warning", File: "/home/u/.config/basalt-shell/sway.d/sub/a.conf", Message: "Overwriting binding'x'"}, false},
	} {
		if got := QuietDuplicate(c.p, "/home/u"); got != c.want {
			t.Errorf("%+v: %v", c.p, got)
		}
	}
}

// config.errors from the shell UI: a notification names the file (with
// ~) and the line of what is left; a report of duplicates only shows
// nothing; only the shell UI may pass one on.
func TestConfigErrorsNotification(t *testing.T) {
	c, _, _ := newCore(t)
	old := configHome
	configHome = func() string { return "/home/u" }
	t.Cleanup(func() { configHome = old })
	ch, cancel := c.Subscribe()
	defer cancel()
	ui := netSession(c, RoleUI)
	res, err := netCall(ui, "config.errors", map[string]any{"text": swayReport})
	if err != nil {
		t.Fatal(err)
	}
	if res.(map[string]any)["shown"] != 2 {
		t.Fatalf("shown: %v", res)
	}
	var note map[string]any
	deadline := time.After(2 * time.Second)
	for note == nil {
		select {
		case ev := <-ch:
			if ev.Event == "notify" {
				note = ev.Data.(map[string]any)
			}
		case <-deadline:
			t.Fatal("no notification")
		}
	}
	body := note["body"].(string)
	if !strings.Contains(note["summary"].(string), "2 lines") ||
		!strings.Contains(body, "~/.config/basalt-shell/sway.d/a.conf, line 5: Unknown/invalid command 'nonsense_command'") ||
		!strings.Contains(body, "/usr/share/basalt-shell/sway/config, line 9") || strings.Contains(body, "line 2:") {
		t.Fatalf("notification: %v", note)
	}
	// Only the duplicate: nothing to show.
	first := swayReport[:strings.Index(swayReport, "Error on")]
	if res, err := netCall(ui, "config.errors", map[string]any{"text": first}); err != nil || res.(map[string]any)["shown"] != 0 {
		t.Fatalf("duplicate only: %v %v", res, err)
	}
	if _, err := netCall(ui, "config.errors", map[string]any{"text": "anything else"}); err == nil {
		t.Fatal("a text that is not sway's report was taken")
	}
	if _, err := netCall(netSession(c, RoleAgent), "config.errors", map[string]any{"text": swayReport}); err == nil {
		t.Fatal("an agent passed a config report on")
	}
}
