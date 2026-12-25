package terrain

import (
	"context"
	"math"
	"slices"
)

// Finding is something about a map that may look or work badly in-world.
type Finding struct {
	Kind   string  `json:"kind"` // limit, spike, cliff or edge
	Count  int     `json:"count"`
	Most   float64 `json:"most"`             // metres: how high the worst one is
	Side   string  `json:"side,omitempty"`   // edge: n, e, s or w
	Places []Point `json:"places,omitempty"` // the worst few, apart from each other
}

const (
	spike    = 5   // metres that a few places stand out from all that is around them
	cliff    = 10  // metres between two places next to each other
	edgeWall = 5   // metres of land above the water at the map's edge
	apart    = 24  // metres between the places a finding lists
	listed   = 5   // how many places a finding lists
	perRow   = 200 // the most places looked at for the list, for each row
)

type spot struct {
	x, y int
	most float32
}

// Survey looks for what may be wrong with a map before it goes to a region.
func (m *Map) Survey(ctx context.Context, water float64) ([]Finding, error) {
	out := []Finding{}
	for _, look := range []struct {
		kind string
		at   func(x, y int) float32
	}{
		{"limit", m.limit}, {"spike", m.spike}, {"cliff", m.cliff},
	} {
		rows, counts := make([][]spot, m.H), make([]int, m.H)
		err := Parallel(ctx, m.H, func(y int) {
			for x := range m.W {
				if v := look.at(x, y); v > 0 {
					if counts[y]++; counts[y] <= perRow {
						rows[y] = append(rows[y], spot{x, y, v})
					}
				}
			}
		})
		if err != nil {
			return nil, err
		}
		f := Finding{Kind: look.kind}
		for _, n := range counts {
			f.Count += n
		}
		if f.Count > 0 {
			f.Most, f.Places = worst(slices.Concat(rows...))
			out = append(out, f)
		}
	}
	for _, side := range []string{"n", "e", "s", "w"} {
		n := m.W
		if side == "e" || side == "w" {
			n = m.H
		}
		spots := []spot{}
		for i := range n {
			x, y := m.onEdge(side, i, 0)
			if d := m.At(x, y) - float32(water); d >= edgeWall {
				spots = append(spots, spot{x, y, d})
			}
		}
		if len(spots) > 0 {
			f := Finding{Kind: "edge", Side: side, Count: len(spots)}
			f.Most, f.Places = worst(spots)
			f.Places = f.Places[:1]
			out = append(out, f)
		}
	}
	return out, nil
}

// worst picks the places that stand out most, leaving out those close to one
// that was picked.
func worst(spots []spot) (most float64, places []Point) {
	slices.SortStableFunc(spots, func(a, b spot) int {
		if a.most > b.most {
			return -1
		} else if a.most < b.most {
			return 1
		}
		return 0
	})
	for _, s := range spots {
		p := Point{float64(s.x), float64(s.y)}
		if slices.ContainsFunc(places, func(q Point) bool { return math.Hypot(p[0]-q[0], p[1]-q[1]) < apart }) {
			continue
		}
		if places = append(places, p); len(places) == listed {
			break
		}
	}
	return float64(spots[0].most), places
}

// limit finds ground that is as high or low as OpenSim lets it be, where it may
// have been cut off flat.
func (m *Map) limit(x, y int) float32 {
	if h := m.At(x, y); h <= MinHeight || h >= MaxHeight {
		return max(h, -h)
	}
	return 0
}

// spike finds up to three places across that stand out from everything in the
// ring around them.
func (m *Map) spike(x, y int) float32 {
	h, lo, hi := m.At(x, y), float32(math.Inf(1)), float32(math.Inf(-1))
	for d := -2; d <= 2; d++ {
		for _, p := range [4][2]int{{d, -2}, {d, 2}, {-2, d}, {2, d}} {
			i, j := x+p[0], y+p[1]
			if i < 0 || j < 0 || i >= m.W || j >= m.H {
				continue
			}
			v := m.At(i, j)
			lo, hi = min(lo, v), max(hi, v)
			if lo-h < spike && h-hi < spike {
				return 0
			}
		}
	}
	// Natural peaks slope down to the ring; a spike is out on its own.
	return max(lo-h, h-hi)
}

// cliff finds drops that are close to upright.
func (m *Map) cliff(x, y int) float32 {
	h, d := m.At(x, y), float32(0)
	if x+1 < m.W {
		v := h - m.At(x+1, y)
		d = max(d, v, -v)
	}
	if y+1 < m.H {
		v := h - m.At(x, y+1)
		d = max(d, v, -v)
	}
	if d < cliff {
		return 0
	}
	return d
}
