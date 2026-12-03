package shortcuts_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/compositor/niri"
	"github.com/basalt-os/basalt-shell/internal/compositor/sway"
	"github.com/basalt-os/basalt-shell/internal/shortcuts"
)

// The defaults basalt-session copies for a first session are what the
// daemon would write for the default shortcuts.
func TestShippedDefaults(t *testing.T) {
	b := shortcuts.Defaults().Bindings()
	sw, err := sway.ShortcutsConf(b)
	if err != nil {
		t.Fatal(err)
	}
	nk, err := niri.ShortcutsKDL(b)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		filepath.Join("..", "..", "config", "sway", "shortcuts.conf"):       sw,
		filepath.Join("..", "..", "config", "niri", "basalt-shortcuts.kdl"): nk,
	} {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Fatalf("%s differs from the daemon's defaults:\n%s\nwant:\n%s", path, got, want)
		}
	}
}
