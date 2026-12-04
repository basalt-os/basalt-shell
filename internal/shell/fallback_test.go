package shell

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The fallback's state follows display-manager.service and the installed
// files; a proposal needs the assistant and, for GNOME, GNOME and GDM.
func TestFallbackState(t *testing.T) {
	c, _, dir := newCore(t)
	oldLink, oldGnome, oldGdm := displayManagerLink, gnomeSessionFile, gdmUnitFiles
	t.Cleanup(func() { displayManagerLink, gnomeSessionFile, gdmUnitFiles = oldLink, oldGnome, oldGdm })
	displayManagerLink = filepath.Join(dir, "display-manager.service")
	gnomeSessionFile = filepath.Join(dir, "gnome.desktop")
	gdmUnitFiles = []string{filepath.Join(dir, "gdm.service")}
	fi := c.FallbackState()
	if fi.GNOME || fi.GDM || fi.DisplayManager != "" {
		t.Errorf("nothing installed: %+v", fi)
	}
	_ = os.Symlink("/usr/lib/systemd/system/greetd.service", displayManagerLink)
	_ = os.WriteFile(gnomeSessionFile, []byte("[Desktop Entry]\n"), 0o644)
	_ = os.WriteFile(gdmUnitFiles[0], []byte("[Unit]\n"), 0o644)
	fi = c.FallbackState()
	if !fi.GNOME || !fi.GDM || fi.DisplayManager != "greetd" {
		t.Errorf("installed: %+v", fi)
	}
	c.Assistant = nil
	if _, err := c.FallbackProposal(context.Background(), "gnome"); err == nil || !strings.Contains(err.Error(), "assistant") {
		t.Errorf("no assistant: %v", err)
	}
	if _, err := c.FallbackProposal(context.Background(), "kde"); err == nil {
		t.Error("an unknown target was accepted")
	}
}

// The reminder: once per switch away from the Basalt login screen, again
// after a switch back and away.
func TestFallbackNotice(t *testing.T) {
	steps := []struct {
		dm, told   string
		notify     bool
		wantMarked string
	}{
		{"greetd", "", false, ""},
		{"", "", false, ""},
		{"gdm", "", true, "gdm"},
		{"gdm", "gdm", false, "gdm"},
		{"sddm", "gdm", true, "sddm"},
		{"greetd", "gdm", false, ""},
	}
	for _, s := range steps {
		n, m := fallbackNotice(s.dm, s.told)
		if n != s.notify || m != s.wantMarked {
			t.Errorf("fallbackNotice(%q, %q) = %v, %q; want %v, %q", s.dm, s.told, n, m, s.notify, s.wantMarked)
		}
	}
	if sum, body := fallbackNoticeText("gdm"); !strings.Contains(sum, "GNOME") || !strings.Contains(body, "Settings, About") {
		t.Errorf("gdm text: %q %q", sum, body)
	}
	if _, body := fallbackNoticeText("sddm"); !strings.Contains(body, "sddm") {
		t.Errorf("other text: %q", body)
	}
}

// checkFallback notifies once, only with a listener, and the mark follows
// the link.
func TestCheckFallback(t *testing.T) {
	c, _, dir := newCore(t)
	t.Setenv("BASALT_SHELL_STATE_DIR", filepath.Join(dir, "state"))
	oldLink := displayManagerLink
	t.Cleanup(func() { displayManagerLink = oldLink })
	displayManagerLink = filepath.Join(dir, "display-manager.service")
	_ = os.Symlink("/usr/lib/systemd/system/gdm.service", displayManagerLink)

	// No shell UI listening: nothing is marked, the next look tries again.
	c.checkFallback()
	if _, err := os.Stat(fallbackMark()); err == nil {
		t.Fatal("marked without anyone to tell")
	}
	ch, stop := c.Subscribe()
	defer stop()
	c.checkFallback()
	select {
	case ev := <-ch:
		d, _ := ev.Data.(map[string]any)
		if ev.Event != "notify" || d["page"] != "about" {
			t.Errorf("event: %+v", ev)
		}
	default:
		t.Fatal("no notice")
	}
	c.checkFallback()
	select {
	case ev := <-ch:
		t.Errorf("told twice: %+v", ev)
	default:
	}
	// Back to the Basalt login screen: the mark goes, a new switch is told.
	_ = os.Remove(displayManagerLink)
	_ = os.Symlink("/usr/lib/systemd/system/greetd.service", displayManagerLink)
	c.checkFallback()
	if _, err := os.Stat(fallbackMark()); err == nil {
		t.Error("mark kept after switching back")
	}
}
