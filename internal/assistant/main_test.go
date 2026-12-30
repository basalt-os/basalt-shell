package assistant

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestMain keeps the package's tests away from the machine's units: a test
// that needs one installed writes it into its own directory (fakeUnits).
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "basalt-assistant-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	UnitDirs = []string{filepath.Join(dir, "units")}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
