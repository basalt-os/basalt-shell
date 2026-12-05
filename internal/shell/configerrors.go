package shell

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// What sway found wrong in its config when it read it (at the session's
// start, on a reload). sway hands its report to its swaynag_command; the
// shipped config makes that `basalt-shell-ui config-errors`, which drops
// the duplicate bindings of the person's own files and of the shell's
// managed includes (their binding wins, quietly) and passes the rest here
// through the shell UI (config.errors). The person sees a notification
// that names the file and the line, not sway's bar with "Exit sway".

// ConfigProblem is one entry of sway's report.
type ConfigProblem struct {
	Kind    string `json:"kind"` // "error" or "warning"
	File    string `json:"file"`
	Line    int    `json:"line"`
	Command string `json:"command,omitempty"`
	Message string `json:"message"`
}

// reConfigEntry finds the start of each entry: sway writes them one after
// the other with no separator ("Error on line 5 (/path) 'cmd': message").
var reConfigEntry = regexp.MustCompile(`(Error|Warning) on line (\d+) \(([^)\n]*)\) `)

// maxConfigReport bounds what the daemon reads of a report.
const maxConfigReport = 16 << 10

// ParseSwayConfigErrors reads sway's report (as sway gives it to its
// swaynag_command, with newlines between the entries or not).
func ParseSwayConfigErrors(text string) []ConfigProblem {
	if len(text) > maxConfigReport {
		text = text[:maxConfigReport]
	}
	idx := reConfigEntry.FindAllStringSubmatchIndex(text, -1)
	var out []ConfigProblem
	for i, m := range idx {
		end := len(text)
		if i+1 < len(idx) {
			end = idx[i+1][0]
		}
		p := ConfigProblem{Kind: strings.ToLower(text[m[2]:m[3]]), File: text[m[6]:m[7]]}
		p.Line, _ = strconv.Atoi(text[m[4]:m[5]])
		rest := strings.TrimSpace(text[m[1]:end])
		// 'command': message
		if strings.HasPrefix(rest, "'") {
			if j := strings.Index(rest, "': "); j > 0 {
				p.Command, rest = rest[1:j], rest[j+3:]
			}
		}
		p.Message = strings.TrimSpace(rest)
		out = append(out, p)
	}
	return out
}

// personConfigDirs are the includes the person's bindings live in: their
// own files and the shell's managed includes (keyboard, displays,
// shortcuts), as the shipped config names them (~/.config/basalt-shell).
func personConfigDirs(home string) []string {
	base := filepath.Join(home, ".config", "basalt-shell")
	return []string{
		filepath.Join(base, "sway.d"),
		filepath.Join(base, "shortcuts"),
		filepath.Join(base, "displays"),
		filepath.Join(base, "keyboard"),
	}
}

// QuietDuplicate reports whether a problem is only a binding of the
// person's (their own files, the managed includes) replacing one the
// config already had: the later binding wins, which is what they want,
// and sway's warning is not shown.
func QuietDuplicate(p ConfigProblem, home string) bool {
	if p.Kind != "warning" || !strings.HasPrefix(p.Message, "Overwriting binding") {
		return false
	}
	dir := filepath.Dir(filepath.Clean(p.File))
	for _, d := range personConfigDirs(home) {
		if dir == d {
			return true
		}
	}
	return false
}

// cleanConfigText keeps a report's text printable and short (it comes
// from the config files, through another process).
func cleanConfigText(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}

// homeShort writes a path under home with "~".
func homeShort(p, home string) string {
	if home != "" && strings.HasPrefix(p, home+"/") {
		return "~" + p[len(home):]
	}
	return p
}

// configHome is the home the shipped config's includes are under
// (~/.config/basalt-shell); replaced in tests.
var configHome = func() string {
	h, _ := os.UserHomeDir()
	return h
}

// configErrorsShown is how many entries the notification lists.
const configErrorsShown = 5

// ConfigErrors takes sway's report on its config (config.errors, from the
// shell UI): the duplicates of the person's bindings are dropped, the rest
// is logged and shown in a notification that names each file and line.
// It returns the problems shown.
func (c *Core) ConfigErrors(text string) ([]ConfigProblem, error) {
	all := ParseSwayConfigErrors(text)
	if len(all) == 0 && strings.TrimSpace(text) != "" {
		return nil, errors.New("not a report of sway's config errors")
	}
	home := configHome()
	var shown []ConfigProblem
	for _, p := range all {
		if QuietDuplicate(p, home) {
			continue
		}
		p.File = cleanConfigText(p.File, 200)
		p.Command = cleanConfigText(p.Command, 120)
		p.Message = cleanConfigText(p.Message, 200)
		shown = append(shown, p)
		log.Printf("sway config: %s on line %d of %s: %s", p.Kind, p.Line, p.File, p.Message)
	}
	if len(shown) == 0 {
		return nil, nil
	}
	var body []string
	for i, p := range shown {
		if i == configErrorsShown {
			more := len(shown) - configErrorsShown
			body = append(body, i18n.G("and %d more (the session's log has them all)", more))
			break
		}
		body = append(body, i18n.G("%s, line %d: %s", homeShort(p.File, home), p.Line, p.Message))
	}
	c.Broadcast("notify", map[string]any{
		"summary": i18n.N("%d line of your sway settings has a problem", "%d lines of your sway settings have problems", len(shown), len(shown)),
		"body": strings.Join(body, "\n") + "\n" + i18n.N("sway skipped that line; the rest of the session works. Fix the file, then log out and back in (or run swaymsg reload).",
			"sway skipped those lines; the rest of the session works. Fix the files, then log out and back in (or run swaymsg reload).", len(shown)),
		"urgency": "normal",
		"app":     "Basalt",
	})
	return shown, nil
}
