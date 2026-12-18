package sway

import (
	"context"
	"strconv"
)

// home is where a window was when the shell minimized it.
type home struct {
	workspace string // the workspace's name
	output    string // the output the workspace was on
}

// Minimize hides a window in sway's scratchpad, remembering its
// workspace and output for Unminimize.
func (a *Adapter) Minimize(_ context.Context, id string) error {
	c, err := conID(id)
	if err != nil {
		return err
	}
	n, _ := strconv.ParseInt(id, 10, 64)
	h, found := a.whereIs(n)
	if err := a.run(c + "move scratchpad"); err != nil {
		return err
	}
	if found {
		a.mu.Lock()
		a.homes[n] = h
		a.mu.Unlock()
	}
	return nil
}

// Unminimize shows a minimized window and focuses it: on the workspace
// it was minimized from when that workspace is still on the same output,
// else on the output's current workspace while the output exists, else
// (or for a window the shell did not minimize) on the focused workspace.
// sway's scratchpad show keeps the window's position when it fits the
// output it is shown on, so it comes back where it was.
func (a *Adapter) Unminimize(_ context.Context, id string) error {
	c, err := conID(id)
	if err != nil {
		return err
	}
	n, _ := strconv.ParseInt(id, 10, 64)
	a.mu.Lock()
	h, ok := a.homes[n]
	a.mu.Unlock()
	if ok {
		if to := a.homeCommand(h); to != "" {
			// A failure here leaves the focus where it is: the window is
			// still shown, on the focused workspace.
			_ = a.run(to)
		}
	}
	if err := a.run(c + "scratchpad show"); err != nil {
		return err
	}
	a.mu.Lock()
	delete(a.homes, n)
	a.mu.Unlock()
	return nil
}

// homeCommand is the sway command that focuses where h was, or "" when
// its output is gone (sway moved its workspaces elsewhere) or unknown.
func (a *Adapter) homeCommand(h home) string {
	var outs []struct {
		Name   string `json:"name"`
		Active bool   `json:"active"`
	}
	if err := a.do(msgGetOutputs, nil, &outs); err != nil {
		return ""
	}
	active := false
	for _, o := range outs {
		if o.Name == h.output && o.Active {
			active = true
		}
	}
	if !active {
		return ""
	}
	var wss []struct {
		Name   string `json:"name"`
		Output string `json:"output"`
	}
	if err := a.do(msgGetWorkspaces, nil, &wss); err == nil {
		for _, w := range wss {
			if w.Name == h.workspace && w.Output == h.output {
				// --no-auto-back-and-forth: with workspace_auto_back_and_forth
				// on, naming the focused workspace would leave it.
				return "workspace --no-auto-back-and-forth " + quote(h.workspace)
			}
		}
	}
	// The workspace closed when it lost its last window: the output's
	// current workspace instead.
	return "focus output " + quote(h.output)
}

// whereIs finds the workspace and output of window id (not in the
// scratchpad).
func (a *Adapter) whereIs(id int64) (home, bool) {
	var root node
	if err := a.do(msgGetTree, nil, &root); err != nil {
		return home{}, false
	}
	var found home
	var walk func(n *node, out, ws string) bool
	walk = func(n *node, out, ws string) bool {
		switch n.Type {
		case "output":
			out = n.Name
		case "workspace":
			if n.Name == "__i3_scratch" {
				return false
			}
			ws = n.Name
		}
		if n.ID == id && ws != "" {
			found = home{workspace: ws, output: out}
			return true
		}
		for i := range n.Nodes {
			if walk(&n.Nodes[i], out, ws) {
				return true
			}
		}
		for i := range n.FloatingNodes {
			if walk(&n.FloatingNodes[i], out, ws) {
				return true
			}
		}
		return false
	}
	ok := walk(&root, "", "")
	return found, ok
}
