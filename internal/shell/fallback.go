package shell

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/basalt-os/basalt-shell/internal/assistant"
	"github.com/basalt-os/basalt-shell/internal/i18n"
	"github.com/basalt-os/basalt-shell/internal/paths"
)

// Settings, About: the GNOME fallback's login screen (release audit
// 2026-11, S15). GNOME, installed next to Basalt as a fallback
// (basalt-desktop-gnome-fallback), has no screen lock when greetd is the
// display manager. While the person uses GNOME, GDM should start instead;
// afterwards greetd again. That is a system change: the shell stores the
// assistant's desktop.fallback proposal and the person applies it with an
// administrator's password (or the approval gate), like the keyboard of
// the login screen. It takes effect at the next restart.

// Paths read for the state (tests move them).
var (
	displayManagerLink = "/etc/systemd/system/display-manager.service"
	gnomeSessionFile   = "/usr/share/wayland-sessions/gnome.desktop"
	gdmUnitFiles       = []string{"/usr/lib/systemd/system/gdm.service", "/etc/systemd/system/gdm.service"}
)

// FallbackInfo is what Settings shows about the fallback.
type FallbackInfo struct {
	// GNOME: the GNOME session is installed. GDM: its display manager.
	GNOME bool `json:"gnome"`
	GDM   bool `json:"gdm"`
	// DisplayManager: the unit display-manager.service points at
	// (greetd, gdm, or "" when none is set).
	DisplayManager string `json:"display_manager"`
	// Assistant: the system assistant can store the proposal.
	Assistant bool `json:"assistant"`
}

func readDisplayManager() string {
	t, err := os.Readlink(displayManagerLink)
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(filepath.Base(t), ".service")
}

// FallbackState reports the fallback's state.
func (c *Core) FallbackState() FallbackInfo {
	fi := FallbackInfo{DisplayManager: readDisplayManager()}
	if _, err := os.Stat(gnomeSessionFile); err == nil {
		fi.GNOME = true
	}
	for _, p := range gdmUnitFiles {
		if _, err := os.Stat(p); err == nil {
			fi.GDM = true
		}
	}
	fi.Assistant = c.Assistant != nil && c.Assistant.Available()
	return fi
}

// FallbackProposal stores the assistant's desktop.fallback proposal for
// target (gnome: GDM as the display manager; basalt: greetd again).
func (c *Core) FallbackProposal(ctx context.Context, target string) (assistant.Proposal, error) {
	return c.FallbackProposalBy(ctx, target, "ui")
}

// FallbackProposalBy is FallbackProposal asked by the person's program by
// (ui or settings), named in the record.
func (c *Core) FallbackProposalBy(ctx context.Context, target, by string) (assistant.Proposal, error) {
	if target != "gnome" && target != "basalt" {
		return assistant.Proposal{}, errors.New("target must be gnome or basalt")
	}
	if c.Assistant == nil || !c.Assistant.Available() {
		return assistant.Proposal{}, errors.New(i18n.G("The system assistant (basalt) is not installed: changing the login screen needs it."))
	}
	fi := c.FallbackState()
	if target == "gnome" && (!fi.GNOME || !fi.GDM) {
		return assistant.Proposal{}, errors.New(i18n.G("GNOME and its login screen (GDM) are not installed. Install basalt-desktop-gnome-fallback first."))
	}
	p, err := c.Assistant.FallbackPropose(ctx, target)
	if err != nil && strings.Contains(err.Error(), `unknown command "fallback"`) {
		// An assistant older than basalt fallback.
		err = errors.New(i18n.G("The system assistant on this computer is older than this page. A coming update of Basalt OS brings it."))
	}
	data := map[string]any{"assistant_proposal": p.ID, "target": target, "display_manager": fi.DisplayManager}
	if err != nil {
		data["error"] = err.Error()
	}
	_, _ = c.Audit.Append(actSystemChange, "propose", by, "desktop.fallback", data)
	return p, err
}

// The reminder (2026-12): `sudo basalt fallback gnome` run one afternoon
// made the next morning start in GNOME's login screen, a surprise. While
// a Basalt session runs, the daemon reads display-manager.service now
// and then (a readlink, no privilege) and, when the login screen of the
// next start is not Basalt's, says so once in a notification that opens
// Settings, About, which keeps saying it with the way back.

// basaltLoginScreen reports whether display manager dm starts the Basalt
// login screen: greetd (the desktop edition configures it with
// basalt-greeter), or none set (nothing to warn about).
func basaltLoginScreen(dm string) bool { return dm == "" || dm == "greetd" }

// fallbackNotice decides the reminder: dm is the display manager of the
// next start, told the one the person was last told about (the mark).
// It returns whether to notify now and the mark to keep. Back on the
// Basalt login screen the mark is cleared, so a later switch is told
// again.
func fallbackNotice(dm, told string) (bool, string) {
	if basaltLoginScreen(dm) {
		return false, ""
	}
	if told == dm {
		return false, told
	}
	return true, dm
}

// fallbackNoticeText is the reminder's summary and body for display
// manager dm.
func fallbackNoticeText(dm string) (string, string) {
	if dm == "gdm" {
		return i18n.G("Next start: GNOME's login screen"),
			i18n.G("When the computer starts again, GNOME's login screen (GDM) opens instead of Basalt's. Settings, About explains it and switches back.")
	}
	return i18n.G("Next start: another login screen"),
		i18n.G("When the computer starts again, the login screen of %s opens instead of Basalt's. Settings, About explains it.", dm)
}

// Timing of the reminder: a first look once the shell UI had time to
// connect, then every minute.
var (
	fallbackFirstLook = 15 * time.Second
	fallbackLookEvery = time.Minute
)

func fallbackMark() string { return filepath.Join(paths.StateDir(), "fallback-notice") }

// checkFallback looks once: it notifies when fallbackNotice says so and a
// shell UI is there to show it (otherwise the next look tries again).
func (c *Core) checkFallback() {
	b, _ := os.ReadFile(fallbackMark())
	told := strings.TrimSpace(string(b))
	dm := readDisplayManager()
	notify, mark := fallbackNotice(dm, told)
	if notify && !c.hasSubscribers() {
		return
	}
	if mark != told {
		if mark == "" {
			_ = os.Remove(fallbackMark())
		} else {
			_ = os.MkdirAll(filepath.Dir(fallbackMark()), 0o700)
			_ = os.WriteFile(fallbackMark(), []byte(mark+"\n"), 0o600)
		}
	}
	if notify {
		sum, body := fallbackNoticeText(dm)
		c.Broadcast("notify", map[string]any{"summary": sum, "body": body, "urgency": "normal",
			"app": i18n.G("Login screen"), "page": "about"})
	}
}

// WatchFallback runs the reminder for the session (not in headless or
// nested sessions: the person is not in front of this computer's login
// screen there).
func (c *Core) WatchFallback(ctx context.Context) {
	wait := fallbackFirstLook
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = fallbackLookEvery
		c.checkFallback()
	}
}
