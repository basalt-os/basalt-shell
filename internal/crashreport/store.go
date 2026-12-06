package crashreport

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// What the person decided about a problem (a signature).
const (
	// Offered: the notice was shown, no answer yet.
	Offered = "offered"
	// Later: "Not now": offered once more, at the next session.
	Later = "later"
	// Declined: "Not now" a second time; not offered again.
	Declined = "declined"
	// Saved: "Save only": kept on this computer, not offered again.
	Saved = "saved"
	// Reported: the issue page was opened; Link is the issue the person
	// pasted back, when they did.
	Reported = "reported"
	// Never: "Never for this problem".
	Never = "never"
)

// Decision is what is remembered about one signature.
type Decision struct {
	Status    string    `json:"status"`
	Component string    `json:"component"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
	Count     int       `json:"count"`
	At        time.Time `json:"at,omitempty"` // when the person answered
	Link      string    `json:"link,omitempty"`
	File      string    `json:"file,omitempty"` // the saved copy
	// Shown: the session (boot) the notice was last shown in.
	Shown string `json:"shown,omitempty"`
	// Report: every occurrence so far, merged (the last maxTimes times).
	Report *Group `json:"report,omitempty"`
}

// maxTimes: the times a report keeps.
const maxTimes = 50

// merge adds g's occurrences to the stored report.
func (d *Decision) merge(g *Group) {
	if d.Report == nil {
		c := *g
		c.Times = append([]time.Time(nil), g.Times...)
		c.Versions = append([]string(nil), g.Versions...)
		c.After = nil
		d.Report = &c
	} else {
		d.Report.Times = append(d.Report.Times, g.Times...)
		for _, v := range g.Versions {
			if !contains(d.Report.Versions, v) {
				d.Report.Versions = append(d.Report.Versions, v)
			}
		}
		if len(g.Frames) > len(d.Report.Frames) {
			d.Report.Frames = g.Frames
		}
		if g.Unit != "" {
			d.Report.Unit = g.Unit
		}
	}
	for k, n := range g.After {
		if d.Report.After == nil {
			d.Report.After = map[string]int{}
		}
		d.Report.After[k] += n
	}
	if n := len(d.Report.Times); n > maxTimes {
		d.Report.Times = d.Report.Times[n-maxTimes:]
	}
}

// state is the file's content.
type state struct {
	// Off: the person turned the notice off (Settings, About).
	Off bool `json:"off,omitempty"`
	// Checked: crashes up to this time were looked at.
	Checked    time.Time            `json:"checked"`
	Signatures map[string]*Decision `json:"signatures"`
}

// Store keeps the decisions and the saved reports in Dir
// (~/.local/state/basalt/reports), readable by the person only.
type Store struct {
	Dir string
	mu  sync.Mutex
	st  state
}

// DefaultDir is ~/.local/state/basalt/reports (XDG_STATE_HOME honored).
func DefaultDir() string {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "basalt", "reports")
}

// Open reads the store (an empty one when there is no file yet).
func Open(dir string) *Store {
	s := &Store{Dir: dir}
	b, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err == nil {
		_ = json.Unmarshal(b, &s.st)
	}
	if s.st.Signatures == nil {
		s.st.Signatures = map[string]*Decision{}
	}
	return s
}

func (s *Store) save() error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.Dir, ".state.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.Dir, "state.json"))
}

// Enabled reports whether the notice is on.
func (s *Store) Enabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.st.Off
}

// SetEnabled turns the notice on or off.
func (s *Store) SetEnabled(on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st.Off = !on
	return s.save()
}

// Checked is the time crashes were last looked at (zero: never).
func (s *Store) Checked() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.Checked
}

// SetChecked records that crashes up to t were looked at.
func (s *Store) SetChecked(t time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st.Checked = t
	return s.save()
}

// Get is the decision about a signature (nil: never seen).
func (s *Store) Get(sig string) *Decision {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.st.Signatures[sig]; d != nil {
		c := *d
		return &c
	}
	return nil
}

// Seen records new occurrences of a report and says whether to offer it
// now (boot is this session's): a new problem, or one the person put off
// once ("Not now") in an earlier session. Problems reported, saved,
// declined or never wanted are not offered again; reported is true for a
// problem reported before (the notice then says so).
func (s *Store) Seen(g *Group, boot string) (offer, reported bool, d Decision) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.st.Signatures[g.Signature]
	if cur == nil {
		cur = &Decision{Status: Offered, Component: g.Component, FirstSeen: g.Times[0]}
		s.st.Signatures[g.Signature] = cur
	}
	if g.Last().After(cur.LastSeen) {
		cur.LastSeen = g.Last()
	}
	cur.Count += g.Count()
	cur.merge(g)
	switch cur.Status {
	case Offered:
		offer = cur.Shown != boot
	case Later:
		offer = cur.Shown != boot
	case Reported:
		reported = true
	}
	if offer {
		cur.Shown = boot
	}
	_ = s.save()
	return offer, reported, *cur
}

// Reoffer marks the problems put off once ("Not now") in an earlier
// session as shown in this one, and returns them: they are asked about
// once more.
func (s *Store) Reoffer(boot string) []Decision {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Decision
	for _, d := range s.st.Signatures {
		if d.Status == Later && d.Shown != boot && d.Report != nil {
			d.Shown = boot
			out = append(out, *d)
		}
	}
	if len(out) > 0 {
		_ = s.save()
	}
	return out
}

// Pending are the problems waiting for an answer in this session (boot):
// shown and not answered, newest first.
func (s *Store) Pending(boot string) []Decision {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Decision
	for _, d := range s.st.Signatures {
		if (d.Status == Offered || d.Status == Later) && d.Shown == boot && d.Report != nil {
			out = append(out, *d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeen.After(out[j].LastSeen) })
	return out
}

// Decide records the person's answer about a signature.
func (s *Store) Decide(sig, status string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.st.Signatures[sig]
	if d == nil {
		return errors.New("unknown report")
	}
	switch status {
	case Later:
		if d.Status == Later {
			status = Declined
		}
	case Saved, Reported, Never:
	default:
		return fmt.Errorf("unknown decision %q", status)
	}
	if d.Status == Reported && status == Saved {
		status = Reported // saving again keeps the report's date and link
	}
	d.Status = status
	if status != Later {
		d.At = time.Now().UTC()
	}
	return s.save()
}

// reIssue: a link the person pastes back must be an issue (or pull
// request) of one of the Basalt OS repositories.
var reIssue = regexp.MustCompile(`^https://github\.com/basalt-os/[A-Za-z0-9._-]+/(issues|pull)/\d+$`)

// SetLink stores the issue's link for a reported problem.
func (s *Store) SetLink(sig, link string) error {
	link = strings.TrimSpace(link)
	if !reIssue.MatchString(link) {
		return errors.New("the link must be an issue of github.com/basalt-os")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.st.Signatures[sig]
	if d == nil {
		return errors.New("unknown report")
	}
	d.Link = link
	if d.Status != Reported {
		d.Status, d.At = Reported, time.Now().UTC()
	}
	return s.save()
}

// SaveText keeps the report's text in Dir and remembers where.
func (s *Store) SaveText(sig, text string, at time.Time) (string, error) {
	if !reSig.MatchString(sig) {
		return "", errors.New("invalid report")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return "", err
	}
	name := fmt.Sprintf("crash-%s-%s.txt", at.UTC().Format("20060102-150405"), sig)
	p := filepath.Join(s.Dir, name)
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		return "", err
	}
	if d := s.st.Signatures[sig]; d != nil {
		d.File = p
	}
	return p, s.save()
}

var reSig = regexp.MustCompile(`^[0-9a-f]{12}$`)

// ValidSignature reports whether s looks like a signature.
func ValidSignature(s string) bool { return reSig.MatchString(s) }
