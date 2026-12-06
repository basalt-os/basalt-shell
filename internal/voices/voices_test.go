package voices

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

const rev = "0e65c26a78e9a841beb05f417d0240aca74d38cb"

// fakeCatalog writes a catalog snapshot with three voices.
func fakeCatalog(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	index := `{
 "pt_BR-faber-medium": {"key": "pt_BR-faber-medium", "name": "faber", "language": {"code": "pt_BR", "name_english": "Portuguese", "country_english": "Brazil"},
  "quality": "medium", "num_speakers": 1, "files": {
   "pt/pt_BR/faber/medium/pt_BR-faber-medium.onnx": {"size_bytes": 1000, "md5_digest": "9bf6f0670e3651512a786434bd0a6efe"},
   "pt/pt_BR/faber/medium/pt_BR-faber-medium.onnx.json": {"size_bytes": 10, "md5_digest": "ab7990a354da6eca95f2f259f8f6464a"},
   "pt/pt_BR/faber/medium/MODEL_CARD": {"size_bytes": 5, "md5_digest": "2f11a9efed64d60f057228057893e649"}}},
 "pt_PT-tugão-medium": {"key": "pt_PT-tugão-medium", "name": "tugão", "language": {"code": "pt_PT", "name_english": "Portuguese", "country_english": "Portugal"},
  "quality": "medium", "num_speakers": 1, "files": {
   "pt/pt_PT/tugão/medium/pt_PT-tugão-medium.onnx": {"size_bytes": 1000, "md5_digest": "7d21dbef0251852d72940bd95967c76c"},
   "pt/pt_PT/tugão/medium/pt_PT-tugão-medium.onnx.json": {"size_bytes": 10, "md5_digest": "4b09a0a27ff46c75e6a9c59add84e56a"}}},
 "pt_BR-edresson-low": {"key": "pt_BR-edresson-low", "name": "edresson", "language": {"code": "pt_BR", "name_english": "Portuguese", "country_english": "Brazil"},
  "quality": "low", "num_speakers": 1, "files": {
   "pt/pt_BR/edresson/low/pt_BR-edresson-low.onnx": {"size_bytes": 1000, "md5_digest": "53e365c040dd07890fe1855b64c7cc58"},
   "pt/pt_BR/edresson/low/pt_BR-edresson-low.onnx.json": {"size_bytes": 10, "md5_digest": "806966b457e27c01d9b8eed2bc76a185"}}},
 "en_GB-bad-medium": {"key": "en_GB-bad-medium", "name": "bad", "language": {"code": "en_GB"}, "quality": "medium", "files": {
   "../etc/passwd.onnx": {"size_bytes": 1, "md5_digest": "00000000000000000000000000000000"},
   "x.onnx.json": {"size_bytes": 1, "md5_digest": "00000000000000000000000000000000"}}}
}`
	cards := `{"pt_BR-faber-medium": "# Model card\n\n## Dataset\n\n* URL: https://github.com/OHF-Voice/voice-datasets\n* License: CC0\n\n## Training\n\nFinetuned from the U.S. English hifi_tts_92 base model.\n",
 "pt_BR-edresson-low": "## Dataset\n\n* URL: https://github.com/Edresson/TTS-Portuguese-Corpus\n* License: CC BY 4.0\n\n## Training\n\nFinetuned from U.S. English Ryan voice (low quality).\n"}`
	for name, body := range map[string]string{"voices.json": index, "model-cards.json": cards,
		"REVISION": "rhasspy/piper-voices " + rev + " " + strings.Repeat("e", 64) + "\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCatalog(t *testing.T) {
	c, err := LoadCatalog(fakeCatalog(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Lookup("en_GB-bad-medium"); ok {
		t.Error("a voice with a path outside the repository was listed")
	}
	var keys []string
	for _, e := range c.ForLanguage("pt-PT") {
		keys = append(keys, e.Key)
	}
	// The same region first, then the others by region, quality and name.
	if want := []string{"pt_PT-tugão-medium", "pt_BR-faber-medium", "pt_BR-edresson-low"}; !reflect.DeepEqual(keys, want) {
		t.Errorf("ForLanguage(pt-PT) = %v, want %v", keys, want)
	}
	e, _ := c.Lookup("pt_PT-tugão-medium")
	if e.Name != "pt_PT-tugao-medium" || e.Lang != "pt-PT" || e.Size != 1010 || e.LangName != "Portuguese (Portugal)" {
		t.Errorf("entry %+v", e)
	}
	if u := c.URL(e.Files[0].Path); u != "https://huggingface.co/rhasspy/piper-voices/resolve/"+rev+"/pt/pt_PT/tug%C3%A3o/medium/pt_PT-tug%C3%A3o-medium.onnx" {
		t.Errorf("URL %s", u)
	}
	if f, _ := c.Lookup("pt_BR-faber-medium"); f.License.Terms != "CC0" || !reflect.DeepEqual(f.License.Restrictions, []string{RestrictBaseHifiTTS}) || f.License.Restricted() {
		t.Errorf("faber license %+v", f.License)
	}
	if ed, _ := c.Lookup("pt_BR-edresson-low"); !reflect.DeepEqual(ed.License.Restrictions, []string{RestrictAttribution, RestrictBaseRyan}) || !ed.License.Restricted() {
		t.Errorf("edresson restrictions %v", ed.License.Restrictions)
	}
	if tug, _ := c.Lookup("pt_PT-tugão-medium"); !reflect.DeepEqual(tug.License.Restrictions, []string{RestrictUnknown}) {
		t.Errorf("a voice without a model card: %v", tug.License.Restrictions)
	}
	if len(c.Languages()) != 2 {
		t.Errorf("languages %v", c.Languages())
	}
}

func TestParseCard(t *testing.T) {
	alan := "# Model card for alan (medium)\n\n## Dataset\n\n* URL: https://example.org/apope\n* License: All rights reserved (\"Copyright 2022\"). **Not licensed for commercial use.**\n\n## Training\n\nFinetuned from the rdh base model.\n"
	l := ParseCard(alan)
	if !reflect.DeepEqual(l.Restrictions, []string{RestrictAllRights, RestrictNonCommercial}) || strings.Contains(l.Terms, "**") {
		t.Errorf("alan %+v", l)
	}
	if l := ParseCard("## Dataset\n* License: CC BY-NC-SA 4.0\n## Training\nFinetuned from lessac.\n"); !reflect.DeepEqual(l.Restrictions,
		[]string{RestrictNonCommercial, RestrictShareAlike, RestrictAttribution, RestrictBaseLessac}) {
		t.Errorf("nc-sa %v", l.Restrictions)
	}
	if l := ParseCard("## Dataset\n* License: public domain\n"); len(l.Restrictions) != 0 {
		t.Errorf("public domain %v", l.Restrictions)
	}
}

func TestNames(t *testing.T) {
	for in, want := range map[string]string{"pt_PT-tugão-medium": "pt_PT-tugao-medium", "de_DE-thorsten-high": "de_DE-thorsten-high",
		"../x": "x", "a b/c": "a-b-c", "zh_CN-huayan-medium": "zh_CN-huayan-medium"} {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
	if Target("pt_PT-tugão-medium") != "pt_pt-tugao-medium" {
		t.Error(Target("pt_PT-tugão-medium"))
	}
	for h, ok := range map[string]bool{"huggingface.co": true, "cas-bridge.xethub.hf.co": true, "cdn-lfs.huggingface.co": true,
		"evilhuggingface.co": false, "huggingface.co.example.org": false, "hf.co": true, "example.org": false} {
		if AllowedHost(h) != ok {
			t.Errorf("AllowedHost(%q) != %v", h, ok)
		}
	}
	if PersonalDir(func(string) string { return "" }, "/home/p") != "/home/p/.local/share/basalt/voices" ||
		PersonalDir(func(k string) string { return map[string]string{"XDG_DATA_HOME": "/d"}[k] }, "/home/p") != "/d/basalt/voices" ||
		PersonalDir(func(k string) string { return map[string]string{"XDG_DATA_HOME": "rel"}[k] }, "/home/p") != "/home/p/.local/share/basalt/voices" {
		t.Error("PersonalDir")
	}
}

const settingsJSON = `{"audio": {"sample_rate": 22050, "quality": "medium"}, "language": {"code": "pt_BR"}, "dataset": "faber", "phoneme_id_map": {"a": [1]}}`

// voiceFiles writes NAME.onnx (looks like ONNX, 1 MiB) and its settings.
func voiceFiles(t *testing.T, dir, name, settings string) string {
	t.Helper()
	b := make([]byte, MinModelBytes)
	b[0] = 0x08
	p := filepath.Join(dir, name+".onnx")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if settings != "" {
		if err := os.WriteFile(p+".json", []byte(settings), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestImportListRemove(t *testing.T) {
	src, dir := t.TempDir(), filepath.Join(t.TempDir(), "voices")
	model := voiceFiles(t, src, "my voice", settingsJSON)
	name, s, err := Import(dir, model, nil)
	if err != nil || name != "pt_BR-my-voice" || s.Lang != "pt-BR" || s.Quality != "medium" {
		t.Fatalf("Import = %q %+v %v", name, s, err)
	}
	if _, _, err := Import(dir, model, nil); !errors.Is(err, ErrExists) {
		t.Errorf("a second import: %v", err)
	}
	if _, _, err := Import(dir, voiceFiles(t, src, "pt_BR-taken", settingsJSON), func(n string) bool { return n == "pt_BR-taken" }); !errors.Is(err, ErrExists) {
		t.Errorf("a name installed for everyone: %v", err)
	}
	if _, _, err := Import(dir, voiceFiles(t, src, "nojson", ""), nil); !errors.Is(err, ErrNoSettings) {
		t.Errorf("no settings: %v", err)
	}
	bad := voiceFiles(t, src, "pt_BR-notonnx", settingsJSON)
	if err := os.WriteFile(bad, make([]byte, MinModelBytes), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Import(dir, bad, nil); !errors.Is(err, ErrNotVoice) {
		t.Errorf("not ONNX: %v", err)
	}
	if _, _, err := Import(dir, voiceFiles(t, src, "pt_BR-nomap", `{"audio": {"sample_rate": 1}, "language": {"code": "pt_BR"}}`), nil); err == nil {
		t.Error("a settings file without a phoneme map was accepted")
	}
	l := List(dir)
	if len(l) != 1 || l[0].Name != "pt_BR-my-voice" || l[0].Sidecar.Source != SourceFile || l[0].Size != MinModelBytes+int64(len(settingsJSON)) {
		t.Fatalf("List = %+v", l)
	}
	if err := Remove(dir, "pt_BR-my-voice"); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("left after Remove: %v", ents)
	}
	if err := Remove(dir, "../x"); err == nil {
		t.Error("Remove took a path")
	}
}

// TestHelperGetter stands in for basalt-voice-get in the Downloads tests.
func TestHelperGetter(t *testing.T) {
	if os.Getenv("VOICES_HELPER") == "" {
		return
	}
	fmt.Println(`{"state":"downloading","bytes":500,"total":1010}`)
	if n := os.Getenv("VOICES_HELPER_STATE"); n != "" {
		// Fail with the network the first time, succeed the second.
		if _, err := os.Stat(n); err != nil {
			_ = os.WriteFile(n, nil, 0o644)
			os.Exit(3)
		}
	}
	code := 0
	fmt.Sscan(os.Getenv("VOICES_HELPER"), &code)
	if code == 99 {
		time.Sleep(time.Minute)
	}
	os.Exit(code)
}

func helper(code, state string) func(ctx context.Context, name string, args ...string) *exec.Cmd {
	return func(ctx context.Context, name string, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=TestHelperGetter")
		cmd.Env = append(os.Environ(), "VOICES_HELPER="+code, "VOICES_HELPER_STATE="+state)
		return cmd
	}
}

func runJob(t *testing.T, d *Downloads, cancel bool) Job {
	t.Helper()
	done := make(chan Job, 1)
	d.OnDone = func(j Job) { done <- j }
	e := Entry{Key: "pt_BR-faber-medium", Name: "pt_BR-faber-medium", Size: 1010}
	if _, err := d.Start(e); err != nil {
		t.Fatal(err)
	}
	if cancel {
		time.Sleep(300 * time.Millisecond)
		d.Cancel(e.Key)
	}
	select {
	case j := <-done:
		return j
	case <-time.After(30 * time.Second):
		t.Fatal("the job did not end")
	}
	return Job{}
}

func TestDownloads(t *testing.T) {
	var mu sync.Mutex
	changes := 0
	mk := func(code, state string) *Downloads {
		return &Downloads{Program: "basalt-voice-get", Dir: t.TempDir(), Command: helper(code, state), RetryEvery: 10 * time.Millisecond,
			Online: func() bool { return true }, OnChange: func() { mu.Lock(); changes++; mu.Unlock() }}
	}
	if j := runJob(t, mk("0", ""), false); j.State != StateDone || j.Bytes != 1010 || j.Attempts != 1 {
		t.Errorf("done: %+v", j)
	}
	if j := runJob(t, mk("4", ""), false); j.State != StateFailed || j.Error != ErrChecksum {
		t.Errorf("checksum: %+v", j)
	}
	// The network fails once: the job waits, then resumes by itself.
	if j := runJob(t, mk("0", filepath.Join(t.TempDir(), "once")), false); j.State != StateDone || j.Attempts != 2 {
		t.Errorf("network then done: %+v", j)
	}
	if j := runJob(t, mk("99", ""), true); j.State != StateCancelled {
		t.Errorf("cancel: %+v", j)
	}
	mu.Lock()
	defer mu.Unlock()
	if changes == 0 {
		t.Error("no change was reported")
	}
}
