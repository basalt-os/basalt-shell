package netman

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/basalt-os/basalt-shell/internal/userunit"
)

// VPN plugins name their authentication dialog in their .name file
// (/usr/lib/NetworkManager/VPN/nm-openvpn-service.name, [GNOME]
// auth-dialog=). Desktops run it to learn which secrets a connection
// needs and what to call them. With --external-ui-mode the dialog shows
// nothing itself: it reads the connection's data and the secrets known
// so far on its standard input, looks up what the person saved in the
// keyring, and prints a description of what to ask (a key file), which
// the shell turns into its own dialog. GNOME Shell does the same.

// PluginDirs are where VPN plugins are described.
var PluginDirs = []string{"/usr/lib/NetworkManager/VPN", "/etc/NetworkManager/VPN"}

// Plugin is a VPN plugin's description.
type Plugin struct {
	Name         string
	Service      string
	AuthDialog   string
	ExternalUI   bool
	SupportHints bool
}

// parseKeyFile reads an INI-like key file: group -> key -> value.
func parseKeyFile(b []byte) map[string]map[string]string {
	out := map[string]map[string]string{}
	group := ""
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" || l[0] == '#' || l[0] == ';' {
			continue
		}
		if l[0] == '[' && l[len(l)-1] == ']' {
			group = l[1 : len(l)-1]
			if out[group] == nil {
				out[group] = map[string]string{}
			}
			continue
		}
		k, v, ok := strings.Cut(l, "=")
		if !ok || group == "" {
			continue
		}
		out[group][strings.TrimSpace(k)] = unescapeKeyFile(strings.TrimSpace(v))
	}
	return out
}

// unescapeKeyFile undoes GKeyFile's escapes (\s \n \t \r \\).
func unescapeKeyFile(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 's':
				b.WriteByte(' ')
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			default:
				b.WriteByte(s[i])
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// FindPlugin finds the plugin of a service type.
func FindPlugin(service string) (Plugin, bool) {
	for _, dir := range PluginDirs {
		files, _ := filepath.Glob(filepath.Join(dir, "*.name"))
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil || len(b) > 64<<10 {
				continue
			}
			kf := parseKeyFile(b)
			vc := kf["VPN Connection"]
			if vc == nil || vc["service"] != service {
				continue
			}
			g := kf["GNOME"]
			p := Plugin{Name: vc["name"], Service: service}
			if g != nil {
				p.AuthDialog = g["auth-dialog"]
				p.ExternalUI = g["supports-external-ui-mode"] == "true"
				p.SupportHints = g["supports-hints"] == "true"
			}
			return p, true
		}
	}
	return Plugin{}, false
}

// trustedProgram checks that a program the agent would hand secrets to is
// an absolute path in the system's program directories, owned by root and
// writable by nobody else, as are its directories.
func trustedProgram(p string) error {
	if !filepath.IsAbs(p) || filepath.Clean(p) != p {
		return errors.New("not an absolute path")
	}
	ok := false
	for _, dir := range []string{"/usr/libexec/", "/usr/lib/", "/usr/lib64/", "/usr/bin/"} {
		if strings.HasPrefix(p, dir) {
			ok = true
		}
	}
	if !ok {
		return errors.New("not in a system directory")
	}
	for q := p; q != "/"; q = filepath.Dir(q) {
		fi, err := os.Stat(q)
		if err != nil {
			return err
		}
		st, _ := fi.Sys().(*syscall.Stat_t)
		if st == nil || st.Uid != 0 || fi.Mode().Perm()&0o022 != 0 {
			return errors.New(q + " is not owned by root, or others can write it")
		}
	}
	return nil
}

// DialogField is one value the auth dialog describes.
type DialogField struct {
	Key       string
	Label     string
	Value     string
	Secret    bool
	ShouldAsk bool
}

// DialogUI is what the auth dialog asks for.
type DialogUI struct {
	Title       string
	Description string
	Fields      []DialogField
}

// parseDialogUI reads the dialog's key file. Groups other than
// [VPN Plugin UI] are the values, in the order they appear.
func parseDialogUI(out []byte) (DialogUI, error) {
	var ui DialogUI
	kf := parseKeyFile(out)
	head := kf["VPN Plugin UI"]
	if head == nil {
		return ui, errors.New("the VPN plugin's dialog gave no description")
	}
	ui.Title, ui.Description = head["Title"], head["Description"]
	// Group order as in the output.
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	seen := map[string]bool{}
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if len(l) < 2 || l[0] != '[' || l[len(l)-1] != ']' {
			continue
		}
		g := l[1 : len(l)-1]
		if g == "VPN Plugin UI" || seen[g] || !validSecretKey(g) {
			continue
		}
		seen[g] = true
		e := kf[g]
		ui.Fields = append(ui.Fields, DialogField{Key: g, Label: e["Label"], Value: e["Value"],
			Secret: e["IsSecret"] == "true", ShouldAsk: e["ShouldAsk"] == "true"})
	}
	return ui, nil
}

// validSecretKey: the name of a VPN secret (vpn.secrets keys are short
// identifiers like "password", "cert-pass", "challenge-response").
func validSecretKey(k string) bool {
	if k == "" || len(k) > 64 {
		return false
	}
	for _, r := range k {
		if !(r == '-' || r == '_' || r == '.' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}

// dialogInput is what the dialog reads on its standard input: the
// connection's data, the secrets known so far, then DONE.
func dialogInput(data, secrets map[string]string) []byte {
	var b bytes.Buffer
	line := func(k, v string) {
		// Values are one line each: a newline would end the value early.
		b.WriteString(k + "=" + strings.NewReplacer("\n", " ", "\r", " ").Replace(v) + "\n")
	}
	for _, k := range sortedNames(data) {
		line("DATA_KEY", k)
		line("DATA_VAL", data[k])
		b.WriteString("\n")
	}
	for _, k := range sortedNames(secrets) {
		line("SECRET_KEY", k)
		line("SECRET_VAL", secrets[k])
		b.WriteString("\n")
	}
	b.WriteString("DONE\n\n")
	return b.Bytes()
}

func sortedNames(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// DialogRunner runs an auth dialog: argv, the input; it returns what the
// dialog printed. Tests replace it.
type DialogRunner func(ctx context.Context, argv []string, input []byte) ([]byte, error)

// useUserUnit says whether dialogs run as units of the user manager
// (tests replace it).
var useUserUnit = userunit.Available

// dialogCommand is the dialog with exactly env as its environment. The
// dialog is a VPN plugin's program reading the connection's data, so it
// runs as a transient service of the user manager, in the person's own
// SELinux domain, not as a child of the daemon in basalt_shell_t (the
// domain the approval gate trusts as a relay); its standard input, output
// and error are still the daemon's pipes (systemd-run --pipe), so the
// secrets go over standard input as before and never on a command line.
// Without a user manager it runs as a child, as before.
func dialogCommand(ctx context.Context, argv, env []string) *exec.Cmd {
	if useUserUnit() {
		full := userunit.Argv(userunit.Spec{Name: "vpn-auth-dialog", Description: "VPN authentication dialog for the Basalt shell",
			Env: env, MaxSeconds: 90}, argv)
		return exec.CommandContext(ctx, full[0], full[1:]...)
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = env
	return cmd
}

// RunDialog runs the dialog with a small environment: the session bus
// (the dialog reads the keyring), the language, no display (in external
// UI mode it must not open a window of its own). Its standard error is
// dropped: it can echo what it was given. After it prints its
// description it waits for QUIT.
func RunDialog(ctx context.Context, argv []string, input []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	env := []string{"PATH=/usr/bin:/bin"}
	for _, k := range []string{"HOME", "LANG", "LC_ALL", "LC_MESSAGES", "LANGUAGE", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	cmd := dialogCommand(ctx, argv, env)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out := &limitedWriter{n: 256 << 10}
	cmd.Stdout = out
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	_, _ = stdin.Write(input)
	// The dialog prints its description, then waits for QUIT: once it has
	// printed (or after 10 seconds), say QUIT and wait for it to end.
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	start := time.Now()
	sentQuit := false
	for {
		select {
		case err := <-done:
			b := out.Bytes()
			if err != nil && len(b) == 0 {
				return nil, err
			}
			return b, nil
		case <-tick.C:
			if !sentQuit && (bytes.Contains(out.Bytes(), []byte("[VPN Plugin UI]")) && time.Since(start) > 300*time.Millisecond || time.Since(start) > 10*time.Second) {
				_, _ = stdin.Write([]byte("QUIT\n\n"))
				_ = stdin.Close()
				sentQuit = true
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// limitedWriter collects a child's output, at most n bytes, safe to read
// while the child writes.
type limitedWriter struct {
	mu sync.Mutex
	b  bytes.Buffer
	n  int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.b.Len()+len(p) > l.n {
		return 0, errors.New("too much output")
	}
	return l.b.Write(p)
}

// Bytes is a copy of what was written so far.
func (l *limitedWriter) Bytes() []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]byte(nil), l.b.Bytes()...)
}
