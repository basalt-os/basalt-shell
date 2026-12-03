// Command vclick clicks with a virtual pointer (the daemon's own
// internal/wlvirt client), for lab/panel: a desktop session on sway's
// headless backend has no pointer device, so sway's seat cursor commands
// reach no client. Lab only; not installed.
//
//	vclick W H X Y [left|right|middle|scroll:N]
//
// W and H are the size of the layout (logical pixels); the pointer goes
// to X,Y and clicks the button (default left), or turns the wheel N
// steps (scroll:5 down, scroll:-5 up).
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
	if len(os.Args) < 5 {
		fmt.Fprintln(os.Stderr, "usage: vclick W H X Y [left|right|middle]")
		os.Exit(2)
	}
	n := make([]int, 4)
	for i, a := range os.Args[1:5] {
		v, err := strconv.Atoi(a)
		if err != nil {
			fail(err)
		}
		n[i] = v
	}
	button := "left"
	if len(os.Args) > 5 {
		button = os.Args[5]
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
	if err := d.MoveAbsolute(n[2], n[3], n[0], n[1]); err != nil {
		fail(err)
	}
	time.Sleep(300 * time.Millisecond)
	if n, ok := strings.CutPrefix(button, "scroll:"); ok {
		steps, err := strconv.Atoi(n)
		if err != nil {
			fail(err)
		}
		for i := 0; i < abs(steps); i++ {
			if err := d.Scroll(0, sign(steps)); err != nil {
				fail(err)
			}
			time.Sleep(60 * time.Millisecond)
		}
		time.Sleep(300 * time.Millisecond)
		return
	}
	if err := d.Button(button, true); err != nil {
		fail(err)
	}
	time.Sleep(60 * time.Millisecond)
	if err := d.Button(button, false); err != nil {
		fail(err)
	}
	time.Sleep(300 * time.Millisecond)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "vclick:", err)
	os.Exit(1)
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func sign(n int) int {
	if n < 0 {
		return -1
	}
	return 1
}
