package shell

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/idlelock"
)

// fakeIdle is the user manager and basalt-idle.service in the tests: a
// restart "runs" the script, which reads the person's file and the policy
// and becomes swayidle with the effective times.
type fakeIdle struct {
	mu       sync.Mutex
	restarts int
	pid      int
	argv     []string
	fail     bool
	cfg      string // the core's configuration directory
}

var idleFake = &fakeIdle{}

type fakeIdleUnit struct{}

func (fakeIdleUnit) Restart(context.Context) error {
	f := idleFake
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return os.ErrPermission
	}
	f.restarts++
	f.pid = 5000 + f.restarts
	s, _, _ := idlelock.LoadSettings(idlelock.Path(f.cfg))
	s, _ = idlelock.Clamp(s, idlelock.LoadPolicy(idlePolicyPath))
	f.argv = scriptArgv(s)
	return nil
}

func (fakeIdleUnit) Main(context.Context) (int, error) {
	idleFake.mu.Lock()
	defer idleFake.mu.Unlock()
	return idleFake.pid, nil
}

// scriptArgv is the swayidle command line libexec/basalt-idle runs.
func scriptArgv(s idlelock.Settings) []string {
	a := []string{"swayidle", "-w"}
	if s.LockMinutes > 0 {
		a = append(a, "timeout", itoa(s.LockMinutes*60), "basalt-lock")
	}
	if s.ScreenOffMinutes > 0 {
		a = append(a, "timeout", itoa(s.ScreenOffMinutes*60), "/usr/libexec/basalt-shell/basalt-idle screen-off",
			"resume", "/usr/libexec/basalt-shell/basalt-idle screen-on")
	}
	return append(a, "before-sleep", "basalt-lock", "after-resume", "/usr/libexec/basalt-shell/basalt-idle screen-on", "lock", "basalt-lock")
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// withFakeIdle starts a fresh unit running the default times, with this
// test's policy file.
func withFakeIdle(t *testing.T, c *Core, policy string) {
	t.Helper()
	c.IdleLock = true
	oldProc, oldPolicy := idleProcess, idlePolicyPath
	idlePolicyPath = t.TempDir() + "/screen-lock.conf"
	if policy != "" {
		if err := os.WriteFile(idlePolicyPath, []byte(policy), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Remove(c.idlePath())
	idleFake.mu.Lock()
	idleFake.restarts, idleFake.pid, idleFake.fail, idleFake.cfg = 0, 4000, false, c.ConfigDir
	idleFake.argv = scriptArgv(idlelock.Defaults())
	idleFake.mu.Unlock()
	idleProcess = func(pid int) (string, []string, error) {
		idleFake.mu.Lock()
		defer idleFake.mu.Unlock()
		if pid != idleFake.pid {
			return "", nil, os.ErrNotExist
		}
		return "swayidle", append([]string{}, idleFake.argv...), nil
	}
	t.Cleanup(func() { idleProcess, idlePolicyPath = oldProc, oldPolicy })
}

func idleView(t *testing.T, res any) IdleView {
	t.Helper()
	b, _ := json.Marshal(res)
	var v IdleView
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// Anyone in the session reads the times, agents and the command line
// included; what runs is read from swayidle's own command line.
func TestIdleStateForEveryone(t *testing.T) {
	c, _, _ := newCore(t)
	withFakeIdle(t, c, "")
	for _, role := range []string{RoleAgent, RoleUI, RoleSettings} {
		res, err := netCall(netSession(c, role), "idle.state", nil)
		if err != nil {
			t.Fatalf("%s: %v", role, err)
		}
		v := idleView(t, res)
		if !v.Session || !v.Running || v.PID != 4000 || v.Effective == nil || v.Effective.LockSeconds != 900 ||
			v.Effective.ScreenOffSeconds != 0 || !v.Effective.LockBeforeSleep || !v.LockBeforeSleep || !v.Matches ||
			v.Settings != idlelock.Defaults() || v.Policy.Present {
			t.Errorf("%s: %+v (effective %+v)", role, v, v.Effective)
		}
	}
	if idleFake.restarts != 0 {
		t.Errorf("reading restarted the unit %d times", idleFake.restarts)
	}
}

// Agents cannot change the times, even to shorten them: no write reaches
// the file or the unit.
func TestIdleAgentsDenied(t *testing.T) {
	c, _, _ := newCore(t)
	withFakeIdle(t, c, "")
	a := &session{s: &Server{Core: c}, role: RoleAgent, pid: 100, client: "mcp", peer: Peer{Type: "basalt_agent_mcp_t"}}
	for _, args := range []map[string]any{{"lock_minutes": 0}, {"lock_minutes": 30}, {"lock_minutes": 1}, {"screen_off_minutes": 5}} {
		if res, err := netCall(a, "idle.set", args); err == nil {
			t.Errorf("idle.set %v answered an agent: %v", args, res)
		}
	}
	if _, err := os.Stat(c.idlePath()); err == nil {
		t.Error("an agent's change was saved")
	}
	if idleFake.restarts != 0 {
		t.Error("an agent restarted the idle unit")
	}
}

// The person's changes are refused right after agent input.
func TestIdleAfterAgentInput(t *testing.T) {
	c, _, _ := newCore(t)
	withFakeIdle(t, c, "")
	for _, role := range []string{RoleUI, RoleSettings} {
		c.mu.Lock()
		c.lastInput = time.Now()
		c.mu.Unlock()
		if _, err := netCall(netSession(c, role), "idle.set", map[string]any{"lock_minutes": 0}); err == nil || !strings.Contains(err.Error(), "agent input") {
			t.Errorf("%s right after agent input: %v", role, err)
		}
	}
	c.mu.Lock()
	c.lastInput = time.Time{}
	c.mu.Unlock()
	if _, err := os.Stat(c.idlePath()); err == nil || idleFake.restarts != 0 {
		t.Error("a change right after agent input went through")
	}
}

// Settings changes the times: saved, the unit restarted, the running
// swayidle on the new times, an event for the pages, an audit record.
func TestIdleSet(t *testing.T) {
	c, _, _ := newCore(t)
	withFakeIdle(t, c, "")
	events, stop := c.Subscribe()
	defer stop()
	ss := netSession(c, RoleSettings)
	res, err := netCall(ss, "idle.set", map[string]any{"lock_minutes": 1, "screen_off_minutes": 2})
	if err != nil {
		t.Fatal(err)
	}
	v := idleView(t, res)
	if v.Settings != (idlelock.Settings{LockMinutes: 1, ScreenOffMinutes: 2}) || !v.Matches || v.Effective.LockSeconds != 60 || v.Effective.ScreenOffSeconds != 120 {
		t.Fatalf("after the change: %+v %+v", v, v.Effective)
	}
	s, _, _ := idlelock.LoadSettings(c.idlePath())
	if s != v.Settings {
		t.Errorf("saved %+v", s)
	}
	// Never: no idle lock, the lock before sleep stays.
	res, err = netCall(ss, "idle.set", map[string]any{"lock_minutes": 0})
	if err != nil {
		t.Fatal(err)
	}
	v = idleView(t, res)
	if v.Effective.LockSeconds != 0 || !v.Effective.LockBeforeSleep || v.Effective.ScreenOffSeconds != 120 || !v.Matches {
		t.Errorf("never: %+v", v.Effective)
	}
	if idleFake.restarts != 2 {
		t.Errorf("%d restarts for two changes", idleFake.restarts)
	}
	n := 0
	for done := false; !done; {
		select {
		case ev := <-events:
			if ev.Event == "idle" {
				n++
			}
		case <-time.After(100 * time.Millisecond):
			done = true
		}
	}
	if n != 2 {
		t.Errorf("%d idle events for two changes", n)
	}
	recs := c.Audit.Tail(50)
	found := 0
	for _, r := range recs {
		if r.Kind == actScreenLock && r.Actor == ss.actor() {
			found++
		}
	}
	if found != 2 {
		t.Errorf("%d screen lock audit records", found)
	}
	for _, bad := range []map[string]any{{}, {"lock_minutes": -1}, {"lock_minutes": 1441}, {"screen_off_minutes": 100000}} {
		if _, err := netCall(ss, "idle.set", bad); err == nil {
			t.Errorf("idle.set %v accepted", bad)
		}
	}
}

// The machine policy: choices above the maximum and never are not
// allowed, a change over it is refused, and saved times over it are
// brought down when read (the running swayidle follows).
func TestIdlePolicy(t *testing.T) {
	c, _, _ := newCore(t)
	withFakeIdle(t, c, "max_lock_minutes = 10\n")
	ss := netSession(c, RoleSettings)
	// Saved before the policy came: never.
	if err := idlelock.Save(c.idlePath(), idlelock.Settings{LockMinutes: idlelock.Never, ScreenOffMinutes: 3}); err != nil {
		t.Fatal(err)
	}
	res, err := netCall(ss, "idle.state", nil)
	if err != nil {
		t.Fatal(err)
	}
	v := idleView(t, res)
	if v.Settings.LockMinutes != 10 || v.Settings.ScreenOffMinutes != 3 || !v.Policy.Present || v.Policy.NeverAllowed {
		t.Fatalf("clamped: %+v", v)
	}
	if !v.Matches || v.Effective.LockSeconds != 600 || idleFake.restarts != 1 {
		t.Errorf("the running swayidle was not brought within the policy: %+v, %d restarts", v.Effective, idleFake.restarts)
	}
	if s, _, _ := idlelock.LoadSettings(c.idlePath()); s.LockMinutes != 10 {
		t.Errorf("the file keeps %+v", s)
	}
	for _, ch := range v.LockChoices {
		if want := ch.Minutes != idlelock.Never && ch.Minutes <= 10; ch.Allowed != want {
			t.Errorf("choice %d allowed=%v", ch.Minutes, ch.Allowed)
		}
	}
	for _, m := range []int{0, 15, 30} {
		if _, err := netCall(ss, "idle.set", map[string]any{"lock_minutes": m}); err == nil || !strings.Contains(err.Error(), "policy") {
			t.Errorf("lock %d over the policy: %v", m, err)
		}
	}
	if _, err := netCall(ss, "idle.set", map[string]any{"lock_minutes": 5}); err != nil {
		t.Errorf("lock 5 under the policy: %v", err)
	}
}

// A nested or headless session has no idle lock: the times are saved,
// nothing is restarted, the state says so.
func TestIdleNoSession(t *testing.T) {
	c, _, _ := newCore(t)
	withFakeIdle(t, c, "")
	c.IdleLock = false
	res, err := netCall(netSession(c, RoleSettings), "idle.set", map[string]any{"lock_minutes": 5})
	if err != nil {
		t.Fatal(err)
	}
	v := idleView(t, res)
	if v.Session || v.Running || v.Effective != nil || idleFake.restarts != 0 {
		t.Errorf("nested: %+v, %d restarts", v, idleFake.restarts)
	}
	if r := IdleReport(v, time.Now()); r.IdleProcess != "none in this session" || r.LockAfterMinutes != nil {
		t.Errorf("report: %+v", r)
	}
}

// The unit cannot be restarted: the change is saved, the person told.
func TestIdleRestartFails(t *testing.T) {
	c, _, _ := newCore(t)
	withFakeIdle(t, c, "")
	idleFake.mu.Lock()
	idleFake.fail = true
	idleFake.mu.Unlock()
	_, err := netCall(netSession(c, RoleUI), "idle.set", map[string]any{"lock_minutes": 5})
	if err == nil || !strings.Contains(err.Error(), "could not be restarted") {
		t.Errorf("restart failure: %v", err)
	}
	if s, _, _ := idlelock.LoadSettings(c.idlePath()); s.LockMinutes != 5 {
		t.Errorf("not saved: %+v", s)
	}
}

// The record `basalt-shell idle` prints.
func TestIdleReportText(t *testing.T) {
	c, _, _ := newCore(t)
	withFakeIdle(t, c, "max_lock_minutes = 10\n")
	if _, err := c.SetIdle(context.Background(), "ui", IdleChange{LockMinutes: ptr(5), ScreenOffMinutes: ptr(10)}); err != nil {
		t.Fatal(err)
	}
	r := IdleReport(c.IdleState(context.Background()), time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC))
	txt := IdleReportText(r)
	for _, want := range []string{"Idle process:         running (swayidle, pid 5001)", "Lock after idle:      5 min", "Screen off after:     10 min",
		"Lock before sleep:    yes", "lock 5 min, screen off 10 min (in effect: yes)", "maximum lock time 10 min, never allowed: no"} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q in:\n%s", want, txt)
		}
	}
	// Not running.
	idleFake.mu.Lock()
	idleFake.pid = 0
	idleFake.mu.Unlock()
	txt = IdleReportText(IdleReport(c.IdleState(context.Background()), time.Now()))
	if !strings.Contains(txt, "Idle process:         not running") || !strings.Contains(txt, "unknown (no idle process)") {
		t.Errorf("not running:\n%s", txt)
	}
}

func ptr(n int) *int { return &n }
