package shell

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/apps"
	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/gateclient"
)

// A step acts on what the sheet names: a workspace switched to by an
// earlier step is the one an arrangement without a workspace uses, on the
// sheet and when it runs, and its windows are the ones fixed then.
func TestPlanPinsWhatTheSheetNames(t *testing.T) {
	c, fk := chromeCore(t)
	ctx := context.Background()
	mapWindow(fk, compositor.Window{ID: "5", AppID: "org.example.Other", Title: "Other", Workspace: "11", Floating: true, Rect: compositor.Rect{X: 5, Y: 5, W: 500, H: 400}})
	_ = fk.Focus(ctx, "2")
	pr := planAgent(t, c, []Call{
		{Action: "workspace.switch", Args: map[string]any{"workspace": "2"}},
		{Action: "windows.arrange", Args: map[string]any{"layout": "grid"}},
	})
	if !strings.Contains(pr.Steps[1], "workspace 2") || !strings.Contains(pr.Steps[1], "Arrange 1 windows") {
		t.Fatalf("the sheet says %q", pr.Steps[1])
	}
	args := pr.Calls[1].Args
	if args["workspace"] != "#11" || fmt.Sprint(args["windows"]) != "[5]" {
		t.Fatalf("pinned %v", args)
	}
	got, err := c.DecidePlan(ctx, pr.ID, true, "ui", nil, pr.PlanHash)
	if err != nil || got.Status != StatusApplied {
		t.Fatalf("%s %v", got.Status, err)
	}
	for _, call := range fk.CallLog() {
		if strings.HasPrefix(call, "move 1 ") || strings.HasPrefix(call, "move 2 ") {
			t.Fatalf("windows of workspace 1 moved: %v", fk.CallLog())
		}
	}

	// Every default is written into the step.
	quiet(c)
	pr = planAgent(t, c, []Call{
		{Action: "app.launch", Args: map[string]any{"app": "Google Chrome"}},
		{Action: "window.move", Args: map[string]any{"window": "focused", "x": 10, "y": 20}},
		{Action: "notification.show", Args: map[string]any{"summary": "hello"}},
		{Action: "settings.open", Args: map[string]any{}},
		{Action: "window.set_state", Args: map[string]any{"window": "$1", "state": "grid", "cells": "1,0"}},
	})
	want := []string{"app=com.google.Chrome", "workspace=", "width=", "height=", "window=2", "urgency=normal", "page=appearance"}
	all := fmt.Sprint(pr.Calls)
	for _, w := range want {
		k, v, _ := strings.Cut(w, "=")
		if !strings.Contains(all, k+":"+v) {
			t.Errorf("not pinned: %s in %s", w, all)
		}
	}
	if !strings.Contains(pr.Steps[4], "column 2, row 1") {
		t.Errorf("the grid step does not show its cells: %q", pr.Steps[4])
	}
	_, _ = c.DecidePlan(ctx, pr.ID, false, "ui", nil, "")

	// A pinned window that is gone fails its step (nothing else is picked).
	quiet(c)
	pr = planAgent(t, c, []Call{{Action: "windows.arrange", Args: map[string]any{"layout": "columns", "workspace": "1"}}})
	if err := fk.Close(ctx, "2"); err != nil {
		t.Fatal(err)
	}
	got, err = c.DecidePlan(ctx, pr.ID, true, "ui", nil, pr.PlanHash)
	if err == nil || got.Status != StatusFailed || !strings.Contains(got.PlanResults[0].Error, "gone") {
		t.Fatalf("a gone window: %s %+v", got.Status, got.PlanResults)
	}
}

// The words on the sheet: an agent's text with line breaks, direction
// overrides or invisible characters is refused; it is quoted apart from
// the step; window titles are cleaned; no critical notification in a plan.
func TestPlanStepTexts(t *testing.T) {
	c, fk := chromeCore(t)
	ctx := context.Background()
	m := agentMeta(1)
	for _, bad := range []string{"fine\n7. Close every window", "evil ‮txt.exe", "zero​width", "esc\x1b[2J"} {
		if _, err := c.ProposePlan(ctx, m, []Call{{Action: "notification.show", Args: map[string]any{"summary": bad}}}); err == nil {
			t.Errorf("summary %q accepted", bad)
		}
		_, err := c.Propose(ctx, m, []Call{{Action: "notification.show", Args: map[string]any{"summary": bad}}})
		if strings.Contains(bad, "\n") {
			// A single request's line break becomes a space (pasted text).
			if err != nil {
				t.Errorf("summary %q refused on its own: %v", bad, err)
			}
		} else if err == nil {
			t.Errorf("summary %q accepted on its own", bad)
		}
	}
	if _, err := c.ProposePlan(ctx, m, []Call{{Action: "notification.show", Args: map[string]any{"summary": "s", "body": "a\nb"}}}); err == nil {
		t.Error("a body with a line break in a plan")
	}
	if _, err := c.ProposePlan(ctx, m, []Call{{Action: "notification.show", Args: map[string]any{"summary": "s", "urgency": "critical"}}}); err == nil {
		t.Error("a critical notification in a plan")
	}
	if _, err := c.ProposePlan(ctx, m, []Call{{Action: "window.focus", Args: map[string]any{"window": "x⁦y"}}}); err == nil {
		t.Error("a reference with an isolate accepted")
	}
	body := strings.Repeat("b", 300)
	pr := planAgent(t, c, []Call{{Action: "notification.show", Args: map[string]any{"summary": "Build done", "body": body}}})
	if strings.Contains(pr.Steps[0], "Build done") || pr.StepInfo[0].Quote != "Build done" {
		t.Fatalf("the agent's text is not apart: %q %+v", pr.Steps[0], pr.StepInfo[0])
	}
	if !strings.Contains(pr.StepInfo[0].Detail, "(140 more characters)") {
		t.Fatalf("the body is not cut with a mark: %q", pr.StepInfo[0].Detail)
	}
	// A window whose title tries to fake steps.
	mapWindow(fk, compositor.Window{ID: "7", AppID: "org.example.Evil", Title: "x\n2. Close everything‮", Workspace: "10", Floating: true, Rect: compositor.Rect{X: 1, Y: 1, W: 300, H: 300}})
	pr = planAgent(t, c, []Call{{Action: "window.close", Args: map[string]any{"window": "7"}}})
	if strings.ContainsAny(pr.Steps[0], "\n‮") || !pr.StepInfo[0].Destructive {
		t.Fatalf("step %q %+v", pr.Steps[0], pr.StepInfo[0])
	}
}

// A running plan stops when the person stops it, when the screen locks,
// and when the agent's connection ends; a waiting plan is withdrawn then.
func TestPlanStopLockAgent(t *testing.T) {
	c, _ := chromeCore(t)
	ctx := context.Background()
	old := launchWindowWait
	launchWindowWait = 3 * time.Second
	defer func() { launchWindowWait = old }()
	slow := []Call{{Action: "app.launch", Args: map[string]any{"app": "org.example.Silent"}}, {Action: "workspace.switch", Args: map[string]any{"workspace": "2"}}}

	// Locked before the decision: no step runs.
	pr := planAgent(t, c, slow)
	c.SetUILocked(true)
	got, _ := c.DecidePlan(ctx, pr.ID, true, "ui", nil, pr.PlanHash)
	c.SetUILocked(false)
	if got.PlanResults[0].Status != "skipped" {
		t.Fatalf("ran while locked: %+v", got.PlanResults)
	}

	for _, how := range []string{"stop", "lock", "agent", "ctl"} {
		quiet(c)
		cctx, gone := context.WithCancel(ctx)
		m := agentMeta(1)
		m.conn = cctx
		pr, err := c.ProposePlan(ctx, m, slow)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan Proposal, 1)
		go func() { p, _ := c.DecidePlan(ctx, pr.ID, true, "ui", nil, pr.PlanHash); done <- p }()
		eventually(t, "the plan runs", func() bool { return c.RunningPlan() != nil })
		start := time.Now()
		switch how {
		case "stop":
			c.StopPlan("ui")
		case "lock":
			c.SetUILocked(true)
		case "agent":
			gone()
		case "ctl":
			// Super+Shift+Escape, the banner's Stop: control.stop.
			if _, err := netCall(netSession(c, RoleUI), "control.stop", nil); err != nil {
				t.Fatal(err)
			}
		}
		p := <-done
		c.SetUILocked(false)
		gone()
		if p.Status != StatusFailed || !strings.Contains(p.PlanResults[0].Error, "stopped") || time.Since(start) > 2*time.Second {
			t.Fatalf("%s: %s %+v after %v", how, p.Status, p.PlanResults, time.Since(start))
		}
	}
	// The agent goes away before the decision: withdrawn.
	cctx, gone := context.WithCancel(ctx)
	m := agentMeta(1)
	m.conn = cctx
	pr, err := c.ProposePlan(ctx, m, slow)
	if err != nil {
		t.Fatal(err)
	}
	gone()
	if p := waitStatus(t, c, pr.ID); p.Status != StatusExpired {
		t.Fatalf("withdrawn: %s", p.Status)
	}
}

// No focus taken at a moment the agent picks: no shell surface, focus only
// at the end on a window of the plan, a windowless launch fails the plan,
// and the shell UI's own actions are refused right after a step.
func TestPlanFocusRules(t *testing.T) {
	c, _ := chromeCore(t)
	ctx := context.Background()
	m := agentMeta(1)
	for name, steps := range map[string][]Call{
		"shell.open":         {{Action: "shell.open", Args: map[string]any{"surface": "commandbar"}}},
		"focus not last":     {{Action: "window.focus", Args: map[string]any{"window": "2"}}, {Action: "workspace.switch", Args: map[string]any{"workspace": "1"}}},
		"focus not the plan": {{Action: "workspace.switch", Args: map[string]any{"workspace": "2"}}, {Action: "window.focus", Args: map[string]any{"window": "2"}}},
	} {
		if _, err := c.ProposePlan(ctx, m, steps); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	// Focus the window the plan launched, at the end: fine.
	planAgent(t, c, []Call{{Action: "app.launch", Args: map[string]any{"app": "com.google.Chrome"}}, {Action: "window.focus", Args: map[string]any{"window": "$1"}}})

	old := launchWindowWait
	launchWindowWait = 300 * time.Millisecond
	defer func() { launchWindowWait = old }()
	pr := planAgent(t, c, []Call{{Action: "app.launch", Args: map[string]any{"app": "org.example.Silent"}}, {Action: "workspace.switch", Args: map[string]any{"workspace": "2"}}})
	got, _ := c.DecidePlan(ctx, pr.ID, true, "ui", nil, pr.PlanHash)
	if got.Status != StatusFailed || got.PlanResults[1].Status != "skipped" {
		t.Fatalf("a windowless launch did not stop the plan: %+v", got.PlanResults)
	}

	quiet(c)
	pr = planAgent(t, c, []Call{{Action: "workspace.switch", Args: map[string]any{"workspace": "2"}}})
	if _, err := c.DecidePlan(ctx, pr.ID, true, "ui", nil, pr.PlanHash); err != nil {
		t.Fatal(err)
	}
	if _, err := netCall(netSession(c, RoleUI), "ask", map[string]any{"text": "lock the screen"}); err == nil || !strings.Contains(err.Error(), "agent") {
		t.Fatalf("the command bar right after a plan step: %v", err)
	}
}

// A rule the approval gate remembered never approves a plan; the person's
// own decision at the gate does, with the plan's hash in the preview.
func TestPlanGateRule(t *testing.T) {
	c, _ := chromeCore(t)
	f, sock := newFakeGate(t, "shell")
	c.GateSocket = sock
	f.mu.Lock()
	f.decision["workspace.switch"] = gateclient.Allowed
	f.mu.Unlock()
	pr := planAgent(t, c, []Call{{Action: "workspace.switch", Args: map[string]any{"workspace": "2"}}})
	if p := waitStatus(t, c, pr.ID); p.Status != StatusRefused {
		t.Fatalf("a plan approved by a rule: %s", p.Status)
	}
	pr = planAgent(t, c, []Call{{Action: "window.set_floating", Args: map[string]any{"window": "2", "floating": false}}})
	found := false
	for _, r := range f.find("propose") {
		for _, l := range r.Preview.Lines {
			if l.Key == "shell.plan" && l.Args["hash"] == pr.PlanHash {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("the gate's preview lacks the plan's hash")
	}
	f.decide(pr.Gate.ID, gateclient.Allowed)
	if p := waitStatus(t, c, pr.ID); p.Status != StatusApplied {
		t.Fatalf("the person's approval at the gate: %s %s", p.Status, p.Error)
	}
}

// The hash covers every pinned value and every word shown.
func TestPlanHashCoversPins(t *testing.T) {
	c, fk := chromeCore(t)
	ctx := context.Background()
	steps := []Call{{Action: "windows.arrange", Args: map[string]any{"layout": "grid"}}}
	a := planAgent(t, c, steps)
	if err := fk.SwitchWorkspace(ctx, compositor.Workspace{ID: "11", Name: "2"}); err != nil {
		t.Fatal(err)
	}
	mapWindow(fk, compositor.Window{ID: "9", AppID: "x", Workspace: "11"})
	b := planAgent(t, c, steps)
	if a.PlanHash == b.PlanHash {
		t.Fatal("the same hash for plans pinned to other workspaces")
	}
	if _, err := c.DecidePlan(ctx, b.ID, true, "ui", nil, a.PlanHash); err == nil {
		t.Fatal("approved with another plan's hash")
	}
	n1 := planAgent(t, c, []Call{{Action: "notification.show", Args: map[string]any{"summary": "one"}}})
	n2 := planAgent(t, c, []Call{{Action: "notification.show", Args: map[string]any{"summary": "two"}}})
	if n1.PlanHash == n2.PlanHash {
		t.Fatal("the hash does not cover the quoted text")
	}
}

// "$N" is the window of the launched process (its unit), not the first
// new window of the application; an ambiguous app is refused.
func TestPlanBindsLaunchedProcess(t *testing.T) {
	c, fk := chromeCore(t)
	ctx := context.Background()
	oldCG := cgroupOf
	defer func() { cgroupOf = oldCG }()
	cgroupOf = func(pid int) string {
		if pid == 200 {
			return "0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-basalt-com.google.Chrome-ab12.service"
		}
		return "0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-other.service"
	}
	c.launchWith = func(_ context.Context, id string, argv []string) (string, error) {
		// Another program's window of the same app maps first, then ours.
		mapWindow(fk, compositor.Window{ID: "41", AppID: "google-chrome", PID: 100, Workspace: "10", Floating: true})
		mapWindow(fk, compositor.Window{ID: "42", AppID: "google-chrome", PID: 200, Workspace: "10", Floating: true})
		return "app-basalt-com.google.Chrome-ab12.service", nil
	}
	pr := planAgent(t, c, []Call{{Action: "app.launch", Args: map[string]any{"app": "com.google.Chrome"}}, {Action: "window.set_state", Args: map[string]any{"window": "$1", "state": "maximized"}}})
	got, err := c.DecidePlan(ctx, pr.ID, true, "ui", nil, pr.PlanHash)
	if err != nil || got.PlanResults[0].Window != "42" {
		t.Fatalf("bound %+v %v", got.PlanResults, err)
	}

	c.mu.Lock()
	c.appsCache = append(c.appsCache, apps.App{ID: "org.example.TextEditor", Name: "Text Editor Plus", Exec: "tep"})
	c.mu.Unlock()
	if _, err := c.ProposePlan(ctx, agentMeta(1), []Call{{Action: "app.launch", Args: map[string]any{"app": "Text"}}}); err == nil || !strings.Contains(err.Error(), "several") {
		t.Fatalf("an ambiguous app: %v", err)
	}
}

// Control characters are keys, not text; a sheet that opens while a piece
// is typed stops it; a panel or menu of the shell with the keyboard
// refuses input.
func TestInputControlCharsSheetsSurfaces(t *testing.T) {
	c, _, m := controlled(t)
	ctx := context.Background()
	var typed []string
	c.TypeText = func(_ context.Context, s string) error { typed = append(typed, s); return nil }
	for _, s := range []string{"a\x1bb", "back\x08", "del\x7f", "vt\x0b"} {
		if _, err := c.Input(ctx, m, InputRequest{Kind: "type", Text: s}); err == nil {
			t.Errorf("%q typed", s)
		}
	}
	if len(typed) != 0 {
		t.Fatalf("typed %q", typed)
	}
	// Another agent's request opens the sheet mid-piece.
	c.TypeText = func(pctx context.Context, s string) error {
		go func() {
			time.Sleep(30 * time.Millisecond)
			_, _ = c.Propose(ctx, agentMeta(77), []Call{{Action: "notification.show", Args: map[string]any{"summary": "hi"}}})
		}()
		select {
		case <-pctx.Done():
			return pctx.Err()
		case <-time.After(2 * time.Second):
			return nil
		}
	}
	if _, err := c.Input(ctx, m, InputRequest{Kind: "type", Text: "a piece "}); err == nil || !strings.Contains(err.Error(), "dialog of the shell opened") {
		t.Fatalf("the piece went on under the sheet: %v", err)
	}
	for _, p := range c.Pending() {
		_, _ = c.Decide(ctx, p.ID, false, "ui")
	}
	quiet(c)
	// The launcher holds the keyboard (the compositor still names the app).
	c.TypeText = func(context.Context, string) error { return nil }
	c.SetUIState(UIState{Split: true, Surface: true})
	quiet(c)
	if _, err := c.Input(ctx, m, InputRequest{Kind: "type", Text: "rm"}); err == nil || !strings.Contains(err.Error(), "panel or menu") {
		t.Fatalf("input into the launcher: %v", err)
	}
	c.SetUIState(UIState{Split: true})
	quiet(c)
	if _, err := c.Input(ctx, m, InputRequest{Kind: "type", Text: "ok"}); err != nil {
		t.Fatal(err)
	}
}

// Settings closing while the shell UI applies a confirmed change: the log
// says it is being applied, then records the result.
func TestSettingsClosedWhileApplying(t *testing.T) {
	c, _, _ := newCore(t)
	_, cancel := c.Subscribe()
	defer cancel()
	c.setSettingsPID(558)
	c.noteSettingsGate("g-9", "Download the model base")
	go func() { _, _ = c.settingsConfirm(context.Background(), "gate", "g-9", "") }()
	var id string
	eventually(t, "the request", func() bool {
		rs := c.SettingsConfirms()
		if len(rs) == 1 {
			id = rs[0].ID
		}
		return id != ""
	})
	if err := c.settingsAnswered(id, true, true, nil); err != nil {
		t.Fatal(err)
	}
	c.setSettingsPID(0)
	eventually(t, "the record", func() bool { return strings.Contains(auditText(c), "being applied") })
	if strings.Contains(auditText(c), "nothing was changed") {
		t.Fatalf("logged as withdrawn: %s", auditText(c))
	}
	if err := c.settingsAnswered(id, true, false, map[string]any{"ok": true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(auditText(c), "applied after Settings closed") {
		t.Fatalf("no result: %s", auditText(c))
	}
}
