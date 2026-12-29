package shell

import (
	"strings"
	"time"

	"github.com/basalt-os/basalt-shell/internal/audit"
)

// Who reads which activity record.
//
// The activity log is the person's: the shell UI reads every record as
// written. Agent connections (the MCP tool activity_recent, the ops
// activity and state) read a view of it, decided per kind of record:
//
//   - a record that names the reading agent (its actor, or the requester
//     of the proposal or choice it is about) is shown in full: an agent
//     sees its own requests and what became of them;
//   - every other record is shown in its coarse form: the kind's fixed,
//     name free text, and only the data keys the kind lists as carrying
//     no names (whether it worked, a count, a kind of link).
//
// A few kinds are not shown to agents at all (Hidden): the person's
// answers to a network password request, whose exact time says when the
// person typed a password. Agents read records without the log's
// sequence numbers, so a hidden record leaves no gap that would date it.
//
// What a record names an agent by is its actor string, whose identity
// part comes from the kernel (identity.go): records written before that
// (an actor without "#IDENT") match no reader, so no new agent reads an
// older agent's records in full.
//
// A record without a known kind (written by an older version, or a bug)
// is shown in the coarsest form, with no text and no data. Agents never
// get the chain's hashes: a hash of a full record would let an agent
// confirm a guessed network or file name offline. The file and the
// person's view keep every record unchanged, so `audit.verify` still
// checks the whole chain.
//
// Every call that writes a record names one of the kinds below, and
// activity_test.go fails for a kind without a rule or a call with a kind
// that is not one of these constants.

// Kinds of records.
const (
	// An agent's (or the command bar's, the voice's) proposal and its
	// lifecycle: request, decision, edit, apply, done, expire, and the
	// approval gate's part in it.
	actProposal audit.Kind = "proposal"
	// One step of a confirmed plan (plan.go): done, failed or skipped.
	actPlanStep audit.Kind = "plan.step"
	// Actions the person ran from the shell UI (a click, a slider).
	actExecute audit.Kind = "ui.execute"
	// A choice an agent asked of the person (the screen-share output).
	actChoice audit.Kind = "choice"
	// A request of the person through the approval gate (not a proposal).
	actGateRequest audit.Kind = "gate.request"
	// A connection asked for the shell UI's role and was refused.
	actUIRoleRefused audit.Kind = "ui.role.refused"
	// An operation reserved to the shell UI, refused to another connection.
	actNotUI audit.Kind = "ui.only.refused"
	// One of the shell UI's own operations refused right after agent input.
	actAfterInput audit.Kind = "ui.after_input.refused"
	// Agent control sessions, their screenshots and synthetic input.
	actControl audit.Kind = "agent.control"
	actCapture audit.Kind = "agent.capture"
	actInput   audit.Kind = "agent.input"
	// An application's question for the command bar.
	actAppAsk audit.Kind = "app.ask"
	// The person's words in the command bar.
	actCommandBar audit.Kind = "commandbar.ask"
	// An everyday question the system assistant answered (the time, the
	// battery): the kind of question, never the answer (everyday.go).
	actEveryday audit.Kind = "commandbar.answer"
	// The update check the person started.
	actUpdateCheck audit.Kind = "updates.check"
	// The restart into a staged offline update.
	actUpdateRestart audit.Kind = "updates.restart"
	// The system assistant's proposals: applied, queued, ignored, dismissed.
	actAssistant audit.Kind = "assistant.proposal"
	// System changes the person prepares in Settings for the approval
	// gate (drivers, updates, channels, the system keyboard, the fallback
	// desktop).
	actSystemChange audit.Kind = "system.change"
	// Display settings, the copy for the login screen, the panel's place.
	actDisplays audit.Kind = "displays"
	actPanel    audit.Kind = "panel"
	// The dock's settings and launches from it.
	actDock       audit.Kind = "dock"
	actDockLaunch audit.Kind = "dock.launch"
	// A notification the person opened, or a button of one (the app and
	// the action's id, never the notification's text).
	actNotification audit.Kind = "notification.action"
	// Keyboard settings and key shortcuts.
	actKeyboard  audit.Kind = "keyboard"
	actShortcuts audit.Kind = "shortcuts"
	// Mouse and touchpad settings, and the touchpad turned on or off (the
	// tile, the touchpad keys, the shortcut).
	actPointer         audit.Kind = "pointer"
	actPointerTouchpad audit.Kind = "pointer.touchpad"
	// A theme the person saved under a name.
	actThemeSaved audit.Kind = "theme.saved"
	// The network (network.go): connections, Wi-Fi, airplane mode, VPN
	// imports and the secret requests of NetworkManager.
	actNetConnection audit.Kind = "network.connection"
	actNetWifiJoin   audit.Kind = "network.wifi.join"
	actNetWifiRadio  audit.Kind = "network.wifi.radio"
	actNetAirplane   audit.Kind = "network.airplane"
	actNetImport     audit.Kind = "network.import"
	actNetSecrets    audit.Kind = "network.secrets"
	// Bluetooth (bluetooth.go): the adapter turned on or off or made
	// visible, a device paired, connected, disconnected, forgotten or
	// trusted, and the pairing agent's questions (never a code).
	actBtAdapter audit.Kind = "bluetooth.adapter"
	actBtDevice  audit.Kind = "bluetooth.device"
	actBtPairing audit.Kind = "bluetooth.pairing"
	// The system's date and time (datetime.go): automatic time, the time
	// zone, the time set by hand.
	actDateTime audit.Kind = "datetime"
	// The screen lock times (idle.go): changed by the person, or limited
	// by the computer's policy.
	actScreenLock audit.Kind = "screen-lock"
	// The person's screenshot tool.
	actScreenshot audit.Kind = "screenshot"
	// Grants of the assistant's skills and the gate rules behind them.
	actGrant audit.Kind = "grant"
	// Model downloads and removals.
	actModels audit.Kind = "models"
	// Push to talk: the microphone, what was heard, the voice service.
	actVoice audit.Kind = "voice"
	// Voice and assistant settings.
	actVoicePrefs audit.Kind = "voice.settings"
	// The person's voices: a catalog voice downloaded, a voice file added,
	// a voice removed or tested.
	actVoices audit.Kind = "voices"
	// What an assistant skill did (mail sent, files moved, an index built).
	actSkill audit.Kind = "skill"
	// The daemon started (its version, the hardware report, the UI check).
	actStart audit.Kind = "daemon.start"
	// Settings, its own program (settingsapp.go): the settings role
	// refused to a connection, and what Settings asked the person to
	// confirm on the shell's sheet.
	actSettingsRoleRefused audit.Kind = "settings.role.refused"
	actSettingsConfirm     audit.Kind = "settings.confirm"
	// Problem reports (crashes.go): the person reported, saved, put off
	// or silenced a crash report, or turned the notice off.
	actCrashReport audit.Kind = "crash.report"
)

// activityRule is what agents see of one kind of record.
type activityRule struct {
	// Own: a record of this kind that names the reading agent is shown
	// to it in full.
	Own bool
	// Coarse is the text agents see when the record is not theirs: fixed,
	// with no names in it.
	Coarse string
	// Keep lists the data keys kept in the coarse form: values that carry
	// no names of networks, files, people, devices or words.
	Keep []string
	// Hidden: agents do not read records of this kind at all.
	Hidden bool
}

var activityRules = map[audit.Kind]activityRule{
	actProposal:        {Own: true, Coarse: "a proposal and what became of it", Keep: []string{"proposal", "origin", "gate_mode", "decision"}},
	actPlanStep:        {Own: true, Coarse: "a step of a plan and what became of it", Keep: []string{"proposal", "step", "status"}},
	actExecute:         {Coarse: "actions the person ran from the shell"},
	actChoice:          {Own: true, Coarse: "a choice asked of the person", Keep: []string{"choice"}},
	actGateRequest:     {Coarse: "a request of the person through the approval gate", Keep: []string{"decision"}},
	actUIRoleRefused:   {Own: true, Coarse: "the shell UI role refused to a connection"},
	actNotUI:           {Own: true, Coarse: "an operation reserved to the shell UI refused", Keep: []string{"op"}},
	actAfterInput:      {Coarse: "a shell UI action refused right after agent input", Keep: []string{"op"}},
	actControl:         {Own: true, Coarse: "an agent control session", Keep: []string{"control"}},
	actCapture:         {Own: true, Coarse: "a screenshot for an agent", Keep: []string{"control"}},
	actInput:           {Own: true, Coarse: "synthetic input from an agent", Keep: []string{"control", "kind"}},
	actAppAsk:          {Own: true, Coarse: "an application's question for the command bar", Keep: []string{"app_ask"}},
	actCommandBar:      {Coarse: "a request typed in the command bar", Keep: []string{"backend"}},
	actEveryday:        {Coarse: "an everyday question answered on this computer"}, // not even which question
	actUpdateCheck:     {Coarse: "a check for updates"},
	actUpdateRestart:   {Coarse: "a restart into the offline update"},
	actAssistant:       {Coarse: "a system assistant proposal", Keep: []string{"assistant_proposal"}},
	actSystemChange:    {Coarse: "a system change prepared for the person's confirmation"},
	actDisplays:        {Coarse: "display settings"},
	actPanel:           {Coarse: "the panel's display"},
	actDock:            {Coarse: "dock settings"},
	actDockLaunch:      {Coarse: "an application started from the dock"},
	actNotification:    {Coarse: "a notification the person opened or answered", Keep: []string{"kind"}},
	actKeyboard:        {Coarse: "keyboard settings"},
	actShortcuts:       {Coarse: "key shortcuts"},
	actPointer:         {Coarse: "mouse and touchpad settings", Keep: []string{"touchpad_on", "ok"}},
	actPointerTouchpad: {Coarse: "the touchpad turned on or off", Keep: []string{"touchpad_on", "ok"}},
	actThemeSaved:      {Coarse: "a theme saved"},
	actNetConnection:   {Coarse: "a network connection changed", Keep: []string{"kind", "on", "ok"}},
	actNetWifiJoin:     {Coarse: "a Wi-Fi network joined", Keep: []string{"new", "ok"}},
	actNetWifiRadio:    {Coarse: "Wi-Fi turned on or off", Keep: []string{"on", "ok"}},
	actNetAirplane:     {Coarse: "airplane mode turned on or off", Keep: []string{"on", "ok"}},
	actNetImport:       {Coarse: "a VPN configuration imported", Keep: []string{"type", "ok"}},
	actNetSecrets:      {Coarse: "a network password request", Hidden: true},
	actBtAdapter:       {Coarse: "Bluetooth turned on or off, or made visible", Keep: []string{"on", "ok"}},
	actBtDevice:        {Coarse: "a Bluetooth device paired, connected, disconnected or forgotten", Keep: []string{"op", "ok"}},
	// Hidden, as the network's password requests: the time of an answer
	// says when the person compared or typed a code.
	actBtPairing:  {Coarse: "a Bluetooth pairing question", Hidden: true},
	actDateTime:   {Coarse: "the system's date, time or time zone changed", Keep: []string{"op", "ok"}},
	actScreenLock: {Coarse: "the screen lock times changed", Keep: []string{"op", "ok", "lock_minutes", "screen_off_minutes"}},
	actScreenshot: {Coarse: "a screenshot the person took"},
	actGrant:      {Coarse: "assistant skill grants changed"},
	actModels:     {Coarse: "a model download or removal"},
	actVoice:      {Coarse: "push to talk"},
	actVoicePrefs: {Coarse: "voice and assistant settings changed"},
	actVoices:     {Coarse: "a voice added, removed or tested"},
	actSkill:      {Coarse: "an assistant skill acted"},
	actStart:      {Coarse: "the shell daemon started"},

	// Settings, its own program (settingsapp.go).
	actSettingsRoleRefused: {Own: true, Coarse: "the Settings role refused to a connection"},
	actSettingsConfirm:     {Coarse: "a change asked for in Settings and the person's decision", Keep: []string{"kind"}},

	// Problem reports: hidden, as a report is the person's to read and
	// send, and the time of an answer says when they looked at a crash.
	actCrashReport: {Coarse: "a problem report", Hidden: true},
}

// unknownKindText is what agents see of a record without a known kind.
const unknownKindText = "a record not shown to agents"

// AgentRecord is one activity record as an agent connection reads it.
type AgentRecord struct {
	Time  time.Time      `json:"time"`
	Type  string         `json:"type"`
	Actor string         `json:"actor"`
	Kind  audit.Kind     `json:"kind,omitempty"`
	Text  string         `json:"text"`
	Data  map[string]any `json:"data,omitempty"`
	// Coarse: the record is shown in its coarse form, not as written.
	Coarse bool `json:"coarse,omitempty"`
}

// recordOwner is the agent a record belongs to: its actor when an agent
// wrote it, or the requester it names (the proposal's actor, who asked
// for a choice); "" for the person's own records.
func recordOwner(r audit.Record) string {
	if strings.HasPrefix(r.Actor, "agent:") {
		return r.Actor
	}
	for _, k := range []string{"actor", "asked_by"} {
		if s, ok := r.Data[k].(string); ok && strings.HasPrefix(s, "agent:") {
			return s
		}
	}
	return ""
}

// agentView is what the agent reader (its actor string) sees of r; false
// when agents do not read r at all.
func agentView(reader string, r audit.Record) (AgentRecord, bool) {
	out := AgentRecord{Time: r.Time, Type: r.Type, Actor: r.Actor, Kind: r.Kind}
	rule, ok := activityRules[r.Kind]
	if !ok {
		out.Text, out.Coarse = unknownKindText, true
		return out, true
	}
	if rule.Hidden {
		return AgentRecord{}, false
	}
	if rule.Own && reader != "" && recordOwner(r) == reader {
		out.Text, out.Data = r.Text, r.Data
		return out, true
	}
	out.Text, out.Coarse = rule.Coarse, true
	for _, k := range rule.Keep {
		if v, ok := r.Data[k]; ok {
			if out.Data == nil {
				out.Data = map[string]any{}
			}
			out.Data[k] = v
		}
	}
	return out, true
}

// RecordStart writes the daemon's start record (main, once).
func (c *Core) RecordStart(text string, data map[string]any) {
	_, _ = c.Audit.Append(actStart, "start", "daemon", text, data)
}

// activityFor is the activity a connection reads, the last n records (0:
// all) of rs, oldest first unless newest: every record for the shell UI,
// the agent view for anyone else (n counted after the view leaves out
// what agents do not read).
func (ss *session) activityFor(rs []audit.Record, n int, newest bool) any {
	if ss.role == RoleUI {
		return lastN(rs, n, newest)
	}
	reader := ss.actor()
	out := make([]AgentRecord, 0, len(rs))
	for _, r := range rs {
		if v, ok := agentView(reader, r); ok {
			out = append(out, v)
		}
	}
	return lastN(out, n, newest)
}

// lastN is the last n items of list (all when n <= 0), reversed when
// newest is set.
func lastN[T any](list []T, n int, newest bool) []T {
	if n > 0 && n < len(list) {
		list = list[len(list)-n:]
	}
	out := append([]T(nil), list...)
	if newest {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	if out == nil {
		out = []T{}
	}
	return out
}

// AgentProposal is what an agent connection reads of a proposal that is
// not its own: the command bar's and the voice's proposals carry the
// person's words, and another agent's carry what that agent asked.
type AgentProposal struct {
	ID      string    `json:"id"`
	Origin  string    `json:"origin"`
	Status  string    `json:"status"`
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
	Coarse  bool      `json:"coarse"`
}

// proposalFor is a proposal as this connection may read it: in full for
// the shell UI and for the agent that asked for it.
func (ss *session) proposalFor(p Proposal) any {
	if ss.role == RoleUI || (p.Actor != "" && p.Actor == ss.actor()) {
		return p
	}
	return AgentProposal{ID: p.ID, Origin: p.Origin, Status: p.Status, Created: p.Created, Expires: p.Expires, Coarse: true}
}

func (ss *session) proposalsFor(ps []Proposal) any {
	if ss.role == RoleUI {
		return ps
	}
	out := make([]any, 0, len(ps))
	for _, p := range ps {
		out = append(out, ss.proposalFor(p))
	}
	return out
}
