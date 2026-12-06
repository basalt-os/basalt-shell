package display

import (
	"reflect"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

func TestLabels(t *testing.T) {
	cases := []struct {
		name string
		in   []Monitor
		want []string
	}{
		{"the owner's laptop and an ultrawide", []Monitor{
			{Name: "eDP-1", Make: "BOE", Model: "0x0B87"},
			{Name: "HDMI-A-1", Make: "LG Electronics", Model: "LG ULTRAWIDE", Serial: "0x01010101"},
		}, []string{"Built-in display", "LG ULTRAWIDE"}},
		{"two of the same monitor", []Monitor{
			{Name: "DP-1", Make: "Dell Inc.", Model: "DELL P2419H"},
			{Name: "DP-2", Make: "Dell Inc.", Model: "DELL P2419H"},
		}, []string{"DELL P2419H (DP-1)", "DELL P2419H (DP-2)"}},
		{"only a product code", []Monitor{
			{Name: "DP-1", Make: "Samsung Electric Company", Model: "0x7136"},
		}, []string{"Samsung Electric Company 0x7136"}},
		{"only a make", []Monitor{
			{Name: "DP-1", Make: "Acer Technologies", Model: "Unknown"},
		}, []string{"Acer Technologies"}},
		{"nothing known", []Monitor{
			{Name: "DP-1", Make: "Unknown", Model: "Unknown", Serial: "Unknown"},
			{Name: "HEADLESS-1", Make: "wlroots", Model: "headless"},
		}, []string{"DP-1", "HEADLESS-1"}},
		{"two built-in panels", []Monitor{
			{Name: "eDP-1"}, {Name: "eDP-2"},
		}, []string{"Built-in display (eDP-1)", "Built-in display (eDP-2)"}},
		{"spaces in the model", []Monitor{
			{Name: "DP-1", Make: "LG Electronics", Model: "  LG   ULTRAWIDE "},
		}, []string{"LG ULTRAWIDE"}},
	}
	for _, c := range cases {
		if got := Labels(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestLabelOutputsMatchDisplays(t *testing.T) {
	// The desktop state's outputs and Settings, Displays name a display
	// the same way.
	outs := []compositor.Output{
		{Name: "eDP-1", Make: "BOE", Model: "0x0B87"},
		{Name: "HDMI-A-1", Make: "LG Electronics", Model: "LG ULTRAWIDE", Serial: "0x01010101"},
	}
	LabelOutputs(outs)
	ds := []compositor.Display{
		{Name: "eDP-1", Make: "BOE", Model: "0x0B87"},
		{Name: "HDMI-A-1", Make: "LG Electronics", Model: "LG ULTRAWIDE", Serial: "0x01010101"},
	}
	ms := []Monitor{MonitorOf(ds[0]), MonitorOf(ds[1])}
	labels := Labels(ms)
	for i := range outs {
		if outs[i].Label != labels[i] {
			t.Errorf("%s: output %q, displays page %q", outs[i].Name, outs[i].Label, labels[i])
		}
	}
	if !outs[0].Internal || outs[1].Internal {
		t.Errorf("internal flags: %v %v", outs[0].Internal, outs[1].Internal)
	}
	if IdentityOf(MonitorOf(ds[1])) != "LG Electronics LG ULTRAWIDE 0x01010101" {
		t.Errorf("identity = %q", IdentityOf(MonitorOf(ds[1])))
	}
}
