package bluez

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/dbus"
)

// Monitor keeps BlueZ's state current: read at start, again after its
// signals (InterfacesAdded, InterfacesRemoved, PropertiesChanged;
// debounced) and when bluetoothd starts or stops.
type Monitor struct {
	// OnChange is called with each new state (the monitor's goroutine).
	OnChange func(State)
	// OnBus is called with each new system bus connection and each time
	// bluetoothd (re)starts on it: the pairing agent registers then.
	OnBus func(ctx context.Context, bus *dbus.Conn)
	// Dial connects to the system bus (tests give a private bus).
	Dial func(ctx context.Context) (*dbus.Conn, error)

	mu    sync.Mutex
	bus   *dbus.Conn
	state State
	kick  chan struct{}
}

// NewMonitor returns a monitor; Run starts it.
func NewMonitor() *Monitor {
	return &Monitor{kick: make(chan struct{}, 1), state: State{Devices: []Device{}}, Dial: dbus.SystemBus}
}

// Bus is the system bus connection (nil while there is none).
func (m *Monitor) Bus() *dbus.Conn {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bus
}

// State is the last state read.
func (m *Monitor) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.state
	s.Devices = append([]Device{}, m.state.Devices...)
	if m.state.Adapter != nil {
		a := *m.state.Adapter
		s.Adapter = &a
	}
	return s
}

// Refresh asks for a new read soon.
func (m *Monitor) Refresh() {
	select {
	case m.kick <- struct{}{}:
	default:
	}
}

// Run connects to the system bus and follows BlueZ until ctx ends,
// reconnecting when the connection is lost.
func (m *Monitor) Run(ctx context.Context) {
	delay := time.Second
	for ctx.Err() == nil {
		bus, err := m.Dial(ctx)
		if err != nil {
			log.Printf("bluetooth: system bus: %v", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
			if delay < time.Minute {
				delay *= 2
			}
			continue
		}
		delay = time.Second
		m.follow(ctx, bus)
		bus.Close()
	}
}

func (m *Monitor) follow(ctx context.Context, bus *dbus.Conn) {
	// Signals from org.bluez only: the subscription keeps the unique name
	// of its owner, and signals from anyone else do not match.
	sigs, cancel, err := bus.Subscribe(ctx, dbus.Match{Sender: Dest})
	if err != nil {
		log.Printf("bluetooth: signals: %v", err)
		return
	}
	defer cancel()
	owners, cancelOwners, err := bus.Subscribe(ctx, dbus.Match{Sender: dbus.BusName, Interface: dbus.BusName, Member: "NameOwnerChanged"})
	if err != nil {
		log.Printf("bluetooth: name owner signals: %v", err)
		return
	}
	defer cancelOwners()
	m.mu.Lock()
	m.bus = bus
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.bus = nil
		m.mu.Unlock()
	}()
	if m.OnBus != nil && bus.Owner(Dest) != "" {
		m.OnBus(ctx, bus)
	}
	m.read(ctx, bus)
	var timer *time.Timer
	var fire <-chan time.Time
	schedule := func(d time.Duration) {
		if timer == nil {
			timer = time.NewTimer(d)
			fire = timer.C
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-bus.Done():
			return
		case s, ok := <-sigs:
			if !ok {
				return
			}
			// While scanning, every device's signal strength changes
			// often: wait a little longer then.
			d := 150 * time.Millisecond
			if s.Member == "PropertiesChanged" {
				d = 300 * time.Millisecond
			}
			schedule(d)
		case o, ok := <-owners:
			if !ok {
				return
			}
			if len(o.Body) == 3 && o.Body[0] == Dest {
				newOwner, _ := o.Body[2].(string)
				bus.SetOwner(Dest, newOwner)
				if newOwner != "" && m.OnBus != nil {
					// bluetoothd (re)started: register the agent again.
					m.OnBus(ctx, bus)
				}
				schedule(150 * time.Millisecond)
			}
		case <-m.kick:
			schedule(50 * time.Millisecond)
		case <-fire:
			timer, fire = nil, nil
			m.read(ctx, bus)
		}
	}
}

func (m *Monitor) read(ctx context.Context, bus *dbus.Conn) {
	rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	st, err := Snapshot(rctx, bus)
	if err != nil {
		log.Printf("bluetooth: BlueZ: %v", err)
	}
	m.mu.Lock()
	m.state = st
	m.mu.Unlock()
	if m.OnChange != nil {
		m.OnChange(m.State())
	}
}
