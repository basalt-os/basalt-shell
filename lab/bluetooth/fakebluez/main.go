// Command fakebluez runs the shell's fake BlueZ (internal/bluez/fakebluez)
// on a private bus for the lab: an adapter, paired headphones (battery),
// a paired mouse that is out of range, and nearby devices for each
// pairing method. Commands on standard input (one per line) play what a
// device does by itself:
//
//	incoming ADDRESS          the device asks to pair (RequestAuthorization)
//	service ADDRESS UUID      the device asks for a service (AuthorizeService)
//	battery ADDRESS PERCENT   its battery changes
//
//	fakebluez -bus unix:path=/tmp/btbus/bus < /tmp/btbus/cmd
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/basalt-os/basalt-shell/internal/bluez/fakebluez"
	"github.com/basalt-os/basalt-shell/internal/dbus"
)

func main() {
	addr := flag.String("bus", os.Getenv("DBUS_SYSTEM_BUS_ADDRESS"), "bus address")
	off := flag.Bool("off", false, "start with the adapter off")
	flag.Parse()
	ctx := context.Background()
	bus, err := dbus.Dial(ctx, *addr)
	if err != nil {
		log.Fatal(err)
	}
	f, err := fakebluez.New(ctx, bus, !*off, []*fakebluez.Device{
		{Address: "AA:BB:CC:00:00:01", Name: "Studio Headphones", Icon: "audio-headphones", Paired: true, Trusted: true, Connected: true, Battery: 72},
		{Address: "AA:BB:CC:00:00:02", Name: "Travel Mouse", Icon: "input-mouse", Paired: true, Trusted: true, FailConnect: true, Battery: 15},
		{Address: "AA:BB:CC:00:00:03", Name: "Pixel Phone", Icon: "phone", Nearby: true, RSSI: -48, Method: fakebluez.PairConfirm, Code: 482193},
		{Address: "AA:BB:CC:00:00:04", Name: "Desk Keyboard", Icon: "input-keyboard", Nearby: true, RSSI: -66, Method: fakebluez.PairPasskey, Code: 271828},
		{Address: "AA:BB:CC:00:00:05", Name: "Car Kit", Icon: "audio-card", Nearby: true, RSSI: -84, Method: fakebluez.PairPin, Pin: "0000"},
		{Address: "AA:BB:CC:00:00:06", Name: "Fitness Band", Icon: "", Nearby: true, RSSI: -71, Method: fakebluez.PairDisplayPasskey, Code: 90210},
	})
	if err != nil {
		log.Fatal(err)
	}
	// Codes shown to the person stay up long enough to be seen.
	f.DisplayDelay = 3 * time.Second
	fmt.Println("fakebluez ready")
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		w := strings.Fields(sc.Text())
		if len(w) < 2 {
			continue
		}
		switch w[0] {
		case "incoming":
			go func(a string) {
				ok, err := f.IncomingPair(ctx, a)
				fmt.Printf("incoming %s allowed=%v err=%v\n", a, ok, err)
			}(w[1])
		case "service":
			if len(w) == 3 {
				go func(a, u string) {
					ok, err := f.IncomingService(ctx, a, u)
					fmt.Printf("service %s allowed=%v err=%v\n", a, ok, err)
				}(w[1], w[2])
			}
		case "battery":
			if len(w) == 3 {
				if n, err := strconv.Atoi(w[2]); err == nil {
					f.SetBattery(w[1], n)
				}
			}
		}
	}
	select {}
}
