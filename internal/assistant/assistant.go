// Package assistant connects the shell to the Basalt OS system assistant
// (the `basalt` command line): system questions typed in the command bar
// run `basalt` read commands, and the assistant's proposals are shown
// with Apply / Ignore. Apply always goes through the assistant's own
// confirmation flow: `basalt apply ID --yes --confirm CODE`, where CODE
// binds the confirmation to the exact commands the person was shown, run
// through pkexec so the person also authenticates. The shell never
// applies anything by itself.
//
// The assistant's state is readable only by root. Read commands go
// through a small helper (assistant-read) that accepts only read-only
// subcommands; a polkit rule lets local administrators run it without a
// password. When the helper is missing, the shell runs `basalt` as the
// user, which shows previews but cannot store proposals.
package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/basalt-os/basalt-shell/internal/host"
)

// Bridge runs the assistant's command line.
type Bridge struct {
	Basalt string // path of `basalt`
	Helper string // path of the read helper (run through pkexec)
	Pkexec string
	// Admin: the person is an administrator (group wheel), whom polkit
	// lets run the read helper without a password. For anyone else the
	// background refresh of the proposals (Pending) never goes through
	// pkexec, so a person who is not an administrator is not asked for a
	// password at login and every minute after.
	Admin bool
}

// Default finds the tools; ok is false when the assistant is not installed.
func Default() (*Bridge, bool) {
	b := &Bridge{Helper: "/usr/libexec/basalt-shell/assistant-read"}
	if p, err := host.LookPath("basalt"); err == nil {
		b.Basalt = p
	}
	if p, err := host.LookPath("pkexec"); err == nil {
		b.Pkexec = p
	}
	if v := os.Getenv("BASALT_SHELL_ASSISTANT_HELPER"); v != "" {
		b.Helper = v
	}
	return b, b.Basalt != ""
}

// Available reports whether the assistant can be used.
func (b *Bridge) Available() bool { return b != nil && b.Basalt != "" }

var reWord = regexp.MustCompile(`^[A-Za-z0-9@._:-]{1,100}$`)

// readArgs validates a read-only request (the helper checks again).
func readArgs(args []string) error {
	if len(args) == 0 {
		return errors.New("empty request")
	}
	// Updates and channels check every argument themselves (a source's URL
	// and name are not single words).
	if args[0] == "updates" {
		return updatesArgs(args[1:])
	}
	if args[0] == "channels" {
		return channelsArgs(args[1:])
	}
	if args[0] == "keyboard" {
		return keyboardArgs(args[1:])
	}
	if args[0] == "security" {
		return securityArgs(args[1:])
	}
	if args[0] == "fallback" {
		return fallbackArgs(args[1:])
	}
	if args[0] == "snapshots" {
		return snapshotsArgs(args[1:])
	}
	for _, a := range args {
		if !reWord.MatchString(a) && !strings.HasPrefix(a, "--") {
			return fmt.Errorf("invalid argument %q", a)
		}
	}
	if args[0] == "drivers" {
		return driversArgs(args[1:])
	}
	switch args[0] {
	case "status", "disk", "pending", "audit":
	case "why", "show":
		if len(args) < 2 {
			return fmt.Errorf("%s needs an argument", args[0])
		}
	case "fix":
		if len(args) < 2 || args[1] != "selinux" {
			return errors.New("only `fix selinux` is a read request")
		}
	default:
		return fmt.Errorf("%q is not a read-only assistant command", args[0])
	}
	for _, a := range args {
		if a == "--apply" || a == "--yes" || a == "rollback" {
			return errors.New("changes are not run from the command bar")
		}
	}
	return nil
}

func (b *Bridge) run(ctx context.Context, argv []string) (string, error) {
	return b.runFor(ctx, 90*time.Second, argv)
}

// runFor runs a program with a time limit: reads and proposals take
// seconds, a check for updates a few minutes, an apply as long as the
// update takes.
func (b *Bridge) runFor(ctx context.Context, limit time.Duration, argv []string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := host.CommandContext(ctx, argv[0], argv[1:]...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.Stdin = nil
	err := cmd.Run()
	return out.String(), err
}

// Read runs a read-only command and returns its text output.
func (b *Bridge) Read(ctx context.Context, args []string) (string, error) {
	return b.readFor(ctx, 90*time.Second, args)
}

func (b *Bridge) readFor(ctx context.Context, limit time.Duration, args []string) (string, error) {
	if !b.Available() {
		return "", errors.New("the system assistant (basalt) is not installed")
	}
	if err := readArgs(args); err != nil {
		return "", err
	}
	if b.Pkexec != "" {
		if st, err := os.Stat(b.Helper); err == nil && !st.IsDir() {
			out, err := b.runFor(ctx, limit, append([]string{b.Pkexec, b.Helper}, args...))
			if err == nil || !strings.Contains(out, "Not authorized") {
				return out, err
			}
		}
	}
	return b.runFor(ctx, limit, append([]string{b.Basalt}, args...))
}

// Ask runs `basalt ask TEXT` through the helper (the assistant's own
// translator). It fails when the translator is off.
func (b *Bridge) Ask(ctx context.Context, text string) (string, error) {
	if !b.Available() {
		return "", errors.New("the system assistant (basalt) is not installed")
	}
	if len(text) > 500 || strings.ContainsAny(text, "\x00\n") {
		return "", errors.New("request too long")
	}
	if b.Pkexec != "" {
		if _, err := os.Stat(b.Helper); err == nil {
			return b.run(ctx, []string{b.Pkexec, b.Helper, "ask", text})
		}
	}
	return b.run(ctx, []string{b.Basalt, "ask", text})
}

var reRiskItem = regexp.MustCompile(`^(encryption|secure_boot|tpm|audit|ledger)$`)

// securityArgs validates `basalt security` requests (Security and
// Activity): the accepted risks, and storing the audit.run, risk.accept
// or risk.review proposal (applying it still goes through Apply and the
// approval gate).
func securityArgs(rest []string) error {
	switch strings.Join(rest, " ") {
	case "", "risks", "risks --json", "audit":
		return nil
	}
	if len(rest) == 2 && (rest[0] == "accept" || rest[0] == "review") && reRiskItem.MatchString(rest[1]) {
		return nil
	}
	return fmt.Errorf("not a Security and Activity request: security %s", strings.Join(rest, " "))
}

// driversArgs validates `basalt drivers` requests (Additional drivers):
// the report, the license, the step of a driver change being applied, and
// storing the install (with the SHA-256 of the license the person
// accepted), remove, rollback or module CA enrollment proposal. Storing a
// proposal changes nothing: applying it still goes through Apply (pkexec,
// the person authenticates, the confirmation code) or the approval gate.
//
// Every request that reads the report carries --cached: the report is the
// one the assistant's root unit basalt-drivers-refresh.service wrote, so
// no rpm or dnf runs in the desktop's read path.
func driversArgs(rest []string) error {
	bad := fmt.Errorf("not an Additional drivers request: drivers %s", strings.Join(rest, " "))
	switch {
	case len(rest) == 2 && rest[0] == "license" && rest[1] == "nvidia":
		return nil
	case len(rest) == 2 && rest[0] == "--json" && rest[1] == "--cached":
		return nil
	case len(rest) == 3 && rest[0] == "rollback" && rest[1] == "--json" && rest[2] == "--cached":
		return nil
	case len(rest) == 4 && rest[0] == "remove" && rest[1] == "nvidia" && rest[2] == "--json" && rest[3] == "--cached":
		return nil
	case len(rest) == 3 && rest[0] == "mok" && rest[1] == "--json" && rest[2] == "--cached":
		return nil
	case len(rest) == 2 && rest[0] == "progress" && rest[1] == "--json":
		return nil
	case len(rest) >= 4 && rest[0] == "install" && rest[1] == "nvidia" && rest[len(rest)-2] == "--json" && rest[len(rest)-1] == "--cached":
		// Always with the license the page showed (the system records who
		// sent it; the person accepts it by approving the install), and
		// with the consent to preview builds when the page asked for it.
		mid := rest[2 : len(rest)-2]
		if len(mid) > 0 && (mid[0] == "display" || mid[0] == "compute") {
			mid = mid[1:]
		}
		switch {
		case len(mid) == 2 && mid[0] == "--license" && reSHA256.MatchString(mid[1]):
			return nil
		case len(mid) == 4 && mid[0] == "--license" && reSHA256.MatchString(mid[1]) && mid[2] == "--consent" && ReConsent.MatchString(mid[3]):
			return nil
		}
	}
	return bad
}

// ReConsent is a consent token of the system assistant (the consent to
// preview builds of the drivers: preview-builds-1).
var ReConsent = regexp.MustCompile(`^preview-builds-[0-9]{1,3}$`)

var reSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ErrDriversUnsupported: the installed assistant is older than `basalt
// drivers` (before 0.10.0). The Additional drivers page then says that
// driver installation is coming soon instead of showing an error.
var ErrDriversUnsupported = errors.New("the system assistant does not support basalt drivers yet")

// Drivers is the Additional drivers report: the graphics hardware, the
// driver that fits, what installing it changes, the NVIDIA license text,
// the Secure Boot state and the driver's state (trial, in use, fallback).
// The assistant's unit basalt-drivers-refresh.service writes it as root
// (no password for an administrator at the computer); the shell reads it
// (`basalt drivers --json --cached`), so it never runs rpm or dnf.
func (b *Bridge) Drivers(ctx context.Context) (json.RawMessage, error) {
	if !unitInstalled("basalt-drivers-refresh.service") {
		return nil, ErrDriversUnsupported
	}
	if err := b.startAndWait(ctx, "basalt-drivers-refresh.service", 5*time.Minute); err != nil {
		return nil, err
	}
	out, err := b.Read(ctx, []string{"drivers", "--json", "--cached"})
	if err != nil {
		if strings.Contains(out, `unknown command "drivers"`) {
			return nil, ErrDriversUnsupported
		}
		return nil, fmt.Errorf("%v: %s", err, strings.TrimSpace(out))
	}
	var v json.RawMessage
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		return nil, fmt.Errorf("drivers: %v", err)
	}
	return v, nil
}

// DriversPropose stores the driver.install proposal (as root, through the
// read helper) and returns it with its report and confirmation code, for
// the confirmation sheet. variant: "" (the recommendation), display or
// compute. license: the SHA-256 of the NVIDIA Driver License Agreement the
// person read and accepted on the page; the assistant refuses any other
// text and records it in the proposal.
//
// consent: the person's consent to preview builds of the driver, given on
// the page for this install when the report asks for it
// (page.install_consent); "" otherwise. A system before that field never
// asks, and the page sends none.
func (b *Bridge) DriversPropose(ctx context.Context, variant, license, consent string) (Proposal, error) {
	if !reSHA256.MatchString(license) {
		return Proposal{}, errors.New("the install needs the SHA-256 of the license the person accepted")
	}
	if consent != "" && !ReConsent.MatchString(consent) {
		return Proposal{}, errors.New("not a consent of the system assistant")
	}
	args := []string{"drivers", "install", "nvidia"}
	if variant != "" {
		args = append(args, variant)
	}
	args = append(args, "--license", license)
	if consent != "" {
		args = append(args, "--consent", consent)
	}
	return b.stored(ctx, append(args, "--json", "--cached"))
}

// DriversRemove stores the driver.remove proposal.
func (b *Bridge) DriversRemove(ctx context.Context) (Proposal, error) {
	return b.stored(ctx, []string{"drivers", "remove", "nvidia", "--json", "--cached"})
}

// DriversMOK stores the mok.enroll proposal (the Basalt kernel module CA)
// and returns it with the one-time password the assistant made for it and
// its check code. The password is in this answer only: the assistant
// keeps its hash, the shell shows it to the person and keeps it nowhere.
// The check code (the first hex digits of the SHA-256 of that hash, since
// basalt-os PR #33) is shown next to the password and kept with the
// proposal id: before applying, the shell refuses a stored proposal whose
// mok.enroll action carries another code. An older assistant gives none.
func (b *Bridge) DriversMOK(ctx context.Context) (p Proposal, otp, check string, err error) {
	p, err = b.storedWith(ctx, []string{"drivers", "mok", "--json", "--cached"}, func(raw []byte) {
		var x struct {
			OTP   string `json:"one_time_password"`
			Check string `json:"check"`
		}
		if json.Unmarshal(raw, &x) == nil && reOTP.MatchString(x.OTP) {
			otp = x.OTP
			if ReMOKCheck.MatchString(x.Check) {
				check = x.Check
			}
		}
	})
	if err == nil && otp == "" {
		return Proposal{}, "", "", errors.New("the system assistant did not give a one-time password")
	}
	return p, otp, check, err
}

// ReMOKCheck is a mok.enroll check code.
var ReMOKCheck = regexp.MustCompile(`^[0-9a-f]{6,64}$`)

// MOKChecks are the check codes of the mok.enroll actions of a stored
// proposal (none: not an enrollment). A code that is missing reads "".
func (p Proposal) MOKChecks() (codes []string, enroll bool) {
	for _, raw := range p.Actions {
		var a struct {
			Kind   string            `json:"kind"`
			Params map[string]string `json:"params"`
		}
		if json.Unmarshal(raw, &a) != nil || a.Kind != "mok.enroll" {
			continue
		}
		enroll = true
		codes = append(codes, a.Params["check"])
	}
	return codes, enroll
}

// HasAction reports whether the stored proposal has an action of kind.
func (p Proposal) HasAction(kind string) bool {
	for _, raw := range p.Actions {
		var a struct {
			Kind string `json:"kind"`
		}
		if json.Unmarshal(raw, &a) == nil && a.Kind == kind {
			return true
		}
	}
	return false
}

var reOTP = regexp.MustCompile(`^[0-9]{6,16}$`)

// DriversProgress is `basalt drivers progress --json`: the step of a
// driver change being applied (the snapshot, each command, the checks).
func (b *Bridge) DriversProgress(ctx context.Context) (json.RawMessage, error) {
	return b.readJSON(ctx, 30*time.Second, []string{"drivers", "progress", "--json"})
}

// DriversRollback stores the proposal that returns the system to the
// snapshot taken before the NVIDIA driver install.
func (b *Bridge) DriversRollback(ctx context.Context) (Proposal, error) {
	return b.stored(ctx, []string{"drivers", "rollback", "--json", "--cached"})
}

func (b *Bridge) stored(ctx context.Context, args []string) (Proposal, error) {
	return b.storedWith(ctx, args, nil)
}

// storedWith is stored; also hands the raw answer to more (the one-time
// password of a module CA enrollment).
func (b *Bridge) storedWith(ctx context.Context, args []string, more func([]byte)) (Proposal, error) {
	out, err := b.Read(ctx, args)
	if err != nil {
		return Proposal{}, fmt.Errorf("%s", strings.TrimSpace(strings.TrimPrefix(out, "basalt: ")))
	}
	if more != nil {
		more([]byte(out))
	}
	var ref struct {
		ID     string `json:"id"`
		Stored bool   `json:"stored"`
	}
	if err := json.Unmarshal([]byte(out), &ref); err != nil || !reID.MatchString(ref.ID) {
		if more != nil {
			// The answer may hold a one-time password: never repeat it.
			return Proposal{}, errors.New("unexpected answer from basalt")
		}
		return Proposal{}, fmt.Errorf("unexpected answer from basalt: %s", strings.TrimSpace(out))
	}
	if !ref.Stored {
		return Proposal{}, errors.New("the proposal could not be stored (the assistant needs root: is the read helper installed?)")
	}
	return b.Show(ctx, ref.ID)
}

// Proposal is an assistant proposal as the shell shows it.
type Proposal struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// TitleLocal is the title in the reader's language (the assistant
	// 0.13.2 and later write it next to the English title when its
	// catalog has a translation); the shell shows it in place of Title.
	TitleLocal string  `json:"title_local,omitempty"`
	Kind       string  `json:"kind"`
	Subject    string  `json:"subject"`
	Status     string  `json:"status"`
	Severity   float64 `json:"severity"`
	Report     string  `json:"report"` // the assistant's full text, with the exact commands
	Code       string  `json:"code"`   // confirmation code for exactly these commands
	Review     bool    `json:"needs_review"`
	// Evidence lines (a new software source: its key's fingerprint and
	// owner, which the confirmation shows in plain words).
	Evidence []string `json:"evidence,omitempty"`
	// Actions and Hints are the proposal's changes (only counted here).
	Actions []json.RawMessage `json:"actions,omitempty"`
	Hints   []json.RawMessage `json:"hints,omitempty"`
	// ReportOnly: nothing to apply, a report to read ("Nothing will be
	// changed"). The desktop does not count it as waiting for a decision.
	ReportOnly bool `json:"report_only"`
	// Created and LastSeen: when the assistant found the problem and when
	// it saw it last (its daemon sees a problem again on each check).
	Created  time.Time `json:"created,omitempty"`
	LastSeen time.Time `json:"last_seen,omitempty"`
	// Stale: set by the shell (not the assistant) for a proposal the
	// assistant has not seen again for a while: the problem may have been
	// fixed by hand. Shown as "may no longer apply", not counted as
	// waiting for a decision (internal/shell, dismissed.go).
	Stale bool `json:"stale,omitempty"`
	// Result is the outcome of an apply: the checks that ran after it.
	Result *ProposalResult `json:"result,omitempty"`
	// ChecksLocal and ChecksOutputLocal are result.checks[].what and
	// .output in the reader's language, in the same order (the assistant
	// writes them when its catalog has a translation; checks_output_local
	// since basalt-assistant with basalt-os 538d69b).
	ChecksLocal       []string `json:"checks_local,omitempty"`
	ChecksOutputLocal []string `json:"checks_output_local,omitempty"`
	// CheckLines are the checks as the desktop shows them: the localized
	// text when there is one, else the English reference.
	CheckLines []CheckLine `json:"check_lines,omitempty"`
}

// ProposalResult is the part of an apply's result the desktop shows.
type ProposalResult struct {
	OK     bool   `json:"ok"`
	Checks []Step `json:"checks"`
}

// Step is one check outcome of an apply.
type Step struct {
	What   string `json:"what"`
	OK     bool   `json:"ok"`
	Output string `json:"output,omitempty"`
}

// CheckLine is one check of an applied proposal, ready to show.
type CheckLine struct {
	What   string `json:"what"`
	Output string `json:"output,omitempty"`
	OK     bool   `json:"ok"`
}

// localChecks fills CheckLines from the result, preferring the
// assistant's localized texts (checks_local, checks_output_local) and
// falling back to the English ones (an older assistant, or no
// translation).
func (p *Proposal) localChecks() {
	p.CheckLines = nil
	if p.Result == nil {
		return
	}
	for i, c := range p.Result.Checks {
		l := CheckLine{What: c.What, Output: c.Output, OK: c.OK}
		if i < len(p.ChecksLocal) && p.ChecksLocal[i] != "" {
			l.What = p.ChecksLocal[i]
		}
		if i < len(p.ChecksOutputLocal) && p.ChecksOutputLocal[i] != "" {
			l.Output = p.ChecksOutputLocal[i]
		}
		p.CheckLines = append(p.CheckLines, l)
	}
}

// markReports sets ReportOnly on proposals without changes and shows
// each title in the reader's language.
func markReports(ps []Proposal) []Proposal {
	for i := range ps {
		ps[i].ReportOnly = len(ps[i].Actions) == 0 && len(ps[i].Hints) == 0
		ps[i].localTitle()
	}
	return ps
}

// localTitle puts the assistant's translation of the title, when it sent
// one, in place of the English title.
func (p *Proposal) localTitle() {
	if t := strings.TrimSpace(p.TitleLocal); t != "" {
		p.Title = t
	}
}

var (
	reApply = regexp.MustCompile(`basalt apply (p-[0-9a-f]{6})\s.*--confirm ([0-9a-f]{8})`)
)

// FindProposal extracts a proposal id and its confirmation code from a
// rendered report.
func FindProposal(text string) (id, code string) {
	if m := reApply.FindStringSubmatch(text); m != nil {
		return m[1], m[2]
	}
	return "", ""
}

// Pending lists pending proposals with their reports.
func (b *Bridge) Pending(ctx context.Context) ([]Proposal, error) {
	if !b.Admin {
		// The person's own view (no proposals are stored for them); a
		// failure means there is nothing to show, not an error to report.
		out, err := b.run(ctx, []string{b.Basalt, "pending", "--json"})
		var ps []Proposal
		if err != nil || json.Unmarshal([]byte(out), &ps) != nil {
			return []Proposal{}, nil
		}
		return markReports(ps), nil
	}
	out, err := b.Read(ctx, []string{"pending", "--json"})
	if err != nil {
		return nil, fmt.Errorf("%v: %s", err, strings.TrimSpace(out))
	}
	var ps []Proposal
	if err := json.Unmarshal([]byte(out), &ps); err != nil {
		return nil, fmt.Errorf("pending: %v", err)
	}
	return markReports(ps), nil
}

// Show returns one proposal with its rendered report and code.
func (b *Bridge) Show(ctx context.Context, id string) (Proposal, error) {
	var p Proposal
	out, err := b.Read(ctx, []string{"show", id, "--json"})
	if err != nil {
		return p, fmt.Errorf("%v: %s", err, strings.TrimSpace(out))
	}
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		return p, err
	}
	p.localTitle()
	p.localChecks()
	text, err := b.Read(ctx, []string{"show", id})
	if err != nil {
		return p, err
	}
	p.Report = text
	_, p.Code = FindProposal(text)
	return p, nil
}

var reID = regexp.MustCompile(`^p-[0-9a-f]{6}$`)
var reCode = regexp.MustCompile(`^[0-9a-f]{8}$`)

// applyUnit is the assistant's unit that applies one confirmed proposal.
func applyUnit(id, code string) (string, error) {
	if !reID.MatchString(id) || !reCode.MatchString(code) {
		return "", errors.New("invalid proposal id or confirmation code")
	}
	return "basalt-apply@" + id + "_" + code + ".service", nil
}

// ErrNoApplyUnit: the installed assistant is older than its desktop
// executor (basalt-apply@.service).
var ErrNoApplyUnit = errors.New("the system assistant on this computer is too old to apply this from the desktop; update it, or run sudo basalt apply in a terminal")

// Apply runs the assistant's confirmation flow for a proposal the person
// accepted in the shell, where the approval gate does not decide it: it
// starts the assistant's unit basalt-apply@ID_CODE.service, and polkit
// asks for an administrator's password in the shell's own dialog. The
// unit runs `basalt apply ID --yes --confirm CODE` in the assistant's
// executor (it re-checks that the code matches the exact commands, takes
// snapshots, runs, verifies and audits). The shell itself never runs
// basalt apply, dnf or rpm. The answer is the assistant's report of the
// proposal after the apply.
func (b *Bridge) Apply(ctx context.Context, id, code string) (string, error) {
	unit, err := applyUnit(id, code)
	if err != nil {
		return "", err
	}
	if !unitInstalled("basalt-apply@.service") {
		return "", ErrNoApplyUnit
	}
	// Enqueue only: a package transaction may reload or re-execute systemd
	// and dbus, and a client waiting for the job's end can then wait
	// forever. The proposal's own record says when and how it ended.
	start := time.Now()
	if out, err := b.runFor(ctx, 10*time.Minute, []string{systemctl(), "start", "--no-block", unit}); err != nil {
		return strings.TrimSpace(out), fmt.Errorf("not started: %s", strings.TrimSpace(out))
	}
	status := b.waitApplied(ctx, unit, id, start)
	report, _ := b.Read(ctx, []string{"show", id})
	report = strings.TrimSpace(report)
	switch status {
	case "applied", "scheduled":
		return report, nil
	case "":
		return report, errors.New("the assistant did not record a result; see journalctl -u " + unit)
	}
	return report, fmt.Errorf("the proposal %s", status)
}

// waitApplied follows the assistant's unit and the proposal's record
// until the apply ends; it returns the proposal's status then ("" when
// nothing was recorded).
func (b *Bridge) waitApplied(ctx context.Context, unit, id string, start time.Time) string {
	seen := false
	for {
		state, _ := b.runFor(ctx, 30*time.Second, []string{systemctl(), "is-active", unit})
		state = strings.TrimSpace(state)
		running := state == "activating" || state == "active" || state == "reloading"
		seen = seen || running
		if st, at := b.proposalResult(ctx, id); st != "" && st != "pending" && !at.Before(start.Add(-5*time.Second)) {
			return st
		}
		if !running && (seen || time.Since(start) > time.Minute) {
			st, at := b.proposalResult(ctx, id)
			if st != "pending" && !at.Before(start.Add(-5*time.Second)) {
				return st
			}
			return ""
		}
		select {
		case <-ctx.Done():
			return ""
		case <-time.After(2 * time.Second):
		}
	}
}

// proposalResult is a proposal's status and the time of its last result.
func (b *Bridge) proposalResult(ctx context.Context, id string) (string, time.Time) {
	out, err := b.Read(ctx, []string{"show", id, "--json"})
	if err != nil {
		return "", time.Time{}
	}
	var p struct {
		Status string `json:"status"`
		Result *struct {
			Time time.Time `json:"time"`
		} `json:"result"`
	}
	if json.Unmarshal([]byte(out), &p) != nil {
		return "", time.Time{}
	}
	if p.Result == nil {
		return p.Status, time.Time{}
	}
	return p.Status, p.Result.Time
}

// Systemctl is the systemctl program the assistant's units are started
// with; empty finds it on PATH. Tests set a fake (internal/host refuses
// the machine's).
var Systemctl = ""

func systemctl() string {
	if Systemctl != "" {
		return Systemctl
	}
	if p, err := host.LookPath("systemctl"); err == nil {
		return p
	}
	return "/usr/bin/systemctl"
}

// UnitDirs is where the assistant's units are installed. Tests point it
// at a directory of their own: the machine's units would make a test
// answer differently on a computer with Basalt installed.
var UnitDirs = []string{"/usr/lib/systemd/system", "/etc/systemd/system"}

func unitInstalled(name string) bool {
	for _, d := range UnitDirs {
		if _, err := os.Stat(d + "/" + name); err == nil {
			return true
		}
	}
	return false
}

// Submitted is a proposal queued in the approval gate.
type Submitted struct {
	Proposal string `json:"proposal"`
	ID       string `json:"id"` // the gate's request id
	Decision string `json:"decision"`
	Class    string `json:"class"`
	Reason   string `json:"reason"`
	By       string `json:"by"`
	Enforced bool   `json:"enforced"`
}

var reGateID = regexp.MustCompile(`^g-[0-9a-f]{12}$`)

// Submit queues a proposal in the approval gate through the read helper
// (`basalt submit ID --json`, as root): queueing changes nothing; the
// person then decides on the shell's sheet, which answers the gate, and
// the gate's executor applies it.
func (b *Bridge) Submit(ctx context.Context, id string) (Submitted, error) {
	var s Submitted
	if !reID.MatchString(id) {
		return s, errors.New("invalid proposal id")
	}
	if b.Pkexec == "" {
		return s, errors.New("pkexec is not installed")
	}
	out, err := b.run(ctx, []string{b.Pkexec, b.Helper, "submit", id})
	if err != nil {
		return s, fmt.Errorf("%v: %s", err, strings.TrimSpace(out))
	}
	if err := json.Unmarshal([]byte(out), &s); err != nil || !reGateID.MatchString(s.ID) {
		return s, fmt.Errorf("unexpected answer from basalt submit: %s", strings.TrimSpace(out))
	}
	return s, nil
}

// Ignore closes a proposal without running it (recorded by the assistant).
func (b *Bridge) Ignore(ctx context.Context, id string) (string, error) {
	if !reID.MatchString(id) {
		return "", errors.New("invalid proposal id")
	}
	if b.Pkexec == "" {
		return "", errors.New("pkexec is not installed")
	}
	return b.run(ctx, []string{b.Pkexec, b.Basalt, "ignore", id, "--reason", "ignored from the desktop shell"})
}

var reUnderstood = regexp.MustCompile(`(?m)^Understood as: basalt ([a-z0-9@._: -]+)$`)

// Understood extracts the command from `basalt ask --dry-run` output
// ("Understood as: basalt why nginx"). Only read-only commands are
// returned; a change (apply, rollback) is never run from a request in
// natural language.
func Understood(out string) []string {
	m := reUnderstood.FindStringSubmatch(out)
	if m == nil {
		return nil
	}
	args := strings.Fields(m[1])
	if readArgs(args) != nil {
		return nil
	}
	// Updates and channels: only their reports. Checking, and storing a
	// proposal (an update, a channel, a source), start from the page.
	if (args[0] == "updates" || args[0] == "channels") && len(args) > 1 {
		return nil
	}
	// The keyboard: storing keyboard.system starts from Settings, Keyboard.
	if args[0] == "keyboard" && (len(args) < 2 || args[1] == "set") {
		return nil
	}
	// Snapshots: only the list. Storing a rollback, a delete, a cleanup
	// or a snapshot by hand starts from Settings, Snapshots.
	if args[0] == "snapshots" && len(args) > 1 && args[1] != "--json" {
		return nil
	}
	// The fallback's login screen: storing desktop.fallback starts from
	// Settings, About (or basalt fallback in a terminal).
	if args[0] == "fallback" && len(args) > 1 && args[1] != "--json" {
		return nil
	}
	return args
}

// TranslateHelper returns a function that posts a chat completions body
// to the system's local model through the read helper (pkexec), for users
// who may not open the model's socket. Nil when the helper is missing.
func (b *Bridge) TranslateHelper() func(ctx context.Context, body []byte) ([]byte, error) {
	if b == nil || b.Pkexec == "" {
		return nil
	}
	if _, err := os.Stat(b.Helper); err != nil {
		return nil
	}
	return func(ctx context.Context, body []byte) ([]byte, error) {
		if len(body) > 64<<10 {
			return nil, errors.New("translator request too large")
		}
		ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		cmd := host.CommandContext(ctx, b.Pkexec, b.Helper, "translate")
		cmd.Stdin = bytes.NewReader(body)
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		if err := cmd.Run(); err != nil {
			return nil, fmt.Errorf("translator helper: %v: %s", err, strings.TrimSpace(errb.String()))
		}
		return out.Bytes(), nil
	}
}
