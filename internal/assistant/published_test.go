package assistant

import (
	"os"
	"path/filepath"
	"testing"
)

// The published list is read without privilege, only from a file of the
// expected owner that nobody else may write.
func TestPublishedPending(t *testing.T) {
	dir := t.TempDir()
	old, oldOwner := ReportsDir, publishedOwner
	ReportsDir, publishedOwner = dir, uint32(os.Getuid())
	defer func() { ReportsDir, publishedOwner = old, oldOwner }()
	if _, err := PublishedPending(); err != ErrNotPublished {
		t.Fatalf("no file: %v", err)
	}
	p := filepath.Join(dir, PendingFile)
	if err := os.WriteFile(p, []byte(`[{"id":"p-0a1b2c","title":"t","status":"pending","title_local":"título"}]`), 0o640); err != nil {
		t.Fatal(err)
	}
	ps, err := PublishedPending()
	if err != nil || len(ps) != 1 || ps[0].ID != "p-0a1b2c" || ps[0].Title != "título" {
		t.Fatalf("published: %+v %v", ps, err)
	}
	_ = os.Chmod(p, 0o666)
	if _, err := PublishedPending(); err == nil {
		t.Error("a file others may write was trusted")
	}
	_ = os.Chmod(p, 0o640)
	publishedOwner = uint32(os.Getuid()) + 1
	if _, err := PublishedPending(); err == nil {
		t.Error("a file of another owner was trusted")
	}
}
