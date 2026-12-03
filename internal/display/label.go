package display

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// Monitor is what names a display: its connector and what the monitor
// reports. Settings, Displays (compositor.Display) and the desktop state
// (compositor.Output) both carry it, so every page names a display the
// same way.
type Monitor struct {
	Name   string // connector: eDP-1, HDMI-A-1
	Make   string
	Model  string
	Serial string
}

// MonitorOf is the naming part of a display from Settings, Displays.
func MonitorOf(d compositor.Display) Monitor {
	return Monitor{Name: d.Name, Make: d.Make, Model: d.Model, Serial: d.Serial}
}

// OutputMonitor is the naming part of an output of the desktop state.
func OutputMonitor(o compositor.Output) Monitor {
	return Monitor{Name: o.Name, Make: o.Make, Model: o.Model, Serial: o.Serial}
}

// IdentityOf is the monitor's stable identity, the same as ID.
func IdentityOf(m Monitor) string {
	return ID(compositor.Display{Make: m.Make, Model: m.Model, Serial: m.Serial})
}

// productCode is a model that is only the panel's product number
// ("0x0B87"), not a name a person recognizes.
var productCode = regexp.MustCompile(`(?i)^(0x)?[0-9a-f]{3,8}$`)

// known reports a make or model that says something: not empty, not
// "Unknown", and not the placeholder of a virtual output (wlroots names
// its headless, Wayland and X11 outputs with make "wlroots").
func known(s string) bool {
	s = strings.TrimSpace(s)
	return s != "" && !strings.EqualFold(s, "Unknown")
}

// baseLabel is a display's name before telling equal ones apart, and
// whether it is the connector itself (nothing else was known).
func baseLabel(m Monitor) (string, bool) {
	if Internal(m.Name) {
		return i18n.G("Built-in display"), false
	}
	if known(m.Make) && strings.EqualFold(strings.TrimSpace(m.Make), "wlroots") {
		return m.Name, true
	}
	model := strings.Join(strings.Fields(m.Model), " ")
	if known(model) && !productCode.MatchString(model) {
		return model, false
	}
	if known(m.Make) {
		mk := strings.Join(strings.Fields(m.Make), " ")
		if known(model) {
			// A make and a product number: "Samsung 0x7136" still tells
			// two monitors of different makes apart.
			return mk + " " + model, false
		}
		return mk, false
	}
	return m.Name, true
}

// Labels names the displays connected together, for people: the model
// when the monitor reports one ("LG ULTRAWIDE"), "Built-in display" for a
// laptop panel, the make when there is no model name, and the connector
// when nothing else is known. Two displays that would get the same name
// carry their connector in brackets ("DELL P2419H (DP-1)").
func Labels(ms []Monitor) []string {
	out := make([]string, len(ms))
	bare := make([]bool, len(ms))
	count := map[string]int{}
	for i, m := range ms {
		out[i], bare[i] = baseLabel(m)
		count[out[i]]++
	}
	for i, m := range ms {
		if count[out[i]] > 1 && !bare[i] && m.Name != "" {
			out[i] = fmt.Sprintf("%s (%s)", out[i], m.Name)
		}
	}
	return out
}

// LabelOutputs sets Label and Internal on the outputs of a desktop state.
func LabelOutputs(outs []compositor.Output) {
	ms := make([]Monitor, len(outs))
	for i, o := range outs {
		ms[i] = OutputMonitor(o)
	}
	for i, l := range Labels(ms) {
		outs[i].Label = l
		outs[i].Internal = Internal(outs[i].Name)
	}
}
