package shell

import (
	"os"
	"path"
	"sort"
	"strings"
	"testing"
)

// The desktop's system preset (config/desktop/80-basalt-desktop.preset)
// is read before the distribution's 80-basalt.preset, which disables
// bluetooth.* for a minimal server: systemd reads preset files in name
// order and the first line that matches a unit decides. So Bluetooth
// stays enabled through `systemctl preset-all` on the desktop, and no
// line of the desktop preset contradicts another.
func TestDesktopPresetBluetooth(t *testing.T) {
	b, err := os.ReadFile("../../config/desktop/80-basalt-desktop.preset")
	if err != nil {
		t.Fatal(err)
	}
	desktop := string(b)
	// The distribution's line (basalt-os packages/basalt-release).
	distro := "disable bluetooth.*\n"
	files := map[string]string{"80-basalt-desktop.preset": desktop, "80-basalt.preset": distro, "90-default.preset": "enable bluetooth.*\n"}
	if got := presetFor(files, "bluetooth.service"); got != "enable" {
		t.Errorf("bluetooth.service: %q after preset-all", got)
	}
	// No unit is both enabled and disabled in the desktop's file.
	seen := map[string]string{}
	for _, l := range strings.Split(desktop, "\n") {
		f := strings.Fields(l)
		if len(f) < 2 || strings.HasPrefix(f[0], "#") {
			continue
		}
		if prev, ok := seen[f[1]]; ok && prev != f[0] {
			t.Errorf("%s is both %s and %s", f[1], prev, f[0])
		}
		seen[f[1]] = f[0]
	}
	for _, u := range []string{"greetd.service", "gdm.service"} {
		if _, ok := seen[u]; !ok {
			t.Errorf("%s lost its line", u)
		}
	}
}

// presetFor is systemd's preset rule: the files in name order, the first
// matching line wins; no match means enable (systemd's default).
func presetFor(files map[string]string, unit string) string {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		for _, l := range strings.Split(files[n], "\n") {
			f := strings.Fields(l)
			if len(f) < 2 || strings.HasPrefix(f[0], "#") {
				continue
			}
			if ok, _ := path.Match(f[1], unit); ok {
				return f[0]
			}
		}
	}
	return "enable"
}
