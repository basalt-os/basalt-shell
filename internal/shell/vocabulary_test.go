package shell

import (
	"strings"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/apps"
)

func TestBuildVocabulary(t *testing.T) {
	got := buildVocabulary(45, systemWords, []string{"basalt", "Ana Lima", ""}, []string{"Slack", "Firefox", "Text Editor"})
	// Basalt's names first, the person's next (a repeat of a system word
	// is dropped), applications while they fit in 45 bytes.
	if strings.Join(got, ", ") != "Basalt, Basalt OS, cotty, Ana Lima, Slack" {
		t.Errorf("vocabulary: %q", got)
	}
	if v := buildVocabulary(vocabularyBudget, systemWords); len(strings.Join(v, ", ")) > vocabularyBudget {
		t.Errorf("over budget: %q", v)
	}
}

func TestAppWords(t *testing.T) {
	got := appWords([]apps.App{
		{Name: "Firefox", Generic: "Web Browser"},
		{Name: "Calculator", Generic: "Calculator"},
		{Name: "Slack"},
		{Name: "A Very Long Application Name"},
		{Name: "firefox"},
		{Name: "Text Editor", Generic: "Text Editor"},
	})
	if strings.Join(got, ",") != "Slack,Firefox" {
		t.Errorf("app words: %q", got)
	}
}

// The prompt sent with an utterance starts with the vocabulary, then the
// names and the style of the request.
func TestSpeechPromptVocabulary(t *testing.T) {
	c, _, _ := newCore(t)
	c.prefs.mu.Lock()
	c.prefs.prefs.Words = []string{"Ana Lima"}
	c.prefs.mu.Unlock()
	for _, dict := range []bool{true, false} {
		p := c.speechPrompt(dict)
		if !strings.HasPrefix(p, "Basalt, Basalt OS, cotty, Ana Lima.") {
			t.Errorf("dictation=%v prompt %q", dict, p)
		}
		if len(p) > 300 {
			t.Errorf("prompt longer than basalt-voiced keeps: %d", len(p))
		}
	}
}
