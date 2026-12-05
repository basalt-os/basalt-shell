package sway

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// Settings, Displays on sway: GET_OUTPUTS lists every connected output
// (enabled or not) with its identity and modes; "output NAME ..." commands
// change them at once; a managed include
// (~/.config/basalt-shell/displays/sway.conf) gives each known monitor its
// mode, scale and orientation from the first frame of the next session
// and whenever it is plugged in again (sway matches "Make Model Serial").

var reConnector = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,63}$`)

// rawOutput is the part of GET_OUTPUTS Settings, Displays reads.
type rawOutput struct {
	Name      string  `json:"name"`
	Make      string  `json:"make"`
	Model     string  `json:"model"`
	Serial    string  `json:"serial"`
	Active    bool    `json:"active"`
	Focused   bool    `json:"focused"`
	Scale     float64 `json:"scale"`
	Transform string  `json:"transform"`
	Rect      rect    `json:"rect"`
	NonDesk   bool    `json:"non_desktop"`
	Modes     []struct {
		Width   int `json:"width"`
		Height  int `json:"height"`
		Refresh int `json:"refresh"`
	} `json:"modes"`
	CurrentMode *struct {
		Width   int `json:"width"`
		Height  int `json:"height"`
		Refresh int `json:"refresh"`
	} `json:"current_mode"`
}

// toDisplay converts one output (sway does not report the physical size;
// the shell reads it from the EDID).
func (o rawOutput) toDisplay() compositor.Display {
	d := compositor.Display{
		Name: o.Name, Make: o.Make, Model: o.Model, Serial: o.Serial,
		Enabled: o.Active, Scale: o.Scale, Transform: o.Transform, Focused: o.Focused,
		Modes: []compositor.DisplayMode{},
	}
	if d.Transform == "" {
		d.Transform = "normal"
	}
	if d.Scale <= 0 {
		d.Scale = 1
	}
	for _, m := range o.Modes {
		d.Modes = append(d.Modes, compositor.DisplayMode{Width: m.Width, Height: m.Height, Refresh: m.Refresh})
	}
	if o.CurrentMode != nil {
		d.Mode = compositor.DisplayMode{Width: o.CurrentMode.Width, Height: o.CurrentMode.Height, Refresh: o.CurrentMode.Refresh}
	}
	if o.Active {
		d.X, d.Y, d.Width, d.Height = o.Rect.X, o.Rect.Y, o.Rect.Width, o.Rect.Height
	}
	return d
}

// Displays lists the connected outputs, enabled or not (VR headsets and
// other non-desktop outputs left out).
func (a *Adapter) Displays(context.Context) ([]compositor.Display, error) {
	var raw []rawOutput
	if err := a.do(msgGetOutputs, nil, &raw); err != nil {
		return nil, err
	}
	out := []compositor.Display{}
	for _, o := range raw {
		if o.NonDesk {
			continue
		}
		out = append(out, o.toDisplay())
	}
	return out, nil
}

// fmtScale writes a scale with no float noise: 1.25, 1.5, 2.
func fmtScale(s float64) string { return strconv.FormatFloat(s, 'f', -1, 64) }

// modeArg is sway's mode notation: 2560x1600@165.000Hz, or the size alone.
func modeArg(m compositor.DisplayMode) string {
	if m.Refresh <= 0 {
		return fmt.Sprintf("%dx%d", m.Width, m.Height)
	}
	return fmt.Sprintf("%dx%d@%d.%03dHz", m.Width, m.Height, m.Refresh/1000, m.Refresh%1000)
}

var swayTransforms = map[string]bool{"normal": true, "90": true, "180": true, "270": true,
	"flipped": true, "flipped-90": true, "flipped-180": true, "flipped-270": true}

// outputArgs are the settings of one output command (without "output NAME").
func outputArgs(c compositor.DisplayConfig) (string, error) {
	if !c.Enabled {
		return "disable", nil
	}
	parts := []string{"enable"}
	if c.Mode != nil {
		if c.Mode.Width <= 0 || c.Mode.Height <= 0 {
			return "", fmt.Errorf("sway: invalid mode %dx%d", c.Mode.Width, c.Mode.Height)
		}
		parts = append(parts, "mode "+modeArg(*c.Mode))
	}
	if c.Scale > 0 {
		parts = append(parts, "scale "+fmtScale(c.Scale))
	}
	if c.Transform != "" {
		if !swayTransforms[c.Transform] {
			return "", fmt.Errorf("sway: unknown transform %q", c.Transform)
		}
		parts = append(parts, "transform "+c.Transform)
	}
	if c.Position != nil {
		parts = append(parts, fmt.Sprintf("position %d %d", c.Position.X, c.Position.Y))
	}
	return strings.Join(parts, " "), nil
}

// displayCommands orders the commands so the session always keeps an
// enabled output: the enabling ones first.
func displayCommands(cfgs []compositor.DisplayConfig) ([]string, error) {
	var on, off []string
	for _, c := range cfgs {
		if !reConnector.MatchString(c.Name) {
			return nil, fmt.Errorf("sway: refusing the output name %q", c.Name)
		}
		args, err := outputArgs(c)
		if err != nil {
			return nil, err
		}
		cmd := "output " + c.Name + " " + args
		if c.Enabled {
			on = append(on, cmd)
		} else {
			off = append(off, cmd)
		}
	}
	return append(on, off...), nil
}

// ConfigureDisplays runs one output command per display.
func (a *Adapter) ConfigureDisplays(_ context.Context, cfgs []compositor.DisplayConfig) error {
	cmds, err := displayCommands(cfgs)
	if err != nil {
		return err
	}
	for _, c := range cmds {
		if err := a.run(c); err != nil {
			return err
		}
	}
	return nil
}

// DisplaysFile is the managed include with the monitors' settings: the
// shipped sway config includes ~/.config/basalt-shell/displays/*.conf
// before the person's own additions (sway.d), whose output blocks win.
func DisplaysFile() string {
	cfg := os.Getenv("XDG_CONFIG_HOME")
	if cfg == "" {
		home, _ := os.UserHomeDir()
		cfg = filepath.Join(home, ".config")
	}
	return filepath.Join(cfg, "basalt-shell", "displays", "sway.conf")
}

// DisplaysConf renders the include. An identity that could end the
// quotes is left out.
func DisplaysConf(list []compositor.DisplayStartup) string {
	var b strings.Builder
	b.WriteString("# Managed by basalt-shell (Settings, Displays): rewritten when you keep a change.\n")
	b.WriteString("# Your own output blocks go in ~/.config/basalt-shell/sway.d/ and win over these.\n")
	for _, s := range list {
		if s.ID == "" || strings.ContainsAny(s.ID, "\"'\\;\n\r\t{}") {
			continue
		}
		parts := []string{}
		if s.Mode != nil && s.Mode.Width > 0 && s.Mode.Height > 0 {
			parts = append(parts, "mode "+modeArg(*s.Mode))
		}
		if s.Scale > 0 {
			parts = append(parts, "scale "+fmtScale(s.Scale))
		}
		if swayTransforms[s.Transform] {
			parts = append(parts, "transform "+s.Transform)
		}
		if len(parts) == 0 {
			continue
		}
		b.WriteString(`output "` + s.ID + `" ` + strings.Join(parts, " ") + "\n")
	}
	return b.String()
}

// SetDisplaysStartup writes the include (sway reads it at the next start;
// the running session already has these settings).
func (a *Adapter) SetDisplaysStartup(list []compositor.DisplayStartup) error {
	return writeFile(DisplaysFile(), DisplaysConf(list))
}
