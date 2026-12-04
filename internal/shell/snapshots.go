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
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/assistant"
	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// snapRefresh coalesces the measures of the snapshots: one at a time, the
// page told when it ends.
type snapRefresh struct {
	mu        sync.Mutex
	running   bool
	measuring bool
	last      time.Time
}

var snapState snapRefresh

// snapRefreshEvery: opening the page measures again when the last measure
// is older than this (a measure reads btrfs's numbers and a few package
// databases; it runs at idle I/O priority).
var snapRefreshEvery = 2 * time.Minute

// snapRefreshRounds bounds the measures one request starts while package
// summaries are still missing (each measure computes a few of them).
const snapRefreshRounds = 4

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

// startSnapshotsMeasure runs "Measure space" in the background (one at a
// time) and sends the page that carries it (event "snapshots", with
// "measured").
func (c *Core) startSnapshotsMeasure() bool {
	snapState.mu.Lock()
	if snapState.measuring {
		snapState.mu.Unlock()
		return true
	}
	snapState.measuring = true
	snapState.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		err := c.Assistant.SnapshotsMeasure(ctx)
		var page json.RawMessage
		if err == nil {
			page, err = c.Assistant.SnapshotsPage(ctx)
		}
		snapState.mu.Lock()
		snapState.measuring = false
		snapState.mu.Unlock()
		if err != nil {
			c.sendSettings("snapshots", map[string]any{"error": err.Error(), "measured": false})
			return
		}
		c.sendSettings("snapshots", map[string]any{"page": page, "measured": true})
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
			Measure bool `json:"measure"`
		}
		_ = decode(args, &a)
		if a.Measure {
			return map[string]any{"page": raw, "measuring": c.startSnapshotsMeasure()}, nil
		}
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
		if r.Op == "rollback" {
			// The assistant's proposal lists the packages the rollback
			// changes when their report exists: measure it first (its unit,
			// a few seconds), so the sheet says what changes. A failure only
			// leaves that line out.
			_, _ = c.Assistant.SnapshotChanges(ctx, r.Snapshot, false)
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
	case "snapshots.keep":
		// Keep the snapshot started from the boot menu: the shell UI runs
		// it once the person confirmed on its sheet (settings.confirm
		// snapshot-keep); polkit asks for an administrator's password.
		if err := ss.requireUI(); err != nil {
			_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), op+" refused: not the shell UI", map[string]any{"pid": ss.pid, "op": op})
			return nil, err
		}
		if c.recentInput() {
			return nil, errors.New("a request right after agent input is not accepted; ask again")
		}
		var a struct {
			Snapshot int `json:"snapshot"`
		}
		_ = decode(args, &a)
		if a.Snapshot <= 0 || a.Snapshot != bootedSnapshot() {
			return nil, errors.New("this start does not use that snapshot from the boot menu")
		}
		err := c.Assistant.KeepBooted(ctx)
		data := map[string]any{"snapshot": a.Snapshot}
		if err != nil {
			data["error"] = err.Error()
		}
		_, _ = c.Audit.Append(actSystemChange, "apply", "ui", "snapshots.keep", data)
		if err != nil {
			return map[string]any{"ok": false, "output": err.Error()}, nil
		}
		return map[string]any{"ok": true, "output": i18n.G("Snapshot %d is kept: restart to use it as the system.", a.Snapshot)}, nil
	}
	return nil, errors.New("unknown snapshots operation")
}

// cmdlineFile is the kernel command line (variable for tests).
var cmdlineFile = "/proc/cmdline"

// bootedSnapshot is the snapshot this start uses read-only from the boot
// menu (basalt.snapshot=N), 0 on a normal start.
func bootedSnapshot() int {
	b, _ := os.ReadFile(cmdlineFile)
	for _, f := range strings.Fields(string(b)) {
		if v, ok := strings.CutPrefix(f, "basalt.snapshot="); ok {
			n, _ := strconv.Atoi(v)
			return n
		}
	}
	return 0
}

// keepSheetLines are the shell sheet's lines for keeping the snapshot this
// computer started from.
func keepSheetLines(n int) []string {
	return []string{
		i18n.G("This start uses snapshot %d from the boot menu, read only.", n),
		i18n.G("Keeping it makes it the system from the next start: a writable copy of it becomes the root, and the system as it was before stays as a snapshot."),
		i18n.G("/etc comes with it: passwords, users and groups, Wi-Fi and VPN connections, fstab and crypttab, the kernel command line. /home and the other data volumes stay as they are."),
		i18n.G("This needs an administrator's password. Restart afterwards."),
	}
}

// snapshotSheetLines are the shell sheet's own lines for the Snapshots
// page's proposals, in the person's language, from the stored actions'
// parameters (the assistant's evidence lines follow, in English).
func snapshotSheetLines(p assistant.Proposal) []string {
	var out []string
	for _, raw := range p.Actions {
		var a struct {
			Kind   string            `json:"kind"`
			Params map[string]string `json:"params"`
		}
		if json.Unmarshal(raw, &a) != nil {
			continue
		}
		switch a.Kind {
		case "snapshot.rollback":
			if k := a.Params["kernel"]; k != "" {
				out = append(out, i18n.G("The computer restarts into that snapshot with kernel %s, the newest kernel on /boot whose modules it has.", k))
			}
			out = append(out, i18n.G("/etc goes back too: passwords, users and groups, Wi-Fi and VPN connections, fstab and crypttab, the kernel command line."),
				i18n.G("Data volumes are not rolled back (databases, containers, logs, /home): data written by newer software may not work with the older software."))
			if a.Params["relabel"] == "yes" {
				out = append(out, i18n.G("That snapshot has another SELinux policy: the data volumes are relabeled at the next start, which can make it slower."))
			}
		case "snapshot.delete":
			switch a.Params["role"] {
			case "undo":
				out = append(out, i18n.G("Snapshot %s is the one Undo the last update needs: after this, the last update can no longer be undone.", a.Params["snapshot"]))
			case "driver":
				out = append(out, i18n.G("Snapshot %s is the NVIDIA driver's rollback snapshot: after this, the driver can no longer be rolled back to the system as it was before it.", a.Params["snapshot"]))
			}
		}
	}
	return out
}
