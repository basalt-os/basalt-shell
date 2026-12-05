package shell

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/dock"
	"github.com/basalt-os/basalt-shell/internal/i18n"
	"github.com/basalt-os/basalt-shell/internal/voice"
	"github.com/basalt-os/basalt-shell/internal/voiceprefs"
	"github.com/basalt-os/basalt-shell/internal/wlime"
)

// Dictation (ADR 0012, "Push to talk and where the words go").
//
// The shell owns the microphone and decides, when the key goes down,
// where the words will go, and shows it while the person speaks:
//
//   - a text field has focus (the compositor activated the shell's input
//     method for it): the words are dictation into that field;
//   - no text field has focus, or the utterance starts with "assistant":
//     the words are a request to the assistant (the command bar);
//   - the focused field is for a secret (password, PIN): no dictation;
//     the words go to the assistant, and the card says so.
//
// Dictated text never arrives as synthetic key presses. It is shown in
// the field as the input method's pre-edit text (underlined, not part of
// the field's text yet) and typed only when the person confirms on the
// card (Insert, or Super+Return); Discard, a new press or a timeout
// clear it. If the field lost focus in between, nothing is typed. This
// is a typed action (text.insert) like every other change: planned only
// from the person's own voice, confirmed only by the shell UI, recorded.

// MaxDictation is the longest text typed at once (bytes).
const MaxDictation = 2000

// voiceRoute is where the words of a press go.
type voiceRoute struct {
	Mode   string // "dictation" or "assistant"
	Target string // the app that has the text field
	Gen    uint64 // the field's activation (wlime.State.Gen)
	Note   string // why the words go to the assistant although a field has focus
}

// WatchInputMethod holds the seat's input method for the whole session
// (reconnecting after errors); without it, every utterance goes to the
// assistant.
func (c *Core) WatchInputMethod(ctx context.Context) {
	for ctx.Err() == nil {
		path, err := wlime.Socket()
		if err != nil {
			return
		}
		im, err := wlime.Open(path)
		if err != nil {
			log.Printf("dictation off: %v", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(30 * time.Second):
			}
			continue
		}
		c.mu.Lock()
		c.im = im
		c.mu.Unlock()
		log.Printf("dictation: input method ready")
		for ctx.Err() == nil && im.Err() == nil {
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
		}
		if err := im.Err(); err != nil {
			log.Printf("dictation: %v", err)
		}
		c.mu.Lock()
		c.im = nil
		c.mu.Unlock()
		_ = im.Close()
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
	}
}

func (c *Core) inputMethod() *wlime.IM {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.im
}

// routeVoice decides where the words of this press go.
func (c *Core) routeVoice() voiceRoute {
	im := c.inputMethod()
	var st wlime.State
	if im != nil {
		st = im.State()
	}
	if im == nil || !st.Active {
		// No input method, or no text field has focus (it may have had
		// one before): the words are a request. The window list is not
		// even looked at.
		return routeFor(im != nil, st, "", false)
	}
	app, ok := c.focusedWindowApp()
	return withFieldSetting(routeFor(true, st, app, ok), c.refreshPrefs().FocusedField)
}

// withFieldSetting applies the person's setting for a focused text field
// (Settings, Voice): with "assistant" the words that would be dictation
// go to the assistant, and the card says why.
func withFieldSetting(rt voiceRoute, field string) voiceRoute {
	if rt.Mode != "dictation" || field != voiceprefs.FieldAssistant {
		return rt
	}
	return voiceRoute{Mode: "assistant", Target: rt.Target, Note: i18n.G("Your setting sends what you say to the assistant, even with a text field focused (Settings, Voice).")}
}

// routeFor is the routing rule (ADR 0012): dictation only when the input
// method is held, a text field is active, an app window has focus and
// the field is not for a secret; everything else is a request to the
// assistant. With nothing focused (an empty desktop, or a field that
// lost focus) the words go to the assistant, never to an error.
func routeFor(haveIM bool, st wlime.State, app string, appFocused bool) voiceRoute {
	if !haveIM || !st.Active {
		return voiceRoute{Mode: "assistant"}
	}
	if !appFocused {
		// No app window has focus: the active field is the shell's own
		// (the command bar, even while hidden). The words are a request.
		return voiceRoute{Mode: "assistant"}
	}
	if st.Sensitive() {
		return voiceRoute{Mode: "assistant", Target: app, Note: i18n.G("The focused field is for a password or code: it gets no dictation.")}
	}
	return voiceRoute{Mode: "dictation", Target: app, Gen: st.Gen}
}

// focusedWindowApp names the focused app window for the person; false
// when no app window has focus (a shell surface has the keyboard).
func (c *Core) focusedWindowApp() (string, bool) {
	for _, w := range c.Refresh(context.Background()).Windows {
		if w.Focused {
			return c.focusedApp(), true
		}
	}
	return "", false
}

// focusedApp names the focused window's app for the person.
func (c *Core) focusedApp() string {
	d := c.DesktopState()
	for _, w := range d.Windows {
		if w.Focused {
			return c.windowAppName(d.Windows, w)
		}
	}
	return i18n.G("the focused app")
}

// windowAppName is the name a person knows a window's app by: the
// desktop entry's Name, found the way the dock finds a window's app (its
// app id or X11 class, the entry's StartupWMClass, the systemd unit of
// its process: "com.t3tools.T3Code" is "T3 Code"); else the app part of
// the window's title ("notes.txt - Mousepad"); else a readable form of
// the id. The raw id only when nothing else is known.
func (c *Core) windowAppName(wins []compositor.Window, w compositor.Window) string {
	list := c.Apps()
	x := dock.NewIndex(list)
	if id := c.dockMatcher(x, wins)(w); id != "" {
		if a, ok := x.App(id); ok && strings.TrimSpace(a.Name) != "" {
			return strings.TrimSpace(a.Name)
		}
	}
	return appNameFallback(w)
}

// appNameFallback names a window's app without a desktop entry.
func appNameFallback(w compositor.Window) string {
	if n := titleAppPart(w.Title); n != "" {
		return n
	}
	if n := dock.PrettyID(w.AppID); n != "" {
		return n
	}
	if t := strings.TrimSpace(w.Title); t != "" && utf8.RuneCountInString(t) <= 60 {
		return t
	}
	if w.AppID != "" {
		return w.AppID
	}
	return i18n.G("the focused app")
}

// titleAppPart is the app's part of a window title that names a document
// and then the app ("notes.txt - Mousepad", "Inbox — Mozilla Firefox");
// "" when the title has no such part.
func titleAppPart(title string) string {
	title = strings.TrimSpace(title)
	best := -1
	sepLen := 0
	for _, sep := range []string{" - ", " — ", " – ", " | "} {
		if i := strings.LastIndex(title, sep); i > best {
			best, sepLen = i, len(sep)
		}
	}
	if best < 0 {
		return ""
	}
	part := strings.TrimSpace(title[best+sepLen:])
	if part == "" || utf8.RuneCountInString(part) > 40 {
		return ""
	}
	return part
}

// reAssistantPrefix: an utterance addressed to the assistant while a text
// field has focus ("assistant, find the PDF from the bank").
// Speech recognition sometimes quotes what follows ("Assistente \"Abra o
// resultado 2\""): the quotes go with the prefix.
var reAssistantPrefix = regexp.MustCompile(`(?i)^\s*(?:hey\s+|ok\s+|okay\s+|ei\s+|oi\s+)?(?:assistant|assistente|basalt)\b[\s,.:!"“”']*`)

// AssistantPrefix strips a leading "assistant" and reports whether it was there.
func AssistantPrefix(text string) (string, bool) {
	if loc := reAssistantPrefix.FindStringIndex(text); loc != nil {
		rest := strings.TrimSpace(text[loc[1]:])
		if strings.ContainsAny(text[loc[1]:], "\"“”") {
			rest = strings.TrimSpace(strings.Trim(strings.TrimRight(rest, ".!?"), "\"“”"))
		}
		return rest, true
	}
	return text, false
}

func init() {
	Actions = append(Actions, &ActionDef{
		Name:        "text.insert",
		Title:       "Type dictated text",
		Description: "Type what the person dictated into the text field that had focus when they spoke (as an input method, not as key presses). Only from the person's own voice.",
		Person:      true,
		Params: []Param{
			{Name: "text", Type: "string", Required: true, Description: "the dictated text"},
			{Name: "field", Type: "string", Required: true, Description: "the field's activation, set by the shell"},
			{Name: "app", Type: "string", Description: "the app of the field, for the person"},
		},
		plan: planTextInsert,
	})
}

func planTextInsert(ctx context.Context, p *planner, a map[string]any) (step, error) {
	if p.meta.Origin != "voice" {
		return step{}, errors.New("dictation comes only from push to talk")
	}
	im := p.c.inputMethod()
	if im == nil {
		return step{}, errors.New("dictation is not available (no input method)")
	}
	text, _ := a["text"].(string)
	text = strings.TrimSpace(text)
	if text == "" || len(text) > MaxDictation || !utf8.ValidString(text) {
		return step{}, errors.New("the dictated text is empty or too long")
	}
	gen, err := strconv.ParseUint(argStr(a, "field"), 10, 64)
	if err != nil {
		return step{}, errors.New("bad field")
	}
	app := argStr(a, "app")
	if err := im.Preedit(gen, text); err != nil {
		return step{}, err
	}
	n := utf8.RuneCountInString(text)
	return step{
		Summary: i18n.N("Type the dictated text (%d character) into %s", "Type the dictated text (%d characters) into %s", n, n, app),
		Preview: map[string]any{"kind": "dictation", "app": app, "text": text},
		run: func(ctx context.Context) (any, error) {
			if err := im.Commit(gen, text); err != nil {
				if errors.Is(err, wlime.ErrFieldChanged) {
					return nil, errors.New(i18n.G("The text field lost focus, so nothing was typed. Click in the field and dictate again."))
				}
				return nil, err
			}
			return map[string]any{"typed": n, "app": app}, nil
		},
		end: func(string) { im.Clear(gen) },
	}, nil
}

// dictate shows the dictated text in the field and asks the person to
// confirm it on the voice card.
func (c *Core) dictate(ctx context.Context, rt voiceRoute, text string) (*Proposal, error) {
	if len(text) > MaxDictation {
		text = text[:MaxDictation]
	}
	return c.Propose(ctx, Meta{Origin: "voice", Actor: "voice", Request: text, Backend: "voice",
		Explain: i18n.G("Dictation into %s", rt.Target)},
		[]Call{{Action: "text.insert", Args: map[string]any{"text": text, "field": fmt.Sprint(rt.Gen), "app": rt.Target}}})
}

// waitingDictation is a dictation shown on the card, waiting for Insert.
type waitingDictation struct {
	Proposal   string
	Turn       uint64
	Release    time.Time
	Transcript voice.Transcript
	Route      voiceRoute
	Timing     map[string]int64
}

// VoiceAskInstead is the dictation card's "Ask the assistant instead"
// (and its key): the dictation waiting there is dropped (nothing is
// typed, the field's underlined text goes away) and the same words go to
// the assistant as a request, as if the person had said "assistant"
// first. Nothing is heard again. Only the shell UI calls it.
func (c *Core) VoiceAskInstead(ctx context.Context) error {
	c.mu.Lock()
	d := c.voiceDict
	c.mu.Unlock()
	if d == nil {
		return errors.New(i18n.G("No dictation is waiting."))
	}
	pr, ok := c.Get(d.Proposal)
	if !ok || pr.Status != "pending" {
		return errors.New(i18n.G("No dictation is waiting."))
	}
	if c.voiceCurrent() != d.Turn {
		// A newer press: those words are gone.
		return errors.New(i18n.G("No dictation is waiting."))
	}
	c.mu.Lock()
	if c.voiceDict != d {
		c.mu.Unlock()
		return errors.New(i18n.G("No dictation is waiting."))
	}
	c.voiceDict = nil
	c.mu.Unlock()
	request := d.Transcript.Text
	if rest, ok := AssistantPrefix(request); ok && rest != "" {
		request = rest
	}
	rt := voiceRoute{Mode: "assistant", Target: d.Route.Target}
	// The card turns to "Working on it" before the dictation is dropped,
	// so the dictation's end does not put it back to idle.
	c.setVoiceTurn(d.Turn, VoiceState{State: "thinking", Text: request, Mode: rt.Mode, Target: rt.Target, Timing: d.Timing})
	if _, err := c.Decide(ctx, d.Proposal, false, "ui"); err != nil {
		return err
	}
	_, _ = c.Audit.Append(actVoice, "voice", "ui", "dictation sent to the assistant instead", map[string]any{"target": d.Route.Target,
		"chars": utf8.RuneCountInString(request)})
	tr := d.Transcript
	timing := map[string]int64{}
	for k, v := range d.Timing {
		timing[k] = v
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		c.voiceAsk(ctx, d.Turn, time.Now(), request, &tr, rt, timing)
	}()
	return nil
}

// DictationState says whether dictation is possible now (for the UI and
// the tests): the input method is held, a text field is active, and it is
// not a field for secrets. The field's text is never exposed.
func (c *Core) DictationState() map[string]any {
	im := c.inputMethod()
	if im == nil {
		return map[string]any{"available": false}
	}
	st := im.State()
	return map[string]any{"available": st.Available, "active": st.Active, "sensitive": st.Sensitive(), "purpose": st.Purpose}
}
