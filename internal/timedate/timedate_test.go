package timedate_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/timedate"
	"github.com/basalt-os/basalt-shell/internal/timedate/faketimedate"
)

func TestRead(t *testing.T) {
	f := faketimedate.New()
	f.LocalRTC = true
	st, err := timedate.Read(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	want := timedate.State{Timezone: "America/Sao_Paulo", LocalRTC: true, CanNTP: true, NTP: true, Synchronized: true, TimeUSec: uint64(f.Now.UnixMicro())}
	if st != want {
		t.Fatalf("got %+v, want %+v", st, want)
	}
	// A zone name that is not one is not passed on.
	f.Timezone = "../../etc/passwd"
	if st, _ := timedate.Read(context.Background(), f); st.Timezone != "" {
		t.Fatalf("bad zone passed on: %q", st.Timezone)
	}
}

func TestValidZone(t *testing.T) {
	for _, z := range []string{"UTC", "America/Sao_Paulo", "America/Argentina/Buenos_Aires", "Etc/GMT+3", "Etc/GMT-14", "America/Port-au-Prince"} {
		if !timedate.ValidZone(z) {
			t.Errorf("%q refused", z)
		}
	}
	for _, z := range []string{"", "/etc/localtime", "../x", "America/../../x", "America/Sao Paulo", "a/b/c/d/e", "UTC\n", strings.Repeat("a", 90)} {
		if timedate.ValidZone(z) {
			t.Errorf("%q accepted", z)
		}
	}
}

// The zones come from timedated, else from tzdata.zi; UTC is always there.
func TestZones(t *testing.T) {
	f := faketimedate.New()
	f.Zones = []string{"Europe/Lisbon", "America/Sao_Paulo", "bad zone", "Europe/Lisbon"}
	z, err := timedate.Zones(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(z, " ") != "America/Sao_Paulo Europe/Lisbon UTC" {
		t.Fatalf("zones: %v", z)
	}
	dir := t.TempDir()
	zi := filepath.Join(dir, "tzdata.zi")
	if err := os.WriteFile(zi, []byte("# version 2026a\nR x 1 2 - J 1 0 0 -\nZ America/Sao_Paulo -3:6:28 - LMT 1914\nL America/Sao_Paulo Brazil/East\nZ Etc/UTC 0 - UTC\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := timedate.TZData
	timedate.TZData = zi
	defer func() { timedate.TZData = old }()
	f.Zones = nil // an older timedated without ListTimezones
	z, err = timedate.Zones(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(z, " ") != "America/Sao_Paulo Brazil/East Etc/UTC UTC" {
		t.Fatalf("zones from tzdata.zi: %v", z)
	}
	z, err = timedate.Zones(context.Background(), nil)
	if err != nil || len(z) != 4 {
		t.Fatalf("zones without a bus: %v %v", z, err)
	}
}

func TestWithOffsets(t *testing.T) {
	if _, err := time.LoadLocation("America/Sao_Paulo"); err != nil {
		t.Skip("no zoneinfo here")
	}
	now := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	got := timedate.WithOffsets([]string{"America/Sao_Paulo", "UTC", "Nowhere/Land", "Europe/Lisbon", "Asia/Kolkata"}, now)
	want := []timedate.Zone{{"America/Sao_Paulo", -180}, {"UTC", 0}, {"Europe/Lisbon", 0}, {"Asia/Kolkata", 330}}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got %v, want %v", got[i], want[i])
		}
	}
}

// Every change asks for interactive authorization, and timedated's
// errors come back in plain words.
func TestChanges(t *testing.T) {
	ctx := context.Background()
	f := faketimedate.New()
	if err := timedate.SetTimezone(ctx, f, "Europe/Lisbon"); err != nil || f.Timezone != "Europe/Lisbon" {
		t.Fatalf("SetTimezone: %v %q", err, f.Timezone)
	}
	if err := timedate.SetTimezone(ctx, f, "Mars/Olympus"); err == nil || !strings.Contains(err.Error(), "Unknown time zone") {
		t.Fatalf("an unknown zone: %v", err)
	}
	if err := timedate.SetTimezone(ctx, f, "../etc"); err == nil {
		t.Fatal("a bad zone name reached timedated")
	}
	at := time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC)
	if err := timedate.SetTime(ctx, f, at); err == nil || !strings.Contains(err.Error(), "Automatic time is on") {
		t.Fatalf("SetTime with automatic time on: %v", err)
	}
	if err := timedate.SetNTP(ctx, f, false); err != nil || f.NTP {
		t.Fatalf("SetNTP off: %v %v", err, f.NTP)
	}
	if err := timedate.SetTime(ctx, f, at); err != nil || !f.Now.Equal(at) {
		t.Fatalf("SetTime: %v %v", err, f.Now)
	}
	f.Deny = true
	if err := timedate.SetNTP(ctx, f, true); err == nil || !strings.Contains(err.Error(), "Not authorized") {
		t.Fatalf("polkit refused: %v", err)
	}
	f.Deny = false
	f.CanNTP = false
	if err := timedate.SetNTP(ctx, f, true); err == nil || !strings.Contains(err.Error(), "No time synchronization service") {
		t.Fatalf("no NTP service: %v", err)
	}
	for i, call := range f.Calls {
		if !f.Interactive[i] {
			t.Errorf("%s without interactive authorization", call)
		}
		if strings.HasPrefix(call, "SetLocalRTC") {
			t.Errorf("the hardware clock's mode was changed: %s", call)
		}
	}
}

func TestParseLocal(t *testing.T) {
	if _, err := time.LoadLocation("America/New_York"); err != nil {
		t.Skip("no zoneinfo here")
	}
	got, err := timedate.ParseLocal("2026-12-18", "14:30", "America/Sao_Paulo")
	if err != nil || !got.Equal(time.Date(2026, 12, 18, 17, 30, 0, 0, time.UTC)) {
		t.Fatalf("got %v %v", got, err)
	}
	if got, err := timedate.ParseLocal("2026-07-04", "9:05:07", "UTC"); err != nil || got.Hour() != 9 || got.Second() != 7 {
		t.Fatalf("got %v %v", got, err)
	}
	// Leading zeros are decimal: 08 and 09 are August, the 9th, 9 hours
	// (the lab set 09:30 as 00:30 when they were read as octal).
	got, err = timedate.ParseLocal("2027-08-09", "09:08:09", "America/Sao_Paulo")
	if err != nil || !got.Equal(time.Date(2027, 8, 9, 12, 8, 9, 0, time.UTC)) {
		t.Fatalf("leading zeros: got %v %v", got, err)
	}
	for _, c := range [][3]string{
		{"2026-02-30", "10:00", "UTC"},              // no such day
		{"2026-13-01", "10:00", "UTC"},              // no such month
		{"2026-12-18", "24:00", "UTC"},              // no such hour
		{"2026-12-18", "10:60", "UTC"},              // no such minute
		{"1999-12-31", "10:00", "UTC"},              // too early
		{"2300-01-01", "10:00", "UTC"},              // too late
		{"2026-03-08", "02:30", "America/New_York"}, // skipped by daylight saving time
		{"18/12/2026", "10:00", "UTC"},
		{"2026-12-18", "10h", "UTC"},
		{"2026-12-18", "10:00", "Mars/Olympus"},
	} {
		if _, err := timedate.ParseLocal(c[0], c[1], c[2]); err == nil {
			t.Errorf("%v accepted", c)
		}
	}
}
