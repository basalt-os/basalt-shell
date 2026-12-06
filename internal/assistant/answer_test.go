package assistant

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeBasalt writes a `basalt` that records its argv (one element per
// line, newlines inside an element escaped by the shell's printf %q) and
// then runs body.
func fakeBasalt(t *testing.T, body string) (path, argvFile string) {
	t.Helper()
	dir := t.TempDir()
	argvFile = filepath.Join(dir, "argv")
	path = filepath.Join(dir, "basalt")
	script := "#!/bin/sh\n: > '" + argvFile + "'\nfor a in \"$@\"; do printf '%s\\0' \"$a\" >> '" + argvFile + "'; done\n" + body + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, argvFile
}

func readArgv(t *testing.T, f string) []string {
	t.Helper()
	b, err := os.ReadFile(f)
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
}

func TestAnswerMatched(t *testing.T) {
	p, argv := fakeBasalt(t, `echo '{"matched":true,"intent":"time","text":"São 18:45.","spoken":"São dezoito e quarenta e cinco.","lang":"pt_BR"}'`)
	b := &Bridge{Basalt: p}
	a, err := b.Answer(context.Background(), "pt-BR", "Que horas são?")
	if err != nil || !a.Matched || a.Intent != "time" || a.Text != "São 18:45." || a.Spoken != "São dezoito e quarenta e cinco." || a.Lang != "pt_BR" {
		t.Fatalf("%+v %v", a, err)
	}
	want := []string{"answer", "--json", "--lang", "pt-BR", "--", "Que horas são?"}
	if got := readArgv(t, argv); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("argv %q, want %q", got, want)
	}
}

func TestAnswerNotMatched(t *testing.T) {
	p, _ := fakeBasalt(t, `echo '{"matched":false,"intent":"","text":"","spoken":"","lang":""}'`)
	a, err := (&Bridge{Basalt: p}).Answer(context.Background(), "en", "open the text editor")
	if err != nil || a.Matched {
		t.Fatalf("%+v %v", a, err)
	}
}

// An assistant from before `basalt answer`: "unknown command", exit 1.
func TestAnswerOldBasalt(t *testing.T) {
	p, _ := fakeBasalt(t, `echo 'basalt: unknown command "answer" (basalt help)' >&2; exit 1`)
	if _, err := (&Bridge{Basalt: p}).Answer(context.Background(), "en", "what time is it"); !errors.Is(err, ErrNoAnswer) {
		t.Fatalf("err %v, want ErrNoAnswer", err)
	}
	// Exit 0 without the JSON reply is not the interface either.
	p, _ = fakeBasalt(t, `echo 'usage: basalt COMMAND'`)
	if _, err := (&Bridge{Basalt: p}).Answer(context.Background(), "en", "what time is it"); !errors.Is(err, ErrNoAnswer) {
		t.Fatalf("err %v, want ErrNoAnswer", err)
	}
	if _, err := (*Bridge)(nil).Answer(context.Background(), "en", "x"); !errors.Is(err, ErrNoAnswer) {
		t.Fatal("no assistant")
	}
}

// A slow assistant is cut off; that says nothing about the subcommand.
func TestAnswerTimeout(t *testing.T) {
	old := AnswerTimeout
	AnswerTimeout = 300 * time.Millisecond
	defer func() { AnswerTimeout = old }()
	p, _ := fakeBasalt(t, `sleep 5; echo '{"matched":true,"intent":"time","text":"late","spoken":"late","lang":"en"}'`)
	start := time.Now()
	a, err := (&Bridge{Basalt: p}).Answer(context.Background(), "en", "what time is it")
	if err == nil || errors.Is(err, ErrNoAnswer) || a.Matched {
		t.Fatalf("%+v %v", a, err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %s", d)
	}
}

// Hostile requests reach `basalt` as one argv element after "--", never
// through a shell; requests that are too long or span lines, and bad
// language tags, never run it.
func TestAnswerHostileRequests(t *testing.T) {
	p, argv := fakeBasalt(t, `echo '{"matched":false}'`)
	b := &Bridge{Basalt: p}
	for _, req := range []string{
		"--lang xx --json",
		"-h",
		"$(touch /tmp/pwned) `id`; rm -rf ~ | cat && echo $HOME",
		"what time is it' --lang \"en",
		"--",
		"é ç ü 漢字 ‮",
	} {
		os.Remove(argv)
		if _, err := b.Answer(context.Background(), "en", req); err != nil {
			t.Fatalf("%q: %v", req, err)
		}
		got := readArgv(t, argv)
		want := []string{"answer", "--json", "--lang", "en", "--", strings.TrimSpace(req)}
		if strings.Join(got, "\x01") != strings.Join(want, "\x01") {
			t.Errorf("%q: argv %q", req, got)
		}
	}
	for _, req := range []string{strings.Repeat("a", MaxAnswerRequest+1), "what time\nis it", "nul\x00here", "", "   "} {
		os.Remove(argv)
		a, err := b.Answer(context.Background(), "en", req)
		if err != nil || a.Matched {
			t.Errorf("%q: %+v %v", req, a, err)
		}
		if _, err := os.Stat(argv); err == nil {
			t.Errorf("%q: basalt ran", req)
		}
	}
	for _, lang := range []string{"--json", "pt BR", "en;rm", strings.Repeat("x", 30)} {
		os.Remove(argv)
		if _, err := b.Answer(context.Background(), lang, "what time is it"); err != nil {
			t.Errorf("lang %q: %v", lang, err)
		}
		if _, err := os.Stat(argv); err == nil {
			t.Errorf("lang %q: basalt ran", lang)
		}
	}
}

func TestParseAnswer(t *testing.T) {
	for _, c := range []struct {
		in      string
		ok      bool
		matched bool
		text    string
	}{
		{`{"matched":true,"intent":"battery","text":"Battery at 80%, charging.","spoken":"","lang":"en"}`, true, true, "Battery at 80%, charging."},
		{`{"matched":true,"intent":"launch_rockets","text":"x","spoken":"x","lang":"en"}`, true, false, ""},
		{`{"matched":true,"intent":"time","text":"","spoken":"x","lang":"en"}`, true, false, ""},
		{`{"matched":true,"intent":"time","text":"It is\u001b[31m 6 PM\u0007.","spoken":"x","lang":"en"}`, true, true, "It is[31m 6 PM."},
		{`not json`, false, false, ""},
		{``, false, false, ""},
	} {
		a, ok := ParseAnswer([]byte(c.in))
		if ok != c.ok || a.Matched != c.matched || a.Text != c.text {
			t.Errorf("%s: %+v %v", c.in, a, ok)
		}
	}
	// A missing spoken sentence falls back to the text; long texts are cut.
	a, _ := ParseAnswer([]byte(`{"matched":true,"intent":"hardware","text":"` + strings.Repeat("é", 1000) + `","lang":"en"}`))
	if a.Spoken == "" || len(a.Text) > 600 || !strings.HasPrefix(a.Text, "é") {
		t.Errorf("%d %q", len(a.Text), a.Spoken[:10])
	}
}
