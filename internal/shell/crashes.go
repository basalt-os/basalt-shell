package shell

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/user"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/crashreport"
	"github.com/basalt-os/basalt-shell/internal/host"
	"github.com/basalt-os/basalt-shell/internal/i18n"
)

// Problem reports (docs/crash-reports.md): when a part of the desktop
// crashed (the compositor, the shell UI, Settings, this daemon, the voice
// service, the login screen), the next look at the journal finds it, and
// the person gets one notice per problem. The sheet shows the exact text
// a report would carry; nothing leaves the computer unless the person
// chooses Report, which opens a prefilled public issue in the browser.
// Agents cannot read reports or send them (every op here is the
// person's, and the activity records are hidden from agents).

// crashEvery is how often the journal is looked at while the session
// runs; crashFirstLook, how far back the very first look goes.
var (
	crashEvery     = 2 * time.Minute
	crashFirstWait = 10 * time.Second
	crashFirstLook = 3 * 24 * time.Hour
)

// crashWatch is the daemon's part of the problem reports.
type crashWatch struct {
	store *crashreport.Store
	jrnl  *crashreport.Journal
	z     crashreport.Sanitizer
	boot  string

	mu sync.Mutex
	// texts: the report text each problem's sheet showed, so Report sends
	// exactly what the person read.
	texts map[string]string
}

// newCrashWatch reads the person's decisions and prepares the journal
// reader.
func newCrashWatch(dir string) *crashWatch {
	who := crashreport.Who{UID: os.Getuid(), GreeterUID: -1}
	for _, name := range []string{"greetd", "greeter"} {
		if u, err := user.Lookup(name); err == nil {
			if id, err := strconv.Atoi(u.Uid); err == nil {
				who.GreeterUID = id
				break
			}
		}
	}
	z := crashreport.Sanitizer{}
	if u, err := user.Current(); err == nil {
		z.User, z.Home = u.Username, u.HomeDir
	}
	if z.Home == "" {
		z.Home, _ = os.UserHomeDir()
	}
	z.Host, _ = os.Hostname()
	return &crashWatch{store: crashreport.Open(dir), jrnl: crashreport.NewJournal(who), z: z, boot: bootID(), texts: map[string]string{}}
}

// WatchCrashes looks at the journal shortly after the session starts
// (the previous session's compositor crash is found then) and every few
// minutes after.
func (c *Core) WatchCrashes(ctx context.Context) {
	if c.Crashes == nil {
		c.Crashes = newCrashWatch(crashreport.DefaultDir())
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(crashFirstWait):
	}
	if c.Crashes.store.Enabled() {
		for _, d := range c.Crashes.store.Reoffer(c.Crashes.boot) {
			c.crashNotice(d, false)
		}
	}
	for {
		c.CheckCrashes(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(crashEvery):
		}
	}
}

// CheckCrashes reads the crashes since the last look, records them, and
// tells the person about the new problems.
func (c *Core) CheckCrashes(ctx context.Context) {
	w := c.Crashes
	if w == nil {
		return
	}
	now := time.Now()
	since := w.store.Checked()
	if since.IsZero() {
		since = now.Add(-crashFirstLook)
	}
	if !w.store.Enabled() {
		// Off: crashes while it is off are never offered later.
		_ = w.store.SetChecked(now)
		return
	}
	rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	evs := w.jrnl.Events(rctx, since)
	cancel()
	var fresh []crashreport.Event
	for _, e := range evs {
		if e.Logged.After(since) {
			fresh = append(fresh, e)
		}
	}
	changed := false
	for _, g := range crashreport.GroupEvents(fresh) {
		offer, reported, d := w.store.Seen(g, w.boot)
		changed = true
		if offer {
			w.mu.Lock()
			delete(w.texts, g.Signature)
			w.mu.Unlock()
			c.crashNotice(d, false)
		} else if reported {
			c.crashNotice(d, true)
		}
	}
	if err := w.store.SetChecked(now); err != nil {
		log.Printf("problem reports: %v", err)
	}
	if changed {
		c.Broadcast("crash", c.CrashList())
	}
}

// crashSummary is the notice's title: the desktop, Settings or push to
// talk stopped at a time.
func crashSummary(component string, at time.Time) string {
	hm := at.Local().Format("15:04")
	switch component {
	case crashreport.Settings:
		return i18n.G("Settings stopped unexpectedly at %s", hm)
	case crashreport.Voice:
		return i18n.G("Push to talk stopped unexpectedly at %s", hm)
	default:
		return i18n.G("The desktop stopped unexpectedly at %s", hm)
	}
}

// crashNotice sends the notice of one problem; reported: it was reported
// before, so the notice only says when (and where, with the link the
// person saved).
func (c *Core) crashNotice(d crashreport.Decision, reported bool) {
	if d.Report == nil {
		return
	}
	data := map[string]any{"summary": crashSummary(d.Report.Component, d.Report.Last()), "urgency": "normal",
		"app": i18n.G("Problem reports")}
	switch {
	case reported && d.Link != "":
		data["body"] = i18n.G("This problem was already reported: %s", d.Link)
	case reported:
		data["body"] = i18n.G("This problem was already reported on %s.", d.At.Local().Format("2006-01-02"))
	default:
		body := i18n.G("Review the report to send it to Basalt's developers, or keep it on this computer.")
		if n := d.Report.Count(); n > 1 {
			body = i18n.G("It happened %d times.", n) + " " + body
		}
		data["body"] = body
		data["crash"] = d.Report.Signature
	}
	c.Broadcast("notify", data)
}

// CrashItem is one problem in the shell's list.
type CrashItem struct {
	ID        string    `json:"id"`
	Component string    `json:"component"`
	Summary   string    `json:"summary"`
	Count     int       `json:"count"`
	Last      time.Time `json:"last"`
	Status    string    `json:"status"`
}

// CrashList is the problems waiting for the person's answer in this
// session, and whether the notice is on.
func (c *Core) CrashList() map[string]any {
	w := c.Crashes
	if w == nil {
		return map[string]any{"enabled": false, "reports": []CrashItem{}}
	}
	items := []CrashItem{}
	for _, d := range w.store.Pending(w.boot) {
		items = append(items, CrashItem{ID: d.Report.Signature, Component: d.Report.Component,
			Summary: crashSummary(d.Report.Component, d.Report.Last()), Count: d.Report.Count(), Last: d.Report.Last(), Status: d.Status})
	}
	return map[string]any{"enabled": w.store.Enabled(), "reports": items}
}

// CrashPreview is the report as it would be sent: the text, the issue's
// title, its repository and the link the browser would open.
type CrashPreview struct {
	ID        string    `json:"id"`
	Summary   string    `json:"summary"`
	Title     string    `json:"title"`
	Repo      string    `json:"repo"`
	Text      string    `json:"text"`
	URL       string    `json:"url"`
	Shortened bool      `json:"shortened"`
	Status    string    `json:"status"`
	Link      string    `json:"link,omitempty"`
	At        time.Time `json:"at,omitempty"`
	Saved     string    `json:"saved,omitempty"`
}

func (c *Core) crashDecision(id string) (*crashreport.Decision, error) {
	if c.Crashes == nil {
		return nil, errors.New("problem reports are not available in this session")
	}
	if !crashreport.ValidSignature(id) {
		return nil, errors.New("invalid report")
	}
	d := c.Crashes.store.Get(id)
	if d == nil || d.Report == nil {
		return nil, errors.New("unknown report")
	}
	return d, nil
}

// crashEnv is what the report says about this computer now.
func (c *Core) crashEnv(ctx context.Context, g *crashreport.Group) crashreport.Env {
	env := crashreport.Env{
		Packages:   crashreport.RPMVersions(ctx, crashreport.PackagesFor(g)),
		Kernel:     crashreport.Kernel(),
		GPUDrivers: crashreport.GPUDrivers(),
	}
	if c.Comp != nil {
		env.Compositor = strings.TrimSpace(c.Comp.Name() + " " + c.Comp.Version(ctx))
	}
	c.mu.Lock()
	for _, o := range c.desktop.Outputs {
		env.Outputs = append(env.Outputs, o.Scale)
	}
	c.mu.Unlock()
	return env
}

// PreviewCrash builds (once per session) the report of a problem.
func (c *Core) PreviewCrash(ctx context.Context, id string) (CrashPreview, error) {
	d, err := c.crashDecision(id)
	if err != nil {
		return CrashPreview{}, err
	}
	w := c.Crashes
	g := d.Report
	w.mu.Lock()
	text, ok := w.texts[id]
	w.mu.Unlock()
	if !ok {
		rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		logs := w.jrnl.LogLines(rctx, g, g.Last())
		text = crashreport.Text(g, c.crashEnv(rctx, g), logs, w.z, time.Local)
		cancel()
		w.mu.Lock()
		w.texts[id] = text
		w.mu.Unlock()
	}
	title := crashreport.Title(g)
	u, short := crashreport.IssueURL(g.Repo(), title, text, crashreport.MaxURL)
	return CrashPreview{ID: id, Summary: crashSummary(g.Component, g.Last()), Title: title, Repo: g.Repo(), Text: text,
		URL: u, Shortened: short, Status: d.Status, Link: d.Link, At: d.At, Saved: d.File}, nil
}

// crashAudit records the person's answer. The record is hidden from
// agents (activity.go): its time says when the person looked at a crash.
func (c *Core) crashAudit(actor, id, decision string) {
	_, _ = c.Audit.Append(actCrashReport, "apply", actor, "problem report "+id+": "+decision,
		map[string]any{"signature": id, "decision": decision})
}

// CopyText puts text on the clipboard (wl-copy keeps serving it after
// this returns); a variable for tests.
var CopyText = func(ctx context.Context, text string) error {
	path, err := host.LookPath("wl-copy")
	if err != nil {
		return errors.New("wl-copy is not installed")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := host.CommandContext(ctx, path, "--type", "text/plain;charset=utf-8")
	cmd.Stdin = strings.NewReader(text)
	cmd.Stdout, cmd.Stderr = nil, nil
	return cmd.Run()
}

// ReportCrash is the person's "Report": the text is saved on this
// computer and put on the clipboard, and the browser opens the prefilled
// issue (shortened when it does not fit in a link: the clipboard has it
// all). The issue is public; nothing is sent by the shell itself.
func (c *Core) ReportCrash(ctx context.Context, actor, id string) (CrashPreview, error) {
	p, err := c.PreviewCrash(ctx, id)
	if err != nil {
		return p, err
	}
	g := c.Crashes.store.Get(id)
	saved, err := c.Crashes.store.SaveText(id, p.Text, g.Report.Last())
	if err != nil {
		return p, err
	}
	p.Saved = saved
	if err := CopyText(ctx, p.Text); err != nil {
		log.Printf("problem reports: clipboard: %v", err)
	}
	if err := c.Launch(ctx, "basalt-report", []string{"xdg-open", p.URL}); err != nil {
		return p, fmt.Errorf("could not open the browser: %v", err)
	}
	if err := c.Crashes.store.Decide(id, crashreport.Reported); err != nil {
		return p, err
	}
	c.crashAudit(actor, id, crashreport.Reported)
	c.Broadcast("crash", c.CrashList())
	return p, nil
}

// DecideCrash records "Save only", "Not now" or "Never for this problem".
func (c *Core) DecideCrash(ctx context.Context, actor, id, decision string) (CrashPreview, error) {
	if decision != crashreport.Saved && decision != crashreport.Later && decision != crashreport.Never {
		return CrashPreview{}, errors.New("unknown decision")
	}
	p, err := c.PreviewCrash(ctx, id)
	if err != nil {
		return p, err
	}
	if decision == crashreport.Saved {
		g := c.Crashes.store.Get(id)
		if p.Saved, err = c.Crashes.store.SaveText(id, p.Text, g.Report.Last()); err != nil {
			return p, err
		}
	}
	if err := c.Crashes.store.Decide(id, decision); err != nil {
		return p, err
	}
	c.crashAudit(actor, id, decision)
	c.Broadcast("crash", c.CrashList())
	return p, nil
}

// CrashLink stores the link of the issue the person opened (pasted back
// from the browser): later notices of the same problem show it.
func (c *Core) CrashLink(actor, id, link string) error {
	if _, err := c.crashDecision(id); err != nil {
		return err
	}
	if err := c.Crashes.store.SetLink(id, link); err != nil {
		return errors.New(i18n.G("The link must be an issue of github.com/basalt-os."))
	}
	c.crashAudit(actor, id, "link")
	return nil
}

// CrashSettings reads, or sets when on is not nil, whether the notice is
// shown (Settings, About).
func (c *Core) CrashSettings(actor string, on *bool) (map[string]any, error) {
	if c.Crashes == nil {
		return map[string]any{"enabled": false, "available": false}, nil
	}
	if on != nil {
		if err := c.Crashes.store.SetEnabled(*on); err != nil {
			return nil, err
		}
		c.crashAudit(actor, "settings", map[bool]string{true: "notice on", false: "notice off"}[*on])
		c.Broadcast("crash", c.CrashList())
	}
	return map[string]any{"enabled": c.Crashes.store.Enabled(), "available": true, "dir": crashreport.DefaultDir()}, nil
}
