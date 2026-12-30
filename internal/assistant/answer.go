package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/basalt-os/basalt-shell/internal/host"
)

// Everyday questions (the assistant's docs/assistant.md, "Everyday
// questions"): `basalt answer --json --lang LANG -- REQUEST` answers a
// short, fixed list of questions about this computer (the time, the date,
// the battery, free disk space, the network...) with no model, no
// network, no root and no pkexec. It always exits 0 with one line of JSON,
// matched or not; an older `basalt` without the subcommand exits non-zero
// (an unknown command), which Answer reports as ErrNoAnswer.

// Answer is `basalt answer --json`'s reply.
type Answer struct {
	Matched bool   `json:"matched"`
	Intent  string `json:"intent"`
	Text    string `json:"text"`   // for the screen
	Spoken  string `json:"spoken"` // a sentence for the voice, without symbols
	Lang    string `json:"lang"`
}

// ErrNoAnswer: this `basalt` has no `answer` subcommand (an older
// assistant). The caller falls back to its other paths and need not ask
// again in this session.
var ErrNoAnswer = errors.New("the system assistant has no everyday answers (basalt answer)")

// AnswerTimeout bounds one call: the command takes a few milliseconds,
// and its network answer waits at most 3 seconds for nmcli.
var AnswerTimeout = 4 * time.Second

// MaxAnswerRequest is the longest request passed on (bytes); everyday
// questions are a few words.
const MaxAnswerRequest = 200

// maxAnswerOutput caps what is read of the reply.
const maxAnswerOutput = 16 << 10

// answerIntents are the questions `basalt answer` knows; a reply naming
// anything else is not shown.
var answerIntents = map[string]bool{"time": true, "date": true, "weekday": true, "timezone": true, "battery": true,
	"uptime": true, "disk_free": true, "network": true, "os_version": true, "hardware": true}

// reAnswerLang is a language tag or locale name ("pt_BR", "pt-BR", "en").
var reAnswerLang = regexp.MustCompile(`^[A-Za-z]{2,3}(?:[_-][A-Za-z0-9]{2,8})?$`)

// AnswerArgs is the argv after the program: the request is one element,
// after "--", so nothing in it is read as an option (and it never goes
// through a shell).
func AnswerArgs(lang, text string) ([]string, error) {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > MaxAnswerRequest || !utf8.ValidString(text) || strings.ContainsAny(text, "\x00\r\n") {
		return nil, errors.New("not an everyday question")
	}
	args := []string{"answer", "--json"}
	if lang != "" {
		if !reAnswerLang.MatchString(lang) {
			return nil, errors.New("bad language")
		}
		args = append(args, "--lang", lang)
	}
	return append(args, "--", text), nil
}

// Answer asks `basalt answer` whether the request is one of the everyday
// questions. It runs as the person (no helper, no pkexec): the command
// reads only what any user may read. A reply that is not well formed
// counts as no match.
func (b *Bridge) Answer(ctx context.Context, lang, text string) (Answer, error) {
	if !b.Available() {
		return Answer{}, ErrNoAnswer
	}
	args, err := AnswerArgs(lang, text)
	if err != nil {
		return Answer{}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, AnswerTimeout)
	defer cancel()
	cmd := host.CommandContext(ctx, b.Basalt, args...)
	var out, errOut limitedBuffer
	out.max, errOut.max = maxAnswerOutput, 4<<10
	cmd.Stdout, cmd.Stderr, cmd.Stdin = &out, &errOut, nil
	cmd.WaitDelay = time.Second
	runErr := cmd.Run()
	if ctx.Err() != nil {
		// Too slow this time: not a sign of an older assistant.
		return Answer{}, ctx.Err()
	}
	if runErr != nil {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			// The subcommand always exits 0 (docs/assistant.md); anything
			// else is an assistant without it.
			return Answer{}, ErrNoAnswer
		}
		return Answer{}, runErr
	}
	a, ok := ParseAnswer(out.Bytes())
	if !ok {
		// Exit 0 without the JSON reply: not the documented interface.
		return Answer{}, ErrNoAnswer
	}
	return a, nil
}

// ParseAnswer reads the reply: one JSON object (ok is false when it is
// not one). An unknown intent or an empty text is no match; the texts
// lose control characters and are cut to a sane length.
func ParseAnswer(b []byte) (Answer, bool) {
	line := bytes.TrimSpace(b)
	if i := bytes.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	var a Answer
	if err := json.Unmarshal(line, &a); err != nil {
		return Answer{}, false
	}
	if !a.Matched || !answerIntents[a.Intent] {
		return Answer{}, true
	}
	a.Text, a.Spoken = cleanAnswer(a.Text, 600), cleanAnswer(a.Spoken, 400)
	if a.Text == "" {
		return Answer{}, true
	}
	if a.Spoken == "" {
		a.Spoken = a.Text
	}
	if !reAnswerLang.MatchString(a.Lang) {
		a.Lang = ""
	}
	return a, true
}

// cleanAnswer drops control characters (newlines stay) and invalid UTF-8,
// and cuts the text to max bytes on a rune boundary.
func cleanAnswer(s string, max int) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		if unicode.IsControl(r) || r == ' ' || r == ' ' || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if len(s) > max {
		s = s[:max]
		for !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
	}
	return s
}

// limitedBuffer keeps at most max bytes and drops the rest (a reply that
// floods its output does not grow the daemon).
type limitedBuffer struct {
	bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if room := l.max - l.Len(); room > 0 {
		if len(p) > room {
			l.Buffer.Write(p[:room])
		} else {
			l.Buffer.Write(p)
		}
	}
	return len(p), nil
}
