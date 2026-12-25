package terrain

import (
	"context"
	"math"
	"math/rand/v2"
	"testing"
)

func TestMergeFadesInFromTheEdge(t *testing.T) {
	const n = 96
	r := rand.New(rand.NewPCG(4, 2))
	closed := make([]bool, n*n)
	for range 12 {
		closed[r.IntN(n*n)] = true
	}
	for y := range n { // and a strip along the west
		closed[y*n], closed[y*n+1] = true, true
	}
	base, next := New(n, n), New(n, n)
	for i := range next.Heights {
		base.Heights[i], next.Heights[i] = 10.1, 20.1
	}
	if err := Merge(context.Background(), base, next, 1, 15, func(i int) bool { return !closed[i] }); err != nil {
		t.Fatal(err)
	}
	for i := range next.Heights {
		d := math.Inf(1)
		for j, c := range closed {
			if c {
				d = min(d, math.Hypot(float64(i%n-j%n), float64(i/n-j/n)))
			}
		}
		want := 10.1 + 10*smoothstep(0, 15, d)
		if closed[i] && next.Heights[i] != 10.1 || math.Abs(float64(next.Heights[i])-want) > 1e-4 {
			t.Fatalf("at %d, %d: %v, not %v", i%n, i/n, next.Heights[i], want)
		}
	}
}

func TestMergeWithNothingClosed(t *testing.T) {
	base, next := New(256, 256), New(256, 256)
	next.Heights[0], next.Heights[9999] = 5, 6
	if err := Merge(context.Background(), base, next, 1, 100, func(int) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if next.Heights[0] != 5 || next.Heights[9999] != 6 {
		t.Error("open ground changed")
	}
}

func TestCurve(t *testing.T) {
	straight := curve([]float64{0.2, 0.4, 0.6, 0.8})
	bent := curve([]float64{0.05, 0.05, 0.3, 0.9})
	last := 0.0
	for i := range 1001 {
		v := float64(i) / 1000
		if math.Abs(straight(v)-v) > 1e-9 {
			t.Fatalf("a straight curve gives %v for %v", straight(v), v)
		}
		b := bent(v)
		if b < last-1e-12 || b > 1 {
			t.Fatalf("the curve falls at %v", v)
		}
		last = b
	}
	if math.Abs(bent(0.6)-0.3) > 1e-9 || bent(0) != 0 || math.Abs(bent(1)-1) > 1e-9 {
		t.Error("the curve misses its points")
	}
}

func TestSlidingShowsTheSameLand(t *testing.T) {
	p := Params{Kind: "hills", Size: 512, Seed: 9, Min: 0, Max: 100, Feature: 200, Roughness: 0.5, Step: 1}
	a, err := Generate(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	p.East, p.North = 100, -60
	b, err := Generate(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	// The heights are stretched to the range again, so compare the shape: the
	// two are the same up to a scale and an offset.
	x1, y1 := a.At(150, 200), a.At(300, 90)
	x2, y2 := b.At(50, 260), b.At(200, 150)
	scale := (y2 - x2) / (y1 - x1)
	for _, q := range [][2]int{{400, 100}, {250, 250}, {111, 333}} {
		want := x2 + (a.At(q[0], q[1])-x1)*scale
		if got := b.At(q[0]-100, q[1]+60); math.Abs(float64(got-want)) > 0.01 {
			t.Errorf("at %v: %v, not %v", q, got, want)
		}
	}
}
