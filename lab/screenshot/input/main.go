// Command input drives a virtual pointer and keyboard for the lab
// (lab/screenshot): a person's drags, clicks and keys, through the
// compositor. Positions are layout coordinates; the layout's size comes
// from the arguments. The keyboard has a standard keymap (pc+us, evdev
// key codes), so a compositor that reads key codes with its own keymap
// (niri nested in another compositor) sees the right keys, which wtype's
// generated keymap does not give it. Commands, one per line on stdin:
//
//	move X Y            put the pointer there
//	down | up           press or release the left button
//	drag X0 Y0 X1 Y1    press at X0,Y0, move to X1,Y1 in 12 steps, release
//	click X Y           move, press, release
//	key COMBO           press and release keys: shift+print, alt+print, space
//	keydown KEY         press a key and keep it down (ctrl, shift: a drag
//	                    with a modifier held)
//	keyup KEY           release it
//	sleep MS
//
// Usage: input LAYOUT_WIDTH LAYOUT_HEIGHT < commands
package main

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/basalt-os/basalt-shell/internal/wlvirt"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: input LAYOUT_WIDTH LAYOUT_HEIGHT < commands")
	}
	w, _ := strconv.Atoi(os.Args[1])
	h, _ := strconv.Atoi(os.Args[2])
	sock, err := wlvirt.Socket()
	if err != nil {
		log.Fatal(err)
	}
	d, err := wlvirt.Open(sock)
	if err != nil {
		log.Fatal(err)
	}
	defer d.Close()
	// Let the compositor take the new keyboard's keymap and give the
	// focused window its keyboard before the first key.
	time.Sleep(400 * time.Millisecond)
	pause := func() { time.Sleep(25 * time.Millisecond) }
	move := func(x, y int) {
		if err := d.MoveAbsolute(x, y, w, h); err != nil {
			log.Fatal(err)
		}
		pause()
	}
	button := func(down bool) {
		if err := d.Button("left", down); err != nil {
			log.Fatal(err)
		}
		pause()
	}
	// The modifiers held down by keydown, for the compositor's state.
	var held uint32
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 0 {
			continue
		}
		n := make([]int, len(f)-1)
		for i, s := range f[1:] {
			n[i], _ = strconv.Atoi(s)
		}
		switch {
		case f[0] == "move" && len(n) == 2:
			move(n[0], n[1])
		case f[0] == "down":
			button(true)
		case f[0] == "up":
			button(false)
		case f[0] == "click" && len(n) == 2:
			move(n[0], n[1])
			button(true)
			button(false)
		case f[0] == "drag" && len(n) == 4:
			move(n[0], n[1])
			button(true)
			for i := 1; i <= 12; i++ {
				move(n[0]+(n[2]-n[0])*i/12, n[1]+(n[3]-n[1])*i/12)
			}
			button(false)
		case f[0] == "key" && len(f) == 2:
			var codes []uint32
			for _, k := range strings.Split(strings.ToLower(f[1]), "+") {
				c, ok := keyCodes[k]
				if !ok {
					log.Fatalf("unknown key %q", k)
				}
				codes = append(codes, c)
			}
			// Modifier keys down first, with the modifier state the
			// compositor matches bindings against, then the key.
			var mods uint32
			for _, c := range codes {
				if err := d.Key(c, true); err != nil {
					log.Fatal(err)
				}
				if m := modMasks[c]; m != 0 {
					mods |= m
					if err := d.Modifiers(mods, 0, 0, 0); err != nil {
						log.Fatal(err)
					}
				}
				pause()
			}
			for i := len(codes) - 1; i >= 0; i-- {
				if err := d.Key(codes[i], false); err != nil {
					log.Fatal(err)
				}
				if m := modMasks[codes[i]]; m != 0 {
					mods &^= m
					if err := d.Modifiers(mods, 0, 0, 0); err != nil {
						log.Fatal(err)
					}
				}
				pause()
			}
		case (f[0] == "keydown" || f[0] == "keyup") && len(f) == 2:
			c, ok := keyCodes[strings.ToLower(f[1])]
			if !ok {
				log.Fatalf("unknown key %q", f[1])
			}
			down := f[0] == "keydown"
			if err := d.Key(c, down); err != nil {
				log.Fatal(err)
			}
			if m := modMasks[c]; m != 0 {
				if down {
					held |= m
				} else {
					held &^= m
				}
				if err := d.Modifiers(held, 0, 0, 0); err != nil {
					log.Fatal(err)
				}
			}
			pause()
		case f[0] == "sleep" && len(n) == 1:
			time.Sleep(time.Duration(n[0]) * time.Millisecond)
		default:
			log.Fatalf("unknown command %q", sc.Text())
		}
	}
	// Let the compositor read everything before the connection closes.
	time.Sleep(100 * time.Millisecond)
	fmt.Fprintln(os.Stderr, "input: done")
}

// modMasks are the modifier masks of the modifier keys.
var modMasks = map[uint32]uint32{29: wlvirt.ModCtrl, 42: wlvirt.ModShift, 56: wlvirt.ModAlt, 125: wlvirt.ModSuper}

// keyCodes are the evdev codes of the keys the lab presses.
var keyCodes = map[string]uint32{
	"esc": 1, "escape": 1, "return": 28, "enter": 28, "space": 57, "tab": 15,
	"ctrl": 29, "shift": 42, "alt": 56, "super": 125, "print": 99,
	"a": 30, "b": 48, "n": 49, "s": 31, "t": 20, "x": 45, "f1": 59,
	// The keypad's 7 (KP_Home with Num Lock off) and the 1 above the
	// letters: the window grid's and the dock's keys.
	"kp_home": 71, "1": 2,
}
