package shell

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/apps"
	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/compositor/fake"
)

// controlled returns a core with agent m holding a confirmed control
// session, the text editor (window 2) focused, and the quiet time over.
func controlled(t *testing.T) (*Core, *fake.Adapter, Meta) {
	t.Helper()
	c, fk, _ := newCore(t)
	ctx := context.Background()
	if err := fk.Focus(ctx, "2"); err != nil {
		t.Fatal(err)
	}
	m := agentMeta(4242)
	pr, err := c.Propose(ctx, m, []Call{{Action: "agent.control", Args: map[string]any{"reason": "fill a form", "minutes": 2}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Decide(ctx, pr.ID, true, "ui"); err != nil {
		t.Fatal(err)
	}
	c.Refresh(ctx)
	quiet(c)
	return c, fk, m
}

// quiet ends the quiet time after input and any hold.
func quiet(c *Core) {
	c.mu.Lock()
	c.lastInput = time.Now().Add(-2 * InputQuiet)
	c.inputHold = time.Time{}
	c.mu.Unlock()
}

// mapWindow adds a focused window to the fake desktop.
func mapWindow(fk *fake.Adapter, w compositor.Window) {
	fk.Lock()
	for i := range fk.Wins {
		fk.Wins[i].Focused = false
	}
	w.Focused = true
	fk.Wins = append(fk.Wins, w)
	fk.Unlock()
}

// A window of the shell (Settings) that maps while an agent types takes
// no more of the text: typing is checked again every few characters.
func TestTypingStopsWhenShellWindowMaps(t *testing.T) {
	c, fk, m := controlled(t)
	var typed []string
	c.TypeText = func(_ context.Context, s string) error {
		typed = append(typed, s)
		if len(typed) == 1 {
			// The agent's first keys opened Settings; its window maps now.
			mapWindow(fk, compositor.Window{ID: "9", AppID: "org.quickshell", Title: "Settings", Workspace: "10"})
		}
		return nil
	}
	text := "this text is longer than one piece and must not reach Settings"
	_, err := c.Input(context.Background(), m, InputRequest{Kind: "type", Text: text})
	if err == nil || !strings.Contains(err.Error(), "typing stopped") {
		t.Fatalf("typing went on into Settings: %v (typed %q)", err, typed)
	}
	if got := strings.Join(typed, ""); len(got) > typeChunk || !strings.HasPrefix(text, got) {
		t.Fatalf("typed %q", got)
	}
}

// A tab inside the text moves the focus: what follows it is checked again.
func TestTypingChecksAfterTab(t *testing.T) {
	c, fk, m := controlled(t)
	var typed []string
	c.TypeText = func(ctx context.Context, s string) error {
		typed = append(typed, s)
		if s == "\t" {
			// The tab moved the focus to a terminal.
			_ = fk.Focus(ctx, "1")
		}
		return nil
	}
	_, err := c.Input(context.Background(), m, InputRequest{Kind: "type", Text: "name\tsecret"})
	if err == nil || !strings.Contains(err.Error(), "typing stopped") {
		t.Fatalf("typing went on after the tab: %v", err)
	}
	if strings.Contains(strings.Join(typed, ""), "secret") {
		t.Fatalf("the text after the tab reached the terminal: %q", typed)
	}
}

// A change of focus the compositor reports while a piece is typed cuts it
// at once.
func TestTypingCutOnFocusEvent(t *testing.T) {
	c, fk, m := controlled(t)
	ctx := context.Background()
	c.TypeText = func(pctx context.Context, s string) error {
		go func() {
			time.Sleep(50 * time.Millisecond)
			mapWindow(fk, compositor.Window{ID: "9", AppID: "org.example.Other", Title: "Other", Workspace: "10"})
			c.Refresh(ctx)
		}()
		select {
		case <-pctx.Done():
			return pctx.Err()
		case <-time.After(3 * time.Second):
			return nil
		}
	}
	start := time.Now()
	_, err := c.Input(ctx, m, InputRequest{Kind: "type", Text: "slow keys"})
	if err == nil || !strings.Contains(err.Error(), "focus moved") {
		t.Fatalf("the piece was not cut: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("cut after %v", time.Since(start))
	}
}

// While a long text is typed, the shell UI's own actions stay refused:
// the mark of recent agent input holds for the whole run.
func TestInputMarkHeldWhileTyping(t *testing.T) {
	c, _, m := controlled(t)
	seen := 0
	c.TypeText = func(context.Context, string) error {
		c.mu.Lock()
		c.lastInput = time.Now().Add(-10 * InputQuiet) // as if typing took long
		c.mu.Unlock()
		if !c.recentInput() {
			return fmt.Errorf("not recent while typing")
		}
		seen++
		return nil
	}
	if _, err := c.Input(context.Background(), m, InputRequest{Kind: "type", Text: strings.Repeat("a", 40)}); err != nil {
		t.Fatal(err)
	}
	if seen < 3 || !c.recentInput() {
		t.Fatalf("pieces %d, recent after %v", seen, c.recentInput())
	}
}

// Agent input waits InputHold after Settings opens or a dialog of the
// shell appears.
func TestInputHeldAfterSettingsOpens(t *testing.T) {
	c, _, m := controlled(t)
	ctx := context.Background()
	c.TypeText = func(context.Context, string) error { return nil }
	c.setSettingsPID(777)
	if _, err := c.Input(ctx, m, InputRequest{Kind: "type", Text: "x"}); err == nil || !strings.Contains(err.Error(), "Settings opened") {
		t.Fatalf("input right after Settings opened: %v", err)
	}
	quiet(c)
	if _, err := c.Input(ctx, m, InputRequest{Kind: "type", Text: "x"}); err != nil {
		t.Fatal(err)
	}
	quiet(c)
	c.SetUIState(UIState{Modal: true, Split: true, Dialog: true})
	c.SetUIState(UIState{Split: true})
	if _, err := c.Input(ctx, m, InputRequest{Kind: "key", Keys: "Return"}); err == nil {
		t.Fatal("input right after a dialog of the shell opened")
	}
}

// The first key of a session waits for the confirmation sheet that is
// closing after the person granted it, instead of being refused.
func TestFirstKeyWaitsForClosingSheet(t *testing.T) {
	c, fk, _ := newCore(t)
	ctx := context.Background()
	_ = fk.Focus(ctx, "2")
	keys := 0
	c.KeyCombo = func(context.Context, string) error { keys++; return nil }
	m := agentMeta(4242)
	// The sheet shows the request.
	c.SetUIState(UIState{Modal: true, Split: true, Sheet: true})
	pr, err := c.Propose(ctx, m, []Call{{Action: "agent.control", Args: map[string]any{"reason": "fill a form"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Decide(ctx, pr.ID, true, "ui"); err != nil {
		t.Fatal(err)
	}
	quiet(c)
	// While the sheet holds the keyboard, no window has the focus.
	fk.Lock()
	for i := range fk.Wins {
		fk.Wins[i].Focused = false
	}
	fk.Unlock()
	go func() {
		// The UI takes the sheet down a moment after the decision, and
		// the compositor gives the window its focus back a moment later.
		time.Sleep(150 * time.Millisecond)
		c.SetUIState(UIState{Split: true})
		time.Sleep(200 * time.Millisecond)
		_ = fk.Focus(ctx, "2")
	}()
	if _, err := c.Input(ctx, m, InputRequest{Kind: "key", Keys: "ctrl+l"}); err != nil {
		t.Fatalf("first key: %v", err)
	}
	if keys != 1 {
		t.Fatalf("keys %d", keys)
	}
	// A sheet that stays (another dialog) still refuses, after the wait.
	old := sheetSettle
	sheetSettle = 100 * time.Millisecond
	defer func() { sheetSettle = old }()
	quiet(c)
	c.SetUIState(UIState{Modal: true, Split: true, Sheet: true})
	quiet(c)
	if _, err := c.Input(ctx, m, InputRequest{Kind: "key", Keys: "ctrl+l"}); err == nil {
		t.Fatal("input while the sheet stays open")
	}
}

// A confirmation Settings waits for is shown again to a shell UI that
// (re)connects, counts as an open dialog, and ends when Settings goes.
func TestSettingsConfirmSurvivesUIRestart(t *testing.T) {
	c, _, _ := newCore(t)
	_, cancel := c.Subscribe() // the shell UI listens
	defer cancel()
	c.setSettingsPID(555)
	c.noteSettingsGate("g-7", "Download the model base")
	type out struct {
		r   map[string]any
		err error
	}
	done := make(chan out, 1)
	go func() {
		r, err := c.settingsConfirm(context.Background(), "gate", "g-7", "")
		done <- out{r, err}
	}()
	ui := netSession(c, RoleUI)
	var got []settingsReq
	for i := 0; i < 50 && len(got) == 0; i++ {
		time.Sleep(20 * time.Millisecond)
		res, err := netCall(ui, "state", nil)
		if err != nil {
			t.Fatal(err)
		}
		got, _ = res.(map[string]any)["settings_confirms"].([]settingsReq)
	}
	if len(got) != 1 || got[0].Summary != "Download the model base" {
		t.Fatalf("a restarted shell UI gets %v", got)
	}
	// Agents read none of it.
	res, _ := netCall(netSession(c, RoleAgent), "state", nil)
	if js, _ := json.Marshal(res.(map[string]any)["settings_confirms"]); string(js) != "null" {
		t.Fatalf("an agent reads %s", js)
	}
	if why := c.modalOpen(); why == "" {
		t.Fatal("a confirmation of Settings does not hold agent input back")
	}
	// Settings closes: the wait ends at once.
	c.setSettingsPID(0)
	select {
	case o := <-done:
		if o.err == nil {
			t.Fatalf("withdrawn request answered %v", o.r)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the request outlived Settings")
	}
	if c.settingsConfirmPending() {
		t.Fatal("still pending")
	}
}

// The wait of settings.confirm ends with the connection of Settings.
func TestSettingsConfirmEndsWithConnection(t *testing.T) {
	c, _, _ := newCore(t)
	_, cancel := c.Subscribe()
	defer cancel()
	c.setSettingsPID(556)
	c.noteSettingsGate("g-8", "x")
	ctx, stop := context.WithCancel(context.Background())
	ss := &session{s: &Server{Core: c}, role: RoleSettings, pid: 556, client: "basalt-settings", ctx: ctx}
	done := make(chan error, 1)
	go func() {
		_, err := netCall(ss, "settings.confirm", map[string]any{"kind": "gate", "id": "g-8"})
		done <- err
	}()
	time.Sleep(100 * time.Millisecond)
	stop()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("settings.confirm outlived its connection")
	}
}

// chromeCore has Google Chrome installed: desktop id com.google.Chrome,
// windows with the app id google-chrome.
func chromeCore(t *testing.T) (*Core, *fake.Adapter) {
	t.Helper()
	t.Setenv("BASALT_SHELL_NO_UNIT", "1")
	c, fk, _ := newCore(t)
	c.mu.Lock()
	c.appsCache = []apps.App{
		{ID: "com.google.Chrome", Name: "Google Chrome", Exec: "google-chrome %U", WMClass: "google-chrome"},
		{ID: "org.example.Silent", Name: "Silent", Exec: "/opt/silent/run"},
		{ID: "org.gnome.TextEditor", Name: "Text Editor", Exec: "gnome-text-editor"},
	}
	c.appsTime = time.Now().Add(time.Hour)
	c.mu.Unlock()
	return c, fk
}

// window_* tools accept the desktop id an app was launched with.
func TestWindowByDesktopID(t *testing.T) {
	c, fk := chromeCore(t)
	ctx := context.Background()
	mapWindow(fk, compositor.Window{ID: "7", AppID: "google-chrome", Title: "New Tab", Workspace: "10", Floating: true, Rect: compositor.Rect{X: 10, Y: 10, W: 800, H: 600}})
	pr, err := c.Propose(ctx, agentMeta(1), []Call{{Action: "window.set_state", Args: map[string]any{"window": "com.google.Chrome", "state": "maximized"}}})
	if err != nil {
		t.Fatalf("by desktop id: %v", err)
	}
	if !strings.Contains(pr.Steps[0], "(id 7)") {
		t.Fatalf("steps %v", pr.Steps)
	}
	// Two windows of it: the agent is told which ones.
	mapWindow(fk, compositor.Window{ID: "8", AppID: "google-chrome", Title: "Mail", Workspace: "10", Floating: true, Rect: compositor.Rect{X: 20, Y: 20, W: 800, H: 600}})
	_, err = c.Propose(ctx, agentMeta(1), []Call{{Action: "window.focus", Args: map[string]any{"window": "com.google.Chrome"}}})
	if err == nil || !strings.Contains(err.Error(), "2 windows match") || !strings.Contains(err.Error(), "id 7") || !strings.Contains(err.Error(), "id 8") {
		t.Fatalf("ambiguous: %v", err)
	}
	// By window id it is exact.
	if _, err := c.Propose(ctx, agentMeta(1), []Call{{Action: "window.focus", Args: map[string]any{"window": "8"}}}); err != nil {
		t.Fatal(err)
	}
}

// activity with limit returns the most recent records, counted after
// what agents do not read.
func TestActivityLimitMostRecent(t *testing.T) {
	c, _, _ := newCore(t)
	for i := 0; i < 30; i++ {
		_, _ = c.Audit.Append(actDock, "apply", "ui", fmt.Sprintf("dock %d", i), nil)
		_, _ = c.Audit.Append(actNetSecrets, "ask", "ui", "hidden", nil)
	}
	ss := netSession(c, RoleAgent)
	res, err := netCall(ss, "activity", map[string]any{"limit": 5, "newest_first": true})
	if err != nil {
		t.Fatal(err)
	}
	recs := res.([]AgentRecord)
	if len(recs) != 5 {
		t.Fatalf("%d records", len(recs))
	}
	for i := 1; i < len(recs); i++ {
		if recs[i].Time.After(recs[i-1].Time) {
			t.Fatalf("not newest first: %v", recs)
		}
	}
	// n still works, oldest first.
	res, _ = netCall(ss, "activity", map[string]any{"n": 3})
	if len(res.([]AgentRecord)) != 3 {
		t.Fatalf("n: %v", res)
	}
}

// planAgent proposes a plan as agent pid 1 and returns it.
func planAgent(t *testing.T, c *Core, steps []Call) *Proposal {
	t.Helper()
	pr, err := c.ProposePlan(context.Background(), agentMeta(1), steps)
	if err != nil {
		t.Fatal(err)
	}
	return pr
}

// A plan launches windows and places them, with one confirmation.
func TestPlanLaunchAndPlace(t *testing.T) {
	c, fk := chromeCore(t)
	ctx := context.Background()
	var steps []Call
	for i := 0; i < 3; i++ {
		steps = append(steps,
			Call{Action: "app.launch", Args: map[string]any{"app": "com.google.Chrome"}},
			Call{Action: "window.set_state", Args: map[string]any{"window": fmt.Sprintf("$%d", 2*i+1), "state": "grid", "cells": fmt.Sprintf("%d,0", i)}})
	}
	pr := planAgent(t, c, steps)
	if len(pr.Steps) != 6 || !strings.Contains(pr.Steps[1], "the new Google Chrome window of step 1") || pr.PlanHash == "" {
		t.Fatalf("plan %v %q", pr.Steps, pr.PlanHash)
	}
	// One decision, with the hash of what the sheet showed.
	if _, err := c.DecidePlan(ctx, pr.ID, true, "ui", nil, "wrong"); err == nil {
		t.Fatal("approved with another plan's hash")
	}
	got, err := c.DecidePlan(ctx, pr.ID, true, "ui", nil, pr.PlanHash)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusApplied || len(got.PlanResults) != 6 {
		t.Fatalf("plan %s %+v", got.Status, got.PlanResults)
	}
	moves := 0
	for _, call := range fk.CallLog() {
		if strings.HasPrefix(call, "move ") {
			moves++
		}
	}
	if moves != 3 {
		t.Fatalf("placed %d windows: %v", moves, fk.CallLog())
	}
	for _, r := range got.PlanResults {
		if r.Status != "done" {
			t.Fatalf("step %+v", r)
		}
	}
	steps2 := 0
	for _, r := range c.Audit.Tail(0) {
		if r.Kind == actPlanStep {
			steps2++
		}
	}
	if steps2 != 6 {
		t.Fatalf("%d step records", steps2)
	}
}

// A declined plan runs nothing; a failing step stops the plan.
func TestPlanDeclineAndFailure(t *testing.T) {
	c, fk := chromeCore(t)
	ctx := context.Background()
	old := launchWindowWait
	launchWindowWait = 300 * time.Millisecond
	defer func() { launchWindowWait = old }()
	pr := planAgent(t, c, []Call{{Action: "app.launch", Args: map[string]any{"app": "com.google.Chrome"}}})
	if _, err := c.DecidePlan(ctx, pr.ID, false, "ui", nil, ""); err != nil {
		t.Fatal(err)
	}
	for _, call := range fk.CallLog() {
		if strings.HasPrefix(call, "spawn") {
			t.Fatal("a declined plan ran")
		}
	}
	// The silent app's window never appears: the step that names it fails
	// and the next one is skipped.
	pr = planAgent(t, c, []Call{
		{Action: "app.launch", Args: map[string]any{"app": "org.example.Silent"}},
		{Action: "window.set_state", Args: map[string]any{"window": "$1", "state": "maximized"}},
		{Action: "workspace.switch", Args: map[string]any{"workspace": "2"}},
	})
	got, err := c.DecidePlan(ctx, pr.ID, true, "ui", nil, pr.PlanHash)
	if err == nil || got.Status != StatusFailed {
		t.Fatalf("status %s err %v", got.Status, err)
	}
	st := []string{got.PlanResults[0].Status, got.PlanResults[1].Status, got.PlanResults[2].Status}
	if st[0] != "failed" || st[1] != "skipped" || st[2] != "skipped" {
		t.Fatalf("results %+v", got.PlanResults)
	}
}

// What a plan may not hold, and what it may not name.
func TestPlanRules(t *testing.T) {
	c, _ := chromeCore(t)
	ctx := context.Background()
	m := agentMeta(1)
	bad := [][]Call{
		{{Action: "agent.control", Args: map[string]any{"reason": "x"}}},
		{{Action: "screen.capture", Args: map[string]any{}}},
		{{Action: "theme.switch", Args: map[string]any{"mode": "light"}}},
		{{Action: "session.power", Args: map[string]any{"op": "lock"}}},
		{{Action: "window.focus", Args: map[string]any{"window": "$1"}}},
		{{Action: "window.focus", Args: map[string]any{"window": "2"}}, {Action: "window.focus", Args: map[string]any{"window": "$1"}}},
		{{Action: "app.launch", Args: map[string]any{"app": "com.google.Chrome", "bogus": 1}}},
	}
	for _, steps := range bad {
		if _, err := c.ProposePlan(ctx, m, steps); err == nil {
			t.Errorf("plan accepted: %v", steps)
		}
	}
	var many []Call
	for i := 0; i <= MaxPlanSteps; i++ {
		many = append(many, Call{Action: "workspace.switch", Args: map[string]any{"workspace": "1"}})
	}
	if _, err := c.ProposePlan(ctx, m, many); err == nil {
		t.Error("too many steps accepted")
	}
	// A confirmation right after agent input is refused for plans too.
	pr := planAgent(t, c, []Call{{Action: "workspace.switch", Args: map[string]any{"workspace": "2"}}})
	c.mu.Lock()
	c.lastInput = time.Now()
	c.mu.Unlock()
	if _, err := c.DecidePlan(ctx, pr.ID, true, "ui", nil, pr.PlanHash); err == nil {
		t.Fatal("a plan confirmed right after agent input")
	}
}

// An agent's launch puts the window on the workspace the person was on
// when it asked, even when the focus moved meanwhile.
func TestLaunchKeepsPersonWorkspace(t *testing.T) {
	c, fk := chromeCore(t)
	ctx := context.Background()
	pr, err := c.Propose(ctx, agentMeta(1), []Call{{Action: "app.launch", Args: map[string]any{"app": "com.google.Chrome"}}})
	if err != nil {
		t.Fatal(err)
	}
	// The focus goes to workspace 2 before the window maps (the fake maps
	// new windows on workspace 10 = "1"; move the focus to "2" and make
	// it map there).
	if err := fk.SwitchWorkspace(ctx, compositor.Workspace{ID: "11", Name: "2"}); err != nil {
		t.Fatal(err)
	}
	fk.SpawnWorkspace = "11"
	got, err := c.Decide(ctx, pr.ID, true, "ui")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, call := range fk.CallLog() {
		if strings.HasPrefix(call, "to_workspace ") && strings.HasSuffix(call, " 1") {
			found = true
		}
	}
	if !found {
		t.Fatalf("not moved back: %v (%+v)", fk.CallLog(), got.Result)
	}
	// The person stays where they went: the moved window is not focused
	// (which would switch them back to workspace 1).
	for _, call := range fk.CallLog() {
		if strings.HasPrefix(call, "focus ") || strings.HasPrefix(call, "workspace ") && call != "workspace 2" {
			t.Fatalf("the person was moved: %v", fk.CallLog())
		}
	}
	spaces, _ := fk.Workspaces(ctx)
	for _, s := range spaces {
		if s.Focused && s.ID != "11" {
			t.Fatalf("the focused workspace is now %s", s.Name)
		}
	}
}
