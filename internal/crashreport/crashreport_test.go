package crashreport

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

// A systemd-coredump message as the journal keeps it (shortened): the
// module list, the crashing thread first, then the others.
const swayMessage = `Process 380223 (sway) of user 1000 dumped core.

Module dri_gbm.so from rpm mesa-26.2.8-1.fc44.x86_64
Module libscenefx-0.5.so from rpm scenefx-0.5-1.fc44.x86_64
Stack trace of thread 380223:
#0  0x00007fa1ad09e7a4 linked_node_destroy (libscenefx-0.5.so + 0x107a4)
#1  0x00007fa1ad0a1d60 wlr_scene_blur_set_transparency_mask_source (libscenefx-0.5.so + 0x13d60)
#2  0x0000559e2ccfbbb7 output_configure_scene.part.0 (sway + 0x1ebb7)
#3  0x0000559e2ccfb6cb output_configure_scene.part.0 (sway + 0x1e6cb)
#4  0x0000559e2ccfb6cb output_configure_scene.part.0 (sway + 0x1e6cb)
#9  0x0000559e2ccfbd19 output_repaint_timer_handler.part.0 (sway + 0x1ed19)
#10 0x0000559e2ccfbf6c handle_frame (sway + 0x1ef6c)
#11 0x00007fa1ad07d64e n/a (libwayland-server.so.0 + 0x464e)

Stack trace of thread 380325:
#0  0x00007fa1acd793bd syscall (libc.so.6 + 0xf43bd)
#1  0x00007fa1ad29d52b g_cond_wait (libglib-2.0.so.0 + 0x7852b)
ELF object binary architecture: AMD x86-64`

const uiAbortMessage = `Process 389672 (quickshell) of user 1000 dumped core.

Stack trace of thread 389672:
#0  0x00007f0000001000 __pthread_kill_implementation (libc.so.6 + 0x74b2c)
#1  0x00007f0000002000 raise (libc.so.6 + 0x1a27e)
#2  0x00007f0000003000 abort (libc.so.6 + 0x18c5a)
#3  0x00007f0000004000 _ZNK14QMessageLogger5fatalEPKcz (libQt6Core.so.6 + 0x9c0f2)
`

func TestParseStack(t *testing.T) {
	f := ParseStack(swayMessage)
	if len(f) != 8 {
		t.Fatalf("frames: %d %+v", len(f), f)
	}
	if f[0].Func != "linked_node_destroy" || f[0].Module != "libscenefx-0.5.so" || f[0].Offset != "0x107a4" {
		t.Errorf("frame 0: %+v", f[0])
	}
	if f[7].Func != "" || f[7].String() != "n/a (libwayland-server.so.0 + 0x464e)" {
		t.Errorf("frame without symbol: %+v %q", f[7], f[7].String())
	}
	for _, x := range f {
		if strings.Contains(x.Func, "g_cond_wait") {
			t.Error("another thread's frames were read")
		}
	}
}

func TestParseSegfault(t *testing.T) {
	prog, f, ok := ParseSegfault("sway[380223]: segfault at 1d0 ip 00007fa1ad09e7a4 sp 00007fffddd39f78 error 4 in libscenefx-0.5.so[107a4,7fa1ad08e000+19000] likely on CPU 7 (core 12, socket 0)")
	if !ok || prog != "sway" || f.Module != "libscenefx-0.5.so" || f.Offset != "0x107a4" {
		t.Fatalf("got %q %+v %v", prog, f, ok)
	}
	if _, _, ok := ParseSegfault("pcieport 0000:00:1c.0: AER: Correctable Error"); ok {
		t.Error("an unrelated kernel line parsed as a segfault")
	}
}

func ev(comp, prog, sig string, at time.Time, msg string) Event {
	return Event{Time: at, Boot: "b1", Component: comp, Program: prog, Signal: sig, Frames: ParseStack(msg), Source: "coredump", Package: "swayfx", Version: "0.6-1.fc44"}
}

// The signature is the component, the signal and the top frames: the same
// crash at other addresses (ASLR) and times has the same one; another
// trace or component does not.
func TestSignature(t *testing.T) {
	t0 := time.Date(2026, 12, 4, 0, 10, 56, 0, time.UTC)
	a := ev(Compositor, "sway", "SIGSEGV", t0, swayMessage)
	b := ev(Compositor, "sway", "SIGSEGV", t0.Add(10*time.Hour), strings.ReplaceAll(swayMessage, "0x00007fa1", "0x00007f88"))
	if Signature(a) != Signature(b) {
		t.Error("same crash, different signatures")
	}
	if !ValidSignature(Signature(a)) {
		t.Errorf("signature shape: %q", Signature(a))
	}
	c := a
	c.Component = ShellUI
	if Signature(c) == Signature(a) {
		t.Error("another component shares the signature")
	}
	d := ev(Compositor, "sway", "SIGSEGV", t0, strings.Replace(swayMessage, "linked_node_destroy", "other_function", 1))
	if Signature(d) == Signature(a) {
		t.Error("another top frame shares the signature")
	}
}

// Three identical compositor crashes are one report with a count; the
// shell UI that cannot start without a display right after each is
// counted on it, not reported; the kernel's line for the same crash is
// dropped; a shell UI crash later is its own report.
func TestGroupEvents(t *testing.T) {
	t0 := time.Date(2026, 12, 4, 0, 10, 56, 0, time.UTC)
	var evs []Event
	for _, at := range []time.Time{t0, t0.Add(10*time.Hour + 30*time.Minute), t0.Add(10*time.Hour + 54*time.Minute)} {
		evs = append(evs, ev(Compositor, "sway", "SIGSEGV", at, swayMessage))
		evs = append(evs, Event{Time: at.Add(-time.Second), Boot: "b1", Component: Compositor, Program: "sway", Signal: "SIGSEGV",
			Frames: []Frame{{Module: "libscenefx-0.5.so", Offset: "0x107a4"}}, Source: "kernel"})
		for i := 1; i <= 4; i++ {
			evs = append(evs, ev(ShellUI, "quickshell", "SIGABRT", at.Add(time.Duration(i)*time.Second), uiAbortMessage))
		}
	}
	evs = append(evs, ev(ShellUI, "quickshell", "SIGABRT", t0.Add(2*time.Hour), uiAbortMessage))
	gs := GroupEvents(evs)
	if len(gs) != 2 {
		for _, g := range gs {
			t.Logf("%s %s %d", g.Component, g.Source, g.Count())
		}
		t.Fatalf("reports: %d, want 2", len(gs))
	}
	comp := gs[0]
	if comp.Component != Compositor || comp.Count() != 3 || comp.Source != "coredump" || comp.After[ShellUI] != 12 {
		t.Errorf("compositor report: %s %d %s %v", comp.Component, comp.Count(), comp.Source, comp.After)
	}
	if gs[1].Component != ShellUI || gs[1].Count() != 1 {
		t.Errorf("shell UI report: %s %d", gs[1].Component, gs[1].Count())
	}
	if comp.Repo() != RepoOS || gs[1].Repo() != RepoShell {
		t.Errorf("repositories: %s %s", comp.Repo(), gs[1].Repo())
	}
}

func TestSanitize(t *testing.T) {
	z := Sanitizer{User: "maria", Home: "/home/maria", Host: "maria-laptop"}
	in := strings.Join([]string{
		"opened /home/maria/Documents/salary 2026.pdf and ~/Private/diary.txt",
		"maria-laptop: user maria at /var/home/maria/x and /tmp/build-123/out",
		"socket /run/user/1000/wayland-1",
		"wlan0 192.168.16.40 fe80::1c2b:3cff:fe4d:5e6f 2001:db8:0:0:1:0:0:1 aa:bb:cc:dd:ee:ff",
		"mail maria.silva@example.com url https://intranet.example.org/a?b=c",
		"token ghp_abcdefghijklmnopqrstuvwxyz0123456789 key sk-proj-abcdefghijklmnop1234",
		"password=hunter2 api_key: \"xyz\" Authorization: Bearer abc.def.ghijklmn",
		"jwt eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c",
		"boot 7c0a3571d72d4e83a8c9624de878127b",
	}, "\n")
	out := z.Clean(in)
	for _, bad := range []string{"maria", "salary", "Documents", "diary", "Private", "build-123", "192.168", "fe80", "2001:db8",
		"aa:bb", "example.com", "intranet", "ghp_", "sk-proj", "hunter2", "xyz", "abc.def", "eyJ", "7c0a3571", "/run/user/1000"} {
		if strings.Contains(out, bad) {
			t.Errorf("%q left in:\n%s", bad, out)
		}
	}
	for _, want := range []string{"~/<path>", "<host>", "<user>", "<ip>", "<mac>", "<email>", "<url>", "<secret>", "/run/user/<uid>", "<hex>"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in:\n%s", want, out)
		}
	}
	// The trace and times survive.
	keep := "#0 linked_node_destroy (libscenefx-0.5.so + 0x107a4) at 00:10:56 -03:00 _ZNK14QMessageLogger5fatalEPKcz basalt-shelld: compositor"
	if got := z.Clean(keep); got != keep {
		t.Errorf("trace changed:\n%s\n%s", keep, got)
	}
	// Words that contain the names stay.
	if got := (Sanitizer{User: "ed"}).Clean("used by sed"); got != "used by sed" {
		t.Errorf("partial word replaced: %q", got)
	}
	// The distribution's default host name is no secret.
	if got := (Sanitizer{Host: "basalt"}).Clean("Basalt desktop on basalt-shell"); got != "Basalt desktop on basalt-shell" {
		t.Errorf("default host replaced: %q", got)
	}
}

func TestFilterLog(t *testing.T) {
	z := Sanitizer{User: "maria", Home: "/home/maria"}
	lines := []string{
		"\x1b[33m  WARN\x1b[0m: Qt.btoa(string): This method is deprecated.",
		"  WARN scene: @CommandBar.qml[316:25]: Unable to assign [undefined] to bool",
		"launching Firefox: Inbox (3) - maria@example.com",
		"window title changed to Bank statement.pdf",
		"2026/12/04 11:04:51 basalt-shelld: compositor style: sway: layer_effects \"basalt-panel\" reset: dial unix /run/user/1000/sway-ipc.1000.380223.sock: connect: connection refused",
		"  WARN: The Wayland connection broke. Did the Wayland compositor die?",
	}
	kept, left := FilterLog(lines, z, 12)
	if left != 2 || len(kept) != 3 {
		t.Fatalf("kept %d left %d: %q", len(kept), left, kept)
	}
	joined := strings.Join(kept, "\n")
	for _, bad := range []string{"Firefox", "Bank", "maria", "btoa", "/run/user/1000"} {
		if strings.Contains(joined, bad) {
			t.Errorf("%q in kept lines: %s", bad, joined)
		}
	}
}

// The issue link stays under the cap by dropping whole lines from the
// end of the body, says so in the body, and keeps the title.
func TestIssueURL(t *testing.T) {
	short := "Basalt desktop crash report\n\nComponent: the compositor (swayfx)"
	u, cut := IssueURL(RepoOS, "Crash: the compositor (swayfx) SIGSEGV", short, MaxURL)
	if cut || !strings.HasPrefix(u, "https://github.com/basalt-os/basalt-os/issues/new?") {
		t.Fatalf("short report: %v %s", cut, u)
	}
	var b strings.Builder
	for i := 0; i < 2000; i++ {
		fmt.Fprintf(&b, "#%d frame_%d (libsomething.so + 0x%x)\n", i, i, i*16)
	}
	long := b.String()
	u, cut = IssueURL(RepoShell, "Crash: the shell UI", long, MaxURL)
	if !cut || len(u) > MaxURL {
		t.Fatalf("long report: cut=%v len=%d", cut, len(u))
	}
	q, err := url.Parse(u)
	if err != nil {
		t.Fatal(err)
	}
	body := q.Query().Get("body")
	if !strings.HasSuffix(body, shortened) || !strings.HasPrefix(body, "#0 frame_0") || q.Query().Get("title") != "Crash: the shell UI" {
		t.Errorf("shortened body: %q", body[:80])
	}
	// No line is cut in the middle.
	for _, l := range strings.Split(strings.TrimSuffix(body, shortened), "\n") {
		if l != "" && !strings.HasSuffix(l, ")") {
			t.Errorf("cut line: %q", l)
		}
	}
}

func TestText(t *testing.T) {
	t0 := time.Date(2026, 12, 4, 3, 10, 56, 0, time.UTC)
	g := GroupEvents([]Event{ev(Compositor, "sway", "SIGSEGV", t0, swayMessage), ev(Compositor, "sway", "SIGSEGV", t0.Add(time.Hour), swayMessage)})[0]
	env := Env{Packages: []string{"swayfx 0.6-1.fc44", "scenefx 0.5-1.fc44"}, Kernel: "7.3.6-200.fc44.x86_64",
		Compositor: "swayfx 0.6", GPUDrivers: []string{"i915", "nvidia 595.71.05 (open kernel module)"}, Outputs: []float64{1.6, 1}}
	logs := []string{"2026/12/04 00:10:56 basalt-shelld: compositor style: sway: layer_effects \"basalt-panel\" reset: dial unix /run/user/1000/sway-ipc.sock"}
	txt := Text(g, env, logs, Sanitizer{User: "maria", Home: "/home/maria"}, time.UTC)
	for _, want := range []string{"Component: the compositor (swayfx)", "Signal: SIGSEGV", "Times: 2 (2026-12-04 03:10:56 +00:00, 2026-12-04 04:10:56 +00:00)",
		"#0  linked_node_destroy (libscenefx-0.5.so + 0x107a4)", "outputs: 2, scales 1.6, 1", "GPU drivers: i915, nvidia 595.71.05 (open kernel module)",
		"layer_effects", "/run/user/<uid>"} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q in:\n%s", want, txt)
		}
	}
	if !strings.HasPrefix(Title(g), "Crash: the compositor (swayfx) SIGSEGV in linked_node_destroy") {
		t.Errorf("title: %s", Title(g))
	}
}

// Decisions: "Not now" asks once more in the next session, then never;
// "Never" and "Save only" are not offered again; a reported problem is
// not offered, the notice says it was reported; a pasted link must be an
// issue of basalt-os.
func TestStore(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	t0 := time.Now().Add(-time.Hour)
	g := GroupEvents([]Event{ev(Compositor, "sway", "SIGSEGV", t0, swayMessage)})[0]
	if offer, rep, _ := s.Seen(g, "boot1"); !offer || rep {
		t.Fatal("a new problem is not offered")
	}
	if offer, _, _ := s.Seen(g, "boot1"); offer {
		t.Error("offered twice in one session")
	}
	if p := s.Pending("boot1"); len(p) != 1 || p[0].Report.Count() != 2 {
		t.Fatalf("pending: %+v", p)
	}
	if err := s.Decide(g.Signature, Later); err != nil {
		t.Fatal(err)
	}
	if r := s.Reoffer("boot1"); len(r) != 0 {
		t.Error("re-offered in the same session")
	}
	if r := Open(dir).Reoffer("boot2"); len(r) != 1 {
		t.Fatal("not offered again in the next session after Not now")
	}
	s = Open(dir)
	_ = s.Decide(g.Signature, Later)
	if d := s.Get(g.Signature); d.Status != Declined {
		t.Errorf("second Not now: %s", d.Status)
	}
	if r := s.Reoffer("boot3"); len(r) != 0 {
		t.Error("offered after the second Not now")
	}
	if err := s.SetLink(g.Signature, "https://evil.example.org/issues/1"); err == nil {
		t.Error("a foreign link was accepted")
	}
	if err := s.SetLink(g.Signature, "https://github.com/basalt-os/basalt-os/issues/42"); err != nil {
		t.Fatal(err)
	}
	if offer, rep, d := s.Seen(g, "boot4"); offer || !rep || d.Link == "" {
		t.Errorf("reported problem: offer=%v reported=%v link=%q", offer, rep, d.Link)
	}
	other := GroupEvents([]Event{ev(ShellUI, "quickshell", "SIGABRT", t0, uiAbortMessage)})[0]
	s.Seen(other, "boot4")
	_ = s.Decide(other.Signature, Never)
	if offer, _, _ := s.Seen(other, "boot5"); offer {
		t.Error("offered after Never")
	}
	p, err := s.SaveText(other.Signature, "text", t0)
	if err != nil || !strings.HasPrefix(p, dir) {
		t.Errorf("saved at %q: %v", p, err)
	}
	if _, err := s.SaveText("../../x", "text", t0); err == nil {
		t.Error("a path was accepted as a signature")
	}
	_ = s.SetEnabled(false)
	if Open(dir).Enabled() {
		t.Error("the notice stayed on")
	}
}

// The journal reader keeps the desktop's programs of this person and the
// login screen's, and asks journalctl for named fields only (never the
// command line or the environment of the process).
func TestJournalEvents(t *testing.T) {
	line := func(m map[string]string) string { b, _ := json.Marshal(m); return string(b) }
	ts := fmt.Sprint(time.Date(2026, 12, 4, 14, 4, 51, 0, time.UTC).UnixMicro())
	core := strings.Join([]string{
		line(map[string]string{"MESSAGE": swayMessage, "COREDUMP_EXE": "/usr/bin/sway", "COREDUMP_UID": "1000", "COREDUMP_SIGNAL_NAME": "SIGSEGV", "COREDUMP_TIMESTAMP": ts, "_BOOT_ID": "b1", "COREDUMP_PACKAGE_NAME": "swayfx", "COREDUMP_PACKAGE_VERSION": "0.6-1.fc44"}),
		line(map[string]string{"MESSAGE": uiAbortMessage, "COREDUMP_EXE": "/usr/bin/quickshell", "COREDUMP_UID": "1000", "COREDUMP_SIGNAL_NAME": "SIGABRT", "COREDUMP_TIMESTAMP": ts, "COREDUMP_USER_UNIT": "basalt-shell-ui.service"}),
		line(map[string]string{"MESSAGE": uiAbortMessage, "COREDUMP_EXE": "/usr/bin/quickshell", "COREDUMP_UID": "1000", "COREDUMP_SIGNAL_NAME": "SIGABRT", "COREDUMP_TIMESTAMP": ts, "COREDUMP_USER_UNIT": "app-org.other.Thing.service"}),
		line(map[string]string{"MESSAGE": uiAbortMessage, "COREDUMP_EXE": "/usr/bin/quickshell", "COREDUMP_UID": "992", "COREDUMP_SIGNAL_NAME": "SIGSEGV", "COREDUMP_TIMESTAMP": ts}),
		line(map[string]string{"MESSAGE": swayMessage, "COREDUMP_EXE": "/usr/bin/sway", "COREDUMP_UID": "1001", "COREDUMP_SIGNAL_NAME": "SIGSEGV", "COREDUMP_TIMESTAMP": ts}),
		line(map[string]string{"MESSAGE": "x", "COREDUMP_EXE": "/app/extra/chrome", "COREDUMP_UID": "1000", "COREDUMP_SIGNAL_NAME": "SIGABRT", "COREDUMP_TIMESTAMP": ts}),
	}, "\n")
	var asked [][]string
	j := &Journal{Who: Who{UID: 1000, GreeterUID: 992}, Run: func(_ context.Context, args ...string) ([]byte, error) {
		asked = append(asked, args)
		for _, a := range args {
			if a == "MESSAGE_ID="+msgCoredump {
				return []byte(core), nil
			}
			if a == "-k" {
				return []byte(line(map[string]string{"MESSAGE": "basalt-shelld[77]: segfault at 0 ip 0000000000401000 sp 00007ffd00000000 error 4 in basalt-shelld[1000,400000+200000]", "__REALTIME_TIMESTAMP": ts})), nil
			}
			if a == "MESSAGE_ID="+msgProcessExit {
				return []byte(line(map[string]string{"USER_UNIT": "basalt-voice.service", "EXIT_CODE": "killed", "EXIT_STATUS": "SEGV", "__REALTIME_TIMESTAMP": ts}) + "\n" +
					line(map[string]string{"USER_UNIT": "basalt-shelld.service", "EXIT_CODE": "killed", "EXIT_STATUS": "TERM", "__REALTIME_TIMESTAMP": ts})), nil
			}
		}
		return nil, nil
	}}
	evs := j.Events(context.Background(), time.Unix(0, 0))
	got := map[string]int{}
	for _, e := range evs {
		got[e.Component+"/"+e.Source]++
	}
	want := map[string]int{"compositor/coredump": 1, "shell-ui/coredump": 1, "greeter/coredump": 1, "daemon/kernel": 1, "voice/unit": 1}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("events %v, want %v", got, want)
	}
	for _, a := range asked {
		joined := strings.Join(a, " ")
		if strings.Contains(joined, "COREDUMP_CMDLINE") || strings.Contains(joined, "COREDUMP_ENVIRON") || strings.Contains(joined, "COREDUMP_OPEN_FDS") {
			t.Errorf("asked for a private field: %s", joined)
		}
		if strings.Contains(joined, "MESSAGE_ID="+msgCoredump) && !strings.Contains(joined, "--output-fields=") {
			t.Errorf("coredump query without a field list: %s", joined)
		}
	}
}
