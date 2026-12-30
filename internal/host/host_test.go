package host

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// In a test binary a program of the machine never starts, a fake in the test's
// directory runs, and LookPath finds only fakes and harmless tools.
func TestCommandsInTests(t *testing.T) {
	for _, name := range []string{"systemctl", "/usr/bin/systemctl", "loginctl", "swaymsg", "dnf", "nmcli", "busctl", "pkexec", "sudo", "./systemctl"} {
		cmd := Command(name, "start", "x.service")
		if err := cmd.Run(); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: ran or failed otherwise: %v", name, err)
		}
		if cmd.Process != nil {
			t.Errorf("%s: a process was started", name)
		}
		if len(cmd.Args) != 3 || cmd.Args[1] != "start" {
			t.Errorf("%s: the arguments are kept for a test to read: %v", name, cmd.Args)
		}
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "systemctl")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho fake \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := Command(fake, "start", "x.service").Output()
	if err != nil || strings.TrimSpace(string(out)) != "fake start x.service" {
		t.Errorf("the fake: %q %v", out, err)
	}
	// A fake on PATH is found by its bare name; the machine's PATH entries
	// are not searched.
	t.Setenv("PATH", dir+string(filepath.ListSeparator)+os.Getenv("PATH"))
	if p, err := LookPath("systemctl"); err != nil || p != fake {
		t.Errorf("LookPath with the fake on PATH: %q %v", p, err)
	}
	if out, err := Command("systemctl", "is-active").Output(); err != nil || !strings.Contains(string(out), "fake") {
		t.Errorf("bare name with the fake on PATH: %q %v", out, err)
	}
	if _, err := LookPath("pkexec"); err == nil {
		t.Error("LookPath found the machine's pkexec")
	}
	if _, err := LookPath("/usr/bin/basalt"); !errors.Is(err, ErrRefused) {
		t.Errorf("LookPath of a machine path: %v", err)
	}
	if _, err := LookPath("sh"); err != nil {
		t.Errorf("a harmless tool: %v", err)
	}
	if err := Command("true").Run(); err != nil {
		t.Errorf("true: %v", err)
	}
}

func TestSocketsInTests(t *testing.T) {
	for _, p := range []string{"/run/dbus/system_bus_socket", "/run/user/1000/bus", "@/tmp/dbus-x", "", "/run/basalt/gate.sock"} {
		if err := CheckSocket(p); !errors.Is(err, ErrRefused) {
			t.Errorf("%q: %v", p, err)
		}
	}
	if err := CheckSocket(filepath.Join(t.TempDir(), "bus")); err != nil {
		t.Errorf("a socket of the test: %v", err)
	}
	other := "/nonexistent-fake-root"
	AllowDir(other)
	if err := CheckSocket(other + "/s.sock"); err != nil {
		t.Errorf("an allowed directory: %v", err)
	}
}

// Outside tests nothing is refused.
func TestOutsideTests(t *testing.T) {
	inTest = false
	defer func() { inTest = true }()
	if err := CheckSocket("/run/dbus/system_bus_socket"); err != nil {
		t.Error(err)
	}
	if c := Command("/usr/bin/systemctl", "status"); c.Path != "/usr/bin/systemctl" {
		t.Errorf("path %q", c.Path)
	}
}

// TestNoDirectExec keeps the guard whole: outside this package, the
// shell's code (not its tests, not lab/ tools) never calls os/exec's
// Command, CommandContext or LookPath; it calls this package's.
func TestNoDirectExec(t *testing.T) {
	root, _ := filepath.Abs("../..")
	var bad []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if d.IsDir() {
			switch rel {
			case ".git", "build", "lab", "internal/host", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		name := ""
		for _, im := range f.Imports {
			if p, _ := strconv.Unquote(im.Path.Value); p == "os/exec" {
				name = "exec"
				if im.Name != nil {
					name = im.Name.Name
				}
			}
		}
		if name == "" {
			return nil
		}
		fset := token.NewFileSet()
		full, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(full, func(n ast.Node) bool {
			if s, ok := n.(*ast.SelectorExpr); ok {
				if x, ok := s.X.(*ast.Ident); ok && x.Name == name {
					switch s.Sel.Name {
					case "Command", "CommandContext", "LookPath":
						bad = append(bad, rel+":"+strconv.Itoa(fset.Position(s.Pos()).Line)+" exec."+s.Sel.Name)
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bad {
		t.Errorf("%s: use internal/host instead (tests must not run the machine's programs)", b)
	}
}
