package voices

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// Where a voice came from.
const (
	SourceSystem  = "system"  // installed for everyone (basalt-voice's manifest, an administrator)
	SourceCatalog = "catalog" // added by the person from the public Piper catalog
	SourceFile    = "file"    // added by the person from a voice file they had
)

// PersonalDir is the person's own voices directory:
// $XDG_DATA_HOME/basalt/voices, else ~/.local/share/basalt/voices.
func PersonalDir(getenv func(string) string, home string) string {
	if d := getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "basalt", "voices")
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "share", "basalt", "voices")
}

// Limits of a voice file (a Piper voice is 5 to 120 MB; its settings a
// few KB).
const (
	MaxModelBytes    = 400 << 20
	MinModelBytes    = 1 << 20
	MaxSettingsBytes = 1 << 20
)

var reName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$`)

// ValidName reports whether name can be a voice's name (the file name
// without .onnx; the same rule as the settings file).
func ValidName(name string) bool {
	return reName.MatchString(name) && !strings.HasSuffix(name, ".json")
}

// Sidecar is what Basalt keeps next to a person's voice
// (NAME.source.json): where it came from and its license as the model
// card stated it when it was added.
type Sidecar struct {
	Source   string    `json:"source"` // catalog or file
	Key      string    `json:"key,omitempty"`
	Repo     string    `json:"repo,omitempty"`
	Revision string    `json:"revision,omitempty"`
	Added    time.Time `json:"added"`
	License  License   `json:"license"`
}

// SidecarPath is the sidecar of a voice.
func SidecarPath(dir, name string) string { return filepath.Join(dir, name+".source.json") }

// ReadSidecar reads a voice's sidecar.
func ReadSidecar(dir, name string) (Sidecar, error) {
	var s Sidecar
	b, err := os.ReadFile(SidecarPath(dir, name))
	if err != nil {
		return s, err
	}
	if len(b) > 256<<10 {
		return s, errors.New("sidecar too large")
	}
	err = json.Unmarshal(b, &s)
	return s, err
}

// WriteSidecar writes a voice's sidecar (atomically, mode 0644).
func WriteSidecar(dir, name string, s Sidecar) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(SidecarPath(dir, name), append(b, '\n'), 0o644)
}

func writeAtomic(path string, b []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Settings is what Basalt reads of a voice's settings file
// (NAME.onnx.json): its language, quality and dataset name. Nothing else
// of it is used by the daemon.
type Settings struct {
	Lang       string `json:"lang"`
	Quality    string `json:"quality"`
	Dataset    string `json:"dataset"`
	SampleRate int    `json:"sample_rate"`
}

// ReadSettings parses a voice's settings file.
func ReadSettings(path string) (Settings, error) {
	var s Settings
	st, err := os.Stat(path)
	if err != nil {
		return s, err
	}
	if !st.Mode().IsRegular() || st.Size() > MaxSettingsBytes {
		return s, errors.New("not a voice settings file")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	var raw struct {
		Audio struct {
			SampleRate int    `json:"sample_rate"`
			Quality    string `json:"quality"`
		} `json:"audio"`
		Language struct {
			Code string `json:"code"`
		} `json:"language"`
		Espeak struct {
			Voice string `json:"voice"`
		} `json:"espeak"`
		Dataset      string          `json:"dataset"`
		PhonemeIDMap json.RawMessage `json:"phoneme_id_map"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return s, fmt.Errorf("the settings file is not JSON: %w", err)
	}
	if len(raw.PhonemeIDMap) == 0 || raw.Audio.SampleRate <= 0 {
		return s, errors.New("not a Piper voice's settings file (no phoneme map or sample rate)")
	}
	code := raw.Language.Code
	if code == "" {
		code = raw.Espeak.Voice
	}
	s.Lang = i18n.Tag(strings.ReplaceAll(code, "_", "-"))
	if s.Lang == "" {
		return s, errors.New("the settings file names no language")
	}
	s.Quality, s.Dataset, s.SampleRate = clip(raw.Audio.Quality, 20), clip(raw.Dataset, 60), raw.Audio.SampleRate
	return s, nil
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// onnxLooksValid: an ONNX model is a protobuf ModelProto, whose first
// field is ir_version (field 1, varint: tag byte 0x08). A cheap check
// that the file is meant for the synthesizer and not something else
// renamed; the synthesizer's own parser runs confined (see docs/voice.md).
func onnxLooksValid(f *os.File) bool {
	b := make([]byte, 1)
	if _, err := f.ReadAt(b, 0); err != nil {
		return false
	}
	return b[0] == 0x08
}

// Import errors the shell says in the person's language.
var (
	ErrNotVoice   = errors.New("not a Piper voice")
	ErrNoSettings = errors.New("the voice's settings file (NAME.onnx.json) is not next to it")
	ErrExists     = errors.New("a voice of that name is already installed")
	ErrTooLarge   = errors.New("the file is too large for a voice")
)

// Import copies a voice the person has (MODEL.onnx and MODEL.onnx.json
// next to it) into dir under its name, with a sidecar that says it came
// from a file and that its license is not known to Basalt. taken reports
// whether a name is already used (a voice installed for everyone).
func Import(dir, model string, taken func(string) bool) (string, Settings, error) {
	var s Settings
	if !strings.HasSuffix(model, ".onnx") || !filepath.IsAbs(model) {
		return "", s, ErrNotVoice
	}
	settings := model + ".json"
	s, err := ReadSettings(settings)
	if errors.Is(err, os.ErrNotExist) {
		return "", s, ErrNoSettings
	}
	if err != nil {
		return "", s, err
	}
	// The name starts with the voice's language ("pt_BR-..."), as the
	// catalog's names do: the voice service and the settings read the
	// language from it.
	name := SafeName(strings.TrimSuffix(filepath.Base(model), ".onnx"))
	if i18n.Tag(strings.SplitN(name, "-", 2)[0]) != s.Lang {
		name = SafeName(strings.ReplaceAll(s.Lang, "-", "_") + "-" + name)
	}
	if !ValidName(name) {
		return "", s, ErrNotVoice
	}
	if (taken != nil && taken(name)) || exists(filepath.Join(dir, name+".onnx")) {
		return "", s, ErrExists
	}
	in, err := os.Open(model)
	if err != nil {
		return "", s, err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return "", s, ErrNotVoice
	}
	if st.Size() > MaxModelBytes {
		return "", s, ErrTooLarge
	}
	if st.Size() < MinModelBytes || !onnxLooksValid(in) {
		return "", s, ErrNotVoice
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", s, err
	}
	sb, err := os.ReadFile(settings)
	if err != nil {
		return "", s, err
	}
	if err := copyAtomic(filepath.Join(dir, name+".onnx"), in, st.Size()); err != nil {
		return "", s, err
	}
	if err := writeAtomic(filepath.Join(dir, name+".onnx.json"), sb, 0o644); err != nil {
		os.Remove(filepath.Join(dir, name+".onnx"))
		return "", s, err
	}
	sc := Sidecar{Source: SourceFile, Added: time.Now().UTC(), License: License{Restrictions: []string{RestrictUnknown}}}
	if err := WriteSidecar(dir, name, sc); err != nil {
		return "", s, err
	}
	return name, s, nil
}

func copyAtomic(path string, in io.Reader, size int64) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	n, err := io.Copy(tmp, io.LimitReader(in, size+1))
	if err == nil && n != size {
		err = errors.New("the file changed while it was copied")
	}
	if err == nil {
		err = tmp.Chmod(0o644)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// Remove deletes a person's voice: the model, its settings, its sidecar
// and a partial download.
func Remove(dir, name string) error {
	if !ValidName(name) {
		return errors.New("bad voice name")
	}
	if !exists(filepath.Join(dir, name+".onnx")) && !exists(SidecarPath(dir, name)) {
		return os.ErrNotExist
	}
	var first error
	for _, f := range []string{name + ".onnx", name + ".onnx.json", name + ".source.json", name + ".onnx.part", name + ".onnx.json.part"} {
		if err := os.Remove(filepath.Join(dir, f)); err != nil && !errors.Is(err, os.ErrNotExist) && first == nil {
			first = err
		}
	}
	return first
}

// Personal is a voice in the person's directory.
type Personal struct {
	Name     string   `json:"name"`
	Settings Settings `json:"settings"`
	Size     int64    `json:"size"`
	Sidecar  Sidecar  `json:"sidecar"`
}

// List reads the person's voices (a model with its settings file; the
// sidecar when there is one).
func List(dir string) []Personal {
	ents, _ := os.ReadDir(dir)
	var out []Personal
	for _, e := range ents {
		n := e.Name()
		if !strings.HasSuffix(n, ".onnx") || !e.Type().IsRegular() {
			continue
		}
		name := strings.TrimSuffix(n, ".onnx")
		if !ValidName(name) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		s, err := ReadSettings(filepath.Join(dir, n+".json"))
		if err != nil {
			continue
		}
		p := Personal{Name: name, Settings: s, Size: info.Size()}
		if sc, err := ReadSidecar(dir, name); err == nil {
			p.Sidecar = sc
		} else {
			p.Sidecar = Sidecar{Source: SourceFile, License: License{Restrictions: []string{RestrictUnknown}}}
		}
		if st, err := os.Stat(filepath.Join(dir, n+".json")); err == nil {
			p.Size += st.Size()
		}
		out = append(out, p)
	}
	return out
}
