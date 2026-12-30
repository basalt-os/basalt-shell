package shell

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/basalt-os/basalt-shell/internal/host"
	"github.com/basalt-os/basalt-shell/internal/i18n"
	"github.com/basalt-os/basalt-shell/internal/idlelock"
	"github.com/basalt-os/basalt-shell/internal/userunit"
)

// Screen lock: Settings, Screen lock. How long the session waits, idle,
// before it locks and before it turns the screens off; the lock before
// sleep is always on and only shown. The person's times live in
// ~/.config/basalt/screen-lock.conf (internal/idlelock, written only
// here), capped by the machine's optional policy
// /etc/basalt/screen-lock.conf (root's).
//
// Who runs the idle process: the user unit basalt-idle.service, started
// by basalt-session-init in a desktop session (never a nested or a
// headless one); its script reads the two files, applies the same rules
// and runs swayidle. systemd restarts it when it dies, and turns the
// screens on whenever it stops. The daemon restarts the unit after a
// change (by name, through systemctl: systemd stops the unit's own
// processes) and reads the running swayidle's command line back for the
// effective times, so what Settings and `basalt-shell idle` show is what
// runs, not only what was saved.
//
// Who may do what:
//
//   - Anyone in the session (agents and `basalt-shell idle` included)
//     reads idle.state: the times, the policy, what runs.
//   - The person (the shell UI, Settings) changes the times with
//     idle.set: never right after agent input, each change audited. No
//     typed action or MCP tool changes them, so an agent cannot lengthen
//     or turn off the lock.

// IdleUnit is the user unit that runs swayidle.
const IdleUnit = "basalt-idle.service"

// idleSystemd talks to the user manager about the idle unit (a fake in
// the tests).
type idleSystemd interface {
	// Restart restarts the unit (and clears an earlier failure).
	Restart(ctx context.Context) error
	// Main returns the unit's main process, 0 when it is not running.
	Main(ctx context.Context) (int, error)
}

type systemctlIdle struct{}

func (systemctlIdle) run(ctx context.Context, args ...string) (string, error) {
	rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var out, errb bytes.Buffer
	cmd := host.CommandContext(rctx, userunit.Systemctl, append([]string{"--user"}, args...)...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if s := strings.TrimSpace(errb.String()); s != "" {
			return "", errors.New(s)
		}
		return "", err
	}
	return out.String(), nil
}

func (s systemctlIdle) Restart(ctx context.Context) error {
	_, _ = s.run(ctx, "reset-failed", IdleUnit)
	_, err := s.run(ctx, "restart", IdleUnit)
	return err
}

func (s systemctlIdle) Main(ctx context.Context) (int, error) {
	out, err := s.run(ctx, "show", "--property=MainPID", "--value", IdleUnit)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
}

// idleUnit is the user manager (a fake in the tests).
var idleUnit idleSystemd = systemctlIdle{}

// idleProcess reads a process's program name and arguments (a fake in
// the tests).
var idleProcess = func(pid int) (comm string, argv []string, err error) {
	c, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
	if err != nil {
		return "", nil, err
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return "", nil, err
	}
	b = bytes.TrimRight(b, "\x00")
	return strings.TrimSpace(string(c)), strings.Split(string(b), "\x00"), nil
}

// idlePolicyPath is the machine policy (a test file in the tests).
var idlePolicyPath = idlelock.PolicyPath

// idleOthers lists the swayidle processes of this session that do not
// run in the unit (a test list in the tests): one started by an older
// basalt-session-init before an update, or by its fallback. They are only
// read, never stopped: the person ends them by logging out.
var idleOthers = func(exclude int) []int {
	ents, err := os.ReadDir(procDir)
	if err != nil {
		return nil
	}
	uid := os.Getuid()
	display := os.Getenv("WAYLAND_DISPLAY")
	var out []int
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == exclude || pid == os.Getpid() {
			continue
		}
		dir := filepath.Join(procDir, e.Name())
		st, err := os.Stat(dir)
		if err != nil {
			continue
		}
		if sys, ok := st.Sys().(*syscall.Stat_t); !ok || int(sys.Uid) != uid {
			continue
		}
		comm, err := os.ReadFile(filepath.Join(dir, "comm"))
		if err != nil || strings.TrimSpace(string(comm)) != "swayidle" {
			continue
		}
		// Another session of the same person (another display) is not
		// this one's; an environment that cannot be read counts.
		if env, err := os.ReadFile(filepath.Join(dir, "environ")); err == nil && display != "" {
			if wd := envValue(env, "WAYLAND_DISPLAY"); wd != "" && wd != display {
				continue
			}
		}
		out = append(out, pid)
	}
	sort.Ints(out)
	return out
}

// envValue reads one variable of a /proc/PID/environ.
func envValue(env []byte, key string) string {
	for _, kv := range bytes.Split(env, []byte{0}) {
		if k, v, ok := strings.Cut(string(kv), "="); ok && k == key {
			return v
		}
	}
	return ""
}

// idleWatchEvery is how often the daemon looks at the unit; idleRetryEvery
// is the least time between two restarts of a unit that is not running.
var (
	idleWatchEvery = 30 * time.Second
	idleRetryEvery = 30 * time.Second
)

// idleState serializes the changes and remembers the repairs.
type idleState struct {
	mu         sync.Mutex
	lastRepair time.Time
	// down: the last look found no swayidle in the unit (an outage,
	// audited once when it starts and once when it ends).
	down        bool
	downSince   time.Time
	lastRestart time.Time
	// starting: the unit's main process seen last time was not swayidle
	// yet (the script runs a moment before it becomes swayidle).
	starting int
}

// IdleOther is a swayidle of this session outside the unit.
type IdleOther struct {
	PID       int               `json:"pid"`
	Effective *idlelock.Running `json:"effective"`
}

// IdleView is idle.state.
type IdleView struct {
	// Session: this session has an idle lock (a desktop session; not a
	// nested or headless one).
	Session bool `json:"session"`
	// Settings are the times saved, within the policy (minutes, 0 never).
	Settings idlelock.Settings `json:"settings"`
	Policy   idlelock.Policy   `json:"policy"`
	// The times offered, each with whether the policy allows it.
	LockChoices      []idlelock.Choice `json:"lock_choices"`
	ScreenOffChoices []idlelock.Choice `json:"screen_off_choices"`
	// LockBeforeSleep is always on; shown, never changed.
	LockBeforeSleep bool `json:"lock_before_sleep"`
	// Running: swayidle runs in the unit; PID is its process, Unit what
	// it uses.
	Running bool              `json:"running"`
	PID     int               `json:"pid,omitempty"`
	Unit    *idlelock.Running `json:"unit"`
	// Others are swayidle processes of this session outside the unit.
	Others []IdleOther `json:"others,omitempty"`
	// Effective is what the session does, every idle process together
	// (nil when none runs).
	Effective *idlelock.Running `json:"effective"`
	// Matches: the session does what was saved (the unit runs the saved
	// times and no other process changes them).
	Matches  bool     `json:"matches"`
	Problems []string `json:"problems,omitempty"`
}

func (c *Core) idlePath() string { return idlelock.Path(c.ConfigDir) }

// idleRunning finds the unit's swayidle and what it runs.
func idleRunning(ctx context.Context) (int, *idlelock.Running, error) {
	pid, err := idleUnit.Main(ctx)
	if err != nil {
		return 0, nil, err
	}
	if pid <= 0 {
		return 0, nil, nil
	}
	r, ok, err := idleArgs(pid)
	if !ok {
		return pid, nil, err
	}
	return pid, r, err
}

// idleArgs reads what a swayidle process runs; ok is false when the
// process is not swayidle (yet).
func idleArgs(pid int) (*idlelock.Running, bool, error) {
	comm, argv, err := idleProcess(pid)
	if err != nil {
		return nil, false, err
	}
	if comm != "swayidle" || len(argv) == 0 {
		return nil, false, nil
	}
	r, err := idlelock.ParseCommandLine(argv[1:])
	if err != nil {
		return nil, true, err
	}
	return &r, true, nil
}

// idleMatches reports whether a running swayidle uses the saved times.
func idleMatches(s idlelock.Settings, r *idlelock.Running) bool {
	return r != nil && r.LockSeconds == s.LockMinutes*60 && r.ScreenOffSeconds == s.ScreenOffMinutes*60 &&
		r.LockBeforeSleep && r.LockOnRequest
}

// idleLoad reads the saved times and the policy, and brings the saved
// times within the policy (a policy added or tightened since they were
// saved): the file is rewritten and the change audited.
func (c *Core) idleLoad() (idlelock.Settings, idlelock.Policy, []string, bool) {
	s, problems, err := idlelock.LoadSettings(c.idlePath())
	if err != nil {
		problems = append(problems, err.Error())
	}
	p := idlelock.LoadPolicy(idlePolicyPath)
	cs, changed := idlelock.Clamp(s, p)
	if changed {
		if err := idlelock.Save(c.idlePath(), cs); err != nil {
			problems = append(problems, err.Error())
		}
		_, _ = c.Audit.Append(actScreenLock, "apply", "daemon", "screen lock time limited by this computer's policy",
			map[string]any{"op": "idle.clamp", "ok": true, "lock_minutes": cs.LockMinutes, "screen_off_minutes": cs.ScreenOffMinutes})
	}
	return cs, p, problems, changed
}

// IdleState is idle.state. It also repairs: a unit without swayidle is
// restarted (rate limited, as the watcher does), and one whose swayidle
// does not use the saved times (the policy changed, the unit was started
// before the last save) is restarted at most every ten seconds.
func (c *Core) IdleState(ctx context.Context) IdleView {
	c.idle.mu.Lock()
	defer c.idle.mu.Unlock()
	s, p, problems, _ := c.idleLoad()
	v := c.idleView(ctx, s, p, problems)
	switch {
	case !c.IdleLock:
	case !v.Running:
		if c.idleRepairLocked(ctx) {
			v = c.idleWait(ctx, s, p, problems)
		}
	case !idleMatches(s, v.Unit) && time.Since(c.idle.lastRepair) > 10*time.Second:
		c.idle.lastRepair = time.Now()
		if err := idleUnit.Restart(ctx); err == nil {
			v = c.idleWait(ctx, s, p, problems)
		}
	}
	return v
}

func (c *Core) idleView(ctx context.Context, s idlelock.Settings, p idlelock.Policy, problems []string) IdleView {
	v := IdleView{Session: c.IdleLock, Settings: s, Policy: p, LockBeforeSleep: true,
		LockChoices: idlelock.LockChoices(p, s.LockMinutes), ScreenOffChoices: idlelock.ScreenOffChoices(s.ScreenOffMinutes),
		Problems: append([]string{}, problems...)}
	if !c.IdleLock {
		return v
	}
	pid, r, err := idleRunning(ctx)
	if err != nil {
		v.Problems = append(v.Problems, err.Error())
	}
	v.PID, v.Unit = pid, r
	v.Running = r != nil
	var all []idlelock.Running
	if r != nil {
		all = append(all, *r)
	}
	for _, o := range idleOthers(pid) {
		or, ok, _ := idleArgs(o)
		if !ok || or == nil {
			continue
		}
		v.Others = append(v.Others, IdleOther{PID: o, Effective: or})
		all = append(all, *or)
	}
	if len(all) > 0 {
		e := idlelock.Combine(all...)
		v.Effective = &e
	}
	v.Matches = idleMatches(s, r) && v.Effective != nil && *v.Effective == *r
	if !v.Running {
		v.Problems = append(v.Problems, i18n.G("The idle lock is not running. Basalt is starting it again."))
	}
	for _, o := range v.Others {
		v.Problems = append(v.Problems, i18n.G("Another idle process runs outside Basalt's idle lock (swayidle, process %d), for example one started before an update. The screen locks at the earliest time of the two. Log out and in to end it.", o.PID))
	}
	return v
}

// idleWait waits (up to three seconds) for the restarted unit's swayidle
// to run with the saved times.
func (c *Core) idleWait(ctx context.Context, s idlelock.Settings, p idlelock.Policy, problems []string) IdleView {
	var v IdleView
	for i := 0; i < 30; i++ {
		v = c.idleView(ctx, s, p, problems)
		if v.Running && idleMatches(s, v.Unit) {
			return v
		}
		select {
		case <-ctx.Done():
			return v
		case <-time.After(100 * time.Millisecond):
		}
	}
	return v
}

// idleRepairLocked looks at the unit and, when no swayidle runs in it
// (stopped, failed after too many restarts, skipped at the start), clears
// the failure and starts it again, at most once every idleRetryEvery. The
// outage is audited once when it starts and once when it ends. It reports
// whether it restarted the unit. c.idle.mu is held.
func (c *Core) idleRepairLocked(ctx context.Context) bool {
	if !c.IdleLock {
		return false
	}
	pid, r, err := idleRunning(ctx)
	if r != nil {
		c.idle.starting = 0
		if c.idle.down {
			c.idle.down = false
			_, _ = c.Audit.Append(actScreenLock, "apply", "daemon", "idle lock running again",
				map[string]any{"op": "idle.repair", "ok": true, "down_seconds": int(time.Since(c.idle.downSince).Seconds())})
			c.idleAnnounceLocked(ctx)
		}
		return false
	}
	// The script, a moment before it becomes swayidle: give it one look.
	if pid > 0 && err == nil && c.idle.starting != pid {
		c.idle.starting = pid
		return false
	}
	if !c.idle.down {
		c.idle.down, c.idle.downSince = true, time.Now()
		_, _ = c.Audit.Append(actScreenLock, "apply", "daemon", "idle lock not running: starting it again",
			map[string]any{"op": "idle.repair", "ok": false})
		log.Printf("idle lock: %s has no swayidle; starting it again", IdleUnit)
		c.idleAnnounceLocked(ctx)
	}
	if !c.idle.lastRestart.IsZero() && time.Since(c.idle.lastRestart) < idleRetryEvery {
		return false
	}
	c.idle.lastRestart = time.Now()
	c.idle.starting = 0
	if err := idleUnit.Restart(ctx); err != nil {
		log.Printf("idle lock: restart %s: %v", IdleUnit, err)
		return false
	}
	return true
}

// idleAnnounceLocked sends the state to Settings. c.idle.mu is held.
func (c *Core) idleAnnounceLocked(ctx context.Context) {
	s, p, problems, _ := c.idleLoad()
	c.Broadcast("idle", c.idleView(ctx, s, p, problems))
}

// idleCheck is one look of the watcher.
func (c *Core) idleCheck(ctx context.Context) {
	c.idle.mu.Lock()
	defer c.idle.mu.Unlock()
	if c.idleRepairLocked(ctx) {
		// One more look right away: up again ends the outage now.
		time.Sleep(500 * time.Millisecond)
		c.idleRepairLocked(ctx)
	}
}

// ApplyIdle runs when the daemon starts: the saved times within the
// policy, and the session's swayidle running on them.
func (c *Core) ApplyIdle(ctx context.Context) {
	if !c.IdleLock {
		return
	}
	_ = c.IdleState(ctx)
}

// WatchIdle keeps the session's idle lock running: every idleWatchEvery
// it looks at the unit and starts it again when no swayidle runs in it.
// Nothing else would: systemd gives up on a unit that failed too often,
// does not restart one skipped at its start or stopped by hand.
func (c *Core) WatchIdle(ctx context.Context) {
	if !c.IdleLock {
		return
	}
	t := time.NewTicker(idleWatchEvery)
	defer t.Stop()
	for {
		c.idleCheck(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// IdleChange is idle.set's arguments: the times to change, in minutes
// (0: never); a time left out keeps its value.
type IdleChange struct {
	LockMinutes      *int `json:"lock_minutes"`
	ScreenOffMinutes *int `json:"screen_off_minutes"`
}

// SetIdle saves the person's times and restarts the session's swayidle
// with them.
func (c *Core) SetIdle(ctx context.Context, actor string, ch IdleChange) (IdleView, error) {
	c.idle.mu.Lock()
	defer c.idle.mu.Unlock()
	s, p, problems, _ := c.idleLoad()
	if ch.LockMinutes == nil && ch.ScreenOffMinutes == nil {
		return c.idleView(ctx, s, p, problems), errors.New("idle.set: no change")
	}
	next := s
	if ch.LockMinutes != nil {
		next.LockMinutes = *ch.LockMinutes
	}
	if ch.ScreenOffMinutes != nil {
		next.ScreenOffMinutes = *ch.ScreenOffMinutes
	}
	if err := next.Validate(); err != nil {
		return c.idleView(ctx, s, p, problems), errors.New(i18n.G("Choose a time from 1 to 1440 minutes, or Never."))
	}
	if !p.LockAllowed(next.LockMinutes) {
		_, _ = c.Audit.Append(actScreenLock, "refuse", actor, "screen lock time over this computer's policy",
			map[string]any{"op": "idle.set", "ok": false, "lock_minutes": next.LockMinutes})
		return c.idleView(ctx, s, p, problems), errors.New(i18n.G("That time is limited by this computer's policy."))
	}
	if err := idlelock.Save(c.idlePath(), next); err != nil {
		return c.idleView(ctx, s, p, problems), err
	}
	var restartErr error
	if c.IdleLock {
		restartErr = idleUnit.Restart(ctx)
	}
	_, _ = c.Audit.Append(actScreenLock, "ui", actor, "screen lock times changed",
		map[string]any{"op": "idle.set", "ok": restartErr == nil, "lock_minutes": next.LockMinutes, "screen_off_minutes": next.ScreenOffMinutes,
			"before_lock_minutes": s.LockMinutes, "before_screen_off_minutes": s.ScreenOffMinutes})
	v := c.idleView(ctx, next, p, problems)
	if c.IdleLock && restartErr == nil {
		v = c.idleWait(ctx, next, p, problems)
	}
	c.Broadcast("idle", v)
	if restartErr != nil {
		return v, errors.New(i18n.G("Saved, but the idle lock could not be restarted: %s", restartErr.Error()))
	}
	return v, nil
}

// IdleReportView is `basalt-shell idle`: the times in effect, in a form
// to keep as a record.
type IdleReportView struct {
	Time string `json:"time"`
	Host string `json:"host"`
	User string `json:"user"`
	// IdleProcess: "running", "not running", or "none in this session"
	// (nested or headless).
	IdleProcess string `json:"idle_process"`
	PID         int    `json:"pid,omitempty"`
	// LockAfterMinutes and ScreenOffAfterMinutes are what the session
	// does, every idle process together (0: never); nil when none runs.
	LockAfterMinutes      *float64 `json:"lock_after_minutes"`
	ScreenOffAfterMinutes *float64 `json:"screen_off_after_minutes"`
	LockBeforeSleep       bool     `json:"lock_before_sleep"`
	LockOnRequest         bool     `json:"lock_on_request"`
	// Saved: the person's times (minutes, 0 never).
	SavedLockMinutes      int  `json:"saved_lock_minutes"`
	SavedScreenOffMinutes int  `json:"saved_screen_off_minutes"`
	MatchesSaved          bool `json:"matches_saved"`
	// Others are idle processes of this session outside the unit; the
	// times above already take them into account.
	Others []IdleReportOther `json:"other_idle_processes,omitempty"`
	// Policy: the computer's cap (/etc/basalt/screen-lock.conf).
	PolicyFile        string   `json:"policy_file"`
	PolicyApplies     bool     `json:"policy_applies"`
	PolicyMaxLock     int      `json:"policy_max_lock_minutes,omitempty"`
	PolicyAllowsNever bool     `json:"policy_allows_never"`
	Problems          []string `json:"problems,omitempty"`
}

// IdleReportOther is one idle process outside the unit.
type IdleReportOther struct {
	PID                   int     `json:"pid"`
	LockAfterMinutes      float64 `json:"lock_after_minutes"`
	ScreenOffAfterMinutes float64 `json:"screen_off_after_minutes"`
}

// IdleReport builds the record from idle.state.
func IdleReport(v IdleView, now time.Time) IdleReportView {
	host, _ := os.Hostname()
	user := os.Getenv("USER")
	r := IdleReportView{Time: now.Format(time.RFC3339), Host: host, User: user,
		SavedLockMinutes: v.Settings.LockMinutes, SavedScreenOffMinutes: v.Settings.ScreenOffMinutes,
		MatchesSaved: v.Matches, PolicyFile: idlelock.PolicyPath, PolicyApplies: v.Policy.Present,
		PolicyMaxLock: v.Policy.MaxLockMinutes, PolicyAllowsNever: v.Policy.NeverAllowed,
		Problems: append(append([]string{}, v.Problems...), v.Policy.Problems...)}
	switch {
	case !v.Session:
		r.IdleProcess = "none in this session"
		return r
	case v.Running:
		r.IdleProcess = "running"
		r.PID = v.PID
	default:
		r.IdleProcess = "not running"
	}
	// What the session does: the unit's swayidle and any other together.
	if v.Effective != nil {
		l, o := float64(v.Effective.LockSeconds)/60, float64(v.Effective.ScreenOffSeconds)/60
		r.LockAfterMinutes, r.ScreenOffAfterMinutes = &l, &o
		r.LockBeforeSleep, r.LockOnRequest = v.Effective.LockBeforeSleep, v.Effective.LockOnRequest
	}
	for _, o := range v.Others {
		if o.Effective != nil {
			r.Others = append(r.Others, IdleReportOther{PID: o.PID, LockAfterMinutes: float64(o.Effective.LockSeconds) / 60,
				ScreenOffAfterMinutes: float64(o.Effective.ScreenOffSeconds) / 60})
		}
	}
	return r
}

// IdleReportText is the plain text record (English: a stable format to
// keep or compare).
func IdleReportText(r IdleReportView) string {
	mins := func(p *float64) string {
		if p == nil {
			return "unknown (no idle process)"
		}
		if *p == 0 {
			return "never"
		}
		return strconv.FormatFloat(*p, 'f', -1, 64) + " min"
	}
	saved := func(m int) string {
		if m == 0 {
			return "never"
		}
		return strconv.Itoa(m) + " min"
	}
	yes := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Screen lock (%s, user %s, %s)\n", r.Host, r.User, r.Time)
	fmt.Fprintf(&b, "  Idle process:         %s", r.IdleProcess)
	if r.PID > 0 {
		fmt.Fprintf(&b, " (swayidle, pid %d)", r.PID)
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "  Lock after idle:      %s\n", mins(r.LockAfterMinutes))
	fmt.Fprintf(&b, "  Screen off after:     %s\n", mins(r.ScreenOffAfterMinutes))
	if r.LockAfterMinutes != nil {
		fmt.Fprintf(&b, "  Lock before sleep:    %s\n", yes(r.LockBeforeSleep))
		fmt.Fprintf(&b, "  Lock on request:      %s (loginctl lock-session)\n", yes(r.LockOnRequest))
	} else {
		b.WriteString("  Lock before sleep:    unknown (no idle process)\n")
	}
	for _, o := range r.Others {
		l, s := o.LockAfterMinutes, o.ScreenOffAfterMinutes
		fmt.Fprintf(&b, "  Other idle process:   swayidle, pid %d, outside basalt-idle.service (lock %s, screen off %s; counted above)\n", o.PID, mins(&l), mins(&s))
	}
	fmt.Fprintf(&b, "  Saved setting:        lock %s, screen off %s (in effect: %s)\n", saved(r.SavedLockMinutes), saved(r.SavedScreenOffMinutes), yes(r.MatchesSaved))
	if r.PolicyApplies {
		max := "none"
		if r.PolicyMaxLock > 0 {
			max = strconv.Itoa(r.PolicyMaxLock) + " min"
		}
		fmt.Fprintf(&b, "  Computer policy:      %s (maximum lock time %s, never allowed: %s)\n", r.PolicyFile, max, yes(r.PolicyAllowsNever))
	} else {
		fmt.Fprintf(&b, "  Computer policy:      none (%s not present)\n", r.PolicyFile)
	}
	for _, p := range r.Problems {
		fmt.Fprintf(&b, "  Note:                 %s\n", p)
	}
	return b.String()
}
