package terrain

import (
	"context"
	"errors"
	"math"
)

// Part copies a rectangle out of a map. x and y are its south-west corner.
func (m *Map) Part(x, y, w, h int) *Map {
	out := New(w, h)
	for j := range h {
		copy(out.Heights[j*w:(j+1)*w], m.Heights[(y+j)*m.W+x:])
	}
	return out
}

// Put copies all of p into m with its south-west corner at x and y.
func (m *Map) Put(x, y int, p *Map) {
	for j := range p.H {
		copy(m.Heights[(y+j)*m.W+x:], p.Heights[j*p.W:(j+1)*p.W])
	}
}

// onEdge is the place i metres along a side, from its west or south end, and in
// metres away from it.
func (m *Map) onEdge(side string, i, in int) (x, y int) {
	switch side {
	case "n":
		return i, m.H - 1 - in
	case "s":
		return i, in
	case "e":
		return m.W - 1 - in, i
	}
	return in, i
}

var opposite = map[string]string{"n": "s", "s": "n", "e": "w", "w": "e"}

// Beside gives the heights along the near edge of a neighbour, for each place
// along one side of a map of some size. shift is how many metres further along
// the neighbour starts. Where there is no neighbour the heights are NaN.
func Beside(size int, side string, neighbour *Map, shift int) (*Map, error) {
	out, some := New(size, 1), false
	for i := range out.Heights {
		out.Heights[i] = float32(math.NaN())
		if at := i - shift; at >= 0 && at < neighbour.W {
			x, y := neighbour.onEdge(opposite[side], at, 0)
			out.Heights[i], some = neighbour.At(x, y), true
		}
	}
	if !some {
		return nil, errors.New("the two maps don't touch there")
	}
	return out, nil
}

// join brings one edge of the map to the heights next to it. The change fades
// out over Width metres, and gets smoother on the way, so what is different
// from place to place along the edge doesn't run inland in streaks.
func (p Process) join(ctx context.Context, base, m *Map, step int) error {
	n := base.W
	if p.Edge == nil || p.Edge.W != n {
		return errors.New("the neighbour's edge is missing")
	}
	first, last := -1, -1
	off := make([]float64, n)
	for i, h := range p.Edge.Heights {
		if h != h {
			continue
		}
		if first < 0 {
			first = i
		}
		last = i
		x, y := base.onEdge(p.Sides, i, 0)
		off[i] = float64(h) - float64(base.At(x, y))
	}
	if first < 0 {
		return errors.New("the neighbour's edge is missing")
	}
	fade := func(d float64) float64 { return 1 - smoothstep(0, p.Width, d) }
	for i := range n { // past the neighbour's ends
		if i < first {
			off[i] = off[first] * fade(float64(first-i))
		} else if i > last {
			off[i] = off[last] * fade(float64(i-last))
		}
	}
	sums := make([]float64, n+1)
	for i, v := range off {
		sums[i+1] = sums[i] + v
	}
	mean := func(i, r int) float64 {
		a, b := max(0, i-r), min(n, i+r+1)
		return (sums[b] - sums[a]) / float64(b-a)
	}
	size := float64(n - 1)
	return m.eachRow(ctx, func(j int, row []float32) {
		y := float64(j * step)
		for i := range row {
			x := float64(i * step)
			d, along := x, j*step
			switch p.Sides {
			case "e":
				d = size - x
			case "s":
				d, along = y, i*step
			case "n":
				d, along = size-y, i*step
			}
			w := fade(d)
			if w <= 0 {
				continue
			}
			// Edges that already match their own neighbours stay.
			for _, side := range p.Hold {
				away := map[rune]float64{'n': size - y, 's': y, 'e': size - x, 'w': x}[side]
				w *= smoothstep(0, p.Width/2, away)
			}
			r := d * 0.6
			k := math.Floor(r)
			row[i] += float32(w * lerp(mean(along, int(k)), mean(along, int(k)+1), r-k))
		}
	})
}
