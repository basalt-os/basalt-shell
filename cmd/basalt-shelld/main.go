// Command basalt-shelld is the Basalt desktop shell daemon: the single
// owner of desktop state and of every change (compositor adapter, design
// tokens, typed actions and proposals, audit log, local socket). It is
// started by the session (the compositor's config) and, with the Basalt
// SELinux policy, runs in its own domain (basalt_shell_t).
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/basalt-os/basalt-shell/internal/agentio"
	"github.com/basalt-os/basalt-shell/internal/assistant"
	"github.com/basalt-os/basalt-shell/internal/audit"
	"github.com/basalt-os/basalt-shell/internal/compdiag"
	"github.com/basalt-os/basalt-shell/internal/compositor"
	_ "github.com/basalt-os/basalt-shell/internal/compositor/fake"
	_ "github.com/basalt-os/basalt-shell/internal/compositor/niri"
	_ "github.com/basalt-os/basalt-shell/internal/compositor/sway"
	"github.com/basalt-os/basalt-shell/internal/hw"
	"github.com/basalt-os/basalt-shell/internal/intent"
	"github.com/basalt-os/basalt-shell/internal/ledger"
	"github.com/basalt-os/basalt-shell/internal/models"
	"github.com/basalt-os/basalt-shell/internal/paths"
	"github.com/basalt-os/basalt-shell/internal/shell"
	"github.com/basalt-os/basalt-shell/internal/skills"
	"github.com/basalt-os/basalt-shell/internal/theme"
	"github.com/basalt-os/basalt-shell/internal/voice"
	"github.com/basalt-os/basalt-shell/internal/voices"
)

var version = "0.2.0-dev"

func main() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("basalt-shelld: ")
	shell.Version = version
	if len(os.Args) > 1 && os.Args[1] == "version" {
		os.Stdout.WriteString("basalt-shelld " + version + "\n")
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "display-alive" {
		os.Exit(displayAlive())
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	if len(os.Args) > 1 && os.Args[1] == "translate" {
		translate(ctx, os.Args[2:])
		return
	}
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	store := theme.NewStore(paths.ThemeDirs(), filepath.Join(paths.ConfigDir(), "basalt-shell"))
	if err := store.Load(); err != nil {
		return err
	}
	for _, e := range store.LoadErrors() {
		log.Printf("theme: %s", e)
	}
	lg, err := audit.Open(paths.AuditLog())
	if err != nil {
		return err
	}
	comp := compositor.Detect()
	rep := hw.Probe()
	core := shell.New(comp, store, lg, rep, paths.ConfigDir())
	if os.Getenv("BASALT_SHELL_NO_APPS") == "1" {
		core.ApplyApps = false
	}
	core.Tools = agentio.Find()
	// The daemon's own virtual keyboard and pointer (wlroots protocols),
	// held for the whole session when there are no input devices.
	core.VirtualInput = os.Getenv("BASALT_SHELL_VIRTUAL_INPUT") != "0" && os.Getenv("WAYLAND_DISPLAY") != ""
	core.VirtualInputAlways = os.Getenv("BASALT_HEADLESS") == "1"
	if core.VirtualInput && core.VirtualInputAlways {
		if err := core.OpenVirtualInput(); err != nil {
			log.Printf("virtual input: %v", err)
		}
	}
	if b, ok := assistant.Default(); ok {
		// Administrators (wheel, as in the polkit rule) read the
		// assistant's state without a password; nobody else is asked for
		// one by a background refresh.
		b.Admin = models.InGroup("wheel")
		core.Assistant = b
	}
	core.Translator = intent.FromAssistantConfig("/etc/basalt/assistant.conf")
	if core.Translator != nil && core.Assistant != nil {
		core.Translator.Helper = core.Assistant.TranslateHelper()
	}
	// The read-only skills share the command bar's model settings (the
	// [translator] section; a remote endpoint only with allow_remote).
	if os.Getenv("BASALT_SHELL_SKILLS") != "0" {
		home, _ := os.UserHomeDir()
		core.Skills = skills.New(home, core.Translator)
		core.WireSkills()
	}
	// The person's own voice and assistant settings (language, models)
	// over the system's: ~/.config/basalt/voice-and-assistant.conf.
	core.SetLocalModel(core.Translator)
	if os.Getenv("BASALT_SHELL_VOICE") != "0" {
		core.Voice = &voice.Client{Path: voice.DefaultSocket()}
	}
	// The consented model downloads (Basalt OS package basalt-models):
	// speech models for push to talk and the assistant's local model,
	// offered when they are missing, never downloaded without consent.
	if os.Getenv("BASALT_SHELL_MODELS") != "0" {
		core.Models = models.New()
		core.WireModels()
	}
	// The person's own voices (Settings, Voice): catalog downloads into
	// their data directory, by basalt-voice-get after their confirmation.
	if os.Getenv("BASALT_SHELL_VOICE") != "0" {
		// Labs and tests may point at another catalog snapshot.
		if d := os.Getenv("BASALT_VOICE_CATALOG_DIR"); d != "" {
			voices.CatalogDir = d
		}
		core.WireVoices()
	}
	// The audit trail the shell cannot rewrite (ADR 0010), when installed.
	if os.Getenv("BASALT_SHELL_LEDGER") != "0" {
		core.Ledger = ledger.New(os.Getenv("BASALT_LEDGER_SOCKET"))
	}
	ui := shell.DetectUICheck(os.Getenv("BASALT_SHELL_UI_CHECK"))
	if os.Getenv("BASALT_SHELL_INSECURE_UI") == "1" {
		ui = shell.DetectUICheck(shell.UICheckInsecure)
	}
	log.Printf("compositor %s %s; hardware weak=%v %v; translator=%v; assistant=%v; ui check=%s %s; agent io=%v",
		comp.Name(), comp.Version(ctx), rep.Weak, rep.Reasons, core.Translator != nil, core.Assistant != nil, ui.Mode, ui.Reason, core.AgentIO())
	core.RecordStart("basalt-shell "+version+" on "+comp.Name(),
		map[string]any{"hardware": rep, "ui_check": ui, "agent_io": core.AgentIO()})
	core.Refresh(ctx)
	core.ApplyTheme(ctx)
	// The person's keyboard (Settings, Keyboard) over the system's.
	core.ApplyKeyboard(ctx)
	// The person's mouse and touchpad (Settings, Mouse and touchpad); a
	// touchpad turned off stays on when no mouse is connected.
	core.ApplyPointer(ctx)
	// The screen lock times (Settings, Screen lock) within the computer's
	// policy, and the session's idle lock (basalt-idle.service) on them.
	// A nested or headless session has no idle lock.
	core.IdleLock = os.Getenv("BASALT_HEADLESS") != "1" && os.Getenv("BASALT_NESTED") != "1"
	core.ApplyIdle(ctx)
	// The idle lock started again whenever no swayidle runs in its unit.
	go core.WatchIdle(ctx)
	// The person's key shortcuts (Settings, Keyboard, Shortcuts), and no
	// frozen screen left from a daemon that stopped during a screenshot.
	core.ApplyShortcuts(ctx)
	core.CleanShots()
	// No window grid key mode left from a daemon that stopped (a restart,
	// a crash) during a sequence: sway would keep every other key binding
	// off until Super or Escape is pressed again.
	core.EndStaleGridKeys(ctx)
	// The person's displays (Settings, Displays), or readable default
	// scales for monitors never configured; an administrator's kept
	// layouts are also copied for the login screen.
	core.GreeterCopy = os.Getenv("BASALT_SHELL_GREETER_COPY") != "0"
	core.VocabularyApps = true
	core.ApplyDisplays(ctx)
	go core.Watch(ctx)
	go core.WatchVoice(ctx)
	if os.Getenv("BASALT_SHELL_NETWORK") != "0" {
		// NetworkManager's state for the panel and Settings, Network;
		// in a session with a person, also the secret agent that asks
		// for VPN and Wi-Fi passwords in the shell.
		go core.WatchNetwork(ctx, os.Getenv("BASALT_HEADLESS") != "1")
	}
	if os.Getenv("BASALT_SHELL_BLUETOOTH") != "0" {
		// BlueZ's state for the panel and Settings, Bluetooth; in a
		// session with a person, also the pairing agent that asks every
		// pairing question in the shell.
		// A headless session has no person to ask; the lab's headless
		// session asks for the agent (BASALT_SHELL_BLUETOOTH_AGENT=1).
		go core.WatchBluetooth(ctx, os.Getenv("BASALT_HEADLESS") != "1" || os.Getenv("BASALT_SHELL_BLUETOOTH_AGENT") == "1")
	}
	go core.WatchUpdate(ctx)
	if os.Getenv("BASALT_HEADLESS") != "1" {
		// Additional drivers: tell the person when the NVIDIA driver fell
		// back to nouveau, or a kernel waits for its module.
		go core.WatchDrivers(ctx)
	}
	if os.Getenv("BASALT_HEADLESS") != "1" && os.Getenv("BASALT_NESTED") != "1" {
		// The login screen of the next start, when it is not Basalt's
		// (basalt fallback gnome): told once, and in Settings, About.
		go core.WatchFallback(ctx)
	}
	// The assistant's pending list for the Activity list and Settings:
	// watched when the assistant publishes it, else looked at rarely.
	go core.WatchAssistant(ctx)
	// Problem reports: crashes of the desktop's parts since the last look
	// (the previous session's compositor crash included), one notice per
	// problem. Not in a headless session (nobody to ask) unless the lab
	// asks for it (BASALT_SHELL_CRASH_NOTICE=1).
	if v := os.Getenv("BASALT_SHELL_CRASH_NOTICE"); v == "1" || (v != "0" && os.Getenv("BASALT_HEADLESS") != "1") {
		go core.WatchCrashes(ctx)
	}
	if core.Voice != nil && os.Getenv("BASALT_SHELL_DICTATION") != "0" && os.Getenv("WAYLAND_DISPLAY") != "" {
		// Dictation: the shell is the session's input method.
		go core.WatchInputMethod(ctx)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go exitWithCompositor(ctx, cancel, comp, core.LastUnlock)
	srv := &shell.Server{Core: core, Path: shell.DefaultSocket(), UI: ui}
	// The daemon of a session that just ended may still hold the socket
	// for a few seconds (it exits when its compositor is gone).
	for i := 0; i < 20; i++ {
		c, err := net.Dial("unix", srv.Path)
		if err != nil {
			break
		}
		c.Close()
		if i == 0 {
			log.Printf("waiting for the previous daemon on %s to exit", srv.Path)
		}
		time.Sleep(time.Second)
	}
	log.Printf("listening on %s", srv.Path)
	return srv.Listen(ctx)
}

// displayAlive is the user units' ExecCondition (basalt-shelld.service,
// basalt-shell-ui.service, the wlroots portal's drop-in): 0 when the
// session's Wayland display accepts a connection, 1 when there is none.
// After a compositor crash its socket file stays behind with nobody
// listening; the units are then skipped, not failed, so they do not
// restart in a loop against a dead display (each failed start of the UI
// dumped core).
func displayAlive() int {
	d := os.Getenv("WAYLAND_DISPLAY")
	if d == "" {
		log.Print("display-alive: WAYLAND_DISPLAY is not set")
		return 1
	}
	p := d
	if !filepath.IsAbs(p) {
		p = filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), d)
	}
	c, err := net.DialTimeout("unix", p, 2*time.Second)
	if err != nil {
		log.Printf("display-alive: %s does not answer: the session's compositor is gone", d)
		return 1
	}
	c.Close()
	return 0
}

// exitWithCompositor stops the daemon when its compositor is gone (a
// session ended by the greeter does not always signal the processes the
// compositor started), so the next session gets a fresh daemon. Before it
// exits it writes one diagnostic record to the journal (hangRecord): a
// compositor that stopped answering leaves no log of its own.
func exitWithCompositor(ctx context.Context, cancel context.CancelFunc, comp compositor.Adapter, lastUnlock func() time.Time) {
	sock := os.Getenv("SWAYSOCK")
	if sock == "" {
		sock = os.Getenv("NIRI_SOCKET")
	}
	if sock == "" || comp.Name() == "none" || comp.Name() == "fake" {
		return
	}
	missing := 0
	// The compositor's process, from the first connection that answers
	// (the peer of the socket), and the first failed dial of a run.
	var peer compdiag.Ident
	var firstFail time.Time
	var lastErr error
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		// A socket file can outlive a compositor that was killed: try to
		// connect.
		if c, err := net.DialTimeout("unix", sock, time.Second); err != nil {
			if missing == 0 {
				firstFail = time.Now()
			}
			missing++
			lastErr = err
		} else {
			if peer.PID == 0 {
				if id, ok := compdiag.PeerIdent(c); ok {
					peer = id
				}
			}
			c.Close()
			missing = 0
		}
		if missing >= 3 {
			log.Print(hangRecord(sock, peer, lastErr, firstFail, lastUnlock))
			log.Printf("compositor socket %s is gone: exiting", sock)
			cancel()
			return
		}
	}
}

// hangRecord describes the compositor that stopped answering: read only,
// from /proc and the session's runtime files; it never signals anything.
func hangRecord(sock string, peer compdiag.Ident, dialErr error, firstFail time.Time, lastUnlock func() time.Time) string {
	now := time.Now()
	r := compdiag.Record{Socket: sock, DialErr: dialErr, Idle: compdiag.ReadIdle(compdiag.IdleStatePath(), now)}
	if _, err := os.Stat(sock); err == nil {
		r.SocketExists = true
	}
	id := peer
	if id.PID == 0 {
		var ok bool
		if id, ok = compdiag.SocketIdent(sock); !ok {
			// No process of this user with the PID of the socket's name:
			// gone, as far as that name tells.
			if pid, named := compdiag.PIDFromSocket(sock, os.Getuid()); named {
				if _, err := compdiag.ReadStat(pid); err != nil {
					id = compdiag.Ident{PID: pid, Source: "socket name"}
				}
			}
		}
	}
	if id.PID != 0 {
		r.Known = true
		r.Process = compdiag.Snapshot(id)
	}
	if lastUnlock != nil {
		if u := lastUnlock(); !u.IsZero() {
			r.SinceUnlock = now.Sub(u)
		}
	}
	if !firstFail.IsZero() {
		r.SinceFirstFail = now.Sub(firstFail)
	}
	return r.String()
}

// translate runs the command bar's understanding on each line of stdin
// (or the arguments) and prints one JSON result per request, without
// proposing anything: for measuring a model (basalt-shelld translate < requests.txt).
func translate(ctx context.Context, args []string) {
	store := theme.NewStore(paths.ThemeDirs(), filepath.Join(paths.ConfigDir(), "basalt-shell"))
	if err := store.Load(); err != nil {
		log.Fatal(err)
	}
	tok, err := store.Resolve(store.Settings(), false)
	if err != nil {
		log.Fatal(err)
	}
	ictx := intent.Context{Tokens: tok, Themes: store.Themes()}
	m := intent.FromAssistantConfig("/etc/basalt/assistant.conf")
	if m != nil {
		if b, ok := assistant.Default(); ok {
			m.Helper = b.TranslateHelper()
		}
	}
	reqs := args
	if len(reqs) == 0 {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			if t := strings.TrimSpace(sc.Text()); t != "" && !strings.HasPrefix(t, "#") {
				reqs = append(reqs, t)
			}
		}
	}
	enc := json.NewEncoder(os.Stdout)
	for _, r := range reqs {
		out := map[string]any{"request": r}
		if m != nil {
			res, err := m.Translate(ctx, r, ictx)
			if err != nil {
				out["error"] = err.Error()
			}
			var calls []string
			for _, c := range res.Calls {
				calls = append(calls, fmt.Sprintf("%s %v", c.Action, c.Args))
			}
			out["model"], out["calls"], out["ask_system"], out["clarify"], out["none"] = res.Model, calls, res.AskSystem, res.Clarify, res.None
		}
		rr := intent.Rules(r, ictx)
		var rc []string
		for _, c := range rr.Calls {
			rc = append(rc, fmt.Sprintf("%s %v", c.Action, c.Args))
		}
		out["rules"] = map[string]any{"calls": rc, "system": rr.System, "unknown": rr.Unknown}
		_ = enc.Encode(out)
	}
}
