package shell

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/apps"
	"github.com/basalt-os/basalt-shell/internal/assistant"
	"github.com/basalt-os/basalt-shell/internal/audit"
	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/crashreport"
	"github.com/basalt-os/basalt-shell/internal/display"
	"github.com/basalt-os/basalt-shell/internal/i18n"
	"github.com/basalt-os/basalt-shell/internal/keyboard"
	"github.com/basalt-os/basalt-shell/internal/models"
	"github.com/basalt-os/basalt-shell/internal/voiceprefs"
)

// Request is one IPC message from a client (newline-delimited JSON).
type Request struct {
	ID   int64           `json:"id"`
	Op   string          `json:"op"`
	Args json.RawMessage `json:"args,omitempty"`
}

// Reply answers a request.
type Reply struct {
	ID     int64  `json:"id"`
	OK     bool   `json:"ok"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Roles.
const (
	RoleUI    = "ui"    // the shell's own UI (Quickshell): may confirm, may act directly
	RoleAgent = "agent" // anything else: MCP servers, scripts; writes become proposals
	// RoleSettings (settingsapp.go) is the Settings program: the person's
	// own settings changes, never a confirmation.
)

// Server serves the local IPC socket.
type Server struct {
	Core *Core
	Path string
	// UI decides which peers may take the ui role (the only role that
	// may confirm): their SELinux domain in the product (DetectUICheck).
	UI UICheck

	uiMu   sync.Mutex
	uiSess *session

	// Connection and request bounds for connections that are not the
	// shell UI's (limits.go).
	lim limits
	// uiPeer decides which peers draw on the shell UI's reserved
	// capacity instead of the agents' (nil: s.UI.Allows; tests replace it).
	uiPeer func(Peer) bool
	// LineTimeout bounds how long a request line of an agent may take
	// from its first byte (0: lineTimeout).
	LineTimeout time.Duration
	// Settings decides which peers may take the settings role (the
	// Settings program, basalt_settings_t); its zero value follows UI's
	// mode (settingsCheck).
	Settings     UICheck
	settingsSess *session
}

// settingsCheck is the check for the settings role: the same mode as the
// ui role's, with the Settings program's domain.
func (s *Server) settingsCheck() UICheck {
	if s.Settings.Mode != "" {
		return s.Settings
	}
	return UICheck{Mode: s.UI.Mode, Types: DefaultSettingsTypes, Executables: s.UI.Executables, Reason: s.UI.Reason}
}

// claimSettings makes ss the one Settings connection (one Settings
// program per session; the same process reconnecting replaces its old
// connection).
func (s *Server) claimSettings(ss *session) bool {
	s.uiMu.Lock()
	defer s.uiMu.Unlock()
	if s.settingsSess != nil && s.settingsSess != ss {
		if s.settingsSess.pid != ss.pid {
			return false
		}
		s.settingsSess.conn.Close()
	}
	s.settingsSess = ss
	return true
}

func (s *Server) releaseSettings(ss *session) bool {
	s.uiMu.Lock()
	defer s.uiMu.Unlock()
	if s.settingsSess == ss {
		s.settingsSess = nil
		return true
	}
	return false
}

// DefaultSocket is $XDG_RUNTIME_DIR/basalt-shell/shell.sock.
func DefaultSocket() string {
	if p := os.Getenv("BASALT_SHELL_SOCKET"); p != "" {
		return p
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = filepath.Join(os.TempDir(), fmt.Sprintf("basalt-shell-%d", os.Getuid()))
	}
	return filepath.Join(dir, "basalt-shell", "shell.sock")
}

// Listen serves until ctx ends.
func (s *Server) Listen(ctx context.Context) error {
	if c, err := net.Dial("unix", s.Path); err == nil {
		c.Close()
		return fmt.Errorf("another basalt-shell daemon is listening on %s", s.Path)
	}
	// Start from a fresh directory when it holds only a stale socket: the
	// daemon creating it gives it the SELinux type of the shell's runtime
	// files (the only socket agents may reach), whoever created it before.
	_ = os.Remove(s.Path)
	_ = os.Remove(filepath.Dir(s.Path)) // fails, harmlessly, when not empty
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return err
	}
	_ = os.Chmod(filepath.Dir(s.Path), 0o700)
	l, err := net.Listen("unix", s.Path)
	if err != nil {
		return err
	}
	_ = os.Chmod(s.Path, 0o600)
	go func() { <-ctx.Done(); l.Close() }()
	for {
		conn, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go s.serve(ctx, conn.(*net.UnixConn))
	}
}

// claimUI makes ss the one ui connection. A second process asking for
// the ui role while the shell UI is connected is refused (and audited):
// taking over needs the running UI gone first, which the person sees.
// The same process reconnecting replaces its old connection.
func (s *Server) claimUI(ss *session) bool {
	s.uiMu.Lock()
	defer s.uiMu.Unlock()
	if s.uiSess != nil && s.uiSess != ss {
		if s.uiSess.pid != ss.pid {
			return false
		}
		// The same UI process reconnecting: its old connection is dead or
		// about to be; the new one takes over.
		s.uiSess.conn.Close()
	}
	s.uiSess = ss
	return true
}

func (s *Server) releaseUI(ss *session) {
	s.uiMu.Lock()
	if s.uiSess == ss {
		s.uiSess = nil
	}
	s.uiMu.Unlock()
}

type session struct {
	s      *Server
	conn   *net.UnixConn
	wmu    sync.Mutex
	w      *bufio.Writer
	role   string
	client string
	pid    int
	peer   Peer
	// ident is the agent identity from the kernel (identity.go); helloed
	// says the client's label was set.
	ident   string
	helloed bool
	// inflight bounds this connection's requests running at once.
	inflight chan struct{}
	// ctx ends with the connection (requests that wait on the person for
	// this client alone use it).
	ctx context.Context
}

func (ss *session) send(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	ss.wmu.Lock()
	defer ss.wmu.Unlock()
	_ = ss.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	ss.w.Write(b)
	ss.w.WriteByte('\n')
	ss.w.Flush()
}

func (s *Server) serve(ctx context.Context, conn *net.UnixConn) {
	defer conn.Close()
	p, err := peerInfo(conn)
	if err != nil || p.UID != os.Getuid() {
		return
	}
	// The shell UI's capacity is reserved: connections from its domain
	// never count against the agents' bounds, so no number of agent
	// connections or requests can keep it from being served.
	reserved := s.reservedPeer(p)
	pool := s.lim.pool(reserved)
	if !pool.admit(p.Ident) {
		s.lim.refused(p, reserved)
		return
	}
	defer pool.leave(p.Ident)
	cctx, ccancel := context.WithCancel(ctx)
	defer ccancel()
	ss := &session{s: s, conn: conn, w: bufio.NewWriter(conn), role: RoleAgent, pid: p.PID, peer: p, ident: p.Ident,
		inflight: make(chan struct{}, pool.perConnInflight), ctx: cctx}
	// A small buffer: the line grows as it arrives (readRequest), so an
	// idle connection holds a few kilobytes, not the request bound.
	r := bufio.NewReaderSize(conn, 4<<10)
	var unsub func()
	defer func() {
		if unsub != nil {
			unsub()
		}
		s.releaseUI(ss)
		if s.releaseSettings(ss) {
			s.Core.setSettingsPID(0)
		}
	}()
	for {
		// Waiting for the next request costs nothing; once its first
		// byte arrives, the whole line must follow within lineTimeout
		// (not for the shell UI or Settings), so a peer cannot hold a half-sent
		// request open.
		_ = conn.SetReadDeadline(time.Time{})
		if _, err := r.Peek(1); err != nil {
			return
		}
		if !ss.person() {
			_ = conn.SetReadDeadline(time.Now().Add(s.lineTimeout()))
		}
		// A bound before the newline: the line is never held beyond it,
		// and the connection closes when it is passed.
		line, err := readRequest(r, ss.requestLimit())
		if err != nil {
			return
		}
		var req Request
		if err := json.Unmarshal(line, &req); err != nil {
			ss.send(Reply{OK: false, Error: "bad request: " + err.Error()})
			continue
		}
		if req.Op == "hello" {
			var a struct {
				Role    string `json:"role"`
				Client  string `json:"client"`
				Version string `json:"version"`
			}
			_ = json.Unmarshal(req.Args, &a)
			// The label is set once: the actor string (and what the agent
			// reads in full) does not change under a connection.
			if !ss.helloed {
				ss.client = sanitizeClient(a.Client)
				ss.helloed = true
			}
			if a.Role == RoleSettings {
				err := s.settingsCheck().Allows(p)
				if err == nil && ss.role != RoleAgent && ss.role != RoleSettings {
					err = errors.New("this connection already has a role")
				}
				if err == nil && ss.role != RoleSettings && !s.claimSettings(ss) {
					err = errors.New("Settings is already running")
				}
				if err != nil {
					_, _ = s.Core.Audit.Append(actSettingsRoleRefused, "refuse", ss.actor(), "settings role refused: "+err.Error(),
						map[string]any{"pid": p.PID, "exe": p.Exe, "context": p.Context, "ui_check": s.UI.Mode})
					ss.send(Reply{ID: req.ID, Error: "the settings role is reserved for the Settings program (" + err.Error() + ")"})
					continue
				}
				ss.role = RoleSettings
				if unsub == nil {
					ch, cancel := s.Core.subscribeSettings()
					unsub = cancel
					go func() {
						for ev := range ch {
							ss.send(ev)
						}
					}()
				}
				s.Core.setSettingsPID(p.PID)
			}
			if a.Role == RoleUI {
				err := s.UI.Allows(p)
				if err == nil && ss.role == RoleSettings {
					err = errors.New("this connection already has a role")
				}
				if err == nil && ss.role != RoleUI && !s.claimUI(ss) {
					err = errors.New("another shell UI is already connected")
				}
				if err != nil {
					_, _ = s.Core.Audit.Append(actUIRoleRefused, "refuse", ss.actor(), "ui role refused: "+err.Error(),
						map[string]any{"pid": p.PID, "exe": p.Exe, "context": p.Context, "ui_check": s.UI.Mode})
					ss.send(Reply{ID: req.ID, Error: "the ui role is reserved for the shell UI (" + err.Error() + ")"})
					continue
				}
				ss.role = RoleUI
				// The UI's version: a UI and a daemon of different
				// versions ask for a restart (update.go).
				s.Core.SetUIVersion(a.Version)
				if unsub == nil {
					ch, cancel := s.Core.Subscribe()
					unsub = cancel
					go func() {
						for ev := range ch {
							ss.send(ev)
						}
					}()
				}
			}
			ss.send(Reply{ID: req.ID, OK: true, Result: map[string]any{"role": ss.role, "version": Version, "domain": p.Type, "ui_check": s.UI.Mode}})
			continue
		}
		// Long operations (waiting for a confirmation, the assistant) run
		// concurrently so that the UI connection keeps flowing, up to a
		// bound per connection, per agent and for all agents: past it the
		// connection is not read until a request ends.
		release, ok := ss.acquire(ctx, pool)
		if !ok {
			return
		}
		go func(req Request) {
			defer release()
			res, err := ss.handle(ctx, req)
			if err != nil {
				ss.send(Reply{ID: req.ID, Error: err.Error()})
				return
			}
			ss.send(Reply{ID: req.ID, OK: true, Result: res})
		}(req)
	}
}

// Request size limits, the newline included: 1 MiB for anyone; the shell
// UI may send more (a screenshot's drawings layer, a PNG in base64).
const (
	maxRequest   = 1 << 20
	maxUIRequest = 48 << 20
)

func (ss *session) requestLimit() int {
	if ss.role == RoleUI {
		return maxUIRequest
	}
	return maxRequest
}

var errRequestTooLong = errors.New("request too long")

// readRequest reads one line of at most max bytes (the newline included).
// It reads in the reader's buffer-sized pieces, so a peer that sends more
// without a newline costs at most max bytes before it is cut off.
func readRequest(r *bufio.Reader, max int) ([]byte, error) {
	var line []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(line)+len(chunk) > max {
			return nil, errRequestTooLong
		}
		line = append(line, chunk...)
		switch err {
		case nil:
			return line, nil
		case bufio.ErrBufferFull:
			continue
		default:
			return nil, err
		}
	}
}

// Version of the daemon (set by main).
var Version = "dev"

// actor names this connection in records and proposals:
// "agent:LABEL#IDENT (DOMAIN)". IDENT (the process, identity.go) and
// DOMAIN come from the kernel and decide what the agent reads in full;
// LABEL is the client's own word for itself, for the person to read. A
// label holds no '#', ' ' or parentheses (sanitizeClient), so no label
// can make one actor string look like another's.
func (ss *session) actor() string {
	if ss.role == RoleUI {
		return "ui"
	}
	if ss.role == RoleSettings {
		return "settings"
	}
	c := ss.client
	if c == "" {
		c = "unnamed"
	}
	id := ss.ident
	if id == "" {
		// A session made without a socket (tests): its process id.
		id = "pid" + strconv.Itoa(ss.pid)
	}
	if ss.peer.Type != "" {
		return "agent:" + c + "#" + id + " (" + ss.peer.Type + ")"
	}
	return "agent:" + c + "#" + id
}

// meta describes this connection for proposals.
func (ss *session) meta(origin, request string) Meta {
	return Meta{Origin: origin, Actor: ss.actor(), Request: request, PID: ss.pid, Domain: ss.peer.Type, Client: ss.client}
}

// sanitizeClient keeps a client's self-chosen name short and printable.
func sanitizeClient(s string) string {
	var b strings.Builder
	for _, r := range s {
		if b.Len() >= 40 {
			break
		}
		if r == '-' || r == '_' || r == '.' || r == ':' || r == '/' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func decode(raw json.RawMessage, v any) error {
	if len(raw) == 0 {
		return nil
	}
	d := json.NewDecoder(strings.NewReader(string(raw)))
	return d.Decode(v)
}

// handleNetwork runs the person's network changes: the shell UI only,
// never right after agent input, each one audited (never a password).
func (ss *session) handleNetwork(ctx context.Context, req Request) (any, error) {
	c := ss.s.Core
	check := ss.requirePerson
	if strings.HasPrefix(req.Op, "network.secrets.") {
		// The answers to NetworkManager's secret requests come from the
		// shell UI's dialog only.
		check = ss.requireUI
	}
	if err := check(); err != nil {
		_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), "network change refused: not the shell UI", map[string]any{"pid": ss.pid, "op": req.Op})
		return nil, err
	}
	if req.Op == "network.secrets.cancel" {
		var a struct {
			ID string `json:"id"`
		}
		_ = decode(req.Args, &a)
		c.CancelSecrets(a.ID)
		return map[string]any{"cancelled": true}, nil
	}
	if req.Op != "network.wifi.scan" && req.Op != "network.settings" && c.recentInput() {
		return nil, errors.New("a change right after agent input is not accepted; choose again")
	}
	var a struct {
		UUID     string            `json:"uuid"`
		On       bool              `json:"on"`
		SSID     string            `json:"ssid"`
		Password string            `json:"password"`
		Path     string            `json:"path"`
		ID       string            `json:"id"`
		Values   map[string]string `json:"values"`
		Remember bool              `json:"remember"`
	}
	if err := decode(req.Args, &a); err != nil {
		return nil, err
	}
	switch req.Op {
	case "network.connect":
		return c.NetworkConnect(ctx, a.UUID)
	case "network.disconnect":
		return c.NetworkDisconnect(ctx, a.UUID)
	case "network.forget":
		return c.NetworkForget(ctx, a.UUID)
	case "network.autoconnect":
		return c.NetworkAutoconnect(ctx, a.UUID, a.On)
	case "network.wifi.connect":
		// The password goes to NetworkManager, never to the log.
		return c.WifiConnect(ctx, a.SSID, a.Password)
	case "network.wifi.radio":
		return c.WifiRadio(ctx, a.On)
	case "network.wifi.scan":
		if err := c.WifiScan(ctx); err != nil {
			return nil, err
		}
		return c.NetworkState(), nil
	case "network.airplane":
		return c.SetAirplane(ctx, a.On)
	case "network.import":
		// A file the person picked: in the portal's file chooser when no
		// path is given.
		p := a.Path
		if p == "" {
			var err error
			if p, err = c.PickVPNFile(ctx); err != nil {
				return nil, err
			}
			if p == "" {
				return map[string]any{"cancelled": true}, nil
			}
		}
		return c.ImportVPN(ctx, p)
	case "network.settings":
		// The network settings application (nm-connection-editor, on
		// one connection with uuid), or nmtui in a terminal.
		kind, err := c.OpenNetworkSettings(ctx, a.UUID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"opened": kind}, nil
	case "network.secrets.answer":
		// The person's password or code for NetworkManager: from the
		// shell UI's dialog, to the agent, nowhere else.
		if err := c.AnswerSecrets(a.ID, a.Values, a.Remember); err != nil {
			return nil, err
		}
		return map[string]any{"answered": true}, nil
	}
	return nil, errors.New("unknown network operation")
}

// handleBluetooth runs the person's Bluetooth: the shell UI and Settings
// read the full state and make the changes (not right after agent input,
// each one audited); only the shell UI sees and answers the pairing
// agent's questions.
func (ss *session) handleBluetooth(ctx context.Context, req Request) (any, error) {
	c := ss.s.Core
	check := ss.requirePerson
	if req.Op == "bluetooth.answer" || req.Op == "bluetooth.questions" {
		check = ss.requireUI
	}
	if err := check(); err != nil {
		_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), "Bluetooth refused: not the shell UI", map[string]any{"pid": ss.pid, "op": req.Op})
		return nil, err
	}
	switch req.Op {
	case "bluetooth.state":
		return c.BluetoothState(), nil
	case "bluetooth.questions":
		return c.BluetoothQuestions(), nil
	}
	// Scanning changes nothing; everything else waits for input to stop.
	if req.Op != "bluetooth.scan" {
		if err := c.refuseAfterInput(req.Op); err != nil {
			return nil, err
		}
	}
	var a struct {
		On     bool   `json:"on"`
		Device string `json:"device"`
		ID     string `json:"id"`
		Accept bool   `json:"accept"`
		Value  string `json:"value"`
	}
	if err := decode(req.Args, &a); err != nil {
		return nil, err
	}
	switch req.Op {
	case "bluetooth.power":
		return c.BluetoothPower(ctx, a.On)
	case "bluetooth.discoverable":
		return c.BluetoothDiscoverable(ctx, a.On)
	case "bluetooth.scan":
		return c.BluetoothScan(ctx, a.On)
	case "bluetooth.answer":
		// The person's answer to a pairing question: from the shell UI's
		// sheet, to the agent, nowhere else (a PIN is never logged).
		if err := c.BluetoothAnswer(a.ID, a.Accept, a.Value); err != nil {
			return nil, err
		}
		return map[string]any{"answered": true}, nil
	}
	return c.BluetoothDevice(ctx, strings.TrimPrefix(req.Op, "bluetooth."), a.Device)
}

// handleDateTime runs the system's date and time (datetime.go): the
// shell UI and Settings read it and make the changes, never right after
// agent input, each one audited; timedated then asks polkit for an
// administrator's password on the shell UI's dialog. Agents get nothing.
func (ss *session) handleDateTime(ctx context.Context, req Request) (any, error) {
	c := ss.s.Core
	if err := ss.requirePerson(); err != nil {
		_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), "date and time refused: not the shell UI or Settings", map[string]any{"pid": ss.pid, "op": req.Op})
		return nil, err
	}
	switch req.Op {
	case "datetime.state":
		return c.DateTimeState(ctx), nil
	case "datetime.zones":
		z, err := c.DateTimeZones(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"zones": z}, nil
	}
	if err := c.refuseAfterInput(req.Op); err != nil {
		return nil, err
	}
	var a struct {
		On   bool   `json:"on"`
		Zone string `json:"zone"`
		Date string `json:"date"`
		Time string `json:"time"`
	}
	if err := decode(req.Args, &a); err != nil {
		return nil, err
	}
	switch req.Op {
	case "datetime.ntp":
		return c.SetDateTimeNTP(ctx, ss.actor(), a.On)
	case "datetime.timezone":
		return c.SetDateTimeZone(ctx, ss.actor(), a.Zone)
	case "datetime.time":
		return c.SetDateTimeClock(ctx, ss.actor(), a.Date, a.Time)
	}
	return nil, errors.New("unknown date and time operation")
}

// handleIdle runs the screen lock times (idle.go): anyone in the session
// reads them (`basalt-shell idle`, agents included); only the person
// changes them, never right after agent input, each change audited.
func (ss *session) handleIdle(ctx context.Context, req Request) (any, error) {
	c := ss.s.Core
	if req.Op == "idle.state" {
		return c.IdleState(ctx), nil
	}
	if err := ss.requirePerson(); err != nil {
		_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), "screen lock change refused: not the shell UI or Settings", map[string]any{"pid": ss.pid, "op": req.Op})
		return nil, err
	}
	if err := c.refuseAfterInput(req.Op); err != nil {
		return nil, err
	}
	var a IdleChange
	if err := decode(req.Args, &a); err != nil {
		return nil, err
	}
	return c.SetIdle(ctx, ss.actor(), a)
}

func (ss *session) requireUI() error {
	if ss.role != RoleUI {
		return errors.New("only the shell UI may do this (agents propose, the person confirms)")
	}
	return nil
}

// person reports a connection of the person's own programs: the shell UI
// or the Settings program. Both make the person's settings changes; only
// the shell UI confirms (requireUI).
func (ss *session) person() bool { return ss.role == RoleUI || ss.role == RoleSettings }

func (ss *session) requirePerson() error {
	if !ss.person() {
		return errors.New("only the shell UI or Settings may do this (agents propose, the person confirms)")
	}
	return nil
}

// Catalog describes the actions for clients. Titles and descriptions stay
// English (agents and the MCP schema read them); the shell UI shows them
// with Tr.t in the session's language, and the catalog test requires a
// translation for each one.
func Catalog() []map[string]any {
	out := make([]map[string]any, 0, len(Actions))
	for _, a := range Actions {
		out = append(out, map[string]any{"name": a.Name, "title": a.Title, "description": a.Description, "params": a.Params})
	}
	return out
}

func (ss *session) handle(ctx context.Context, req Request) (any, error) {
	c := ss.s.Core
	if changesPending(req.Op) {
		// The assistant's proposals may change: the next read asks again.
		c.forgetPending()
		defer c.forgetPending()
	}
	switch req.Op {
	case "ping":
		return "pong", nil
	case "state":
		d := c.Refresh(ctx)
		return map[string]any{
			"desktop": d, "theme": c.Theme(), "pending": ss.proposalsFor(c.Pending()), "activity": ss.activityFor(c.Audit.Tail(0), 60, false),
			"actions": Catalog(), "assistant": c.Assistant != nil && c.Assistant.Available(),
			"translator": c.translator() != nil, "version": Version, "control": ss.controlFor(),
			"ui_check": ss.s.UI, "agent_io": c.AgentIO(), "keyboard": ss.keyboardFor(c.KeyboardIndicator(ctx)),
			"voice": ss.voiceFor()["voice"], "grants": ss.grantsFor(), "skills": c.Skills != nil,
			// The shell UI's own language is the session's (the desktop's
			// texts); the voice and the answers have the person's own
			// language settings.
			"ui_lang": i18n.SessionTag(), "ui_catalog": uiCatalog(),
			// The model offers and downloads are the person's (an agent
			// can neither start one nor see the offers).
			"models": ss.modelsFor(),
			// The approval gate, so the UI connects to it at once: without
			// it the UI took the gate for absent until its 30 second
			// refresh, and a decision sent before then (the first Download
			// on a model offer) never reached the gate.
			"gate": c.Gate(),
			// The dock: its settings, pins and items (dock.go).
			"dock": ss.settingsFor(c.DockState(ctx, ss.person())),
			// Where the panel shows (panel.go) and a shell upgraded under
			// the running session (update.go).
			"panel": ss.panelFor(c.PanelState(ctx)), "update": c.UpdateState(),
			// Settings runs as its own program (settingsapp.go).
			"settings_open": c.SettingsOpen(), "settings_page": c.SettingsPage(),
			// The touchpad's coarse state (the quick settings tile).
			"pointer": c.PointerStatus(ctx),
			// What Settings waits for the person to confirm on the
			// shell's sheet, and whether it records a key shortcut: a
			// shell UI that (re)connects shows them again.
			"settings_confirms": ss.settingsConfirmsFor(), "settings_recorder": ss.person() && c.settingsRecording(),
			// A plan running now (the banner with its Stop button).
			"running_plan": ss.runningPlanFor(),
		}, nil
	case "desktop":
		return c.Refresh(ctx), nil
	case "theme":
		return c.Theme(), nil
	case "actions":
		return Catalog(), nil
	case "apps":
		var a struct {
			Query string `json:"query"`
		}
		_ = decode(req.Args, &a)
		list := c.Apps()
		if a.Query == "" {
			return list, nil
		}
		// Best first: the same ranking app.launch uses.
		return apps.Search(list, a.Query), nil
	case "activity":
		// n (or limit): how many records, the most recent ones; counted
		// after the agent view leaves out what agents do not read, so an
		// agent gets as many as it asked for when the log has them.
		// newest_first: the most recent record first.
		var a struct {
			N           int  `json:"n"`
			Limit       int  `json:"limit"`
			NewestFirst bool `json:"newest_first"`
		}
		_ = decode(req.Args, &a)
		if a.N <= 0 {
			a.N = a.Limit
		}
		return ss.activityFor(c.Audit.Tail(0), a.N, a.NewestFirst), nil
	case "pending":
		return ss.proposalsFor(c.Pending()), nil
	case "proposal":
		var a struct {
			ID string `json:"id"`
		}
		_ = decode(req.Args, &a)
		p, ok := c.Get(a.ID)
		if !ok {
			return nil, fmt.Errorf("no proposal %s", a.ID)
		}
		return ss.proposalFor(p), nil

	case "propose":
		// Any client: the actions wait for the person's confirmation in
		// the shell UI. With wait, the reply comes after the decision.
		var a struct {
			Calls   []Call `json:"calls"`
			Request string `json:"request"`
			Wait    int    `json:"wait"` // seconds, 0 = return at once
		}
		if err := decode(req.Args, &a); err != nil {
			return nil, err
		}
		origin := "ipc"
		if strings.HasPrefix(ss.client, "mcp") {
			origin = "mcp"
		}
		pr, err := c.Propose(ctx, ss.meta(origin, a.Request), a.Calls)
		if err != nil {
			return nil, err
		}
		if a.Wait <= 0 {
			return pr.public(), nil
		}
		if a.Wait > 600 {
			a.Wait = 600
		}
		wctx, cancel := context.WithTimeout(ctx, time.Duration(a.Wait)*time.Second)
		defer cancel()
		p, err := c.Wait(wctx, pr.ID)
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return p, nil
	case "plan":
		// Any client: several steps, one confirmation (plan.go). With
		// wait, the reply comes after the plan ran (or was declined).
		var a struct {
			Steps   []Call `json:"steps"`
			Request string `json:"request"`
			Wait    int    `json:"wait"`
		}
		if err := decode(req.Args, &a); err != nil {
			return nil, err
		}
		origin := "ipc"
		if strings.HasPrefix(ss.client, "mcp") {
			origin = "mcp"
		}
		if ss.person() {
			return nil, errors.New("plans are for agents; the shell UI and Settings run their own actions")
		}
		m := ss.meta(origin, a.Request)
		// The plan stops (or is withdrawn) when this connection ends.
		m.conn = ss.ctx
		pr, err := c.ProposePlan(ctx, m, a.Steps)
		if err != nil {
			return nil, err
		}
		if a.Wait <= 0 {
			return pr.public(), nil
		}
		if a.Wait > 600 {
			a.Wait = 600
		}
		wctx, cancel := context.WithTimeout(ctx, time.Duration(a.Wait)*time.Second)
		defer cancel()
		p, err := c.Wait(wctx, pr.ID)
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return p, nil
	case "wait":
		var a struct {
			ID   string `json:"id"`
			Wait int    `json:"wait"`
		}
		_ = decode(req.Args, &a)
		if a.Wait <= 0 || a.Wait > 600 {
			a.Wait = 120
		}
		wctx, cancel := context.WithTimeout(ctx, time.Duration(a.Wait)*time.Second)
		defer cancel()
		p, err := c.Wait(wctx, a.ID)
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return ss.proposalFor(p), nil

	case "execute":
		if err := ss.requirePerson(); err != nil {
			return nil, err
		}
		// The person's direct actions (the power menu's log out, restart
		// and power off, window states, a launch from the launcher, the
		// theme): not right after agent input, which can reach them
		// through the compositor's key bindings (Super+Shift+E, Super+Up).
		if err := c.refuseAfterInput("execute"); err != nil {
			return nil, err
		}
		var a struct {
			Calls []Call `json:"calls"`
		}
		if err := decode(req.Args, &a); err != nil {
			return nil, err
		}
		if ss.role == RoleSettings {
			// Settings runs only its pages' own controls directly.
			for _, call := range a.Calls {
				if !settingsExecActions[call.Action] {
					_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), call.Action+" refused: not a Settings control", map[string]any{"pid": ss.pid, "op": "execute"})
					return nil, fmt.Errorf("%s is not run from Settings", call.Action)
				}
			}
		}
		pr, err := c.Execute(ctx, ss.actor(), a.Calls)
		if err != nil {
			return nil, err
		}
		return pr.public(), nil
	case "decide":
		if err := ss.requireUI(); err != nil {
			_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), "confirmation refused: not the shell UI", map[string]any{"pid": ss.pid, "context": ss.peer.Context})
			return nil, err
		}
		var a struct {
			ID      string         `json:"id"`
			Approve bool           `json:"approve"`
			Edits   map[string]any `json:"edits"`
			// PlanHash: the plan the sheet showed (plans only).
			PlanHash string `json:"plan_hash"`
		}
		if err := decode(req.Args, &a); err != nil {
			return nil, err
		}
		return c.DecidePlan(ctx, a.ID, a.Approve, "ui", a.Edits, a.PlanHash)
	case "edit":
		// The person's edits of an editable proposal (an e-mail draft)
		// before deciding; where the gate decides, the edited plan becomes
		// the request the person then approves.
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		if err := c.refuseAfterInput("edit"); err != nil {
			return nil, err
		}
		var a struct {
			ID    string         `json:"id"`
			Edits map[string]any `json:"edits"`
		}
		if err := decode(req.Args, &a); err != nil {
			return nil, err
		}
		return c.EditProposal(ctx, a.ID, a.Edits, "ui")
	case "gate":
		return c.Gate(), nil
	case "assistant.submit":
		// Queue a system assistant proposal in the approval gate; the shell
		// UI then decides there (administrator authentication through
		// polkit) and the gate's executor applies it.
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		var a struct {
			ID string `json:"id"`
		}
		_ = decode(req.Args, &a)
		return c.AssistantSubmit(ctx, a.ID)
	case "ask":
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		// The command bar's words are the person's (they may plan the
		// person's own actions): not right after agent input, which can
		// open it (Super+A) and type into it.
		if err := c.refuseAfterInput("ask"); err != nil {
			return nil, errors.New(i18n.G("An agent just used the keyboard; type your request again."))
		}
		var a struct {
			Text string `json:"text"`
			// App: the id of an app's question (ask.open) the person ran
			// unchanged; it runs in the narrow mode of appask.go.
			App string `json:"app"`
		}
		_ = decode(req.Args, &a)
		if a.App != "" {
			return c.AskApp(ctx, a.App), nil
		}
		return c.Ask(ctx, a.Text), nil
	case "ask.open":
		// Any client (an app): open the command bar with a question. It
		// changes nothing, so the person is not asked to confirm it; the
		// question runs in the narrow mode of appask.go.
		var a struct {
			Text   string   `json:"text"`
			System []string `json:"system"`
		}
		if err := decode(req.Args, &a); err != nil {
			return nil, err
		}
		return c.AskOpen(ss.meta("ipc", a.Text), ss.client, a.Text, a.System)
	case "theme.save_as":
		if err := ss.requirePerson(); err != nil {
			return nil, err
		}
		if err := c.refuseAfterInput("theme.save_as"); err != nil {
			return nil, err
		}
		var a struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		_ = decode(req.Args, &a)
		f, err := c.Themes.SaveAs(a.ID, a.Name)
		if err != nil {
			return nil, err
		}
		_, _ = c.Audit.Append(actThemeSaved, "apply", ss.actor(), "saved theme "+f.ID, nil)
		c.Broadcast("theme", c.Theme())
		return map[string]any{"id": f.ID}, nil
	case "reload":
		if err := ss.requirePerson(); err != nil {
			return nil, err
		}
		// It applies whatever the theme files now say: the person's.
		if err := c.refuseAfterInput("reload"); err != nil {
			return nil, err
		}
		if err := c.Themes.Load(); err != nil {
			return nil, err
		}
		c.ApplyTheme(ctx)
		return c.Theme(), nil

	case "choose":
		// Any client may ask the person a question with fixed options
		// (the screen-share output chooser uses this); only the UI answers.
		var a struct {
			Title   string   `json:"title"`
			Body    string   `json:"body"`
			Options []Option `json:"options"`
			Wait    int      `json:"wait"`
		}
		if err := decode(req.Args, &a); err != nil {
			return nil, err
		}
		if a.Wait <= 0 || a.Wait > 300 {
			a.Wait = 120
		}
		wctx, cancel := context.WithTimeout(ctx, time.Duration(a.Wait)*time.Second)
		defer cancel()
		v, err := c.Choose(wctx, ss.actor(), a.Title, a.Body, a.Options)
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return map[string]any{"choice": v}, nil
	case "chosen":
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		if c.recentInput() {
			return nil, errors.New("an answer right after agent input is not accepted; answer again")
		}
		var a struct {
			ID     string `json:"id"`
			Choice string `json:"choice"`
		}
		_ = decode(req.Args, &a)
		return nil, c.Chosen(a.ID, a.Choice)
	case "assistant.pending":
		ps, err := c.AssistantPending(ctx)
		if err != nil || ss.person() {
			return ps, err
		}
		return assistantForAgents(ps), nil
	case "assistant.dismiss":
		// A report with nothing to apply leaves this person's Activity
		// list; no authentication (dismissed.go).
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		var a struct {
			ID string `json:"id"`
		}
		_ = decode(req.Args, &a)
		err := c.AssistantDismiss(ctx, a.ID)
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}, nil
		}
		return map[string]any{"ok": true}, nil
	case "assistant.show":
		// A report in full: the person's (the shell UI, Settings).
		if err := ss.requirePerson(); err != nil {
			return nil, err
		}
		var a struct {
			ID string `json:"id"`
		}
		_ = decode(req.Args, &a)
		if c.Assistant == nil {
			return nil, errors.New("the system assistant is not installed")
		}
		return c.Assistant.Show(ctx, a.ID)
	case "assistant.apply":
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		if c.recentInput() {
			return nil, errors.New("an Apply right after agent input is not accepted; apply again")
		}
		var a struct {
			ID   string `json:"id"`
			Code string `json:"code"`
		}
		_ = decode(req.Args, &a)
		out, err := c.AssistantApply(ctx, a.ID, a.Code)
		return map[string]any{"output": out, "ok": err == nil, "checks": c.AssistantChecks(ctx, a.ID)}, nil
	case "assistant.ignore":
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		var a struct {
			ID string `json:"id"`
		}
		_ = decode(req.Args, &a)
		out, err := c.AssistantIgnore(ctx, a.ID)
		return map[string]any{"output": out, "ok": err == nil}, nil
	case "drivers.state":
		// Additional drivers: the assistant's report (no change).
		if c.Assistant == nil || !c.Assistant.Available() {
			return nil, errors.New(i18n.G("The system assistant (basalt) is not installed: Additional drivers needs it."))
		}
		raw, err := c.Assistant.Drivers(ctx)
		if errors.Is(err, assistant.ErrDriversUnsupported) {
			// An assistant older than `basalt drivers`: the page says
			// driver installation is coming soon, never an error.
			return map[string]any{"coming_soon": true, "reason": "assistant"}, nil
		}
		if err != nil {
			return raw, err
		}
		// Whether basalt-nonfree is published (repoprobe.go), and what
		// became of a module CA enrollment asked for here (drivers.go).
		rep := c.annotateMOK(ctx, annotateDrivers(ctx, raw))
		if !ss.person() {
			// Agents: no hardware identifiers, no license text (agentview.go).
			return driversForAgents(rep), nil
		}
		return rep, nil
	case "drivers.progress":
		// A driver change being applied: its step (read only).
		if c.Assistant == nil || !c.Assistant.Available() {
			return nil, errors.New(i18n.G("The system assistant (basalt) is not installed: Additional drivers needs it."))
		}
		return c.Assistant.DriversProgress(ctx)
	case "drivers.mok":
		// Enroll the Basalt kernel module CA: store the assistant's
		// mok.enroll proposal with a new one-time password. Only the
		// person's own programs: the password goes back to the one that
		// asked (Settings, where the Drivers page shows it, or the shell
		// UI), never to an agent; it is never logged or stored, and the
		// enrollment is applied like any other proposal (the approval gate
		// always asks for it).
		if err := ss.requirePerson(); err != nil {
			_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), "drivers.mok refused: not the shell UI or Settings", map[string]any{"pid": ss.pid})
			return nil, err
		}
		if c.recentInput() {
			return nil, errors.New("a request right after agent input is not accepted; ask again")
		}
		if c.Assistant == nil || !c.Assistant.Available() {
			return nil, errors.New(i18n.G("The system assistant (basalt) is not installed: Additional drivers needs it."))
		}
		p, otp, check, err := c.Assistant.DriversMOK(ctx)
		data := map[string]any{"assistant_proposal": p.ID, "check": check}
		if err != nil {
			data["error"] = err.Error()
		}
		_, _ = c.Audit.Append(actSystemChange, "propose", ss.actor(), req.Op, data)
		if err != nil {
			return nil, err
		}
		// The check code stays with the proposal id: before the apply the
		// stored proposal must still carry it (checkMOK).
		recordMOKAttempt(p.ID, check)
		return map[string]any{"proposal": p, "one_time_password": otp, "check": check}, nil
	case "drivers.propose", "drivers.rollback", "drivers.remove":
		// Store the assistant's proposal; the shell UI then shows it on the
		// confirmation sheet and applies it with assistant.apply (or the
		// approval gate). Only the person, in Settings: an agent never
		// accepts the NVIDIA license or starts the install.
		if err := ss.requirePerson(); err != nil {
			_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), req.Op+" refused: not the shell UI", map[string]any{"pid": ss.pid})
			return nil, err
		}
		if c.recentInput() {
			return nil, errors.New("a request right after agent input is not accepted; ask again")
		}
		if c.Assistant == nil || !c.Assistant.Available() {
			return nil, errors.New(i18n.G("The system assistant (basalt) is not installed: Additional drivers needs it."))
		}
		var a struct {
			Variant string `json:"variant"`
			// License: the SHA-256 of the NVIDIA Driver License Agreement
			// the person read on the page and accepted.
			License string `json:"license"`
			// Consent: the person's consent to preview builds of the
			// driver, asked on the page for this install when the report
			// says the install comes from the preview channel
			// (page.install_consent); empty otherwise.
			Consent string `json:"consent"`
		}
		_ = decode(req.Args, &a)
		if req.Op == "drivers.propose" && !reLicenseSHA.MatchString(a.License) {
			return nil, errors.New(i18n.G("Accept the NVIDIA Driver License Agreement first."))
		}
		if req.Op == "drivers.propose" && a.Consent != "" && !assistant.ReConsent.MatchString(a.Consent) {
			return nil, errors.New("not a consent of the system assistant")
		}
		var p assistant.Proposal
		var err error
		switch req.Op {
		case "drivers.rollback":
			p, err = c.Assistant.DriversRollback(ctx)
		case "drivers.remove":
			p, err = c.Assistant.DriversRemove(ctx)
		default:
			p, err = c.Assistant.DriversPropose(ctx, a.Variant, a.License, a.Consent)
		}
		data := map[string]any{"assistant_proposal": p.ID, "variant": a.Variant}
		if req.Op == "drivers.propose" {
			// The license the page showed; the person accepts it by
			// approving the install on the shell's sheet.
			data["license_shown"] = a.License
			if a.Consent != "" {
				data["preview_consent"] = a.Consent
			}
		}
		if err != nil {
			data["error"] = err.Error()
		}
		_, _ = c.Audit.Append(actSystemChange, "propose", ss.actor(), req.Op, data)
		if err != nil {
			return nil, err
		}
		return p, nil
	case "snapshots.state", "snapshots.changes", "snapshots.propose", "snapshots.keep":
		// Settings, Snapshots (snapshots.go): the page in full for the
		// person, a coarse summary for agents; changes only from the person.
		return c.snapshotsOp(ctx, ss, req.Op, req.Args)
	case "updates.restart":
		// The restart into the staged offline update, when the power
		// menu's countdown ends (or Restart now): the assistant's unit
		// basalt-offline-reboot.service, which refuses without one.
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		if c.recentInput() {
			return nil, errors.New("a restart right after agent input is not accepted; choose again")
		}
		if c.Assistant == nil || !c.Assistant.Available() {
			return nil, errors.New(i18n.G("The system assistant (basalt) is not installed: Updates and channels needs it."))
		}
		err := c.Assistant.RestartIntoUpdate(ctx)
		data := map[string]any{"unit": "basalt-offline-reboot.service"}
		if err != nil {
			data["error"] = err.Error()
		}
		_, _ = c.Audit.Append(actUpdateRestart, "apply", "ui", "restart into the staged offline update", data)
		return map[string]any{"ok": err == nil}, err
	case "updates.progress":
		// An update being applied: its step (no dnf query).
		if c.Assistant == nil || !c.Assistant.Available() {
			return nil, errors.New(i18n.G("The system assistant (basalt) is not installed: Updates and channels needs it."))
		}
		return c.Assistant.UpdatesProgress(ctx)
	case "updates.state", "channels.state":
		// Settings, Updates and channels: the assistant's reports (no change).
		if c.Assistant == nil || !c.Assistant.Available() {
			return nil, errors.New(i18n.G("The system assistant (basalt) is not installed: Updates and channels needs it."))
		}
		var raw json.RawMessage
		var err error
		if req.Op == "updates.state" {
			raw, err = c.Assistant.Updates(ctx)
		} else {
			raw, err = c.Assistant.Channels(ctx)
		}
		if errors.Is(err, assistant.ErrUpdatesUnsupported) {
			return map[string]any{"coming_soon": true}, nil
		}
		if err == nil && req.Op == "channels.state" {
			// Whether each driver channel's repository is published
			// (repoprobe.go).
			raw = annotateChannels(ctx, raw)
		}
		if err == nil && !ss.person() {
			// Agents: counts and states, not the packages or the person's
			// sources (agentview.go).
			if req.Op == "updates.state" {
				return updatesForAgents(raw), nil
			}
			return channelsForAgents(raw), nil
		}
		return raw, err
	case "updates.check":
		// update.check: refresh the package lists (nothing is installed).
		if err := ss.requirePerson(); err != nil {
			return nil, err
		}
		if err := c.refuseAfterInput(req.Op); err != nil {
			return nil, err
		}
		if c.Assistant == nil || !c.Assistant.Available() {
			return nil, errors.New(i18n.G("The system assistant (basalt) is not installed: Updates and channels needs it."))
		}
		raw, err := c.Assistant.UpdatesCheck(ctx)
		data := map[string]any{"action": "update.check"}
		if err != nil {
			data["error"] = err.Error()
		}
		_, _ = c.Audit.Append(actUpdateCheck, "ask", ss.actor(), "check for updates", data)
		return raw, err
	case "updates.propose", "updates.rollback", "channels.propose":
		// Store the assistant's proposal (update.install, update.rollback,
		// repo.enable, repo.disable, source.add, source.remove); the page
		// shows it and applies it with assistant.apply, or the approval
		// gate decides it, like any other proposal.
		if err := ss.requirePerson(); err != nil {
			return nil, err
		}
		if c.recentInput() {
			return nil, errors.New("a request right after agent input is not accepted; ask again")
		}
		if c.Assistant == nil || !c.Assistant.Available() {
			return nil, errors.New(i18n.G("The system assistant (basalt) is not installed: Updates and channels needs it."))
		}
		var a struct {
			Security bool `json:"security"`
			assistant.ChannelRequest
		}
		_ = decode(req.Args, &a)
		var p assistant.Proposal
		var err error
		data := map[string]any{}
		switch req.Op {
		case "updates.propose":
			p, err = c.Assistant.UpdatesPropose(ctx, a.Security)
			data["security"] = a.Security
		case "updates.rollback":
			p, err = c.Assistant.UpdatesRollback(ctx)
		default:
			p, err = c.Assistant.ChannelsPropose(ctx, a.ChannelRequest)
			data["request"] = a.ChannelRequest
		}
		data["assistant_proposal"] = p.ID
		if err != nil {
			data["error"] = err.Error()
		}
		_, _ = c.Audit.Append(actSystemChange, "propose", ss.actor(), req.Op, data)
		if err != nil {
			return nil, err
		}
		return p, nil
	case "network.status":
		// The coarse network status, for anyone: online or not, over what
		// kind of link, whether a VPN is up. No names, networks or
		// addresses.
		return c.NetworkStatus(), nil
	case "network.state":
		// The panel, quick settings and Settings, Network: connections,
		// networks in range, VPNs (the shell UI only: what is around the
		// person and the connections they use are not for agents).
		if err := ss.requirePerson(); err != nil {
			return nil, err
		}
		return map[string]any{"state": c.NetworkState(), "prompts": c.NetworkPrompts()}, nil
	case "network.connect", "network.disconnect", "network.forget", "network.autoconnect",
		"network.wifi.connect", "network.wifi.radio", "network.wifi.scan", "network.airplane",
		"network.import", "network.settings", "network.secrets.answer", "network.secrets.cancel":
		return ss.handleNetwork(ctx, req)
	case "bluetooth.status":
		// The coarse Bluetooth status, for anyone: on or off, blocked, how
		// many devices are connected by type. No names or addresses.
		return c.BluetoothStatus(), nil
	case "bluetooth.state", "bluetooth.questions", "bluetooth.power", "bluetooth.discoverable", "bluetooth.scan",
		"bluetooth.pair", "bluetooth.connect", "bluetooth.disconnect", "bluetooth.forget", "bluetooth.trust",
		"bluetooth.untrust", "bluetooth.cancel", "bluetooth.answer":
		return ss.handleBluetooth(ctx, req)
	case "datetime.state", "datetime.zones", "datetime.ntp", "datetime.timezone", "datetime.time":
		return ss.handleDateTime(ctx, req)
	case "idle.state", "idle.set":
		return ss.handleIdle(ctx, req)
	case "crash.list", "crash.preview", "crash.report", "crash.save", "crash.later", "crash.never", "crash.link", "crash.settings":
		// Problem reports (crashes.go): the person's alone. Agents neither
		// read a report nor send one, and an answer right after agent
		// input (a synthetic click on Report) is refused.
		if err := ss.requirePerson(); err != nil {
			_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), "problem reports refused: not the shell UI or Settings", map[string]any{"op": req.Op})
			return nil, err
		}
		if req.Op != "crash.list" && req.Op != "crash.preview" && c.recentInput() {
			return nil, errors.New("a request right after agent input is not accepted; ask again")
		}
		var a struct {
			ID      string `json:"id"`
			Link    string `json:"link"`
			Enabled *bool  `json:"enabled"`
		}
		if err := decode(req.Args, &a); err != nil {
			return nil, err
		}
		switch req.Op {
		case "crash.list":
			return c.CrashList(), nil
		case "crash.preview":
			return c.PreviewCrash(ctx, a.ID)
		case "crash.report":
			return c.ReportCrash(ctx, ss.actor(), a.ID)
		case "crash.save":
			return c.DecideCrash(ctx, ss.actor(), a.ID, crashreport.Saved)
		case "crash.later":
			return c.DecideCrash(ctx, ss.actor(), a.ID, crashreport.Later)
		case "crash.never":
			return c.DecideCrash(ctx, ss.actor(), a.ID, crashreport.Never)
		case "crash.link":
			return nil, c.CrashLink(ss.actor(), a.ID, a.Link)
		default:
			return c.CrashSettings(ss.actor(), a.Enabled)
		}
	case "fallback.state":
		// Settings, About: GNOME as the fallback and which login screen
		// starts.
		if err := ss.requirePerson(); err != nil {
			return nil, err
		}
		return c.FallbackState(), nil
	case "fallback.propose":
		// "Use GNOME's login screen" or back: store the assistant's
		// desktop.fallback proposal; the page shows it and applies it with
		// assistant.apply (or the approval gate). The shell never runs
		// systemctl enable or disable.
		if err := ss.requirePerson(); err != nil {
			_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), "fallback refused: not the shell UI", map[string]any{"pid": ss.pid})
			return nil, err
		}
		if c.recentInput() {
			return nil, errors.New("a request right after agent input is not accepted; ask again")
		}
		var a struct {
			Target string `json:"target"`
		}
		if err := decode(req.Args, &a); err != nil {
			return nil, err
		}
		return c.FallbackProposalBy(ctx, a.Target, ss.actor())
	case "pointer.status":
		// The coarse touchpad state, for anyone: whether there is a
		// touchpad and whether it is on (no device names).
		return c.PointerStatus(ctx), nil
	case "pointer.state":
		// Settings, Mouse and touchpad, and the quick settings tile: the
		// person's settings and devices (names are the person's).
		if err := ss.requirePerson(); err != nil {
			return nil, err
		}
		return c.PointerState(ctx), nil
	case "pointer.set", "pointer.touchpad":
		// The person's changes: Settings (pointer.set), the tile, the
		// touchpad keys and the shortcut (pointer.touchpad). Not right
		// after agent input, which can press the touchpad key.
		if err := ss.requirePerson(); err != nil {
			_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), "mouse and touchpad change refused: not the shell UI", map[string]any{"pid": ss.pid, "op": req.Op})
			return nil, err
		}
		if err := c.refuseAfterInput(req.Op); err != nil {
			return nil, err
		}
		if req.Op == "pointer.touchpad" {
			var a struct {
				Op string `json:"op"`
			}
			if err := decode(req.Args, &a); err != nil {
				return nil, err
			}
			return c.Touchpad(ctx, a.Op)
		}
		if len(req.Args) == 0 {
			return nil, errors.New("pointer.set: no change")
		}
		return c.SetPointer(ctx, req.Args, "pointer.set")
	case "keyboard.state":
		// Settings, Keyboard: the person's settings, the system's, the
		// layouts in use (read only). Agents: how many layouts and which
		// one is active (agentview.go).
		if !ss.person() {
			return keyboardForAgents(c.KeyboardInfo(ctx)), nil
		}
		return c.KeyboardInfo(ctx), nil
	case "keyboard.layouts":
		// The picker: every layout and variant of the system's registry.
		return c.KeyboardLayouts()
	case "keyboard.indicator":
		return ss.keyboardFor(c.KeyboardIndicator(ctx)), nil
	case "keyboard.set":
		// Only the person, in Settings, changes their keyboard.
		if err := ss.requirePerson(); err != nil {
			_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), "keyboard settings refused: not the shell UI", map[string]any{"pid": ss.pid})
			return nil, err
		}
		if c.recentInput() {
			return nil, errors.New("a change right after agent input is not accepted; choose again")
		}
		var s keyboard.Settings
		if err := decode(req.Args, &s); err != nil {
			return nil, err
		}
		if err := c.SetKeyboard(ctx, s); err != nil {
			return nil, err
		}
		return c.KeyboardInfo(ctx), nil
	case "keyboard.switch":
		// The panel's indicator: the next layout, or one.
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		a := struct {
			Index *int `json:"index"`
		}{}
		_ = decode(req.Args, &a)
		i := -1
		if a.Index != nil {
			i = *a.Index
		}
		if err := c.SwitchKeyboardLayout(ctx, i); err != nil {
			return nil, err
		}
		return c.KeyboardIndicator(ctx), nil
	case "keyboard.system":
		// "Use for the login screen and new accounts too": store the
		// assistant's keyboard.system proposal; the page shows it and
		// applies it with assistant.apply (or the approval gate), like
		// any other system change. The shell never runs localectl.
		if err := ss.requirePerson(); err != nil {
			return nil, err
		}
		if c.recentInput() {
			return nil, errors.New("a request right after agent input is not accepted; ask again")
		}
		return c.KeyboardSystemProposalBy(ctx, ss.actor())
	case "displays.state":
		// Settings, Displays: the connected displays, their modes, scales
		// and arrangement, and a change waiting to be kept (read only).
		// Agents get the view the Output type gives clients: labels, not
		// the monitors' make, model and serial number. Settings (its
		// Displays page) gets the full state, as the shell UI.
		if !ss.person() {
			return displaysForAgents(c.DisplaysInfo(ctx)), nil
		}
		return c.DisplaysInfo(ctx), nil
	case "displays.apply":
		// Only the person, in Settings, changes the displays. A risky
		// change waits for displays.keep and goes back by itself.
		if err := ss.requirePerson(); err != nil {
			_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), "display settings refused: not the shell UI", map[string]any{"pid": ss.pid})
			return nil, err
		}
		if c.recentInput() {
			return nil, errors.New("a change right after agent input is not accepted; choose again")
		}
		var r display.Request
		if err := decode(req.Args, &r); err != nil {
			return nil, err
		}
		return c.SetDisplays(ctx, r)
	case "displays.main":
		// The main display (number 1, the login card's): the person, in
		// Settings, never an agent.
		if err := ss.requirePerson(); err != nil {
			_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), "main display refused: not the shell UI", map[string]any{"pid": ss.pid})
			return nil, err
		}
		if c.recentInput() {
			return nil, errors.New("a change right after agent input is not accepted; choose again")
		}
		var a struct {
			Key string `json:"key"`
		}
		if err := decode(req.Args, &a); err != nil {
			return nil, err
		}
		return c.SetMainDisplay(ctx, a.Key)
	case "displays.keep":
		// "Keep changes" on the page's sheet: the person, never an agent
		// typing into the shell.
		if err := ss.requirePerson(); err != nil {
			_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), "display settings kept refused: not the shell UI", map[string]any{"pid": ss.pid})
			return nil, err
		}
		if c.recentInput() {
			return nil, errors.New("a decision right after agent input is not accepted; choose again")
		}
		return c.KeepDisplays(ctx)
	case "displays.revert":
		if err := ss.requirePerson(); err != nil {
			return nil, err
		}
		return c.RevertDisplays(ctx)
	case "panel.state", "panel.set":
		// The panel's displays (panel.go): anyone reads them; only the
		// shell UI changes them.
		res, err := c.panelOp(ctx, req.Op, ss.person(), ss.actor(), req.Args)
		if m, ok := res.(map[string]any); ok {
			return ss.panelFor(m), err
		}
		return res, err
	case "update.state":
		return c.UpdateState(), nil
	case "dock.state", "dock.set", "dock.pin", "dock.unpin", "dock.move", "dock.activate", "dock.launch", "dock.close":
		// The dock (dock.go): anyone reads it; only the shell UI changes it.
		// Settings changes the dock's settings (dock.set), never the
		// dock's own clicks.
		person := ss.role == RoleUI || (ss.role == RoleSettings && (req.Op == "dock.state" || req.Op == "dock.set"))
		res, err := c.dockOp(ctx, req.Op, person, ss.actor(), req.Args)
		if m, ok := res.(map[string]any); ok {
			return ss.settingsFor(m), err
		}
		return res, err
	case "notification.app", "notification.activate":
		// Notifications of applications (notifications.go): the shell UI
		// only; a click is refused right after agent input.
		return ss.notificationOp(ctx, req)
	case "grid.key":
		// The window grid's keys (grid.go): only the shell UI sends them,
		// from the person's key bindings.
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		var a struct {
			Key string `json:"key"`
		}
		if err := decode(req.Args, &a); err != nil {
			return nil, err
		}
		// Leaving the grid is always allowed; a key that moves or resizes
		// the window is not right after agent input (an agent in a control
		// session could press it).
		if a.Key != "end" && a.Key != "escape" {
			if err := c.refuseAfterInput("grid.key"); err != nil {
				// The binding already entered sway's grid mode: leave
				// it, or the keyboard would run only the grid's keys.
				c.gridEnd()
				return nil, err
			}
		}
		return c.GridKey(ctx, a.Key)
	case "grid.state":
		return c.GridShown(), nil
	case "config.errors":
		// sway's report on its config (configerrors.go): only the shell
		// UI passes it on (basalt-shell-ui config-errors, sway's
		// swaynag_command), and it shows a notification.
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		var a struct {
			Text string `json:"text"`
		}
		if err := decode(req.Args, &a); err != nil {
			return nil, err
		}
		shown, err := c.ConfigErrors(a.Text)
		if err != nil {
			return nil, err
		}
		return map[string]any{"shown": len(shown)}, nil
	case "pointer.refresh":
		// The window menu opened at the pointer (WindowMenu.qml): the
		// compositor sends the pointer's position to its surface.
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		pr, ok := c.Comp.(compositor.PointerRefresher)
		if !ok {
			return false, nil
		}
		return true, pr.RefreshPointer(ctx)
	case "toplevels":
		d := c.Refresh(ctx)
		return d.Windows, nil
	case "capture":
		// A screenshot for this agent: inside its control session, or
		// after the person confirmed it.
		var a struct {
			Args map[string]any `json:"args"`
			Wait int            `json:"wait"`
		}
		if err := decode(req.Args, &a); err != nil {
			return nil, err
		}
		if ss.role == RoleUI {
			return nil, errors.New("the shell UI does not take screenshots for itself")
		}
		if a.Wait <= 0 || a.Wait > 600 {
			a.Wait = 180
		}
		origin := "ipc"
		if strings.HasPrefix(ss.client, "mcp") {
			origin = "mcp"
		}
		return c.Capture(ctx, ss.meta(origin, ""), a.Args, time.Duration(a.Wait)*time.Second)
	case "input":
		var in InputRequest
		if err := decode(req.Args, &in); err != nil {
			return nil, err
		}
		if ss.role == RoleUI {
			return nil, errors.New("the shell UI does not inject input")
		}
		return c.Input(ctx, ss.meta("ipc", ""), in)
	case "control":
		return ss.controlFor(), nil
	case "control.stop":
		// Anyone may stop a control session: it only takes power away.
		// It stops a running plan too (Super+Shift+Escape, the banner's
		// Stop button).
		by := ss.actor()
		stopped := c.StopControl(by, "control session stopped by "+by)
		if c.StopPlan(by) {
			stopped = true
		}
		return map[string]any{"stopped": stopped}, nil
	case "ui.state":
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		var a struct {
			Modal   bool  `json:"modal"`
			Locked  bool  `json:"locked"`
			Sheet   bool  `json:"sheet"`
			Dialog  *bool `json:"dialog"`
			Surface bool  `json:"surface"`
		}
		_ = decode(req.Args, &a)
		// dialog and sheet: the UI tells its confirmation sheet apart
		// from its other dialogs (an older UI sends modal alone).
		c.SetUIState(UIState{Modal: a.Modal, Split: a.Dialog != nil, Sheet: a.Sheet, Dialog: a.Dialog != nil && *a.Dialog, Surface: a.Surface})
		c.SetUILocked(a.Locked)
		return nil, nil
	case "voice.press":
		// Push to talk: only the shell UI (the key binding reaches it
		// through Quickshell IPC; the panel button is in it). Agents can
		// never open the microphone: not through this op, and not by
		// pressing the key in a control session (the input refuses the
		// voice keys, and a press right after agent input is refused here).
		if err := ss.requireUI(); err != nil {
			_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), "microphone refused: not the shell UI", map[string]any{"pid": ss.pid, "context": ss.peer.Context})
			return nil, err
		}
		if err := c.refuseAfterInput("voice.press"); err != nil {
			// Shown on the voice card, in the person's language.
			return nil, errors.New(i18n.G("An agent just used the keyboard; press the key again."))
		}
		// latch: no release will follow (niri's key bindings), so this
		// utterance is "press to start and stop".
		var a struct {
			CommandBar bool `json:"commandbar"`
			Latch      bool `json:"latch"`
		}
		_ = decode(req.Args, &a)
		return nil, c.VoiceKeyDown(ctx, a.CommandBar, a.Latch)
	case "voice.release":
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		return nil, c.VoiceRelease(ctx)
	case "voice.cancel":
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		c.VoiceCancel(ctx)
		return nil, nil
	case "voice.ask":
		// The dictation card's "Ask the assistant instead": the person's
		// own words become a request, so only the shell UI, and not right
		// after agent input.
		if err := ss.requireUI(); err != nil {
			_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), "dictation to the assistant refused: not the shell UI", map[string]any{"pid": ss.pid})
			return nil, err
		}
		if err := c.refuseAfterInput("voice.ask"); err != nil {
			return nil, errors.New(i18n.G("An agent just used the keyboard; press the key again."))
		}
		return nil, c.VoiceAskInstead(ctx)
	case "voice.settings":
		// The person's voice and assistant settings, for the Settings
		// window only.
		if err := ss.requirePerson(); err != nil {
			return nil, err
		}
		return c.VoiceSettings(ctx), nil
	case "voice.settings.set":
		// Only the person, in the Settings window, changes them; values
		// outside the administrator's policy are refused.
		if err := ss.requirePerson(); err != nil {
			_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), "voice settings refused: not the shell UI", map[string]any{"pid": ss.pid})
			return nil, err
		}
		if err := c.refuseAfterInput("voice.settings.set"); err != nil {
			return nil, err
		}
		var p voiceprefs.Prefs
		if err := decode(req.Args, &p); err != nil {
			return nil, err
		}
		if err := c.SetVoiceSettings(ctx, p); err != nil {
			return nil, err
		}
		return c.VoiceSettings(ctx), nil
	case "voice.status":
		// Agents: listening or not, never the words or the window.
		return ss.voiceFor(), nil
	case "models", "models.list", "models.download", "models.dismiss", "models.retry", "models.cancel", "models.remove":
		// The consented model downloads (zero setup): only the person, in
		// the shell UI, agrees to a download or removes a model; an agent
		// can neither start one nor see the offers.
		if err := ss.requirePerson(); err != nil {
			_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), req.Op+" refused: not the shell UI", map[string]any{"pid": ss.pid})
			return nil, err
		}
		// A download is the person's consent, a removal deletes what they
		// downloaded, a retry downloads again: not right after agent input.
		if req.Op == "models.download" || req.Op == "models.remove" || req.Op == "models.retry" {
			if err := c.refuseAfterInput(req.Op); err != nil {
				return nil, err
			}
		}
		res, err := c.modelsOpAs(ctx, req.Op, req.Args, ss.actor())
		if err == nil && ss.role == RoleSettings && req.Op == "models.download" {
			// Where the approval gate asks, Settings cannot approve: it
			// asks the shell (settings.confirm), for this request only.
			if m, ok := res.(map[string]any); ok {
				if gi, ok := m["gate"].(*GateInfo); ok && gi != nil && gi.Decision == "asked" {
					c.noteSettingsGate(gi.ID, i18n.G("Download the model %s", fmt.Sprint(m["target"])))
				}
			}
		}
		return res, err
	case "voices", "voices.list", "voices.catalog", "voices.add", "voices.import", "voices.remove", "voices.test", "voices.cancel":
		// The person's voices: only the person, in the shell UI or
		// Settings, lists the catalog, adds, imports, removes, tests a
		// voice or starts a download; an agent reads only whether answers
		// are spoken (voice.status).
		if err := ss.requirePerson(); err != nil {
			_, _ = c.Audit.Append(actNotUI, "refuse", ss.actor(), req.Op+" refused: not the shell UI", map[string]any{"pid": ss.pid})
			return nil, err
		}
		// Adding (a consent to download), importing and removing change
		// the person's voices: not right after agent input.
		if req.Op == "voices.add" || req.Op == "voices.import" || req.Op == "voices.remove" {
			if err := c.refuseAfterInput(req.Op); err != nil {
				return nil, err
			}
		}
		res, err := c.voicesOp(ctx, req.Op, req.Args, ss.actor())
		if err == nil && ss.role == RoleSettings && req.Op == "voices.add" {
			// Where the approval gate asks, Settings cannot approve: it
			// asks the shell (settings.confirm), for this request only.
			if m, ok := res.(map[string]any); ok {
				if gi, ok := m["gate"].(*GateInfo); ok && gi != nil && gi.Decision == "asked" {
					c.noteSettingsGate(gi.ID, i18n.G("Download the voice %s for you", fmt.Sprint(m["key"])))
				}
			}
		}
		return res, err
	case "grants":
		// Agents: the kinds and how long they last, not what they name.
		return ss.grantsFor(), nil
	case "grant.revoke":
		// Taking power away needs no confirmation, but only the person.
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		if c.Skills == nil {
			return 0, nil
		}
		var a struct {
			ID string `json:"id"`
		}
		_ = decode(req.Args, &a)
		n := c.Skills.Store.Revoke(a.ID)
		_, _ = c.Audit.Append(actGrant, "apply", "ui", fmt.Sprintf("revoked %d grants", n), map[string]any{"id": a.ID})
		return n, nil
	case "settings.launch":
		// Settings on a page, from the shell UI (a panel or quick settings
		// button, a key binding, a notification, ipc): the running
		// Settings program goes to it, else it starts (settingsapp.go).
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		var a struct {
			Page string `json:"page"`
		}
		_ = decode(req.Args, &a)
		if err := c.OpenSettings(ctx, a.Page); err != nil {
			return nil, err
		}
		return map[string]any{"open": true}, nil
	case "settings.close":
		// The Super+comma toggle while Settings is open.
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		c.CloseSettings()
		return map[string]any{"open": false}, nil
	case "settings.focus":
		if ss.role != RoleSettings {
			return nil, errors.New("only Settings may do this")
		}
		c.focusSettings(ctx)
		return nil, nil
	case "settings.confirm":
		// What Settings cannot confirm itself: the person confirms it on
		// the shell UI's sheet, the shell UI runs it, the result comes back.
		if ss.role != RoleSettings {
			return nil, errors.New("only Settings may do this")
		}
		var a struct {
			Kind string `json:"kind"`
			ID   string `json:"id"`
			Code string `json:"code"`
		}
		if err := decode(req.Args, &a); err != nil {
			return nil, err
		}
		// The connection's context: the wait ends when Settings goes away.
		cctx := ss.ctx
		if cctx == nil {
			cctx = ctx // a session made without a socket (tests)
		}
		return c.settingsConfirm(cctx, a.Kind, a.ID, a.Code)
	case "settings.confirmed":
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		var a struct {
			ID      string         `json:"id"`
			Approve bool           `json:"approve"`
			Result  map[string]any `json:"result"`
			// Applying: confirmed, the shell UI starts applying it now;
			// the result follows.
			Applying bool `json:"applying"`
		}
		if err := decode(req.Args, &a); err != nil {
			return nil, err
		}
		return nil, c.settingsAnswered(a.ID, a.Approve, a.Applying, a.Result)
	case "settings.relay":
		// Settings tells the shell UI: it records a key shortcut (the
		// shell's key bindings then tell it the key), or the restart into
		// staged updates (the shell's power menu countdown).
		if ss.role != RoleSettings {
			return nil, errors.New("only Settings may do this")
		}
		var a struct {
			Kind string `json:"kind"`
			On   bool   `json:"on"`
			Page string `json:"page"`
		}
		_ = decode(req.Args, &a)
		switch a.Kind {
		case "page":
			return nil, c.settingsPage(a.Page)
		case "recorder":
			c.settingsRecorder(a.On)
		case "power-update":
			c.Broadcast("ui", map[string]any{"open": "power-update"})
		case "power-restart":
			// Restart now (a rollback waits for it): the power menu's own
			// restart confirmation, focused on Cancel.
			c.Broadcast("ui", map[string]any{"open": "power-restart"})
		default:
			return nil, errors.New("unknown relay")
		}
		return nil, nil
	case "ui.relay":
		// The shell UI tells Settings the key a binding saw while Settings
		// records a shortcut.
		if err := ss.requireUI(); err != nil {
			return nil, err
		}
		var a struct {
			Kind string `json:"kind"`
			Key  string `json:"key"`
		}
		_ = decode(req.Args, &a)
		if a.Kind != "recorded" || !oneOf(a.Key, "region", "display", "window", "grid", "dock", "touchpad") {
			return nil, errors.New("unknown relay")
		}
		c.sendSettings("settings-recorded", map[string]any{"key": a.Key})
		return nil, nil
	case "audit.verify":
		n, err := audit.Verify(c.Audit.Path())
		if err != nil {
			return map[string]any{"ok": false, "records": n, "error": err.Error()}, nil
		}
		return map[string]any{"ok": true, "records": n}, nil
	}
	if strings.HasPrefix(req.Op, "shot.") || strings.HasPrefix(req.Op, "shortcuts.") {
		// The screenshot tool and the key shortcuts (screenshot.go).
		return ss.shotOp(ctx, req)
	}
	log.Printf("unknown op %q from %s", req.Op, ss.actor())
	return nil, fmt.Errorf("unknown op %q", req.Op)
}

var (
	uiCatOnce sync.Once
	uiCat     map[string][]string
)

// uiCatalog is the translation catalog of the session's language for the
// shell UI (nil for English).
func uiCatalog() map[string][]string {
	uiCatOnce.Do(func() { uiCat = i18n.Catalog(i18n.LocaleName(i18n.SessionTag())) })
	return uiCat
}

func grantsOf(c *Core) any {
	if c.Skills == nil {
		return []any{}
	}
	return c.Skills.Store.Active("")
}

// modelsFor is the model downloads' state for the shell UI, nothing for
// agents.
func (ss *session) modelsFor() any {
	if !ss.person() {
		return nil
	}
	return modelsOf(ss.s.Core)
}

func modelsOf(c *Core) any {
	if c.Models == nil {
		return nil
	}
	return c.Models.Snapshot()
}

// modelsOp serves the UI's model download requests (shell UI only).
func (c *Core) modelsOp(ctx context.Context, op string, raw json.RawMessage) (any, error) {
	return c.modelsOpAs(ctx, op, raw, "ui")
}

// modelsOpAs is modelsOp for the person's program by (ui or settings),
// named in the records.
func (c *Core) modelsOpAs(ctx context.Context, op string, raw json.RawMessage, by string) (any, error) {
	if c.Models == nil {
		return nil, errors.New("model downloads are not available")
	}
	var a struct {
		ID     string `json:"id"`
		Kind   string `json:"kind"`
		Target string `json:"target"`
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	switch op {
	case "models":
		return c.Models.Snapshot(), nil
	case "models.list":
		return c.ModelsList(ctx), nil
	case "models.download":
		// An offer the person accepted (the voice card, the model card),
		// or a model chosen in Settings. Where the approval gate decides
		// model downloads, the Download is the person's decision there.
		if c.gateMode("models") == gateEnforce {
			return c.modelsDownloadViaGate(ctx, a.ID, a.Kind, a.Target)
		}
		var j models.Job
		var err error
		if a.ID != "" {
			j, err = c.AcceptOffer(a.ID)
		} else {
			j, err = c.StartDownload(ctx, a.Kind, a.Target)
		}
		if err == nil {
			c.modelsObserve(j.Kind, j.Target, j.Purpose)
		}
		return j, err
	case "models.dismiss":
		c.DismissOffer(a.ID)
		return nil, nil
	case "models.retry":
		return c.Models.Retry(a.ID)
	case "models.cancel":
		c.CloseDownload(a.ID)
		return nil, nil
	case "models.remove":
		err := c.Models.Remove(ctx, a.Kind, a.Target)
		data := map[string]any{"kind": a.Kind, "what": a.Target}
		if err != nil {
			data["error"] = err.Error()
			_, _ = c.Audit.Append(actModels, "refuse", by, "model not removed: "+a.Kind+" "+a.Target, data)
			return nil, err
		}
		_, _ = c.Audit.Append(actModels, "apply", by, "model removed: "+a.Kind+" "+a.Target, data)
		c.Ledger.Append("model.remove.consent", "allowed", "", data)
		if a.Kind == "llm" && !models.HasLLMModel() {
			c.reloadLocalModel()
		}
		c.Broadcast("voice-settings", c.VoiceSettings(ctx))
		return c.ModelsList(ctx), nil
	}
	return nil, fmt.Errorf("unknown op %q", op)
}
