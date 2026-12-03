package panel

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/display"
)

// The owner's laptop: the built-in panel and an LG ultrawide.
var (
	laptop = display.Monitor{Name: "eDP-1", Make: "BOE", Model: "0x0B87"}
	lg     = display.Monitor{Name: "HDMI-A-1", Make: "LG Electronics", Model: "LG ULTRAWIDE", Serial: "0x01010101"}
)

func TestPlaceEveryDisplayByDefault(t *testing.T) {
	p := Place(Defaults(), []display.Monitor{laptop, lg})
	if !reflect.DeepEqual(p.Outputs, []string{"eDP-1", "HDMI-A-1"}) || p.Fallback || p.Chosen != "" {
		t.Fatalf("default placement = %+v", p)
	}
}

func TestPlaceChosenDisplay(t *testing.T) {
	s, err := Choose("HDMI-A-1", []display.Monitor{laptop, lg})
	if err != nil {
		t.Fatal(err)
	}
	if s.Monitor != "LG Electronics LG ULTRAWIDE 0x01010101" {
		t.Fatalf("monitor = %q", s.Monitor)
	}
	p := Place(s, []display.Monitor{laptop, lg})
	if !reflect.DeepEqual(p.Outputs, []string{"HDMI-A-1"}) || p.Fallback || p.Chosen != "HDMI-A-1" {
		t.Fatalf("placement = %+v", p)
	}
}

func TestPlaceFallbackWhenUnplugged(t *testing.T) {
	s, _ := Choose("HDMI-A-1", []display.Monitor{laptop, lg})
	p := Place(s, []display.Monitor{laptop})
	if !reflect.DeepEqual(p.Outputs, []string{"eDP-1"}) || !p.Fallback {
		t.Fatalf("unplugged: %+v", p)
	}
	// Plugged in again: back on the chosen monitor.
	p = Place(s, []display.Monitor{laptop, lg})
	if !reflect.DeepEqual(p.Outputs, []string{"HDMI-A-1"}) || p.Fallback {
		t.Fatalf("plugged again: %+v", p)
	}
	// Nothing connected at all: nothing to show, but not a fallback.
	if p := Place(s, nil); len(p.Outputs) != 0 || p.Fallback {
		t.Fatalf("no displays: %+v", p)
	}
}

func TestPlaceFollowsMonitorToAnotherConnector(t *testing.T) {
	s, _ := Choose("HDMI-A-1", []display.Monitor{laptop, lg})
	moved := lg
	moved.Name = "DP-3"
	p := Place(s, []display.Monitor{laptop, moved})
	if !reflect.DeepEqual(p.Outputs, []string{"DP-3"}) || p.Chosen != "DP-3" {
		t.Fatalf("moved monitor: %+v", p)
	}
	// Another monitor on the chosen connector is not the chosen one.
	other := display.Monitor{Name: "HDMI-A-1", Make: "Dell Inc.", Model: "DELL P2419H", Serial: "ABC"}
	p = Place(s, []display.Monitor{laptop, other})
	if !p.Fallback || len(p.Outputs) != 2 {
		t.Fatalf("other monitor on the connector: %+v", p)
	}
}

func TestPlaceConnectorOnlyMonitors(t *testing.T) {
	a := display.Monitor{Name: "HEADLESS-1"}
	b := display.Monitor{Name: "HEADLESS-2"}
	s, err := Choose("HEADLESS-2", []display.Monitor{a, b})
	if err != nil || s.Monitor != "" {
		t.Fatalf("choose = %+v, %v", s, err)
	}
	p := Place(s, []display.Monitor{a, b})
	if !reflect.DeepEqual(p.Outputs, []string{"HEADLESS-2"}) {
		t.Fatalf("placement = %+v", p)
	}
	p = Place(s, []display.Monitor{a})
	if !reflect.DeepEqual(p.Outputs, []string{"HEADLESS-1"}) || !p.Fallback {
		t.Fatalf("removed: %+v", p)
	}
}

func TestPlaceTwinMonitorsByConnector(t *testing.T) {
	a := display.Monitor{Name: "DP-1", Make: "Dell Inc.", Model: "DELL P2419H"}
	b := display.Monitor{Name: "DP-2", Make: "Dell Inc.", Model: "DELL P2419H"}
	s, _ := Choose("DP-2", []display.Monitor{a, b})
	if s.Monitor != "" {
		t.Fatalf("twins keep an identity: %+v", s)
	}
	if p := Place(s, []display.Monitor{a, b}); !reflect.DeepEqual(p.Outputs, []string{"DP-2"}) {
		t.Fatalf("twins: %+v", p)
	}
	// The chosen twin is unplugged and comes back on another connector:
	// it cannot be told from the other one, so every display.
	c := b
	c.Name = "DP-3"
	if p := Place(s, []display.Monitor{a, c}); !p.Fallback || len(p.Outputs) != 2 {
		t.Fatalf("twin on another connector: %+v", p)
	}
	// A saved identity that two monitors now share: the connector decides,
	// and without it every display.
	s2 := Settings{Version: 1, Display: "DP-9", Monitor: display.IdentityOf(a)}
	if p := Place(s2, []display.Monitor{a, b}); !p.Fallback {
		t.Fatalf("ambiguous identity: %+v", p)
	}
}

func TestChooseRefusesUnknownDisplay(t *testing.T) {
	if _, err := Choose("DP-9", []display.Monitor{laptop}); err == nil {
		t.Fatal("a display that is not connected was accepted")
	}
	if _, err := Choose("a\nb", nil); err == nil {
		t.Fatal("a bad name was accepted")
	}
	if s, err := Choose("", nil); err != nil || s.Display != "" {
		t.Fatalf("every display: %+v %v", s, err)
	}
}

func TestLoadSave(t *testing.T) {
	p := filepath.Join(t.TempDir(), "basalt", FileName)
	s, problems, err := Load(p)
	if err != nil || problems != nil || s.Display != "" {
		t.Fatalf("missing file: %+v %v %v", s, problems, err)
	}
	want := Settings{Version: 1, Display: "HDMI-A-1", Monitor: "LG Electronics LG ULTRAWIDE 0x01010101"}
	if err := Save(p, want); err != nil {
		t.Fatal(err)
	}
	got, _, err := Load(p)
	if err != nil || got != want {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	if err := os.WriteFile(p, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, problems, _ = Load(p)
	if got.Display != "" || len(problems) != 1 {
		t.Fatalf("broken file: %+v %v", got, problems)
	}
}
