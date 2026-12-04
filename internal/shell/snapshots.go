package shell

// Settings, Snapshots (docs/design.md, "Snapshots"): the system's
// snapshots, what one of them differs in from the system now, and the
// system assistant's proposals to roll back, delete, clean up or take a
// snapshot by hand. The daemon only relays: the reports come from the
// assistant (internal/assistant/snapshots.go), every change is the
// assistant's proposal, confirmed on the shell's sheet and applied by the
// assistant's executor or the approval gate.
//
// Who reads what. The person's programs (the shell UI and Settings) read
// the page in full and may store proposals. Agents read a coarse summary
// only: whether snapshots work here, how many there are, the oldest and
// newest dates, and the space they hold; never the descriptions (a
// snapshot taken by hand carries the person's words), the package names
// or the files, and they cannot store any of the proposals here. The
// system assistant's own MCP server keeps its snapshot tools and its
// proposal mechanism as they are.

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/assistant"
	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// snapRefresh coalesces the measures of the snapshots: one at a time, the
// page told when it ends.
type snapRefresh struct {
	mu      sync.Mutex
	running bool
	last    time.Time
}

var snapState snapRefresh

// snapRefreshEvery: opening the page measures again when the last measure
// is older than this (a measure reads btrfs's numbers and a few package
// databases; it runs at idle I/O priority).
var snapRefreshEvery = 2 * time.Minute

// snapRefreshRounds bounds the measures one request starts while package
// summaries are still missing (each measure computes a few of them).
const snapRefreshRounds = 4

// AgentSnapshots is what agents read of the snapshots.
type AgentSnapshots struct {
	Available  bool       `json:"available"`
	Count      int        `json:"count"`
	Oldest     *time.Time `json:"oldest,omitempty"`
	Newest     *time.Time `json:"newest,omitempty"`
	TotalBytes *int64     `json:"total_bytes,omitempty"`
	Coarse     bool       `json:"coarse"`
}

// snapshotsForAgents reduces the page to counts and dates.
func snapshotsForAgents(raw json.RawMessage) AgentSnapshots {
	var p struct {
		Available bool `json:"available"`
		Entries   []struct {
			Numbers []int     `json:"numbers"`
			Time    time.Time `json:"time"`
		} `json:"entries"`
		Space struct {
			State string `json:"state"`
			Total int64  `json:"total_bytes"`
		} `json:"space"`
	}
	a := AgentSnapshots{Coarse: true}
	if json.Unmarshal(raw, &p) != nil {
		return a
	}
	a.Available = p.Available
	for _, e := range p.Entries {
		a.Count += len(e.Numbers)
		t := e.Time
		if t.IsZero() {
			continue
		}
		if a.Oldest == nil || t.Before(*a.Oldest) {
			a.Oldest = &t
		}
		if a.Newest == nil || t.After(*a.Newest) {
			a.Newest = &t
		}
	}
	if p.Space.State == "measured" || p.Space.State == "inconsistent" {
		total := p.Space.Total
		a.TotalBytes = &total
	}
	return a
}

// startSnapshotsRefresh measures the snapshots in the background (root's
// unit) and sends the new page to Settings (event "snapshots"). force:
// even when the last measure is recent.
func (c *Core) startSnapshotsRefresh(force bool) bool {
	snapState.mu.Lock()
	if snapState.running || (!force && time.Since(snapState.last) < snapRefreshEvery) {
		running := snapState.running
		snapState.mu.Unlock()
		return running
	}
	snapState.running = true
	snapState.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		var page json.RawMessage
		var err error
		for round := 0; round < snapRefreshRounds; round++ {
			if err = c.Assistant.SnapshotsRefresh(ctx); err != nil {
				break
			}
			page, err = c.Assistant.SnapshotsPage(ctx)
			if err != nil {
				break
			}
			var p struct {
				Pending int `json:"summaries_pending"`
			}
			if json.Unmarshal(page, &p) != nil || p.Pending == 0 {
				break
			}
			// Show what is known so far; the next round computes more.
			c.sendSettings("snapshots", map[string]any{"page": page, "refreshing": true})
		}
		snapState.mu.Lock()
		snapState.running, snapState.last = false, time.Now()
		snapState.mu.Unlock()
		if err != nil {
			c.sendSettings("snapshots", map[string]any{"error": err.Error(), "refreshing": false})
			return
		}
		c.sendSettings("snapshots", map[string]any{"page": page, "refreshing": false})
	}()
	return true
}

// snapshotsOp handles snapshots.state, snapshots.changes and
// snapshots.propose.
func (c *Core) snapshotsOp(ctx context.Context, ss *session, op string, args json.RawMessage) (any, error) {
	if c.Assistant == nil || !c.Assistant.Available() {
		return nil, errors.New(i18n.G("The system assistant (basalt) is not installed: Snapshots needs it."))
	}
	switch op {
	case "snapshots.state":
		raw, err := c.Assistant.SnapshotsPage(ctx)
		if errors.Is(err, assistant.ErrSnapshotsUnsupported) {
			return map[string]any{"coming_soon": true}, nil
		}
		if !ss.person() {
			// Agents: counts and dates from the cached report; they never
			// start a measure.
			if err != nil {
				return AgentSnapshots{Coarse: true}, nil
			}
			return snapshotsForAgents(raw), nil
		}
		if err != nil {
			return nil, err
		}
		var a struct {
			Refresh bool `json:"refresh"`
		}
		_ = decode(args, &a)
		refreshing := c.startSnapshotsRefresh(a.Refresh)
		return map[string]any{"page": raw, "refreshing": refreshing}, nil
	case "snapshots.changes":
		if err := ss.requirePerson(); err != nil {
			_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), op+" refused: not the shell UI", map[string]any{"pid": ss.pid, "op": op})
			return nil, err
		}
		var a struct {
			Snapshot int  `json:"snapshot"`
			Files    bool `json:"files"`
		}
		if err := decode(args, &a); err != nil {
			return nil, err
		}
		if a.Snapshot <= 0 || a.Snapshot > 9999999 {
			return nil, errors.New("not a snapshot number")
		}
		return c.Assistant.SnapshotChanges(ctx, a.Snapshot, a.Files)
	case "snapshots.propose":
		// Store the assistant's proposal; Settings then asks the shell to
		// confirm it (settings.confirm) and the shell UI applies it like
		// any other. Only the person: an agent never rolls the system back
		// or deletes a snapshot from here.
		if err := ss.requirePerson(); err != nil {
			_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), op+" refused: not the shell UI", map[string]any{"pid": ss.pid, "op": op})
			return nil, err
		}
		if c.recentInput() {
			return nil, errors.New("a request right after agent input is not accepted; ask again")
		}
		var r assistant.SnapshotRequest
		if err := decode(args, &r); err != nil {
			return nil, err
		}
		p, err := c.Assistant.SnapshotsPropose(ctx, r)
		data := map[string]any{"assistant_proposal": p.ID, "op": r.Op, "snapshots": len(r.Snapshots)}
		if r.Op == "rollback" {
			data["snapshot"] = r.Snapshot
		}
		if err != nil {
			data["error"] = err.Error()
		}
		_, _ = c.Audit.Append(actSystemChange, "propose", ss.actor(), "snapshots."+r.Op, data)
		if err != nil {
			return nil, err
		}
		return p, nil
	}
	return nil, errors.New("unknown snapshots operation")
}
