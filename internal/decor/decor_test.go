package decor

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWantClientSide(t *testing.T) {
	root := t.TempDir()
	qt6 := "7f00-7f10 r-xp 0 fd:00 1 /usr/lib64/libQt6WaylandClient.so.6.11.2\n"
	write(t, filepath.Join(root, "proc/10/maps"), qt6)
	write(t, filepath.Join(root, "proc/10/environ"), "HOME=/home/a\x00QT_QPA_PLATFORM=wayland\x00")
	write(t, filepath.Join(root, "proc/11/maps"), "7f00-7f10 r-xp 0 fd:00 1 /usr/lib64/libgtk-4.so.1\n")
	write(t, filepath.Join(root, "proc/12/maps"), qt6)
	write(t, filepath.Join(root, "proc/12/environ"), "QT_WAYLAND_DISABLE_WINDOWDECORATION=1\x00")

	if ok, why := WantClientSide(root, 10); ok {
		t.Errorf("Qt 6 without the plugin switched to CSD (%s)", why)
	}
	write(t, filepath.Join(root, "usr/lib64/qt6/plugins/wayland-decoration-client/libadwaita.so"), "")
	if ok, why := WantClientSide(root, 10); !ok {
		t.Errorf("Qt 6 with the plugin kept server-side (%s)", why)
	}
	if ok, _ := WantClientSide(root, 11); ok {
		t.Error("GTK 4 process switched (it chooses CSD itself)")
	}
	if ok, _ := WantClientSide(root, 12); ok {
		t.Error("Qt with decorations disabled switched to CSD (no title bar at all)")
	}
	if ok, _ := WantClientSide(root, 99); ok {
		t.Error("unknown process switched")
	}
}

func TestElectron(t *testing.T) {
	root := t.TempDir()
	link := func(pid, target string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(root, "proc", pid), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(root, "proc", pid, "exe")); err != nil {
			t.Fatal(err)
		}
	}
	// Slack from Flathub: /app/extra/slack next to resources/app.asar
	// (inside the sandbox, seen through /proc/PID/root).
	link("20", "/app/extra/slack")
	write(t, filepath.Join(root, "app/extra/resources/app.asar"), "")
	// An app run by the generic electron runtime.
	link("21", "/usr/lib64/electron/electron")
	write(t, filepath.Join(root, "usr/lib64/electron/resources/default_app.asar"), "")
	// Chromium: no app next to it.
	link("22", "/usr/lib64/chromium-browser/chromium-browser")
	write(t, filepath.Join(root, "usr/lib64/chromium-browser/resources.pak"), "")
	// An unpacked app.
	link("23", "/opt/Thing/thing")
	write(t, filepath.Join(root, "opt/Thing/resources/app/package.json"), "{}")

	for pid, want := range map[int]bool{20: true, 21: true, 22: false, 23: true, 99: false} {
		if got := IsElectron(root, pid); got != want {
			t.Errorf("IsElectron(%d) = %v, want %v", pid, got, want)
		}
		if ok, why := WantClientSide(root, pid); ok != want {
			t.Errorf("WantClientSide(%d) = %v (%s), want %v", pid, ok, why, want)
		}
	}
}

func TestButtonLayout(t *testing.T) {
	if ButtonLayout(false, false) != "appmenu:close" || ButtonLayout(true, false) != "appmenu:maximize,close" || ButtonLayout(true, true) != "appmenu:minimize,maximize,close" {
		t.Error("button layouts")
	}
}
