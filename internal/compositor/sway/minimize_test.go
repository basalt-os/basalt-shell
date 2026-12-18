package sway

import (
	"context"
	"strings"
	"testing"
)

// Two outputs: a laptop (eDP-1, workspace 1, focused) and a monitor
// (HDMI-A-1, workspace 2) with a floating window, 20.
const twoOutputsTree = `{"id":1,"type":"root","nodes":[
 {"id":3,"type":"output","name":"__i3","nodes":[{"id":4,"type":"workspace","name":"__i3_scratch","nodes":[],"floating_nodes":[]}]},
 {"id":2,"type":"output","name":"eDP-1","nodes":[{"id":5,"type":"workspace","name":"1","nodes":[],"floating_nodes":[]}]},
 {"id":6,"type":"output","name":"HDMI-A-1","nodes":[{"id":7,"type":"workspace","name":"2","nodes":[],"floating_nodes":[
  {"id":20,"type":"floating_con","name":"notes","app_id":"notes","pid":44,"rect":{"x":2000,"y":100,"width":600,"height":400},"nodes":[]}]}]}]}`

const twoOutputs = `[{"name":"eDP-1","active":true,"focused":true},{"name":"HDMI-A-1","active":true}]`

func TestUnminimizeReturnsHome(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, workspaces, outputs string
		want                      []string
	}{
		{
			name:       "its workspace is still there",
			workspaces: `[{"name":"1","output":"eDP-1","focused":true},{"name":"2","output":"HDMI-A-1"}]`,
			outputs:    twoOutputs,
			want:       []string{`workspace --no-auto-back-and-forth "2"`, "[con_id=20] scratchpad show"},
		},
		{
			name:       "its workspace closed, its output is there",
			workspaces: `[{"name":"1","output":"eDP-1","focused":true},{"name":"3","output":"HDMI-A-1"}]`,
			outputs:    twoOutputs,
			want:       []string{`focus output "HDMI-A-1"`, "[con_id=20] scratchpad show"},
		},
		{
			name:       "its workspace moved to another output",
			workspaces: `[{"name":"1","output":"eDP-1","focused":true},{"name":"2","output":"eDP-1"},{"name":"3","output":"HDMI-A-1"}]`,
			outputs:    twoOutputs,
			want:       []string{`focus output "HDMI-A-1"`, "[con_id=20] scratchpad show"},
		},
		{
			name:       "its output is gone",
			workspaces: `[{"name":"1","output":"eDP-1","focused":true},{"name":"2","output":"eDP-1"}]`,
			outputs:    `[{"name":"eDP-1","active":true,"focused":true},{"name":"HDMI-A-1","active":false}]`,
			want:       []string{"[con_id=20] scratchpad show"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, f := newFakeAdapter(t)
			f.mu.Lock()
			f.tree = twoOutputsTree
			f.mu.Unlock()
			if err := a.Minimize(ctx, "20"); err != nil {
				t.Fatal(err)
			}
			if h := a.homes[20]; h.workspace != "2" || h.output != "HDMI-A-1" {
				t.Fatalf("home %+v", h)
			}
			f.mu.Lock()
			f.cmds = nil
			f.workspaces, f.outputs = tc.workspaces, tc.outputs
			f.mu.Unlock()
			if err := a.Unminimize(ctx, "20"); err != nil {
				t.Fatal(err)
			}
			f.mu.Lock()
			got := append([]string(nil), f.cmds...)
			f.mu.Unlock()
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("commands:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
			if _, ok := a.homes[20]; ok {
				t.Error("home kept after the restore")
			}
		})
	}
}

// A window the shell did not minimize (moved to the scratchpad by a key
// of the person's own config) is shown on the focused workspace.
func TestUnminimizeUnknownWindow(t *testing.T) {
	a, f := newFakeAdapter(t)
	if err := a.Unminimize(context.Background(), "12"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.Join(f.cmds, "\n") != "[con_id=12] scratchpad show" {
		t.Errorf("commands: %q", f.cmds)
	}
}

// A closed window's home is forgotten.
func TestHomeForgottenOnClose(t *testing.T) {
	a, f := newFakeAdapter(t)
	f.mu.Lock()
	f.tree = twoOutputsTree
	f.mu.Unlock()
	if err := a.Minimize(context.Background(), "20"); err != nil {
		t.Fatal(err)
	}
	a.windowEvent([]byte(`{"change":"close","container":{"id":20}}`))
	if _, ok := a.homes[20]; ok {
		t.Error("home kept after close")
	}
}
