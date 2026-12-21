package shell

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/display"
	"github.com/basalt-os/basalt-shell/internal/i18n"
	"github.com/basalt-os/basalt-shell/internal/timedate"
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
	return m.Run()
}
