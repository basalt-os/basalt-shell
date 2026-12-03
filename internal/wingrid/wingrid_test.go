package wingrid

import (
	"testing"
	"time"
)

// The cells of a 3x3 grid share the area with the gap only between them,
// and their edges meet the area's edges exactly.
func TestPlaceCells(t *testing.T) {
	area := Rect{X: 0, Y: 40, W: 1920, H: 1040}
	gap := 6
	// (1920+6)/3 = 642: columns at 0, 642, 1284, each 636 wide; (1040+6)/3:
	// rows at 0, 348, 697 (342, 343, 343 high).
	for _, c := range []struct {
		s    Span
		want Rect
	}{
		{Span{0, 0, 1, 1}, Rect{0, 40, 636, 342}},
		{Span{1, 1, 1, 1}, Rect{642, 40 + 348, 636, 343}},
		{Span{2, 2, 1, 1}, Rect{1284, 40 + 697, 636, 343}},
		{Span{0, 0, 3, 1}, Rect{0, 40, 1920, 342}},
		{Span{0, 0, 1, 3}, Rect{0, 40, 636, 1040}},
		{Span{0, 0, 3, 3}, Rect{0, 40, 1920, 1040}},
		{Span{0, 0, 2, 2}, Rect{0, 40, 1278, 691}},
	} {
		if got := Place(area, 3, 3, gap, c.s); got != c.want {
			t.Errorf("%v: %v, want %v", c.s, got, c.want)
		}
	}
	// Neighbours never overlap and keep exactly the gap.
	for col := 0; col < 2; col++ {
		a := Place(area, 3, 3, gap, Span{col, 0, 1, 1})
		b := Place(area, 3, 3, gap, Span{col + 1, 0, 1, 1})
		if b.X-(a.X+a.W) != gap {
			t.Errorf("gap between columns %d and %d: %d", col, col+1, b.X-(a.X+a.W))
		}
	}
}

// Two columns match the shell's snapped halves (957, gap 6, 957).
func TestPlaceMatchesSnapHalves(t *testing.T) {
	area := Rect{X: 0, Y: 40, W: 1920, H: 1040}
	l := Place(area, 2, 1, 6, Span{0, 0, 1, 1})
	r := Place(area, 2, 1, 6, Span{1, 0, 1, 1})
	if l != (Rect{0, 40, 957, 1040}) || r != (Rect{963, 40, 957, 1040}) {
		t.Fatalf("halves %v %v", l, r)
	}
}

// Displays placed side by side with other scales: the grid is in logical
// pixels on the display's own area (a 2560x1600 panel at 1.5 is
// 1707x1067 logical, the ultrawide next to it starts at x 1707).
func TestPlaceMixedScales(t *testing.T) {
	laptop := Rect{X: 0, Y: 40, W: 1707, H: 1067 - 40}
	wide := Rect{X: 1707, Y: 40, W: 2560, H: 1080 - 40}
	a := Place(laptop, 3, 3, 6, Span{2, 0, 1, 1})
	if a.X+a.W != 1707 || a.Y != 40 {
		t.Errorf("laptop top right %v must end at the display's edge", a)
	}
	b := Place(wide, 3, 3, 6, Span{0, 0, 1, 3})
	if b.X != 1707 || b.H != 1040 {
		t.Errorf("ultrawide left column %v", b)
	}
	c := Place(wide, 3, 3, 6, Span{0, 0, 3, 3})
	if c != wide {
		t.Errorf("whole ultrawide %v, want %v", c, wide)
	}
}

func TestPlaceNoGapAndClip(t *testing.T) {
	area := Rect{X: 10, Y: 20, W: 900, H: 600}
	if got := Place(area, 3, 3, 0, Span{1, 1, 1, 1}); got != (Rect{310, 220, 300, 200}) {
		t.Errorf("no gap: %v", got)
	}
	// A span past the grid is clipped, never outside the area.
	got := Place(area, 3, 3, 0, Span{2, 2, 5, 5})
	if got != (Rect{610, 420, 300, 200}) {
		t.Errorf("clip: %v", got)
	}
}

func TestSize(t *testing.T) {
	if c, r := Size(Rect{W: 1707, H: 1027}, 3, 3, 4); c != 3 || r != 3 {
		t.Errorf("16:10 laptop %dx%d", c, r)
	}
	if c, r := Size(Rect{W: 2560, H: 1040}, 3, 3, 4); c != 4 || r != 3 {
		t.Errorf("ultrawide %dx%d", c, r)
	}
	if c, r := Size(Rect{W: 1920, H: 1040}, 0, 99, 4); c != MinSize || r != MaxRows {
		t.Errorf("limits %dx%d", c, r)
	}
}

func TestKeypad(t *testing.T) {
	for d, want := range map[int][2]int{7: {0, 0}, 8: {1, 0}, 9: {2, 0}, 4: {0, 1}, 5: {1, 1}, 6: {2, 1}, 1: {0, 2}, 2: {1, 2}, 3: {2, 2}} {
		c, r, ok := Keypad(d)
		if !ok || c != want[0] || r != want[1] {
			t.Errorf("keypad %d: %d,%d %v", d, c, r, ok)
		}
	}
	for _, d := range []int{0, 10, -1} {
		if _, _, ok := Keypad(d); ok {
			t.Errorf("keypad %d accepted", d)
		}
	}
}

// The spans of the request: 7+9 top row, 4+6 middle row, 7+1 left
// column, 1+9 everything, 7+5 the top left 2x2 block.
func TestFromKeys(t *testing.T) {
	for _, c := range []struct {
		a, b int
		want Span
	}{
		{7, 0, Span{0, 0, 1, 1}},
		{5, 0, Span{1, 1, 1, 1}},
		{3, 0, Span{2, 2, 1, 1}},
		{7, 9, Span{0, 0, 3, 1}},
		{4, 6, Span{0, 1, 3, 1}},
		{7, 1, Span{0, 0, 1, 3}},
		{1, 9, Span{0, 0, 3, 3}},
		{7, 5, Span{0, 0, 2, 2}},
		{9, 7, Span{0, 0, 3, 1}},
		{5, 5, Span{1, 1, 1, 1}},
	} {
		got, ok := FromKeys(3, 3, c.a, c.b)
		if !ok || got != c.want {
			t.Errorf("%d+%d: %v, want %v", c.a, c.b, got, c.want)
		}
	}
	if _, ok := FromKeys(3, 3, 0, 0); ok {
		t.Error("0 accepted as a cell")
	}
}

// Other grids: the keypad's columns land on the first, middle and last
// grid columns (the middle two of an even count).
func TestFromKeysOtherGrids(t *testing.T) {
	for _, c := range []struct {
		cols, rows, a, b int
		want             Span
	}{
		{4, 3, 7, 0, Span{0, 0, 1, 1}},
		{4, 3, 8, 0, Span{1, 0, 2, 1}},
		{4, 3, 9, 0, Span{3, 0, 1, 1}},
		{4, 3, 7, 9, Span{0, 0, 4, 1}},
		{4, 3, 8, 9, Span{1, 0, 3, 1}},
		{5, 2, 8, 2, Span{2, 0, 1, 2}},
		{2, 2, 7, 0, Span{0, 0, 1, 1}},
		{2, 2, 5, 0, Span{0, 0, 2, 2}},
		{1, 1, 3, 0, Span{0, 0, 1, 1}},
		{6, 4, 5, 0, Span{2, 1, 2, 2}},
	} {
		got, ok := FromKeys(c.cols, c.rows, c.a, c.b)
		if !ok || got != c.want {
			t.Errorf("%dx%d %d+%d: %v, want %v", c.cols, c.rows, c.a, c.b, got, c.want)
		}
	}
}

func TestWiden(t *testing.T) {
	for _, c := range []struct {
		s     Span
		delta int
		want  Span
	}{
		{Span{0, 0, 1, 1}, 1, Span{0, 0, 2, 1}},  // left third grows right
		{Span{0, 0, 2, 1}, 1, Span{0, 0, 3, 1}},  // to the whole row
		{Span{0, 0, 3, 1}, 1, Span{0, 0, 3, 1}},  // no further
		{Span{2, 0, 1, 1}, 1, Span{1, 0, 2, 1}},  // right third grows left
		{Span{1, 0, 2, 1}, -1, Span{2, 0, 1, 1}}, // and shrinks back to the right
		{Span{1, 1, 1, 1}, 1, Span{1, 1, 2, 1}},  // middle grows right
		{Span{0, 0, 3, 1}, -1, Span{0, 0, 2, 1}}, // full width keeps the left
		{Span{0, 0, 1, 1}, -1, Span{0, 0, 1, 1}}, // never under one
	} {
		if got := Widen(c.s, 3, c.delta); got != c.want {
			t.Errorf("widen %v by %d: %v, want %v", c.s, c.delta, got, c.want)
		}
	}
}

func TestParse(t *testing.T) {
	if s, err := Parse("1,2", 3, 3); err != nil || s != (Span{1, 2, 1, 1}) {
		t.Errorf("1,2: %v %v", s, err)
	}
	if s, err := Parse(" 0, 0, 3, 1 ", 3, 3); err != nil || s != (Span{0, 0, 3, 1}) {
		t.Errorf("0,0,3,1: %v %v", s, err)
	}
	for _, bad := range []string{"", "1", "1,2,3", "a,b", "3,0", "0,0,4,1", "-1,0", "0,0,0,1"} {
		if _, err := Parse(bad, 3, 3); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if s := (Span{1, 0, 2, 3}); s.String() != "1,0,2,3" {
		t.Errorf("string %s", s)
	}
}

func TestAt(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 900, H: 900}
	if s := At(area, 3, 3, 450, 100); s != (Span{1, 0, 1, 1}) {
		t.Errorf("at top middle: %v", s)
	}
	if s := At(area, 3, 3, 5000, -10); s != (Span{2, 0, 1, 1}) {
		t.Errorf("at outside: %v", s)
	}
}

// The sequence: a second digit within the timeout extends, the timeout
// or an end starts over, another window starts over.
func TestSequence(t *testing.T) {
	t0 := time.Unix(1000, 0)
	q := Sequence{Timeout: time.Second}
	if a, b := q.Key("w1", 7, t0); a != 7 || b != 0 {
		t.Fatalf("first: %d %d", a, b)
	}
	if !q.Active(t0.Add(500 * time.Millisecond)) {
		t.Fatal("not active within the timeout")
	}
	if a, b := q.Key("w1", 9, t0.Add(500*time.Millisecond)); a != 7 || b != 9 {
		t.Fatalf("second: %d %d", a, b)
	}
	// Each digit restarts the timeout; a third digit spans from the first.
	if a, b := q.Key("w1", 1, t0.Add(1400*time.Millisecond)); a != 7 || b != 1 {
		t.Fatalf("third: %d %d", a, b)
	}
	if q.Deadline() != t0.Add(2400*time.Millisecond) {
		t.Fatalf("deadline %v", q.Deadline())
	}
	// After the timeout a digit starts a new sequence.
	if q.Active(t0.Add(2500 * time.Millisecond)) {
		t.Fatal("active after the timeout")
	}
	if a, b := q.Key("w1", 3, t0.Add(2500*time.Millisecond)); a != 3 || b != 0 {
		t.Fatalf("after timeout: %d %d", a, b)
	}
	// Super released: ended, the next digit is a new sequence.
	if !q.End() {
		t.Fatal("end of an active sequence")
	}
	if q.End() {
		t.Fatal("ended twice")
	}
	if q.Active(t0.Add(2600 * time.Millisecond)) {
		t.Fatal("active after end")
	}
	if a, b := q.Key("w1", 9, t0.Add(2600*time.Millisecond)); a != 9 || b != 0 {
		t.Fatalf("after end: %d %d", a, b)
	}
	// Another window: new sequence.
	if a, b := q.Key("w2", 8, t0.Add(2700*time.Millisecond)); a != 8 || b != 0 || q.Window() != "w2" {
		t.Fatalf("other window: %d %d %s", a, b, q.Window())
	}
	// Plus or minus keep the hint up; a digit after them starts over.
	q.Touch("w2", t0.Add(2800*time.Millisecond))
	if !q.Active(t0.Add(2900 * time.Millisecond)) {
		t.Fatal("touch did not keep the sequence")
	}
	if a, b := q.Key("w2", 9, t0.Add(2900*time.Millisecond)); a != 9 || b != 0 {
		t.Fatalf("digit after touch: %d %d", a, b)
	}
	var d Sequence
	d.Key("w", 1, t0)
	if !d.Active(t0.Add(DefaultTimeout-time.Millisecond)) || d.Active(t0.Add(DefaultTimeout)) {
		t.Fatal("default timeout")
	}
}
