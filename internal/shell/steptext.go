package shell

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The words of a confirmation sheet. A step's text is the shell's own,
// built from typed values; what other programs wrote into it (an agent's
// notification text, an app's window title or name, a desktop entry's
// name) could otherwise imitate the sheet: a line break or a direction
// override renders fake steps ("7. Delete"), invisible or blank
// characters pad a name until the part that matters is cut off, stacked
// marks draw over the lines around them, a number in another script fakes
// a step's number. One classifier (sheetRune) decides for every text that
// reaches a sheet:
//   - an agent's own text (the arguments it sends) is refused when it holds
//     such characters (textRefused), and is shown apart from the step,
//     quoted, on one line (StepInfo.Quote); a quoted text may not start
//     with what looks like a step number (fakeNumber);
//   - text the shell takes from the desktop (window titles, app ids, app
//     names) is cleaned and cut short where a label holds it (shownText);
//   - every step, as built, is checked again (checkSteps).

// maxMarks is how many combining marks may follow one base character
// (enough for any script's accents and tone marks).
const maxMarks = 2

// joiner reports the zero-width joiner and non-joiner, which Persian and
// other scripts spell with and emoji sequences are built from.
func joiner(r rune) bool { return r == '‌' || r == '‍' }

// emojiPart reports a character an emoji sequence is made of.
func emojiPart(r rune) bool {
	return unicode.Is(unicode.So, r) || (r >= 0x1F000 && r <= 0x1FAFF) || (r >= 0x1F3FB && r <= 0x1F3FF) || r == 0xFE0F || r == 0x20E3
}

// blank reports characters that render as nothing or as empty space other
// than the ordinary space: fillers (Hangul fillers, the braille blank),
// spaces of other widths, and every default-ignorable code point (format
// characters, variation selectors, the other ignorables).
func blank(r rune) bool {
	switch r {
	case ' ':
		return false
	case '⠀', 'ㅤ', 'ﾠ', 'ᅟ', 'ᅠ', '឴', '឵', '᠎':
		return true
	}
	return unicode.Is(unicode.Zs, r) && r != ' ' ||
		unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Variation_Selector, r) ||
		unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r)
}

// sheetRune says why the character at i may not appear in a sheet's text,
// or "". marks is how many combining marks precede it on the same base.
func sheetRune(rs []rune, i, marks int) string {
	r := rs[i]
	prev, next := rune(0), rune(0)
	if i > 0 {
		prev = rs[i-1]
	}
	if i+1 < len(rs) {
		next = rs[i+1]
	}
	switch {
	case unicode.IsControl(r), unicode.In(r, unicode.Zl, unicode.Zp):
		return "a control or line break character"
	case joiner(r):
		// Between letters (Persian, Indic spelling) or inside an emoji.
		if (unicode.IsLetter(prev) || unicode.IsMark(prev)) && unicode.IsLetter(next) || emojiPart(prev) && emojiPart(next) {
			return ""
		}
		return "a zero-width joiner out of place"
	case r == '︎' || r == '️':
		// The text or emoji form of the symbol before it, once.
		if emojiPart(prev) && prev != '︎' && prev != '️' {
			return ""
		}
		return "a variation selector out of place"
	case blank(r):
		return "an invisible or blank character"
	case unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r):
		if i == 0 || marks >= maxMarks {
			return "too many combining marks"
		}
	}
	return ""
}

// scanText checks s with sheetRune: the first reason found, and the
// position.
func scanText(s string) (string, rune) {
	rs := []rune(s)
	marks := 0
	for i, r := range rs {
		if why := sheetRune(rs, i, marks); why != "" {
			return why, r
		}
		if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) {
			marks++
		} else {
			marks = 0
		}
	}
	return "", 0
}

// textRefused says why an agent's text may not be shown on a sheet, or "".
func textRefused(what, s string, max int) string {
	if !utf8.ValidString(s) {
		return what + " is not valid UTF-8"
	}
	if utf8.RuneCountInString(s) > max {
		return fmt.Sprintf("%s is longer than %d characters", what, max)
	}
	if why, r := scanText(s); why != "" {
		return fmt.Sprintf("%s holds %s (%U)", what, why, r)
	}
	return ""
}

// fakeNumber reports a text that starts like a step number: a number in
// any script (full-width, mathematical, circled digits too), then a period
// or a parenthesis.
func fakeNumber(s string) bool {
	rs := []rune(strings.TrimLeftFunc(s, unicode.IsSpace))
	n := 0
	for n < len(rs) && unicode.IsNumber(rs[n]) {
		n++
	}
	if n == 0 {
		return false
	}
	if n == len(rs) {
		return true
	}
	switch rs[n] {
	case '.', ')', '．', '）', '。', ':', '：':
		return true
	}
	return false
}

// quoteRefused is textRefused for an agent's text the sheet quotes, which
// also may not start like a step number.
func quoteRefused(what, s string, max int) string {
	if why := textRefused(what, s, max); why != "" {
		return why
	}
	if fakeNumber(s) {
		return what + " starts like a numbered step"
	}
	return ""
}

// plainText is an agent's text of a single request as a sheet takes it:
// carriage returns become line breaks, tabs spaces (a text pasted from
// elsewhere), and with oneLine the line breaks become spaces too. A plan
// takes texts as they are (and refuses these).
func plainText(s string, oneLine bool) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\t", " ")
	if oneLine {
		s = strings.ReplaceAll(s, "\n", " ")
	}
	return s
}

// shownText is text from the desktop as a label shows it: every character
// sheetRune refuses becomes U+FFFD, and it is cut to max characters.
func shownText(s string, max int) string {
	rs := []rune(s)
	var b strings.Builder
	n, marks := 0, 0
	for i, r := range rs {
		if n == max {
			b.WriteString("…")
			break
		}
		if sheetRune(rs, i, marks) != "" {
			r = '�'
		}
		if unicode.Is(unicode.Mn, rs[i]) || unicode.Is(unicode.Me, rs[i]) {
			marks++
		} else {
			marks = 0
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
