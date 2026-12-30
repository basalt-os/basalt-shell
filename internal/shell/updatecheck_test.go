package shell

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/assistant"
)

// What `basalt updates --json` says with the per repository check
// (assistant 0.14), as captured in the lab VM: the basalt repository's
// signature expired, Fedora's repositories worked.
const updatesExpired = `{"checked":"2026-12-28T10:00:00Z","updates":[],"counts":{},"errors":[],
 "check":{"at":"2026-12-29T19:30:00Z","state":"failed","notice":true,"offline_limit_hours":168,"last_ok":"2026-12-28T10:00:00Z",
  "clock":{"now":"2026-12-29T19:30:00Z","synced":true},
  "repos":[{"id":"basalt","name":"Basalt OS 44 - x86_64","basalt":true,"ok":false,"cause":"signature_expired",
    "signed_at":"2026-11-19T19:25:05Z","expired_at":"2026-12-19T19:25:05Z","detail":"repomd.xml GPG signature verification error","last_ok":"2026-12-28T10:00:00Z","failing_since":"2026-12-29T19:30:00Z"},
   {"id":"basalt-source-MARKER","basalt":false,"ok":false,"cause":"signature_mismatch","detail":"MARKER"},
   {"id":"fedora","ok":true,"last_ok":"2026-12-29T19:30:00Z"}]}}`

func TestUpdatesReportStates(t *testing.T) {
	now := time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC)
	r := UpdatesReport([]byte(updatesExpired), now)
	if r.State != "not-checked" || r.UpToDate || r.Check != "failed" || !r.Notice || len(r.Failed) != 2 || r.Repositories != 3 {
		t.Fatalf("expired: %+v", r)
	}
	txt := UpdatesReportText(r)
	for _, w := range []string{"State:                not-checked", "Up to date:           false", "basalt: signature_expired", "signature expired 2026-12-19T19:25:05Z", "Last good check:      2026-12-28T10:00:00Z", "Clock kept by NTP:    true"} {
		if !strings.Contains(txt, w) {
			t.Errorf("text: %q missing in\n%s", w, txt)
		}
	}
	cases := map[string]string{
		`{"checked":"2026-12-29T19:00:00Z","updates":[],"counts":{},"check":{"state":"ok","repos":[{"id":"basalt","ok":true}]}}`:                             "up-to-date",
		`{"checked":"2026-12-29T19:00:00Z","updates":[{}],"counts":{"total":1},"check":{"state":"ok","repos":[{"id":"basalt","ok":true}]}}`:                  "updates-waiting",
		`{"checked":"2026-12-29T19:00:00Z","updates":[],"counts":{},"check":{"state":"offline","repos":[{"id":"basalt","ok":false,"cause":"unreachable"}]}}`: "offline",
		`{"updates":[],"counts":{},"check":{"state":"never","repos":[]}}`:                                                                                    "never-checked",
		// An assistant before the per repository check.
		`{"checked":"2026-12-29T19:00:00Z","updates":[],"counts":{},"errors":["dnf makecache: ..."]}`: "not-checked",
		`{"checked":"2026-12-29T19:00:00Z","updates":[],"counts":{}}`:                                 "unknown",
		`{"updates":[],"counts":{}}`: "never-checked",
		`{"coming_soon":true}`:       "unknown",
	}
	for raw, want := range cases {
		r := UpdatesReport([]byte(raw), now)
		if r.State != want {
			t.Errorf("%s: state %s, want %s", raw, r.State, want)
		}
		if r.UpToDate != (want == "up-to-date") {
			t.Errorf("%s: up to date %t", raw, r.UpToDate)
		}
	}
}

func TestUpdatesAnswersNeverSayUpToDateWhenNotChecked(t *testing.T) {
	when := func(s string) string { return s }
	freshNow = func() time.Time { return time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC) }
	defer func() { freshNow = time.Now }()
	a := UpdatesAnswer([]byte(updatesExpired), when)
	if strings.Contains(a, "up to date.") || !strings.Contains(a, "basalt") || !strings.Contains(a, "expired") || !strings.Contains(a, "2026-12-28T10:00:00Z") {
		t.Fatalf("answer: %s", a)
	}
	if a := UpdateCheckAnswer([]byte(updatesExpired)); strings.HasPrefix(a, "Checked: the system is up to date") || !strings.Contains(a, "could not be checked") {
		t.Fatalf("check answer: %s", a)
	}
	off := `{"checked":"2026-12-28T10:00:00Z","updates":[],"counts":{},"check":{"state":"offline","repos":[{"id":"basalt","ok":false,"cause":"unreachable"}]}}`
	if a := UpdatesAnswer([]byte(off), when); !strings.Contains(a, "no connection") || strings.Contains(a, "Not up to date") {
		t.Fatalf("offline answer: %s", a)
	}
	ok := `{"checked":"2026-12-29T19:30:00Z","updates":[],"counts":{},"check":{"state":"ok","repos":[{"id":"basalt","ok":true}]}}`
	if a := UpdatesAnswer([]byte(ok), when); a != "The system is up to date. Last checked: 2026-12-29T19:30:00Z." {
		t.Fatalf("ok answer: %s", a)
	}
	clock := `{"updates":[],"counts":{},"check":{"state":"failed","clock":{"suspect":"behind"},"repos":[{"id":"basalt","basalt":true,"ok":false,"cause":"signature_not_yet_valid","clock":"behind"}]}}`
	if a := UpdatesAnswer([]byte(clock), when); !strings.Contains(a, "clock is probably behind") || !strings.Contains(a, "never") {
		t.Fatalf("clock answer: %s", a)
	}
}

func TestUpdatesForAgentsCheck(t *testing.T) {
	v := updatesForAgents(json.RawMessage(updatesExpired)).(map[string]any)
	js, _ := json.Marshal(v)
	if strings.Contains(string(js), "MARKER") {
		t.Fatalf("a source the person added is named for agents: %s", js)
	}
	ck, _ := v["check"].(map[string]any)
	if ck == nil || ck["state"] != "failed" || ck["failed_other_sources"] != 1 || ck["repositories"] != 3 {
		t.Fatalf("check for agents: %s", js)
	}
	failed, _ := ck["failed"].([]any)
	if len(failed) != 1 || failed[0].(map[string]any)["cause"] != "signature_expired" {
		t.Fatalf("failed for agents: %s", js)
	}
	// The readout works on the agent's view too.
	r := UpdatesReport(js, time.Now())
	if r.State != "not-checked" || len(r.Failed) != 1 || r.FailedOther != 1 || r.Repositories != 3 {
		t.Fatalf("readout from the agent view: %+v", r)
	}
}

func TestUpdateCheckNotifiesOnceAndWithdraws(t *testing.T) {
	c, _, dir := newCore(t)
	t.Setenv("BASALT_SHELL_STATE_DIR", dir+"/state")
	ch, cancel := c.Subscribe()
	defer cancel()
	events := func() (notes []map[string]any, clears int) {
		for len(ch) > 0 {
			ev := <-ch
			switch ev.Event {
			case "notify":
				notes = append(notes, ev.Data.(map[string]any))
			case "notify-clear":
				clears++
			}
		}
		return
	}
	rep := assistant.Proposal{ID: "p-abc123", Kind: "updates", Subject: "update.check", Status: "pending",
		Evidence: []string{"repository: basalt", "cause: signature_expired", "clock synchronized: true"}}
	other := assistant.Proposal{ID: "p-000001", Kind: "unit", Subject: "x.service", Status: "pending"}

	c.noteUpdateCheck([]assistant.Proposal{other, rep})
	n, cl := events()
	if len(n) != 1 || cl != 0 || n[0]["page"] != "updates" || n[0]["tag"] != UpdateCheckTag ||
		!strings.Contains(n[0]["body"].(string), "basalt") || !strings.Contains(n[0]["body"].(string), "expired") {
		t.Fatalf("first: %v %d", n, cl)
	}
	// The same report again (every change of the list, a new shell): no
	// second notification.
	c.noteUpdateCheck([]assistant.Proposal{rep, other})
	c2, _, _ := newCore(t)
	ch2, cancel2 := c2.Subscribe()
	defer cancel2()
	c2.noteUpdateCheck([]assistant.Proposal{rep})
	if n, _ := events(); len(n) != 0 || len(ch2) != 0 {
		t.Fatalf("repeated: %v, other core %d", n, len(ch2))
	}
	// The assistant closed it (a check worked): withdrawn once.
	c.noteUpdateCheck([]assistant.Proposal{other})
	c.noteUpdateCheck([]assistant.Proposal{other})
	if n, cl := events(); len(n) != 0 || cl != 1 {
		t.Fatalf("withdraw: %v %d", n, cl)
	}
	// A new report later (the problem came back): told again.
	rep2 := rep
	rep2.ID = "p-def456"
	rep2.Evidence = []string{"repository: basalt", "cause: unreachable"}
	c.noteUpdateCheck([]assistant.Proposal{rep2})
	if n, _ := events(); len(n) != 1 || !strings.Contains(n[0]["body"].(string), "more than a week") {
		t.Fatalf("again: %v", n)
	}
	// Each cause has its words.
	for cause, want := range map[string]string{"signature_not_yet_valid": "behind", "signature_mismatch": "does not match",
		"clock": "certificate", "other": "did not say"} {
		_, body := UpdateCheckNotice(&assistant.Proposal{Evidence: []string{"repository: basalt", "cause: " + cause}})
		if !strings.Contains(body, want) {
			t.Errorf("%s: %s", cause, body)
		}
	}
}

// A check that is running, did not finish, or is older than FreshFor is
// never "up to date".
func TestUpdatesReportRunningIncompleteStale(t *testing.T) {
	now := time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC)
	for raw, want := range map[string]string{
		`{"checked":"2026-12-29T19:00:00Z","updates":[],"counts":{},"check":{"state":"running","at":"2026-12-29T19:59:00Z","repos":[]}}`:    "checking",
		`{"checked":"2026-12-29T19:00:00Z","updates":[],"counts":{},"check":{"state":"incomplete","at":"2026-12-29T19:00:00Z","repos":[]}}`: "check-did-not-finish",
		`{"checked":"2026-12-26T19:00:00Z","updates":[],"counts":{},"check":{"state":"ok","repos":[{"id":"basalt","ok":true}]}}`:            "stale",
		`{"checked":"2026-12-26T19:00:00Z","updates":[],"counts":{}}`:                                                                       "stale",
	} {
		r := UpdatesReport([]byte(raw), now)
		if r.State != want || r.UpToDate {
			t.Errorf("%s: %s (up to date %t), want %s", raw, r.State, r.UpToDate, want)
		}
	}
	freshNow = func() time.Time { return now }
	defer func() { freshNow = time.Now }()
	stale := `{"checked":"2026-12-26T19:00:00Z","updates":[],"counts":{},"check":{"state":"ok","repos":[{"id":"basalt","ok":true}]}}`
	if a := UpdatesAnswer([]byte(stale), func(s string) string { return s }); strings.Contains(a, "is up to date") || !strings.Contains(a, "Not checked recently") {
		t.Fatalf("stale answer: %s", a)
	}
	inc := `{"checked":"2026-12-29T19:00:00Z","updates":[],"counts":{},"check":{"state":"incomplete","repos":[]}}`
	if a := UpdateCheckAnswer([]byte(inc)); !strings.Contains(a, "did not finish") {
		t.Fatalf("incomplete check answer: %s", a)
	}
}

// Answers name a source the person added only as counted; the
// notification says the passing causes plainly.
func TestUpdatesAnswersKeepThirdPartyGeneric(t *testing.T) {
	freshNow = func() time.Time { return time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC) }
	defer func() { freshNow = time.Now }()
	raw := `{"checked":"2026-12-29T19:00:00Z","updates":[],"counts":{},"check":{"state":"failed","repos":[
	  {"id":"vendor-private","ok":false,"cause":"signature_mismatch","lasting":true},{"id":"fedora","fedora":true,"ok":true}]}}`
	a := UpdatesAnswer([]byte(raw), func(s string) string { return s })
	if strings.Contains(a, "vendor-private") || !strings.Contains(a, "1 software source you added") {
		t.Fatalf("answer: %s", a)
	}
	for cause, want := range map[string]string{"transport": "more than two days", "timeout": "more than a week", "config": "definitions"} {
		_, body := UpdateCheckNotice(&assistant.Proposal{Evidence: []string{"repository: basalt", "cause: " + cause}})
		if !strings.Contains(body, want) {
			t.Errorf("%s: %s", cause, body)
		}
	}
	if _, body := UpdateCheckNotice(&assistant.Proposal{Evidence: []string{"repository: *", "cause: config"}}); strings.Contains(body, "*") {
		t.Fatalf("every repository: %s", body)
	}
	v := updatesForAgents(json.RawMessage(`{"check":{"state":"failed","list_error":"Error in configuration file \"/etc/yum.repos.d/vendor.repo\"","repos":[]}}`)).(map[string]any)
	js, _ := json.Marshal(v)
	if strings.Contains(string(js), "vendor") || !strings.Contains(string(js), `"list_unreadable":true`) {
		t.Fatalf("agent view: %s", js)
	}
}
