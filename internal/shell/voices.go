package shell

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/basalt-os/basalt-shell/internal/gateclient"
	"github.com/basalt-os/basalt-shell/internal/host"
	"github.com/basalt-os/basalt-shell/internal/i18n"
	"github.com/basalt-os/basalt-shell/internal/models"
	"github.com/basalt-os/basalt-shell/internal/voice"
	"github.com/basalt-os/basalt-shell/internal/voiceprefs"
	"github.com/basalt-os/basalt-shell/internal/voices"
)

// The person's voices (Settings, Voice, "Voices"; docs/voice.md): the
// installed voices per language with their source and license, which
// voice each answer language uses, a test, and adding a voice: one of
// basalt-voice's manifest for everyone (the consented system downloads,
// models.download), a voice of the public Piper catalog for the person
// only (voices.add: after the person saw its license and confirmed;
// downloaded by basalt-voice-get into their own data directory), or a
// voice file they already have (voices.import).
//
// Only the person changes them, in Settings or the shell UI: an agent can
// neither list the catalog nor add, import, remove, test or choose a
// voice, nor start a download; it may read whether spoken answers are
// available (voice.status). Additions and removals are refused right
// after agent input, like the other settings writes.

// ManifestPath is basalt-voice's model manifest (the license labels of
// the voices installed for everyone).
var ManifestPath = "/usr/share/basalt-voice/models.manifest"

type voicesState struct {
	mu      sync.Mutex
	cat     *voices.Catalog
	catErr  error
	catMod  time.Time
	catPath string
	// spoken caches spokenAvailable for a few seconds: voice.status may be
	// polled, and each answer asks the voice service.
	spoken   bool
	spokenAt time.Time
}

// WireVoices sets up the person's catalog downloads (main).
func (c *Core) WireVoices() {
	c.VoiceDownloads = &voices.Downloads{Program: voices.Getter, Dir: c.voicesDir(), Catalog: voices.CatalogDir,
		Online: models.HasRoute, RetryEvery: 15 * time.Second, MaxAttempts: 40}
	c.VoiceDownloads.OnChange = func() { c.Broadcast("voices", c.voicesJobs()) }
	c.VoiceDownloads.OnDone = c.voiceDownloadDone
}

// voicesDir is the person's own voices directory.
func (c *Core) voicesDir() string {
	return voices.PersonalDir(os.Getenv, homeOf(c.ConfigDir))
}

// Restorecon relabels a path (a variable for tests).
var Restorecon = "/usr/sbin/restorecon"

// ensureVoicesDir makes the person's voices directory. With the Basalt
// policy the daemon's own mkdir gives it its type (basalt_user_voice_t,
// the only home directory the downloader may write and the synthesizer
// may read); one made earlier by hand gets it from restorecon.
func (c *Core) ensureVoicesDir() error {
	dir := c.voicesDir()
	if dir == "" {
		return errors.New("no home directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	buf := make([]byte, 256)
	if n, err := syscall.Getxattr(dir, "security.selinux", buf); err == nil && n > 0 &&
		!strings.Contains(string(buf[:n]), "basalt_user_voice_t") {
		if _, err := os.Stat("/sys/fs/selinux/enforce"); err == nil {
			_ = host.Command(Restorecon, "-R", dir).Run()
		}
	}
	return nil
}

func (c *Core) voicesJobs() map[string]any {
	if c.VoiceDownloads == nil {
		return map[string]any{"jobs": []voices.Job{}}
	}
	return map[string]any{"jobs": c.VoiceDownloads.Jobs()}
}

// catalog is the snapshot of the Piper voice catalog (read again when it
// changed on disk: a package update).
func (c *Core) catalog() (*voices.Catalog, error) {
	vs := &c.voicesSt
	vs.mu.Lock()
	defer vs.mu.Unlock()
	path := filepath.Join(voices.CatalogDir, "REVISION")
	var mod time.Time
	if st, err := os.Stat(path); err == nil {
		mod = st.ModTime()
	}
	if (vs.cat != nil || vs.catErr != nil) && vs.catPath == path && mod.Equal(vs.catMod) {
		return vs.cat, vs.catErr
	}
	vs.cat, vs.catErr = voices.LoadCatalog(voices.CatalogDir)
	vs.catMod, vs.catPath = mod, path
	return vs.cat, vs.catErr
}

// licenseNotes says what a voice's license restricts, in plain words.
func licenseNotes(l voices.License) []string {
	var out []string
	for _, r := range l.Restrictions {
		switch r {
		case voices.RestrictNonCommercial:
			out = append(out, i18n.UI("The publisher says: not for commercial use."))
		case voices.RestrictAllRights:
			out = append(out, i18n.UI("The publisher says: all rights reserved. The model card grants no license to use this voice."))
		case voices.RestrictAttribution:
			out = append(out, i18n.UI("The data's license asks for attribution: name its source if you share what this voice says."))
		case voices.RestrictShareAlike:
			out = append(out, i18n.UI("The data's license is share-alike: what is made from it keeps the same license."))
		case voices.RestrictResearch:
			out = append(out, i18n.UI("The publisher says: for research use."))
		case voices.RestrictBaseLessac:
			out = append(out, i18n.UI("It was fine-tuned from the lessac voice, whose data may not be used commercially."))
		case voices.RestrictBaseRyan:
			out = append(out, i18n.UI("It was fine-tuned from the ryan voice, whose data is CC BY-NC-SA: not for commercial use."))
		case voices.RestrictBaseHifiTTS:
			out = append(out, i18n.UI("It was fine-tuned from the hifi_tts_92 voice, whose data (Hi-Fi TTS) is CC BY 4.0: attribution required."))
		case voices.RestrictUnknown:
			out = append(out, i18n.UI("No license is stated. Basalt does not know the terms of this voice."))
		}
	}
	return out
}

// licenseView is a license for the Voices section. published: the terms
// are the publisher's own words (a catalog voice's model card), shown as
// written and marked as such; otherwise they are Basalt's sentence, in
// the desktop's language.
func licenseView(l voices.License, published bool) map[string]any {
	return map[string]any{"terms": l.Terms, "dataset": l.Dataset, "training": l.Training, "restrictions": l.Restrictions,
		"notes": licenseNotes(l), "restricted": l.Restricted(), "card": l.Card, "published": published && l.Terms != ""}
}

// manifestLicenses reads the license labels of basalt-voice's manifest.
func manifestLicenses() map[string]string {
	out := map[string]string{}
	b, err := os.ReadFile(ManifestPath)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) >= 5 && !strings.HasPrefix(f[0], "#") {
			out[f[0]] = f[3]
		}
	}
	return out
}

// systemLicense says a manifest label in words.
func systemLicense(label string) voices.License {
	switch label {
	case "public-domain-data":
		return voices.License{Terms: i18n.UI("Trained on public-domain data")}
	case "cc0-data":
		return voices.License{Terms: i18n.UI("Trained on CC0 data (public domain dedication)")}
	case "":
		return voices.License{Terms: i18n.UI("Installed by your administrator")}
	}
	return voices.License{Terms: label}
}

// voiceQuality is the quality word of a Piper voice's name
// ("en_US-ljspeech-medium" is medium).
func voiceQuality(name string) string {
	parts := strings.Split(name, "-")
	q := parts[len(parts)-1]
	switch q {
	case "x_low", "low", "medium", "high":
		return q
	}
	return ""
}

// personalDownloads reports whether this person may download a catalog
// voice: the administrator lets people add voices (voice.conf) and lets
// this person download models (models.conf: everyone, or an
// administrator under "administrators"). A catalog download needs no
// administrator's password: it is the person's own data.
func (c *Core) personalDownloads(m voice.Models) (bool, string) {
	if !m.PersonalVoices {
		return false, i18n.UI("Your administrator does not allow voices of your own on this computer.")
	}
	if c.VoiceDownloads == nil {
		return false, i18n.UI("Voice downloads are not available.")
	}
	if c.Models != nil {
		if _, ask := c.Models.Ask(); ask != models.AskPerson {
			return false, i18n.UI("Downloads are turned off for you on this computer. Your administrator decides which voices are installed.")
		}
	}
	return true, ""
}

// VoicesList is the Voices section's data: the installed voices, which
// one each answer language uses, the person's downloads, and for the
// answer language without a voice, what the catalog has for it.
func (c *Core) VoicesList(ctx context.Context) map[string]any {
	eff := c.refreshPrefs()
	m := c.voiceModels(ctx)
	c.prefs.mu.Lock()
	chosen := map[string]string{}
	for k, v := range c.prefs.prefs.Voices {
		chosen[k] = v
	}
	c.prefs.mu.Unlock()
	labels := manifestLicenses()
	mine := map[string]voices.Personal{}
	for _, p := range voices.List(c.voicesDir()) {
		mine[p.Name] = p
	}
	inUse := map[string]string{} // language -> the voice it speaks with
	installed := []map[string]any{}
	for _, v := range m.Voices {
		lang := v.Lang
		src, lic, quality := voices.SourceSystem, systemLicense(labels[v.Name]), voiceQuality(v.Name)
		published := false
		if p, ok := mine[v.Name]; ok && v.Personal {
			src, lic, published = p.Sidecar.Source, p.Sidecar.License, true
			if p.Settings.Lang != "" {
				lang = p.Settings.Lang
			}
			if p.Settings.Quality != "" {
				quality = p.Settings.Quality
			}
		}
		base := i18n.Base(lang)
		if _, ok := inUse[base]; !ok {
			if name, ok := voiceFor(voiceprefs.Effective{AnswerLang: base}, chosen, m); ok {
				inUse[base] = name
			}
		}
		installed = append(installed, map[string]any{"name": v.Name, "lang": lang, "lang_name": nativeName(lang),
			"quality": quality, "size_mb": v.SizeMB, "source": src, "license": licenseView(lic, published), "allowed": v.Allowed,
			"reason": v.Reason, "removable": v.Personal, "in_use": inUse[base] == v.Name})
	}
	answer, ok := voiceFor(eff, chosen, m)
	can, why := c.personalDownloads(m)
	out := map[string]any{
		"installed": installed, "chosen": chosen, "answer_language": eff.AnswerLang,
		"answer_language_name": nativeName(eff.AnswerLang), "answer_voice": answer, "spoken": eff.Spoken && ok,
		"tts": m.TTS, "personal_voices": m.PersonalVoices, "can_download": can, "download_note": why,
		"dir": c.voicesDir(),
	}
	for k, v := range c.voicesJobs() {
		out[k] = v
	}
	if cat, err := c.catalog(); err == nil {
		out["catalog_revision"] = cat.Revision
		if !ok {
			var names []string
			for _, e := range cat.ForLanguage(eff.AnswerLang) {
				names = append(names, e.Speaker+" ("+e.Lang+", "+e.Quality+")")
			}
			out["coverage"] = map[string]any{"lang": eff.AnswerLang, "count": len(names), "voices": names}
		}
	}
	return out
}

// VoicesCatalog lists the catalog's voices of a language (the answer
// language when lang is empty), with each one's license and dataset as
// its model card states them, and the catalog's languages.
func (c *Core) VoicesCatalog(ctx context.Context, lang string) (map[string]any, error) {
	cat, err := c.catalog()
	if err != nil {
		return nil, errors.New(i18n.UI("The voice catalog is not installed (package basalt-voice)."))
	}
	if lang == "" {
		lang = c.refreshPrefs().AnswerLang
	}
	if i18n.Tag(lang) == "" {
		return nil, errors.New("bad language")
	}
	m := c.voiceModels(ctx)
	have := map[string]bool{}
	for _, v := range m.Voices {
		have[v.Name] = true
	}
	var list []map[string]any
	for _, e := range cat.ForLanguage(lang) {
		list = append(list, map[string]any{"key": e.Key, "name": e.Name, "speaker": e.Speaker, "lang": e.Lang,
			"lang_name": e.LangName, "quality": e.Quality, "speakers": e.Speakers, "size": e.Size,
			"license": licenseView(e.License, true), "installed": have[e.Name], "host": voices.CatalogHost})
	}
	can, why := c.personalDownloads(m)
	// The languages by their own names where Basalt knows them (as the
	// page's other language buttons), else as the catalog names them.
	var langs []map[string]any
	for _, l := range cat.Languages() {
		name := l.Name
		for _, k := range i18n.Languages {
			if k.Tag == i18n.Tag(l.Tag) {
				name = k.Native
			}
		}
		langs = append(langs, map[string]any{"tag": l.Tag, "name": name, "voices": l.Voices})
	}
	return map[string]any{"lang": i18n.Tag(lang), "voices": list, "languages": langs, "revision": cat.Revision,
		"repo": cat.Repo, "can_download": can, "download_note": why}, nil
}

// voiceAddRequest is a catalog voice download as an approval gate
// request: the gate's model.download with the kind personal-voice; the
// preview is what the sheet showed (what, how big, from where, its
// license in plain words, for this person only).
func (c *Core) voiceAddRequest(e voices.Entry) gateclient.Proposal {
	mb := (e.Size + 1<<20 - 1) >> 20
	text := i18n.UI("Download the voice %s (%d MB) from %s for you only, into your own voices folder. It is checked against the catalog's size and checksum.", e.Key, mb, voices.CatalogHost)
	lines := []gateclient.Line{{Key: "models.download.consent", Args: map[string]any{"text": text}}}
	terms := e.License.Terms
	if terms == "" {
		terms = "-"
	}
	lines = append(lines, gateclient.Line{Key: "models.download.consent", Args: map[string]any{"text": i18n.UI("License as published: %s", terms)}})
	for _, n := range licenseNotes(e.License) {
		lines = append(lines, gateclient.Line{Key: "models.download.consent", Args: map[string]any{"text": n}})
	}
	pv := &gateclient.Preview{TitleKey: "models.download.title",
		TitleArgs: map[string]any{"kind": "personal-voice", "what": e.Key, "mb": mb, "host": voices.CatalogHost, "purpose": "settings"},
		Lines:     lines}
	return gateclient.Proposal{Calls: []gateclient.Call{{Action: "model.download",
		Args: map[string]any{"kind": "personal-voice", "what": voices.Target(e.Key), "purpose": "settings"}}},
		Preview: pv, OnBehalf: &gateclient.OnBehalf{Kind: "person"}}
}

// VoicesAdd starts the download of a catalog voice the person confirmed
// on the sheet (after its license). Where the approval gate decides model
// downloads, the confirmation is the person's decision there.
func (c *Core) VoicesAdd(ctx context.Context, key, by string) (any, error) {
	cat, err := c.catalog()
	if err != nil {
		return nil, errors.New(i18n.UI("The voice catalog is not installed (package basalt-voice)."))
	}
	e, ok := cat.Lookup(key)
	if !ok {
		return nil, errors.New(i18n.UI("No voice %s in the catalog.", key))
	}
	m := c.voiceModels(ctx)
	if can, why := c.personalDownloads(m); !can {
		return nil, errors.New(why)
	}
	for _, v := range m.Voices {
		if v.Name == e.Name {
			return nil, errors.New(i18n.UI("The voice %s is already installed.", e.Name))
		}
	}
	data := map[string]any{"kind": "personal-voice", "what": e.Key, "size": e.Size, "license": e.License.Terms,
		"restrictions": e.License.Restrictions, "revision": cat.Revision}
	start := func() error {
		if err := c.ensureVoicesDir(); err != nil {
			return err
		}
		_, _ = c.Audit.Append(actVoices, "apply", by, "voice download agreed: "+e.Key, data)
		c.Ledger.Append("model.download.consent", "allowed", "", data)
		_, err := c.VoiceDownloads.Start(e)
		return err
	}
	if c.gateMode("models") == gateEnforce {
		info, err := c.gateDecideThen(c.voiceAddRequest(e), "voice download: "+e.Key, start, func(err error) {
			_, _ = c.Audit.Append(actVoices, "fail", "daemon", "voice download not started after the approval: "+e.Key+" ("+err.Error()+")", data)
			c.Broadcast("notify", map[string]any{"summary": i18n.UI("The download did not start"),
				"body": i18n.UI("The download did not start: %s", err.Error()), "urgency": "normal",
				"app": i18n.UI("Voice and assistant"), "page": "voice"})
		})
		if err != nil {
			_, _ = c.Audit.Append(actVoices, "refuse", "gate", "voice download not started: "+err.Error(), data)
			return nil, err
		}
		return map[string]any{"gate": info, "key": e.Key, "target": e.Key}, nil
	}
	if err := start(); err != nil {
		return nil, err
	}
	j, _ := c.VoiceDownloads.Job(e.Key)
	return j, nil
}

// voiceDownloadDone records how a catalog download ended and tells the
// person.
func (c *Core) voiceDownloadDone(j voices.Job) {
	data := map[string]any{"kind": "personal-voice", "what": j.Key, "state": j.State, "error": j.Error, "bytes": j.Total, "attempts": j.Attempts}
	switch j.State {
	case voices.StateDone:
		_, _ = c.Audit.Append(actVoices, "apply", "daemon", "voice downloaded and verified: "+j.Key, data)
		c.Ledger.Append("model.download", "ok", "", data)
		c.Broadcast("notify", map[string]any{"summary": i18n.UI("The voice %s is ready", j.Name),
			"body": i18n.UI("Answers in %s can be spoken with it. Settings, Voice has a Test button.", nativeName(j.Lang)), "urgency": "normal",
			"app": i18n.UI("Voice and assistant"), "page": "voice"})
	case voices.StateFailed:
		_, _ = c.Audit.Append(actVoices, "fail", "daemon", "voice download failed: "+j.Key+" ("+j.Error+")", data)
		c.Ledger.Append("model.download", "error", "", data)
		c.Broadcast("notify", map[string]any{"summary": i18n.UI("The voice %s was not installed", j.Name),
			"body": voiceDownloadError(j), "urgency": "normal", "app": i18n.UI("Voice and assistant"), "page": "voice"})
	case voices.StateCancelled:
		_, _ = c.Audit.Append(actVoices, "decline", "ui", "voice download cancelled: "+j.Key, data)
	}
	c.Broadcast("voices", c.voicesJobs())
	c.Broadcast("voice-settings", c.VoiceSettings(context.Background()))
}

// voiceDownloadError says why a catalog download failed.
func voiceDownloadError(j voices.Job) string {
	switch j.Error {
	case voices.ErrNetwork:
		return i18n.UI("The server could not be reached. What was downloaded is kept: Add the voice again to resume.")
	case voices.ErrChecksum:
		return i18n.UI("A file did not match the catalog's size and checksum and was deleted. Nothing was installed.")
	case voices.ErrStorage:
		return i18n.UI("Your voices folder is not writable.")
	case voices.ErrUnknown:
		return i18n.UI("The catalog has no such voice.")
	}
	return i18n.UI("The download failed: %s", j.Message)
}

// takenBySystem reports whether name is a voice installed for everyone.
func takenBySystem(m voice.Models, name string) bool {
	for _, v := range m.Voices {
		if v.Name == name && !v.Personal {
			return true
		}
	}
	return false
}

// VoicesImport adds a voice file the person has (MODEL.onnx with
// MODEL.onnx.json next to it) to their voices.
func (c *Core) VoicesImport(ctx context.Context, path, by string) (map[string]any, error) {
	m := c.voiceModels(ctx)
	if !m.PersonalVoices {
		return nil, errors.New(i18n.UI("Your administrator does not allow voices of your own on this computer."))
	}
	if strings.HasPrefix(path, "~/") {
		path = filepath.Join(homeOf(c.ConfigDir), path[2:])
	}
	if err := c.ensureVoicesDir(); err != nil {
		return nil, err
	}
	name, s, err := voices.Import(c.voicesDir(), filepath.Clean(path), func(n string) bool { return takenBySystem(m, n) })
	if err != nil {
		var msg string
		switch {
		case errors.Is(err, voices.ErrNoSettings):
			msg = i18n.UI("The voice's settings file must be next to it, named like the voice with .json added (%s.json).", filepath.Base(path))
		case errors.Is(err, voices.ErrExists):
			msg = i18n.UI("A voice of that name is already installed.")
		case errors.Is(err, voices.ErrTooLarge):
			msg = i18n.UI("The file is too large for a voice.")
		case errors.Is(err, voices.ErrNotVoice):
			msg = i18n.UI("This is not a Piper voice (a .onnx file with its .onnx.json).")
		default:
			msg = i18n.UI("The voice was not added: %s", err.Error())
		}
		_, _ = c.Audit.Append(actVoices, "refuse", by, "voice not imported: "+err.Error(), nil)
		return nil, errors.New(msg)
	}
	_, _ = c.Audit.Append(actVoices, "apply", by, "voice added from a file: "+name, map[string]any{"name": name, "lang": s.Lang})
	c.Broadcast("voice-settings", c.VoiceSettings(ctx))
	return c.VoicesList(ctx), nil
}

// VoicesRemove deletes a voice the person added. A choice of it in their
// settings is dropped, and a warm synthesizer speaking with it ends.
func (c *Core) VoicesRemove(ctx context.Context, name, by string) (map[string]any, error) {
	m := c.voiceModels(ctx)
	personal := false
	for _, v := range m.Voices {
		if v.Name == name && v.Personal {
			personal = true
		}
	}
	if !personal {
		if takenBySystem(m, name) {
			return nil, errors.New(i18n.UI("The voice %s is installed for everyone; an administrator removes it.", name))
		}
	}
	if err := voices.Remove(c.voicesDir(), name); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, errors.New(i18n.UI("The voice %s is not installed.", name))
		}
		return nil, err
	}
	c.refreshPrefs()
	c.prefs.mu.Lock()
	p := c.prefs.prefs
	p.Voices = map[string]string{}
	changed := false
	for k, v := range c.prefs.prefs.Voices {
		if v == name {
			changed = true
			continue
		}
		p.Voices[k] = v
	}
	c.prefs.mu.Unlock()
	if changed {
		if err := voiceprefs.Save(c.prefsPath(), p); err == nil {
			c.prefs.mu.Lock()
			c.prefs.loaded = false
			c.prefs.mu.Unlock()
		}
	}
	c.quietVoice(ctx)
	_, _ = c.Audit.Append(actVoices, "apply", by, "voice removed: "+name, map[string]any{"name": name})
	c.Broadcast("voice-settings", c.VoiceSettings(ctx))
	return c.VoicesList(ctx), nil
}

// testSentences are what Test says, per language (an answer language
// without one hears the English sentence).
var testSentences = map[string]string{
	"en": "This is how the assistant's answers sound with this voice.",
	"pt": "É assim que as respostas do assistente soam com esta voz.",
	"es": "Así suenan las respuestas del asistente con esta voz.",
	"fr": "Voici comment sonnent les réponses de l'assistant avec cette voix.",
	"de": "So klingen die Antworten des Assistenten mit dieser Stimme.",
	"it": "Ecco come suonano le risposte dell'assistente con questa voce.",
}

// VoicesTest speaks a fixed sentence in the voice's language with it.
func (c *Core) VoicesTest(ctx context.Context, name, by string) (any, error) {
	m := c.voiceModels(ctx)
	if !m.TTS {
		return nil, errors.New(i18n.UI("No speech synthesizer is installed (package basalt-voice-piper)."))
	}
	var found *voice.ModelInfo
	for i := range m.Voices {
		if m.Voices[i].Name == name {
			found = &m.Voices[i]
		}
	}
	if found == nil {
		return nil, errors.New(i18n.UI("The voice %s is not installed.", name))
	}
	if !found.Allowed {
		return nil, errors.New(i18n.UI("Your administrator does not allow the voice %s.", name))
	}
	text, ok := testSentences[i18n.Base(found.Lang)]
	if !ok {
		text = testSentences["en"]
	}
	if c.Voice == nil || !c.Voice.Available() {
		return nil, errors.New(i18n.UI("The voice service is not running."))
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	rep, err := c.speaker().Do(ctx, voice.Request{Op: "speak", Text: text, Voice: name})
	if err != nil {
		_, _ = c.Audit.Append(actVoices, "fail", by, "voice test failed: "+name, map[string]any{"name": name, "error": err.Error()})
		return nil, fmt.Errorf("%s", i18n.UI("The voice could not speak: %s", err.Error()))
	}
	_, _ = c.Audit.Append(actVoices, "voice", by, "voice tested: "+name, map[string]any{"name": name, "spoken": rep.Spoken})
	return rep.Spoken, nil
}

// voicesOp serves the voices ops for the person (shell UI or Settings).
func (c *Core) voicesOp(ctx context.Context, op string, raw json.RawMessage, by string) (any, error) {
	var a struct {
		Key  string `json:"key"`
		Name string `json:"name"`
		Lang string `json:"lang"`
		Path string `json:"path"`
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	switch op {
	case "voices", "voices.list":
		return c.VoicesList(ctx), nil
	case "voices.catalog":
		return c.VoicesCatalog(ctx, a.Lang)
	case "voices.add":
		return c.VoicesAdd(ctx, a.Key, by)
	case "voices.import":
		return c.VoicesImport(ctx, a.Path, by)
	case "voices.remove":
		return c.VoicesRemove(ctx, a.Name, by)
	case "voices.test":
		return c.VoicesTest(ctx, a.Name, by)
	case "voices.cancel":
		if c.VoiceDownloads == nil || !c.VoiceDownloads.Cancel(a.Key) {
			return nil, errors.New(i18n.UI("No download of %s is running.", a.Key))
		}
		return nil, nil
	}
	return nil, fmt.Errorf("unknown op %q", op)
}

// spokenAvailable reports whether answers are spoken now: spoken answers
// on, a synthesizer, and a voice for the answer language. Agents may read
// it (voice.status); nothing else of the voices reaches them.
func (c *Core) spokenAvailable(ctx context.Context) bool {
	vs := &c.voicesSt
	vs.mu.Lock()
	if !vs.spokenAt.IsZero() && time.Since(vs.spokenAt) < 5*time.Second {
		ok := vs.spoken
		vs.mu.Unlock()
		return ok
	}
	vs.mu.Unlock()
	ok := c.spokenNow(ctx)
	vs.mu.Lock()
	vs.spoken, vs.spokenAt = ok, time.Now()
	vs.mu.Unlock()
	return ok
}

func (c *Core) spokenNow(ctx context.Context) bool {
	eff := c.refreshPrefs()
	if !eff.Spoken {
		return false
	}
	m := c.voiceModels(ctx)
	c.prefs.mu.Lock()
	chosen := c.prefs.prefs.Voices
	c.prefs.mu.Unlock()
	_, ok := voiceFor(eff, chosen, m)
	return ok
}
