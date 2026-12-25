package terrain

import (
	"bytes"
	"math"
	"slices"
	"testing"
)

func lowHigh(m *Map) (float32, float32) { return slices.Min(m.Heights), slices.Max(m.Heights) }

func TestNewHeights(t *testing.T) {
	base := generate(t, params("hills", 256))
	lo, hi := lowHigh(run(t, Process{Kind: "heights", Range: true, Low: -10, High: 90}, base, 1))
	if math.Abs(float64(lo+10)) > 1e-3 || math.Abs(float64(hi-90)) > 1e-3 {
		t.Errorf("stretched to %v to %v", lo, hi)
	}
	up := run(t, Process{Kind: "heights", Raise: 12.5}, base, 1)
	for i, h := range up.Heights {
		if h != base.Heights[i]+12.5 {
			t.Fatalf("raised %v to %v", base.Heights[i], h)
		}
	}
	// Only the part that may change counts.
	half := Process{Kind: "heights", Range: true, Low: 30, High: 40, Open: func(i int) bool { return i < 128*256 }}
	out := run(t, half, base, 1)
	if lo, hi := slices.Min(out.Heights[:128*256]), slices.Max(out.Heights[:128*256]); math.Abs(float64(lo-30)) > 1e-3 || math.Abs(float64(hi-40)) > 1e-3 {
		t.Errorf("the open half goes from %v to %v", lo, hi)
	}
}

// bumpy is how much neighbours differ on average.
func bumpy(m *Map) float64 {
	sum := 0.0
	for y := range m.H {
		for x := 1; x < m.W; x++ {
			sum += math.Abs(float64(m.At(x, y) - m.At(x-1, y)))
		}
	}
	return sum / float64(m.H*(m.W-1))
}

func TestSmoothAndRoughen(t *testing.T) {
	base := generate(t, params("mountains", 512))
	s, r := run(t, Process{Kind: "smooth", Width: 20, Strength: 1}, base, 1), run(t, Process{Kind: "roughen", Width: 20, Height: 8, Seed: 1}, base, 1)
	if a, b, c := bumpy(s), bumpy(base), bumpy(r); !(a < 0.8*b && c > 1.2*b) {
		t.Errorf("smooth %v, before %v, rough %v", a, b, c)
	}
}

func TestEdgesGoIntoTheSea(t *testing.T) {
	flat := New(256, 256)
	for i := range flat.Heights {
		flat.Heights[i] = 60
	}
	m := run(t, Process{Kind: "edges", Width: 60, Depth: 8, Sides: "ns", Strength: 1, Seed: 4}, flat, 1)
	for i := range 256 {
		if a, b := m.At(i, 0), m.At(i, 255); a != 12 || b != 12 {
			t.Fatalf("the edge is at %v and %v", a, b)
		}
		if m.At(i, 128) != 60 {
			t.Fatal("the middle moved")
		}
		if m.At(0, i) < 12 || i > 80 && i < 170 && m.At(0, i) != 60 {
			t.Fatal("an edge that wasn't chosen moved")
		}
	}
	for x := 1; x < 256; x++ { // no cliffs
		for y := 1; y < 256; y++ {
			if d := m.At(x, y) - m.At(x, y-1); max(d, -d) > 6 {
				t.Fatalf("a step of %v at %d, %d", d, x, y)
			}
		}
	}
}

func TestCombine(t *testing.T) {
	a, b := generate(t, params("hills", 256)), generate(t, params("mountains", 256))
	for mode, want := range map[string]func(x, y float64) float64{
		"add":      func(x, y float64) float64 { return x + (y-20)*0.5 },
		"subtract": func(x, y float64) float64 { return x - (y-20)*0.5 },
		"highest":  func(x, y float64) float64 { return (x + max(x, y)) / 2 },
		"lowest":   func(x, y float64) float64 { return (x + min(x, y)) / 2 },
		"blend":    func(x, y float64) float64 { return (x + y) / 2 },
	} {
		for _, step := range []int{1, 4} {
			m := run(t, Process{Kind: "combine", Mode: mode, Strength: 0.5, Level: 20, With: b}, a, step)
			for i, h := range m.Heights {
				j := i/m.W*step*256 + i%m.W*step
				if w := max(MinHeight, want(float64(a.Heights[j]), float64(b.Heights[j]))); math.Abs(float64(h)-w) > 1e-3 {
					t.Fatalf("%s at %d is %v, not %v", mode, i, h, w)
				}
			}
		}
	}
}

func rect(size, x0, y0, x1, y1 int) Area {
	a := make(Area, AreaBytes(size))
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			a[(y*size+x)>>3] |= 1 << ((y*size + x) & 7)
		}
	}
	return a
}

func put(p *Piece, c Point, set func(f *Feature)) Feature {
	f := Feature{Kind: "piece", Points: []Point{c}, Width: float64(p.W), Length: float64(p.H), Scale: 1, Piece: p}
	if set != nil {
		set(&f)
	}
	return f
}

func TestPiecesAreExact(t *testing.T) {
	m := generate(t, params("mountains", 256))
	p, c, err := Cut(t.Context(), m, rect(256, 40, 50, 71, 90))
	if err != nil || p.W != 31 || p.H != 40 || c != (Point{55, 69.5}) {
		t.Fatalf("%v at %v: %v", p, c, err)
	}
	var b bytes.Buffer
	p.Write(&b)
	cut := bytes.Clone(b.Bytes())
	if p, err = ReadPiece(t.Context(), &b); err != nil {
		t.Fatal(err)
	}
	for n := range len(cut) / 50 {
		if _, err := ReadPiece(t.Context(), bytes.NewReader(cut[:n*50])); err == nil {
			t.Fatal("half a piece was read")
		}
	}
	flat := New(256, 256)
	for turn, at := range []func(x, y int) (int, int){
		func(x, y int) (int, int) { return 150 + x, 100 + y },
		func(x, y int) (int, int) { return 150 + y, 100 + 30 - x }, // clockwise: north goes east
		func(x, y int) (int, int) { return 150 + 30 - x, 100 + 39 - y },
		func(x, y int) (int, int) { return 150 + 39 - y, 100 + x },
	} {
		mid := Point{165, 119.5}
		if turn%2 == 1 {
			mid = Point{169.5, 115}
		}
		out := draw(t, put(p, mid, func(f *Feature) { f.Turn = float64(turn * 90) }), flat, 1)
		for y := range 40 {
			for x := range 31 {
				if i, j := at(x, y); out.At(i, j) != m.At(40+x, 50+y) {
					t.Fatalf("turned %d quarters, %d, %d is %v, not %v", turn, x, y, out.At(i, j), m.At(40+x, 50+y))
				}
			}
		}
		n := 0
		for _, h := range out.Heights {
			if h != 0 {
				n++
			}
		}
		if n > 31*40 {
			t.Errorf("%d places changed", n)
		}
	}
	// It meets the ground, is mirrored and scaled.
	hill := New(21, 21)
	for i := range hill.Heights {
		x, y := i%21-10, i/21-10
		hill.Heights[i] = 50 + max(0, 10-float32(math.Hypot(float64(x), float64(y))))
		if x == 5 && y == 0 {
			hill.Heights[i] = 100
		}
	}
	q, err := NewPiece(t.Context(), hill)
	if err != nil {
		t.Fatal(err)
	}
	out := draw(t, put(q, Point{100, 100}, func(f *Feature) { f.Meet, f.Flip, f.Scale, f.Blend = true, true, 2, 4 }), flat, 1)
	if h := out.At(90, 100); math.Abs(float64(h-50)) > 0.5 {
		t.Errorf("the mark is %v high", h)
	}
	if h := out.At(100, 100); math.Abs(float64(h-10)) > 0.5 {
		t.Errorf("the top is at %v", h)
	}
	if h := out.At(80, 80); math.Abs(float64(h)) > 0.5 {
		t.Errorf("the edge is at %v", h)
	}
}

func TestFillLeadsAcross(t *testing.T) {
	m := New(256, 256)
	for i := range m.Heights {
		m.Heights[i] = float32(i % 256)
	}
	want := m.Clone()
	hole := rect(256, 100, 100, 140, 150)
	for i := range m.Heights {
		if hole.Has(i) {
			m.Heights[i] = 500
		}
	}
	out := run(t, Process{Kind: "fill", Open: hole.Has}, m, 1)
	for i, h := range out.Heights {
		if d := h - want.Heights[i]; max(d, -d) > 25 || !hole.Has(i) && d != 0 {
			t.Fatalf("%d, %d is %v", i%256, i/256, h)
		}
	}
	all := run(t, Process{Kind: "fill", Open: func(int) bool { return true }}, m, 4)
	if slices.Max(all.Heights) != 0 {
		t.Error("nothing to go by should give level ground")
	}
}

func TestPlacements(t *testing.T) {
	m := generate(t, params("mountains", 256))
	for _, p := range []Placement{
		{Size: 256, Turn: 1}, {Size: 256, Turn: 2, FlipEW: true}, {Size: 256, Turn: 3, FlipNS: true}, {Size: 256, FlipEW: true},
		{Size: 512, East: 30, North: -50}, {Size: 256, East: 100, North: 5}, {Size: 768}, {Size: 512, Stretch: true},
	} {
		p.From = 256
		if err := p.Check(); err != nil {
			t.Fatal(err)
		}
		out, err := p.Heights(t.Context(), m, -7)
		if err != nil {
			t.Fatal(err)
		}
		if out.W != p.Size {
			t.Fatalf("%+v is %d m", p, out.W)
		}
		a := p.Area(rect(256, 3, 3, 9, 200))
		for _, q := range [][2]int{{0, 0}, {255, 0}, {4, 100}, {200, 31}} {
			to := p.Point(Point{float64(q[0]), float64(q[1])})
			x, y := int(math.Round(to[0])), int(math.Round(to[1]))
			if x < 0 || y < 0 || x >= p.Size || y >= p.Size {
				continue
			}
			if d := out.At(x, y) - m.At(q[0], q[1]); max(d, -d) > 1.5 || !p.Stretch && d != 0 {
				t.Errorf("%+v puts %v at %d, %d, where it is %v and not %v", p, q, x, y, out.At(x, y), m.At(q[0], q[1]))
			}
			if a.Has(y*p.Size+x) != (q[0] == 4) || !p.Old(x, y) {
				t.Errorf("%+v moves areas wrong at %v", p, q)
			}
		}
	}
	// A quarter turn clockwise puts what was north in the east, for sides too.
	p := Placement{From: 256, Size: 256, Turn: 1}
	if to := p.Point(Point{127.5, 255}); to != (Point{255, 127.5}) {
		t.Errorf("north went to %v", to)
	}
	if s := p.Process(Process{Sides: "nw"}).Sides; s != "en" {
		t.Errorf("the sides became %s", s)
	}
	p = Placement{From: 256, Size: 256, FlipEW: true}
	if s := p.Process(Process{Sides: "new"}).Sides; s != "nwe" {
		t.Errorf("the sides became %s", s)
	}
	for _, p := range []Placement{{From: 256, Size: 300}, {From: 256, Size: 512, Turn: 1}, {From: 256, Size: 256, Turn: 5}, {From: 256, Size: 256, East: 0.5}, {From: 256, Size: 256, East: math.NaN()}} {
		if p.Check() == nil {
			t.Errorf("%+v was accepted", p)
		}
	}
}
