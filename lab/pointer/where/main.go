// Command where prints where the pointer is, for the lab (no third-party
// code, no cgo). sway has no IPC request for the pointer's position, so
// where maps a transparent overlay (wlr-layer-shell) over every output;
// sway sends the pointer's position to the one under it (it rebases the
// cursor when a layer surface maps), and where prints that output's name
// and the position in surface (logical) coordinates, then exits:
//
//	HEADLESS-2 120.00 300.50
//
// sway does not always send the position to an overlay that maps on an
// output other than the first (seen on a second headless output), so once
// every overlay is mapped where asks sway to send it again with
// "seat - cursor move 0 0" (a relative move by nothing; the shell's
// RefreshPointer does the same). The overlay takes no keyboard and lives
// for a few milliseconds, so the session's focus is untouched. Exit status 1 when no output reported the
// pointer within the timeout. Lab only; not installed.
//
//	where [-timeout 3s]
package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

type global struct {
	name, version uint32
}

type output struct {
	id    uint32
	name  string
	surf  uint32
	layer uint32
}

type client struct {
	conn    *net.UnixConn
	rd      *bufio.Reader
	next    uint32
	reg     uint32
	globals map[string]global
	outs    []*output
}

func u32(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }
func i32(v int) []byte    { return u32(uint32(int32(v))) }
func wstr(s string) []byte {
	n := len(s) + 1
	b := make([]byte, 4+(n+3)/4*4)
	binary.LittleEndian.PutUint32(b, uint32(n))
	copy(b[4:], s)
	return b
}
func fixed(b []byte) float64 { return float64(int32(binary.LittleEndian.Uint32(b))) / 256 }
func at(b []byte, i int) uint32 {
	return binary.LittleEndian.Uint32(b[4*i:])
}

// rstr reads the string argument that starts at byte offset off.
func rstr(b []byte, off int) string {
	n := int(binary.LittleEndian.Uint32(b[off:]))
	if n == 0 || off+4+n > len(b) {
		return ""
	}
	return string(b[off+4 : off+4+n-1])
}

func (c *client) id() uint32 { c.next++; return c.next - 1 }

func (c *client) send(obj uint32, op uint16, oob []byte, parts ...[]byte) {
	msg := make([]byte, 8, 64)
	for _, b := range parts {
		msg = append(msg, b...)
	}
	binary.LittleEndian.PutUint32(msg, obj)
	binary.LittleEndian.PutUint32(msg[4:], uint32(len(msg))<<16|uint32(op))
	if _, _, err := c.conn.WriteMsgUnix(msg, oob, nil); err != nil {
		fatal(err)
	}
}

func (c *client) read() (obj uint32, op uint16, body []byte, err error) {
	var hdr [8]byte
	full := func(b []byte) error {
		for n := 0; n < len(b); {
			m, err := c.rd.Read(b[n:])
			if err != nil {
				return err
			}
			n += m
		}
		return nil
	}
	if err = full(hdr[:]); err != nil {
		return
	}
	obj = binary.LittleEndian.Uint32(hdr[:])
	w := binary.LittleEndian.Uint32(hdr[4:])
	body = make([]byte, int(w>>16)-8)
	return obj, uint16(w), body, full(body)
}

func (c *client) bindName(g global, iface string, max uint32) uint32 {
	id := c.id()
	c.send(c.reg, 0, nil, u32(g.name), wstr(iface), u32(min(max, g.version)), u32(id))
	return id
}

func (c *client) bind(iface string, max uint32) uint32 {
	g, ok := c.globals[iface]
	if !ok {
		fatal(fmt.Errorf("the compositor has no %s", iface))
	}
	return c.bindName(g, iface, max)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "where:", err)
	os.Exit(1)
}

func connect() (*net.UnixConn, error) {
	d := os.Getenv("WAYLAND_DISPLAY")
	if d == "" {
		return nil, errors.New("WAYLAND_DISPLAY is not set")
	}
	if !filepath.IsAbs(d) {
		d = filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), d)
	}
	return net.DialUnix("unix", nil, &net.UnixAddr{Name: d, Net: "unix"})
}

// roundtrip reads events until the compositor answers a wl_display.sync,
// handing every other event to fn.
func (c *client) roundtrip(fn func(obj uint32, op uint16, b []byte)) {
	cb := c.id()
	c.send(1, 0, nil, u32(cb))
	for {
		obj, op, b, err := c.read()
		if err != nil {
			fatal(err)
		}
		if obj == cb && op == 0 {
			return
		}
		fn(obj, op, b)
	}
}

func displayError(obj uint32, op uint16, b []byte) {
	if obj == 1 && op == 0 {
		fatal(fmt.Errorf("protocol error %d on object %d: %s", at(b, 1), at(b, 0), rstr(b, 8)))
	}
}

// buffer makes a transparent w x h buffer (zeros in ARGB8888).
func (c *client) buffer(shm uint32, w, h int) uint32 {
	f, err := os.CreateTemp(os.Getenv("XDG_RUNTIME_DIR"), ".where-*")
	if err != nil {
		fatal(err)
	}
	_ = os.Remove(f.Name())
	defer f.Close()
	size := w * h * 4
	if err := f.Truncate(int64(size)); err != nil {
		fatal(err)
	}
	pool := c.id()
	c.send(shm, 0, syscall.UnixRights(int(f.Fd())), u32(pool), i32(size))
	buf := c.id()
	c.send(pool, 0, nil, u32(buf), i32(0), i32(w), i32(h), i32(w*4), u32(0))
	c.send(pool, 1, nil) // wl_shm_pool.destroy
	return buf
}

func main() {
	timeout := flag.Duration("timeout", 3*time.Second, "how long to wait for the pointer")
	flag.Parse()
	conn, err := connect()
	if err != nil {
		fatal(err)
	}
	c := &client{conn: conn, rd: bufio.NewReader(conn), next: 2, globals: map[string]global{}}
	c.reg = c.id()
	c.send(1, 1, nil, u32(c.reg)) // wl_display.get_registry
	var outs []global
	c.roundtrip(func(obj uint32, op uint16, b []byte) {
		displayError(obj, op, b)
		if obj == c.reg && op == 0 {
			iface := rstr(b, 4)
			n := int(binary.LittleEndian.Uint32(b[4:]))
			g := global{name: at(b, 0), version: binary.LittleEndian.Uint32(b[8+(n+3)/4*4:])}
			if iface == "wl_output" {
				outs = append(outs, g)
			} else {
				c.globals[iface] = g
			}
		}
	})
	comp := c.bind("wl_compositor", 4)
	shm := c.bind("wl_shm", 1)
	seat := c.bind("wl_seat", 5)
	ls := c.bind("zwlr_layer_shell_v1", 1)
	for _, g := range outs {
		if g.version < 4 {
			fatal(errors.New("wl_output older than version 4 has no name"))
		}
		c.outs = append(c.outs, &output{id: c.bindName(g, "wl_output", 4)})
	}
	pointer := c.id()
	c.send(seat, 0, nil, u32(pointer)) // wl_seat.get_pointer
	c.roundtrip(func(obj uint32, op uint16, b []byte) {
		displayError(obj, op, b)
		for _, o := range c.outs {
			if obj == o.id && op == 4 {
				o.name = rstr(b, 0)
			}
		}
	})
	// One overlay per output, covering all of it (exclusive zone -1: the
	// panels' zones too), no keyboard.
	for _, o := range c.outs {
		o.surf = c.id()
		c.send(comp, 0, nil, u32(o.surf))
		o.layer = c.id()
		c.send(ls, 0, nil, u32(o.layer), u32(o.surf), u32(o.id), u32(3), wstr("basalt-lab-where"))
		c.send(o.layer, 1, nil, u32(15)) // set_anchor: top, bottom, left, right
		c.send(o.layer, 2, nil, i32(-1)) // set_exclusive_zone
		c.send(o.layer, 4, nil, u32(0))  // set_keyboard_interactivity: none
		c.send(o.surf, 6, nil)           // commit, for the first configure
	}
	go func() {
		time.Sleep(*timeout)
		fmt.Fprintln(os.Stderr, "where: no output reported the pointer")
		os.Exit(1)
	}()
	shown, synced := map[uint32]bool{}, uint32(0)
	for {
		obj, op, b, err := c.read()
		if err != nil {
			fatal(err)
		}
		displayError(obj, op, b)
		if obj == synced && synced != 0 {
			// Every overlay is mapped: sway sends the position again.
			go func() { _ = exec.Command("swaymsg", "-q", "seat - cursor move 0 0").Run() }()
		}
		if obj == pointer && op == 0 { // wl_pointer.enter
			surf := at(b, 1)
			for _, o := range c.outs {
				if o.surf == surf {
					fmt.Printf("%s %.2f %.2f\n", o.name, fixed(b[8:]), fixed(b[12:]))
					os.Exit(0)
				}
			}
		}
		for _, o := range c.outs {
			if obj == o.layer && op == 0 { // configure
				w, h := int(at(b, 1)), int(at(b, 2))
				c.send(o.layer, 6, nil, u32(at(b, 0))) // ack_configure
				if w > 0 && h > 0 {
					c.send(o.surf, 1, nil, u32(c.buffer(shm, w, h)), i32(0), i32(0))
					c.send(o.surf, 2, nil, i32(0), i32(0), i32(w), i32(h))
				}
				c.send(o.surf, 6, nil)
				shown[o.surf] = true
				if len(shown) == len(c.outs) && synced == 0 {
					synced = c.id()
					c.send(1, 0, nil, u32(synced)) // wl_display.sync
				}
			}
			if obj == o.layer && op == 1 { // closed
				fatal(fmt.Errorf("the overlay on %s was closed", o.name))
			}
		}
	}
}
