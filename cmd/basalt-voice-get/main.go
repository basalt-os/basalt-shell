// Command basalt-voice-get downloads one voice of the public Piper catalog
// for the person who runs it, into their own voices directory. The shell
// daemon starts it after the person chose the voice in Settings, Voice,
// saw its license and confirmed; it is never run as root and nothing it
// fetches goes to a system directory.
//
//	basalt-voice-get get --dir DIR [--catalog CATALOG_DIR] -- KEY
//
// What it may fetch is fixed by basalt-voice's catalog snapshot
// (/usr/share/basalt-voice/catalog): the repository, the pinned revision,
// and for KEY the paths, sizes and MD5 digests of the model (.onnx) and
// its settings (.onnx.json). No address comes from the command line. It
// connects only over HTTPS, only to huggingface.co and hf.co hosts (the
// catalog redirects large files to its storage), without proxies.
//
// A partial file (NAME.onnx.part) is resumed; a file whose size or MD5
// does not match the index is deleted. When both files are verified it
// writes NAME.source.json: where the voice came from and its model card's
// license, for Settings. Progress goes to standard output, one JSON line
// at a time ({"state":"downloading","bytes":N,"total":T}).
//
// With the Basalt policy it runs in its own SELinux domain
// (basalt_voice_get_t): HTTPS and name resolution, the catalog snapshot,
// and the person's voices directory (basalt_user_voice_t); no other file
// of the home directory and no other program.
//
// Exit status: 0 done, 1 other error, 2 bad request or no such voice in
// the catalog, 3 the network or the server could not be reached (the
// partial file is kept), 4 size or checksum mismatch (the file was
// deleted), 5 the voices directory is not writable.
package main

import (
	"context"
	"crypto/md5"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/basalt-os/basalt-shell/internal/harden"
	"github.com/basalt-os/basalt-shell/internal/voices"
)

const (
	exitOK       = 0
	exitFailed   = 1
	exitBad      = 2
	exitNetwork  = 3
	exitChecksum = 4
	exitStorage  = 5
)

// codedError carries an exit status.
type codedError struct {
	code int
	msg  string
}

func (e *codedError) Error() string { return e.msg }

func fail(code int, format string, a ...any) error {
	return &codedError{code, fmt.Sprintf(format, a...)}
}

var out = json.NewEncoder(os.Stdout)

func progress(state string, bytes, total int64, errc, msg string) {
	_ = out.Encode(voices.Progress{State: state, Bytes: bytes, Total: total, Error: errc, Message: msg})
}

func main() {
	if err := harden.NoNewPrivs(); err != nil {
		fmt.Fprintln(os.Stderr, "basalt-voice-get: no_new_privs:", err)
		os.Exit(exitFailed)
	}
	if len(os.Args) < 2 || os.Args[1] != "get" {
		fmt.Fprintln(os.Stderr, "usage: basalt-voice-get get --dir DIR [--catalog DIR] -- KEY")
		os.Exit(exitBad)
	}
	fs := flag.NewFlagSet("get", flag.ContinueOnError)
	dir := fs.String("dir", "", "the person's voices directory")
	catalog := fs.String("catalog", voices.CatalogDir, "the catalog snapshot")
	if err := fs.Parse(os.Args[2:]); err != nil || fs.NArg() != 1 || !filepath.IsAbs(*dir) {
		fmt.Fprintln(os.Stderr, "usage: basalt-voice-get get --dir DIR [--catalog DIR] -- KEY")
		os.Exit(exitBad)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := get(ctx, *dir, *catalog, fs.Arg(0), newClient())
	if err == nil {
		os.Exit(exitOK)
	}
	code := exitFailed
	var ce *codedError
	if errors.As(err, &ce) {
		code = ce.code
	}
	progress(voices.StateFailed, 0, 0, voices.ErrorOf(code), err.Error())
	fmt.Fprintln(os.Stderr, "basalt-voice-get:", err)
	os.Exit(code)
}

// newClient is an HTTPS client that never uses a proxy, resolves names
// itself (no NSS module) and follows redirects only to the catalog's
// hosts over HTTPS.
func newClient() *http.Client {
	res := &net.Resolver{PreferGo: true}
	dialer := &net.Dialer{Timeout: 20 * time.Second, Resolver: res}
	tr := &http.Transport{
		Proxy:               nil,
		DialContext:         dialer.DialContext,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: 20 * time.Second,
		ForceAttemptHTTP2:   true,
	}
	return &http.Client{Transport: tr, CheckRedirect: checkRedirect}
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("too many redirects")
	}
	return allowedURL(req.URL)
}

// allowHost is the host check (tests replace it with their local server).
var allowHost = func(host, port string) bool { return voices.AllowedHost(host) && (port == "" || port == "443") }

func allowedURL(u *url.URL) error {
	if u.Scheme != "https" || !allowHost(u.Hostname(), u.Port()) {
		return fmt.Errorf("refusing to connect to %s://%s", u.Scheme, u.Host)
	}
	return nil
}

func get(ctx context.Context, dir, catalogDir, key string, client *http.Client) error {
	cat, err := voices.LoadCatalog(catalogDir)
	if err != nil {
		return fail(exitFailed, "the voice catalog cannot be read: %v", err)
	}
	e, ok := cat.Lookup(key)
	if !ok || !voices.ValidName(e.Name) {
		return fail(exitBad, "no voice %q in the catalog", key)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fail(exitStorage, "%s: %v", dir, err)
	}
	if err := writable(dir); err != nil {
		return fail(exitStorage, "%s is not writable: %v", dir, err)
	}
	// The settings file first (small), then the model.
	files := []struct {
		f    voices.File
		dest string
	}{
		{e.Files[1], filepath.Join(dir, e.Name+".onnx.json")},
		{e.Files[0], filepath.Join(dir, e.Name+".onnx")},
	}
	var done int64
	for _, x := range files {
		if err := fetch(ctx, client, cat.URL(x.f.Path), x.f, x.dest, done, e.Size); err != nil {
			return err
		}
		done += x.f.Size
	}
	sc := voices.Sidecar{Source: voices.SourceCatalog, Key: e.Key, Repo: cat.Repo, Revision: cat.Revision,
		Added: time.Now().UTC(), License: e.License}
	if err := voices.WriteSidecar(dir, e.Name, sc); err != nil {
		return fail(exitStorage, "%v", err)
	}
	progress(voices.StateDone, e.Size, e.Size, "", "")
	return nil
}

func writable(dir string) error {
	f, err := os.CreateTemp(dir, ".probe-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}

// verify checks a file's size and MD5 against the index.
func verify(path string, f voices.File) bool {
	h, err := os.Open(path)
	if err != nil {
		return false
	}
	defer h.Close()
	st, err := h.Stat()
	if err != nil || st.Size() != f.Size {
		return false
	}
	m := md5.New()
	if _, err := io.Copy(m, h); err != nil {
		return false
	}
	return hex.EncodeToString(m.Sum(nil)) == f.MD5
}

// fetch downloads one file to dest (through dest.part, resumed), then
// verifies it. base and total are the bytes of the whole voice before
// this file and in all, for the progress lines.
func fetch(ctx context.Context, client *http.Client, addr string, f voices.File, dest string, base, total int64) error {
	if verify(dest, f) {
		return nil
	}
	u, err := url.Parse(addr)
	if err != nil || allowedURL(u) != nil {
		return fail(exitBad, "bad catalog address")
	}
	part := dest + ".part"
	var have int64
	if st, err := os.Stat(part); err == nil {
		have = st.Size()
		if have >= f.Size {
			if have == f.Size && verify(part, f) {
				return finish(part, dest)
			}
			_ = os.Remove(part)
			have = 0
		}
	}
	// A stalled transfer (no byte for a minute) is a network failure.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	stalled := atomic.Bool{}
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if time.Since(time.Unix(0, last.Load())) > 60*time.Second {
					stalled.Store(true)
					cancel()
					return
				}
			}
		}
	}()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	req.Header.Set("User-Agent", "basalt-voice-get")
	if have > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(have, 10)+"-")
	}
	resp, err := client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) && ue.Err != nil && !isNetErr(ue.Err) && !stalled.Load() && ctx.Err() == nil {
			return fail(exitFailed, "%v", err)
		}
		return fail(exitNetwork, "the server could not be reached: %v", err)
	}
	defer resp.Body.Close()
	flags := os.O_WRONLY | os.O_CREATE
	switch {
	case resp.StatusCode == http.StatusPartialContent && have > 0:
		flags |= os.O_APPEND
	case resp.StatusCode == http.StatusOK:
		flags |= os.O_TRUNC
		have = 0
	case resp.StatusCode == http.StatusRequestedRangeNotSatisfiable:
		_ = os.Remove(part)
		return fail(exitNetwork, "the server refused to resume; the next try starts over")
	case resp.StatusCode >= 500:
		return fail(exitNetwork, "the server answered %s", resp.Status)
	default:
		return fail(exitFailed, "the server answered %s", resp.Status)
	}
	w, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return fail(exitStorage, "%v", err)
	}
	// Never more than the index says (plus one byte, to notice a longer file).
	body := io.LimitReader(resp.Body, f.Size-have+1)
	buf := make([]byte, 64<<10)
	got := have
	tick := time.Now()
	for {
		n, rerr := body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				w.Close()
				return fail(exitStorage, "%v", werr)
			}
			got += int64(n)
			last.Store(time.Now().UnixNano())
			if time.Since(tick) > 250*time.Millisecond {
				progress(voices.StateDownloading, base+got, total, "", "")
				tick = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			w.Close()
			return fail(exitNetwork, "the connection broke: %v", rerr)
		}
	}
	if err := w.Close(); err != nil {
		return fail(exitStorage, "%v", err)
	}
	progress(voices.StateVerifying, base+got, total, "", "")
	if got < f.Size {
		return fail(exitNetwork, "the download ended early (%d of %d bytes)", got, f.Size)
	}
	if !verify(part, f) {
		_ = os.Remove(part)
		return fail(exitChecksum, "%s does not match the catalog's size and checksum; it was deleted", filepath.Base(dest))
	}
	return finish(part, dest)
}

func finish(part, dest string) error {
	if err := os.Rename(part, dest); err != nil {
		return fail(exitStorage, "%v", err)
	}
	return nil
}

// isNetErr: a failure to reach the server (name resolution, connection,
// TLS, timeout), as opposed to a refusal of ours (a redirect elsewhere).
func isNetErr(err error) bool {
	var ne net.Error
	var oe *net.OpError
	var de *net.DNSError
	var te *tls.CertificateVerificationError
	if errors.As(err, &te) {
		// A certificate that does not verify is not a network outage.
		return false
	}
	return errors.As(err, &ne) || errors.As(err, &oe) || errors.As(err, &de) ||
		errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
