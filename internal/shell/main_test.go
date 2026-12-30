package shell

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/apps"
	"github.com/basalt-os/basalt-shell/internal/assistant"
	"github.com/basalt-os/basalt-shell/internal/crashreport"
	"github.com/basalt-os/basalt-shell/internal/display"
	"github.com/basalt-os/basalt-shell/internal/i18n"
	"github.com/basalt-os/basalt-shell/internal/keyboard"
	"github.com/basalt-os/basalt-shell/internal/models"
	"github.com/basalt-os/basalt-shell/internal/timedate"
	"github.com/basalt-os/basalt-shell/internal/voiceprefs"
	"github.com/basalt-os/basalt-shell/internal/voices"
)

// TestMain keeps the package's tests away from the machine they run on.
// The daemon's production probes read the live session: the process list
// for a screen locker (ScreenLocked, through procDir), the installed
// message catalogs (i18n.Dir), the systemd user manager's socket in
// XDG_RUNTIME_DIR, and the home directory (screenshots, voice settings).
// On a developer's desktop running this very shell those answer
// differently than in CI: a swaylock running made every input and
// capture test fail with "the screen is locked", and the installed
// pt-BR catalog translated messages a test reads in English. Each probe
// is pointed at an empty directory here; a test that needs one sets it
// up itself (TestScreenLocked, the catalog tests).
func TestMain(m *testing.M) {
	// A helper process of a test (helper_test.go): an agent of its own.
	if h := os.Getenv("BASALT_SHELL_TEST_HELPER"); h != "" {
		os.Exit(runHelper(h))
	}
	os.Exit(runIsolated(m))
}

func runIsolated(m *testing.M) int {
	root, err := os.MkdirTemp("", "basalt-shell-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(root)
	sub := func(name string) string {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(p, 0o700); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return p
	}
	procDir = sub("proc")
	display.DRMDir = sub("drm")
	i18n.Dir = sub("locale")
	_ = os.Unsetenv("BASALT_SHELL_LOCALE_DIR")
	_ = os.Setenv("HOME", sub("home"))
	_ = os.Setenv("XDG_CONFIG_HOME", sub("home/.config"))
	_ = os.Setenv("XDG_RUNTIME_DIR", sub("run"))
	i18n.Load("en")
	// Never the machine's own timedated: a test that needs one sets a
	// fake (datetime_test.go).
	timedateBus = func(context.Context) (timedate.Bus, func(), error) {
		return nil, nil, errors.New("no system bus in the tests")
	}
	// Never the session's own idle unit or the machine's policy: a test
	// that needs them sets fakes (idle_test.go).
	idleUnit = fakeIdleUnit{}
	idlePolicyPath = filepath.Join(sub("etc"), "screen-lock.conf")
	// Nor the machine's other state: the assistant's units (a test that
	// found basalt-snapshot-keep.service installed ran the real systemctl
	// start), the voice and model policies, the keyboard, the radios, the
	// installed version, the routes, the desktop entries. And no session
	// socket of the desktop the tests may run in (internal/host refuses
	// them as well, and the machine's programs).
	assistant.UnitDirs = []string{sub("units")}
	SystemVoiceConf = filepath.Join(sub("etc"), "voice.conf")
	voiceprefs.PolicyPath = filepath.Join(sub("etc"), "desktop-models.conf")
	models.PolicyPath = filepath.Join(sub("etc"), "models.conf")
	models.RunDir = sub("run-models")
	models.LLMModelDir = sub("llm-models")
	models.VoiceFetch = filepath.Join(sub("bin"), "basalt-voice-fetch")
	models.LLMFetch = filepath.Join(sub("bin"), "basalt-llm-fetch")
	models.Request = filepath.Join(sub("bin"), "request")
	models.RequestAdmin = filepath.Join(sub("bin"), "request-admin")
	VoiceUnitPath = filepath.Join(sub("units"), "basalt-voice.service")
	AssistantConf = filepath.Join(sub("etc"), "assistant.conf")
	ManifestPath = filepath.Join(sub("voice"), "models.manifest")
	voices.CatalogDir = sub("voice-catalog")
	voices.Getter = filepath.Join(sub("bin"), "basalt-voice-get")
	keyboard.X11Conf = filepath.Join(sub("etc"), "00-keyboard.conf")
	keyboard.VConsoleConf = filepath.Join(sub("etc"), "vconsole.conf")
	rfkillDevPath = filepath.Join(sub("dev"), "rfkill")
	rfkillSysDir = sub("rfkill")
	systemVersionFiles = nil
	models.RouteFiles = [2]string{filepath.Join(sub("proc"), "route"), filepath.Join(sub("proc"), "ipv6_route")}
	apps.FlatpakSystem = sub("flatpak")
	crashreport.DRMClass, crashreport.ModuleDir = sub("drm-class"), sub("module")
	crashreport.NvidiaVersion = filepath.Join(sub("proc"), "nvidia-version")
	crashreport.KernelRelease = filepath.Join(sub("proc"), "osrelease")
	// rpm answers the same on every machine: each package at 1.0-1.test.
	crashreport.RPM = filepath.Join(sub("bin"), "rpm")
	if err := os.WriteFile(crashreport.RPM, []byte("#!/bin/sh\necho \"$4 1.0-1.test\"\n"), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	_ = os.Setenv("XDG_DATA_DIRS", sub("share"))
	_ = os.Unsetenv("XDG_DATA_HOME")
	for _, k := range []string{"SWAYSOCK", "NIRI_SOCKET", "WAYLAND_DISPLAY", "DISPLAY", "DBUS_SESSION_BUS_ADDRESS",
		"DBUS_SYSTEM_BUS_ADDRESS", "BASALT_SHELL_SOCKET", "BASALT_GATE_SOCKET", "GREETD_SOCK", "BASALT_SHELL_DATA"} {
		_ = os.Unsetenv(k)
	}
	return m.Run()
}
