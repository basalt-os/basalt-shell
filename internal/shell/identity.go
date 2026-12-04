package shell

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

// Who an agent is.
//
// An agent connection's identity is the process at the other end of the
// socket, as the kernel reports it: SO_PEERCRED's process id together
// with that process's start time (/proc/PID/stat, in clock ticks since
// boot) and the boot it belongs to. The SELinux domain (SO_PEERSEC) is
// part of the actor string next to it. The client's own label (hello's
// "client": "mcp", "ctl") stays in the actor string for the person to
// read, but it decides nothing: two processes that send the same label
// are two agents.
//
// The unit is one process: one `basalt-shell mcp` server (one MCP
// client session, one agent), or one `basalt-shell ctl` call. It is the
// same unit the control sessions are bound to (Control.PID). A process
// keeps its identity across its connections (the MCP server reconnecting
// reads its own records again); a ctl call reads in full only what that
// call itself asked.
//
// A process id alone could be reused: the start time and the boot tell a
// later process with the same id apart. Where the kernel gives a pidfd
// for the peer (SO_PEERPIDFD, Linux 6.5 and later) the start time is
// read while that pidfd shows the process still alive, so the time read
// is the connecting process's own; a peer that is already gone is
// refused. Older kernels fall back to the process id the kernel recorded
// at connect time: a peer that exits before the daemon reads its start
// time, and whose id is taken by a new process in between, would get
// that new process's identity (docs/selinux.md, "Agent identity").

// soPeerPidfd is SO_PEERPIDFD on Linux (6.5 and later).
const soPeerPidfd = 77

// peerProc is where the peer's process is read (not procDir: tests point
// that one at an empty directory).
var peerProc = "/proc"

var (
	bootOnce sync.Once
	thisBoot string
)

// currentBootID is this boot's id (read once; bootID in drivers.go reads
// a file tests may replace).
func currentBootID() string {
	bootOnce.Do(func() {
		b, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
		thisBoot = strings.TrimSpace(string(b))
	})
	return thisBoot
}

// errPeerGone is a peer that exited before its identity could be read.
var errPeerGone = errors.New("the peer process is gone")

// processStart reads the start time of pid (field 22 of /proc/PID/stat,
// clock ticks since boot).
func processStart(pid int) (uint64, error) {
	b, err := os.ReadFile(fmt.Sprintf("%s/%d/stat", peerProc, pid))
	if err != nil {
		return 0, err
	}
	// The command name (field 2) is in parentheses and may hold spaces
	// and parentheses itself: the fields after it start after the last ')'.
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return 0, errors.New("malformed stat")
	}
	f := strings.Fields(s[i+1:])
	// f[0] is field 3 (state); field 22 is f[19].
	if len(f) < 20 {
		return 0, errors.New("malformed stat")
	}
	return strconv.ParseUint(f[19], 10, 64)
}

// identityOf is the opaque identity of a process: a hash of the boot, its
// id and its start time.
func identityOf(pid int, start uint64) string {
	h := sha256.Sum256([]byte(currentBootID() + "|" + strconv.Itoa(pid) + "|" + strconv.FormatUint(start, 10)))
	return hex.EncodeToString(h[:6])
}

// peerStart reads the start time of the peer process on the connection's
// socket fd: through the peer's pidfd when the kernel gives one (the
// process is checked alive after the read), else by the process id.
func peerStart(fd uintptr, pid int) (uint64, error) {
	pidfd, perr := getsockoptInt(fd, syscall.SOL_SOCKET, soPeerPidfd)
	if perr != nil {
		// No SO_PEERPIDFD: the process id the kernel recorded.
		return processStart(pid)
	}
	defer syscall.Close(pidfd)
	start, err := processStart(pid)
	if err != nil {
		return 0, errPeerGone
	}
	// pidfd_send_signal with signal 0: still alive, so pid was still its
	// own when the start time was read.
	if _, _, e := syscall.Syscall6(sysPidfdSendSignal, uintptr(pidfd), 0, 0, 0, 0, 0); e != 0 {
		return 0, errPeerGone
	}
	return start, nil
}

// sysPidfdSendSignal is pidfd_send_signal(2) (the same number on every
// Linux architecture since 5.1).
const sysPidfdSendSignal = 424

func getsockoptInt(fd uintptr, level, opt int) (int, error) {
	var v int32
	n := uint32(4)
	_, _, e := syscall.Syscall6(syscall.SYS_GETSOCKOPT, fd, uintptr(level), uintptr(opt),
		uintptr(unsafe.Pointer(&v)), uintptr(unsafe.Pointer(&n)), 0)
	if e != 0 {
		return 0, e
	}
	return int(v), nil
}
