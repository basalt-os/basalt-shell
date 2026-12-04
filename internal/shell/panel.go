package shell

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"

	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/display"
	"github.com/basalt-os/basalt-shell/internal/i18n"
	"github.com/basalt-os/basalt-shell/internal/panel"
)

// The panel's displays (internal/panel): Settings, Appearance chooses
// every display or one; the daemon keeps the choice in
// ~/.config/basalt/panel.json and sends the UI where the panel goes now
// (event "panel"), falling back to every display while the chosen one is
// not connected.

type panelState struct {
	mu       sync.Mutex
	loaded   bool
	settings panel.Settings
	problems []string
	last     []byte
}

func (c *Core) panelPath() string { return panel.Path(c.ConfigDir) }

func (c *Core) panelSettings() (panel.Settings, []string) {
	c.panel.mu.Lock()
	defer c.panel.mu.Unlock()
	if !c.panel.loaded {
		s, problems, err := panel.Load(c.panelPath())
		if err != nil {
			problems = append(problems, err.Error())
		}
		c.panel.settings, c.panel.problems, c.panel.loaded = s, problems, true
	}
	return c.panel.settings, append([]string(nil), c.panel.problems...)
}

func monitorsOf(d Desktop) []display.Monitor {
	ms := make([]display.Monitor, len(d.Outputs))
	for i, o := range d.Outputs {
		ms[i] = display.OutputMonitor(o)
	}
	return ms
}

// panelStateOf is what the UI and agents read: the choice, where the
// panel is now, and the displays to choose from (with their names).
func (c *Core) panelStateOf(d Desktop) map[string]any {
	s, problems := c.panelSettings()
	p := panel.Place(s, monitorsOf(d))
	if p.Outputs == nil {
		p.Outputs = []string{}
	}
	// By number, the main display first (the suggestion for one display).
	outs := append([]compositor.Output(nil), d.Outputs...)
	sort.SliceStable(outs, func(i, j int) bool { return outs[i].Number < outs[j].Number })
	choices := make([]map[string]any, 0, len(outs))
	for _, o := range outs {
		choices = append(choices, map[string]any{"name": o.Name, "label": o.Label, "internal": o.Internal, "number": o.Number, "main": o.Main})
	}
	if problems == nil {
		problems = []string{}
	}
	return map[string]any{
		"display": s.Display, "monitor": s.Monitor,
		"outputs": p.Outputs, "chosen": p.Chosen, "fallback": p.Fallback,
		"choices": choices, "problems": problems,
	}
}

// PanelState is the panel's state for the current desktop.
func (c *Core) PanelState(ctx context.Context) map[string]any {
	return c.panelStateOf(c.Refresh(ctx))
}

// panelPublish sends the panel state to the UI when it changed (a
// display connected or removed, a new choice).
func (c *Core) panelPublish(d Desktop) {
	st := c.panelStateOf(d)
	b, _ := json.Marshal(st)
	c.panel.mu.Lock()
	same := string(b) == string(c.panel.last)
	c.panel.last = b
	c.panel.mu.Unlock()
	if !same {
		c.Broadcast("panel", st)
	}
}

// SetPanelDisplay saves the person's choice: "" for every display, or
// the connector of a connected display.
func (c *Core) SetPanelDisplay(ctx context.Context, name string) (map[string]any, error) {
	d := c.Refresh(ctx)
	s, err := panel.Choose(name, monitorsOf(d))
	if err != nil {
		return nil, err
	}
	if err := panel.Save(c.panelPath(), s); err != nil {
		return nil, err
	}
	c.panel.mu.Lock()
	c.panel.settings, c.panel.problems, c.panel.loaded = s, nil, true
	c.panel.mu.Unlock()
	where := i18n.G("every display")
	for _, o := range d.Outputs {
		if o.Name == s.Display {
			where = o.Label
		}
	}
	_, _ = c.Audit.Append(actPanel, "ui", "ui", i18n.G("Panel shown on %s", where), map[string]any{"display": s.Display, "monitor": s.Monitor})
	c.panelPublish(d)
	return c.panelStateOf(d), nil
}

// panelOp: anyone reads the panel state; only the shell UI changes it.
func (c *Core) panelOp(ctx context.Context, op string, ui bool, actor string, raw json.RawMessage) (any, error) {
	switch op {
	case "panel.state":
		return c.PanelState(ctx), nil
	case "panel.set":
		if !ui {
			_, _ = c.Audit.Append(actNotUI, "refuse", actor, op+" refused: not the shell UI", nil)
			return nil, errors.New("only the shell UI may do this (agents propose, the person confirms)")
		}
		if c.recentInput() {
			return nil, errors.New("a change right after agent input is not accepted; choose again")
		}
		var a struct {
			Display string `json:"display"`
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
		}
		return c.SetPanelDisplay(ctx, a.Display)
	}
	return nil, errors.New("unknown panel op")
}
