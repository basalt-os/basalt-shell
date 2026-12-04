package shell

import (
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
	if ss.person() {
		return map[string]any{"voice": c.VoiceStatus(), "dictation": c.DictationState()}
	}
	return map[string]any{"voice": voiceForAgents(c.VoiceStatus()), "dictation": dictationForAgents(c.DictationState())}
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
