package shell

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/basalt-os/basalt-shell/internal/assistant"
	"github.com/basalt-os/basalt-shell/internal/i18n"
	"github.com/basalt-os/basalt-shell/internal/paths"
)

// Files basalt-nvidia keeps (Basalt OS, the NVIDIA driver of the
// basalt-nonfree repository); both are readable by everyone. Variables
// for tests.
var (
	nvidiaStateFile = "/var/lib/basalt-nvidia/state"
	nvidiaBootFile  = "/run/basalt-nvidia/boot"
	// nvidiaTool is basalt-nvidia's command: its state file stays in
	// /var/lib when the driver is removed, so without the command there
	// is nothing to tell.
	nvidiaTool = "/usr/bin/basalt-nvidia"
	bootIDFile = "/proc/sys/kernel/random/boot_id"
)

// DriverNotice is what the person should hear about the NVIDIA driver at
// the start of a session: it fell back to nouveau (why, and that a
// rollback is one click away on the Additional drivers page), this boot
// used nouveau for another reason, or a kernel waits for its module.
type DriverNotice struct {
	Summary, Body, Urgency string
}

func readKV(path string) map[string]string {
	m := map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return m
	}
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(l, "="); ok {
			m[k] = v
		}
	}
	return m
}

// driverNotice reads basalt-nvidia's state; nil when there is nothing to say.
func driverNotice() *DriverNotice {
	if _, err := os.Stat(nvidiaTool); err != nil {
		return nil
	}
	st := readKV(nvidiaStateFile)
	boot := readKV(nvidiaBootFile)
	switch {
	case st["mode"] == "fallback":
		return &DriverNotice{Urgency: "critical", Summary: i18n.G("The NVIDIA driver did not start"),
			Body: i18n.G("Reason: %s. The computer uses nouveau now. Open Settings, Additional drivers, to return to the snapshot taken before the install or to try again.", st["reason"])}
	case boot["driver"] == "nouveau" && st["mode"] != "":
		return &DriverNotice{Urgency: "normal", Summary: i18n.G("This start uses nouveau instead of the NVIDIA driver"),
			Body: i18n.G("Reason: %s. More in Settings, Additional drivers.", boot["reason"])}
	case st["held_kernel"] != "":
		return &DriverNotice{Urgency: "low", Summary: i18n.G("A kernel update waits for its NVIDIA module"),
			Body: i18n.G("Kernel %s is installed, but its signed NVIDIA module is not published yet: the computer keeps starting the previous kernel.", st["held_kernel"])}
	}
	return nil
}

// moduleArrived is the notice for a kernel that waited for its NVIDIA
// module and no longer does: the module was published and installed, and
// the kernel starts with the driver from the next start.
func moduleArrived(kernel string) *DriverNotice {
	return &DriverNotice{Urgency: "normal", Summary: i18n.G("The NVIDIA module for the new kernel arrived"),
		Body: i18n.G("Kernel %s now has its signed NVIDIA module. Restart the computer to use the new kernel with the NVIDIA driver.", kernel)}
}

// heldFile remembers the kernel that waited for its module, so the person
// hears when the module arrives (variable for tests).
var heldFile = func() string { return filepath.Join(paths.StateDir(), "driver-held-kernel") }

// driverNotices is what to tell the person now: the situation of
// driverNotice, and a module that arrived for a kernel that waited (the
// kernel basalt-nvidia held at the last look). It updates the remembered
// kernel.
func driverNotices() []*DriverNotice {
	var out []*DriverNotice
	held := ""
	if _, err := os.Stat(nvidiaTool); err == nil {
		held = readKV(nvidiaStateFile)["held_kernel"]
	}
	b, _ := os.ReadFile(heldFile())
	before := strings.TrimSpace(string(b))
	switch {
	case held != "" && held != before:
		_ = os.MkdirAll(filepath.Dir(heldFile()), 0o700)
		_ = os.WriteFile(heldFile(), []byte(held+"\n"), 0o600)
	case held == "" && before != "":
		_ = os.Remove(heldFile())
		if _, err := os.Stat(nvidiaTool); err == nil && readKV(nvidiaStateFile)["mode"] != "" {
			out = append(out, moduleArrived(before))
		}
	}
	if n := driverNotice(); n != nil {
		out = append(out, n)
	}
	return out
}

// driverWatchEvery is how often the driver's state is read after the
// first two looks (a kernel update may be held, or its module arrive,
// while the session runs). Reading two small files is all it costs.
var driverWatchEvery = 15 * time.Minute

// WatchDrivers tells the person once per boot and situation, a little
// after the session starts (the driver check runs after the login screen
// and may finish later), a few minutes later, and then whenever the
// situation changes: a kernel update waits for its NVIDIA module, or the
// module arrives.
func (c *Core) WatchDrivers(ctx context.Context) {
	if _, err := os.Stat(nvidiaStateFile); err != nil {
		if _, err := os.Stat(nvidiaTool); err != nil {
			return
		}
	}
	waits := []time.Duration{20 * time.Second, 4 * time.Minute}
	for i := 0; ; i++ {
		wait := driverWatchEvery
		if i < len(waits) {
			wait = waits[i]
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		for _, n := range driverNotices() {
			c.notifyDriver(n)
		}
	}
}

// notifyDriver sends one notice, once per boot and text.
func (c *Core) notifyDriver(n *DriverNotice) {
	b, _ := os.ReadFile(bootIDFile)
	sum := sha256.Sum256([]byte(strings.TrimSpace(string(b)) + "\n" + n.Summary + "\n" + n.Body))
	key := hex.EncodeToString(sum[:8])
	mark := filepath.Join(paths.StateDir(), "driver-notice")
	old, _ := os.ReadFile(mark)
	for _, k := range strings.Fields(string(old)) {
		if k == key {
			return
		}
	}
	// The last few keys: two notices of one boot do not repeat each other.
	keys := append(strings.Fields(string(old)), key)
	if len(keys) > 8 {
		keys = keys[len(keys)-8:]
	}
	_ = os.MkdirAll(filepath.Dir(mark), 0o700)
	_ = os.WriteFile(mark, []byte(strings.Join(keys, "\n")+"\n"), 0o600)
	c.Broadcast("notify", map[string]any{"summary": n.Summary, "body": n.Body, "urgency": n.Urgency,
		"app": i18n.G("Additional drivers"), "page": "drivers"})
}

// reLicenseSHA is the SHA-256 of the license text the page showed.
var reLicenseSHA = regexp.MustCompile(`^[0-9a-f]{64}$`)

// The module CA enrollment asked for on this computer: which proposal,
// at which start. The one-time password is never part of it. After a
// restart the page says whether the enrollment worked.
type mokAttempt struct {
	Proposal string `json:"proposal"`
	// Check is the check code the page showed next to the number (basalt-os
	// PR #33; empty with an older assistant).
	Check string    `json:"check,omitempty"`
	Boot  string    `json:"boot"`            // the start it was asked in
	Shown string    `json:"shown,omitempty"` // the start its final result was first shown in
	At    time.Time `json:"at"`
}

// mokAttemptFile is where it is kept (variable for tests).
var mokAttemptFile = func() string { return filepath.Join(paths.StateDir(), "mok-attempt.json") }

func bootID() string {
	b, _ := os.ReadFile(bootIDFile)
	return strings.TrimSpace(string(b))
}

func recordMOKAttempt(id, check string) {
	b, _ := json.Marshal(mokAttempt{Proposal: id, Check: check, Boot: bootID(), At: time.Now().UTC()})
	_ = os.MkdirAll(filepath.Dir(mokAttemptFile()), 0o700)
	_ = os.WriteFile(mokAttemptFile(), b, 0o600)
}

// mokResult is what became of an enrollment asked for here, from the
// report's Secure Boot state: "waiting" (this start: it waits for the
// restart), "enrolled" (it worked), "pending" (restarted, but the blue
// screen did not get its confirmation: it waits for the next start), or
// "not-enrolled" (restarted and nothing is waiting: the confirmation was
// not given, or the request was dropped). applied: the person applied the
// proposal (else nothing was queued: no result to tell).
func mokResult(a mokAttempt, thisBoot string, applied, enrolled, pending bool) string {
	switch {
	case enrolled:
		return "enrolled"
	case a.Boot == thisBoot:
		if pending || applied {
			return "waiting"
		}
		return ""
	case !applied:
		return ""
	case pending:
		return "pending"
	}
	return "not-enrolled"
}

// annotateMOK adds mok_attempt to the drivers report: the result of an
// enrollment asked for on this page. A final result after the restart is
// shown during that whole start, then forgotten.
func (c *Core) annotateMOK(ctx context.Context, raw json.RawMessage) json.RawMessage {
	b, err := os.ReadFile(mokAttemptFile())
	if err != nil {
		return raw
	}
	var a mokAttempt
	if json.Unmarshal(b, &a) != nil || a.Proposal == "" {
		return raw
	}
	this := bootID()
	if a.Shown != "" && a.Shown != this {
		_ = os.Remove(mokAttemptFile())
		return raw
	}
	var rep map[string]any
	if json.Unmarshal(raw, &rep) != nil {
		return raw
	}
	sb, _ := rep["secure_boot"].(map[string]any)
	enrolled, _ := sb["ca_enrolled"].(bool)
	pending, _ := sb["ca_pending"].(bool)
	applied := false
	if c.Assistant != nil && c.Assistant.Available() {
		if p, err := c.Assistant.Show(ctx, a.Proposal); err == nil {
			applied = p.Status == "applied"
		}
	}
	res := mokResult(a, this, applied, enrolled, pending)
	if res == "" {
		return raw
	}
	rep["mok_attempt"] = map[string]any{"result": res, "proposal": a.Proposal, "restarted": a.Boot != this, "at": a.At}
	if a.Boot != this && a.Shown == "" && (res == "enrolled" || res == "not-enrolled") {
		a.Shown = this
		nb, _ := json.Marshal(a)
		_ = os.WriteFile(mokAttemptFile(), nb, 0o600)
	}
	out, err := json.Marshal(rep)
	if err != nil {
		return raw
	}
	return out
}

// ErrMOKChanged: the stored enrollment is not the one whose number and
// check code the page showed.
var ErrMOKChanged = errors.New("the key enrollment waiting is not the one whose number was shown: get a new number and try again")

// checkMOK refuses to apply a key enrollment asked for on the Additional
// drivers page when the stored proposal's mok.enroll action no longer
// carries the check code the page showed next to the number (a different
// password hash under the same id). Proposals that are not enrollments,
// and enrollments not asked for on this computer's page (the command
// line), pass.
func (c *Core) checkMOK(p assistant.Proposal) error {
	codes, enroll := p.MOKChecks()
	if !enroll {
		return nil
	}
	b, err := os.ReadFile(mokAttemptFile())
	if err != nil {
		return nil
	}
	var a mokAttempt
	if json.Unmarshal(b, &a) != nil || a.Proposal != p.ID {
		return nil
	}
	for _, code := range codes {
		if code != a.Check {
			return ErrMOKChanged
		}
	}
	return nil
}

// checkMOKByID is checkMOK for a proposal id (reads the stored proposal:
// basalt show ID --json).
func (c *Core) checkMOKByID(ctx context.Context, id string) error {
	if c.Assistant == nil || !c.Assistant.Available() {
		return nil
	}
	p, err := c.Assistant.Show(ctx, id)
	if err != nil {
		return err
	}
	return c.checkMOK(p)
}

// driverSheetLines are the shell sheet's own lines for the drivers page's
// proposals. For an install: the person accepts the license by approving.
// For a key enrollment: its check code, which must match the one the page
// showed next to the number.
func driverSheetLines(p assistant.Proposal) []string {
	var out []string
	if p.HasAction("driver.install") {
		out = append(out, i18n.G("Approving accepts the NVIDIA Driver License Agreement that Settings showed in full. The system records your approval as the acceptance."))
	}
	if codes, enroll := p.MOKChecks(); enroll {
		for _, code := range codes {
			if code != "" {
				out = append(out, i18n.G("Check code of this key enrollment: %s. It must match the code Settings showed next to the number.", code))
			}
		}
	}
	return out
}
