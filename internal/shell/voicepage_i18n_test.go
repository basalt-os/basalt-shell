package shell

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/i18n"
	"github.com/basalt-os/basalt-shell/internal/voiceprefs"
	"github.com/basalt-os/basalt-shell/internal/voices"
)

// The owner's report (2026-12-04): Settings, Voice in English showed each
// voice's license in Portuguese ("Licença: Treinada com dados CC0"). The
// daemon's own language is the person's answer language (Portuguese
// there), and the page's text made by the daemon was translated in it.
// Everything the daemon makes for the Voice page and the Voices sheet is
// now in the desktop's language; a publisher's own words (a catalog
// voice's license) are passed as published and marked as such.
//
// The test builds the page's data with the desktop in one language and
// the answers in the other, both ways, and fails on any string of the
// other language where the catalog has a translation.
func TestVoicePageFollowsDesktopLanguage(t *testing.T) {
	locale, _ := filepath.Abs("../../locale")
	t.Setenv("BASALT_SHELL_LOCALE_DIR", locale)
	cat := i18n.Catalog("pt_BR")
	if len(cat) < 100 {
		t.Fatal("no pt_BR catalog")
	}
	for _, tc := range []struct{ ui, answer string }{{"en_US.UTF-8", "pt-BR"}, {"pt_BR.UTF-8", "en-US"}} {
		t.Run(tc.ui, func(t *testing.T) {
			c, _, dir := newCore(t)
			voiceLab(t, dir)
			t.Setenv("LANG", tc.ui)
			t.Setenv("BASALT_SHELL_LOCALE_DIR", locale)
			voicePageLab(t, dir)
			_ = os.MkdirAll(filepath.Dir(c.prefsPath()), 0o700)
			// The answer language, and a remote model outside the policy
			// (a problem the page shows).
			_ = os.WriteFile(c.prefsPath(), []byte("[answers]\nlanguage = "+tc.answer+"\n[model]\nchoice = example\nallow_remote = yes\n"), 0o644)
			eff := c.refreshPrefs()
			if eff.AnswerLang != i18n.Tag(tc.answer) {
				t.Fatalf("answer language %q", eff.AnswerLang)
			}
			ctx := context.Background()
			var texts []string
			collect := func(v any) {
				b, _ := json.Marshal(v)
				var x any
				_ = json.Unmarshal(b, &x)
				walkStrings(x, &texts)
			}
			collect(c.VoiceSettings(ctx))
			collect(c.VoicesList(ctx))
			vc, err := c.VoicesCatalog(ctx, "en-GB")
			if err != nil {
				t.Fatal(err)
			}
			collect(vc)
			// What a refused change says on the page.
			for _, p := range []voiceprefs.Prefs{
				{SpeechLang: "pt-BR", SpeechModel: "ggml-base.en"},
				{Voices: map[string]string{"pt": "nope-voice"}},
				{Words: []string{"a/b"}},
			} {
				if err := c.SetVoiceSettings(ctx, p); err != nil {
					texts = append(texts, err.Error())
				} else {
					t.Errorf("%+v accepted", p)
				}
			}
			if _, err := c.VoicesAdd(ctx, "nope", "ui"); err != nil {
				texts = append(texts, err.Error())
			}
			if len(texts) < 20 {
				t.Fatalf("only %d strings: is the page data empty?", len(texts))
			}
			uiPT := strings.HasPrefix(tc.ui, "pt")
			for _, s := range texts {
				if bad := otherLanguage(s, cat, uiPT); bad != "" {
					t.Errorf("desktop %s, answers %s: %q is in the other language (catalog entry %q)", tc.ui, tc.answer, s, bad)
				}
			}
			// The system voice's license is Basalt's sentence, in the
			// desktop's language; the catalog voice's is the publisher's,
			// marked as published.
			lic := c.VoicesList(ctx)["installed"].([]map[string]any)[0]["license"].(map[string]any)
			want := "Trained on CC0 data (public domain dedication)"
			if uiPT {
				want = cat[want][0]
			}
			if lic["terms"] != want || lic["published"] != false {
				t.Errorf("system voice license %v", lic)
			}
			cv := vc["voices"].([]map[string]any)[0]["license"].(map[string]any)
			if cv["published"] != true || cv["terms"] != "All rights reserved. Not licensed for commercial use." {
				t.Errorf("catalog voice license %v", cv)
			}
		})
	}
}

// voicePageLab adds what the Voices section lists: the system voice's
// license label in basalt-voice's manifest, and a one-voice catalog with
// a model card in English (the publisher's words).
func voicePageLab(t *testing.T, dir string) {
	t.Helper()
	man := filepath.Join(dir, "models.manifest")
	_ = os.WriteFile(man, []byte("# name url sha256 license size\nen_US-ljspeech-medium https://example.org/x 0000 cc0-data 1\n"), 0o644)
	catDir := filepath.Join(dir, "catalog")
	_ = os.MkdirAll(catDir, 0o755)
	_ = os.WriteFile(filepath.Join(catDir, "REVISION"), []byte("rhasspy/piper-voices "+strings.Repeat("a", 40)+" "+strings.Repeat("b", 64)+"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(catDir, "voices.json"), []byte(`{"en_GB-alan-medium":{"key":"en_GB-alan-medium","name":"alan",
		"language":{"code":"en_GB","name_english":"English","country_english":"Great Britain"},"quality":"medium","num_speakers":1,
		"files":{"en/en_GB/alan/medium/en_GB-alan-medium.onnx":{"size_bytes":63000000,"md5_digest":"`+strings.Repeat("c", 32)+`"},
		"en/en_GB/alan/medium/en_GB-alan-medium.onnx.json":{"size_bytes":5000,"md5_digest":"`+strings.Repeat("d", 32)+`"}}}}`), 0o644)
	_ = os.WriteFile(filepath.Join(catDir, "model-cards.json"), []byte(`{"en_GB-alan-medium":"# Model card\n\n## Dataset\n\n* License: All rights reserved. Not licensed for commercial use.\n"}`), 0o644)
	oldMan, oldCat := ManifestPath, voices.CatalogDir
	ManifestPath, voices.CatalogDir = man, catDir
	t.Cleanup(func() { ManifestPath, voices.CatalogDir = oldMan, oldCat })
}

func walkStrings(v any, out *[]string) {
	switch x := v.(type) {
	case string:
		*out = append(*out, x)
	case []any:
		for _, e := range x {
			walkStrings(e, out)
		}
	case map[string]any:
		for _, e := range x {
			walkStrings(e, out)
		}
	}
}

var reVerbs = regexp.MustCompile(`%(?:\d+|[-+# 0]*[sdvqfx])`)

// otherLanguage reports the catalog entry s comes from when it is in the
// other language: with the desktop in Portuguese, an English message that
// has a different Portuguese translation; with the desktop in English, a
// Portuguese translation. Messages with placeholders match on the text
// around them.
func otherLanguage(s string, cat map[string][]string, uiPT bool) string {
	for id, tr := range cat {
		if len(tr) == 0 || tr[0] == "" || tr[0] == id {
			continue
		}
		other := tr[0] // Portuguese, wrong on an English desktop
		if uiPT {
			other = id
		}
		if matchMessage(s, other) {
			return id
		}
	}
	return ""
}

func matchMessage(s, msg string) bool {
	parts := reVerbs.Split(msg, -1)
	if len(parts) == 1 {
		return s == msg && len(strings.Fields(msg)) >= 2
	}
	// Every fixed part, in order, with at least 12 letters of them in all
	// (short skeletons such as "%s (%s)" say nothing).
	fixed := 0
	for _, p := range parts {
		fixed += len(strings.TrimSpace(p))
	}
	if fixed < 12 {
		return false
	}
	re := "^"
	for i, p := range parts {
		if i > 0 {
			re += "(?s:.*)"
		}
		re += regexp.QuoteMeta(p)
	}
	ok, _ := regexp.MatchString(re+"$", s)
	return ok
}
