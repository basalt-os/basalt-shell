package shell

import (
	"sort"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/apps"
)

// The speech recognizer's vocabulary (2026-12): dictating "teste de voz
// do Basalt" gave "Teste de voz do Amazon.": Whisper replaces a name it
// does not know with a common one. Its prompt (the text it takes as what
// came before) is the usual lever: the words in it become likelier. The
// shell sends a short list with every utterance: the system's own names,
// the person's words (Settings, Voice), then the names of installed
// applications, within a small budget, since a long prompt makes
// recognition worse (and whisper.cpp keeps at most 224 tokens of it).

// systemWords are always in the vocabulary.
var systemWords = []string{"Basalt", "Basalt OS", "cotty"}

// vocabularyBudget is the most bytes of vocabulary sent with one
// utterance (about 40 tokens); the person's names and the request words
// follow it within basalt-voiced's own limit.
const vocabularyBudget = 160

// appWords picks application names worth biasing toward: names of at
// most three words, without duplicates, leaving out a name that is its
// own generic name (an ordinary word the recognizer knows), shortest
// first so that more of them fit.
func appWords(list []apps.App) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range list {
		n := strings.Join(strings.Fields(a.Name), " ")
		if n == "" || strings.EqualFold(n, a.Generic) || len(strings.Fields(n)) > 3 || seen[strings.ToLower(n)] {
			continue
		}
		seen[strings.ToLower(n)] = true
		out = append(out, n)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if len(out[i]) != len(out[j]) {
			return len(out[i]) < len(out[j])
		}
		return out[i] < out[j]
	})
	return out
}

// buildVocabulary joins the lists in order of priority (system, the
// person's, applications) without repeats, while they fit in budget
// bytes once joined with ", ".
func buildVocabulary(budget int, lists ...[]string) []string {
	seen := map[string]bool{}
	var out []string
	size := 0
	for _, l := range lists {
		for _, w := range l {
			w = strings.TrimSpace(w)
			k := strings.ToLower(w)
			if w == "" || seen[k] {
				continue
			}
			add := len(w)
			if len(out) > 0 {
				add += 2
			}
			if size+add > budget {
				continue
			}
			seen[k] = true
			out = append(out, w)
			size += add
		}
	}
	return out
}

// vocabulary is the list sent with this utterance.
func (c *Core) vocabulary() []string {
	c.prefs.mu.Lock()
	words := append([]string(nil), c.prefs.prefs.Words...)
	c.prefs.mu.Unlock()
	var appNames []string
	if c.VocabularyApps {
		appNames = appWords(c.Apps())
	}
	return buildVocabulary(vocabularyBudget, systemWords, words, appNames)
}
