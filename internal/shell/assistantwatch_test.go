package shell

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/assistant"
)

// The helper is asked at most once per pendingTTL, again right after an
// op that changes proposals; a published list is read instead of it.
func TestAssistantPendingCache(t *testing.T) {
	c, _, dir := newCore(t)
	count := filepath.Join(dir, "count")
	fake := filepath.Join(dir, "basalt")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho x >>"+count+"\necho '[{\"id\":\"p-0a1b2c\",\"title\":\"t\",\"status\":\"pending\"}]'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c.Assistant = &assistant.Bridge{Basalt: fake, Helper: filepath.Join(dir, "no-helper")}
	calls := func() int { b, _ := os.ReadFile(count); return strings.Count(string(b), "x") }
	ui := netSession(c, RoleUI)
	for i := 0; i < 3; i++ {
		if _, err := netCall(ui, "assistant.pending", nil); err != nil {
			t.Fatal(err)
		}
	}
	if n := calls(); n != 1 {
		t.Errorf("helper ran %d times for 3 reads", n)
	}
	_, _ = netCall(ui, "assistant.ignore", map[string]any{"id": "p-0a1b2c"})
	_, _ = netCall(ui, "assistant.pending", nil)
	if n := calls(); n < 2 {
		t.Errorf("not asked again after an op that changes proposals: %d", n)
	}
	// Published: the helper is not run at all.
	c.Assistant.Admin = true
	old := publishedPending
	publishedPending = func() ([]assistant.Proposal, error) {
		return []assistant.Proposal{{ID: "p-ffffff", Title: "published", Status: "pending"}}, nil
	}
	defer func() { publishedPending = old }()
	before := calls()
	c.forgetPending()
	res, err := netCall(ui, "assistant.pending", nil)
	if err != nil || calls() != before {
		t.Fatalf("published list: %v, helper ran %d", err, calls()-before)
	}
	if ps := res.([]assistant.Proposal); len(ps) != 1 || ps[0].ID != "p-ffffff" {
		t.Errorf("published list: %+v", ps)
	}
}

// A change of the published file (replaced by rename, as the assistant
// writes it) is seen at once.
func TestWatchFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "pending.json")
	_ = os.WriteFile(p, []byte("[]"), 0o600)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hits := make(chan struct{}, 10)
	done := make(chan error, 1)
	go func() { done <- watchFile(ctx, p, func() { hits <- struct{}{} }) }()
	wait := func(what string) {
		select {
		case <-hits:
		case <-time.After(5 * time.Second):
			t.Fatalf("no call: %s", what)
		}
	}
	wait("start")
	tmp := filepath.Join(dir, ".pending.json.tmp")
	_ = os.WriteFile(tmp, []byte(`[{"id":"p-0a1b2c"}]`), 0o600)
	_ = os.Rename(tmp, p)
	wait("rename")
	_ = os.WriteFile(filepath.Join(dir, "other.json"), []byte("{}"), 0o600)
	select {
	case <-hits:
		t.Error("another file's change was reported")
	case <-time.After(300 * time.Millisecond):
	}
	_ = os.Remove(p)
	select {
	case err := <-done:
		if err == nil {
			t.Error("no error when the file went away")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still watching a removed file")
	}
}

func TestChangesPending(t *testing.T) {
	for op, want := range map[string]bool{"assistant.pending": false, "assistant.show": false, "assistant.apply": true,
		"assistant.ignore": true, "updates.propose": true, "drivers.rollback": true, "ask": true, "keyboard.system": true,
		"desktop": false, "theme": false, "crash.report": false} {
		if got := changesPending(op); got != want {
			t.Errorf("%s: %v", op, got)
		}
	}
}
