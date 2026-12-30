package shell

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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

// The published list goes away while it is watched (the assistant's
// package upgraded, its daemon restarting) and comes back: it is watched
// again within seconds, without the helper, not after the quarter of an
// hour of the background poll. Seen in the lab: a report of the check for
// updates filed right after an upgrade got no notification.
func TestWatchAssistantRewatchesSoon(t *testing.T) {
	c, _, dir := newCore(t)
	count := filepath.Join(dir, "count")
	fake := filepath.Join(dir, "basalt")
	_ = os.WriteFile(fake, []byte("#!/bin/sh\necho x >>"+count+"\necho '[]'\n"), 0o755)
	c.Assistant = &assistant.Bridge{Basalt: fake, Helper: filepath.Join(dir, "no-helper"), Admin: true}
	oldPub, oldWatch, oldEvery, oldPoll := publishedPending, watchPublished, assistantRewatchEvery, assistantPollEvery
	defer func() {
		publishedPending, watchPublished, assistantRewatchEvery, assistantPollEvery = oldPub, oldWatch, oldEvery, oldPoll
	}()
	assistantRewatchEvery, assistantPollEvery = 20*time.Millisecond, time.Hour
	var reads atomic.Int32
	publishedPending = func() ([]assistant.Proposal, error) {
		n := reads.Add(1)
		if n == 2 || n == 3 { // gone for two looks, then back
			return nil, assistant.ErrNotPublished
		}
		return []assistant.Proposal{}, nil
	}
	watches := make(chan struct{}, 4)
	watchPublished = func(ctx context.Context, changed func()) error {
		watches <- struct{}{}
		if len(watches) >= 2 {
			<-ctx.Done()
		}
		return nil // the file went away
	}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { c.WatchAssistant(ctx); close(stopped) }()
	// Stop the watcher before the variables are put back (defers run last
	// in, first out).
	defer func() { cancel(); <-stopped }()
	deadline := time.After(3 * time.Second)
	for len(watches) < 2 {
		select {
		case <-deadline:
			t.Fatalf("not watched again (%d watches, %d reads)", len(watches), reads.Load())
		case <-time.After(10 * time.Millisecond):
		}
	}
	if b, _ := os.ReadFile(count); strings.Contains(string(b), "x") {
		t.Fatal("the helper ran while the published list was looked for again")
	}
}

// The assistant did not publish its list when the shell started (an
// older assistant, upgraded under the session): the file is looked for
// every assistantLookEvery and watched as soon as it is there, without the
// helper. Seen in the lab: a new assistant under a shell that started with
// the old one got its report noticed only by the quarter hour poll.
func TestWatchAssistantFindsALaterPublishedList(t *testing.T) {
	c, _, dir := newCore(t)
	count := filepath.Join(dir, "count")
	fake := filepath.Join(dir, "basalt")
	_ = os.WriteFile(fake, []byte("#!/bin/sh\necho x >>"+count+"\necho '[]'\n"), 0o755)
	c.Assistant = &assistant.Bridge{Basalt: fake, Helper: filepath.Join(dir, "no-helper"), Admin: true}
	oldPub, oldWatch, oldLook, oldPoll := publishedPending, watchPublished, assistantLookEvery, assistantPollEvery
	assistantLookEvery, assistantPollEvery = 20*time.Millisecond, time.Hour
	var reads atomic.Int32
	publishedPending = func() ([]assistant.Proposal, error) {
		if reads.Add(1) < 4 { // not there for three looks
			return nil, assistant.ErrNotPublished
		}
		return []assistant.Proposal{}, nil
	}
	watched := make(chan struct{}, 1)
	watchPublished = func(ctx context.Context, changed func()) error {
		select {
		case watched <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { c.WatchAssistant(ctx); close(stopped) }()
	defer func() {
		cancel()
		<-stopped
		publishedPending, watchPublished, assistantLookEvery, assistantPollEvery = oldPub, oldWatch, oldLook, oldPoll
	}()
	select {
	case <-watched:
	case <-time.After(3 * time.Second):
		t.Fatalf("a list published later was not watched (%d looks)", reads.Load())
	}
	if b, _ := os.ReadFile(count); strings.Contains(string(b), "x") {
		t.Fatal("the helper ran while looking for the published list")
	}
}
