package voices

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"sort"
	"sync"
	"time"

	"github.com/basalt-os/basalt-shell/internal/host"
)

// Job states (the same words as the system's model downloads).
const (
	StateDownloading = "downloading"
	StateVerifying   = "verifying"
	StateDone        = "done"
	StateWaiting     = "waiting" // the network is down: starts again by itself when it is back
	StateFailed      = "failed"
	StateCancelled   = "cancelled"
)

// Why a job failed (Job.Error), from basalt-voice-get's exit status.
const (
	ErrNetwork  = "network"  // 3: the server could not be reached (the partial file is kept)
	ErrChecksum = "checksum" // 4: a file did not match the index's size or MD5 and was deleted
	ErrStorage  = "storage"  // 5: the voices directory is not writable
	ErrUnknown  = "unknown"  // 2: the catalog has no such voice
	ErrFailed   = "failed"
)

// Job is the download of one catalog voice for the person.
type Job struct {
	Key      string    `json:"key"`
	Name     string    `json:"name"`
	Lang     string    `json:"lang"`
	State    string    `json:"state"`
	Bytes    int64     `json:"bytes"`
	Total    int64     `json:"total"`
	Error    string    `json:"error,omitempty"`
	Message  string    `json:"message,omitempty"`
	Attempts int       `json:"attempts"`
	Started  time.Time `json:"started"`
	Updated  time.Time `json:"updated"`
}

// Final reports whether the job ended.
func (j Job) Final() bool {
	return j.State == StateDone || j.State == StateFailed || j.State == StateCancelled
}

// Progress is one line basalt-voice-get writes on its standard output.
type Progress struct {
	State   string `json:"state"`
	Bytes   int64  `json:"bytes"`
	Total   int64  `json:"total"`
	Error   string `json:"error,omitempty"`
	Message string `json:"message,omitempty"`
}

// ErrorOf is the job error for basalt-voice-get's exit status.
func ErrorOf(code int) string {
	switch code {
	case 2:
		return ErrUnknown
	case 3:
		return ErrNetwork
	case 4:
		return ErrChecksum
	case 5:
		return ErrStorage
	}
	return ErrFailed
}

// Downloads runs and follows the person's catalog downloads: one
// basalt-voice-get per voice, as the person (no root), into their voices
// directory. A download the network broke waits and starts again by
// itself when the computer is back online (resuming the partial file); a
// cancelled one keeps its partial file for the next try.
type Downloads struct {
	Program string // basalt-voice-get
	Dir     string // the person's voices directory
	Catalog string // the catalog snapshot's directory
	// Online reports whether the computer has a network route.
	Online      func() bool
	RetryEvery  time.Duration
	MaxAttempts int
	// OnChange after every change, OnDone when a job ends.
	OnChange func()
	OnDone   func(Job)
	// Command makes the process (tests replace it).
	Command func(ctx context.Context, name string, args ...string) *exec.Cmd

	mu     sync.Mutex
	jobs   map[string]*Job
	cancel map[string]context.CancelFunc
}

func (d *Downloads) init() {
	if d.jobs == nil {
		d.jobs, d.cancel = map[string]*Job{}, map[string]context.CancelFunc{}
	}
}

func (d *Downloads) changed() {
	if d.OnChange != nil {
		d.OnChange()
	}
}

// Jobs lists the downloads of this session, the newest first.
func (d *Downloads) Jobs() []Job {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.init()
	out := make([]Job, 0, len(d.jobs))
	for _, j := range d.jobs {
		out = append(out, *j)
	}
	sort.Slice(out, func(i, k int) bool { return out[i].Started.After(out[k].Started) })
	return out
}

// Job returns a download.
func (d *Downloads) Job(key string) (Job, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.init()
	j, ok := d.jobs[key]
	if !ok {
		return Job{}, false
	}
	return *j, true
}

// Start downloads a catalog voice the person confirmed. A running
// download of the same voice is returned as it is.
func (d *Downloads) Start(e Entry) (Job, error) {
	if d.Program == "" || d.Dir == "" {
		return Job{}, errors.New("voice downloads are not available")
	}
	d.mu.Lock()
	d.init()
	if j, ok := d.jobs[e.Key]; ok && !j.Final() {
		cp := *j
		d.mu.Unlock()
		return cp, nil
	}
	now := time.Now()
	j := &Job{Key: e.Key, Name: e.Name, Lang: e.Lang, State: StateDownloading, Total: e.Size, Started: now, Updated: now}
	d.jobs[e.Key] = j
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel[e.Key] = cancel
	cp := *j
	d.mu.Unlock()
	d.changed()
	go d.run(ctx, e.Key)
	return cp, nil
}

// Cancel stops a download (the partial file stays for a later try).
func (d *Downloads) Cancel(key string) bool {
	d.mu.Lock()
	d.init()
	c, ok := d.cancel[key]
	d.mu.Unlock()
	if ok {
		c()
	}
	return ok
}

func (d *Downloads) update(key string, f func(*Job)) Job {
	d.mu.Lock()
	j := d.jobs[key]
	f(j)
	j.Updated = time.Now()
	cp := *j
	d.mu.Unlock()
	d.changed()
	return cp
}

func (d *Downloads) run(ctx context.Context, key string) {
	retry := d.RetryEvery
	if retry <= 0 {
		retry = 15 * time.Second
	}
	max := d.MaxAttempts
	if max <= 0 {
		max = 40
	}
	var final Job
	for {
		d.update(key, func(j *Job) { j.Attempts++; j.State, j.Error, j.Message = StateDownloading, "", "" })
		code, msg := d.once(ctx, key)
		if ctx.Err() != nil {
			final = d.update(key, func(j *Job) { j.State, j.Error = StateCancelled, "" })
			break
		}
		if code == 0 {
			final = d.update(key, func(j *Job) { j.State, j.Bytes = StateDone, j.Total })
			break
		}
		errc := ErrorOf(code)
		j := d.update(key, func(j *Job) {
			j.Error, j.Message = errc, msg
			j.State = StateFailed
			if errc == ErrNetwork {
				j.State = StateWaiting
			}
		})
		if errc != ErrNetwork || j.Attempts >= max {
			if errc == ErrNetwork {
				j = d.update(key, func(j *Job) { j.State = StateFailed })
			}
			final = j
			break
		}
		// Wait for the network (or a cancel), then try again.
		if !d.waitOnline(ctx, retry) {
			final = d.update(key, func(j *Job) { j.State, j.Error = StateCancelled, "" })
			break
		}
	}
	d.mu.Lock()
	delete(d.cancel, key)
	d.mu.Unlock()
	if d.OnDone != nil {
		d.OnDone(final)
	}
}

func (d *Downloads) waitOnline(ctx context.Context, every time.Duration) bool {
	t := time.NewTimer(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			if d.Online == nil || d.Online() {
				return true
			}
			t.Reset(every)
		}
	}
}

// once runs basalt-voice-get once and follows its progress lines.
func (d *Downloads) once(ctx context.Context, key string) (int, string) {
	mk := d.Command
	if mk == nil {
		mk = host.CommandContext
	}
	args := []string{"get", "--dir", d.Dir}
	if d.Catalog != "" {
		args = append(args, "--catalog", d.Catalog)
	}
	cmd := mk(ctx, d.Program, append(args, "--", key)...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return 1, err.Error()
	}
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return 1, err.Error()
	}
	msg := ""
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		var p Progress
		if json.Unmarshal(sc.Bytes(), &p) != nil {
			continue
		}
		if p.Message != "" {
			msg = p.Message
		}
		d.update(key, func(j *Job) {
			if p.State == StateDownloading || p.State == StateVerifying {
				j.State = p.State
			}
			if p.Total > 0 {
				j.Total = p.Total
			}
			j.Bytes = p.Bytes
		})
	}
	err = cmd.Wait()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), msg
	}
	if err != nil {
		return 1, err.Error()
	}
	return 0, msg
}
