// Package faketimedate is a small timedated for tests: it answers the
// calls of internal/timedate in memory, the way systemd-timedated does
// (SetTime refused while automatic time is on, unknown zones refused,
// polkit's refusal when Deny is set). Nothing reaches a clock.
package faketimedate

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/dbus"
	"github.com/basalt-os/basalt-shell/internal/timedate"
)

// Fake is the fake service. Its fields are read and set under Lock.
type Fake struct {
	mu sync.Mutex
	// The service's state.
	Timezone     string
	LocalRTC     bool
	CanNTP       bool
	NTP          bool
	Synchronized bool
	// Now is the clock the fake keeps (set by SetTime).
	Now time.Time
	// Zones are the zones ListTimezones returns (nil: the method fails,
	// as an older timedated without it).
	Zones []string
	// Deny: polkit refuses every change (the person cancelled).
	Deny bool
	// Calls are the methods called, "Member args" each, in order;
	// Interactive says whether each allowed interactive authorization.
	Calls       []string
	Interactive []bool
}

// New is a fake on America/Sao_Paulo with automatic time on.
func New() *Fake {
	return &Fake{Timezone: "America/Sao_Paulo", CanNTP: true, NTP: true, Synchronized: true,
		Now:   time.Date(2026, 12, 18, 13, 30, 0, 0, time.UTC),
		Zones: []string{"America/New_York", "America/Sao_Paulo", "Europe/Lisbon", "UTC"}}
}

// Lock and Unlock guard the fields for a test that reads or sets them.
func (f *Fake) Lock()   { f.mu.Lock() }
func (f *Fake) Unlock() { f.mu.Unlock() }

func (f *Fake) check(dest string, path dbus.ObjectPath, iface string) error {
	if dest != timedate.Dest || path != timedate.Path || (iface != timedate.Iface && iface != dbus.PropertiesIf) {
		return &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownObject", Message: string(path)}
	}
	return nil
}

// Call answers ListTimezones (no authorization needed).
func (f *Fake) Call(ctx context.Context, dest string, path dbus.ObjectPath, iface, member, sig string, args ...any) ([]any, error) {
	if err := f.check(dest, path, iface); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, member)
	f.Interactive = append(f.Interactive, false)
	switch member {
	case "ListTimezones":
		if f.Zones == nil {
			return nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownMethod", Message: member}
		}
		return []any{append([]string(nil), f.Zones...)}, nil
	case "SetNTP", "SetTimezone", "SetTime", "SetLocalRTC":
		// Without the interactive flag polkit cannot ask anyone.
		return nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.InteractiveAuthorizationRequired", Message: "Interactive authentication required."}
	}
	return nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownMethod", Message: member}
}

// CallInteractive answers the changes.
func (f *Fake) CallInteractive(ctx context.Context, dest string, path dbus.ObjectPath, iface, member, sig string, args ...any) ([]any, error) {
	if err := f.check(dest, path, iface); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, fmt.Sprint(append([]any{member}, args...)...))
	f.Interactive = append(f.Interactive, true)
	if member == "SetLocalRTC" {
		// The shell never asks for it; the fake answers like timedated.
		return nil, nil
	}
	if f.Deny {
		return nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.AccessDenied", Message: "Permission denied"}
	}
	switch member {
	case "SetNTP":
		on, _ := args[0].(bool)
		if on && !f.CanNTP {
			return nil, &dbus.Error{Name: "org.freedesktop.timedate1.NoNTPSupport", Message: "NTP not supported"}
		}
		f.NTP = on
		return nil, nil
	case "SetTimezone":
		z, _ := args[0].(string)
		for _, k := range f.Zones {
			if k == z {
				f.Timezone = z
				return nil, nil
			}
		}
		return nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.InvalidArgs", Message: "Invalid or not installed time zone '" + z + "'"}
	case "SetTime":
		if f.NTP {
			return nil, &dbus.Error{Name: "org.freedesktop.timedate1.AutomaticTimeSyncEnabled", Message: "Automatic time synchronization is enabled"}
		}
		us, _ := args[0].(int64)
		f.Now = time.UnixMicro(us).UTC()
		return nil, nil
	}
	return nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownMethod", Message: member}
}

// GetAll answers timedated's properties.
func (f *Fake) GetAll(ctx context.Context, dest string, path dbus.ObjectPath, iface string) (map[string]any, error) {
	if err := f.check(dest, path, iface); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return map[string]any{"Timezone": f.Timezone, "LocalRTC": f.LocalRTC, "CanNTP": f.CanNTP, "NTP": f.NTP,
		"NTPSynchronized": f.Synchronized, "TimeUSec": uint64(f.Now.UnixMicro()), "RTCTimeUSec": uint64(f.Now.UnixMicro())}, nil
}
