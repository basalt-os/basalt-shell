package main

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/basalt-os/basalt-shell/internal/voices"
)

func code(err error) int {
	var ce *codedError
	if errors.As(err, &ce) {
		return ce.code
	}
	if err != nil {
		return exitFailed
	}
	return exitOK
}

// server serves body at /f (with Range support) and redirects /away to
// another host.
func server(t *testing.T, body []byte) (*httptest.Server, *http.Client) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/away":
			http.Redirect(w, r, "https://example.org/f", http.StatusFound)
		case "/f":
			start := 0
			if rg := r.Header.Get("Range"); strings.HasPrefix(rg, "bytes=") {
				start, _ = strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rg, "bytes="), "-"))
				w.Header().Set("Content-Range", "bytes "+strconv.Itoa(start)+"-"+strconv.Itoa(len(body)-1)+"/"+strconv.Itoa(len(body)))
				w.WriteHeader(http.StatusPartialContent)
			}
			_, _ = w.Write(body[start:])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	old := allowHost
	allowHost = func(host, port string) bool { return host == "127.0.0.1" }
	t.Cleanup(func() { allowHost = old })
	cl := srv.Client()
	cl.CheckRedirect = checkRedirect
	return srv, cl
}

func file(body []byte) voices.File {
	s := md5.Sum(body)
	return voices.File{Path: "f", Size: int64(len(body)), MD5: hex.EncodeToString(s[:])}
}

func TestFetchResumeAndVerify(t *testing.T) {
	body := []byte(strings.Repeat("voice data ", 5000))
	srv, cl := server(t, body)
	dir := t.TempDir()
	dest := filepath.Join(dir, "v.onnx")
	// A partial file from an earlier try is resumed.
	if err := os.WriteFile(dest+".part", body[:1000], 0o644); err != nil {
		t.Fatal(err)
	}
	if err := fetch(context.Background(), cl, srv.URL+"/f", file(body), dest, 0, int64(len(body))); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dest); string(b) != string(body) {
		t.Fatal("the resumed file differs")
	}
	if _, err := os.Stat(dest + ".part"); !os.IsNotExist(err) {
		t.Error("the partial file is left")
	}
	// A file that does not match the index is deleted (exit 4).
	f := file(body)
	f.MD5 = strings.Repeat("0", 32)
	dest2 := filepath.Join(dir, "w.onnx")
	if err := fetch(context.Background(), cl, srv.URL+"/f", f, dest2, 0, f.Size); code(err) != exitChecksum {
		t.Errorf("checksum: %v", err)
	}
	if _, err := os.Stat(dest2 + ".part"); !os.IsNotExist(err) {
		t.Error("a file that did not match is kept")
	}
	// A longer file than the index says is refused too.
	f = file(body[:100])
	f.MD5 = file(body[:100]).MD5
	if err := fetch(context.Background(), cl, srv.URL+"/f", f, filepath.Join(dir, "x.onnx"), 0, f.Size); code(err) != exitChecksum {
		t.Errorf("longer: %v", err)
	}
}

func TestFetchRefusesOtherHosts(t *testing.T) {
	body := []byte("x")
	srv, cl := server(t, body)
	dir := t.TempDir()
	if err := fetch(context.Background(), cl, srv.URL+"/away", file(body), filepath.Join(dir, "a"), 0, 1); code(err) != exitFailed ||
		!strings.Contains(err.Error(), "refusing") {
		t.Errorf("a redirect to another host: %v", err)
	}
	if err := fetch(context.Background(), cl, strings.Replace(srv.URL, "https", "http", 1)+"/f", file(body), filepath.Join(dir, "b"), 0, 1); code(err) != exitBad {
		t.Errorf("plain http: %v", err)
	}
	allowHost = func(host, port string) bool { return voices.AllowedHost(host) && (port == "" || port == "443") }
	if err := fetch(context.Background(), cl, srv.URL+"/f", file(body), filepath.Join(dir, "c"), 0, 1); code(err) != exitBad {
		t.Errorf("a local server with the real host check: %v", err)
	}
}

func TestFetchUnreachable(t *testing.T) {
	_, cl := server(t, []byte("x"))
	// A closed port: the network failure keeps nothing and says exit 3.
	err := fetch(context.Background(), cl, "https://127.0.0.1:1/f", file([]byte("x")), filepath.Join(t.TempDir(), "d"), 0, 1)
	if code(err) != exitNetwork {
		t.Errorf("unreachable: %v", err)
	}
}

func TestGetUnknownVoice(t *testing.T) {
	if err := get(context.Background(), t.TempDir(), t.TempDir(), "xx", newClient()); code(err) != exitFailed {
		t.Errorf("no catalog: %v", err)
	}
}
