package shell

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"os/user"
	"strings"
	"time"

	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/display"
	"github.com/basalt-os/basalt-shell/internal/host"
)

// The login screen's copy of the layout (internal/display/system.go):
// when a layout is kept, and when a session starts on a set of monitors
// with a kept layout that the copy lacks, the daemon hands that layout to
// the root helper through pkexec. Only administrators (group wheel) of
// the active local session may (polkit), so for anyone else the daemon
// does not try. The login screen shows its card on the main display
// (display.ChooseMain: the person's choice, else the built-in panel, else
// the largest display in use).

// greeterHelper is the helper; greeterRun runs it with the request on its
// standard input; greeterAdmin says whether this person administers the
// computer. Tests replace them.
var (
	greeterHelper = "/usr/libexec/basalt-shell/basalt-greeter-displays"
	greeterCopy   = display.SystemPath
	greeterRun    = func(ctx context.Context, req []byte) error {
		cmd := host.CommandContext(ctx, "pkexec", greeterHelper)
		cmd.Stdin = bytes.NewReader(req)
		out, err := cmd.CombinedOutput()
		if err != nil {
			msg := strings.TrimSpace(string(out))
			if msg == "" {
				msg = err.Error()
			}
			return errors.New(msg)
		}
		return nil
	}
	greeterAdmin = func() bool {
		u, err := user.Current()
		if err != nil {
			return false
		}
		g, err := user.LookupGroup("wheel")
		if err != nil {
			return false
		}
		ids, _ := u.GroupIds()
		for _, id := range ids {
			if id == g.Gid {
				return true
			}
		}
		return false
	}
)

// greeterRequest builds the request for a layout of the connected
// displays ds.
func greeterRequest(l display.Layout, ds []compositor.Display) display.SystemRequest {
	keys := display.Keys(ds)
	byKey := map[string]compositor.Display{}
	for i, d := range ds {
		byKey[keys[i]] = d
	}
	main := display.MainOfLayout(l, func(k string) string { return byKey[k].Name }, func(k string) (int, int) {
		d := byKey[k]
		return d.PhysWidth, d.PhysHeight
	})
	return display.SystemRequest{Layout: l, Main: main}
}

// syncGreeterLayout copies a kept layout of the displays connected now to
// the login screen, in the background.
func (c *Core) syncGreeterLayout(ctx context.Context, l display.Layout) {
	if !c.GreeterCopy || os.Getenv("BASALT_HEADLESS") == "1" {
		return
	}
	if _, err := os.Stat(greeterHelper); err != nil {
		return
	}
	if !greeterAdmin() {
		c.disp.mu.Lock()
		told := c.disp.greeterTold
		c.disp.greeterTold = true
		c.disp.mu.Unlock()
		if !told {
			log.Printf("displays: the login screen keeps its own layout (only administrators set it)")
		}
		return
	}
	ds, err := c.displays(ctx)
	if err != nil || len(ds) == 0 {
		return
	}
	req := greeterRequest(l, ds)
	if display.CheckSystem(req) != nil {
		return
	}
	if f, err := display.LoadSystem(greeterCopy); err == nil && f.Has(req) {
		return
	}
	b, err := json.Marshal(req)
	if err != nil {
		return
	}
	go func() {
		c.disp.greeterMu.Lock()
		defer c.disp.greeterMu.Unlock()
		rctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := greeterRun(rctx, b)
		data := map[string]any{"displays": len(l.Displays), "main": req.Main}
		if err != nil {
			data["error"] = err.Error()
			log.Printf("displays: the login screen's copy: %v", err)
			_, _ = c.Audit.Append(actDisplays, "fail", "ui", "display layout not copied for the login screen", data)
			return
		}
		_, _ = c.Audit.Append(actDisplays, "apply", "ui", "display layout copied for the login screen", data)
	}()
}
