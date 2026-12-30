package shell

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/basalt-os/basalt-shell/internal/assistant"
)

// What agents read of the person's state.
//
// The shell UI reads every op's result as the daemon has it. An agent
// connection (MCP, ctl, any client that is not the shell UI) reads the
// coarse form below wherever the full one would carry the person's words
// or names: what the microphone heard and the window it was typing into,
// the folders, mail accounts and sites the assistant may use, another
// agent's reason for a control session, a monitor's identity (make,
// model, serial), a settings file's problems, the system assistant's
// reports. The rule is the activity log's (activity.go): agents learn
// that something is so (listening or not, how many grants), not what or
// whom it is about, except for their own requests. agentops_test.go calls
// every op as an agent with marker strings in the state and fails when
// one comes back, and fails for an op it does not know yet.

// AgentVoice is the voice state as agents read it: whether push to talk
// is installed and what it is doing (idle, listening, transcribing,
// thinking, speaking, dictation, error, offer, download), never the words
// heard, the window they go to, or why something failed.
type AgentVoice struct {
	State   string `json:"state"`
	Enabled bool   `json:"enabled"`
	Coarse  bool   `json:"coarse"`
}

func voiceForAgents(st VoiceState) AgentVoice {
	return AgentVoice{State: st.State, Enabled: st.Enabled, Coarse: true}
}

// dictationForAgents keeps whether dictation is possible, not what the
// focused field is (a password field says when the person types one).
func dictationForAgents(m map[string]any) map[string]any {
	return map[string]any{"available": m["available"], "coarse": true}
}

// AgentGrant is a skill grant as agents read it: its kind and how long it
// lasts, not the folder, mail account or site it names. The grants are
// the person's assistant's, never an agent's own.
type AgentGrant struct {
	Kind    string    `json:"kind"`
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
	Coarse  bool      `json:"coarse"`
}

// grantsFor is the grants as this connection reads them.
func (ss *session) grantsFor() any {
	g := grantsOf(ss.s.Core)
	if ss.person() {
		return g
	}
	out := []AgentGrant{}
	if c := ss.s.Core; c.Skills != nil {
		for _, x := range c.Skills.Store.Active("") {
			out = append(out, AgentGrant{Kind: x.Kind, Created: x.Created, Expires: x.Expires, Coarse: true})
		}
	}
	return out
}

// voiceFor is the voice status op's result for this connection.
func (ss *session) voiceFor() map[string]any {
	c := ss.s.Core
	// Whether answers are spoken now (spoken answers on, a synthesizer and
	// a voice for the answer language): agents may read it, not which
	// voices the person has.
	spoken := c.spokenAvailable(context.Background())
	if ss.person() {
		return map[string]any{"voice": c.VoiceStatus(), "dictation": c.DictationState(), "spoken_answers": spoken}
	}
	return map[string]any{"voice": voiceForAgents(c.VoiceStatus()), "dictation": dictationForAgents(c.DictationState()), "spoken_answers": spoken}
}

// controlFor is the control session for this connection: in full for the
// shell UI and the agent that holds it; for another agent without the
// reason it gave the person.
func (ss *session) controlFor() *Control {
	ct := ss.s.Core.ControlState()
	if ct == nil || ss.person() || ct.Actor == ss.actor() {
		return ct
	}
	ct.Reason = ""
	return ct
}

// panelFor drops the kept monitor's identity (its make, model and serial
// number) and the settings file's problems for agents.
func (ss *session) panelFor(st map[string]any) map[string]any {
	if ss.person() {
		return st
	}
	out := make(map[string]any, len(st))
	for k, v := range st {
		if k == "monitor" || k == "problems" {
			continue
		}
		out[k] = v
	}
	return out
}

// settingsFor drops the problems and errors of a settings view (they can
// quote the person's files) for agents.
func (ss *session) settingsFor(st map[string]any) map[string]any {
	if ss.person() {
		return st
	}
	out := make(map[string]any, len(st))
	for k, v := range st {
		switch k {
		case "problems", "apply_error", "error":
			continue
		}
		out[k] = v
	}
	return out
}

// AgentAssistantProposal is a system assistant proposal as agents read
// it: that it exists, its kind and status, not the report (it can quote
// what the person asked, file names, accounts).
type AgentAssistantProposal struct {
	ID         string  `json:"id"`
	Kind       string  `json:"kind"`
	Status     string  `json:"status"`
	Severity   float64 `json:"severity"`
	ReportOnly bool    `json:"report_only"`
	// Stale: not seen again for days, it may no longer apply.
	Stale  bool `json:"stale,omitempty"`
	Coarse bool `json:"coarse"`
}

func assistantForAgents(ps []assistant.Proposal) []AgentAssistantProposal {
	out := make([]AgentAssistantProposal, 0, len(ps))
	for _, p := range ps {
		out = append(out, AgentAssistantProposal{ID: p.ID, Kind: p.Kind, Status: p.Status, Severity: p.Severity, ReportOnly: p.ReportOnly, Stale: p.Stale, Coarse: true})
	}
	return out
}

// agentDisplaysError is the one text agents read when the displays cannot
// be read (the compositor's own message can name monitors).
const agentDisplaysError = "the displays cannot be read now"

// asMap turns a report (raw JSON or a value) into a generic map; nil when
// it is not an object.
func asMap(v any) map[string]any {
	var b []byte
	switch x := v.(type) {
	case json.RawMessage:
		b = x
	case []byte:
		b = x
	default:
		var err error
		if b, err = json.Marshal(v); err != nil {
			return nil
		}
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}

// keep copies the listed keys of m (those present).
func keep(m map[string]any, keys ...string) map[string]any {
	out := map[string]any{}
	for _, k := range keys {
		if v, ok := m[k]; ok {
			out[k] = v
		}
	}
	return out
}

// keepEach applies keep to every object of a list.
func keepEach(v any, keys ...string) []any {
	list, _ := v.([]any)
	out := make([]any, 0, len(list))
	for _, it := range list {
		if m, ok := it.(map[string]any); ok {
			out = append(out, keep(m, keys...))
		}
	}
	return out
}

// driversForAgents is the Additional drivers report as agents read it:
// what kind of graphics the computer has, what the assistant recommends
// and the driver's state, without the hardware's identifiers (PCI slots,
// vendor and device ids, model names), the license text, the page's own
// texts or the key enrollment the person asked for.
func driversForAgents(v any) any {
	m := asMap(v)
	if m == nil {
		return map[string]any{}
	}
	if cs, ok := m["coming_soon"]; ok {
		return map[string]any{"coming_soon": cs}
	}
	out := keep(m, "time")
	out["gpus"] = keepEach(m["gpus"], "vendor", "class", "driver", "boot_vga", "support", "geforce")
	if r, ok := m["recommendation"].(map[string]any); ok {
		out["recommendation"] = keep(r, "action", "driver", "variant", "hybrid")
	}
	if s, ok := m["state"].(map[string]any); ok {
		out["state"] = keep(s, "installed", "release_package", "nonfree_available", "repo_enabled", "mode", "loaded", "this_boot", "nonfree_published")
	}
	if s, ok := m["secure_boot"].(map[string]any); ok {
		out["secure_boot"] = keep(s, "efi", "enabled", "ca_enrolled", "ca_pending")
	}
	if l, ok := m["license"].(map[string]any); ok {
		out["license"] = keep(l, "name")
	}
	return out
}

// updatesForAgents is the Updates report as agents read it: how many
// updates of each kind, their size, when the lists were checked, whether
// a restart is needed and an update is running or waiting, not the
// packages (what is installed), the history or the errors.
func updatesForAgents(v any) any {
	m := asMap(v)
	if m == nil {
		return map[string]any{}
	}
	if cs, ok := m["coming_soon"]; ok {
		return map[string]any{"coming_soon": cs}
	}
	out := keep(m, "checked", "counts", "download_size", "auto_security", "cache_only")
	if r, ok := m["restart"].(map[string]any); ok {
		out["restart"] = keep(r, "needed", "rollback_pending")
	}
	if r, ok := m["running"].(map[string]any); ok {
		out["running"] = keep(r, "kind", "step", "steps")
	}
	if p, _ := m["pending"].(string); p != "" {
		out["pending"] = true
	}
	if c, ok := m["check"].(map[string]any); ok {
		// How the last check went: the state, the clock, and the
		// repositories that could not be checked with their causes.
		// Basalt's and Fedora's by name; a source the person added only
		// as counted.
		ck := keep(c, "at", "state", "notice", "last_ok", "offline_limit_hours", "transport_limit_hours", "skipped")
		// The list of repositories could not be read: said, not dnf's
		// words (they name another publisher's file).
		if le, _ := c["list_error"].(string); le != "" {
			ck["list_unreadable"] = true
		}
		if cl, ok := c["clock"].(map[string]any); ok {
			ck["clock"] = keep(cl, "synced", "suspect")
		}
		var failed []any
		others := 0
		repos, _ := c["repos"].([]any)
		for _, r := range repos {
			rm, _ := r.(map[string]any)
			if rm == nil || rm["ok"] == true {
				continue
			}
			id, _ := rm["id"].(string)
			if rm["basalt"] == true || rm["fedora"] == true || fedoraRepoID(id) || id == "*" {
				failed = append(failed, keep(rm, "id", "basalt", "fedora", "cause", "clock", "clock_unsynced", "lasting", "fail_count", "expired_at", "valid_from", "signed_at", "last_ok", "failing_since"))
			} else {
				others++
			}
		}
		ck["failed"] = failed
		ck["failed_other_sources"] = others
		ck["repositories"] = len(repos)
		out["check"] = ck
	}
	return out
}

// fedoraRepoID: one of Fedora's repositories (not a source the person
// added).
func fedoraRepoID(id string) bool {
	switch id {
	case "fedora", "updates", "updates-testing", "fedora-cisco-openh264":
		return true
	}
	return strings.HasPrefix(id, "fedora-") || strings.HasPrefix(id, "updates-")
}

// channelsForAgents is the channels report as agents read it: Basalt's
// own channels and the catalog's entries (on or off), and how many other
// sources the person added, without their names, addresses or keys.
func channelsForAgents(v any) any {
	m := asMap(v)
	if m == nil {
		return map[string]any{}
	}
	if cs, ok := m["coming_soon"]; ok {
		return map[string]any{"coming_soon": cs}
	}
	out := keep(m, "nonfree_defined", "nonfree_testing_defined")
	out["channels"] = keepEach(m["channels"], "id", "defined", "enabled", "testing", "nonfree", "published")
	out["catalog"] = keepEach(m["catalog"], "id", "enabled", "present")
	for _, k := range []string{"sources", "other"} {
		list, _ := m[k].([]any)
		out[k+"_count"] = len(list)
	}
	return out
}

// shortcutsForAgents: which of the shell's shortcuts have a key and
// whether the person changed it, not the person's key combinations.
func shortcutsForAgents(st map[string]any) map[string]any {
	m := asMap(st)
	out := keep(m, "live")
	rows, _ := m["shortcuts"].([]any)
	list := make([]any, 0, len(rows))
	for _, it := range rows {
		r, ok := it.(map[string]any)
		if !ok {
			continue
		}
		keys, _ := r["keys"].(string)
		def, _ := r["default"].(string)
		list = append(list, map[string]any{"id": r["id"], "title": r["title"], "set": keys != "", "changed": keys != def})
	}
	out["shortcuts"] = list
	return out
}

// keyboardForAgents: how many layouts and which one (by position) is
// active, not the layouts, options or the system's keyboard.
func keyboardForAgents(info map[string]any) map[string]any {
	ind, _ := info["indicator"].(map[string]any)
	if ind == nil {
		ind = info
	}
	return indicatorForAgents(ind)
}

// indicatorForAgents is the panel's layout indicator for agents.
func indicatorForAgents(ind map[string]any) map[string]any {
	n := 0
	switch l := ind["labels"].(type) {
	case []string:
		n = len(l)
	case []any:
		n = len(l)
	}
	return map[string]any{"layouts": n, "current": ind["current"], "live": ind["live"], "coarse": true}
}

// keyboardFor is the keyboard indicator for this connection.
func (ss *session) keyboardFor(ind map[string]any) map[string]any {
	if ss.person() {
		return ind
	}
	return indicatorForAgents(ind)
}

// runningPlanFor: the running plan for the shell UI (the banner), its id,
// origin and status for anyone else.
func (ss *session) runningPlanFor() any {
	p := ss.s.Core.RunningPlan()
	if p == nil {
		return nil
	}
	return ss.proposalFor(*p)
}

// Snapshots (snapshots.go): whether they work here, how many, the oldest
// and newest dates and the space they hold; never a description (a
// snapshot taken by hand carries the person's words), a package or a file.

// AgentSnapshots is what agents read of the snapshots.
type AgentSnapshots struct {
	Available  bool       `json:"available"`
	Count      int        `json:"count"`
	Oldest     *time.Time `json:"oldest,omitempty"`
	Newest     *time.Time `json:"newest,omitempty"`
	TotalBytes *int64     `json:"total_bytes,omitempty"`
	Coarse     bool       `json:"coarse"`
}

// snapshotsForAgents reduces the page to counts and dates.
func snapshotsForAgents(raw json.RawMessage) AgentSnapshots {
	var p struct {
		Available bool `json:"available"`
		Entries   []struct {
			Numbers []int     `json:"numbers"`
			Time    time.Time `json:"time"`
		} `json:"entries"`
		Space struct {
			State string `json:"state"`
			Total int64  `json:"total_bytes"`
		} `json:"space"`
	}
	a := AgentSnapshots{Coarse: true}
	if json.Unmarshal(raw, &p) != nil {
		return a
	}
	a.Available = p.Available
	for _, e := range p.Entries {
		a.Count += len(e.Numbers)
		t := e.Time
		if t.IsZero() {
			continue
		}
		if a.Oldest == nil || t.Before(*a.Oldest) {
			a.Oldest = &t
		}
		if a.Newest == nil || t.After(*a.Newest) {
			a.Newest = &t
		}
	}
	if p.Space.State == "measured" || p.Space.State == "inconsistent" {
		total := p.Space.Total
		a.TotalBytes = &total
	}
	return a
}
