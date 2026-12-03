// Command vkeys presses keys with a virtual keyboard (the daemon's own
// internal/wlvirt client, an evdev keymap), for the window grid's lab
// run: real keypad key codes, so Num Lock changes what they mean (KP_7
// or KP_Home) and locks its modifier as a keyboard's would. wtype cannot
// do that: it gives every key a keymap of its own. Lab only; not
// installed.
//
// wlroots does not derive a virtual keyboard's modifiers from its keys,
// so vkeys sends them as a keyboard's XKB state would be: Super, Ctrl,
// Alt and Shift while held, Mod2 locked after Num Lock is pressed (and
// unlocked by the next press).
//
//	vkeys STEP...
//
// A STEP is a key code (pressed and released), +CODE (pressed), -CODE
// (released) or sNNN (wait NNN ms). Codes are evdev ones: 125 left Super,
// 29 left Ctrl, 69 Num Lock, 71 72 73 / 75 76 77 / 79 80 81 the keypad's
// digits 7 8 9 / 4 5 6 / 1 2 3, 82 keypad 0, 96 keypad Enter, 78 keypad
// plus, 74 keypad minus, 1 Escape, 28 Return.
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/basalt-os/basalt-shell/internal/wlvirt"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: vkeys STEP... (CODE, +CODE, -CODE, sMS)")
		os.Exit(2)
	}
	sock, err := wlvirt.Socket()
	if err != nil {
		fail(err)
	}
	d, err := wlvirt.Open(sock)
	if err != nil {
		fail(err)
	}
	defer d.Close()
	// The compositor takes the new keyboard first.
	time.Sleep(150 * time.Millisecond)
	pause := func() { time.Sleep(60 * time.Millisecond) }
	// XKB modifier masks of the evdev keymap.
	mods := map[uint32]uint32{125: 0x40, 126: 0x40, 29: 0x4, 97: 0x4, 56: 0x8, 100: 0x8, 42: 0x1, 54: 0x1}
	var depressed, locked uint32
	key := func(code uint32, down bool) {
		if err := d.Key(code, down); err != nil {
			fail(err)
		}
		changed := false
		if m, ok := mods[code]; ok {
			if down {
				depressed |= m
			} else {
				depressed &^= m
			}
			changed = true
		}
		if code == 69 && down {
			locked ^= 0x10 // Num Lock: Mod2
			changed = true
		}
		if changed {
			if err := d.Modifiers(depressed, 0, locked, 0); err != nil {
				fail(err)
			}
		}
	}
	for _, a := range os.Args[1:] {
		switch {
		case strings.HasPrefix(a, "s"):
			ms, err := strconv.Atoi(a[1:])
			if err != nil {
				fail(err)
			}
			time.Sleep(time.Duration(ms) * time.Millisecond)
			continue
		case strings.HasPrefix(a, "L"):
			// LNN: set the locked modifiers to the mask NN (debugging).
			m, err := strconv.ParseUint(a[1:], 0, 32)
			if err != nil {
				fail(err)
			}
			locked = uint32(m)
			if err := d.Modifiers(depressed, 0, locked, 0); err != nil {
				fail(err)
			}
		case strings.HasPrefix(a, "+"), strings.HasPrefix(a, "-"):
			code, err := strconv.Atoi(a[1:])
			if err != nil {
				fail(err)
			}
			key(uint32(code), a[0] == '+')
		default:
			code, err := strconv.Atoi(a)
			if err != nil {
				fail(err)
			}
			key(uint32(code), true)
			pause()
			key(uint32(code), false)
		}
		pause()
	}
	time.Sleep(150 * time.Millisecond)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "vkeys:", err)
	os.Exit(1)
}
