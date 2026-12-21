package idlelock

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseSettings(t *testing.T) {
	cases := []struct {
		text     string
		want     Settings
		problems int
	}{
		{"", Defaults(), 0},
		{"lock_minutes = 5\nscreen_off_minutes = 2\n", Settings{5, 2}, 0},
		{"# comment\nlock_minutes=never # off\n", Settings{Never, Never}, 0},
		{"LOCK_MINUTES = NEVER\n", Settings{Never, Never}, 0},
		{"lock_minutes = 0\n", Defaults(), 1},
		{"lock_minutes = 1441\n", Defaults(), 1},
		{"lock_minutes = -3\nscreen_off_minutes = soon\n", Defaults(), 2},
		{"lock_minutes = 5\nlock_minutes = 10\n", Settings{10, Never}, 0},
		{"color = red\n", Defaults(), 1},
		{"just words\n", Defaults(), 1},
	}
	for _, c := range cases {
		got, problems := ParseSettings(c.text)
		if got != c.want || len(problems) != c.problems {
			t.Errorf("ParseSettings(%q) = %+v %v, want %+v and %d problems", c.text, got, problems, c.want, c.problems)
		}
	}
}

func TestFormatRoundTrip(t *testing.T) {
	for _, s := range []Settings{Defaults(), {1, 30}, {Never, 5}, {1440, Never}} {
		got, problems := ParseSettings(Format(s))
		if got != s || len(problems) != 0 {
			t.Errorf("round trip of %+v: %+v %v", s, got, problems)
		}
	}
}

func TestParsePolicy(t *testing.T) {
	cases := []struct {
		text     string
		max      int
		never    bool
		problems int
	}{
		{"", 0, true, 0},
		{"allow_never = yes\n", 0, true, 0},
		{"allow_never = no\n", 0, false, 0},
		{"allow_never = maybe\n", 0, false, 1},
		{"max_lock_minutes = 10\n", 10, false, 0},
		{"max_lock_minutes = 10\nallow_never = yes\n", 10, false, 0},
		{"max_lock_minutes = 0\n", 0, true, 1},
		{"max_lock_minutes = ten\n", 0, true, 1},
	}
	for _, c := range cases {
		p := ParsePolicy(c.text)
		if !p.Present || p.MaxLockMinutes != c.max || p.NeverAllowed != c.never || len(p.Problems) != c.problems {
			t.Errorf("ParsePolicy(%q) = %+v, want max %d never %v, %d problems", c.text, p, c.max, c.never, c.problems)
		}
	}
}

func TestLoadPolicy(t *testing.T) {
	dir := t.TempDir()
	if p := LoadPolicy(filepath.Join(dir, "missing")); p.Present || !p.NeverAllowed || p.MaxLockMinutes != 0 {
		t.Errorf("no file: %+v", p)
	}
	// Present but not a readable file: the strictest reading.
	if p := LoadPolicy(dir); !p.Present || p.NeverAllowed || p.MaxLockMinutes != DefaultLock {
		t.Errorf("unreadable policy: %+v", p)
	}
}

func TestClamp(t *testing.T) {
	cases := []struct {
		s       Settings
		p       Policy
		want    Settings
		changed bool
	}{
		{Settings{30, 5}, NoPolicy(), Settings{30, 5}, false},
		{Settings{Never, 5}, NoPolicy(), Settings{Never, 5}, false},
		{Settings{30, 60}, ParsePolicy("max_lock_minutes = 10"), Settings{10, 60}, true},
		{Settings{10, Never}, ParsePolicy("max_lock_minutes = 10"), Settings{10, Never}, false},
		{Settings{Never, Never}, ParsePolicy("max_lock_minutes = 5"), Settings{5, Never}, true},
		{Settings{Never, Never}, ParsePolicy("allow_never = no"), Settings{DefaultLock, Never}, true},
		{Settings{30, Never}, ParsePolicy("allow_never = no"), Settings{30, Never}, false},
	}
	for _, c := range cases {
		got, changed := Clamp(c.s, c.p)
		if got != c.want || changed != c.changed {
			t.Errorf("Clamp(%+v, %+v) = %+v %v, want %+v %v", c.s, c.p, got, changed, c.want, c.changed)
		}
	}
}

func TestLockChoices(t *testing.T) {
	mins := func(cs []Choice) (all, allowed []int) {
		for _, c := range cs {
			all = append(all, c.Minutes)
			if c.Allowed {
				allowed = append(allowed, c.Minutes)
			}
		}
		return
	}
	all, allowed := mins(LockChoices(NoPolicy(), DefaultLock))
	if !reflect.DeepEqual(all, []int{1, 2, 3, 5, 10, 15, 30, Never}) || !reflect.DeepEqual(all, allowed) {
		t.Errorf("no policy: %v allowed %v", all, allowed)
	}
	// A maximum that is not a choice is offered; above it and never are not allowed.
	all, allowed = mins(LockChoices(ParsePolicy("max_lock_minutes = 4"), 4))
	if !reflect.DeepEqual(all, []int{1, 2, 3, 4, 5, 10, 15, 30, Never}) || !reflect.DeepEqual(allowed, []int{1, 2, 3, 4}) {
		t.Errorf("max 4: %v allowed %v", all, allowed)
	}
	// A value set by hand is shown.
	all, _ = mins(LockChoices(NoPolicy(), 45))
	if !reflect.DeepEqual(all, []int{1, 2, 3, 5, 10, 15, 30, 45, Never}) {
		t.Errorf("by hand: %v", all)
	}
	_, allowed = mins(LockChoices(ParsePolicy("allow_never = no"), 15))
	if allowed[len(allowed)-1] == Never {
		t.Errorf("never allowed although the policy forbids it: %v", allowed)
	}
	all, allowed = mins(ScreenOffChoices(Never))
	if !reflect.DeepEqual(all, allowed) || all[len(all)-1] != Never {
		t.Errorf("screen off: %v allowed %v", all, allowed)
	}
}

func TestParseCommandLine(t *testing.T) {
	r, err := ParseCommandLine(strings.Fields("-w timeout 900 basalt-lock before-sleep basalt-lock lock basalt-lock"))
	if err != nil || r != (Running{LockSeconds: 900, LockBeforeSleep: true, LockOnRequest: true, WaitsForLock: true}) {
		t.Errorf("the default: %+v %v", r, err)
	}
	args := []string{"-w", "timeout", "60", "basalt-lock", "timeout", "120", "/usr/libexec/basalt-shell/basalt-idle screen-off",
		"resume", "/usr/libexec/basalt-shell/basalt-idle screen-on", "before-sleep", "basalt-lock",
		"after-resume", "/usr/libexec/basalt-shell/basalt-idle screen-on", "lock", "basalt-lock"}
	r, err = ParseCommandLine(args)
	if err != nil || r != (Running{LockSeconds: 60, ScreenOffSeconds: 120, LockBeforeSleep: true, LockOnRequest: true, WaitsForLock: true}) {
		t.Errorf("lock and screen off: %+v %v", r, err)
	}
	// Never: no idle timeout, but still before sleep.
	r, err = ParseCommandLine(strings.Fields("-w before-sleep basalt-lock lock basalt-lock"))
	if err != nil || r.LockSeconds != 0 || !r.LockBeforeSleep {
		t.Errorf("never: %+v %v", r, err)
	}
	// Another program in a timeout is not the lock.
	r, _ = ParseCommandLine([]string{"timeout", "60", "notify-send hi"})
	if r.LockSeconds != 0 {
		t.Errorf("a notification read as the lock: %+v", r)
	}
	for _, bad := range [][]string{{"timeout"}, {"timeout", "x", "basalt-lock"}, {"--frobnicate"}, {"before-sleep"}} {
		if _, err := ParseCommandLine(bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

// The unit's script (libexec/basalt-idle) applies the same rules as Clamp
// to the same files.
func TestScriptMatchesClamp(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found")
	}
	script, err := filepath.Abs("../../libexec/basalt-idle")
	if err != nil {
		t.Fatal(err)
	}
	user := []string{"", "lock_minutes = 5\n", "lock_minutes = never\nscreen_off_minutes = 2\n", "lock_minutes = 30\nscreen_off_minutes = 1\n",
		"lock_minutes = 0\n", "lock_minutes = 1441\nscreen_off_minutes = x\n", "# c\nLOCK_MINUTES = Never # off\n", "lock_minutes = 007\n"}
	policies := []string{"-", "", "max_lock_minutes = 10\n", "allow_never = no\n", "max_lock_minutes = 3\nallow_never = yes\n",
		"allow_never = maybe\n", "max_lock_minutes = 0\n", "max_lock_minutes = ten\n"}
	for i, u := range user {
		for j, pol := range policies {
			dir := t.TempDir()
			cfg := filepath.Join(dir, "config")
			if err := os.MkdirAll(filepath.Join(cfg, "basalt"), 0o700); err != nil {
				t.Fatal(err)
			}
			if u != "" {
				if err := os.WriteFile(Path(cfg), []byte(u), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			polPath := filepath.Join(dir, "policy.conf")
			p := NoPolicy()
			if pol != "-" {
				if err := os.WriteFile(polPath, []byte(pol), 0o600); err != nil {
					t.Fatal(err)
				}
				p = LoadPolicy(polPath)
			}
			s, _ := ParseSettings(u)
			want, _ := Clamp(s, p)
			cmd := exec.Command(bash, script, "print")
			cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "XDG_CONFIG_HOME=" + cfg, "BASALT_IDLE_POLICY=" + polPath}
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("user %d policy %d: %v", i, j, err)
			}
			got := strings.Fields(string(out))
			if len(got) < 2 || got[0] != fmt.Sprintf("lock=%d", want.LockMinutes) || got[1] != fmt.Sprintf("screen_off=%d", want.ScreenOffMinutes) {
				t.Errorf("user %q policy %q: script %q, Go %+v", u, pol, strings.TrimSpace(string(out)), want)
			}
		}
	}
}

func TestSaveLoad(t *testing.T) {
	path := Path(t.TempDir())
	if err := Save(path, Settings{3, Never}); err != nil {
		t.Fatal(err)
	}
	s, problems, err := LoadSettings(path)
	if err != nil || len(problems) != 0 || s != (Settings{3, Never}) {
		t.Errorf("load: %+v %v %v", s, problems, err)
	}
	if err := Save(path, Settings{-1, 0}); err == nil {
		t.Error("a negative time was saved")
	}
}

func TestCombine(t *testing.T) {
	unit := Running{LockSeconds: 0, ScreenOffSeconds: 120, LockBeforeSleep: true, LockOnRequest: true, WaitsForLock: true}
	legacy := Running{LockSeconds: 900, LockBeforeSleep: true, LockOnRequest: true, WaitsForLock: true}
	got := Combine(unit, legacy)
	if got != (Running{LockSeconds: 900, ScreenOffSeconds: 120, LockBeforeSleep: true, LockOnRequest: true, WaitsForLock: true}) {
		t.Errorf("never in the unit, 15 min outside: %+v", got)
	}
	if got := Combine(Running{LockSeconds: 60}, Running{LockSeconds: 900}); got.LockSeconds != 60 {
		t.Errorf("the earliest lock wins: %+v", got)
	}
	if got := Combine(); got != (Running{}) {
		t.Errorf("nothing: %+v", got)
	}
}
