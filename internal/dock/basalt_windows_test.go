package dock

import (
	"testing"

	"github.com/basalt-os/basalt-shell/internal/apps"
	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// basaltDesktop is a Basalt live desktop as the image ships it (apps.List
// order, by name): the entries of the Basalt programs with their real
// ids, Exec lines and StartupWMClass, next to a terminal, the file
// manager and an X11 program whose entry names its class.
var basaltDesktop = []apps.App{
	{ID: "org.gnome.Nautilus", Name: "Files", Icon: "org.gnome.Nautilus", Exec: "nautilus --new-window %U", Categories: []string{"GNOME", "Utility", "Core", "FileManager"}},
	{ID: "foot", Name: "Foot", Icon: "foot", Exec: "foot", Categories: []string{"System", "TerminalEmulator"}},
	{ID: "org.gimp.GIMP", Name: "GNU Image Manipulation Program", Icon: "gimp", Exec: "gimp-2.10 %U", WMClass: "gimp-2.10", Categories: []string{"Graphics"}},
	// basalt-os: packages/basalt-installer/live/desktop (the live image).
	{ID: "basalt-installer", Name: "Install Basalt OS", Icon: "system-software-install", Exec: "quickshell -p /usr/share/basalt-installer/gui", Categories: []string{"System"}},
	// This repository: config/applications.
	{ID: "org.basalt.Screenshot", Name: "Screenshot", Icon: "applets-screenshooter", Exec: "basalt-shell-ui ipc call screenshot later region", Categories: []string{"Utility"}},
	// basalt-apps: apps/security-activity (Qt, its app id is its desktop id).
	{ID: "org.basalt_os.SecurityActivity", Name: "Security and Activity", Icon: "org.basalt_os.SecurityActivity", Exec: "basalt-security-activity", Categories: []string{"System", "Security", "Monitor"}},
	{ID: "org.basalt.Settings", Name: "Settings", Icon: "preferences-system", Exec: "basalt-settings", WMClass: "org.quickshell", Categories: []string{"Settings"}},
}

// The cgroup lines of the processes behind each window, as the lab VM's
// /proc/PID/cgroup gave them (live session, 2026-12-29).
const (
	cgInstaller = "0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-basalt-basalt-installer-e4d18585.service"
	cgSettings  = "0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-basalt-org.basalt.Settings-d18dc48d.service"
	cgShellUI   = "0::/user.slice/user-1000.slice/user@1000.service/app.slice/basalt-shell-ui.service"
	cgFoot      = "0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-basalt-foot-ae25498d.service"
	cgNautilus  = "0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-basalt-org.gnome.Nautilus-0a1b2c3d.service"
	qsExe       = "/usr/bin/quickshell"
)

// Every Basalt window is its own launcher entry's: Settings and the
// installer are both Quickshell programs whose windows say
// "org.quickshell" (Quickshell 0.2.1 has no app id per program), and
// Settings' entry claims that class.
func TestMatchBasaltWindows(t *testing.T) {
	x := NewIndex(basaltDesktop)
	qs := compositor.Window{AppID: "org.quickshell"}
	for _, c := range []struct {
		name    string
		w       compositor.Window
		cgroup  string
		exe     string
		want    string
		certain bool
	}{
		{"the installer started from the dock", qs, cgInstaller, qsExe, "basalt-installer", false},
		{"Settings started by the daemon", qs, cgSettings, qsExe, "org.basalt.Settings", false},
		// No user manager (a container, a nested session): no unit, and
		// Settings' StartupWMClass still names its window.
		{"Settings without a unit", qs, "", qsExe, "org.basalt.Settings", false},
		// Started from a terminal: the terminal's unit claims nothing.
		{"Settings started from a terminal", qs, cgFoot, qsExe, "org.basalt.Settings", false},
		// The shell UI's own service names no entry.
		{"a window of the shell UI", qs, cgShellUI, qsExe, "org.basalt.Settings", false},
		// Unknown program: the unit alone does not overrule a name.
		{"the installer's unit, program unknown", qs, cgInstaller, "", "org.basalt.Settings", false},
		// A Quickshell that sets the app id (QS_APP_ID): the desktop id.
		{"Settings with its own app id", compositor.Window{AppID: "org.basalt.Settings"}, cgSettings, qsExe, "org.basalt.Settings", true},
		{"the installer with its own app id", compositor.Window{AppID: "basalt-installer"}, cgInstaller, qsExe, "basalt-installer", true},
		{"Security and Activity", compositor.Window{AppID: "org.basalt_os.SecurityActivity"}, "", "/usr/bin/basalt-security-activity", "org.basalt_os.SecurityActivity", true},
		// A program the file manager opened runs in the file manager's
		// unit: the unit's entry does not run it, so its class decides.
		{"GIMP opened from the file manager", compositor.Window{AppID: "gimp-2.10", XWayland: true, Instance: "gimp-2.10"}, cgNautilus, "/usr/bin/gimp-2.10", "org.gimp.GIMP", false},
		{"the file manager itself", compositor.Window{AppID: "org.gnome.Nautilus"}, cgNautilus, "/usr/bin/nautilus", "org.gnome.Nautilus", true},
	} {
		got := x.MatchProc(c.w, UnitApp(c.cgroup), ProgramName(c.exe))
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if _, sure := x.Certain(c.w); sure != c.certain {
			t.Errorf("%s: certain %v, want %v", c.name, sure, c.certain)
		}
	}
}

// The installer's entry may set the app id for a later Quickshell
// ("env QS_APP_ID=basalt-installer quickshell ..."): its program is
// still quickshell, so the rule holds for either form of the entry.
func TestMatchInstallerEntryWithAppID(t *testing.T) {
	list := append([]apps.App(nil), basaltDesktop...)
	for i := range list {
		if list[i].ID == "basalt-installer" {
			list[i].Exec = "env QS_APP_ID=basalt-installer quickshell -p /usr/share/basalt-installer/gui"
		}
	}
	x := NewIndex(list)
	qs := compositor.Window{AppID: "org.quickshell"}
	if got := x.MatchProc(qs, UnitApp(cgInstaller), ProgramName(qsExe)); got != "basalt-installer" {
		t.Errorf("installer window: %q", got)
	}
	if got := x.MatchProc(qs, UnitApp(cgSettings), ProgramName(qsExe)); got != "org.basalt.Settings" {
		t.Errorf("Settings window: %q", got)
	}
}

// Two entries giving the same StartupWMClass: the unit picks the one it
// names, whatever program the window runs; without it, the first by name.
func TestMatchSharedStartupWMClass(t *testing.T) {
	list := []apps.App{
		{ID: "com.example.Alpha", Name: "Alpha", Exec: "runner --app alpha", WMClass: "Runner"},
		{ID: "com.example.Beta", Name: "Beta", Exec: "runner --app beta", WMClass: "Runner"},
	}
	x := NewIndex(list)
	w := compositor.Window{AppID: "Runner", XWayland: true}
	beta := "0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-basalt-com.example.Beta-00112233.service"
	for _, c := range []struct {
		cgroup, exe, want string
	}{
		{beta, "/usr/lib/runner/runner-bin", "com.example.Beta"},
		{beta, "", "com.example.Beta"},
		{"", "/usr/lib/runner/runner-bin", "com.example.Alpha"},
	} {
		if got := x.MatchProc(w, UnitApp(c.cgroup), ProgramName(c.exe)); got != c.want {
			t.Errorf("cgroup %q exe %q: %q, want %q", c.cgroup, c.exe, got, c.want)
		}
	}
}

func TestProgramName(t *testing.T) {
	for in, want := range map[string]string{
		"/usr/bin/quickshell":           "quickshell",
		"/usr/bin/Quickshell (deleted)": "quickshell",
		"":                              "",
	} {
		if got := ProgramName(in); got != want {
			t.Errorf("ProgramName(%q) = %q, want %q", in, got, want)
		}
	}
}
