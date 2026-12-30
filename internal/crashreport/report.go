package crashreport

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/basalt-os/basalt-shell/internal/host"
)

// Env is what the report says about the computer: versions and driver
// names, never a model, serial or name.
type Env struct {
	Packages   []string // "swayfx 0.6-1.fc44", installed now
	Kernel     string
	Compositor string   // "swayfx 0.6"
	GPUDrivers []string // "nvidia 595.71.05 (open kernel module)", "i915"
	Outputs    []float64
}

// Labels: the report's name of each component.
var Labels = map[string]string{
	Compositor: "the compositor",
	ShellUI:    "the shell UI",
	Settings:   "Settings",
	Daemon:     "the shell daemon",
	Voice:      "the voice service",
	Greeter:    "the login screen",
}

// PackagesFor are the packages whose versions a report of a component
// lists.
func PackagesFor(g *Group) []string {
	switch g.Component {
	case Compositor:
		if g.Program == "niri" {
			return []string{"niri", "basalt-shell"}
		}
		return []string{"swayfx", "sway", "scenefx", "wlroots", "mesa-dri-drivers", "basalt-shell"}
	case ShellUI, Settings, Greeter:
		return []string{"quickshell", "qt6-qtbase", "qt6-qtdeclarative", "basalt-shell"}
	default:
		return []string{"basalt-shell"}
	}
}

// The machine's files and the rpm program a report reads (tests point
// them at their own).
var (
	RPM           = "rpm"
	DRMClass      = "/sys/class/drm"
	ModuleDir     = "/sys/module"
	NvidiaVersion = "/proc/driver/nvidia/version"
	KernelRelease = "/proc/sys/kernel/osrelease"
)

// RPMVersions asks rpm for the installed versions ("name version-release";
// packages that are not installed are left out).
func RPMVersions(ctx context.Context, names []string) []string {
	var out []string
	for _, n := range names {
		b, err := host.CommandContext(ctx, RPM, "-q", "--qf", "%{NAME} %{VERSION}-%{RELEASE}\n", n).Output()
		if err != nil {
			continue
		}
		if l := strings.TrimSpace(string(b)); l != "" {
			out = append(out, strings.Split(l, "\n")[0])
		}
	}
	return out
}

// Kernel is the running kernel's release.
func Kernel() string {
	b, _ := os.ReadFile(KernelRelease)
	return strings.TrimSpace(string(b))
}

// GPUDrivers names the kernel drivers of the display devices, with the
// module's version when it has one (NVIDIA's says whether it is the open
// kernel module).
func GPUDrivers() []string {
	seen := map[string]bool{}
	var out []string
	cards, _ := filepath.Glob(filepath.Join(DRMClass, "card[0-9]*"))
	for _, c := range cards {
		if strings.Contains(filepath.Base(c), "-") {
			continue // a connector, not a device
		}
		t, err := os.Readlink(filepath.Join(c, "device", "driver"))
		if err != nil {
			continue
		}
		name := filepath.Base(t)
		if seen[name] {
			continue
		}
		seen[name] = true
		d := name
		if v, err := os.ReadFile(filepath.Join(ModuleDir, name, "version")); err == nil {
			d += " " + strings.TrimSpace(string(v))
		}
		if name == "nvidia" {
			if b, err := os.ReadFile(NvidiaVersion); err == nil && strings.Contains(string(b), "Open Kernel Module") {
				d += " (open kernel module)"
			}
		}
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

// Kept log lines: the shapes that carry no names. QML warnings with their
// source location, Qt's platform messages, the daemon's lines about the
// compositor and its own errors. Everything else is left out (and
// counted), whatever it says: a log line of the shell UI may name a
// window or an app.
var keepLine = []*regexp.Regexp{
	regexp.MustCompile(`@[A-Za-z0-9_]+\.qml\[\d+:-?\d+\]`),
	regexp.MustCompile(`\bqt\.qpa\.|Wayland connection broke|wl_display|Qt platform plugin|FATAL`),
	regexp.MustCompile(`basalt-shelld: compositor\b|basalt-shelld: (sway|niri)\b|basalt-shelld: listening on|basalt-shelld: compositor socket`),
	regexp.MustCompile(`basalt-voiced: (error|fatal)`),
}

// dropLine: noise that says nothing about the crash.
var dropLine = regexp.MustCompile(`Qt\.btoa\(string\)|Binding loop detected|^\s*qs:@/`)

// FilterLog keeps the last n lines of the shapes above, sanitized; the
// second value is how many lines were left out.
func FilterLog(lines []string, z Sanitizer, n int) ([]string, int) {
	var kept []string
	left := 0
	for _, l := range lines {
		l = strings.TrimSpace(stripANSI(l))
		if l == "" || dropLine.MatchString(l) {
			continue
		}
		ok := false
		for _, re := range keepLine {
			if re.MatchString(l) {
				ok = true
				break
			}
		}
		if !ok {
			left++
			continue
		}
		kept = append(kept, z.Clean(l))
	}
	if len(kept) > n {
		left += len(kept) - n
		kept = kept[len(kept)-n:]
	}
	return kept, left
}

var reANSI = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func stripANSI(s string) string { return reANSI.ReplaceAllString(s, "") }

// Title is the issue's title.
func Title(g *Group) string {
	top := ""
	for _, f := range g.Frames {
		if f.Func != "" {
			top = " in " + f.Func
			break
		}
	}
	prog := g.Program
	if g.Package != "" {
		prog = g.Package
	}
	return fmt.Sprintf("Crash: %s (%s) %s%s", Labels[g.Component], prog, g.Signal, top)
}

// Text is the whole report, exactly what would be sent: plain text, every
// line sanitized. logs are the component's last log lines (FilterLog
// keeps the safe ones).
func Text(g *Group, env Env, logs []string, z Sanitizer, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	w("Basalt desktop crash report")
	w("")
	prog := g.Program
	if g.Package != "" {
		prog = g.Package
	}
	w("Component: %s (%s)", Labels[g.Component], prog)
	w("Signal: %s", g.Signal)
	w("Signature: %s", g.Signature)
	var times []string
	for _, t := range g.Times {
		times = append(times, t.In(loc).Format("2006-01-02 15:04:05 -07:00"))
	}
	w("Times: %d (%s)", g.Count(), strings.Join(times, ", "))
	if len(g.Versions) > 0 {
		w("Package at the time: %s %s", prog, strings.Join(g.Versions, ", "))
	}
	if len(g.After) > 0 {
		var after []string
		keys := make([]string, 0, len(g.After))
		for k := range g.After {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			after = append(after, fmt.Sprintf("%s %d times", Labels[k], g.After[k]))
		}
		w("Right after it, without a display: %s", strings.Join(after, ", "))
	}
	w("")
	w("System")
	for _, p := range env.Packages {
		w("  %s", p)
	}
	if env.Kernel != "" {
		w("  kernel %s", env.Kernel)
	}
	if env.Compositor != "" {
		w("  compositor %s", env.Compositor)
	}
	if len(env.GPUDrivers) > 0 {
		w("  GPU drivers: %s", strings.Join(env.GPUDrivers, ", "))
	}
	if len(env.Outputs) > 0 {
		var sc []string
		for _, s := range env.Outputs {
			sc = append(sc, strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.3f", s), "0"), "."))
		}
		w("  outputs: %d, scales %s", len(env.Outputs), strings.Join(sc, ", "))
	}
	w("")
	if len(g.Frames) > 0 {
		w("Stack trace of the crashing thread (%s)", g.Source)
		for i, f := range g.Frames {
			w("#%-2d %s", i, f.String())
		}
	} else {
		w("No stack trace (source: %s).", g.Source)
	}
	if len(logs) > 0 {
		kept, left := FilterLog(logs, z, 12)
		if len(kept) > 0 || left > 0 {
			w("")
			w("Last log lines of this component (filtered)")
			for _, l := range kept {
				w("  %s", l)
			}
			if left == 1 {
				w("  (1 other line left out)")
			} else if left > 1 {
				w("  (%d other lines left out)", left)
			}
		}
	}
	return z.Clean(b.String())
}

// MaxURL is the longest issue link the browser is given: GitHub refuses
// longer request lines, and a body too long for it is shortened (the full
// text goes to the clipboard and the saved copy).
const MaxURL = 8000

// shortened is the note that ends a body cut to fit in the link.
const shortened = "\n[The report was shortened to fit in a link. The full text is on the clipboard: paste it here in place of this line.]\n"

// IssueURL is the link of a new issue in repo with title and body,
// within max bytes; true when the body had to be shortened. Lines are
// dropped from the end, never cut in the middle.
func IssueURL(repo, title, body string, max int) (string, bool) {
	build := func(b string) string {
		v := url.Values{}
		v.Set("title", title)
		v.Set("body", b)
		return "https://github.com/" + repo + "/issues/new?" + v.Encode()
	}
	u := build(body)
	if len(u) <= max {
		return u, false
	}
	lines := strings.Split(body, "\n")
	lo, hi := 0, len(lines)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if len(build(strings.Join(lines[:mid], "\n")+shortened)) <= max {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return build(strings.Join(lines[:lo], "\n") + shortened), true
}
