package dock

import "math"

// Zone is the strip the dock reserves at its screen edge when it is
// always shown (its exclusive zone, logical pixels): the gap to the edge
// (two spacing units) and the strip, its cell (icon plus the room around
// it) and padding. The same sum as shell/Dock.qml with shell/dock.js's
// fit at the person's icon size; a dock with so many icons that they
// shrink reserves a little less. Zero when the dock reserves nothing.
func Zone(s Settings, spacingUnit float64) int {
	if s.Visibility != Always {
		return 0
	}
	icon := s.IconSize
	if icon < 20 {
		icon = DefaultIcon
	}
	pad := max(4, int(math.Round(float64(icon)*0.16)))
	const strip = 4
	return int(math.Ceil(2*spacingUnit + float64(icon+2*pad+2*strip)))
}

// OnOutput reports whether the dock shows on the output name, of the
// outputs connected (dock.js showOn: every display, or the chosen one,
// or the first when the chosen one is not connected).
func OnOutput(s Settings, name string, outputs []string) bool {
	if s.Display == "" {
		return true
	}
	for _, o := range outputs {
		if o == s.Display {
			return name == s.Display
		}
	}
	return len(outputs) > 0 && outputs[0] == name
}
