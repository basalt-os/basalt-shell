package voices

import (
	"strings"
)

// License is what a voice's model card says about its license and data,
// as its publisher wrote it, with the restrictions Basalt reads in it.
type License struct {
	// Terms is the card's license line as published ("CC0", "CC BY 4.0",
	// "All rights reserved ... Not licensed for commercial use."); empty
	// when the card states none.
	Terms string `json:"terms"`
	// Dataset is the dataset's address as the card gives it.
	Dataset string `json:"dataset,omitempty"`
	// Training is the card's training note ("Finetuned from ...").
	Training string `json:"training,omitempty"`
	// Restrictions are codes of what the terms limit (Restriction*).
	Restrictions []string `json:"restrictions,omitempty"`
	// Card is the whole model card as published.
	Card string `json:"card,omitempty"`
}

// Restriction codes, said in plain words by the shell.
const (
	RestrictNonCommercial = "non-commercial"      // the publisher says: not for commercial use
	RestrictAllRights     = "all-rights-reserved" // all rights reserved: no license is granted
	RestrictAttribution   = "attribution"         // the data's license asks for attribution
	RestrictShareAlike    = "share-alike"         // derived work under the same license
	RestrictResearch      = "research-only"
	RestrictBaseLessac    = "base-lessac"   // fine-tuned from lessac (Blizzard 2013 data: no commercial use)
	RestrictBaseRyan      = "base-ryan"     // fine-tuned from ryan (CC BY-NC-SA data)
	RestrictBaseHifiTTS   = "base-hifi-tts" // fine-tuned from hifi_tts_92 (Hi-Fi TTS data, CC BY 4.0)
	RestrictUnknown       = "unknown"       // no license stated
)

// ParseCard reads a Piper MODEL_CARD: the "License:" and "URL:" lines of
// its Dataset section and its Training section, and the restrictions
// they state. Only what the card says: an empty card is "unknown".
func ParseCard(card string) License {
	l := License{Card: card}
	section := ""
	var training []string
	for _, line := range strings.Split(card, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "#") {
			section = strings.ToLower(strings.TrimSpace(strings.TrimLeft(t, "#")))
			continue
		}
		item := strings.TrimSpace(strings.TrimLeft(t, "*-"))
		switch {
		case section == "dataset" && strings.HasPrefix(strings.ToLower(item), "license:"):
			l.Terms = strings.TrimSpace(item[len("license:"):])
		case section == "dataset" && strings.HasPrefix(strings.ToLower(item), "url:"):
			l.Dataset = strings.TrimSpace(item[len("url:"):])
		case section == "training" && t != "":
			training = append(training, t)
		}
	}
	l.Training = strings.Join(training, " ")
	if len(l.Training) > 600 {
		l.Training = l.Training[:600]
	}
	l.Terms = strings.ReplaceAll(l.Terms, "**", "")
	l.Restrictions = restrictions(l.Terms, l.Training)
	return l
}

func restrictions(terms, training string) []string {
	t := strings.ToLower(terms)
	var out []string
	add := func(c string) {
		for _, x := range out {
			if x == c {
				return
			}
		}
		out = append(out, c)
	}
	if strings.TrimSpace(t) == "" || strings.Contains(t, "unknown") {
		add(RestrictUnknown)
	}
	if strings.Contains(t, "all rights reserved") {
		add(RestrictAllRights)
	}
	if strings.Contains(t, "non-commercial") || strings.Contains(t, "noncommercial") || strings.Contains(t, "non commercial") ||
		strings.Contains(t, "not licensed for commercial") || strings.Contains(t, "by-nc") || strings.Contains(t, "by nc") {
		add(RestrictNonCommercial)
	}
	if strings.Contains(t, "research") {
		add(RestrictResearch)
	}
	if strings.Contains(t, "-sa") || strings.Contains(t, " sa ") || strings.HasSuffix(t, " sa") || strings.Contains(t, "sharealike") || strings.Contains(t, "share alike") || strings.Contains(t, "share-alike") {
		add(RestrictShareAlike)
	}
	if strings.Contains(t, "cc by") || strings.Contains(t, "cc-by") || strings.Contains(t, "attribution") {
		add(RestrictAttribution)
	}
	tr := strings.ToLower(training)
	if strings.Contains(tr, "lessac") {
		add(RestrictBaseLessac)
	}
	if strings.Contains(tr, "ryan") {
		add(RestrictBaseRyan)
	}
	if strings.Contains(tr, "hifi_tts") || strings.Contains(tr, "hi-fi tts") {
		add(RestrictBaseHifiTTS)
	}
	return out
}

// Restricted reports whether the license limits how the voice may be
// used (anything but attribution).
func (l License) Restricted() bool {
	for _, r := range l.Restrictions {
		if r != RestrictAttribution && r != RestrictBaseHifiTTS {
			return true
		}
	}
	return false
}
