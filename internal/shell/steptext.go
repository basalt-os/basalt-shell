package shell

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The words of a confirmation sheet. A step's text is the shell's own,
// built from typed values; what other programs wrote into it (an agent's
// notification text, an app's window title or name) could otherwise
// imitate the sheet: a line break or a bidirectional override renders
// fake steps ("7. Delete..."), a zero-width character hides a difference.
// So:
//   - an agent's own text (the arguments it sends) is refused when it holds
//     control, line, bidirectional or zero-width characters, and is shown
//     apart from the step, quoted, on one line (StepInfo.Quote);
//   - text the shell takes from the desktop (window titles, app ids, app
//     names) is cleaned and cut short where a label holds it (shownText);
//   - every step, as built, is checked again (checkSteps).

// badRune reports a character that may not appear in a sheet's text:
// control characters (tab and line breaks included), line and paragraph
// separators, and format characters (bidirectional marks and overrides,
// zero-width spaces and joiners, the byte order mark).
func badRune(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.In(r, unicode.Zl, unicode.Zp)
}

// textRefused says why an agent's text may not be shown on a sheet, or "".
func textRefused(what, s string, max int) string {
	if !utf8.ValidString(s) {
		return what + " is not valid UTF-8"
	}
	if utf8.RuneCountInString(s) > max {
		return fmt.Sprintf("%s is longer than %d characters", what, max)
	}
	for _, r := range s {
		if badRune(r) {
			return fmt.Sprintf("%s holds a control, line break, bidirectional or zero-width character (%U)", what, r)
		}
	}
	return ""
}

// shownText is text from the desktop as a label shows it: characters that
// could fake the sheet's layout become U+FFFD, and it is cut to max
// characters.
func shownText(s string, max int) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n == max {
			b.WriteString("…")
			break
		}
		if badRune(r) {
			r = '�'
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// StepInfo is what the sheet shows with one step besides its words: an
// agent's own text, quoted apart from the shell's (a notification's
// summary, the start of its body), and whether the step closes or
// discards something.
type StepInfo struct {
	Quote       string `json:"quote,omitempty"`
	Detail      string `json:"detail,omitempty"`
	Destructive bool   `json:"destructive,omitempty"`
}

// checkSteps refuses a plan whose shown words hold a character that could
// fake the sheet (a last check: the labels are cleaned, agents' texts
// refused, before).
func checkSteps(steps []string, info []StepInfo) error {
	for i, s := range steps {
		if why := textRefused(fmt.Sprintf("step %d", i+1), s, 400); why != "" {
			return fmt.Errorf("%s", why)
		}
	}
	for i, in := range info {
		for _, s := range []string{in.Quote, in.Detail} {
			if why := textRefused(fmt.Sprintf("the text of step %d", i+1), s, 400); why != "" {
				return fmt.Errorf("%s", why)
			}
		}
	}
	return nil
}
