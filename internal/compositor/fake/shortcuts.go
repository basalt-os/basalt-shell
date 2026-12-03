package fake

import (
	"context"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/compositor"
)

// SetShortcuts records each binding as a call: "bind KEYS COMMAND".
func (a *Adapter) SetShortcuts(_ context.Context, list []compositor.KeyBinding) error {
	a.rec("shortcuts")
	for _, b := range list {
		a.rec("bind " + b.Keys + " " + strings.Join(b.Command, " "))
	}
	return nil
}
