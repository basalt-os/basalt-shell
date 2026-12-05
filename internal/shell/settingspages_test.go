package shell

import (
	"os"
	"regexp"
	"testing"
)

// Every page of the Settings window can be opened by settings.open (the
// command bar, notifications that name a page): the displays, dock,
// network and keyboard pages came from separate branches, each adding
// its own page to shell/Settings.qml.
func TestSettingsOpenKnowsEveryPage(t *testing.T) {
	b, err := os.ReadFile("../../shell/Settings.qml")
	if err != nil {
		t.Fatal(err)
	}
	ids := regexp.MustCompile(`\{ id: "([a-z]+)", label: Tr\.t\(`).FindAllStringSubmatch(string(b), -1)
	if len(ids) < 13 {
		t.Fatalf("only %d pages found in Settings.qml: is the scan broken?", len(ids))
	}
	for _, m := range ids {
		if !oneOf(m[1], pages...) {
			t.Errorf("settings.open cannot open the %q page", m[1])
		}
		shown := regexp.MustCompile(`visible: Ui\.settingsPage === "` + m[1] + `"`)
		if !shown.Match(b) {
			t.Errorf("no content is shown for the %q page", m[1])
		}
	}
}
