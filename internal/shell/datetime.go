package shell

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/dbus"
	"github.com/basalt-os/basalt-shell/internal/i18n"
	"github.com/basalt-os/basalt-shell/internal/timedate"
)

// Date and time: Settings, Date and time (the panel's calendar opens it).
// The daemon asks systemd-timedated over the system bus
// (internal/timedate); timedated checks every change with polkit, which
// asks for an administrator's password on the shell UI's own dialog
// (PolkitDialog.qml), never in Settings.
//
// Who may do what:
//
//   - The person (the shell UI, Settings) reads the state and the list of
//     time zones, and turns automatic time on or off, picks the time zone
//     and sets the time while automatic time is off: never right after
//     agent input (an agent in a control session can click in Settings),
//     each change audited, and each one also needs polkit's password.
//   - Agents: nothing. There is no typed action or MCP tool for the
//     system's time, and every datetime.* operation is the person's
//     (requirePerson).
//
// The hardware clock's mode (local time or UTC) is shown, never changed.

// timedateBus connects to the system bus for one request (a fake
// timedated in the tests). done closes it.
var timedateBus = func(ctx context.Context) (bus timedate.Bus, done func(), err error) {
	c, err := dbus.SystemBus(ctx)
	if err != nil {
		return nil, nil, err
	}
	return c, func() { _ = c.Close() }, nil
}

// timedateAsk is how long a change may wait for timedated, which waits
// for the person to type the administrator's password.
var timedateAsk = 3 * time.Minute

// zoneCache keeps the system's time zone names (they change only with a
// tzdata update; an hour is plenty).
type zoneCache struct {
	mu    sync.Mutex
	names []string
	at    time.Time
}

// DateTimeView is datetime.state: timedated's state and the time zone's
// offset from UTC now (minutes, east positive). Available is false, with
// Problem saying why, when timedated cannot be reached.
type DateTimeView struct {
	timedate.State
	Available bool   `json:"available"`
	Problem   string `json:"problem,omitempty"`
	Offset    int    `json:"offset"`
}

// DateTimeState reads timedated.
func (c *Core) DateTimeState(ctx context.Context) DateTimeView {
	rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	bus, done, err := timedateBus(rctx)
	if err != nil {
		return DateTimeView{Problem: i18n.G("The date and time service (systemd-timedated) is not available.")}
	}
	defer done()
	st, err := timedate.Read(rctx, bus)
	if err != nil {
		return DateTimeView{Problem: i18n.G("The date and time service (systemd-timedated) is not available.")}
	}
	v := DateTimeView{State: st, Available: true}
	if st.Timezone != "" {
		if loc, err := time.LoadLocation(st.Timezone); err == nil {
			_, off := time.Now().In(loc).Zone()
			v.Offset = off / 60
		}
	}
	return v
}

// dateTimeZoneNames lists the system's time zones (cached).
func (c *Core) dateTimeZoneNames(ctx context.Context) ([]string, error) {
	zc := &c.zones
	zc.mu.Lock()
	defer zc.mu.Unlock()
	if len(zc.names) > 0 && time.Since(zc.at) < time.Hour {
		return zc.names, nil
	}
	rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var bus timedate.Bus
	if b, done, err := timedateBus(rctx); err == nil {
		defer done()
		bus = b
	}
	names, err := timedate.Zones(rctx, bus)
	if err != nil {
		return nil, err
	}
	zc.names, zc.at = names, time.Now()
	return names, nil
}

// DateTimeZones is datetime.zones: every time zone with its offset now.
func (c *Core) DateTimeZones(ctx context.Context) ([]timedate.Zone, error) {
	names, err := c.dateTimeZoneNames(ctx)
	if err != nil {
		return nil, errors.New(i18n.G("Could not read the list of time zones."))
	}
	return timedate.WithOffsets(names, time.Now()), nil
}

// dateTimeChange runs one change against timedated, audits it and
// returns the state after it.
func (c *Core) dateTimeChange(ctx context.Context, actor, op string, data map[string]any, run func(context.Context, timedate.Bus) error) (DateTimeView, error) {
	wctx, cancel := context.WithTimeout(ctx, timedateAsk)
	defer cancel()
	bus, done, err := timedateBus(wctx)
	if err == nil {
		err = run(wctx, bus)
		done()
	} else {
		err = errors.New(i18n.G("The date and time service (systemd-timedated) is not available."))
	}
	data["op"] = op
	data["ok"] = err == nil
	_, _ = c.Audit.Append(actDateTime, "ui", actor, op, data)
	v := c.DateTimeState(ctx)
	if err == nil {
		// The shell UI's clocks read the time again at once (they would
		// otherwise wait for their next minute), and Settings shows it.
		c.Broadcast("datetime", v)
	}
	return v, err
}

// SetDateTimeNTP turns automatic time on or off.
func (c *Core) SetDateTimeNTP(ctx context.Context, actor string, on bool) (DateTimeView, error) {
	return c.dateTimeChange(ctx, actor, "datetime.ntp", map[string]any{"on": on}, func(ctx context.Context, bus timedate.Bus) error {
		return timedate.SetNTP(ctx, bus, on)
	})
}

// SetDateTimeZone sets the system's time zone: one of the system's own.
func (c *Core) SetDateTimeZone(ctx context.Context, actor, zone string) (DateTimeView, error) {
	names, err := c.dateTimeZoneNames(ctx)
	if err != nil {
		return c.DateTimeState(ctx), errors.New(i18n.G("Could not read the list of time zones."))
	}
	if !oneOf(zone, names...) {
		return c.DateTimeState(ctx), errors.New(i18n.G("Unknown time zone."))
	}
	return c.dateTimeChange(ctx, actor, "datetime.timezone", map[string]any{"timezone": zone}, func(ctx context.Context, bus timedate.Bus) error {
		return timedate.SetTimezone(ctx, bus, zone)
	})
}

// SetDateTimeClock sets the date and the time of day, read as the wall
// clock of the system's time zone. Only while automatic time is off.
func (c *Core) SetDateTimeClock(ctx context.Context, actor, date, clock string) (DateTimeView, error) {
	st := c.DateTimeState(ctx)
	if !st.Available {
		return st, errors.New(st.Problem)
	}
	if st.NTP {
		return st, errors.New(i18n.G("Automatic time is on. Turn it off to set the time by hand."))
	}
	t, err := timedate.ParseLocal(date, clock, st.Timezone)
	if err != nil {
		return st, err
	}
	return c.dateTimeChange(ctx, actor, "datetime.time", map[string]any{"date": date, "time": clock}, func(ctx context.Context, bus timedate.Bus) error {
		return timedate.SetTime(ctx, bus, t)
	})
}
