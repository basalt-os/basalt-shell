// Package wingrid is the window grid of the shell: the work area of a
// display divided into columns and rows (3x3 by default), the keypad keys
// that name its cells, spans of several cells, and the short key sequence
// that builds a span (Super+7 then 9: the top row). Pure functions and a
// small state machine with an injected clock, so all of it is unit
// tested; the daemon (internal/shell/grid.go) places the windows.
package wingrid

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Rect is a rectangle in global layout coordinates (logical pixels).
type Rect struct {
	X, Y, W, H int
}

// Span is a block of cells: its first column and row (0 is the left
// column and the top row) and how many columns and rows it covers.
type Span struct {
	Col  int `json:"col"`
	Row  int `json:"row"`
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

// Limits of the grid size (the Settings sliders use the same).
const (
	MinSize = 1
	MaxCols = 8
	MaxRows = 4
	// WideRatio: a display at least this many times wider than tall is
	// "wide" (an ultrawide 2560x1080 is 2.37; 16:9 is 1.78) and uses the
	// wide column count.
	WideRatio = 2.0
)

// Size is the grid of a display: the wide column count on displays at
// least WideRatio wider than tall, else the normal one. Values are kept
// inside the limits.
func Size(area Rect, cols, rows, wideCols int) (int, int) {
	c := cols
	if area.H > 0 && float64(area.W)/float64(area.H) >= WideRatio {
		c = wideCols
	}
	return clamp(c, MinSize, MaxCols), clamp(rows, MinSize, MaxRows)
}

// edge is where cell i of n starts along a length of total pixels with
// gap pixels between cells: cells share total+gap evenly (as the snapped
// halves do: two halves of 1920 with a 6 gap are 957, 6, 957), so the
// gap is only between cells and the outer edges touch the area's edges.
func edge(i, n, total, gap int) int {
	return i * (total + gap) / n
}

// Place is the rectangle of a span on an area divided into cols x rows
// cells with gap pixels between them. The span is clipped to the grid.
func Place(area Rect, cols, rows, gap int, s Span) Rect {
	cols, rows = max(cols, 1), max(rows, 1)
	gap = max(gap, 0)
	s = s.Clip(cols, rows)
	x0 := area.X + edge(s.Col, cols, area.W, gap)
	x1 := area.X + edge(s.Col+s.Cols, cols, area.W, gap) - gap
	y0 := area.Y + edge(s.Row, rows, area.H, gap)
	y1 := area.Y + edge(s.Row+s.Rows, rows, area.H, gap) - gap
	return Rect{X: x0, Y: y0, W: max(x1-x0, 1), H: max(y1-y0, 1)}
}

// Clip keeps a span inside a cols x rows grid, at least one cell.
func (s Span) Clip(cols, rows int) Span {
	s.Col = clamp(s.Col, 0, cols-1)
	s.Row = clamp(s.Row, 0, rows-1)
	s.Cols = clamp(s.Cols, 1, cols-s.Col)
	s.Rows = clamp(s.Rows, 1, rows-s.Row)
	return s
}

// String is the span as "col,row,cols,rows" (the cells argument of
// window.set_state).
func (s Span) String() string {
	return fmt.Sprintf("%d,%d,%d,%d", s.Col, s.Row, s.Cols, s.Rows)
}

// Parse reads "col,row" or "col,row,cols,rows" (cols and rows default
// to 1) and checks it against a cols x rows grid.
func Parse(v string, cols, rows int) (Span, error) {
	parts := strings.Split(strings.TrimSpace(v), ",")
	if len(parts) != 2 && len(parts) != 4 {
		return Span{}, errors.New(`cells must be "column,row" or "column,row,width,height"`)
	}
	n := make([]int, 4)
	n[2], n[3] = 1, 1
	for i, p := range parts {
		x, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return Span{}, fmt.Errorf("cells: %q is not a number", p)
		}
		n[i] = x
	}
	s := Span{Col: n[0], Row: n[1], Cols: n[2], Rows: n[3]}
	if s.Col < 0 || s.Row < 0 || s.Cols < 1 || s.Rows < 1 || s.Col+s.Cols > cols || s.Row+s.Rows > rows {
		return Span{}, fmt.Errorf("cells %s are outside the %dx%d grid", s, cols, rows)
	}
	return s, nil
}

// Keypad is the position of a keypad digit on the keypad's own 3x3
// layout: 7 8 9 the top row, 4 5 6 the middle, 1 2 3 the bottom. ok is
// false for anything else (0 is not a cell).
func Keypad(digit int) (col, row int, ok bool) {
	if digit < 1 || digit > 9 {
		return 0, 0, false
	}
	return (digit - 1) % 3, 2 - (digit-1)/3, true
}

// band maps a keypad column (or row) 0, 1 or 2 to the grid's columns (or
// rows) when the grid is not 3 wide: 0 is the first, 2 the last, 1 the
// middle one (the middle two when the count is even, so a 4 column
// grid's middle key is the centered half).
func band(k, n int) (from, to int) {
	switch {
	case n <= 1:
		return 0, 0
	case k == 0:
		return 0, 0
	case k == 2:
		return n - 1, n - 1
	case n%2 == 1:
		return n / 2, n / 2
	default:
		return n/2 - 1, n / 2
	}
}

// FromKeys is the span covering keypad digits a and b (b == 0: a alone)
// on a cols x rows grid.
func FromKeys(cols, rows, a, b int) (Span, bool) {
	ac, ar, ok := Keypad(a)
	if !ok {
		return Span{}, false
	}
	bc, br := ac, ar
	if b != 0 {
		if bc, br, ok = Keypad(b); !ok {
			return Span{}, false
		}
	}
	c0, c1 := band(min(ac, bc), cols)
	if _, x := band(max(ac, bc), cols); x > c1 {
		c1 = x
	}
	r0, r1 := band(min(ar, br), rows)
	if _, y := band(max(ar, br), rows); y > r1 {
		r1 = y
	}
	return Span{Col: c0, Row: r0, Cols: c1 - c0 + 1, Rows: r1 - r0 + 1}, true
}

// Widen changes a span's width by one column (delta +1 or -1). A span
// touching only the right edge grows and shrinks on its left side, any
// other on its right, so a window keeps the screen edge it is against.
// It never goes under one column or past the grid.
func Widen(s Span, cols, delta int) Span {
	s.Col = clamp(s.Col, 0, cols-1)
	s.Cols = clamp(s.Cols, 1, cols-s.Col)
	touchRight := s.Col+s.Cols == cols
	onlyRight := touchRight && s.Col > 0
	switch {
	case delta > 0 && s.Cols < cols:
		if touchRight {
			s.Col--
		}
		s.Cols++
	case delta < 0 && s.Cols > 1:
		if onlyRight {
			s.Col++
		}
		s.Cols--
	}
	return s
}

// At is the cell under a point of the area (the window's center), for a
// window not yet in the grid that is widened.
func At(area Rect, cols, rows, x, y int) Span {
	c, r := 0, 0
	if area.W > 0 {
		c = clamp((x-area.X)*cols/area.W, 0, cols-1)
	}
	if area.H > 0 {
		r = clamp((y-area.Y)*rows/area.H, 0, rows-1)
	}
	return Span{Col: c, Row: r, Cols: 1, Rows: 1}
}

func clamp(v, lo, hi int) int {
	if hi < lo {
		hi = lo
	}
	return min(max(v, lo), hi)
}

// DefaultTimeout is how long a sequence waits for the next digit after
// the last one. Releasing Super ends it sooner where the compositor
// reports the release (sway); niri has only this timeout.
const DefaultTimeout = 1200 * time.Millisecond

// Sequence is the keypad sequence: the first digit places the window in
// a cell, a digit pressed within the timeout (Super still held) extends
// it to the rectangle covering the first digit's cell and this one. It
// ends on Super's release, Escape, another window, or the timeout.
type Sequence struct {
	Timeout time.Duration
	active  bool
	window  string
	anchor  int
	last    time.Time
}

// Key records a digit for a window at now and returns the keypad digits
// that make the span: (anchor, 0) for a new sequence, (anchor, digit)
// for one that goes on. A digit for another window, or after the
// timeout, starts a new sequence.
func (q *Sequence) Key(window string, digit int, now time.Time) (a, b int) {
	if q.Active(now) && q.window == window && q.anchor != 0 {
		q.last = now
		return q.anchor, digit
	}
	q.active, q.window, q.anchor, q.last = true, window, digit, now
	return digit, 0
}

// Touch keeps a sequence going for a window without a digit (Super and
// the keypad's plus or minus): the hint stays up, and the next digit
// starts a new span.
func (q *Sequence) Touch(window string, now time.Time) {
	q.active, q.window, q.anchor, q.last = true, window, 0, now
}

// Active reports whether a sequence is going on at now (started and
// neither ended nor timed out).
func (q *Sequence) Active(now time.Time) bool {
	return q.active && now.Sub(q.last) < q.timeout()
}

// Deadline is when the sequence ends by itself.
func (q *Sequence) Deadline() time.Time { return q.last.Add(q.timeout()) }

// Window is the window of the sequence.
func (q *Sequence) Window() string { return q.window }

// End ends the sequence; it reports whether one was going on.
func (q *Sequence) End() bool {
	was := q.active
	q.active, q.window, q.anchor = false, "", 0
	return was
}

func (q *Sequence) timeout() time.Duration {
	if q.Timeout > 0 {
		return q.Timeout
	}
	return DefaultTimeout
}
