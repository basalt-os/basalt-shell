// Command wlprobe is a Wayland test window for the lab (no third-party
// code, no cgo): it draws a pattern that encodes its own surface
// coordinates, so a screenshot says which part of the surface is shown at
// each place of the screen, and it prints every pointer event with the
// coordinates the compositor sent, so the two can be compared. It can also
// do what applications do with their own title bars: ask to be maximized,
// minimized, moved and resized, ask for the window menu, open dialogs, and
// resize themselves. Lab only; not installed.
//
//	wlprobe [flags]
//
// Kinds of window (-kind):
//
//	server    the compositor draws the title bar (xdg-decoration: server)
//	client    its own decorations, with a shadow margin around them (GTK, Qt)
//	subtitle  its own title bar on a subsurface above the main surface,
//	          inside the window geometry (foot, libdecor)
//	plain     no xdg-decoration at all
//
// Events go to standard output, one JSON object per line. Commands come on
// standard input, "WINDOW COMMAND [ARGS]" per line:
//
//	main maximize | unmaximize | minimize | fullscreen | unfullscreen
//	main menu X Y       ask for the window menu at X, Y of the window
//	main move           start a move with the last pointer press
//	main resize EDGES   start a resize with it (xdg_toplevel.resize_edge)
//	main size W H       the client resizes itself
//	main min W H, main max W H
//	main dialog NAME W H [KIND]   a child window (set_parent)
//	NAME close
package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Block is the side of one pattern square, in surface pixels.
const Block = 32

// Title and Margin are the sizes of the "subtitle" title bar and of the
// "client" shadow margin.
const (
	Title  = 26
	Margin = 20
)

type global struct {
	name, version uint32
}

// surface is one wl_surface with its pattern.
type surface struct {
	id, buf uint32
	w, h    int
	mark    byte // the pattern's blue channel: which surface this is
	margin  int
}

// window is one xdg_toplevel.
type window struct {
	name, kind                 string
	main                       surface
	title                      *surface // "subtitle"
	sub                        uint32   // its wl_subsurface
	xdg, top, deco             uint32
	w, h                       int // window geometry
	nextW, nextH               int
	states                     []string
	maxW, maxH                 int
	minW, minH                 int
	incW, incH                 int
	stubborn                   bool // keeps its size whatever the compositor asks
	configured, closed, redraw bool
	parent                     *window
}

type probe struct {
	conn *net.UnixConn
	mu   sync.Mutex // one message at a time, and the state below
	next uint32
	rd   *bufio.Reader

	globals                                          map[string]global
	reg, compositor, subcomp, shm, seat, ptr, wm, dm uint32
	wins                                             map[string]*window
	focus                                            string // "window/surface" under the pointer
	serial                                           uint32 // of the last press
	appID                                            string
	out                                              *json.Encoder
	outMu                                            sync.Mutex
	start                                            time.Time
}

func (p *probe) emit(m map[string]any) {
	p.outMu.Lock()
	defer p.outMu.Unlock()
	m["t"] = time.Since(p.start).Milliseconds()
	_ = p.out.Encode(m)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "wlprobe:", err)
	os.Exit(1)
}

// --- wire format ---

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

func (p *probe) id() uint32 { p.next++; return p.next - 1 }

func (p *probe) send(obj uint32, op uint16, oob []byte, parts ...[]byte) {
	msg := make([]byte, 8, 64)
	for _, b := range parts {
		msg = append(msg, b...)
	}
	binary.LittleEndian.PutUint32(msg, obj)
	binary.LittleEndian.PutUint32(msg[4:], uint32(len(msg))<<16|uint32(op))
	if _, _, err := p.conn.WriteMsgUnix(msg, oob, nil); err != nil {
		fatal(err)
	}
}

func (p *probe) read() (obj uint32, op uint16, body []byte, err error) {
	var hdr [8]byte
	full := func(b []byte) error {
		for n := 0; n < len(b); {
			m, err := p.rd.Read(b[n:])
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

func (p *probe) bind(iface string, max uint32) uint32 {
	g, ok := p.globals[iface]
	if !ok {
		return 0
	}
	id := p.id()
	p.send(p.reg, 0, nil, u32(g.name), wstr(iface), u32(min(max, g.version)), u32(id))
	return id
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

// --- drawing ---

// draw fills s with the pattern and attaches it: the square at column c
// and row r (Block pixels each, from the surface's origin) has the color
// (5+3c, 5+3r, mark). A margin is transparent.
func (p *probe) draw(s *surface) {
	stride := s.w * 4
	size := stride * s.h
	f, err := os.CreateTemp(os.Getenv("XDG_RUNTIME_DIR"), ".wlprobe-*")
	if err != nil {
		fatal(err)
	}
	defer f.Close()
	_ = os.Remove(f.Name())
	px := make([]byte, size)
	for y := range s.h {
		for x := range s.w {
			if x < s.margin || y < s.margin || x >= s.w-s.margin || y >= s.h-s.margin {
				continue
			}
			o := y*stride + x*4
			px[o], px[o+1], px[o+2], px[o+3] = s.mark, byte(5+3*(y/Block)), byte(5+3*(x/Block)), 255
		}
	}
	if _, err := f.Write(px); err != nil {
		fatal(err)
	}
	pool, buf := p.id(), p.id()
	p.send(p.shm, 0, syscall.UnixRights(int(f.Fd())), u32(pool), i32(size))
	p.send(pool, 0, nil, u32(buf), i32(0), i32(s.w), i32(s.h), i32(stride), u32(0)) // ARGB8888
	p.send(pool, 1, nil)
	p.send(s.id, 1, nil, u32(buf), i32(0), i32(0))
	p.send(s.id, 2, nil, i32(0), i32(0), i32(s.w), i32(s.h))
	// The old buffer stays until the process ends (a lab window).
	s.buf = buf
}

// commit draws the window at its geometry size.
func (p *probe) commit(w *window) {
	gx, gy := 0, 0
	w.main.w, w.main.h = w.w, w.h
	switch w.kind {
	case "client":
		// No shadow around a maximized window, as in GTK and Qt.
		m := Margin
		if w.maximized() {
			m = 0
		}
		w.main.margin = m
		w.main.w, w.main.h = w.w+2*m, w.h+2*m
		gx, gy = m, m
	case "subtitle":
		w.main.h = max(w.h-Title, 1)
		gy = -Title
		w.title.w, w.title.h = w.w, Title
		p.draw(w.title)
		p.send(w.title.id, 6, nil)
	}
	p.send(w.xdg, 3, nil, i32(gx), i32(gy), i32(w.w), i32(w.h))
	p.draw(&w.main)
	p.send(w.main.id, 6, nil)
	p.emit(map[string]any{"ev": "commit", "win": w.name, "w": w.w, "h": w.h})
}

// --- windows ---

func (w *window) maximized() bool { return slices.Contains(w.states, "maximized") }

func (p *probe) open(w *window) {
	w.main.id, w.main.mark = p.id(), 231
	p.send(p.compositor, 0, nil, u32(w.main.id))
	if w.kind == "subtitle" {
		w.title = &surface{id: p.id(), mark: 199}
		p.send(p.compositor, 0, nil, u32(w.title.id))
		w.sub = p.id()
		p.send(p.subcomp, 1, nil, u32(w.sub), u32(w.title.id), u32(w.main.id))
		p.send(w.sub, 1, nil, i32(0), i32(-Title))
	}
	w.xdg = p.id()
	p.send(p.wm, 2, nil, u32(w.xdg), u32(w.main.id))
	w.top = p.id()
	p.send(w.xdg, 1, nil, u32(w.top))
	p.send(w.top, 2, nil, wstr("wlprobe "+w.name))
	p.send(w.top, 3, nil, wstr(p.appID))
	if w.parent != nil {
		p.send(w.top, 1, nil, u32(w.parent.top))
	}
	if w.minW > 0 {
		p.send(w.top, 8, nil, i32(w.minW), i32(w.minH))
	}
	if w.maxW > 0 {
		p.send(w.top, 7, nil, i32(w.maxW), i32(w.maxH))
	}
	if w.kind != "plain" && p.dm != 0 {
		w.deco = p.id()
		p.send(p.dm, 1, nil, u32(w.deco), u32(w.top))
		mode := uint32(1)
		if w.kind == "server" {
			mode = 2
		}
		p.send(w.deco, 1, nil, u32(mode))
	}
	p.send(w.main.id, 6, nil)
	p.wins[w.name] = w
}

func (p *probe) close(w *window) {
	w.closed = true
	if w.deco != 0 {
		p.send(w.deco, 0, nil)
	}
	p.send(w.top, 0, nil)
	p.send(w.xdg, 0, nil)
	if w.title != nil {
		p.send(w.sub, 0, nil)
		p.send(w.title.id, 0, nil)
	}
	p.send(w.main.id, 0, nil)
	delete(p.wins, w.name)
	p.emit(map[string]any{"ev": "closed", "win": w.name})
	if w.name == "main" {
		os.Exit(0)
	}
}

var stateNames = map[uint32]string{1: "maximized", 2: "fullscreen", 3: "resizing", 4: "activated",
	5: "tiled_left", 6: "tiled_right", 7: "tiled_top", 8: "tiled_bottom", 9: "suspended"}
var capNames = map[uint32]string{1: "window_menu", 2: "maximize", 3: "fullscreen", 4: "minimize"}

func names(b []byte, m map[uint32]string) []string {
	out := []string{}
	n := int(at(b, 0)) / 4
	for i := range n {
		out = append(out, m[at(b, 1+i)])
	}
	return out
}

// fit is the size the client takes when asked for w by h.
func (w *window) fit(cw, ch int) (int, int) {
	if w.stubborn || cw <= 0 || ch <= 0 {
		return w.w, w.h
	}
	clamp := func(v, lo, hi int) int {
		if hi > 0 {
			v = min(v, hi)
		}
		return max(v, lo, 1)
	}
	if w.incW > 1 {
		cw -= cw % w.incW
	}
	if w.incH > 1 {
		ch -= ch % w.incH
	}
	return clamp(cw, w.minW, w.maxW), clamp(ch, w.minH, w.maxH)
}

func (p *probe) event(obj uint32, op uint16, b []byte) {
	switch obj {
	case 1:
		if op == 0 {
			fatal(fmt.Errorf("protocol error: object %d code %d: %s", at(b, 0), at(b, 1), strings.TrimRight(string(b[12:]), "\x00")))
		}
		return
	case p.wm:
		p.send(p.wm, 3, nil, b)
		return
	case p.ptr:
		p.pointer(op, b)
		return
	}
	for _, w := range p.wins {
		switch {
		case obj == w.top && op == 0:
			w.nextW, w.nextH = int(int32(at(b, 0))), int(int32(at(b, 1)))
			was := w.maximized()
			w.states = names(b[8:], stateNames)
			w.redraw = w.redraw || w.maximized() != was
			p.emit(map[string]any{"ev": "configure", "win": w.name, "w": w.nextW, "h": w.nextH, "states": w.states})
		case obj == w.top && op == 1:
			p.close(w)
			return
		case obj == w.top && op == 2:
			p.emit(map[string]any{"ev": "bounds", "win": w.name, "w": int(int32(at(b, 0))), "h": int(int32(at(b, 1)))})
		case obj == w.top && op == 3:
			p.emit(map[string]any{"ev": "capabilities", "win": w.name, "caps": names(b, capNames)})
		case w.deco != 0 && obj == w.deco:
			p.emit(map[string]any{"ev": "decoration", "win": w.name, "mode": map[uint32]string{1: "client", 2: "server"}[at(b, 0)]})
		case obj == w.xdg && op == 0:
			p.send(w.xdg, 4, nil, b)
			nw, nh := w.fit(w.nextW, w.nextH)
			if !w.configured || w.redraw || nw != w.w || nh != w.h {
				w.configured, w.redraw, w.w, w.h = true, false, nw, nh
				p.commit(w)
			} else {
				p.send(w.main.id, 6, nil)
			}
		}
	}
}

func (p *probe) pointer(op uint16, b []byte) {
	where := func(id uint32) string {
		for _, w := range p.wins {
			if id == w.main.id {
				return w.name + "/main"
			}
			if w.title != nil && id == w.title.id {
				return w.name + "/title"
			}
		}
		return ""
	}
	motion := func(x, y []byte) {
		p.emit(map[string]any{"ev": "motion", "on": p.focus, "x": fixed(x), "y": fixed(y)})
	}
	switch op {
	case 0:
		p.focus = where(at(b, 1))
		motion(b[8:], b[12:])
	case 1:
		p.emit(map[string]any{"ev": "leave", "on": p.focus})
		p.focus = ""
	case 2:
		motion(b[4:], b[8:])
	case 3:
		if at(b, 3) == 1 {
			p.serial = at(b, 0)
		}
		p.emit(map[string]any{"ev": "button", "on": p.focus, "button": at(b, 2), "pressed": at(b, 3) == 1})
	}
}

func (p *probe) command(line string) error {
	f := strings.Fields(line)
	if len(f) < 2 {
		return errors.New("WINDOW COMMAND [ARGS]")
	}
	w := p.wins[f[0]]
	if w == nil {
		return fmt.Errorf("no window %s", f[0])
	}
	var n []int
	for _, a := range f[2:] {
		if v, err := strconv.Atoi(a); err == nil {
			n = append(n, v)
		}
	}
	need := func(k int) error {
		if len(n) < k {
			return fmt.Errorf("%s needs %d numbers", f[1], k)
		}
		return nil
	}
	switch f[1] {
	case "maximize":
		p.send(w.top, 9, nil)
	case "unmaximize":
		p.send(w.top, 10, nil)
	case "fullscreen":
		p.send(w.top, 11, nil, u32(0))
	case "unfullscreen":
		p.send(w.top, 12, nil)
	case "minimize":
		p.send(w.top, 13, nil)
	case "menu":
		if err := need(2); err != nil {
			return err
		}
		p.send(w.top, 4, nil, u32(p.seat), u32(p.serial), i32(n[0]), i32(n[1]))
	case "move":
		p.send(w.top, 5, nil, u32(p.seat), u32(p.serial))
	case "resize":
		if err := need(1); err != nil {
			return err
		}
		p.send(w.top, 6, nil, u32(p.seat), u32(p.serial), i32(n[0]))
	case "size":
		if err := need(2); err != nil {
			return err
		}
		w.w, w.h = n[0], n[1]
		p.commit(w)
	case "min", "max":
		if err := need(2); err != nil {
			return err
		}
		if f[1] == "min" {
			w.minW, w.minH = n[0], n[1]
			p.send(w.top, 8, nil, i32(n[0]), i32(n[1]))
		} else {
			w.maxW, w.maxH = n[0], n[1]
			p.send(w.top, 7, nil, i32(n[0]), i32(n[1]))
		}
		p.send(w.main.id, 6, nil)
	case "dialog":
		if len(f) < 5 || len(n) < 2 {
			return errors.New("dialog NAME W H [KIND]")
		}
		kind := w.kind
		if len(f) > 5 {
			kind = f[5]
		}
		p.open(&window{name: f[2], kind: kind, w: n[0], h: n[1], parent: w})
	case "close":
		p.close(w)
	default:
		return fmt.Errorf("unknown command %s", f[1])
	}
	return nil
}

func main() {
	var w window
	var appID string
	flag.StringVar(&w.kind, "kind", "server", "server, client, subtitle or plain")
	flag.StringVar(&appID, "app-id", "wlprobe", "xdg_toplevel app_id")
	flag.IntVar(&w.w, "w", 700, "window geometry width")
	flag.IntVar(&w.h, "h", 500, "window geometry height")
	flag.IntVar(&w.incW, "inc-w", 1, "width increment (terminals)")
	flag.IntVar(&w.incH, "inc-h", 1, "height increment")
	flag.IntVar(&w.maxW, "max-w", 0, "maximum width")
	flag.IntVar(&w.maxH, "max-h", 0, "maximum height")
	flag.IntVar(&w.minW, "min-w", 0, "minimum width")
	flag.IntVar(&w.minH, "min-h", 0, "minimum height")
	flag.BoolVar(&w.stubborn, "stubborn", false, "keep the size whatever the compositor asks")
	flag.Parse()
	w.name = "main"
	c, err := connect()
	if err != nil {
		fatal(err)
	}
	p := &probe{conn: c, next: 2, rd: bufio.NewReader(c), globals: map[string]global{}, wins: map[string]*window{},
		out: json.NewEncoder(os.Stdout), start: time.Now(), appID: appID}
	p.reg = p.id()
	p.send(1, 1, nil, u32(p.reg))
	cb := p.id()
	p.send(1, 0, nil, u32(cb))
	for done := false; !done; {
		obj, op, b, err := p.read()
		if err != nil {
			fatal(err)
		}
		switch {
		case obj == p.reg && op == 0:
			n := int(at(b, 1))
			pad := (n + 3) / 4
			iface := string(b[8 : 8+n-1])
			p.globals[iface] = global{at(b, 0), at(b, 2+pad)}
		case obj == cb:
			done = true
		}
	}
	p.compositor = p.bind("wl_compositor", 4)
	p.subcomp = p.bind("wl_subcompositor", 1)
	p.shm = p.bind("wl_shm", 1)
	p.seat = p.bind("wl_seat", 5)
	p.wm = p.bind("xdg_wm_base", 6)
	p.dm = p.bind("zxdg_decoration_manager_v1", 1)
	if p.compositor == 0 || p.subcomp == 0 || p.shm == 0 || p.seat == 0 || p.wm == 0 {
		fatal(errors.New("the compositor lacks a required global"))
	}
	p.ptr = p.id()
	p.send(p.seat, 0, nil, u32(p.ptr))
	p.mu.Lock()
	p.open(&w)
	p.mu.Unlock()
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			p.mu.Lock()
			err := p.command(sc.Text())
			p.mu.Unlock()
			m := map[string]any{"ev": "command", "line": sc.Text()}
			if err != nil {
				m["error"] = err.Error()
			}
			p.emit(m)
		}
	}()
	for {
		obj, op, b, err := p.read()
		if err != nil {
			fatal(err)
		}
		p.mu.Lock()
		p.event(obj, op, b)
		p.mu.Unlock()
	}
}
