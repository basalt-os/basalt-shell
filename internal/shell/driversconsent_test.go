package shell

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/assistant"
)

func mokProposal(id, check string) assistant.Proposal {
	params := map[string]string{"hash": "$6$x"}
	if check != "" {
		params["check"] = check
	}
	raw, _ := json.Marshal(map[string]any{"kind": "mok.enroll", "params": params})
	return assistant.Proposal{ID: id, Actions: []json.RawMessage{raw}}
}

// A key enrollment asked for on the page applies only while the stored
// proposal carries the check code the page showed next to the number.
func TestCheckMOK(t *testing.T) {
	dir := t.TempDir()
	old := mokAttemptFile
	mokAttemptFile = func() string { return filepath.Join(dir, "mok-attempt.json") }
	defer func() { mokAttemptFile = old }()
	c := &Core{}
	// Nothing asked for here: the command line's enrollments pass.
	if err := c.checkMOK(mokProposal("p-a1b2c3", "5e1f0a9c3b")); err != nil {
		t.Errorf("no attempt recorded: %v", err)
	}
	recordMOKAttempt("p-a1b2c3", "5e1f0a9c3b")
	if err := c.checkMOK(mokProposal("p-a1b2c3", "5e1f0a9c3b")); err != nil {
		t.Errorf("the code shown: %v", err)
	}
	if err := c.checkMOK(mokProposal("p-a1b2c3", "0000000000")); !errors.Is(err, ErrMOKChanged) {
		t.Errorf("another hash under the same id: %v", err)
	}
	if err := c.checkMOK(mokProposal("p-a1b2c3", "")); !errors.Is(err, ErrMOKChanged) {
		t.Errorf("a stored proposal without the code the page showed: %v", err)
	}
	if err := c.checkMOK(mokProposal("p-d4e5f6", "0000000000")); err != nil {
		t.Errorf("another proposal: %v", err)
	}
	if err := c.checkMOK(assistant.Proposal{ID: "p-a1b2c3"}); err != nil {
		t.Errorf("not an enrollment: %v", err)
	}
	// An older assistant gives no code: the page showed none, the stored
	// proposal has none.
	recordMOKAttempt("p-0a0b0c", "")
	if err := c.checkMOK(mokProposal("p-0a0b0c", "")); err != nil {
		t.Errorf("an older assistant: %v", err)
	}
}

// The shell's sheet says that approving the install accepts the license.
func TestDriverSheetLines(t *testing.T) {
	raw, _ := json.Marshal(map[string]any{"kind": "driver.install", "params": map[string]string{"license": "x"}})
	if l := driverSheetLines(assistant.Proposal{Actions: []json.RawMessage{raw}}); len(l) != 1 || !strings.Contains(l[0], "License Agreement") {
		t.Errorf("%v", l)
	}
	if l := driverSheetLines(mokProposal("p-a1b2c3", "5e1f0a9c3b")); len(l) != 1 || !strings.Contains(l[0], "5e1f0a9c3b") {
		t.Errorf("the enrollment's check code: %v", l)
	}
	if l := driverSheetLines(assistant.Proposal{}); l != nil {
		t.Errorf("%v", l)
	}
}
