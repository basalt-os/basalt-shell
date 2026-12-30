// Package host is the shell's way to the programs and Unix sockets of the
// machine it runs on: Command and CommandContext start a program, LookPath
// finds one, CheckSocket comes before dialing a socket. Outside tests they
// are os/exec's functions and a no-op.
//
// In a test binary (testing.Testing) they keep the test away from the
// machine. A developer's desktop runs the very shell under test: a test
// that reached the real systemctl started a real unit (and raised a
// polkit password prompt), and one that dialed the real session bus or
// sway socket would act on the person's session. So, in tests:
//
//   - a program runs only from the test's temporary directory (where a
//     test writes its fakes, os.TempDir and so t.TempDir), from a
//     directory a test allowed with AllowDir, or when it is one of a few
//     harmless tools (sh, true, sleep, and the like). Anything else
//     never starts: Start returns ErrRefused, as for a program that is
//     not installed, and a line on standard error names it. The code
//     under test needs a fake for it.
//   - LookPath finds programs only there, so code that looks for an
//     installed tool (basalt, pkexec, gsettings) sees the same answer on
//     every machine: not installed, unless the test put a fake on PATH.
//   - CheckSocket refuses a socket outside those directories: the code
//     sees no bus, compositor or gate, as in a container.
//
// The decision never depends on what the machine has installed, so a test
// that passes in CI passes on a desktop with Basalt, and the other way
// round. TestNoDirectExec keeps os/exec's Command, CommandContext and
// LookPath out of the rest of the code.
package host

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// inTest: this process is a test binary. A variable so this package's own
// tests can look at both behaviors.
var inTest = testing.Testing()

// live: a test the person opted into reaches the machine (Live).
var live atomic.Bool

// guarded reports whether the rules for tests apply now.
func guarded() bool { return inTest && !live.Load() }

// Live lets the calling test reach the machine's programs and sockets
// until it ends: only for a test that runs on purpose against a real
// session and is skipped unless the person asks for it (an environment
// variable such as BASALT_LIVE_SYSTEMD_RUN=1, in the lab VM).
func Live(t testing.TB) {
	t.Helper()
	live.Store(true)
	t.Cleanup(func() { live.Store(false) })
}

// harmless are programs a test may run from the system: shells and tools
// that touch nothing outside what their arguments name, and dbus-daemon,
// which the fakes start as a private bus with a configuration of their
// own in the test's directory (internal/bluez/fakebluez).
var harmless = map[string]bool{
	"sh": true, "bash": true, "true": true, "false": true, "sleep": true,
	"cat": true, "echo": true, "printf": true, "dbus-daemon": true,
}

var (
	mu      sync.Mutex
	allowed []string
)

// AllowDir lets a test binary run programs and reach sockets under dir, a
// fake's directory outside the temporary directory. Outside tests it does
// nothing.
func AllowDir(dir string) {
	if !inTest {
		return
	}
	if abs, err := filepath.Abs(dir); err == nil {
		mu.Lock()
		allowed = append(allowed, abs)
		mu.Unlock()
	}
}

// roots are the directories a test may use: the temporary directory and
// what AllowDir added.
func roots() []string {
	mu.Lock()
	defer mu.Unlock()
	out := []string{os.TempDir()}
	if r, err := filepath.EvalSymlinks(os.TempDir()); err == nil {
		out = append(out, r)
	}
	return append(out, allowed...)
}

// under reports whether path is inside one of the test's directories.
func under(path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	for _, r := range roots() {
		r = filepath.Clean(r)
		if abs == r || strings.HasPrefix(abs, r+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// ErrRefused is LookPath's and CheckSocket's error in a test binary for
// what belongs to the machine.
var ErrRefused = errors.New("not reached from a test: it belongs to the machine the test runs on")

// lookInTest is LookPath in a test binary: a name with a slash must be in
// the test's directories (or a harmless tool), a bare name is searched
// only in the PATH entries inside them (or found as a harmless tool).
func lookInTest(file string) (string, error) {
	if strings.Contains(file, "/") {
		if under(file) || harmless[filepath.Base(file)] {
			return exec.LookPath(file)
		}
		return "", &exec.Error{Name: file, Err: ErrRefused}
	}
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if d == "" || !under(d) {
			continue
		}
		if p, err := exec.LookPath(filepath.Join(d, file)); err == nil {
			return p, nil
		}
	}
	if harmless[file] {
		return exec.LookPath(file)
	}
	return "", &exec.Error{Name: file, Err: exec.ErrNotFound}
}

// LookPath is exec.LookPath; in a test binary it finds only the test's
// fakes and the harmless tools.
func LookPath(file string) (string, error) {
	if !guarded() {
		return exec.LookPath(file)
	}
	return lookInTest(file)
}

// refuse marks cmd as refused in a test binary when its program belongs
// to the machine: the Cmd keeps its arguments (a test may look at what
// would run) but never starts; Start, Run and Output return the error.
func refuse(cmd *exec.Cmd, name string) *exec.Cmd {
	p, err := lookInTest(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "host: a test asked for %q, a program of the machine it runs on: refused "+
			"(give the code under test a fake: CONTRIBUTING.md, Tests)\n", name)
		cmd.Err = &exec.Error{Name: name, Err: ErrRefused}
		return cmd
	}
	cmd.Path, cmd.Err = p, nil
	return cmd
}

// Command is exec.Command; in a test binary a program that is not a fake
// of the test or a harmless tool never starts (its error is ErrRefused).
func Command(name string, arg ...string) *exec.Cmd {
	cmd := exec.Command(name, arg...)
	if guarded() {
		return refuse(cmd, name)
	}
	return cmd
}

// CommandContext is exec.CommandContext, with Command's rule in tests.
func CommandContext(ctx context.Context, name string, arg ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, arg...)
	if guarded() {
		return refuse(cmd, name)
	}
	return cmd
}

// CheckSocket says whether the Unix socket at path may be dialed: always
// outside tests; in a test binary only inside the test's directories (an
// abstract socket, "@name", never).
func CheckSocket(path string) error {
	if !guarded() {
		return nil
	}
	if path == "" || strings.HasPrefix(path, "@") || !under(path) {
		return fmt.Errorf("socket %q: %w", path, ErrRefused)
	}
	return nil
}
