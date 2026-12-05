package shell

import (
	"context"
	"log"
	"sync"
	"time"
)

// Bounds on what connections may hold in the daemon.
//
// Every connection that is not the shell UI's counts against the agents'
// pool: at most agentConnsPerIdent connections per agent identity
// (identity.go) and agentConns in all; at most agentInflightPerConn
// requests running at once per connection, agentInflightPerIdent per
// agent and agentInflight in all. Past a request bound the daemon stops
// reading that connection until one of its requests ends; past a
// connection bound the new connection is closed at once. A request line
// must arrive whole within lineTimeout of its first byte.
//
// Each held request line costs at most maxRequest (1 MiB), so all agents
// together hold at most agentConns lines being read plus agentInflight
// requests being served: about 96 MiB at the very worst, one agent about
// a third of that. The shell UI's connections (its SELinux domain) draw
// on a separate, reserved pool: no number of agent connections or
// requests keeps it from being served.
const (
	agentConns            = 32
	agentConnsPerIdent    = 8
	agentInflight         = 64
	agentInflightPerIdent = 16
	agentInflightPerConn  = 4

	uiConns           = 64
	uiInflightPerConn = 256
)

// lineTimeout is how long a request line may take from its first byte
// (Server.LineTimeout replaces it in tests).
const lineTimeout = 10 * time.Second

func (s *Server) lineTimeout() time.Duration {
	if s.LineTimeout > 0 {
		return s.LineTimeout
	}
	return lineTimeout
}

// pool is one set of bounds (the agents', or the shell UI's reserve).
type pool struct {
	maxConns, maxConnsPerIdent       int
	maxInflight, maxInflightPerIdent int
	perConnInflight                  int

	mu       sync.Mutex
	cond     *sync.Cond
	conns    int
	byIdent  map[string]int
	inflight int
	inIdent  map[string]int
}

func newPool(conns, connsPerIdent, inflight, inflightPerIdent, perConn int) *pool {
	p := &pool{maxConns: conns, maxConnsPerIdent: connsPerIdent, maxInflight: inflight,
		maxInflightPerIdent: inflightPerIdent, perConnInflight: perConn,
		byIdent: map[string]int{}, inIdent: map[string]int{}}
	p.cond = sync.NewCond(&p.mu)
	return p
}

// admit counts a new connection of ident, or refuses it.
func (p *pool) admit(ident string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conns >= p.maxConns || p.byIdent[ident] >= p.maxConnsPerIdent {
		return false
	}
	p.conns++
	p.byIdent[ident]++
	return true
}

func (p *pool) leave(ident string) {
	p.mu.Lock()
	p.conns--
	if p.byIdent[ident]--; p.byIdent[ident] <= 0 {
		delete(p.byIdent, ident)
	}
	p.mu.Unlock()
}

// enter waits for a request slot of ident (until ctx ends).
func (p *pool) enter(ctx context.Context, ident string) bool {
	stop := context.AfterFunc(ctx, func() {
		p.mu.Lock()
		p.cond.Broadcast()
		p.mu.Unlock()
	})
	defer stop()
	p.mu.Lock()
	defer p.mu.Unlock()
	for p.inflight >= p.maxInflight || p.inIdent[ident] >= p.maxInflightPerIdent {
		if ctx.Err() != nil {
			return false
		}
		p.cond.Wait()
	}
	p.inflight++
	p.inIdent[ident]++
	return true
}

func (p *pool) exit(ident string) {
	p.mu.Lock()
	p.inflight--
	if p.inIdent[ident]--; p.inIdent[ident] <= 0 {
		delete(p.inIdent, ident)
	}
	p.cond.Broadcast()
	p.mu.Unlock()
}

// limits holds the two pools of a server.
type limits struct {
	once        sync.Once
	agents, ui  *pool
	lastRefused time.Time
	refusedN    int
	mu          sync.Mutex
}

func (l *limits) init() {
	l.once.Do(func() {
		l.agents = newPool(agentConns, agentConnsPerIdent, agentInflight, agentInflightPerIdent, agentInflightPerConn)
		l.ui = newPool(uiConns, uiConns, uiConns*uiInflightPerConn, uiConns*uiInflightPerConn, uiInflightPerConn)
	})
}

func (l *limits) pool(reserved bool) *pool {
	l.init()
	if reserved {
		return l.ui
	}
	return l.agents
}

// refused logs refused connections, at most once a minute (an agent
// opening connections in a loop must not fill the journal).
func (l *limits) refused(p Peer, reserved bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refusedN++
	if time.Since(l.lastRefused) < time.Minute {
		return
	}
	who := "agent"
	if reserved {
		who = "shell UI"
	}
	log.Printf("connection refused: too many %s connections (pid %d, %s); %d refused since the last report", who, p.PID, p.Type, l.refusedN)
	l.lastRefused, l.refusedN = time.Now(), 0
}

// reservedPeer says whether a peer draws on the person's reserve: a peer
// the checks would let take the ui role (the shell UI) or the settings
// role (the Settings program). Without a real check (insecure mode:
// development and tests) every peer does.
func (s *Server) reservedPeer(p Peer) bool {
	if s.uiPeer != nil {
		return s.uiPeer(p)
	}
	if s.UI.Mode == UICheckInsecure {
		return true
	}
	return s.UI.Allows(p) == nil || s.settingsCheck().Allows(p) == nil
}

// acquire takes a request slot of this connection and of its pool; the
// returned function gives them back.
func (ss *session) acquire(ctx context.Context, p *pool) (func(), bool) {
	select {
	case ss.inflight <- struct{}{}:
	case <-ctx.Done():
		return nil, false
	}
	if !p.enter(ctx, ss.ident) {
		<-ss.inflight
		return nil, false
	}
	return func() {
		p.exit(ss.ident)
		<-ss.inflight
	}, true
}
