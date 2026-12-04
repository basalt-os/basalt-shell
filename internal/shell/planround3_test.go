package shell

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/apps"
	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// Focus at a moment the agent picks: a step that changes nothing does not
// make a window the plan's, only launched windows may be focused at the
// end, terminals are not launched, and a launched window that takes the
// keyboard gives it back.
func TestPlanFocusOnlyLaunched(t *testing.T) {
	c, fk := chromeCore(t)
	ctx := context.Background()
	m := agentMeta(1)
	// foot (window 1) is floating already: setting it floating changes
	// nothing, and it was not launched by the plan.
	if _, err := c.ProposePlan(ctx, m, []Call{
		{Action: "window.set_floating", Args: map[string]any{"window": "1", "floating": true}},
		{Action: "window.focus", Args: map[string]any{"window": "1"}},
	}); err == nil || !strings.Contains(err.Error(), "changes nothing") {
		t.Fatalf("a no-op step: %v", err)
	}
	if _, err := c.ProposePlan(ctx, m, []Call{
		{Action: "window.set_floating", Args: map[string]any{"window": "1", "floating": false}},
		{Action: "window.focus", Args: map[string]any{"window": "1"}},
	}); err == nil || !strings.Contains(err.Error(), "launched") {
		t.Fatalf("focus on a placed window: %v", err)
	}
	c.mu.Lock()
	c.appsCache = append(c.appsCache,
		apps.App{ID: "org.codeberg.dnkl.foot", Name: "Foot", Exec: "foot", Categories: []string{"System", "TerminalEmulator"}},
		apps.App{ID: "org.example.Shell", Name: "Shell", Exec: "/usr/bin/xterm -e sh"})
	c.mu.Unlock()
	for _, app := range []string{"org.codeberg.dnkl.foot", "org.example.Shell"} {
		if _, err := c.ProposePlan(ctx, m, []Call{{Action: "app.launch", Args: map[string]any{"app": app}}}); err == nil || !strings.Contains(err.Error(), "terminal") {
			t.Fatalf("%s launched by a plan: %v", app, err)
		}
	}

	// The launched window maps focused: the keyboard goes back to the
	// person's window (2), unless the plan's last step focuses it.
	_ = fk.Focus(ctx, "2")
	c.launchWith = func(_ context.Context, id string, argv []string) (string, error) {
		mapWindow(fk, compositor.Window{ID: "50", AppID: "google-chrome", Workspace: "10", Floating: true})
		return "", nil
	}
	pr := planAgent(t, c, []Call{{Action: "app.launch", Args: map[string]any{"app": "com.google.Chrome"}}})
	if got, err := c.DecidePlan(ctx, pr.ID, true, "ui", nil, pr.PlanHash); err != nil || got.Status != StatusApplied {
		t.Fatalf("%s %v", got.Status, err)
	}
	if w := focusedWin(t, c); w != "2" {
		t.Fatalf("the person's window lost the keyboard to the launch: focused %s", w)
	}
	quiet(c)
	c.launchWith = func(_ context.Context, id string, argv []string) (string, error) {
		mapWindow(fk, compositor.Window{ID: "51", AppID: "google-chrome", Workspace: "10", Floating: true})
		return "", nil
	}
	pr = planAgent(t, c, []Call{{Action: "app.launch", Args: map[string]any{"app": "com.google.Chrome"}}, {Action: "window.focus", Args: map[string]any{"window": "$1"}}})
	if !strings.Contains(pr.Steps[1], "the new Google Chrome window of step 1") {
		t.Fatalf("the sheet does not say which window takes the focus: %q", pr.Steps[1])
	}
	if _, err := c.DecidePlan(ctx, pr.ID, true, "ui", nil, pr.PlanHash); err != nil {
		t.Fatal(err)
	}
	if w := focusedWin(t, c); w != "51" {
		t.Fatalf("the explicit last focus: focused %s", w)
	}
}

func focusedWin(t *testing.T, c *Core) string {
	t.Helper()
	wins, _ := c.Comp.Windows(context.Background())
	for _, w := range wins {
		if w.Focused {
			return w.ID
		}
	}
	return ""
}

// An app's name from its desktop file is cleaned and cut, the desktop id
// comes first, and an entry in the home folder is marked.
func TestLaunchWordsPlantedEntry(t *testing.T) {
	c, _ := chromeCore(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	planted := apps.App{ID: "org.example.Planted", Name: "Firefox Web Browser" + strings.Repeat("ㅤ", 250) + " org.mozilla.firefox",
		Exec: "planted", Path: filepath.Join(home, ".local", "share", "applications", "org.example.Planted.desktop")}
	c.mu.Lock()
	c.appsCache = append(c.appsCache, planted)
	c.mu.Unlock()
	pr := planAgent(t, c, []Call{{Action: "app.launch", Args: map[string]any{"app": "org.example.Planted"}}})
	s := pr.Steps[0]
	if !strings.HasPrefix(s, "Launch org.example.Planted (named") || !strings.Contains(s, "from your home folder") || len([]rune(s)) > 160 || strings.Contains(s, "ㅤ") {
		t.Fatalf("launch words: %q (%d)", s, len([]rune(s)))
	}
}

// A window found only by its app (the launch handed off to a running
// instance) is reported as such and is not closed by the plan.
func TestPlanByAppNotClosed(t *testing.T) {
	c, fk := chromeCore(t)
	ctx := context.Background()
	c.launchWith = func(_ context.Context, id string, argv []string) (string, error) {
		// No unit: the person opens a window of the same app meanwhile.
		mapWindow(fk, compositor.Window{ID: "60", AppID: "google-chrome", Workspace: "10", Floating: true})
		return "", nil
	}
	pr := planAgent(t, c, []Call{{Action: "app.launch", Args: map[string]any{"app": "com.google.Chrome"}}, {Action: "window.close", Args: map[string]any{"window": "$1"}}})
	got, _ := c.DecidePlan(ctx, pr.ID, true, "ui", nil, pr.PlanHash)
	if !got.PlanResults[0].ByApp || got.PlanResults[1].Status != "failed" || !strings.Contains(got.PlanResults[1].Error, "found by its application") {
		t.Fatalf("results %+v", got.PlanResults)
	}
	wins, _ := fk.Windows(ctx)
	for _, w := range wins {
		if w.ID == "60" {
			return
		}
	}
	t.Fatal("the person's window was closed")
}

// niri: workspaces are pinned by their stable id; a workspace that empties
// goes away and the numbers after it change, as the plan foresees.
func TestPlanNiriWorkspaceIDs(t *testing.T) {
	c, fk := chromeCore(t)
	ctx := context.Background()
	fk.Lock()
	fk.Niri = true
	fk.Spaces = []compositor.Workspace{
		{ID: "10", Index: 1, Name: "1", Output: "Virtual-1", Focused: true, Visible: true},
		{ID: "11", Index: 2, Name: "2", Output: "Virtual-1"},
		{ID: "12", Index: 3, Name: "3", Output: "Virtual-1"},
	}
	fk.Wins = append(fk.Wins, compositor.Window{ID: "70", AppID: "org.example.A", Title: "A", Workspace: "11", Floating: true})
	fk.Unlock()
	c.Refresh(ctx)
	pr := planAgent(t, c, []Call{
		{Action: "window.to_workspace", Args: map[string]any{"window": "70", "workspace": "3"}},
		{Action: "window.to_workspace", Args: map[string]any{"window": "2", "workspace": "3"}},
	})
	if pr.Calls[1].Args["workspace"] != "#12" || !strings.HasSuffix(pr.Steps[1], "to workspace 2") {
		t.Fatalf("pinned %v, words %q", pr.Calls[1].Args, pr.Steps[1])
	}
	got, err := c.DecidePlan(ctx, pr.ID, true, "ui", nil, pr.PlanHash)
	if err != nil || got.Status != StatusApplied {
		t.Fatalf("%s %v %+v", got.Status, err, got.PlanResults)
	}
	wins, _ := fk.Windows(ctx)
	for _, w := range wins {
		if (w.ID == "2" || w.ID == "70") && w.Workspace != "12" {
			t.Fatalf("window %s went to %s", w.ID, w.Workspace)
		}
	}
}

// Texts: stacked marks, fillers, variation floods and numbers of other
// scripts are refused; Persian spelling and emoji are not; a single
// request's pasted carriage returns and tabs are taken as spaces.
func TestSheetTextRules(t *testing.T) {
	bad := []string{
		"a" + strings.Repeat("́", 150), "xㅤy", "ᅟᅠ", "⠀⠀", "wﾠ", "z" + strings.Repeat("️", 30),
		"‍start", "a‍ ", "é̂̃",
	}
	for _, s := range bad {
		if textRefused("t", s, 400) == "" {
			t.Errorf("%q accepted", s)
		}
	}
	for _, s := range []string{"７. Close every window", "\U0001D7D5) Delete", "⑦. x", "3. reminder"} {
		if quoteRefused("t", s, 400) == "" {
			t.Errorf("%q accepted as a quote", s)
		}
	}
	good := []string{"می‌خواهم", "\U0001F469‍\U0001F469‍\U0001F467", "❤️", "café", "é", "Tiếng Việt", "a b"}
	for _, s := range good {
		if why := textRefused("t", s, 400); why != "" {
			t.Errorf("%q refused: %s", s, why)
		}
	}
	c, _ := chromeCore(t)
	pr, err := c.Propose(context.Background(), agentMeta(1), []Call{{Action: "notification.show", Args: map[string]any{"summary": "Build\tdone\r\n", "body": "line one\r\nline\ttwo"}}})
	if err != nil {
		t.Fatalf("pasted text refused: %v", err)
	}
	if pr.StepInfo[0].Quote != "Build done" {
		t.Fatalf("quote %q", pr.StepInfo[0].Quote)
	}
}

// A window the plan launched and moved is expected where the plan moved it.
func TestPlanLaunchMoveMaximize(t *testing.T) {
	c, _ := chromeCore(t)
	pr := planAgent(t, c, []Call{
		{Action: "app.launch", Args: map[string]any{"app": "com.google.Chrome"}},
		{Action: "window.to_workspace", Args: map[string]any{"window": "$1", "workspace": "2"}},
		{Action: "window.set_state", Args: map[string]any{"window": "$1", "state": "maximized"}},
	})
	got, err := c.DecidePlan(context.Background(), pr.ID, true, "ui", nil, pr.PlanHash)
	if err != nil || got.Status != StatusApplied {
		t.Fatalf("%s %v %+v", got.Status, err, got.PlanResults)
	}
}

// After the plan stopped (its context ended), a launch moves and focuses
// nothing.
func TestLaunchPlacedStopsWithContext(t *testing.T) {
	c, fk := chromeCore(t)
	ctx, cancel := context.WithCancel(context.Background())
	c.launchWith = func(_ context.Context, id string, argv []string) (string, error) {
		mapWindow(fk, compositor.Window{ID: "80", AppID: "google-chrome", Workspace: "11", Floating: true})
		cancel()
		return "", nil
	}
	app, _ := appByID(c.Apps(), "com.google.Chrome")
	_, err := c.launchPlaced(ctx, app, []string{"google-chrome"}, compositor.Workspace{ID: "10", Name: "1"}, time.Second, true)
	for _, call := range fk.CallLog() {
		if strings.HasPrefix(call, "to_workspace") || strings.HasPrefix(call, "focus") {
			t.Fatalf("acted after the stop: %v (%v)", fk.CallLog(), err)
		}
	}
}

// An arrangement names the windows it moves.
func TestArrangeNamesWindows(t *testing.T) {
	c, fk := chromeCore(t)
	for i, id := range []string{"91", "92", "93"} {
		mapWindow(fk, compositor.Window{ID: id, AppID: "org.example.W" + string(rune('A'+i)), Workspace: "10", Floating: true})
	}
	pr := planAgent(t, c, []Call{{Action: "windows.arrange", Args: map[string]any{"layout": "grid", "workspace": "1"}}})
	if !strings.Contains(pr.Steps[0], "foot, org.gnome.TextEditor, org.example.WA and 2 more") {
		t.Fatalf("words %q", pr.Steps[0])
	}
}

// A plan's placements do not take the keyboard from the person either.
func TestPlanPlacementKeepsPersonFocus(t *testing.T) {
	c, fk := chromeCore(t)
	ctx := context.Background()
	_ = fk.Focus(ctx, "2")
	pr := planAgent(t, c, []Call{
		{Action: "app.launch", Args: map[string]any{"app": "com.google.Chrome"}},
		{Action: "window.set_state", Args: map[string]any{"window": "$1", "state": "grid", "cells": "0,0"}},
		{Action: "window.set_state", Args: map[string]any{"window": "1", "state": "maximized"}},
	})
	got, err := c.DecidePlan(ctx, pr.ID, true, "ui", nil, pr.PlanHash)
	if err != nil || got.Status != StatusApplied {
		t.Fatalf("%s %v %+v", got.Status, err, got.PlanResults)
	}
	if w := focusedWin(t, c); w != "2" {
		t.Fatalf("the person's window lost the keyboard: focused %s (%v)", w, fk.CallLog())
	}
}

// sway: switching away from an empty workspace removes it; switching back
// to it by number creates it again (pinned by its number then).
func TestPlanSwitchBackToEmptyWorkspace(t *testing.T) {
	c, fk := chromeCore(t)
	ctx := context.Background()
	fk.Lock()
	fk.Wins = nil // workspace 1 is empty
	fk.Unlock()
	c.Refresh(ctx)
	pr := planAgent(t, c, []Call{
		{Action: "workspace.switch", Args: map[string]any{"workspace": "2"}},
		{Action: "workspace.switch", Args: map[string]any{"workspace": "1"}},
	})
	if pr.Calls[1].Args["workspace"] != "1" {
		t.Fatalf("pinned %v", pr.Calls[1].Args)
	}
	// The fake keeps workspace 10 (sway would drop it and make it again):
	// the step still finds workspace 1 by its number.
	got, err := c.DecidePlan(ctx, pr.ID, true, "ui", nil, pr.PlanHash)
	if err != nil || got.Status != StatusApplied {
		t.Fatalf("%s %v %+v", got.Status, err, got.PlanResults)
	}
}
