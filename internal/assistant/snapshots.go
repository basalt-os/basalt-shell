package assistant

// Settings, Snapshots: the system's snapshots (basalt snapshots page),
// what differs between one of them and the system now, and the proposals
// to roll back, delete, clean up or take a snapshot by hand. The reports
// are written as root by the assistant's unit
// basalt-snapshots-report@.service (sizes from btrfs quota groups, the
// package summaries of each transaction); the shell reads them with
// --cached, so no rpm, snapper or btrfs change runs in its read path.
// Every change is the assistant's proposal, stored through the read
// helper and applied like any other (the shell's sheet, then polkit or
// the approval gate).

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ErrSnapshotsUnsupported: the installed assistant is older than the
// Snapshots page's commands (basalt snapshots page). The page then says
// so instead of showing an error.
var ErrSnapshotsUnsupported = errors.New("the system assistant does not support the Snapshots page yet")

// snapshotsReportUnit is the assistant's unit for one report: "list", or
// "packages-N", "files-N".
func snapshotsReportUnit(instance string) (string, error) {
	if !reSnapInstance.MatchString(instance) {
		return "", fmt.Errorf("invalid snapshots report %q", instance)
	}
	return "basalt-snapshots-report@" + instance + ".service", nil
}

var (
	reSnapInstance = regexp.MustCompile(`^(?:list|space|(?:packages|files)-[1-9][0-9]{0,6})$`)
	reSnapNum      = regexp.MustCompile(`^[1-9][0-9]{0,6}$`)
	// reSnapList: numbers of at most 7 digits, at most 200 of them (Go's
	// regexp bounds nested repeats, so the count is checked by snapList).
	reSnapList = regexp.MustCompile(`^[1-9][0-9]{0,6}(?:,[1-9][0-9]{0,6})*$`)
	reHexText  = regexp.MustCompile(`^(?:[0-9a-f]{2}){1,320}$`)
)

func snapList(s string) bool {
	return reSnapList.MatchString(s) && strings.Count(s, ",") < 200
}

// snapshotsArgs validates `basalt snapshots` requests (the read helper
// checks the same forms again).
func snapshotsArgs(rest []string) error {
	bad := fmt.Errorf("not a Snapshots request: snapshots %s", strings.Join(rest, " "))
	switch {
	case len(rest) == 0, len(rest) == 1 && rest[0] == "--json":
		return nil
	case len(rest) == 3 && rest[0] == "page" && rest[1] == "--json" && rest[2] == "--cached":
		return nil
	case len(rest) == 4 && rest[0] == "changes" && reSnapNum.MatchString(rest[1]) && rest[2] == "--json" && rest[3] == "--cached":
		return nil
	case len(rest) == 5 && rest[0] == "changes" && reSnapNum.MatchString(rest[1]) && rest[2] == "--files" && rest[3] == "--json" && rest[4] == "--cached":
		return nil
	case len(rest) == 4 && rest[0] == "propose" && rest[1] == "rollback" && reSnapNum.MatchString(rest[2]) && rest[3] == "--json":
		return nil
	case len(rest) == 4 && rest[0] == "propose" && rest[1] == "delete" && snapList(rest[2]) && rest[3] == "--json":
		return nil
	case len(rest) == 5 && rest[0] == "propose" && rest[1] == "cleanup" && rest[2] == "--expect" && snapList(rest[3]) && rest[4] == "--json":
		return nil
	case len(rest) == 5 && rest[0] == "propose" && rest[1] == "create" && rest[2] == "--description-hex" && reHexText.MatchString(rest[3]) && rest[4] == "--json":
		return nil
	}
	return bad
}

// SnapshotsPage is the page report (`basalt snapshots page --json
// --cached`): the entries with what made them, the running and default
// snapshots, sizes as last measured, the cleanup plan. It returns at once
// from the cache; Refresh measures again.
func (b *Bridge) SnapshotsPage(ctx context.Context) (json.RawMessage, error) {
	if !unitInstalled("basalt-snapshots-report@.service") {
		return nil, ErrSnapshotsUnsupported
	}
	v, err := b.readJSON(ctx, 30*time.Second, []string{"snapshots", "page", "--json", "--cached"})
	// An assistant without the page's commands (its units newer than its
	// command line, or the other way round) answers "unknown".
	if errors.Is(err, ErrUpdatesUnsupported) || (err != nil && strings.Contains(err.Error(), "unknown: basalt snapshots page")) {
		return nil, ErrSnapshotsUnsupported
	}
	return v, err
}

// SnapshotsRefresh runs the assistant's unit that measures the snapshots
// (sizes, package summaries, the running and default snapshots) and waits
// for it (bounded).
func (b *Bridge) SnapshotsRefresh(ctx context.Context) error {
	unit, _ := snapshotsReportUnit("list")
	return b.startAndWait(ctx, unit, 10*time.Minute)
}

// SnapshotsMeasure runs the assistant's one bounded measurement of what the
// kept snapshots hold (btrfs filesystem du, without turning quotas on) and
// waits for it; the page report then carries it.
func (b *Bridge) SnapshotsMeasure(ctx context.Context) error {
	unit, _ := snapshotsReportUnit("space")
	return b.startAndWait(ctx, unit, 12*time.Minute)
}

// SnapshotChanges is what differs between snapshot n and the system now:
// the packages, or with files the changed files (capped). The assistant's
// unit computes it as root; the answer is its report.
func (b *Bridge) SnapshotChanges(ctx context.Context, n int, files bool) (json.RawMessage, error) {
	kind := "packages"
	if files {
		kind = "files"
	}
	num := strconv.Itoa(n)
	unit, err := snapshotsReportUnit(kind + "-" + num)
	if err != nil {
		return nil, err
	}
	if !unitInstalled("basalt-snapshots-report@.service") {
		return nil, ErrSnapshotsUnsupported
	}
	if err := b.startAndWait(ctx, unit, 10*time.Minute); err != nil {
		return nil, err
	}
	args := []string{"snapshots", "changes", num, "--json", "--cached"}
	if files {
		args = []string{"snapshots", "changes", num, "--files", "--json", "--cached"}
	}
	return b.readJSON(ctx, 30*time.Second, args)
}

// SnapshotRequest is a change the Snapshots page asks for.
type SnapshotRequest struct {
	Op string `json:"op"` // rollback, delete, cleanup, create
	// Snapshot: the one to roll back to.
	Snapshot int `json:"snapshot,omitempty"`
	// Snapshots: those to delete, or for cleanup the list the preview
	// showed (the assistant refuses when the list changed since).
	Snapshots []int `json:"snapshots,omitempty"`
	// Description of a snapshot taken by hand.
	Description string `json:"description,omitempty"`
}

// CheckSnapshotDescription is the assistant's rule for the description
// of a snapshot taken by hand: letters, digits, spaces and common
// punctuation, 1 to 80 characters, not starting with a dash.
func CheckSnapshotDescription(d string) error {
	if !utf8.ValidString(d) || d == "" || strings.TrimSpace(d) != d {
		return errors.New("the description is empty or starts or ends with a space")
	}
	if utf8.RuneCountInString(d) > 80 {
		return errors.New("the description is longer than 80 characters")
	}
	if strings.HasPrefix(d, "-") {
		return errors.New("the description may not start with a dash")
	}
	for _, r := range d {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || strings.ContainsRune(".,:;()'!?-_/+#&@", r) {
			continue
		}
		return fmt.Errorf("the description may not contain %q", r)
	}
	return nil
}

func numList(ns []int) (string, error) {
	if len(ns) == 0 || len(ns) > 200 {
		return "", errors.New("no snapshots, or too many")
	}
	s := make([]string, len(ns))
	for i, n := range ns {
		if n <= 0 || n > 9999999 {
			return "", fmt.Errorf("%d is not a snapshot number", n)
		}
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, ","), nil
}

// SnapshotArgs turns a request into the assistant's command (checked).
func SnapshotArgs(r SnapshotRequest) ([]string, error) {
	var args []string
	switch r.Op {
	case "rollback":
		if r.Snapshot <= 0 || r.Snapshot > 9999999 {
			return nil, errors.New("not a snapshot number")
		}
		args = []string{"snapshots", "propose", "rollback", strconv.Itoa(r.Snapshot), "--json"}
	case "delete", "cleanup":
		l, err := numList(r.Snapshots)
		if err != nil {
			return nil, err
		}
		if r.Op == "delete" {
			args = []string{"snapshots", "propose", "delete", l, "--json"}
		} else {
			args = []string{"snapshots", "propose", "cleanup", "--expect", l, "--json"}
		}
	case "create":
		if err := CheckSnapshotDescription(r.Description); err != nil {
			return nil, err
		}
		args = []string{"snapshots", "propose", "create", "--description-hex", hex.EncodeToString([]byte(r.Description)), "--json"}
	default:
		return nil, fmt.Errorf("unknown snapshot change %q", r.Op)
	}
	if err := readArgs(args); err != nil {
		return nil, err
	}
	return args, nil
}

// SnapshotsPropose stores the assistant's proposal (snapshot.rollback,
// snapshot.delete, snapshot.create) and returns it for the confirmation.
func (b *Bridge) SnapshotsPropose(ctx context.Context, r SnapshotRequest) (Proposal, error) {
	args, err := SnapshotArgs(r)
	if err != nil {
		return Proposal{}, err
	}
	return b.stored(ctx, args)
}

// ErrNoKeepUnit: the system assistant is older than the unit that keeps
// the snapshot started from the boot menu.
var ErrNoKeepUnit = errors.New("this system cannot keep the snapshot from the desktop: run sudo basalt-rollback in a terminal, then restart")

// KeepBooted makes the snapshot this computer started from (read only,
// from the boot menu) the system from the next start: the assistant's unit
// basalt-snapshot-keep.service, which asks for an administrator's password
// (polkit, the shell's dialog). The proposal store is read-only on such a
// start, so this is not a proposal.
func (b *Bridge) KeepBooted(ctx context.Context) error {
	const unit = "basalt-snapshot-keep.service"
	if !unitInstalled(unit) {
		return ErrNoKeepUnit
	}
	out, err := b.runFor(ctx, 15*time.Minute, []string{systemctl(), "start", unit})
	if err != nil {
		return fmt.Errorf("the snapshot was not kept: %s", strings.TrimSpace(out))
	}
	return nil
}

// Dismiss closes a stored proposal the person declined (basalt ignore,
// through the read helper): a declined change is never applied later.
func (b *Bridge) Dismiss(ctx context.Context, id string) error {
	if !reID.MatchString(id) {
		return errors.New("invalid proposal id")
	}
	if b.Pkexec == "" {
		return errors.New("pkexec is not installed")
	}
	out, err := b.run(ctx, []string{b.Pkexec, b.Helper, "dismiss", id})
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(out))
	}
	return nil
}
