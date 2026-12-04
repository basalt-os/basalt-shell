package shell

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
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
//     (planActions): windows, workspaces, launches, notifications and a
//     Settings page. No input, screenshot, control session, theme change,
//     shell surface, or anything planned only from the person's words.
//     window.focus only as the last step, and only for a window the plan
//     itself launched or placed.
//   - At most MaxPlanSteps steps; the run is bounded by PlanRunLimit and
//     the launches' waits for their windows by planLaunchBudget together.
//   - What a step acts on is fixed when the plan is made, as the sheet
//     shows it: each step is planned against the desktop as the earlier
//     steps leave it (a launch adds its window, a switch moves the focus),
//     and every value that would otherwise be read when it runs is written
//     into the step (pinStep: the window's id, the workspace, the windows
//     an arrangement places, the app's desktop id, the notification's
//     urgency, the page). A later step names the window an earlier launch
//     opened as "$N".
//   - When it runs, each step is planned again from exactly those values:
//     windows by id only (a window that is gone fails the step), the
//     launch's desktop entry unchanged, and the words must be the ones the
//     person approved (the windows keep their approved labels), else the
//     step fails. Nothing is looked up again.
//   - The approval carries the plan's hash: the pinned steps, every word
//     shown (steps, quoted texts) and the launches' programs. A decision
//     with another hash is refused; at the approval gate the hash is part
//     of the preview the claim must match, and only the person (never a
//     remembered rule) approves a plan.
//   - While it runs: a step counts as agent input (the shell UI's own
//     actions are refused right after it), the shell shows the plan and a
//     Stop button (Super+Shift+Escape too), and it stops when the screen
//     locks or the agent's connection ends. Every confirmation rule of a
//     proposal applies.
//   - The activity log records the plan (its request) and each step's
//     result (kind plan.step).

// MaxPlanSteps bounds the steps of one plan: a full plan shows on a
// 1080-line screen without scrolling.
const MaxPlanSteps = 20

// PlanRunLimit bounds how long a confirmed plan runs.
var PlanRunLimit = 90 * time.Second

// launchWindowWait bounds how long one launch waits for its window, and
// planLaunchBudget how long all the launches of a plan wait together.
var (
	launchWindowWait = 10 * time.Second
	planLaunchBudget = 30 * time.Second
)

// planActions are the actions a plan may hold.
var planActions = map[string]bool{
	"window.focus": true, "window.close": true, "window.move": true, "window.set_floating": true,
	"window.set_state": true, "window.to_workspace": true, "windows.arrange": true,
	"workspace.switch": true, "app.launch": true, "notification.show": true,
	"settings.open": true,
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

// launchPin is a launch step as approved: the exact desktop entry and the
// workspace its window goes to.
type launchPin struct {
	App apps.App
	WS  compositor.Workspace
}

// planState is a plan's steps as confirmed (Proposal.plan).
type planState struct {
	calls    []Call
	launches map[int]launchPin
	// shown: each window's label as the sheet showed it.
	shown map[string]string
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

// placeholder is the window of a launch step while the plan is made.
func placeholder(app apps.App, step int, ws compositor.Workspace) compositor.Window {
	return compositor.Window{ID: "$" + strconv.Itoa(step+1), AppID: app.Name, Workspace: ws.ID, Floating: true}
}

// wsRef is how a pinned step names a workspace.
func wsRef(ws compositor.Workspace) string {
	if ws.Name != "" {
		return ws.Name
	}
	return strconv.Itoa(ws.Index)
}

// planArgsRefused checks an agent's texts in a step's arguments (window
// and workspace references, the app): nothing that could show up oddly
// on the sheet. A notification's words are checked by notification.show.
func planArgsRefused(args map[string]any) string {
	for k, v := range args {
		switch x := v.(type) {
		case string:
			if k == "summary" || k == "body" {
				continue
			}
			if why := textRefused(k, x, 200); why != "" {
				return why
			}
		case []any:
			for _, it := range x {
				if s, ok := it.(string); ok {
					if why := textRefused(k, s, 200); why != "" {
						return why
					}
				}
			}
		}
	}
	return ""
}

// resolveApp finds the one installed application a plan's launch means:
// its desktop id, or its exact name, or a search that finds only one.
// A search that finds several is refused with their ids.
func resolveApp(list []apps.App, ref string) (apps.App, error) {
	r := strings.TrimSuffix(strings.TrimSpace(ref), ".desktop")
	for _, a := range list {
		if strings.EqualFold(a.ID, r) {
			return a, nil
		}
	}
	var named []apps.App
	for _, a := range list {
		if strings.EqualFold(a.Name, r) {
			named = append(named, a)
		}
	}
	if len(named) == 1 {
		return named[0], nil
	}
	found := named
	if len(found) == 0 {
		found = apps.Search(list, r)
	}
	switch len(found) {
	case 0:
		return apps.App{}, personError{i18n.G("No installed application is called \"%s\".", shownText(ref, 60))}
	case 1:
		return found[0], nil
	}
	ids := make([]string, 0, 6)
	for i, a := range found {
		if i == 5 {
			ids = append(ids, fmt.Sprintf("and %d more", len(found)-5))
			break
		}
		ids = append(ids, a.ID)
	}
	return apps.App{}, fmt.Errorf("%q matches several applications: %s; give the desktop id", shownText(ref, 60), strings.Join(ids, ", "))
}

// pinStep fills a step's defaults and fixes what it refers to, against the
// desktop as the plan's earlier steps leave it (p), so that the step acts
// on what the sheet names and nothing is looked up when it runs.
func (c *Core) pinStep(p *planner, ps *planState, i int, name string, a map[string]any) error {
	launchRef := func(ref any) error {
		n := stepRef(ref)
		if _, ok := ps.launches[n]; !ok || n >= i {
			return fmt.Errorf("%v names step %d, which is not an earlier app.launch step", ref, n+1)
		}
		return nil
	}
	pinWindow := func() (compositor.Window, error) {
		ref := a["window"]
		if stepRef(ref) >= 0 {
			if err := launchRef(ref); err != nil {
				return compositor.Window{}, err
			}
			return p.window(ref) // the launch's placeholder
		}
		if s, ok := ref.(string); ok && strings.HasPrefix(strings.TrimSpace(s), "$") {
			return compositor.Window{}, fmt.Errorf("%q is not a step reference ($1 to $%d)", s, MaxPlanSteps)
		}
		w, err := p.window(ref)
		if err != nil {
			return w, err
		}
		a["window"] = w.ID
		return w, nil
	}
	focusedWS := func() (compositor.Workspace, error) {
		for _, s := range p.spaces {
			if s.Focused {
				return s, nil
			}
		}
		return compositor.Workspace{}, errors.New("no workspace has the focus")
	}
	switch name {
	case "window.focus", "window.close", "window.set_floating", "window.set_state":
		_, err := pinWindow()
		return err
	case "window.move":
		w, err := pinWindow()
		if err != nil {
			return err
		}
		for k, v := range map[string]int{"width": w.Rect.W, "height": w.Rect.H} {
			if _, ok := a[k]; !ok {
				if v <= 0 {
					return errors.New("give width and height for a window the plan launches")
				}
				a[k] = v
			}
		}
		return nil
	case "window.to_workspace":
		if _, err := pinWindow(); err != nil {
			return err
		}
		ws, err := p.workspace(a["workspace"])
		if err != nil {
			return err
		}
		a["workspace"] = wsRef(ws)
		return nil
	case "workspace.switch":
		ws, err := p.workspace(a["workspace"])
		if err != nil {
			return err
		}
		a["workspace"] = wsRef(ws)
		return nil
	case "windows.arrange":
		var ws compositor.Workspace
		var err error
		if ref := argStr(a, "workspace"); ref != "" {
			ws, err = p.workspace(ref)
		} else {
			ws, err = focusedWS()
		}
		if err != nil {
			return err
		}
		a["workspace"] = wsRef(ws)
		var ids []any
		if list, ok := a["windows"].([]any); ok && len(list) > 0 {
			for _, ref := range list {
				if stepRef(ref) >= 0 {
					if err := launchRef(ref); err != nil {
						return err
					}
					ids = append(ids, ref)
					continue
				}
				w, err := p.window(ref)
				if err != nil {
					return err
				}
				ids = append(ids, w.ID)
			}
		} else {
			var on []string
			for _, w := range p.windows {
				if w.Workspace == ws.ID {
					on = append(on, w.ID)
				}
			}
			sort.Strings(on)
			for _, id := range on {
				ids = append(ids, id)
			}
		}
		a["windows"] = ids
		return nil
	case "app.launch":
		app, err := resolveApp(p.c.Apps(), argStr(a, "app"))
		if err != nil {
			return err
		}
		var ws compositor.Workspace
		if ref := argStr(a, "workspace"); ref != "" {
			ws, err = p.workspace(ref)
		} else {
			ws, err = focusedWS()
		}
		if err != nil {
			return err
		}
		a["app"], a["workspace"] = app.ID, wsRef(ws)
		ps.launches[i] = launchPin{App: app, WS: ws}
		return nil
	case "notification.show":
		if argStr(a, "urgency") == "" {
			a["urgency"] = "normal"
		}
		return nil
	case "settings.open":
		if argStr(a, "page") == "" {
			a["page"] = "appearance"
		}
		return nil
	}
	return fmt.Errorf("%s cannot be part of a plan", name)
}

// simulate leaves the plan's working desktop as step i would: a launch
// adds its window, a switch moves the focus, a window moves to another
// workspace or closes. Later steps are planned (and pinned) against it.
func simulate(p *planner, ps *planState, i int, name string, a map[string]any) {
	find := func(id string) int {
		for k, w := range p.windows {
			if w.ID == id {
				return k
			}
		}
		return -1
	}
	switch name {
	case "app.launch":
		l := ps.launches[i]
		p.windows = append(p.windows, placeholder(l.App, i, l.WS))
	case "workspace.switch":
		ws, _ := p.workspace(a["workspace"])
		for k := range p.spaces {
			p.spaces[k].Focused = p.spaces[k].ID == ws.ID
		}
	case "window.to_workspace":
		ws, _ := p.workspace(a["workspace"])
		if ws.ID == "" {
			// A new numbered workspace, created when the step runs.
			ws.ID = "new:" + wsRef(ws)
			p.spaces = append(p.spaces, ws)
		}
		if k := find(argStr(a, "window")); k >= 0 {
			p.windows[k].Workspace = ws.ID
		}
	case "window.close":
		if k := find(argStr(a, "window")); k >= 0 {
			p.windows = append(p.windows[:k], p.windows[k+1:]...)
		}
	}
}

// ProposePlan stores a plan for the person to confirm: each step pinned
// (pinStep) and summarized against the desktop as the earlier steps leave
// it (simulate).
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
	p.meta, p.plan = m, true
	ps := &planState{launches: map[int]launchPin{}, shown: map[string]string{}}
	for _, w := range p.windows {
		ps.shown[w.ID] = label(w)
	}
	pr := &Proposal{base: p.settings.Clone()}
	// placed: windows this plan launched or placed (window.focus may
	// name only those).
	placed := map[string]bool{}
	for i, call := range calls {
		def, ok := ActionByName(call.Action)
		if !ok {
			return refuse(fmt.Errorf("step %d: unknown action %q", i+1, call.Action))
		}
		if !planActions[def.Name] {
			return refuse(fmt.Errorf("step %d: %s cannot be part of a plan (a plan holds window, workspace, app, notification and settings page actions; ask for anything else on its own)", i+1, def.Name))
		}
		args := map[string]any{}
		for k, v := range call.Args {
			args[k] = v
		}
		if err := checkParams(def, args); err != nil {
			return refuse(fmt.Errorf("step %d: %w", i+1, err))
		}
		if why := planArgsRefused(args); why != "" {
			return refuse(fmt.Errorf("step %d: %s", i+1, why))
		}
		p.strict = false
		if err := c.pinStep(p, ps, i, def.Name, args); err != nil {
			return refuse(fmt.Errorf("step %d: %s: %w", i+1, def.Name, err))
		}
		if def.Name == "window.focus" {
			// Taking the keyboard at a moment the agent picks: only at the
			// end, and only for a window of the plan.
			if i != len(calls)-1 {
				return refuse(fmt.Errorf("step %d: window.focus may only be the last step of a plan", i+1))
			}
			if !placed[argStr(args, "window")] {
				return refuse(fmt.Errorf("step %d: window.focus may only name a window this plan launched or placed", i+1))
			}
		}
		p.strict = true
		st, err := def.plan(ctx, p, args)
		if err != nil {
			return refuse(fmt.Errorf("step %d: %s: %w", i+1, def.Name, err))
		}
		ps.calls = append(ps.calls, Call{Action: def.Name, Args: args})
		pr.Steps = append(pr.Steps, st.Summary)
		pr.StepInfo = append(pr.StepInfo, StepInfo{Quote: st.Quote, Detail: st.Detail, Destructive: st.Destructive})
		if st.end != nil {
			pr.ends = append(pr.ends, st.end)
		}
		switch def.Name {
		case "app.launch":
			placed["$"+strconv.Itoa(i+1)] = true
		case "window.move", "window.set_state", "window.to_workspace", "window.set_floating":
			placed[argStr(args, "window")] = true
		case "windows.arrange":
			for _, id := range args["windows"].([]any) {
				placed[fmt.Sprint(id)] = true
			}
		}
		simulate(p, ps, i, def.Name, args)
	}
	if p.touched {
		return refuse(errors.New("a plan cannot change the theme"))
	}
	if err := checkSteps(pr.Steps, pr.StepInfo); err != nil {
		return refuse(err)
	}
	pr.Calls = ps.calls
	pr.plan = ps
	pr.Plan = true
	pr.PlanHash = planHash(ps, pr.Steps, pr.StepInfo)
	pr.slow = true
	pr.conn = m.conn
	stored, err := c.store(ctx, m, pr)
	if err == nil && m.conn != nil {
		// The agent that asked goes away: a plan still waiting is
		// withdrawn (a running one stops, runPlan).
		go func() {
			select {
			case <-m.conn.Done():
				c.finish(pr, StatusExpired, "", "the agent that asked went away")
			case <-pr.done:
			}
		}()
	}
	return stored, err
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

// planHash binds a plan's approval to everything the person approved:
// the pinned steps (every argument, defaults filled in), the words shown
// for each step and the agent's texts quoted with it, and each launch's
// desktop entry, program and workspace.
func planHash(ps *planState, steps []string, info []StepInfo) string {
	launches := map[string]string{}
	for i, l := range ps.launches {
		launches[strconv.Itoa(i+1)] = l.App.ID + "\x00" + l.App.Exec + "\x00" + l.WS.ID
	}
	b, _ := json.Marshal(map[string]any{"calls": ps.calls, "steps": steps, "info": info, "launches": launches})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// planRunning is the plan that runs now.
type planRunning struct {
	pr     *Proposal
	cancel context.CancelCauseFunc
}

// Why a plan stopped early.
var (
	errPlanStopped = errors.New("stopped by the person")
	errPlanLocked  = errors.New("stopped: the screen locked")
	errPlanAgent   = errors.New("stopped: the agent that asked went away")
)

// StopPlan stops the running plan (anyone may: it only takes power away).
func (c *Core) StopPlan(by string) bool {
	c.mu.Lock()
	r := c.planRun
	c.mu.Unlock()
	if r == nil {
		return false
	}
	_, _ = c.Audit.Append(actPlanStep, "stop", by, "plan stopped", map[string]any{"proposal": r.pr.ID, "actor": r.pr.Actor})
	r.cancel(errPlanStopped)
	return true
}

// RunningPlan is the plan that runs now, or nil.
func (c *Core) RunningPlan() *Proposal {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.planRun == nil {
		return nil
	}
	p := c.planRun.pr.public()
	return &p
}

// runPlan runs a confirmed plan's steps in order, each planned again from
// its pinned values, stopping at the first failure, when the person stops
// it, when the screen locks or when the agent goes away.
func (c *Core) runPlan(ctx context.Context, pr *Proposal) ([]PlanStepResult, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	ctx, stopTimer := context.WithTimeoutCause(ctx, PlanRunLimit, fmt.Errorf("the plan ran out of time (%s)", PlanRunLimit))
	defer stopTimer()
	c.mu.Lock()
	c.planRun = &planRunning{pr: pr, cancel: cancel}
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		if c.planRun != nil && c.planRun.pr == pr {
			c.planRun = nil
		}
		c.mu.Unlock()
	}()
	// Never a step while the screen is locked (nobody sees it), nor for an
	// agent that left.
	go func() {
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		var gone <-chan struct{}
		if pr.conn != nil {
			gone = pr.conn.Done()
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-gone:
				cancel(errPlanAgent)
				return
			case <-t.C:
				if c.Locked() {
					cancel(errPlanLocked)
					return
				}
			}
		}
	}()
	ps := pr.plan
	results := make([]PlanStepResult, len(ps.calls))
	launched := map[int]compositor.Window{}
	budget := planLaunchBudget
	var failed error
	for i, call := range ps.calls {
		res := &results[i]
		res.Step, res.Action, res.Summary = i+1, call.Action, pr.Steps[i]
		if failed == nil && c.Locked() {
			failed = errPlanLocked
		}
		if failed == nil && ctx.Err() != nil {
			failed = context.Cause(ctx)
		}
		if failed != nil {
			res.Status = "skipped"
			continue
		}
		c.mu.Lock()
		pr.PlanAt = i + 1
		c.mu.Unlock()
		c.Broadcast("proposal", pr.public())
		start := time.Now()
		err := c.runStep(ctx, pr, i, call, launched, budget, res)
		if call.Action == "app.launch" {
			budget -= time.Since(start)
		}
		res.Status = "done"
		if err != nil {
			if ctx.Err() != nil {
				err = context.Cause(ctx)
			}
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

// runStep plans step i again from its pinned values and runs it. It counts
// as agent input: the shell UI's own actions are refused right after it.
func (c *Core) runStep(ctx context.Context, pr *Proposal, i int, call Call, launched map[int]compositor.Window, budget time.Duration, res *PlanStepResult) error {
	ps := pr.plan
	def, _ := ActionByName(call.Action)
	p := c.planner(ctx)
	p.meta, p.plan, p.strict = pr.meta, true, true
	// The windows keep the words the person approved.
	for k := range p.windows {
		if s, ok := ps.shown[p.windows[k].ID]; ok {
			p.windows[k].Shown = s
		}
	}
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
			if w.ID != lw.ID {
				continue
			}
			l := ps.launches[n]
			if l.WS.ID != "" && w.Workspace != l.WS.ID {
				return compositor.Window{}, true, fmt.Errorf("the window of step %d is no longer on workspace %s", n+1, wsRef(l.WS))
			}
			w.Shown = label(placeholder(l.App, n, l.WS))
			return w, true, nil
		}
		return compositor.Window{}, true, fmt.Errorf("the window of step %d is gone", n+1)
	}
	if call.Action == "app.launch" {
		l := ps.launches[i]
		cur, ok := appByID(c.Apps(), l.App.ID)
		if !ok || cur.Exec != l.App.Exec {
			return fmt.Errorf("the desktop entry %s changed since you approved the plan", l.App.ID)
		}
		if budget <= 0 {
			return errors.New("the plan's launches waited too long for their windows")
		}
		p.launchWait = min(launchWindowWait, budget)
	}
	done := c.inputStart()
	defer done()
	st, err := def.plan(ctx, p, call.Args)
	if err != nil {
		return err
	}
	if st.Summary != pr.Steps[i] {
		// The desktop is not what the person approved this step against.
		return fmt.Errorf("the desktop changed since you approved this step: it would now %q", st.Summary)
	}
	if st.run == nil {
		return nil
	}
	v, err := st.run(ctx)
	if lr, ok := v.(launchResult); ok {
		if lr.Window.ID == "" && err == nil {
			// A launch whose window never appears fails the plan: the
			// steps after it would act at a moment nobody chose.
			err = fmt.Errorf("no window of %s appeared", call.Args["app"])
		}
		if lr.Window.ID != "" {
			launched[i] = lr.Window
			res.Window = lr.Window.ID
		}
	}
	return err
}

// appByID is the installed application with exactly this desktop id.
func appByID(list []apps.App, id string) (apps.App, bool) {
	for _, a := range list {
		if a.ID == id {
			return a, true
		}
	}
	return apps.App{}, false
}

// launchResult is what a launch step returns: the app, and the window it
// opened when the step waited for it.
type launchResult struct {
	App       string            `json:"app"`
	Window    compositor.Window `json:"-"`
	WindowID  string            `json:"window,omitempty"`
	Workspace string            `json:"workspace,omitempty"`
	Moved     bool              `json:"moved,omitempty"`
	// ByApp: the window was found by its application, not by the
	// launched process (an application that hands a launch to its
	// running instance).
	ByApp bool `json:"by_app,omitempty"`
}

// launchTarget resolves app.launch's app and workspace: the workspace it
// names, else the focused workspace (the one on the output the person
// works on when the request is made). A plan's step (strict) names the
// exact desktop id.
func (p *planner) launchTarget(a map[string]any) (apps.App, compositor.Workspace, error) {
	ref := argStr(a, "app")
	var app apps.App
	var ok bool
	if p.strict {
		app, ok = appByID(p.c.Apps(), ref)
	} else {
		app, ok = apps.Find(p.c.Apps(), ref)
	}
	if !ok {
		return apps.App{}, compositor.Workspace{}, personError{i18n.G("No installed application is called \"%s\".", shownText(ref, 60))}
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

// launchByAppGrace is how long a launch waits for a window of its own
// process before it takes a new window of the same application from
// another process (an application that hands a launch to its running
// instance).
var launchByAppGrace = 3 * time.Second

// launchPlaced starts an application and waits, up to wait, for its new
// window: the window of the launched process (its systemd unit, from the
// process id the compositor reports), else, after launchByAppGrace, the
// one new window the dock's matcher gives the application (several are
// refused). A window that opened on another workspace than ws is moved
// there, and focused only when the person is still on ws. The compositors
// give no way to choose the workspace of a window started outside their
// own exec (sway and niri place it on the focused workspace when it maps),
// so the shell moves it after it maps.
func (c *Core) launchPlaced(ctx context.Context, app apps.App, argv []string, ws compositor.Workspace, wait time.Duration) (launchResult, error) {
	res := launchResult{App: app.ID, Workspace: ws.Name}
	before := map[string]bool{}
	for _, w := range c.Refresh(ctx).Windows {
		before[w.ID] = true
	}
	unit, err := c.launchUnit(ctx, app.ID, argv)
	if err != nil {
		return res, err
	}
	c.dockNoteLaunch(app.ID)
	if wait <= 0 {
		return res, nil
	}
	start := time.Now()
	deadline := start.Add(wait)
	for {
		d := c.Refresh(ctx)
		match := c.dockMatcher(dock.NewIndex(c.Apps()), d.Windows)
		var mine, byApp []compositor.Window
		for _, w := range d.Windows {
			if before[w.ID] {
				continue
			}
			if unit != "" && w.PID > 0 && strings.Contains(cgroupOf(w.PID), "/"+unit) {
				mine = append(mine, w)
			} else if match(w) == app.ID {
				byApp = append(byApp, w)
			}
		}
		late := unit == "" || time.Since(start) >= launchByAppGrace
		var got compositor.Window
		switch {
		case len(mine) > 0:
			got = mine[0]
		case len(byApp) == 1 && late:
			got, res.ByApp = byApp[0], true
		case len(byApp) > 1 && late:
			return res, fmt.Errorf("%d new windows of %s appeared and none belongs to the launched program; which one it opened is not known", len(byApp), app.ID)
		}
		if got.ID != "" {
			res.Window, res.WindowID = got, got.ID
			if ws.ID != "" && got.Workspace != ws.ID {
				if err := c.Comp.MoveToWorkspace(ctx, got.ID, ws); err != nil {
					return res, err
				}
				res.Moved = true
				// The focus only when the person is still on that
				// workspace: never pull them back to it.
				focused := ""
				for _, s := range d.Workspaces {
					if s.Focused {
						focused = s.ID
					}
				}
				if focused == ws.ID {
					_ = c.Comp.Focus(ctx, got.ID)
				}
				for _, w := range c.Refresh(ctx).Windows {
					if w.ID == got.ID {
						res.Window = w
					}
				}
			}
			return res, nil
		}
		if time.Now().After(deadline) {
			return res, nil
		}
		select {
		case <-ctx.Done():
			return res, context.Cause(ctx)
		case <-time.After(150 * time.Millisecond):
		}
	}
}
