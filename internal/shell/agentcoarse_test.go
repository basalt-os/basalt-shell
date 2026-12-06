package shell

import (
	"encoding/json"
	"strings"
	"testing"
)

// The drivers, updates and channels reports, the shortcuts and the
// keyboard as agents read them: no hardware identifiers, packages, the
// person's sources, key combinations or layouts.
func TestCoarseReportsForAgents(t *testing.T) {
	drivers := json.RawMessage(`{"time":"2026-12-04T10:00:00Z",
		"gpus":[{"slot":"0000:01:00.0","vendor":"nvidia","vendor_id":"10de","device_id":"MARKER-DEV","name":"MARKER GeForce","class":"vga","driver":"nouveau","boot_vga":true,"support":"current"}],
		"recommendation":{"action":"install","driver":"nvidia","variant":"display","gpu":"MARKER GeForce","kernel":"6.19","hybrid":false},
		"state":{"installed":"","mode":"none","repo_enabled":false,"reason":"MARKER reason","snapshot":"42"},
		"secure_boot":{"efi":true,"enabled":true,"ca_enrolled":false},
		"license":{"name":"NVIDIA","sha256":"MARKERSHA","text":"MARKER license text"},
		"notices":["MARKER notice"],"page":{"title":"MARKER"},"mok_attempt":{"proposal":"MARKER"}}`)
	updates := json.RawMessage(`{"checked":"2026-12-04T09:00:00Z","updates":[{"name":"MARKER-pkg","nevra":"MARKER-pkg-1.0"}],
		"counts":{"security":1,"other":2},"download_size":1000,"restart":{"needed":true,"reasons":["MARKER-pkg"]},
		"history":[{"proposal":"MARKER"}],"errors":["MARKER mirror"],"pending":"p-MARKER","kernel":"MARKER"}`)
	channels := json.RawMessage(`{"channels":[{"id":"basalt-testing","enabled":true,"url":"https://MARKER.example/","signature":{"owners":["MARKER"]}}],
		"sources":[{"id":"MARKER-src","name":"MARKER","url":"https://MARKER.example/"}],"other":[{"id":"MARKER-repo","file":"/etc/MARKER"}],
		"catalog":[{"id":"flathub","enabled":true,"short":"MARKER"}],"release_key":"MARKERKEY"}`)
	for name, v := range map[string]any{"drivers": driversForAgents(drivers), "updates": updatesForAgents(updates), "channels": channelsForAgents(channels)} {
		js, _ := json.Marshal(v)
		if strings.Contains(string(js), "MARKER") {
			t.Errorf("%s for agents: %s", name, js)
		}
		if len(js) < 20 {
			t.Errorf("%s for agents is empty: %s", name, js)
		}
	}
	if d := driversForAgents(drivers).(map[string]any); d["recommendation"].(map[string]any)["action"] != "install" {
		t.Errorf("drivers: %v", d)
	}
	if u := updatesForAgents(updates).(map[string]any); u["pending"] != true || u["counts"] == nil {
		t.Errorf("updates: %v", u)
	}
	if c := channelsForAgents(channels).(map[string]any); c["sources_count"] != 1 {
		t.Errorf("channels: %v", c)
	}
	if cs := driversForAgents(json.RawMessage(`{"coming_soon":true,"reason":"MARKER"}`)); !strings.Contains(mustJSON(cs), "coming_soon") || strings.Contains(mustJSON(cs), "MARKER") {
		t.Errorf("coming soon: %v", cs)
	}

	c, _, _ := newCore(t)
	agent := netSession(c, RoleAgent)
	person := netSession(c, RoleSettings)
	for _, op := range []string{"shortcuts.state", "keyboard.state", "keyboard.indicator"} {
		a, err := netCall(agent, op, nil)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := netCall(person, op, nil)
		ja, jp := mustJSON(a), mustJSON(p)
		if strings.Contains(ja, `"keys"`) || strings.Contains(ja, `"labels"`) || strings.Contains(ja, `"settings"`) || strings.Contains(ja, `"system"`) {
			t.Errorf("an agent reads %s: %s", op, ja)
		}
		if ja == jp {
			t.Errorf("%s: the agent reads what Settings reads", op)
		}
	}
	res, _ := netCall(agent, "state", nil)
	if js := mustJSON(res.(map[string]any)["keyboard"]); strings.Contains(js, "labels") {
		t.Errorf("state keyboard for agents: %s", js)
	}
}
