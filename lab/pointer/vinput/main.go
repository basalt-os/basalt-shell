// Command vinput creates a virtual touchpad or a virtual mouse with the
// kernel's uinput, for the lab VM (root, /dev/uinput): libinput and the
// compositor see them as real devices, so Settings, Mouse and touchpad,
// the touchpad tile and the plug and unplug rules run against sway's own
// view. It holds the device until it is killed (SIGTERM removes it).
//
//	vinput touchpad      "Basalt Lab Touchpad", a clickpad with two fingers
//	vinput mouse         "Basalt Lab Mouse", relative motion and three buttons
package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"unsafe"
)

// uinput ioctls (linux/uinput.h).
const (
	uiDevCreate   = 0x5501
	uiDevDestroy  = 0x5502
	uiDevSetup    = 0x405c5503
	uiAbsSetup    = 0x401c5504
	uiSetEvBit    = 0x40045564
	uiSetKeyBit   = 0x40045565
	uiSetRelBit   = 0x40045566
	uiSetAbsBit   = 0x40045567
	uiSetPropBit  = 0x4004556e
	evKey, evRel  = 1, 2
	evAbs, evSyn  = 3, 0
	btnLeft       = 0x110
	btnRight      = 0x111
	btnMiddle     = 0x112
	btnToolFinger = 0x145
	btnTouch      = 0x14a
	btnToolDouble = 0x14d
	btnToolTriple = 0x14e
	absX, absY    = 0x00, 0x01
	absMTSlot     = 0x2f
	absMTX        = 0x35
	absMTY        = 0x36
	absMTTracking = 0x39
	relX, relY    = 0, 1
	relWheel      = 8
	propPointer   = 0
	propButtonpad = 2
	busUSB        = 3
	busI2C        = 0x18
)

func ioctl(fd uintptr, req, arg uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg); e != 0 {
		return e
	}
	return nil
}

func setup(fd uintptr, name string, bus, vendor, product uint16) error {
	// struct uinput_setup { struct input_id id; char name[80]; __u32 ff_effects_max; }
	b := make([]byte, 92)
	binary.LittleEndian.PutUint16(b[0:], bus)
	binary.LittleEndian.PutUint16(b[2:], vendor)
	binary.LittleEndian.PutUint16(b[4:], product)
	binary.LittleEndian.PutUint16(b[6:], 1)
	copy(b[8:88], name)
	return ioctl(fd, uiDevSetup, uintptr(unsafe.Pointer(&b[0])))
}

func abs(fd uintptr, code uint16, min, max, res int32) error {
	// struct uinput_abs_setup { __u16 code; struct input_absinfo { value, minimum, maximum, fuzz, flat, resolution } }
	b := make([]byte, 28)
	binary.LittleEndian.PutUint16(b[0:], code)
	binary.LittleEndian.PutUint32(b[8:], uint32(min))
	binary.LittleEndian.PutUint32(b[12:], uint32(max))
	binary.LittleEndian.PutUint32(b[24:], uint32(res))
	return ioctl(fd, uiAbsSetup, uintptr(unsafe.Pointer(&b[0])))
}

func run(kind string) error {
	f, err := os.OpenFile("/dev/uinput", os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	fd := f.Fd()
	must := func(req, v uintptr) {
		if err == nil {
			err = ioctl(fd, req, v)
		}
	}
	must(uiSetEvBit, evSyn)
	must(uiSetEvBit, evKey)
	switch kind {
	case "touchpad":
		must(uiSetEvBit, evAbs)
		for _, k := range []uintptr{btnLeft, btnToolFinger, btnTouch, btnToolDouble, btnToolTriple} {
			must(uiSetKeyBit, k)
		}
		for _, a := range []uintptr{absX, absY, absMTSlot, absMTX, absMTY, absMTTracking} {
			must(uiSetAbsBit, a)
		}
		must(uiSetPropBit, propPointer)
		must(uiSetPropBit, propButtonpad)
		if err == nil {
			err = setup(fd, "Basalt Lab Touchpad", busI2C, 0x0b5a, 0x0001)
		}
		// A 100 by 60 mm pad at 30 units per mm.
		for _, a := range []struct {
			code uint16
			max  int32
		}{{absX, 3000}, {absY, 1800}, {absMTX, 3000}, {absMTY, 1800}} {
			if err == nil {
				err = abs(fd, a.code, 0, a.max, 30)
			}
		}
		if err == nil {
			err = abs(fd, absMTSlot, 0, 4, 0)
		}
		if err == nil {
			err = abs(fd, absMTTracking, 0, 65535, 0)
		}
	case "mouse":
		must(uiSetEvBit, evRel)
		for _, k := range []uintptr{btnLeft, btnRight, btnMiddle} {
			must(uiSetKeyBit, k)
		}
		for _, r := range []uintptr{relX, relY, relWheel} {
			must(uiSetRelBit, r)
		}
		if err == nil {
			err = setup(fd, "Basalt Lab Mouse", busUSB, 0x0b5a, 0x0002)
		}
	default:
		return fmt.Errorf("vinput: touchpad or mouse, not %q", kind)
	}
	if err != nil {
		return err
	}
	if err := ioctl(fd, uiDevCreate, 0); err != nil {
		return err
	}
	fmt.Println("vinput:", kind, "created")
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	<-sig
	return ioctl(fd, uiDevDestroy, 0)
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: vinput touchpad|mouse")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
