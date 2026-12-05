package shell

import (
	"context"
	"errors"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/assistant"
	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// Everyday questions ("Que horas são?", "how much battery is left?"): the
// system assistant answers a short, fixed list of questions about this
// computer (`basalt answer`, no model, no network, no privilege). The
// command bar and the voice both end in Ask, which tries it after the
// skills and before the desktop's rules, so such a question is answered
// instead of refused.
//
// Ask is reachable only by the shell UI (the "ask" call requires the UI
// role and is refused right after agent input) and by the person's own
// voice: an agent never runs it, so the answer (the person's own machine
// data: the Wi-Fi name, the battery) never reaches an agent. The activity
// record keeps the kind of question only, never the answer.
//
// An older `basalt` without the subcommand is asked once: its absence is
// remembered until the program on disk changes (a package update), and
// every request then takes today's path without an error.

type everydayState struct {
	mu sync.Mutex
	// missing: this `basalt` (path, size and time) has no answer subcommand.
	missing bool
	stamp   string
}

// basaltStamp identifies the installed program ("" when it cannot be read).
func basaltStamp(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return path + "|" + st.ModTime().UTC().Format(time.RFC3339Nano) + "|" + strconv.FormatInt(st.Size(), 10)
}

// everydayAvailable reports whether the system assistant answers
// everyday questions as far as this session knows (installed, and not
// found without the subcommand).
func (c *Core) everydayAvailable() bool {
	b := c.Assistant
	if b == nil || !b.Available() {
		return false
	}
	c.everyday.mu.Lock()
	defer c.everyday.mu.Unlock()
	return !c.everyday.missing || c.everyday.stamp != basaltStamp(b.Basalt)
}

// everydayAnswer asks the system assistant whether text is one of its
// everyday questions; ok is false when it is not (or the assistant
// cannot answer), and the request goes on its usual way.
func (c *Core) everydayAnswer(ctx context.Context, lang, text string) (assistant.Answer, bool) {
	b := c.Assistant
	if b == nil || !b.Available() {
		return assistant.Answer{}, false
	}
	stamp := basaltStamp(b.Basalt)
	c.everyday.mu.Lock()
	if c.everyday.missing && c.everyday.stamp == stamp {
		c.everyday.mu.Unlock()
		return assistant.Answer{}, false
	}
	c.everyday.mu.Unlock()
	a, err := b.Answer(ctx, lang, text)
	if errors.Is(err, assistant.ErrNoAnswer) {
		c.everyday.mu.Lock()
		c.everyday.missing, c.everyday.stamp = true, stamp
		c.everyday.mu.Unlock()
		return assistant.Answer{}, false
	}
	if err != nil || !a.Matched {
		return assistant.Answer{}, false
	}
	c.everyday.mu.Lock()
	c.everyday.missing = false
	c.everyday.mu.Unlock()
	return a, true
}

// askEveryday is Ask's everyday answer: the text for the command bar (a
// normal answer, not an error) and the sentence for the voice.
func (c *Core) askEveryday(ctx context.Context, text, lang string) (AskResult, bool) {
	a, ok := c.everydayAnswer(ctx, lang, text)
	if !ok {
		return AskResult{}, false
	}
	_, _ = c.Audit.Append(actEveryday, "ask", "commandbar", "everyday question answered by the system assistant",
		map[string]any{"intent": a.Intent, "backend": "basalt answer"})
	return AskResult{Kind: "answer", Request: text, Text: a.Text, Speech: a.Spoken, Intent: a.Intent,
		Backend: "basalt answer", Explain: []string{i18n.G("answered on this computer by the system assistant")}}, true
}
