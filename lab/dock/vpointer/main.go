// Command vpointer drags with a virtual pointer (the daemon's own
// internal/wlvirt client), for the dock's lab run: sway's seat cursor
// commands send no motion to a client while a button is held, so they
// cannot drag. Lab only; not installed.
//
//	vpointer W H X1 Y1 X2 Y2 [STEPS]
//
// W and H are the size of the layout (logical pixels); the pointer goes
// to X1,Y1, presses the left button, moves to X2,Y2 in STEPS steps
// (default 12) and releases it.
package main

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/basalt-os/basalt-shell/internal/wlvirt"
)

func main() {
	if len(os.Args) < 7 {
		fmt.Fprintln(os.Stderr, "usage: vpointer W H X1 Y1 X2 Y2 [STEPS]")
		os.Exit(2)
	}
	n := make([]int, 0, 7)
	for _, a := range os.Args[1:] {
		v, err := strconv.Atoi(a)
		if err != nil {
			fmt.Fprintln(os.Stderr, "vpointer:", err)
			os.Exit(2)
		}
		n = append(n, v)
	}
	w, h, x1, y1, x2, y2 := n[0], n[1], n[2], n[3], n[4], n[5]
	steps := 12
	if len(n) > 6 && n[6] > 0 {
		steps = n[6]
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
	pause := func() { time.Sleep(40 * time.Millisecond) }
	if err := d.MoveAbsolute(x1, y1, w, h); err != nil {
		fail(err)
	}
	time.Sleep(300 * time.Millisecond)
	if err := d.Button("left", true); err != nil {
		fail(err)
	}
	pause()
	for i := 1; i <= steps; i++ {
		x := x1 + (x2-x1)*i/steps
		y := y1 + (y2-y1)*i/steps
		if err := d.MoveAbsolute(x, y, w, h); err != nil {
			fail(err)
		}
		pause()
	}
	time.Sleep(200 * time.Millisecond)
	if err := d.Button("left", false); err != nil {
		fail(err)
	}
	time.Sleep(200 * time.Millisecond)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "vpointer:", err)
	os.Exit(1)
}
