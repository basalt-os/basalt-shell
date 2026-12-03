package shell

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basalt-os/basalt-shell/internal/assistant"
)

func TestDriverNotice(t *testing.T) {
	dir := t.TempDir()
	nvidiaStateFile, nvidiaBootFile = filepath.Join(dir, "state"), filepath.Join(dir, "boot")
	nvidiaTool = filepath.Join(dir, "basalt-nvidia")
	write := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if driverNotice() != nil {
		t.Error("no state, no notice")
	}
	// The driver removed: its state file stays, and says nothing.
	write(nvidiaStateFile, "mode=fallback\nreason=no NVIDIA GPU that this driver supports was found\n")
	if n := driverNotice(); n != nil {
		t.Errorf("removed driver: %+v", n)
	}
	write(nvidiaTool, "")
	write(nvidiaStateFile, "mode=active\n")
	write(nvidiaBootFile, "driver=nvidia\nreason=\n")
	if driverNotice() != nil {
		t.Error("a working driver needs no notice")
	}
	write(nvidiaStateFile, "mode=fallback\nreason=nvidia-smi does not answer\nsnapshot=42\n")
	n := driverNotice()
	if n == nil || n.Urgency != "critical" || !strings.Contains(n.Body, "nvidia-smi does not answer") || !strings.Contains(n.Body, "Additional drivers") {
		t.Errorf("fallback: %+v", n)
	}
	write(nvidiaStateFile, "mode=active\n")
	write(nvidiaBootFile, "driver=nouveau\nreason=no NVIDIA module for the running kernel 6.19.10-300.fc44.x86_64\n")
	if n := driverNotice(); n == nil || !strings.Contains(n.Body, "6.19.10") {
		t.Errorf("nouveau this boot: %+v", n)
	}
	write(nvidiaBootFile, "driver=nvidia\n")
	write(nvidiaStateFile, "mode=active\nheld_kernel=7.2.9-200.fc44.x86_64\n")
	if n := driverNotice(); n == nil || n.Urgency != "low" || !strings.Contains(n.Body, "7.2.9") {
		t.Errorf("held kernel: %+v", n)
	}
}

// A kernel that waited for its module: the person hears when the module
// arrives, once.
func TestModuleArrivedNotice(t *testing.T) {
	dir := t.TempDir()
	nvidiaStateFile, nvidiaBootFile = filepath.Join(dir, "state"), filepath.Join(dir, "boot")
	nvidiaTool = filepath.Join(dir, "basalt-nvidia")
	t.Setenv("BASALT_SHELL_STATE_DIR", filepath.Join(dir, "st"))
	write := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(nvidiaTool, "")
	write(nvidiaBootFile, "driver=nvidia\n")
	write(nvidiaStateFile, "mode=active\nheld_kernel=7.3.7-200.fc44.x86_64\n")
	ns := driverNotices()
	if len(ns) != 1 || !strings.Contains(ns[0].Summary, "waits for its NVIDIA module") {
		t.Fatalf("held: %+v", ns)
	}
	write(nvidiaStateFile, "mode=active\n")
	ns = driverNotices()
	if len(ns) != 1 || !strings.Contains(ns[0].Body, "7.3.7-200.fc44.x86_64") || !strings.Contains(ns[0].Summary, "arrived") {
		t.Fatalf("arrived: %+v", ns)
	}
	if ns := driverNotices(); len(ns) != 0 {
		t.Errorf("told twice: %+v", ns)
	}
}

// What became of a module CA enrollment asked for on the page.
func TestMOKResult(t *testing.T) {
	a := mokAttempt{Proposal: "p-a1b2c3", Boot: "b1"}
	for _, c := range []struct {
		boot                       string
		applied, enrolled, pending bool
		want                       string
	}{
		{"b1", false, false, false, ""},            // asked, not applied: nothing to tell
		{"b1", true, false, true, "waiting"},       // applied: waits for the restart
		{"b2", true, true, false, "enrolled"},      // confirmed on the blue screen
		{"b2", true, false, true, "pending"},       // restarted, not confirmed yet, still waiting
		{"b2", true, false, false, "not-enrolled"}, // restarted, the request was not confirmed
		{"b2", false, false, false, ""},
	} {
		if got := mokResult(a, c.boot, c.applied, c.enrolled, c.pending); got != c.want {
			t.Errorf("%+v: %q, want %q", c, got, c.want)
		}
	}
}

// Agents (any client but the shell UI) may read the drivers report but
// never accept the license, enroll a key or start the install: the
// assistant is not even asked. The person's own install request carries
// the license the page showed.
func TestDriversIPCAgents(t *testing.T) {
	c, _, dir := newCore(t)
	t.Setenv("BASALT_SHELL_STATE_DIR", filepath.Join(dir, "st"))
	log := filepath.Join(dir, "basalt.log")
	fake := filepath.Join(dir, "basalt")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho \"$*\" >>"+log+"\necho '{\"running\":false}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c.Assistant = &assistant.Bridge{Basalt: fake, Helper: filepath.Join(dir, "no-helper")}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sock := filepath.Join(dir, "d.sock")
	srv := &Server{Core: c, Path: sock, UI: UICheck{Mode: UICheckExe, Executables: []string{"no-such-ui"}}}
	go srv.Listen(ctx)
	time.Sleep(100 * time.Millisecond)
	agent := dialT(t, sock, "agent")
	if r := agent.call("drivers.progress", map[string]any{}); !r.OK {
		t.Errorf("an agent may read the progress: %s", r.Error)
	}
	for _, op := range []string{"drivers.propose", "drivers.mok", "drivers.remove", "drivers.rollback"} {
		if r := agent.call(op, map[string]any{"license": "c692fb14ad4f499c6aee1b9e144e6905148c420e6225b17cb2937366c1e507ad"}); r.OK {
			t.Errorf("an agent ran %s", op)
		}
	}
	b, _ := os.ReadFile(log)
	for _, w := range []string{"install", "mok", "remove", "rollback"} {
		if strings.Contains(string(b), w) {
			t.Errorf("the assistant was asked for %s by an agent: %s", w, b)
		}
	}
	// The shell UI itself (this test binary): Install needs the license.
	exe, _ := os.Executable()
	sock2 := filepath.Join(dir, "u.sock")
	ui := &Server{Core: c, Path: sock2, UI: UICheck{Mode: UICheckExe, Executables: []string{filepath.Base(exe)}}}
	go ui.Listen(ctx)
	time.Sleep(100 * time.Millisecond)
	person := dialT(t, sock2, "ui")
	if r := person.call("hello", map[string]any{"role": "ui", "client": "test"}); !r.OK {
		t.Fatalf("ui role: %s", r.Error)
	}
	if r := person.call("drivers.propose", map[string]any{"variant": ""}); r.OK || !strings.Contains(r.Error, "License Agreement") {
		t.Errorf("install without the license: %+v", r)
	}
	if b, _ := os.ReadFile(log); strings.Contains(string(b), "install") {
		t.Errorf("asked without the license: %s", b)
	}
}
