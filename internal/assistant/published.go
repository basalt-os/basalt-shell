package assistant

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// ReportsDir is where the system assistant publishes what administrators
// may read without root (mode 2750 root:wheel): the snapshot list, the
// drivers report and the pending proposals.
var ReportsDir = "/var/lib/basalt-assistant-reports"

// PendingFile is the published pending list in ReportsDir: the same JSON
// as `basalt pending --json`, rewritten (atomically, by rename) whenever
// the list changes.
const PendingFile = "pending.json"

// publishedOwner is the uid the published file must belong to (root;
// tests change it).
var publishedOwner uint32 = 0

// ErrNotPublished: the assistant does not publish its pending list here
// (an older assistant, or a person who may not read the directory).
var ErrNotPublished = errors.New("the pending list is not published")

// PublishedPending reads the published pending list without privilege.
// The file must be root's and writable by root only: anything else is
// not the assistant's and is not trusted.
func PublishedPending() ([]Proposal, error) {
	p := filepath.Join(ReportsDir, PendingFile)
	f, err := os.Open(p)
	if err != nil {
		return nil, ErrNotPublished
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, ErrNotPublished
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Uid != publishedOwner {
		return nil, fmt.Errorf("%s is not root's: ignored", p)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return nil, fmt.Errorf("%s is writable by others: ignored", p)
	}
	if fi.Size() > 8<<20 {
		return nil, fmt.Errorf("%s is too large", p)
	}
	var ps []Proposal
	if err := json.NewDecoder(f).Decode(&ps); err != nil {
		return nil, fmt.Errorf("%s: %v", p, err)
	}
	if ps == nil {
		ps = []Proposal{}
	}
	return markReports(ps), nil
}
