package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// exitRunning is the exit status of a start refused because the shell
// already runs on this display (the user unit does not restart on it).
const exitRunning = 3

// errBusy: another shell UI holds this display's lock.
type errBusy struct{ display string }

func (e errBusy) Error() string { return "the shell UI already runs on " + e.display }

// lockName is the lock file of a Wayland display, in the runtime
// directory: one per display, so a headless session (its own sway, its
// own display) runs next to a desktop session of the same user.
func lockName(runtimeDir, display string) (string, error) {
	if runtimeDir == "" {
		return "", errors.New("XDG_RUNTIME_DIR is not set")
	}
	if display == "" {
		return "", errors.New("WAYLAND_DISPLAY is not set")
	}
	// WAYLAND_DISPLAY is a name in the runtime directory or an absolute
	// path: keep it one file name.
	name := strings.NewReplacer("/", "_", "\x00", "_").Replace(strings.TrimPrefix(filepath.Clean(display), runtimeDir+"/"))
	return filepath.Join(runtimeDir, "basalt-shell-ui."+name+".lock"), nil
}

// lockDisplay takes this display's lock and keeps the descriptor open
// (without close-on-exec), so Quickshell, which replaces this program,
// holds it for as long as it runs.
func lockDisplay() error {
	disp := os.Getenv("WAYLAND_DISPLAY")
	path, err := lockName(os.Getenv("XDG_RUNTIME_DIR"), disp)
	if err != nil {
		return err
	}
	fd, err := syscall.Open(path, syscall.O_RDWR|syscall.O_CREAT|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		syscall.Close(fd)
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return errBusy{display: disp}
		}
		return fmt.Errorf("lock %s: %w", path, err)
	}
	// syscall.Open does not set O_CLOEXEC; make sure anyway.
	if _, _, e := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_SETFD, 0); e != 0 {
		syscall.Close(fd)
		return fmt.Errorf("keep %s open: %v", path, e)
	}
	return nil
}
