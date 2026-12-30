package shell

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/basalt-os/basalt-shell/internal/assistant"
)

// The assistant's pending list, without a root session per look. The
// list used to be read through pkexec every minute, by the shell UI and
// by Settings: each read opened and closed a root logind session (a
// slice, a runtime directory, audit records), dozens of journal lines per
// minute all day. Now:
//
//   - when the assistant publishes the list for administrators
//     (/var/lib/basalt-assistant-reports/pending.json), the daemon reads
//     it without privilege and watches it (inotify), and tells the UI and
//     Settings when it changes ("assistant-pending");
//   - otherwise the helper is asked at most once per pendingTTL, by the
//     person's own actions (opening Activity, after an apply), and in the
//     background once per assistantPollEvery.

var (
	pendingTTL         = 30 * time.Second
	assistantPollEvery = 15 * time.Minute
	// publishedPending reads the published list (tests replace it).
	publishedPending = assistant.PublishedPending
	// watchPublished watches it (tests replace it).
	watchPublished = func(ctx context.Context, changed func()) error {
		return watchFile(ctx, filepath.Join(assistant.ReportsDir, assistant.PendingFile), changed)
	}
	// A published list that went away while it was watched (the
	// assistant's package was upgraded, its daemon restarted) is looked
	// for again every assistantRewatchEvery, assistantRewatchTries times,
	// before the background poll of assistantPollEvery: a report filed in
	// those minutes (the check for updates' report, a notification) is
	// not left for a quarter of an hour.
	assistantRewatchEvery = 10 * time.Second
	assistantRewatchTries = 30
	// assistantLookEvery: how often an administrator's shell looks for a
	// published list that is not there (an assistant that started
	// publishing it after the shell, by an upgrade under the session).
	assistantLookEvery = 30 * time.Second
)

// pendingCache is the helper's last answer.
type pendingCache struct {
	mu  sync.Mutex
	at  time.Time
	ps  []assistant.Proposal
	err error
	// warned: a published file that is not trusted was logged once.
	warned bool
}

// rawPending is the assistant's list: published, or the helper's (cached).
func (c *Core) rawPending(ctx context.Context) ([]assistant.Proposal, error) {
	pc := &c.pendingCache
	if c.Assistant.Admin {
		ps, err := publishedPending()
		if err == nil {
			return ps, nil
		}
		if !errors.Is(err, assistant.ErrNotPublished) {
			pc.mu.Lock()
			if !pc.warned {
				log.Printf("assistant: %v", err)
				pc.warned = true
			}
			pc.mu.Unlock()
		}
	}
	pc.mu.Lock()
	defer pc.mu.Unlock()
	if !pc.at.IsZero() && time.Since(pc.at) < pendingTTL {
		return append([]assistant.Proposal(nil), pc.ps...), pc.err
	}
	ps, err := c.Assistant.Pending(ctx)
	pc.at, pc.ps, pc.err = time.Now(), ps, err
	return append([]assistant.Proposal(nil), ps...), err
}

// forgetPending drops the helper's cached answer: an op just changed the
// proposals (an apply, an ignore, a new proposal).
func (c *Core) forgetPending() {
	c.pendingCache.mu.Lock()
	c.pendingCache.at = time.Time{}
	c.pendingCache.mu.Unlock()
}

// changesPending reports whether an op may change the assistant's
// proposals (the next read must not come from the cache).
func changesPending(op string) bool {
	switch op {
	case "assistant.pending", "assistant.show":
		return false
	case "ask", "keyboard.system":
		return true
	}
	return strings.HasPrefix(op, "assistant.") || strings.HasSuffix(op, ".propose") ||
		strings.HasSuffix(op, ".rollback") || strings.HasSuffix(op, ".remove") || op == "drivers.mok"
}

// WatchAssistant tells the shell UI and Settings when the pending list
// changes: on each change of the published file, or else once per
// assistantPollEvery.
func (c *Core) WatchAssistant(ctx context.Context) {
	if c.Assistant == nil || !c.Assistant.Available() {
		return
	}
	last := ""
	send := func() {
		ps, err := c.AssistantPending(ctx)
		if err != nil {
			return
		}
		b, _ := json.Marshal(ps)
		if string(b) == last {
			return
		}
		last = string(b)
		c.Broadcast("assistant-pending", ps)
		// The check for updates: one notification per report of the
		// assistant, withdrawn when it is closed (updatecheck.go).
		c.noteUpdateCheck(ps)
	}
	rewatch := 0
	lastPoll := time.Now()
	for ctx.Err() == nil {
		if c.Assistant.Admin {
			if _, err := publishedPending(); err == nil {
				// Returns when the file goes away (or inotify fails).
				err := watchPublished(ctx, send)
				if err != nil && ctx.Err() == nil {
					log.Printf("assistant: watching the published list: %v", err)
				}
				rewatch = assistantRewatchTries
				continue
			}
			// Not published (yet, or for a moment): only the file is
			// looked for, often (a file read, no helper); the helper is
			// asked once per assistantPollEvery as before.
			wait := assistantLookEvery
			if rewatch > 0 {
				rewatch--
				wait = assistantRewatchEvery
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			if time.Since(lastPoll) >= assistantPollEvery {
				lastPoll = time.Now()
				c.forgetPending()
				send()
			}
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(assistantPollEvery):
		}
		c.forgetPending()
		send()
	}
}

// watchFile calls changed once now and after each change of the file
// (written in place or replaced by rename in its directory), until ctx
// ends or the file is gone.
func watchFile(ctx context.Context, path string, changed func()) error {
	fd, err := syscall.InotifyInit1(syscall.IN_NONBLOCK | syscall.IN_CLOEXEC)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), "inotify")
	defer f.Close()
	if _, err := syscall.InotifyAddWatch(fd, filepath.Dir(path),
		syscall.IN_CLOSE_WRITE|syscall.IN_MOVED_TO|syscall.IN_CREATE|syscall.IN_DELETE|syscall.IN_MOVED_FROM|syscall.IN_DELETE_SELF); err != nil {
		return err
	}
	go func() {
		<-ctx.Done()
		f.Close()
	}()
	changed()
	name := filepath.Base(path)
	buf := make([]byte, 64*(syscall.SizeofInotifyEvent+syscall.NAME_MAX+1))
	for {
		n, err := f.Read(buf)
		if err != nil {
			return err
		}
		hit := false
		for off := 0; off+syscall.SizeofInotifyEvent <= n; {
			// struct inotify_event: wd, mask, cookie, len, name[len].
			mask := binary.NativeEndian.Uint32(buf[off+4:])
			nameLen := int(binary.NativeEndian.Uint32(buf[off+12:]))
			if off+syscall.SizeofInotifyEvent+nameLen > n {
				break
			}
			evName := ""
			if nameLen > 0 {
				evName = strings.TrimRight(string(buf[off+syscall.SizeofInotifyEvent:off+syscall.SizeofInotifyEvent+nameLen]), "\x00")
			}
			if mask&syscall.IN_DELETE_SELF != 0 {
				return errors.New("the directory was removed")
			}
			if evName == name {
				hit = true
			}
			off += syscall.SizeofInotifyEvent + nameLen
		}
		if hit {
			if _, err := os.Stat(path); err != nil {
				return errors.New("the published list was removed")
			}
			changed()
		}
	}
}
