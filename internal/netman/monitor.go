package netman

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/dbus"
)

// Monitor keeps NetworkManager's state current: it reads it at start, on
// every signal NetworkManager sends (debounced), and remembers why the
// last activation of each connection failed.
type Monitor struct {
	// OnChange is called with each new state (from the monitor's
	// goroutine).
	OnChange func(State)
	// OnBus is called with each new system bus connection (the secret
	// agent registers on it).
	OnBus func(ctx context.Context, bus *dbus.Conn)

	mu       sync.Mutex
	bus      *dbus.Conn
	state    State
	failures map[string]string          // connection UUID -> why its last activation failed
	pathUUID map[dbus.ObjectPath]string // active connection path -> UUID
	devUUID  map[dbus.ObjectPath]string // device path -> UUID of its active connection
	kick     chan struct{}
}

// NewMonitor returns a monitor; Run starts it.
func NewMonitor() *Monitor {
	return &Monitor{failures: map[string]string{}, pathUUID: map[dbus.ObjectPath]string{}, devUUID: map[dbus.ObjectPath]string{}, kick: make(chan struct{}, 1)}
}

// Bus is the system bus connection (nil while there is none).
func (m *Monitor) Bus() *dbus.Conn {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bus
}

// State is the last state read, with the failures.
func (m *Monitor) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.withFailures(m.state)
}

func (m *Monitor) withFailures(s State) State {
	out := s
	out.Conns = append([]Conn(nil), s.Conns...)
	out.VPN = append([]Conn(nil), s.VPN...)
	for i := range out.Conns {
		if out.Conns[i].State == "off" {
			out.Conns[i].Error = m.failures[out.Conns[i].UUID]
		}
	}
	for i := range out.VPN {
		if out.VPN[i].State == "off" {
			out.VPN[i].Error = m.failures[out.VPN[i].UUID]
		}
	}
	return out
}

// Refresh asks for a new read soon.
func (m *Monitor) Refresh() {
	select {
	case m.kick <- struct{}{}:
	default:
	}
}

// Started records an activation the person started (its active path), and
// clears the connection's last failure.
func (m *Monitor) Started(uuid string, active dbus.ObjectPath) {
	m.mu.Lock()
	delete(m.failures, uuid)
	if active != "" {
		m.pathUUID[active] = uuid
	}
	m.mu.Unlock()
	m.Refresh()
}

// Clear forgets a connection's last failure (turned off by the person).
func (m *Monitor) Clear(uuid string) {
	m.mu.Lock()
	delete(m.failures, uuid)
	m.mu.Unlock()
}

// Fail records a failure for a connection (from the agent: the person
// cancelled the password).
func (m *Monitor) Fail(uuid, why string) {
	if why == "" {
		return
	}
	m.mu.Lock()
	m.failures[uuid] = why
	m.mu.Unlock()
	m.Refresh()
}

// Run connects to the system bus and follows NetworkManager until ctx
// ends; it reconnects when the bus connection is lost.
func (m *Monitor) Run(ctx context.Context) {
	delay := time.Second
	for ctx.Err() == nil {
		bus, err := dbus.SystemBus(ctx)
		if err != nil {
			log.Printf("network: system bus: %v", err)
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
	sigs, cancel, err := bus.Subscribe(ctx, dbus.Match{Sender: NMDest})
	if err != nil {
		log.Printf("network: signals: %v", err)
		return
	}
	defer cancel()
	owners, cancelOwners, err := bus.Subscribe(ctx, dbus.Match{Sender: dbus.BusName, Interface: dbus.BusName, Member: "NameOwnerChanged"})
	if err != nil {
		log.Printf("network: name owner signals: %v", err)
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
	if m.OnBus != nil {
		m.OnBus(ctx, bus)
	}
	m.read(ctx, bus)
	var timer *time.Timer
	var fire <-chan time.Time
	schedule := func() {
		if timer == nil {
			timer = time.NewTimer(150 * time.Millisecond)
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
			m.signal(s)
			schedule()
		case o, ok := <-owners:
			if !ok {
				return
			}
			if len(o.Body) == 3 && o.Body[0] == NMDest {
				newOwner, _ := o.Body[2].(string)
				bus.SetOwner(NMDest, newOwner)
				if newOwner != "" && m.OnBus != nil {
					// NetworkManager restarted: register the agent again.
					m.OnBus(ctx, bus)
				}
				schedule()
			}
		case <-m.kick:
			schedule()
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
	if err != nil && !st.Available {
		log.Printf("network: NetworkManager: %v", err)
	}
	m.mu.Lock()
	m.state = st
	for uuid, a := range st.actives {
		m.pathUUID[a.path] = uuid
	}
	for _, d := range st.devices {
		if uuid, ok := m.pathUUID[d.active]; ok {
			m.devUUID[d.path] = uuid
		}
	}
	// Keep the maps from growing without end.
	if len(m.pathUUID) > 512 {
		m.pathUUID = map[dbus.ObjectPath]string{}
	}
	out := m.withFailures(st)
	m.mu.Unlock()
	if m.OnChange != nil {
		m.OnChange(out)
	}
}

// signal notes the failures that NetworkManager's signals tell.
func (m *Monitor) signal(s *dbus.Message) {
	u := func(i int) uint32 {
		if i < len(s.Body) {
			v, _ := s.Body[i].(uint32)
			return v
		}
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case s.Interface == ActiveIf && s.Member == "StateChanged":
		uuid := m.pathUUID[s.Path]
		if uuid == "" {
			return
		}
		switch u(0) {
		case acActivated:
			delete(m.failures, uuid)
		case acDeactivated:
			if why := activeReason(u(1)); why != "" {
				m.failures[uuid] = why
			}
		}
	case s.Interface == VPNConnIf && s.Member == "VpnStateChanged":
		uuid := m.pathUUID[s.Path]
		if uuid == "" {
			return
		}
		if u(0) == vpnFailed || u(0) == vpnStopped {
			if why := activeReason(u(1)); why != "" {
				m.failures[uuid] = why
			}
		}
	case s.Interface == DeviceIf && s.Member == "StateChanged":
		uuid := m.devUUID[s.Path]
		if uuid == "" {
			return
		}
		if u(0) == devStateFailed {
			if why := deviceReason(u(2)); why != "" {
				m.failures[uuid] = why
			}
		}
	}
}
