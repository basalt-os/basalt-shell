package fakebluez

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/basalt-os/basalt-shell/internal/host"
)

// ErrNoDaemon: dbus-daemon is not installed (tests skip).
var ErrNoDaemon = errors.New("dbus-daemon is not installed")

// StartBus starts a private dbus-daemon listening in dir, with no policy
// but "anyone may talk to anyone": the sender checks under test are the
// shell's own. It returns the bus address and a function that stops it.
func StartBus(dir string) (addr string, stop func(), err error) {
	bin, err := host.LookPath("dbus-daemon")
	if err != nil {
		return "", nil, ErrNoDaemon
	}
	conf := filepath.Join(dir, "bus.conf")
	sock := filepath.Join(dir, "bus")
	body := `<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>session</type>
  <listen>unix:path=` + sock + `</listen>
  <auth>EXTERNAL</auth>
  <policy context="default">
    <allow send_destination="*"/>
    <allow receive_sender="*"/>
    <allow own="*"/>
  </policy>
</busconfig>
`
	if err := os.WriteFile(conf, []byte(body), 0o600); err != nil {
		return "", nil, err
	}
	cmd := host.Command(bin, "--config-file="+conf, "--nofork", "--nopidfile")
	if err := cmd.Start(); err != nil {
		return "", nil, err
	}
	stop = func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }
	for i := 0; i < 200; i++ {
		if _, err := os.Stat(sock); err == nil {
			return "unix:path=" + sock, stop, nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	stop()
	return "", nil, errors.New("dbus-daemon did not start")
}
