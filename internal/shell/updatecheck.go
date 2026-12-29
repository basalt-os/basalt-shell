package shell

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/basalt-os/basalt-shell/internal/assistant"
	"github.com/basalt-os/basalt-shell/internal/i18n"
	"github.com/basalt-os/basalt-shell/internal/paths"
)

// The check for updates, per repository. The system assistant (0.14 and
// later) checks each enabled repository on its own and records, for each
// one, whether it worked and why not (`basalt updates --json`, field
// "check"): a Basalt repository whose package list signature expired, a
// clock that looks wrong, a list that does not match its key, a
// repository that could not be reached. The desktop never says "up to
// date" unless every repository was checked. A short outage stays quiet
// (the assistant says "offline" for less than a week); anything else is
// shown on Settings, Updates and channels and announced once with a
// notification, which goes away by itself when a check works again.

// RepoCheck is one repository in the assistant's check.
type RepoCheck struct {
	ID           string `json:"id"`
	Name         string `json:"name,omitempty"`
	Basalt       bool   `json:"basalt"`
	OK           bool   `json:"ok"`
	Cause        string `json:"cause,omitempty"`
	Clock        string `json:"clock,omitempty"`
	SignedAt     string `json:"signed_at,omitempty"`
	ExpiredAt    string `json:"expired_at,omitempty"`
	ValidFrom    string `json:"valid_from,omitempty"`
	Detail       string `json:"detail,omitempty"`
	LastOK       string `json:"last_ok,omitempty"`
	FailingSince string `json:"failing_since,omitempty"`
}

// CheckState is the assistant's check outcome.
type CheckState struct {
	At     string      `json:"at,omitempty"`
	State  string      `json:"state"` // ok, offline, failed, never
	Notice bool        `json:"notice"`
	Repos  []RepoCheck `json:"repos"`
	Clock  struct {
		Now     string `json:"now"`
		Synced  bool   `json:"synced"`
		Suspect string `json:"suspect,omitempty"`
	} `json:"clock"`
	LastOK            string `json:"last_ok,omitempty"`
	OfflineLimitHours int    `json:"offline_limit_hours"`
	// As agents read it (agentview.go): the failed repositories of
	// Basalt and Fedora, how many other sources failed, how many were
	// checked.
	Failed       []RepoCheck `json:"failed,omitempty"`
	FailedOther  int         `json:"failed_other_sources,omitempty"`
	Repositories int         `json:"repositories,omitempty"`
}

// UpdatesReadout is the update state for support: `basalt-shell updates
// [--json]`.
type UpdatesReadout struct {
	Time string `json:"time"`
	// State: up-to-date, updates-waiting, offline (a short outage),
	// not-checked (a repository could not be checked), never-checked,
	// unknown (an assistant without per repository results).
	State    string `json:"state"`
	UpToDate bool   `json:"up_to_date"`
	Updates  int    `json:"updates"`
	Security int    `json:"security"`
	// Checked: the last check in which every repository worked.
	Checked string `json:"checked,omitempty"`
	// LastAttempt: the last check, whatever its outcome.
	LastAttempt  string      `json:"last_attempt,omitempty"`
	Check        string      `json:"check_state,omitempty"`
	Notice       bool        `json:"notice"`
	ClockSynced  *bool       `json:"clock_synced,omitempty"`
	ClockSuspect string      `json:"clock_suspect,omitempty"`
	Failed       []RepoCheck `json:"failed,omitempty"`
	// FailedOther: sources the person added that could not be checked
	// (not named in an agent's view).
	FailedOther  int      `json:"failed_other_sources,omitempty"`
	Repositories int      `json:"repositories"`
	Errors       []string `json:"errors,omitempty"`
	ComingSoon   bool     `json:"coming_soon,omitempty"`
}

// updatesView is the part of `basalt updates --json` the readout uses.
type updatesView struct {
	ComingSoon bool           `json:"coming_soon"`
	Checked    string         `json:"checked"`
	Counts     map[string]int `json:"counts"`
	Errors     []string       `json:"errors"`
	Check      *CheckState    `json:"check"`
}

// UpdatesReport builds the readout from updates.state (the assistant's
// report, as the person or an agent reads it).
func UpdatesReport(raw []byte, now time.Time) UpdatesReadout {
	var v updatesView
	_ = json.Unmarshal(raw, &v)
	r := UpdatesReadout{Time: now.Format(time.RFC3339), Checked: v.Checked, ComingSoon: v.ComingSoon,
		Updates: v.Counts["total"], Security: v.Counts["security"], Errors: v.Errors}
	if v.ComingSoon {
		r.State = "unknown"
		return r
	}
	c := v.Check
	switch {
	case c == nil && len(v.Errors) > 0:
		r.State = "not-checked"
	case c == nil && v.Checked == "":
		r.State = "never-checked"
	case c == nil:
		// An assistant that does not say how each repository went: the
		// list may be right, the readout cannot tell.
		r.State = "unknown"
	case c.State == "ok":
		r.State = "up-to-date"
		if r.Updates > 0 {
			r.State = "updates-waiting"
		}
	case c.State == "offline":
		r.State = "offline"
	case c.State == "never":
		r.State = "never-checked"
	default:
		r.State = "not-checked"
	}
	r.UpToDate = r.State == "up-to-date"
	if c != nil {
		r.Check, r.LastAttempt, r.Notice, r.ClockSuspect = c.State, c.At, c.Notice, c.Clock.Suspect
		synced := c.Clock.Synced
		r.ClockSynced = &synced
		r.Repositories, r.FailedOther = len(c.Repos), c.FailedOther
		for _, x := range c.Repos {
			if !x.OK {
				r.Failed = append(r.Failed, x)
			}
		}
		if len(c.Repos) == 0 {
			r.Failed, r.Repositories = c.Failed, c.Repositories
		}
	}
	return r
}

// UpdatesReportText is the readout as text (English, for support, like
// the other readouts of this command).
func UpdatesReportText(r UpdatesReadout) string {
	var b strings.Builder
	or := func(s, d string) string {
		if s == "" {
			return d
		}
		return s
	}
	fmt.Fprintf(&b, "Updates (%s)\n", r.Time)
	fmt.Fprintf(&b, "  State:                %s\n", r.State)
	fmt.Fprintf(&b, "  Up to date:           %t\n", r.UpToDate)
	fmt.Fprintf(&b, "  Updates waiting:      %d (%d security)\n", r.Updates, r.Security)
	fmt.Fprintf(&b, "  Last good check:      %s\n", or(r.Checked, "never"))
	fmt.Fprintf(&b, "  Last check:           %s\n", or(r.LastAttempt, "unknown"))
	if r.Check != "" {
		fmt.Fprintf(&b, "  Check outcome:        %s (%d repositories, notice %t)\n", r.Check, r.Repositories, r.Notice)
	}
	if r.ClockSynced != nil {
		fmt.Fprintf(&b, "  Clock kept by NTP:    %t\n", *r.ClockSynced)
	}
	if r.ClockSuspect != "" {
		fmt.Fprintf(&b, "  Clock looks:          %s\n", r.ClockSuspect)
	}
	for _, f := range r.Failed {
		fmt.Fprintf(&b, "  Not checked:          %s: %s", f.ID, or(f.Cause, "other"))
		if f.Clock != "" {
			fmt.Fprintf(&b, " (clock %s)", f.Clock)
		}
		fmt.Fprintf(&b, ", last worked %s", or(f.LastOK, "never"))
		if f.FailingSince != "" {
			fmt.Fprintf(&b, ", failing since %s", f.FailingSince)
		}
		b.WriteString("\n")
		if f.ExpiredAt != "" {
			fmt.Fprintf(&b, "                        signature expired %s\n", f.ExpiredAt)
		}
		if f.SignedAt != "" || f.ValidFrom != "" {
			fmt.Fprintf(&b, "                        signed %s\n", or(f.SignedAt, f.ValidFrom))
		}
		if f.Detail != "" {
			fmt.Fprintf(&b, "                        dnf: %s\n", f.Detail)
		}
	}
	if r.FailedOther > 0 {
		fmt.Fprintf(&b, "  Not checked:          %d other software sources\n", r.FailedOther)
	}
	for _, e := range r.Errors {
		fmt.Fprintf(&b, "  Error:                %s\n", e)
	}
	if r.ComingSoon {
		b.WriteString("  The system assistant is older than Settings, Updates and channels.\n")
	}
	return b.String()
}

// checkCauseText is one repository's cause in the desktop's language, for
// the command bar's answer and the notification.
func checkCauseText(r RepoCheck) string {
	switch r.Cause {
	case "signature_expired":
		if r.Clock == "ahead" {
			return i18n.G("The signature of its package list looks expired, but this computer's clock may be ahead. Check the date and time.")
		}
		return i18n.G("The signature of its package list has expired. Its updates wait until it is signed again.")
	case "signature_not_yet_valid":
		return i18n.G("Its package list was signed after the date this computer shows, so the clock is probably behind. Check the date and time.")
	case "clock":
		if r.Clock == "behind" {
			return i18n.G("The secure connection failed because this computer's clock is probably behind. Check the date and time.")
		}
		if r.Clock == "ahead" {
			return i18n.G("The secure connection failed because this computer's clock is probably ahead. Check the date and time.")
		}
		return i18n.G("The secure connection failed on a certificate date.")
	case "signature_mismatch":
		return i18n.G("Its package list does not match the signing key this computer trusts for it, so it was not used.")
	case "unreachable":
		return i18n.G("It could not be reached.")
	}
	return i18n.G("The check did not say why.")
}

// UpdateCheckAnswer is the command bar's answer after "check for
// updates": raw is `basalt updates --json`.
func UpdateCheckAnswer(raw []byte) string {
	r := UpdatesReport(raw, time.Now())
	switch r.State {
	case "up-to-date":
		return i18n.G("Checked: the system is up to date.")
	case "updates-waiting":
		return i18n.N("Checked: %d update is waiting (%d for security). Install it from Settings, Updates.",
			"Checked: %d updates are waiting (%d for security). Install them from Settings, Updates.", r.Updates, r.Updates, r.Security)
	case "offline":
		return i18n.G("The software sources could not be reached, so nothing new was found. Check the internet connection. Updates are checked again later on their own.")
	}
	if len(r.Failed) > 0 {
		f := r.Failed[0]
		var ids []string
		for _, x := range r.Failed {
			ids = append(ids, x.ID)
		}
		return i18n.G("Not up to date for sure: %s could not be checked. %s", strings.Join(ids, ", "), checkCauseText(f))
	}
	if len(r.Errors) > 0 {
		return i18n.G("The check for updates could not reach every repository: %s", strings.Join(r.Errors, "; "))
	}
	if r.Updates == 0 {
		return i18n.G("Checked: the system is up to date.")
	}
	return i18n.N("Checked: %d update is waiting (%d for security). Install it from Settings, Updates.",
		"Checked: %d updates are waiting (%d for security). Install them from Settings, Updates.", r.Updates, r.Updates, r.Security)
}

// UpdatesAnswer is the command bar's answer to "is the system up to date"
// and "why do updates not arrive" (the assistant's `basalt updates`): raw
// is `basalt updates --json`.
func UpdatesAnswer(raw []byte, when func(string) string) string {
	r := UpdatesReport(raw, time.Now())
	last := i18n.G("never")
	if r.Checked != "" {
		last = when(r.Checked)
	}
	switch r.State {
	case "up-to-date":
		return i18n.G("The system is up to date. Last checked: %s.", last)
	case "updates-waiting":
		return i18n.N("%d update is waiting (%d for security). Install it from Settings, Updates.",
			"%d updates are waiting (%d for security). Install them from Settings, Updates.", r.Updates, r.Updates, r.Security)
	case "offline":
		return i18n.G("The last check could not reach the software sources (no connection?). That is normal for a while; updates are checked again on their own. Last successful check: %s.", last)
	case "never-checked":
		return i18n.G("Updates were not checked on this computer yet. Check for updates in Settings, Updates.")
	}
	if len(r.Failed) > 0 {
		var ids []string
		for _, x := range r.Failed {
			ids = append(ids, x.ID)
		}
		return i18n.G("Not up to date for sure: %s could not be checked. %s Last successful check: %s.", strings.Join(ids, ", "), checkCauseText(r.Failed[0]), last)
	}
	if len(r.Errors) > 0 {
		return i18n.G("The check for updates could not reach every repository: %s", strings.Join(r.Errors, "; "))
	}
	if r.Updates > 0 {
		return i18n.N("%d update is waiting (%d for security). Install it from Settings, Updates.",
			"%d updates are waiting (%d for security). Install them from Settings, Updates.", r.Updates, r.Updates, r.Security)
	}
	return i18n.G("The system is up to date. Last checked: %s.", last)
}

// localTime formats an RFC 3339 time of the report for an answer.
func localTime(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.Local().Format("2006-01-02 15:04")
}

// Notifications about the check: the assistant files one report per
// outcome that needs telling (kind "updates", subject "update.check") and
// closes it when a check works again. The daemon shows one notification
// per report, with Settings, Updates and channels, and withdraws it when
// the report is closed.

// UpdateCheckTag marks the notification so that it can be withdrawn.
const UpdateCheckTag = "update-check"

// updateCheckReport finds the assistant's open report about the check.
func updateCheckReport(ps []assistant.Proposal) *assistant.Proposal {
	for i := range ps {
		if ps[i].Kind == "updates" && ps[i].Subject == "update.check" && ps[i].Status != "resolved" {
			return &ps[i]
		}
	}
	return nil
}

// evidenceValue is the first "prefix: value" line of a report's evidence.
func evidenceValue(p *assistant.Proposal, prefix string) string {
	for _, e := range p.Evidence {
		if v, ok := strings.CutPrefix(e, prefix+": "); ok {
			return v
		}
	}
	return ""
}

// UpdateCheckNotice is the notification for an open report about the
// check: summary and body in the desktop's language.
func UpdateCheckNotice(p *assistant.Proposal) (summary, body string) {
	r := RepoCheck{ID: evidenceValue(p, "repository"), Cause: evidenceValue(p, "cause"), Clock: evidenceValue(p, "clock")}
	summary = i18n.G("Updates could not be checked")
	what := r.ID
	if what == "" {
		what = i18n.G("a software source")
	}
	if r.Cause == "unreachable" {
		return summary, i18n.G("%s has not been reachable for more than a week, so this computer may be missing updates. Open Updates and channels to see more.", what)
	}
	return summary, i18n.G("%s could not be checked. %s", what, checkCauseText(r))
}

// noteUpdateCheck shows the notification once per report (also across
// restarts of the shell: the reports already shown are kept in the
// state directory) and withdraws it when the report is gone.
func (c *Core) noteUpdateCheck(ps []assistant.Proposal) {
	mark := filepath.Join(paths.StateDir(), "update-check-notice")
	old, _ := os.ReadFile(mark)
	shown := strings.Fields(string(old))
	p := updateCheckReport(ps)
	if p == nil {
		if len(shown) > 0 && shown[len(shown)-1] != "-" {
			// The report was closed (a check worked again).
			c.Broadcast("notify-clear", map[string]any{"tag": UpdateCheckTag})
			_ = os.WriteFile(mark, []byte(strings.Join(append(shown, "-"), "\n")+"\n"), 0o600)
		}
		return
	}
	sum := sha256.Sum256([]byte(p.ID))
	key := hex.EncodeToString(sum[:8])
	for _, k := range shown {
		if k == key {
			return
		}
	}
	keys := append(shown, key)
	// Only the last few: older reports are long closed.
	var kept []string
	for _, k := range keys {
		if k != "-" {
			kept = append(kept, k)
		}
	}
	if len(kept) > 8 {
		kept = kept[len(kept)-8:]
	}
	_ = os.MkdirAll(filepath.Dir(mark), 0o700)
	_ = os.WriteFile(mark, []byte(strings.Join(kept, "\n")+"\n"), 0o600)
	summary, body := UpdateCheckNotice(p)
	c.Broadcast("notify", map[string]any{"summary": summary, "body": body, "urgency": "normal",
		"app": i18n.G("Updates and channels"), "page": "updates", "tag": UpdateCheckTag})
}
