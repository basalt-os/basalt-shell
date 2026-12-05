package shell

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/apps"
	"github.com/basalt-os/basalt-shell/internal/assistant"
	"github.com/basalt-os/basalt-shell/internal/compositor"
	"github.com/basalt-os/basalt-shell/internal/voiceprefs"
	"github.com/basalt-os/basalt-shell/internal/wlime"
)

// everydayBasalt is a fake `basalt` for Ask: `answer` matches "Que horas
// são?" and "what time is it", and every call is counted in calls.
func everydayBasalt(t *testing.T, dir, answer string) (path, calls string) {
	t.Helper()
	path, calls = filepath.Join(dir, "basalt"), filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho \"$1\" >> '" + calls + "'\n" + answer + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, calls
}

const answerScript = `[ "$1" = answer ] || exit 3
for a in "$@"; do last=$a; done
case "$last" in
"Que horas são?") echo '{"matched":true,"intent":"time","text":"São 18:45.","spoken":"São dezoito e quarenta e cinco.","lang":"pt_BR"}' ;;
"what time is it") echo '{"matched":true,"intent":"time","text":"It is 6:45 PM.","spoken":"It is six forty-five PM.","lang":"en"}' ;;
*) echo '{"matched":false,"intent":"","text":"","spoken":"","lang":""}' ;;
esac`

func countCalls(t *testing.T, f string) int {
	b, _ := os.ReadFile(f)
	return strings.Count(string(b), "\n")
}

// "Que horas são?" typed (or said: the voice ends in Ask too) is answered
// by the system assistant as a normal answer, with its spoken sentence;
// the activity log keeps the kind of question, never the answer, and
// agents read a coarse line without it.
func TestAskEverydayAnswer(t *testing.T) {
	c, _, dir := newCore(t)
	p, calls := everydayBasalt(t, dir, answerScript)
	c.Assistant = &assistant.Bridge{Basalt: p, Helper: filepath.Join(dir, "no-helper")}
	res := c.Ask(context.Background(), "Que horas são?")
	if res.Kind != "answer" || res.Text != "São 18:45." || res.Error != "" || res.Intent != "time" {
		t.Fatalf("%+v", res)
	}
	if got := spokenAnswer(res); got != "São dezoito e quarenta e cinco." {
		t.Errorf("spoken %q", got)
	}
	if n := countCalls(t, calls); n != 1 {
		t.Errorf("%d calls", n)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "audit.jsonl"))
	if !strings.Contains(string(b), `"commandbar.answer"`) || !strings.Contains(string(b), `"intent":"time"`) {
		t.Errorf("no record of the answer: %s", b)
	}
	if strings.Contains(string(b), "18:45") {
		t.Error("the answer itself was written to the activity log")
	}
	if r, ok := activityRules[actEveryday]; !ok || r.Own || len(r.Keep) != 0 {
		t.Errorf("rule %+v", r)
	}
	// Anything else goes on its usual way (here: the desktop's rules).
	res = c.Ask(context.Background(), "make it darker with rounder corners")
	if res.Kind != "proposal" {
		t.Fatalf("%+v", res)
	}
}

// An assistant without `basalt answer` (an older one): the request takes
// today's path without an error, and it is not asked again in the session
// until the program changes on disk.
func TestAskEverydayOldBasalt(t *testing.T) {
	c, _, dir := newCore(t)
	p, calls := everydayBasalt(t, dir, `echo 'unknown command "answer" (basalt help)' >&2; exit 1`)
	c.Assistant = &assistant.Bridge{Basalt: p, Helper: filepath.Join(dir, "no-helper")}
	for i := 0; i < 3; i++ {
		res := c.Ask(context.Background(), "Que horas são?")
		if res.Kind == "answer" || res.Kind == "error" {
			t.Fatalf("%+v", res)
		}
		if strings.Contains(res.Error, "what time is it") || strings.Contains(res.Error, "que horas") {
			t.Errorf("the refusal offers what this computer cannot answer: %q", res.Error)
		}
	}
	if n := countCalls(t, calls); n != 1 {
		t.Errorf("asked %d times, want once", n)
	}
	if c.everydayAvailable() {
		t.Error("still taken as available")
	}
	// A package update replaces the program: asked again.
	p2, _ := everydayBasalt(t, dir, answerScript)
	future := time.Now().Add(time.Minute)
	_ = os.Chtimes(p2, future, future)
	if res := c.Ask(context.Background(), "Que horas são?"); res.Kind != "answer" {
		t.Fatalf("after the update: %+v", res)
	}
}

// A slow assistant: Ask goes on (bounded), and absence is not assumed.
func TestAskEverydayTimeout(t *testing.T) {
	old := assistant.AnswerTimeout
	assistant.AnswerTimeout = 200 * time.Millisecond
	defer func() { assistant.AnswerTimeout = old }()
	c, _, dir := newCore(t)
	p, _ := everydayBasalt(t, dir, `sleep 3`)
	c.Assistant = &assistant.Bridge{Basalt: p, Helper: filepath.Join(dir, "no-helper")}
	start := time.Now()
	res := c.Ask(context.Background(), "Que horas são?")
	if res.Kind == "answer" || res.Kind == "error" {
		t.Fatalf("%+v", res)
	}
	if time.Since(start) > 2500*time.Millisecond {
		t.Errorf("took %s", time.Since(start))
	}
	if !c.everydayAvailable() {
		t.Error("a timeout was taken as an older assistant")
	}
}

// A request the desktop does not do is a note, not an error: the voice
// says only its first sentence, never the list of examples.
func TestAskRefusalSpeech(t *testing.T) {
	c, _, dir := newCore(t)
	p, _ := everydayBasalt(t, dir, answerScript)
	c.Assistant = &assistant.Bridge{Basalt: p, Helper: filepath.Join(dir, "no-helper")}
	res := c.Ask(context.Background(), "who won the game yesterday")
	if res.Kind != "unknown" || res.Error == "" {
		t.Fatalf("%+v", res)
	}
	sp := spokenAnswer(res)
	if sp == "" || strings.Contains(sp, "\"") || strings.Count(sp, ".") > 1 || !strings.HasPrefix(res.Error, sp) {
		t.Errorf("spoken %q for %q", sp, res.Error)
	}
	if strings.Contains(res.Error, "That is not something") {
		t.Errorf("old wording: %q", res.Error)
	}
}

// The dictation card names the app by its desktop entry, found the way
// the dock finds it (here by StartupWMClass, the entry with the window's
// own id being hidden), then by the title's app part, then a readable id.
func TestDictationAppName(t *testing.T) {
	c, fk, _ := newCore(t)
	c.appsCache = []apps.App{
		{ID: "t3code", Name: "T3 Code", WMClass: "com.t3tools.T3Code", Exec: "/opt/T3-Code.AppImage %U"},
		{ID: "org.xfce.mousepad", Name: "Mousepad", Exec: "mousepad %F"},
	}
	c.appsTime = time.Now().Add(time.Hour)
	for _, tc := range []struct {
		w    compositor.Window
		want string
	}{
		{compositor.Window{ID: "1", AppID: "com.t3tools.T3Code", Title: "T3 Code"}, "T3 Code"},
		{compositor.Window{ID: "2", AppID: "org.xfce.mousepad", Title: "notes.txt - Mousepad"}, "Mousepad"},
		{compositor.Window{ID: "3", AppID: "org.example.Unknown", Title: "Inbox — Lab Mail"}, "Lab Mail"},
		{compositor.Window{ID: "4", AppID: "org.example.my-tool", Title: ""}, "My tool"},
		{compositor.Window{ID: "5", AppID: "", Title: "Some window"}, "Some window"},
	} {
		w := tc.w
		w.Focused = true
		fk.Lock()
		fk.Wins = []compositor.Window{w}
		fk.Unlock()
		c.Refresh(context.Background())
		if got := c.focusedApp(); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.w, got, tc.want)
		}
	}
}

// The setting for a focused text field: dictation by default; "assistant"
// sends the words to the assistant and the card says why. A field for a
// secret never gets dictation either way.
func TestFocusedFieldSetting(t *testing.T) {
	active := wlime.State{Available: true, Active: true, Gen: 3}
	rt := routeFor(true, active, "T3 Code", true)
	if got := withFieldSetting(rt, voiceprefs.FieldDictate); got.Mode != "dictation" || got.Target != "T3 Code" {
		t.Errorf("default: %+v", got)
	}
	got := withFieldSetting(rt, voiceprefs.FieldAssistant)
	if got.Mode != "assistant" || got.Target != "T3 Code" || got.Note == "" {
		t.Errorf("assistant: %+v", got)
	}
	none := routeFor(true, wlime.State{}, "", false)
	if got := withFieldSetting(none, voiceprefs.FieldAssistant); got.Mode != "assistant" || got.Note != "" {
		t.Errorf("no field: %+v", got)
	}
	e := voiceprefs.Resolve(voiceprefs.Prefs{}, "en", "en-US")
	if e.FocusedField != voiceprefs.FieldDictate {
		t.Errorf("default %q", e.FocusedField)
	}
	if err := (voiceprefs.Prefs{FocusedField: "type"}).Validate(); err == nil {
		t.Error("focused_field = type accepted")
	}
}

// "Ask the assistant instead": the waiting dictation is dropped (nothing
// typed) and the same words are answered as a request, without hearing
// them again; with no dictation waiting nothing happens.
func TestVoiceAskInstead(t *testing.T) {
	c, _, dir := newCore(t)
	p, _ := everydayBasalt(t, dir, answerScript)
	c.Assistant = &assistant.Bridge{Basalt: p, Helper: filepath.Join(dir, "no-helper")}
	ctx := context.Background()
	if err := c.VoiceAskInstead(ctx); err == nil {
		t.Fatal("no dictation, but it went on")
	}
	// A pending proposal of the voice stands in for the dictation (its
	// text.insert needs an input method).
	pr, err := c.Propose(ctx, Meta{Origin: "voice", Actor: "voice", Request: "what time is it", Backend: "voice"},
		[]Call{{Action: "notification.show", Args: map[string]any{"summary": "x"}}})
	if err != nil {
		t.Fatal(err)
	}
	ch, cancel := c.Subscribe()
	defer cancel()
	c.mu.Lock()
	c.voiceGen = 7
	c.voiceDict = &waitingDictation{Proposal: pr.ID, Turn: 7, Release: time.Now(), Route: voiceRoute{Mode: "dictation", Target: "T3 Code"},
		Timing: map[string]int64{}}
	c.voiceDict.Transcript.Text = "what time is it"
	c.mu.Unlock()
	if err := c.VoiceAskInstead(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.Get(pr.ID); got.Status != "declined" {
		t.Errorf("dictation %s", got.Status)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-ch:
			if ev.Event != "voice-result" {
				continue
			}
			m := ev.Data.(map[string]any)
			res := m["result"].(AskResult)
			if m["request"] != "what time is it" || res.Kind != "answer" || res.Text != "It is 6:45 PM." {
				t.Fatalf("%+v", m)
			}
			// Once only.
			if err := c.VoiceAskInstead(ctx); err == nil {
				t.Error("asked twice")
			}
			return
		case <-deadline:
			t.Fatal("no answer")
		}
	}
}
