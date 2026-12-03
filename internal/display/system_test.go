package display

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The owner's kind of desk: a 16-inch 2560x1600 laptop panel at 150% on
// the left, a 34-inch 2560x1080 monitor at 100% on its right.
func deskLayout() Layout {
	return Layout{Displays: []Saved{
		{Key: "BOE 0x0A1B Unknown", Enabled: true, Width: 2560, Height: 1600, Refresh: 165000, Scale: 1.5, Transform: "normal", X: 0, Y: 0},
		{Key: "LG Electronics LG ULTRAWIDE 0x0001", Enabled: true, Width: 2560, Height: 1080, Refresh: 60000, Scale: 1, Transform: "normal", X: 1706, Y: 0},
	}}
}

func TestMainDisplay(t *testing.T) {
	l := deskLayout()
	internal := func(k string) bool { return strings.HasPrefix(k, "BOE") }
	phys := func(k string) (int, int) {
		if strings.HasPrefix(k, "BOE") {
			return 345, 215
		}
		return 798, 334
	}
	if got := MainDisplay(l, phys, internal); got != "LG Electronics LG ULTRAWIDE 0x0001" {
		t.Fatalf("main %q", got)
	}
	// Sizes unknown: the external monitor still wins over the panel.
	none := func(string) (int, int) { return 0, 0 }
	if got := MainDisplay(l, none, internal); got != "LG Electronics LG ULTRAWIDE 0x0001" {
		t.Fatalf("main without sizes %q", got)
	}
	// The monitor turned off: the panel.
	l.Displays[1].Enabled = false
	if got := MainDisplay(l, phys, internal); got != "BOE 0x0A1B Unknown" {
		t.Fatalf("main with the monitor off %q", got)
	}
	// Two external monitors: the larger.
	two := Layout{Displays: []Saved{
		{Key: "A 24 1", Enabled: true, Width: 1920, Height: 1080, Scale: 1, Transform: "normal"},
		{Key: "B 27 2", Enabled: true, Width: 2560, Height: 1440, Scale: 1, Transform: "normal", X: 1920},
	}}
	if got := MainDisplay(two, func(k string) (int, int) {
		if k == "A 24 1" {
			return 531, 299
		}
		return 597, 336
	}, func(string) bool { return false }); got != "B 27 2" {
		t.Fatalf("two monitors %q", got)
	}
}

func TestCheckSystem(t *testing.T) {
	ok := SystemRequest{Layout: deskLayout(), Main: "LG Electronics LG ULTRAWIDE 0x0001"}
	if err := CheckSystem(ok); err != nil {
		t.Fatal(err)
	}
	bad := map[string]func(r *SystemRequest){
		"no displays":     func(r *SystemRequest) { r.Layout.Displays = nil },
		"main not in use": func(r *SystemRequest) { r.Layout.Displays[1].Enabled = false },
		"main unknown":    func(r *SystemRequest) { r.Main = "Someone Else 1" },
		"all off":         func(r *SystemRequest) { r.Layout.Displays[0].Enabled = false; r.Layout.Displays[1].Enabled = false },
		"twice": func(r *SystemRequest) {
			r.Layout.Displays[1].Key = r.Layout.Displays[0].Key
			r.Main = r.Layout.Displays[0].Key
		},
		"control char":  func(r *SystemRequest) { r.Layout.Displays[0].Key = "BOE\n; exec x" },
		"quote":         func(r *SystemRequest) { r.Layout.Displays[0].Key = `BOE" exec x` },
		"long key":      func(r *SystemRequest) { r.Layout.Displays[0].Key = strings.Repeat("x", 200) },
		"bad scale":     func(r *SystemRequest) { r.Layout.Displays[0].Scale = 9 },
		"bad transform": func(r *SystemRequest) { r.Layout.Displays[0].Transform = "sideways" },
		"huge mode":     func(r *SystemRequest) { r.Layout.Displays[0].Width = 100000 },
		"far away":      func(r *SystemRequest) { r.Layout.Displays[1].X = 1 << 20 },
		"nine displays": func(r *SystemRequest) {
			for i := 0; i < 7; i++ {
				r.Layout.Displays = append(r.Layout.Displays, Saved{Key: "X Y " + string(rune('a'+i)), Scale: 1, Transform: "normal"})
			}
		},
	}
	for name, mod := range bad {
		r := SystemRequest{Layout: deskLayout(), Main: ok.Main}
		mod(&r)
		if err := CheckSystem(r); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// Free text has nowhere to go: unknown fields are refused.
	if _, err := ReadSystemRequest(strings.NewReader(`{"layout":{"displays":[]},"main":"x","command":"rm -rf /"}`)); err == nil {
		t.Fatal("an unknown field was accepted")
	}
	if _, err := ReadSystemRequest(strings.NewReader(strings.Repeat(" ", MaxSystemInput+1))); err == nil {
		t.Fatal("a request over 16 KiB was read")
	}
}

func TestSystemFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "displays.json")
	f, err := LoadSystem(path)
	if err != nil || len(f.Layouts) != 0 {
		t.Fatalf("missing file: %v %v", f, err)
	}
	r := SystemRequest{Layout: deskLayout(), Main: "LG Electronics LG ULTRAWIDE 0x0001"}
	f.Put(r)
	if !f.Has(r) {
		t.Fatal("Has after Put")
	}
	// The same set of monitors again: replaced, not added.
	r2 := r
	r2.Layout = deskLayout()
	r2.Layout.Displays[1].X = 2000
	f.Put(r2)
	if len(f.Layouts) != 1 || f.Has(r) || !f.Has(r2) {
		t.Fatalf("replace: %+v", f.Layouts)
	}
	for i := 0; i < SystemMax+3; i++ {
		f.Put(SystemRequest{Layout: Layout{Displays: []Saved{{Key: "M " + string(rune('A'+i)) + " 1", Enabled: true, Scale: 1, Transform: "normal"}}}, Main: "M " + string(rune('A'+i)) + " 1"})
	}
	if len(f.Layouts) != SystemMax {
		t.Fatalf("%d layouts kept", len(f.Layouts))
	}
	if err := SaveSystem(path, f); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", fi.Mode())
	}
	back, err := LoadSystem(path)
	if err != nil || len(back.Layouts) != SystemMax {
		t.Fatalf("load: %d %v", len(back.Layouts), err)
	}
	// A directory others can write is refused.
	open := filepath.Join(dir, "open")
	os.Mkdir(open, 0o777)
	os.Chmod(open, 0o777)
	if err := SaveSystem(filepath.Join(open, "displays.json"), f); err == nil {
		t.Fatal("saved in a directory anyone can write")
	}
	// A layout in the file that does not pass the checks is left out.
	os.WriteFile(path, []byte(`{"version":1,"layouts":[{"displays":[{"key":"A B C","enabled":true,"scale":1,"transform":"normal"}],"main":"A B C"},{"displays":[{"key":"bad\u0007","enabled":true,"scale":1,"transform":"normal"}],"main":"bad\u0007"}]}`), 0o644)
	if back, _ := LoadSystem(path); len(back.Layouts) != 1 {
		t.Fatalf("bad layout kept: %+v", back.Layouts)
	}
}

// The helper: who may write (root only, or a test path as a user), and
// what it writes.
func TestHelper(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("runs as an ordinary user")
	}
	bin := filepath.Join(t.TempDir(), "basalt-greeter-displays")
	build := exec.Command("go", "build", "-o", bin, "../../cmd/basalt-greeter-displays")
	if out, err := build.CombinedOutput(); err != nil {
		t.Skipf("cannot build the helper here: %v %s", err, out)
	}
	req := `{"layout":{"displays":[{"key":"BOE 0x0A1B Unknown","enabled":true,"width":2560,"height":1600,"refresh":165000,"scale":1.5,"transform":"normal","x":0,"y":0},{"key":"LG Electronics LG ULTRAWIDE 0x0001","enabled":true,"width":2560,"height":1080,"refresh":60000,"scale":1,"transform":"normal","x":1706,"y":0}]},"main":"LG Electronics LG ULTRAWIDE 0x0001"}`
	// Not root, no test path: refused, nothing written.
	cmd := exec.Command(bin)
	cmd.Env = []string{"PATH=/usr/bin"}
	cmd.Stdin = strings.NewReader(req)
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "must run as root") {
		t.Fatalf("as a user: %v %s", err, out)
	}
	// Arguments are refused.
	if out, err := exec.Command(bin, "/etc/shadow").CombinedOutput(); err == nil {
		t.Fatalf("an argument was taken: %s", out)
	}
	dir := t.TempDir()
	os.Chmod(dir, 0o755)
	path := filepath.Join(dir, "displays.json")
	run := func(in string) error {
		cmd := exec.Command(bin)
		cmd.Env = []string{"BASALT_GREETER_DISPLAYS_PATH=" + path}
		cmd.Stdin = strings.NewReader(in)
		_, err := cmd.CombinedOutput()
		return err
	}
	if err := run(req); err != nil {
		t.Fatal(err)
	}
	f, err := LoadSystem(path)
	if err != nil || len(f.Layouts) != 1 || f.Layouts[0].Main != "LG Electronics LG ULTRAWIDE 0x0001" {
		t.Fatalf("written: %+v %v", f, err)
	}
	if err := run(`{"layout":{"displays":[{"key":"A","enabled":false,"scale":1,"transform":"normal"}]},"main":"A"}`); err == nil {
		t.Fatal("a layout with every display off was written")
	}
	if f2, _ := LoadSystem(path); len(f2.Layouts) != 1 {
		t.Fatal("a refused request changed the file")
	}
}
