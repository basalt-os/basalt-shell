package voiceprefs

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/intent"
)

func TestResolvePrecedence(t *testing.T) {
	cases := []struct {
		name                   string
		p                      Prefs
		system, session        string
		speech, answer, source string
		spoken                 bool
	}{
		// Nothing set: the system's speech language; answers in the
		// session's language (not the system's).
		{"defaults", Prefs{}, "en", "en-US", "en", "en-US", "session", true},
		// The owner's case: an English desktop, voice and answers in pt-BR.
		{"pt-BR on English", Prefs{SpeechLang: "pt-BR"}, "en", "en-US", "pt-BR", "pt-BR", "speech", true},
		// An explicit answer language wins over the speech language.
		{"answers en, speech pt", Prefs{SpeechLang: "pt_BR", AnswerLang: "en-GB"}, "en", "pt-BR", "pt-BR", "en-GB", "settings", true},
		// Speech auto: answers follow the session.
		{"auto", Prefs{SpeechLang: "auto"}, "en", "pt_BR.UTF-8", "auto", "pt-BR", "session", true},
		// The system default is auto; the person's session is Spanish.
		{"system auto", Prefs{Spoken: "no"}, "auto", "es_ES", "auto", "es-ES", "session", false},
		{"no session", Prefs{}, "en", "", "en", "en", "session", true},
		// No system speech language (the default voice.conf): the speech
		// language follows the session, so a Portuguese desktop is spoken
		// to in Portuguese without any setting.
		{"session pt-BR", Prefs{}, "", "pt_BR.UTF-8", "pt-BR", "pt-BR", "session", true},
		{"session en-US", Prefs{}, "", "en_US.UTF-8", "en-US", "en-US", "session", true},
		{"no system, no session", Prefs{}, "", "", "en", "en", "session", true},
		{"no system, person's choice", Prefs{SpeechLang: "es-ES"}, "", "pt_BR", "es-ES", "es-ES", "speech", true},
	}
	for _, c := range cases {
		e := Resolve(c.p, c.system, c.session)
		if e.SpeechLang != c.speech || e.AnswerLang != c.answer || e.AnswerSource != c.source || e.Spoken != c.spoken || e.Model != "local" {
			t.Errorf("%s: %+v", c.name, e)
		}
	}
}

func TestSaveLoad(t *testing.T) {
	dir := t.TempDir()
	path := Path(dir)
	p := Prefs{SpeechLang: "pt-BR", SpeechModel: "ggml-small-q5_1", AnswerLang: "pt-BR", Spoken: "no",
		Voices: map[string]string{"en": "en_US-ljspeech-medium"}, Model: "local"}
	if err := Save(path, p); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Dir(path))
	if err != nil || st.Mode().Perm() != 0o700 {
		t.Errorf("directory mode: %v %v", st.Mode(), err)
	}
	got, err := Load(path, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.SpeechLang != "pt-BR" || got.SpeechModel != "ggml-small-q5_1" || got.Spoken != "no" || got.Voices["en"] != "en_US-ljspeech-medium" || got.AllowRemote {
		t.Errorf("round trip: %+v", got)
	}
	// A missing file is the defaults, not an error.
	if p, err := Load(filepath.Join(dir, "none.conf"), dir); err != nil || p.SpeechLang != "" {
		t.Errorf("missing file: %+v %v", p, err)
	}
	// Bad values are refused before anything is written.
	for _, bad := range []Prefs{{SpeechLang: "português"}, {SpeechModel: "../../etc/passwd"}, {Spoken: "maybe"},
		{Voices: map[string]string{"pt": "a/b"}}, {Model: "x y"}} {
		if err := Save(path, bad); err == nil {
			t.Errorf("saved %+v", bad)
		}
	}
	// A hand-edited file with comments and a home-relative key path.
	_ = os.WriteFile(path, []byte("[speech]\nlanguage = pt-BR # mine\n[model]\nchoice = example\nallow_remote = yes\napi_key_file = ~/.config/basalt/k\n"), 0o644)
	got, _ = Load(path, "/home/ana")
	if got.SpeechLang != "pt-BR" || got.Model != "example" || !got.AllowRemote || got.APIKeyFile != "/home/ana/.config/basalt/k" {
		t.Errorf("hand edited: %+v", got)
	}
}

func TestPolicy(t *testing.T) {
	dir := t.TempDir()
	polPath := filepath.Join(dir, "desktop-models.conf")
	key := filepath.Join(dir, "k")
	_ = os.WriteFile(key, []byte("x"), 0o600)
	local := &intent.Model{Endpoint: "unix:/run/basalt-llm/llm.sock"}

	// No policy file: local only.
	pol := LoadPolicy(polPath)
	if pol.AllowRemote || len(pol.Remotes) != 0 {
		t.Errorf("default policy: %+v", pol)
	}
	m, err := ChooseModel(pol, Prefs{Model: "example", AllowRemote: true}, local)
	if m != local || err == nil {
		t.Errorf("remote without a policy: %v %v", m, err)
	}

	_ = os.WriteFile(polPath, []byte(`[policy]
allow_remote = no
[remote example]
label = Example
endpoint = https://api.example.com/v1
model = big-model
[remote plain]
endpoint = http://api.example.com/v1
model = m
`), 0o644)
	pol = LoadPolicy(polPath)
	if len(pol.Remotes) != 1 || pol.Remotes[0].Name != "example" {
		t.Fatalf("an http endpoint must be dropped: %+v", pol)
	}
	// The administrator does not allow remote models: the person cannot.
	if err := pol.Check(Prefs{Model: "example", AllowRemote: true}); err == nil || !strings.Contains(err.Error(), "administrator") {
		t.Errorf("admin refusal: %v", err)
	}
	pol.AllowRemote = true
	// The person has not opted in.
	if err := pol.Check(Prefs{Model: "example"}); err == nil {
		t.Error("remote without the person's opt-in")
	}
	// A name the administrator does not list.
	if err := pol.Check(Prefs{Model: "other", AllowRemote: true}); err == nil {
		t.Error("unlisted remote accepted")
	}
	// Both agree: the remote model, with the person's key.
	m, err = ChooseModel(pol, Prefs{Model: "example", AllowRemote: true, APIKeyFile: key}, local)
	if err != nil || m == local || m.Endpoint != "https://api.example.com/v1" || m.Model != "big-model" || m.APIKeyFile != key || m.Local() {
		t.Errorf("remote: %+v %v", m, err)
	}
	// A key file others can read is refused.
	_ = os.Chmod(key, 0o644)
	if err := pol.Check(Prefs{Model: "example", AllowRemote: true, APIKeyFile: key}); err == nil {
		t.Error("public key file accepted")
	}
	// Local is always allowed.
	if m, err := ChooseModel(pol, Prefs{Model: "local"}, local); m != local || err != nil {
		t.Error("local")
	}
}

func TestPushToTalkSettings(t *testing.T) {
	// The default keeps holding the key; toggle stops after 2 s of quiet.
	e := Resolve(Prefs{}, "en", "en-US")
	if e.PushToTalk != PushHold || e.AutoStopMS != 2000 {
		t.Fatalf("defaults: %+v", e)
	}
	e = Resolve(Prefs{PushToTalk: "toggle", AutoStopSilence: "0"}, "en", "en-US")
	if e.PushToTalk != PushToggle || e.AutoStopMS != 0 {
		t.Fatalf("toggle, never: %+v", e)
	}
	for v, want := range map[string]time.Duration{"": 2 * time.Second, "3": 3 * time.Second, "1.5s": 1500 * time.Millisecond,
		"800ms": 800 * time.Millisecond, "off": 0, "0s": 0} {
		if d, err := ParseSilence(v); err != nil || d != want {
			t.Errorf("ParseSilence(%q) = %v, %v; want %v", v, d, err, want)
		}
	}
	for _, v := range []string{"0.1s", "11s", "soon", "-2s"} {
		if _, err := ParseSilence(v); err == nil {
			t.Errorf("ParseSilence(%q) accepted", v)
		}
	}
	if err := (Prefs{PushToTalk: "press"}).Validate(); err == nil {
		t.Error("push_to_talk = press accepted")
	}
	// Saved and read back, through the same file as the other settings.
	path := Path(t.TempDir())
	if err := Save(path, Prefs{PushToTalk: PushToggle, AutoStopSilence: "1.5s", Voices: map[string]string{}}); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path, "/home/x")
	if err != nil || got.PushToTalk != PushToggle || got.AutoStopSilence != "1.5s" {
		t.Fatalf("load: %+v %v", got, err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "push_to_talk = toggle") {
		t.Errorf("file:\n%s", b)
	}
}

// The person's words: kept in order, checked, and read back from the
// comma separated line.
func TestWords(t *testing.T) {
	dir := t.TempDir()
	path := Path(dir)
	p := Prefs{Words: []string{"Basalt", "Ana Lima", "OpenBasalt 2", "D'Ávila"}}
	if err := Save(path, p); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path, dir)
	if err != nil || strings.Join(got.Words, "|") != "Basalt|Ana Lima|OpenBasalt 2|D'Ávila" {
		t.Errorf("round trip: %q %v", got.Words, err)
	}
	if w := SplitWords(" cotty ,, Cotty, Basalt  OS "); strings.Join(w, "|") != "cotty|Basalt OS" {
		t.Errorf("split: %q", w)
	}
	long := strings.Repeat("a", MaxWordLen+1)
	many := make([]string, MaxWords+1)
	for i := range many {
		many[i] = "w" + strconv.Itoa(i)
	}
	for _, bad := range [][]string{{"semi;colon"}, {"new\nline"}, {long}, many} {
		if err := Save(path, Prefs{Words: bad}); err == nil {
			t.Errorf("saved words %q", bad)
		}
	}
}
