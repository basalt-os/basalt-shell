package crashreport

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/basalt-os/basalt-shell/internal/host"
)

// Message IDs of the journal entries read here.
const (
	// systemd-coredump: "Process N (comm) of user U dumped core" with the
	// stack trace text.
	msgCoredump = "fc2e22bc6ee647b6b90729ab34a250b1"
	// systemd: a unit's main process exited (EXIT_CODE, EXIT_STATUS).
	msgProcessExit = "98e322203f7a4ed290d09fe03c09fe15"
)

// coredumpFields are the only fields asked of journalctl: never the
// command line, the environment, open files or the maps of the process
// (systemd-coredump also stores those).
var coredumpFields = []string{
	"MESSAGE", "_BOOT_ID", "COREDUMP_EXE", "COREDUMP_COMM", "COREDUMP_UID",
	"COREDUMP_SIGNAL_NAME", "COREDUMP_TIMESTAMP", "COREDUMP_USER_UNIT",
	"COREDUMP_PACKAGE_NAME", "COREDUMP_PACKAGE_VERSION",
}

// ShellUnits are the shell's own user units (their failures and logs are
// read, no other unit's).
var ShellUnits = map[string]string{
	"basalt-shelld.service":   Daemon,
	"basalt-shell-ui.service": ShellUI,
	"basalt-voice.service":    Voice,
}

// settingsUnitPrefix: Settings runs as its own program, in a transient
// unit named after its desktop entry.
const settingsUnitPrefix = "app-basalt-org.basalt.Settings"

// Who is the session's person (the reports are about their desktop) and
// the login screen's account.
type Who struct {
	UID        int
	GreeterUID int // -1 when the login screen's account is unknown
}

// Journal reads crash events. Run is journalctl (tests replace it).
type Journal struct {
	Who Who
	Run func(ctx context.Context, args ...string) ([]byte, error)
}

// NewJournal reads the real journal.
func NewJournal(who Who) *Journal {
	return &Journal{Who: who, Run: func(ctx context.Context, args ...string) ([]byte, error) {
		cmd := host.CommandContext(ctx, "journalctl", args...)
		var out bytes.Buffer
		cmd.Stdout = &out
		err := cmd.Run()
		return out.Bytes(), err
	}}
}

// Events returns the crashes since a time (and up to now): coredumps of
// the desktop's programs, kernel segfault lines of them (a system without
// systemd-coredump), and the shell's units killed by a signal.
func (j *Journal) Events(ctx context.Context, since time.Time) []Event {
	s := "--since=@" + strconv.FormatInt(since.Unix(), 10)
	var out []Event
	if b, err := j.Run(ctx, "-a", "-q", "--no-pager", "-o", "json", s,
		"--output-fields="+strings.Join(coredumpFields, ","), "MESSAGE_ID="+msgCoredump); err == nil || len(b) > 0 {
		for _, rec := range records(b) {
			if e, ok := j.fromCoredump(rec); ok {
				out = append(out, e)
			}
		}
	}
	if b, err := j.Run(ctx, "-q", "--no-pager", "-k", "-o", "json", s,
		"--output-fields=MESSAGE,_BOOT_ID", "--grep=segfault at"); err == nil || len(b) > 0 {
		for _, rec := range records(b) {
			if e, ok := fromKernel(rec); ok {
				out = append(out, e)
			}
		}
	}
	if b, err := j.Run(ctx, "-q", "--no-pager", "--user", "-o", "json", s,
		"--output-fields=USER_UNIT,EXIT_CODE,EXIT_STATUS,_BOOT_ID", "MESSAGE_ID="+msgProcessExit); err == nil || len(b) > 0 {
		for _, rec := range records(b) {
			if e, ok := fromUnit(rec); ok {
				out = append(out, e)
			}
		}
	}
	return out
}

// records parses journalctl's JSON lines. A field journalctl could not
// print as text (binary) is skipped.
func records(b []byte) []map[string]string {
	var out []map[string]string
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		var raw map[string]any
		if json.Unmarshal(sc.Bytes(), &raw) != nil {
			continue
		}
		rec := map[string]string{}
		for k, v := range raw {
			if s, ok := v.(string); ok {
				rec[k] = s
			}
		}
		out = append(out, rec)
	}
	return out
}

// usec is a journal timestamp in microseconds.
func usec(s string) time.Time {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}
	}
	return time.UnixMicro(n)
}

func when(rec map[string]string, field string) time.Time {
	if t := usec(rec[field]); !t.IsZero() {
		return t
	}
	return usec(rec["__REALTIME_TIMESTAMP"])
}

// fromCoredump keeps the coredumps of the desktop's programs: the
// person's compositor, shell UI, Settings, daemon and voice service, and
// the login screen's programs.
func (j *Journal) fromCoredump(rec map[string]string) (Event, bool) {
	uid, err := strconv.Atoi(rec["COREDUMP_UID"])
	if err != nil {
		return Event{}, false
	}
	prog := filepath.Base(rec["COREDUMP_EXE"])
	if prog == "." || prog == "/" {
		prog = rec["COREDUMP_COMM"]
	}
	unit := rec["COREDUMP_USER_UNIT"]
	comp := ""
	switch {
	case j.Who.GreeterUID >= 0 && uid == j.Who.GreeterUID:
		if prog == "sway" || prog == "quickshell" || prog == "qs" || prog == "basalt-greeter" {
			comp = Greeter
		}
	case uid != j.Who.UID:
		return Event{}, false
	case prog == "sway" || prog == "niri":
		comp = Compositor
	case prog == "basalt-shelld":
		comp = Daemon
	case prog == "basalt-voiced":
		comp = Voice
	case prog == "quickshell" || prog == "qs":
		switch {
		case unit == "basalt-shell-ui.service":
			comp = ShellUI
		case strings.HasPrefix(unit, settingsUnitPrefix):
			comp = Settings
		}
	}
	if comp == "" {
		return Event{}, false
	}
	if comp != Settings && ShellUnits[unit] == "" {
		unit = ""
	}
	return Event{
		Time: when(rec, "COREDUMP_TIMESTAMP"), Logged: when(rec, ""), Boot: rec["_BOOT_ID"], Component: comp, Program: prog,
		Package: rec["COREDUMP_PACKAGE_NAME"], Version: rec["COREDUMP_PACKAGE_VERSION"],
		Signal: rec["COREDUMP_SIGNAL_NAME"], Frames: ParseStack(rec["MESSAGE"]), Source: "coredump", Unit: unit,
	}, true
}

// fromKernel keeps the kernel's segfault lines of the desktop's
// programs. The kernel does not say whose process it was, so only the
// programs that are Basalt's alone (and sway, the session's compositor).
func fromKernel(rec map[string]string) (Event, bool) {
	prog, f, ok := ParseSegfault(rec["MESSAGE"])
	if !ok {
		return Event{}, false
	}
	comp := map[string]string{"sway": Compositor, "basalt-shelld": Daemon, "basalt-voiced": Voice}[prog]
	if comp == "" {
		return Event{}, false
	}
	e := Event{Time: when(rec, ""), Logged: when(rec, ""), Boot: rec["_BOOT_ID"], Component: comp, Program: prog, Signal: "SIGSEGV", Source: "kernel"}
	if f.Module != "" {
		e.Frames = []Frame{f}
	}
	return e, true
}

// crashSignals: a unit killed by one of these crashed (SIGKILL and
// SIGTERM are how units are stopped).
var crashSignals = map[string]bool{"SEGV": true, "BUS": true, "ILL": true, "FPE": true, "ABRT": true, "TRAP": true, "SYS": true}

// fromUnit keeps the shell's units whose process was killed by a crash
// signal (a coredump entry, when systemd-coredump ran, replaces it).
func fromUnit(rec map[string]string) (Event, bool) {
	comp := ShellUnits[rec["USER_UNIT"]]
	if comp == "" || (rec["EXIT_CODE"] != "killed" && rec["EXIT_CODE"] != "dumped") || !crashSignals[rec["EXIT_STATUS"]] {
		return Event{}, false
	}
	prog := map[string]string{Daemon: "basalt-shelld", ShellUI: "quickshell", Voice: "basalt-voiced"}[comp]
	return Event{Time: when(rec, ""), Logged: when(rec, ""), Boot: rec["_BOOT_ID"], Component: comp, Program: prog,
		Signal: "SIG" + rec["EXIT_STATUS"], Source: "unit", Unit: rec["USER_UNIT"]}, true
}

// LogLines returns the last lines a component logged before a crash, for
// the report (filtered there): the shell's units only. The compositor's
// own output does not reach the journal; the daemon's lines about it
// (what it last asked the compositor) do.
func (j *Journal) LogLines(ctx context.Context, g *Group, at time.Time) []string {
	unit := g.Unit
	switch g.Component {
	case Compositor:
		unit = "basalt-shelld.service"
	case Greeter:
		return nil
	}
	if unit == "" {
		return nil
	}
	until := "--until=@" + strconv.FormatInt(at.Add(2*time.Second).Unix(), 10)
	since := "--since=@" + strconv.FormatInt(at.Add(-10*time.Minute).Unix(), 10)
	b, _ := j.Run(ctx, "-q", "--no-pager", "--user", "-u", unit, since, until, "-n", "400", "-o", "cat")
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return nil
	}
	return lines
}
