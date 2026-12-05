package sway

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"
)

// The binding mode events reach the daemon (the window grid's watchdog):
// sway's "mode" event becomes an Event of Kind "mode" with the mode's
// name, and the subscription asks sway for them.
func TestSubscribeModeEvents(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sway.sock")
	l, err := net.Listen("unix", p)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	asked := make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		hdr := make([]byte, 14)
		if _, err := io.ReadFull(c, hdr); err != nil {
			return
		}
		body := make([]byte, binary.LittleEndian.Uint32(hdr[6:]))
		_, _ = io.ReadFull(c, body)
		asked <- string(body)
		send := func(typ uint32, payload string) {
			out := make([]byte, 14)
			copy(out, magic)
			binary.LittleEndian.PutUint32(out[6:], uint32(len(payload)))
			binary.LittleEndian.PutUint32(out[10:], typ)
			_, _ = c.Write(append(out, payload...))
		}
		send(msgSubscribe, `{"success":true}`)
		send(0x80000002, `{"change":"basalt-grid","pango_markup":false}`)
		send(0x80000002, `{"change":"default","pango_markup":false}`)
		time.Sleep(time.Second)
	}()
	a := New(p)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, err := a.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := <-asked; got != `["window","workspace","output","input","mode"]` {
		t.Fatalf("subscribed to %s", got)
	}
	var modes []string
	for len(modes) < 2 {
		select {
		case ev := <-ch:
			if ev.Kind == "mode" {
				modes = append(modes, ev.Mode)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("mode events: %v", modes)
		}
	}
	if modes[0] != GridKeysMode || modes[1] != "default" {
		t.Fatalf("mode events: %v", modes)
	}
}
