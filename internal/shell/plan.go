package shell

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/basalt-os/basalt-shell/internal/apps"
	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/dock"
	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// Plans: several typed actions an agent asks for at once, confirmed once
// (docs/design.md, "Plans"). The person sees every step in plain words on
// one sheet and approves or declines the whole plan; the steps then run
// in order and the plan stops at the first step that fails, with a result
// for each step. Rules:
//
//   - A plan holds only actions an agent could propose one by one
//     (planActions): no input, no screenshot, no control session, nothing
//     planned only from the person's own words, and no theme change (those
//     have their own sheet with the token diff).
//   - At most MaxPlanSteps steps, and the whole run is bounded by
//     PlanRunLimit.
//   - A step may name the window an earlier app.launch step opened: "$N"
//     (N counts the steps from 1). The launch waits, with a bound, for its
//     window; the steps that name it are planned again when they run, with
//     that window and nothing else changed.
//   - Every other window reference is pinned when the plan is made (a
//     title or "focused" becomes that window's id), so what runs is what
//     the sheet named.
//   - The approval is bound to the plan's hash (the pinned steps and the
//     words shown for them): a decision that names another hash is
//     refused.
//   - The confirmation rules of every proposal apply: no confirmation
//     right after agent input, the approval gate where it decides.
//   - The activity log records the plan (its request) and each step's
//     result (kind plan.step).

// MaxPlanSteps bounds the steps of one plan.
const MaxPlanSteps = 24

// PlanRunLimit bounds how long a confirmed plan runs.
var PlanRunLimit = 90 * time.Second

// launchWindowWait bounds how long a launch waits for its window.
var launchWindowWait = 10 * time.Second

// planActions are the actions a plan may hold.
var planActions = map[string]bool{
	"window.focus": true, "window.close": true, "window.move": true, "window.set_floating": true,
	"window.set_state": true, "window.to_workspace": true, "windows.arrange": true,
	"workspace.switch": true, "app.launch": true, "notification.show": true,
	"settings.open": true, "shell.open": true,
}

// PlanActions are the names of the actions a plan may hold, in the
// catalog's order (the MCP tool's schema).
func PlanActions() []string {
	var out []string
	for _, a := range Actions {
		if planActions[a.Name] {
			out = append(out, a.Name)
		}
	}
	return out
}

var reStepRef = regexp.MustCompile(`^\$([1-9][0-9]?)$`)

// planState is a plan's steps as confirmed (Proposal.plan).
type planState struct {
	calls []Call
	// launches: step index (0-based) of each app.launch, with the app.
	launches map[int]apps.App
	// launchWS: the workspace each launch puts its window on.
	launchWS map[int]compositor.Workspace
	// deferred: the steps that name an earlier step's window.
	deferred map[int]bool
}

// PlanStepResult is what became of one step of a plan.
type PlanStepResult struct {
	Step    int    `json:"step"` // from 1
	Action  string `json:"action"`
	Summary string `json:"summary"`
	Status  string `json:"status"` // done, failed, skipped
	Error   string `json:"error,omitempty"`
	// Window: the window a launch opened (later steps name it "$N").
	Window string `json:"window,omitempty"`
}

// stepRef is the step a "$N" window reference names (0-based), or -1.
func stepRef(v any) int {
	s, ok := v.(string)
	if !ok {
		return -1
	}
	m := reStepRef.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return -1
	}
	n, _ := strconv.Atoi(m[1])
	return n - 1
}

// placeholder is the window of a launch step while the plan is made: its
// label names the step ("the new Firefox window of step 1"), its workspace
// is where the launch puts it.
func placeholder(app apps.App, step int, ws compositor.Workspace) compositor.Window {
	return compositor.Window{ID: "$" + strconv.Itoa(step+1), AppID: app.Name, Workspace: ws.ID}
}

// ProposePlan stores a plan for the person to confirm: steps validated
// and summarized against the desktop now, window references pinned.
func (c *Core) ProposePlan(ctx context.Context, m Meta, calls []Call) (*Proposal, error) {
	refuse := func(err error) (*Proposal, error) {
		_, _ = c.Audit.Append(actProposal, "refuse", m.Actor, "invalid plan: "+err.Error(), map[string]any{"calls": calls, "domain": m.Domain, "plan": true})
		return nil, err
	}
	if len(calls) == 0 {
		return refuse(errors.New("a plan needs at least one step"))
	}
	if len(calls) > MaxPlanSteps {
		return refuse(fmt.Errorf("a plan has at most %d steps", MaxPlanSteps))
	}
	p := c.planner(ctx)
	p.meta = m
	ps := &planState{launches: map[int]apps.App{}, launchWS: map[int]compositor.Workspace{}, deferred: map[int]bool{}}
	pr := &Proposal{base: p.settings.Clone()}
	var cur int
	p.bound = func(ref string) (compositor.Window, bool, error) {
		n := stepRef(ref)
		if n < 0 {
			return compositor.Window{}, false, nil
		}
		app, ok := ps.launches[n]
		if !ok || n >= cur {
			return compositor.Window{}, true, fmt.Errorf("%s names step %d, which is not an earlier app.launch step", ref, n+1)
		}
		ps.deferred[cur] = true
		return placeholder(app, n, ps.launchWS[n]), true, nil
	}
	for i, call := range calls {
		cur = i
		def, ok := ActionByName(call.Action)
		if !ok {
			return refuse(fmt.Errorf("step %d: unknown action %q", i+1, call.Action))
		}
		if !planActions[def.Name] {
			return refuse(fmt.Errorf("step %d: %s cannot be part of a plan (a plan holds window, workspace, app, notification and settings actions; ask for anything else on its own)", i+1, def.Name))
		}
		args := map[string]any{}
		for k, v := range call.Args {
			args[k] = v
		}
		if err := checkParams(def, args); err != nil {
			return refuse(fmt.Errorf("step %d: %w", i+1, err))
		}
		// Pin what the step refers to, so it runs on what the sheet names.
		if ref, ok := args["window"]; ok && stepRef(ref) < 0 {
			w, err := p.window(ref)
			if err != nil {
				return refuse(fmt.Errorf("step %d: %s: %w", i+1, def.Name, err))
			}
			args["window"] = w.ID
		}
		if def.Name == "app.launch" {
			app, ws, err := p.launchTarget(args)
			if err != nil {
				return refuse(fmt.Errorf("step %d: %w", i+1, err))
			}
			args["app"] = app.ID
			if ws.Name != "" {
				args["workspace"] = ws.Name
			}
			ps.launches[i], ps.launchWS[i] = app, ws
		}
		ps.calls = append(ps.calls, Call{Action: def.Name, Args: args})
		st, err := def.plan(ctx, p, args)
		if err != nil {
			return refuse(fmt.Errorf("step %d: %s: %w", i+1, def.Name, err))
		}
		pr.Steps = append(pr.Steps, st.Summary)
		if st.end != nil {
			pr.ends = append(pr.ends, st.end)
		}
	}
	if p.touched {
		return refuse(errors.New("a plan cannot change the theme"))
	}
	pr.Calls = ps.calls
	pr.plan = ps
	pr.Plan = true
	pr.PlanHash = planHash(ps.calls, pr.Steps)
	pr.slow = true
	return c.store(ctx, m, pr)
}

// checkParams refuses missing required and unknown parameters.
func checkParams(def *ActionDef, args map[string]any) error {
	for _, prm := range def.Params {
		if _, ok := args[prm.Name]; prm.Required && !ok {
			return fmt.Errorf("%s: missing %s", def.Name, prm.Name)
		}
	}
	for k := range args {
		known := false
		for _, prm := range def.Params {
			if prm.Name == k {
				known = true
			}
		}
		if !known {
			return fmt.Errorf("%s: unknown parameter %q", def.Name, k)
		}
	}
	return nil
}

// planHash binds a plan's approval to its pinned steps and the words the
// sheet shows for them.
func planHash(calls []Call, steps []string) string {
	b, _ := json.Marshal(map[string]any{"calls": calls, "steps": steps})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// runPlan runs a confirmed plan's steps in order, each planned again
// against the desktop as it is then (pinned references; "$N" bound to the
// window step N opened), stopping at the first failure.
func (c *Core) runPlan(ctx context.Context, pr *Proposal) ([]PlanStepResult, error) {
	ctx, cancel := context.WithTimeout(ctx, PlanRunLimit)
	defer cancel()
	ps := pr.plan
	results := make([]PlanStepResult, len(ps.calls))
	launched := map[int]compositor.Window{}
	var failed error
	for i, call := range ps.calls {
		res := &results[i]
		res.Step, res.Action, res.Summary = i+1, call.Action, pr.Steps[i]
		if failed != nil {
			res.Status = "skipped"
			continue
		}
		err := func() error {
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("the plan ran out of time (%s)", PlanRunLimit)
			}
			def, _ := ActionByName(call.Action)
			p := c.planner(ctx)
			p.meta = pr.meta
			p.bound = func(ref string) (compositor.Window, bool, error) {
				n := stepRef(ref)
				if n < 0 {
					return compositor.Window{}, false, nil
				}
				lw, ok := launched[n]
				if !ok {
					return compositor.Window{}, true, fmt.Errorf("the window of step %d did not appear", n+1)
				}
				for _, w := range p.windows {
					if w.ID == lw.ID {
						return w, true, nil
					}
				}
				return compositor.Window{}, true, fmt.Errorf("the window of step %d is gone", n+1)
			}
			if call.Action == "app.launch" {
				p.launchWait = launchWindowWait
			}
			st, err := def.plan(ctx, p, call.Args)
			if err != nil {
				return err
			}
			if st.run == nil {
				return nil
			}
			v, err := st.run(ctx)
			if lr, ok := v.(launchResult); ok && lr.Window.ID != "" {
				launched[i] = lr.Window
				res.Window = lr.Window.ID
			}
			if err == nil && call.Action == "app.launch" && res.Window == "" && planNames(ps, i) {
				return fmt.Errorf("the window of %s did not appear in time", call.Args["app"])
			}
			return err
		}()
		res.Status = "done"
		if err != nil {
			res.Status, res.Error = "failed", err.Error()
			failed = fmt.Errorf("step %d failed: %w", i+1, err)
		}
		_, _ = c.Audit.Append(actPlanStep, res.Status, pr.Actor, fmt.Sprintf("plan step %d: %s", i+1, res.Summary),
			map[string]any{"proposal": pr.ID, "actor": pr.Actor, "step": i + 1, "status": res.Status, "error": res.Error})
	}
	for _, r := range results {
		if r.Status == "skipped" {
			_, _ = c.Audit.Append(actPlanStep, "skipped", pr.Actor, fmt.Sprintf("plan step %d: %s", r.Step, r.Summary),
				map[string]any{"proposal": pr.ID, "actor": pr.Actor, "step": r.Step, "status": r.Status})
		}
	}
	return results, failed
}

// planNames reports whether a later step of the plan names step i's window.
func planNames(ps *planState, i int) bool {
	for j := i + 1; j < len(ps.calls); j++ {
		if stepRef(ps.calls[j].Args["window"]) == i {
			return true
		}
	}
	return false
}

// launchResult is what a launch step returns: the app, and the window it
// opened when the step waited for it.
type launchResult struct {
	App       string            `json:"app"`
	Window    compositor.Window `json:"-"`
	WindowID  string            `json:"window,omitempty"`
	Workspace string            `json:"workspace,omitempty"`
	Moved     bool              `json:"moved,omitempty"`
}

// launchTarget resolves app.launch's app and workspace: the workspace it
// names, else the focused workspace (the one on the output the person
// works on when the request is made).
func (p *planner) launchTarget(a map[string]any) (apps.App, compositor.Workspace, error) {
	ref := argStr(a, "app")
	app, ok := apps.Find(p.c.Apps(), ref)
	if !ok {
		return apps.App{}, compositor.Workspace{}, personError{i18n.G("No installed application is called \"%s\".", ref)}
	}
	if w := argStr(a, "workspace"); w != "" {
		ws, err := p.workspace(w)
		return app, ws, err
	}
	for _, s := range p.spaces {
		if s.Focused {
			return app, s, nil
		}
	}
	return app, compositor.Workspace{}, nil
}

// launchPlaced starts an application and waits, up to wait, for its new
// window; a window that opened on another workspace than ws (when given)
// is moved there and focused. Without a user manager or with a compositor
// that maps windows where they ask, the move does nothing. The compositors
// give no way to choose the workspace of a window started outside their
// own exec (sway places a new window on the focused workspace when it
// maps; niri on the active workspace of the focused output), so the shell
// moves it after it maps when the focus went elsewhere meanwhile.
func (c *Core) launchPlaced(ctx context.Context, app apps.App, argv []string, ws compositor.Workspace, wait time.Duration) (launchResult, error) {
	res := launchResult{App: app.ID, Workspace: ws.Name}
	before := map[string]bool{}
	for _, w := range c.Refresh(ctx).Windows {
		before[w.ID] = true
	}
	if err := c.Launch(ctx, app.ID, argv); err != nil {
		return res, err
	}
	c.dockNoteLaunch(app.ID)
	if wait <= 0 {
		return res, nil
	}
	deadline := time.Now().Add(wait)
	for {
		d := c.Refresh(ctx)
		match := c.dockMatcher(dock.NewIndex(c.Apps()), d.Windows)
		for _, w := range d.Windows {
			if before[w.ID] || match(w) != app.ID {
				continue
			}
			res.Window, res.WindowID = w, w.ID
			if ws.ID != "" && w.Workspace != ws.ID || ws.ID == "" && ws.Name != "" && !sameWorkspace(d.Workspaces, w.Workspace, ws.Name) {
				if err := c.Comp.MoveToWorkspace(ctx, w.ID, ws); err != nil {
					return res, err
				}
				_ = c.Comp.Focus(ctx, w.ID)
				res.Moved = true
				c.Refresh(ctx)
			}
			return res, nil
		}
		if time.Now().After(deadline) {
			return res, nil
		}
		select {
		case <-ctx.Done():
			return res, nil
		case <-time.After(150 * time.Millisecond):
		}
	}
}

// sameWorkspace reports whether the workspace id is the one named name.
func sameWorkspace(spaces []compositor.Workspace, id, name string) bool {
	for _, s := range spaces {
		if s.ID == id {
			return s.Name == name
		}
	}
	return false
}
