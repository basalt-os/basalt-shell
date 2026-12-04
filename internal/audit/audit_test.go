package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A chain written before records had kinds keeps verifying after newer
// records (with a kind) are appended to it, and the hash covers the kind.
func TestKindInChain(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.jsonl")
	// Two records in the format of earlier versions (no "kind" field).
	old := Record{Seq: 1, Type: "apply", Actor: "ui", Text: "theme"}
	old.Hash = hashOf(old)
	old2 := Record{Seq: 2, Type: "ui", Actor: "ui", Text: "wifi.connect", Data: map[string]any{"ok": true}, Prev: old.Hash}
	old2.Hash = hashOf(old2)
	var b strings.Builder
	for _, r := range []Record{old, old2} {
		line, err := jsonLine(r)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(line, `"kind"`) {
			t.Fatalf("a record without a kind writes one: %s", line)
		}
		b.WriteString(line)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := l.Append("network.wifi", "ui", "ui", "wifi.connect", map[string]any{"ssid": "HomeNet"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Kind != "network.wifi" || r.Prev != old2.Hash {
		t.Fatalf("appended record: %+v", r)
	}
	if n, err := Verify(path); err != nil || n != 3 {
		t.Fatalf("verify: %d %v", n, err)
	}
	if got := l.Tail(0); len(got) != 3 || got[2].Kind != "network.wifi" || got[0].Kind != "" {
		t.Fatalf("tail: %+v", got)
	}
	// Changing the kind breaks the chain.
	raw, _ := os.ReadFile(path)
	edited := strings.Replace(string(raw), `"kind":"network.wifi"`, `"kind":"proposal"`, 1)
	if edited == string(raw) {
		t.Fatal("kind not found in the file")
	}
	if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(path); err == nil || !strings.Contains(err.Error(), "hash mismatch") {
		t.Fatalf("an edited kind verifies: %v", err)
	}
}

func jsonLine(r Record) (string, error) {
	b, err := json.Marshal(r)
	return string(b) + "\n", err
}
