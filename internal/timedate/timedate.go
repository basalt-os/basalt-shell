// Package timedate is the desktop's date and time: systemd-timedated
// (org.freedesktop.timedate1) over the system bus with the shell's own
// D-Bus client (internal/dbus). It reads the time zone, automatic time
// (NTP), whether the clock is synchronized and how the hardware clock
// keeps time, lists the system's time zones, and makes the person's
// changes: automatic time on or off, the time zone, and the time while
// automatic time is off. timedated checks each change with polkit (an
// administrator's password on Fedora and Basalt OS), asked interactively
// through the session's authentication agent (the shell UI's polkit
// dialog).
//
// Nothing here runs timedatectl, date or hwclock, and nothing changes the
// hardware clock's mode (local time or UTC): it is shown, never set.
package timedate

import (
	"bufio"
	"context"
	"errors"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/basalt-os/basalt-shell/internal/dbus"
	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// timedated's D-Bus names.
const (
	Dest  = "org.freedesktop.timedate1"
	Path  = dbus.ObjectPath("/org/freedesktop/timedate1")
	Iface = "org.freedesktop.timedate1"
)

// Bus is what this package needs of a bus connection (*dbus.Conn; a fake
// timedated in the tests).
type Bus interface {
	Call(ctx context.Context, dest string, path dbus.ObjectPath, iface, member, sig string, args ...any) ([]any, error)
	CallInteractive(ctx context.Context, dest string, path dbus.ObjectPath, iface, member, sig string, args ...any) ([]any, error)
	GetAll(ctx context.Context, dest string, path dbus.ObjectPath, iface string) (map[string]any, error)
}

// State is what timedated reports.
type State struct {
	// Timezone is the system's time zone ("America/Sao_Paulo").
	Timezone string `json:"timezone"`
	// LocalRTC: the hardware clock keeps local time (usual on computers
	// that also start Windows); else it keeps UTC.
	LocalRTC bool `json:"local_rtc"`
	// CanNTP: a time synchronization service is installed.
	CanNTP bool `json:"can_ntp"`
	// NTP: automatic time is on.
	NTP bool `json:"ntp"`
	// Synchronized: the kernel's clock is synchronized.
	Synchronized bool `json:"synchronized"`
	// TimeUSec is the system clock when read, in microseconds since the
	// epoch (UTC).
	TimeUSec uint64 `json:"time_usec"`
}

// Read reads timedated's properties.
func Read(ctx context.Context, bus Bus) (State, error) {
	m, err := bus.GetAll(ctx, Dest, Path, Iface)
	if err != nil {
		return State{}, err
	}
	var st State
	st.Timezone, _ = m["Timezone"].(string)
	st.LocalRTC, _ = m["LocalRTC"].(bool)
	st.CanNTP, _ = m["CanNTP"].(bool)
	st.NTP, _ = m["NTP"].(bool)
	st.Synchronized, _ = m["NTPSynchronized"].(bool)
	st.TimeUSec, _ = m["TimeUSec"].(uint64)
	if st.Timezone != "" && !ValidZone(st.Timezone) {
		st.Timezone = ""
	}
	return st, nil
}

// reZone is a time zone name as the tz database writes them: one to four
// parts of letters, digits and _ + - (no dots, so no "..").
var reZone = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+-]{0,40}(/[A-Za-z0-9][A-Za-z0-9_+-]{0,40}){0,3}$`)

// ValidZone checks the form of a time zone name.
func ValidZone(z string) bool { return len(z) <= 80 && reZone.MatchString(z) }

// TZData is the tz database's compact file, read when timedated cannot
// list the zones (a variable for tests).
var TZData = "/usr/share/zoneinfo/tzdata.zi"

// Zones lists the system's time zones, sorted: timedated's list
// (ListTimezones), else the zones and links of the tz database's compact
// file, as timedated itself reads them.
func Zones(ctx context.Context, bus Bus) ([]string, error) {
	var list []string
	if bus != nil {
		if body, err := bus.Call(ctx, Dest, Path, Iface, "ListTimezones", ""); err == nil && len(body) == 1 {
			if ss, ok := body[0].([]string); ok {
				list = ss
			} else if xs, ok := body[0].([]any); ok {
				for _, x := range xs {
					if s, ok := x.(string); ok {
						list = append(list, s)
					}
				}
			}
		}
	}
	if len(list) == 0 {
		var err error
		if list, err = zonesFromFile(TZData); err != nil {
			return nil, err
		}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(list))
	for _, z := range list {
		if ValidZone(z) && !seen[z] {
			seen[z] = true
			out = append(out, z)
		}
	}
	if !seen["UTC"] {
		out = append(out, "UTC")
	}
	sort.Strings(out)
	return out, nil
}

// zonesFromFile reads the zone ("Z NAME ...") and link ("L TARGET NAME")
// lines of tzdata.zi.
func zonesFromFile(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fs := strings.Fields(sc.Text())
		switch {
		case len(fs) >= 2 && fs[0] == "Z":
			out = append(out, fs[1])
		case len(fs) >= 3 && fs[0] == "L":
			out = append(out, fs[2])
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, errors.New("no time zones in " + path)
	}
	return out, nil
}

// Zone is one time zone for the picker: its name and its offset from UTC
// now, in minutes (east positive).
type Zone struct {
	ID     string `json:"id"`
	Offset int    `json:"offset"`
}

// WithOffsets gives each zone its offset from UTC at now. A zone the
// system cannot load is left out.
func WithOffsets(zones []string, now time.Time) []Zone {
	out := make([]Zone, 0, len(zones))
	for _, z := range zones {
		loc, err := time.LoadLocation(z)
		if err != nil {
			continue
		}
		_, off := now.In(loc).Zone()
		out = append(out, Zone{ID: z, Offset: off / 60})
	}
	return out
}

// SetNTP turns automatic time on or off.
func SetNTP(ctx context.Context, bus Bus, on bool) error {
	_, err := bus.CallInteractive(ctx, Dest, Path, Iface, "SetNTP", "bb", on, true)
	return explain(err)
}

// SetTimezone sets the system's time zone (one of Zones).
func SetTimezone(ctx context.Context, bus Bus, zone string) error {
	if !ValidZone(zone) {
		return errors.New(i18n.G("Unknown time zone."))
	}
	_, err := bus.CallInteractive(ctx, Dest, Path, Iface, "SetTimezone", "sb", zone, true)
	return explain(err)
}

// SetTime sets the system clock (and timedated the hardware clock with
// it) to t. Refused by timedated while automatic time is on.
func SetTime(ctx context.Context, bus Bus, t time.Time) error {
	_, err := bus.CallInteractive(ctx, Dest, Path, Iface, "SetTime", "xbb", t.UnixMicro(), false, true)
	return explain(err)
}

// Limits of a time the person types: a desktop never needs others, and a
// clock set decades off breaks certificates and updates.
var (
	MinYear = 2000
	MaxYear = 2199
)

var (
	reDate  = regexp.MustCompile(`^([0-9]{4})-([0-9]{2})-([0-9]{2})$`)
	reClock = regexp.MustCompile(`^([0-9]{1,2}):([0-9]{2})(?::([0-9]{2}))?$`)
)

// ParseLocal reads a date ("2026-12-18") and a time of day ("14:30" or
// "14:30:05") as the wall clock of the zone. A time that does not exist
// there (skipped by a daylight saving change) or out of MinYear and
// MaxYear is refused.
func ParseLocal(date, clock, zone string) (time.Time, error) {
	bad := errors.New(i18n.G("That date or time is not valid."))
	d := reDate.FindStringSubmatch(date)
	c := reClock.FindStringSubmatch(clock)
	if d == nil || c == nil {
		return time.Time{}, bad
	}
	// Decimal always: "09" is nine (fmt.Sscan would read it as octal
	// and fail, leaving zero).
	num := func(v string) int {
		n, _ := strconv.Atoi(v)
		return n
	}
	y, mo, da, h, mi, s := num(d[1]), num(d[2]), num(d[3]), num(c[1]), num(c[2]), 0
	if c[3] != "" {
		s = num(c[3])
	}
	if y < MinYear || y > MaxYear {
		return time.Time{}, errors.New(i18n.G("Choose a year from %d to %d.", MinYear, MaxYear))
	}
	if mo < 1 || mo > 12 || da < 1 || da > 31 || h > 23 || mi > 59 || s > 59 {
		return time.Time{}, bad
	}
	loc := time.UTC
	if zone != "" {
		l, err := time.LoadLocation(zone)
		if err != nil {
			return time.Time{}, errors.New(i18n.G("Unknown time zone."))
		}
		loc = l
	}
	t := time.Date(y, time.Month(mo), da, h, mi, s, 0, loc)
	// time.Date normalizes: February 30 becomes March 2, and a time the
	// clocks skip moves by the gap. Both are refused.
	if t.Year() != y || int(t.Month()) != mo || t.Day() != da || t.Hour() != h || t.Minute() != mi {
		return time.Time{}, bad
	}
	return t, nil
}

// explain turns timedated's and polkit's errors into plain words.
func explain(err error) error {
	if err == nil {
		return nil
	}
	switch dbus.ErrorName(err) {
	case "org.freedesktop.DBus.Error.AccessDenied", "org.freedesktop.DBus.Error.InteractiveAuthorizationRequired",
		"org.freedesktop.PolicyKit1.Error.NotAuthorized", "org.freedesktop.PolicyKit1.Error.Cancelled":
		return errors.New(i18n.G("Not authorized: nothing was changed."))
	case "org.freedesktop.timedate1.AutomaticTimeSyncEnabled":
		return errors.New(i18n.G("Automatic time is on. Turn it off to set the time by hand."))
	case "org.freedesktop.timedate1.NoNTPSupport":
		return errors.New(i18n.G("No time synchronization service is installed."))
	case "org.freedesktop.DBus.Error.ServiceUnknown", "org.freedesktop.DBus.Error.NameHasNoOwner":
		return errors.New(i18n.G("The date and time service (systemd-timedated) is not available."))
	case "org.freedesktop.DBus.Error.InvalidArgs":
		return errors.New(i18n.G("Unknown time zone."))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New(i18n.G("No answer from the date and time service: nothing was changed."))
	}
	return err
}
