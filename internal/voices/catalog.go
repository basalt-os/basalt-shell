// Package voices is the daemon's side of the person's text-to-speech
// voices (Settings, Voice, "Voices"): the snapshot of the public Piper
// voice catalog that basalt-voice ships (index and model cards at one
// pinned revision, no voice), what each model card says about the
// voice's license and dataset, the voices a person added for themselves
// in their own data directory, and the download of a catalog voice the
// person chose and confirmed (run by basalt-voice-get in its own SELinux
// domain; this package only starts it and follows its progress).
//
// A person's voice is theirs: it lives in $XDG_DATA_HOME/basalt/voices
// (~/.local/share/basalt/voices), never in /usr or /var, and Basalt never
// redistributes it. Voices for everyone come from basalt-voice's manifest
// through the system's consented downloads (internal/models).
package voices

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// Paths of Basalt OS (variables for tests).
var (
	// CatalogDir holds basalt-voice's catalog snapshot: voices.json,
	// model-cards.json and REVISION.
	CatalogDir = "/usr/share/basalt-voice/catalog"
	// Getter is the downloader of a catalog voice.
	Getter = "/usr/libexec/basalt-shell/basalt-voice-get"
)

// Hosts a catalog download may reach: the catalog's host, and the hosts
// it redirects large files to.
const CatalogHost = "huggingface.co"

// AllowedHost reports whether a download may connect to host (https
// only, checked by the caller): huggingface.co, hf.co and their
// subdomains (the file storage the catalog redirects to).
func AllowedHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	for _, d := range []string{"huggingface.co", "hf.co"} {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

// File is one file of a catalog voice, with the size and MD5 the index
// gives for it.
type File struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	MD5  string `json:"md5"`
}

// Entry is one voice of the catalog.
type Entry struct {
	Key      string  `json:"key"`     // the catalog's key: pt_BR-faber-medium
	Name     string  `json:"name"`    // the file name it is saved under (SafeName of the key)
	Speaker  string  `json:"speaker"` // the voice's own name: faber
	Lang     string  `json:"lang"`    // language tag: pt-BR
	LangName string  `json:"lang_name"`
	Quality  string  `json:"quality"` // x_low, low, medium, high
	Speakers int     `json:"speakers"`
	Size     int64   `json:"size"`  // the model and its settings file
	Files    []File  `json:"files"` // the model (.onnx) and its settings (.onnx.json)
	License  License `json:"license"`
}

// Catalog is the snapshot.
type Catalog struct {
	Repo     string           `json:"repo"`
	Revision string           `json:"revision"`
	SHA256   string           `json:"sha256"`
	Entries  map[string]Entry `json:"-"`
}

// rawVoice is a voice of voices.json as published.
type rawVoice struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Language struct {
		Code           string `json:"code"`
		NameEnglish    string `json:"name_english"`
		CountryEnglish string `json:"country_english"`
	} `json:"language"`
	Quality     string `json:"quality"`
	NumSpeakers int    `json:"num_speakers"`
	Files       map[string]struct {
		Size int64  `json:"size_bytes"`
		MD5  string `json:"md5_digest"`
	} `json:"files"`
}

// LoadCatalog reads the snapshot in dir.
func LoadCatalog(dir string) (*Catalog, error) {
	rev, err := os.ReadFile(filepath.Join(dir, "REVISION"))
	if err != nil {
		return nil, err
	}
	f := strings.Fields(string(rev))
	if len(f) != 3 || len(f[1]) != 40 || len(f[2]) != 64 || strings.Count(f[0], "/") != 1 {
		return nil, errors.New("bad catalog REVISION")
	}
	c := &Catalog{Repo: f[0], Revision: f[1], SHA256: f[2], Entries: map[string]Entry{}}
	b, err := os.ReadFile(filepath.Join(dir, "voices.json"))
	if err != nil {
		return nil, err
	}
	var raw map[string]rawVoice
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("catalog index: %w", err)
	}
	cards := map[string]string{}
	if b, err := os.ReadFile(filepath.Join(dir, "model-cards.json")); err == nil {
		_ = json.Unmarshal(b, &cards)
	}
	for key, v := range raw {
		if key == "" || v.Language.Code == "" {
			continue
		}
		e := Entry{Key: key, Name: SafeName(key), Speaker: v.Name, Lang: i18n.Tag(v.Language.Code), Quality: v.Quality,
			Speakers: v.NumSpeakers, LangName: v.Language.NameEnglish}
		if v.Language.CountryEnglish != "" {
			e.LangName += " (" + v.Language.CountryEnglish + ")"
		}
		if e.Lang == "" {
			e.Lang = strings.ReplaceAll(v.Language.Code, "_", "-")
		}
		var model, settings *File
		for p, fi := range v.Files {
			fl := File{Path: p, Size: fi.Size, MD5: strings.ToLower(fi.MD5)}
			switch {
			case strings.HasSuffix(p, ".onnx"):
				model = &fl
			case strings.HasSuffix(p, ".onnx.json"):
				settings = &fl
			}
		}
		if model == nil || settings == nil || !validMD5(model.MD5) || !validMD5(settings.MD5) || !safePath(model.Path) || !safePath(settings.Path) {
			continue
		}
		e.Files = []File{*model, *settings}
		e.Size = model.Size + settings.Size
		e.License = ParseCard(cards[key])
		c.Entries[key] = e
	}
	if len(c.Entries) == 0 {
		return nil, errors.New("the catalog lists no voice")
	}
	return c, nil
}

func validMD5(s string) bool {
	if len(s) != 32 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// safePath: a relative path inside the repository, no "..".
func safePath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") {
		return false
	}
	for _, s := range strings.Split(p, "/") {
		if s == "" || s == "." || s == ".." {
			return false
		}
	}
	return true
}

// Lookup finds a voice by its key.
func (c *Catalog) Lookup(key string) (Entry, bool) {
	e, ok := c.Entries[key]
	return e, ok
}

// URL is the pinned download address of a file of the catalog.
func (c *Catalog) URL(path string) string {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return "https://" + CatalogHost + "/" + c.Repo + "/resolve/" + c.Revision + "/" + strings.Join(parts, "/")
}

var qualityRank = map[string]int{"high": 0, "medium": 1, "low": 2, "x_low": 3}

// ForLanguage lists the voices of a language (by its base: pt-BR lists
// pt_BR and pt_PT voices), the same region first, then by quality and
// name.
func (c *Catalog) ForLanguage(tag string) []Entry {
	base := i18n.Base(tag)
	want := i18n.Tag(tag)
	var out []Entry
	for _, e := range c.Entries {
		if i18n.Base(e.Lang) == base {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Lang == want) != (b.Lang == want) {
			return a.Lang == want
		}
		if a.Lang != b.Lang {
			return a.Lang < b.Lang
		}
		qa, qb := rank(a.Quality), rank(b.Quality)
		if qa != qb {
			return qa < qb
		}
		return a.Key < b.Key
	})
	return out
}

func rank(q string) int {
	if r, ok := qualityRank[q]; ok {
		return r
	}
	return len(qualityRank)
}

// Language is a language of the catalog and how many voices it has.
type Language struct {
	Tag    string `json:"tag"`
	Name   string `json:"name"`
	Voices int    `json:"voices"`
}

// Languages lists the catalog's languages (by tag), by name.
func (c *Catalog) Languages() []Language {
	m := map[string]*Language{}
	for _, e := range c.Entries {
		l, ok := m[e.Lang]
		if !ok {
			l = &Language{Tag: e.Lang, Name: e.LangName}
			m[e.Lang] = l
		}
		l.Voices++
	}
	out := make([]Language, 0, len(m))
	for _, l := range m {
		out = append(out, *l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// latin folds the accented Latin letters of catalog keys ("tugão") to
// ASCII: voice names in the settings file are ASCII.
var latin = map[rune]string{
	'à': "a", 'á': "a", 'â': "a", 'ã': "a", 'ä': "a", 'å': "a", 'ç': "c", 'è': "e", 'é': "e", 'ê': "e", 'ë': "e",
	'ì': "i", 'í': "i", 'î': "i", 'ï': "i", 'ñ': "n", 'ò': "o", 'ó': "o", 'ô': "o", 'õ': "o", 'ö': "o", 'ø': "o",
	'ù': "u", 'ú': "u", 'û': "u", 'ü': "u", 'ý': "y", 'ÿ': "y", 'ß': "ss", 'æ': "ae", 'œ': "oe", 'ł': "l", 'š': "s",
	'ž': "z", 'č': "c", 'ř': "r", 'ě': "e", 'ů': "u", 'ő': "o", 'ű': "u", 'ș': "s", 'ț': "t", 'ğ': "g", 'ı': "i",
	'À': "A", 'Á': "A", 'Â': "A", 'Ã': "A", 'Ä': "A", 'Ç': "C", 'É': "E", 'Ê': "E", 'Í': "I", 'Ó': "O", 'Ô': "O",
	'Õ': "O", 'Ö': "O", 'Ú': "U", 'Ü': "U", 'Ñ': "N",
}

// SafeName is the file name a voice is saved under: the key with accented
// Latin letters folded to ASCII and any other character outside
// [A-Za-z0-9._-] as "-" ("pt_PT-tugão-medium" is "pt_PT-tugao-medium").
func SafeName(key string) string {
	var b strings.Builder
	for _, r := range key {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			if s, ok := latin[r]; ok {
				b.WriteString(s)
			} else {
				b.WriteByte('-')
			}
		}
	}
	s := strings.TrimLeft(b.String(), "._-")
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

// Target is a voice's name as the approval gate's request carries it
// (lower case: [a-z0-9._-]).
func Target(key string) string { return strings.ToLower(SafeName(key)) }
