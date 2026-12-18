package shell

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/timedate"
	"github.com/basalt-os/basalt-shell/internal/timedate/faketimedate"
)

// withFakeTimedate points the daemon at a fake timedated for one test.
func withFakeTimedate(t *testing.T) *faketimedate.Fake {
	t.Helper()
	f := faketimedate.New()
	old := timedateBus
	timedateBus = func(context.Context) (timedate.Bus, func(), error) { return f, func() {}, nil }
	t.Cleanup(func() { timedateBus = old })
	return f
}

var dateTimeWrites = map[string]map[string]any{
	"datetime.ntp":      {"on": false},
	"datetime.timezone": {"zone": "Europe/Lisbon"},
	"datetime.time":     {"date": "2027-01-02", "time": "10:00"},
}

// Agents neither read nor change the system's date and time: no op of
// datetime.* answers them, and nothing reaches timedated.
func TestDateTimeAgentsDenied(t *testing.T) {
	c, _, _ := newCore(t)
	f := withFakeTimedate(t)
	a := &session{s: &Server{Core: c}, role: RoleAgent, pid: 100, client: "mcp", peer: Peer{Type: "basalt_agent_mcp_t"}}
	ops := map[string]map[string]any{"datetime.state": {}, "datetime.zones": {}}
	for op, args := range dateTimeWrites {
		ops[op] = args
	}
	for op, args := range ops {
		if res, err := netCall(a, op, args); err == nil {
			t.Errorf("%s answered an agent: %v", op, res)
		}
	}
	if len(f.Calls) != 0 {
		t.Fatalf("an agent reached timedated: %v", f.Calls)
	}
}

// The person's changes are refused right after agent input (an agent in a
// control session can click in Settings), before timedated is asked.
func TestDateTimeAfterAgentInput(t *testing.T) {
	c, _, _ := newCore(t)
	f := withFakeTimedate(t)
	for _, role := range []string{RoleUI, RoleSettings} {
		ss := netSession(c, role)
		for op, args := range dateTimeWrites {
			c.mu.Lock()
			c.lastInput = time.Now()
			c.mu.Unlock()
			if _, err := netCall(ss, op, args); err == nil || !strings.Contains(err.Error(), "agent input") {
				t.Errorf("%s from %s right after agent input: %v", op, role, err)
			}
		}
	}
	if len(f.Calls) != 0 {
		t.Fatalf("timedated was asked right after agent input: %v", f.Calls)
	}
}

// Settings reads the state and the zones and makes each change through
// timedated, with interactive authorization, audited as Settings'.
func TestDateTimeSettings(t *testing.T) {
	c, _, _ := newCore(t)
	f := withFakeTimedate(t)
	ss := netSession(c, RoleSettings)
	res, err := netCall(ss, "datetime.state", nil)
	if err != nil {
		t.Fatal(err)
	}
	v := res.(DateTimeView)
	if !v.Available || v.Timezone != "America/Sao_Paulo" || !v.NTP {
		t.Fatalf("state: %+v", v)
	}
	res, err = netCall(ss, "datetime.zones", nil)
	if err != nil {
		t.Fatal(err)
	}
	if z := res.(map[string]any)["zones"].([]timedate.Zone); len(z) != 4 {
		t.Fatalf("zones: %v", z)
	}

	// A zone that is not the system's is refused before timedated.
	n := len(f.Calls)
	if _, err := netCall(ss, "datetime.timezone", map[string]any{"zone": "Etc/GMT+3"}); err == nil {
		t.Fatal("a zone outside the system's list was accepted")
	}
	if len(f.Calls) != n {
		t.Fatalf("timedated asked for a zone outside the list: %v", f.Calls[n:])
	}
	if _, err := netCall(ss, "datetime.timezone", map[string]any{"zone": "Europe/Lisbon"}); err != nil || f.Timezone != "Europe/Lisbon" {
		t.Fatalf("timezone: %v %q", err, f.Timezone)
	}
	// The time by hand: refused while automatic time is on.
	if _, err := netCall(ss, "datetime.time", dateTimeWrites["datetime.time"]); err == nil || !strings.Contains(err.Error(), "Automatic time is on") {
		t.Fatalf("time with automatic time on: %v", err)
	}
	if _, err := netCall(ss, "datetime.ntp", map[string]any{"on": false}); err != nil || f.NTP {
		t.Fatalf("ntp off: %v %v", err, f.NTP)
	}
	res, err = netCall(ss, "datetime.time", map[string]any{"date": "2027-01-02", "time": "10:00"})
	if err != nil {
		t.Fatal(err)
	}
	// Read as Lisbon's wall clock (UTC+0 in January).
	if !f.Now.Equal(time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("clock set to %v", f.Now)
	}
	if res.(DateTimeView).NTP {
		t.Fatal("the state after the change was not read again")
	}
	if _, err := netCall(ss, "datetime.time", map[string]any{"date": "2027-02-30", "time": "10:00"}); err == nil {
		t.Fatal("a day that does not exist was accepted")
	}
	// polkit refused: said plainly, nothing changed.
	f.Deny = true
	if _, err := netCall(ss, "datetime.ntp", map[string]any{"on": true}); err == nil || !strings.Contains(err.Error(), "Not authorized") || f.NTP {
		t.Fatalf("polkit refused: %v", err)
	}
	for i, call := range f.Calls {
		if strings.HasPrefix(call, "Set") && !f.Interactive[i] {
			t.Errorf("%s without interactive authorization", call)
		}
		if strings.HasPrefix(call, "SetLocalRTC") {
			t.Errorf("the hardware clock's mode was changed")
		}
	}
	// Each change is in the activity log, as Settings', with its result.
	var got []string
	for _, r := range c.Audit.Tail(0) {
		if r.Kind == actDateTime {
			if r.Actor != "settings" {
				t.Errorf("%s recorded as %q", r.Text, r.Actor)
			}
			got = append(got, r.Text)
		}
	}
	if strings.Join(got, " ") != "datetime.timezone datetime.ntp datetime.time datetime.ntp" {
		t.Fatalf("audited: %v", got)
	}
}

// A change the person made is announced to the shell UI (its clocks read
// the time again at once); a refused one is not.
func TestDateTimeChangeEvent(t *testing.T) {
	c, _, _ := newCore(t)
	f := withFakeTimedate(t)
	events, stop := c.Subscribe()
	defer stop()
	ss := netSession(c, RoleSettings)
	got := func() int {
		n := 0
		for {
			select {
			case ev := <-events:
				if ev.Event == "datetime" {
					n++
				}
			case <-time.After(100 * time.Millisecond):
				return n
			}
		}
	}
	if _, err := netCall(ss, "datetime.ntp", map[string]any{"on": false}); err != nil {
		t.Fatal(err)
	}
	if n := got(); n != 1 {
		t.Fatalf("%d datetime events after a change", n)
	}
	f.Deny = true
	_, _ = netCall(ss, "datetime.ntp", map[string]any{"on": true})
	if n := got(); n != 0 {
		t.Fatalf("%d datetime events after a refused change", n)
	}
}

// Without timedated the page says so instead of failing.
func TestDateTimeUnavailable(t *testing.T) {
	c, _, _ := newCore(t)
	res, err := netCall(netSession(c, RoleUI), "datetime.state", nil)
	if err != nil {
		t.Fatal(err)
	}
	if v := res.(DateTimeView); v.Available || v.Problem == "" {
		t.Fatalf("state without timedated: %+v", v)
	}
	if _, err := netCall(netSession(c, RoleUI), "datetime.ntp", map[string]any{"on": true}); err == nil {
		t.Fatal("a change without timedated succeeded")
	}
}
