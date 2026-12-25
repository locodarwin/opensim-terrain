package terrain

import (
	"context"
	"errors"
	"math"
	"strings"
)

// Placement moves everything on a map to another place: turned or mirrored, or
// onto a map of another size.
type Placement struct {
	From, Size  int     // the size of the map before and after
	Turn        int     // quarter turns clockwise
	FlipEW      bool    // after turning
	FlipNS      bool    //
	Stretch     bool    // fit the old map to the new size, instead of keeping its scale
	East, North float64 // otherwise, how far from the middle of the new map it goes
}

// Check reports the first problem with p.
func (p Placement) Check() error {
	if err := CheckSize(p.Size); err != nil {
		return err
	}
	if p.Turn < 0 || p.Turn > 3 || !(math.Abs(p.East) <= MaxSize && math.Abs(p.North) <= MaxSize) || p.East != math.Trunc(p.East) || p.North != math.Trunc(p.North) {
		return errors.New("the turn or position isn't usable")
	}
	if p.Size != p.From && (p.Turn != 0 || p.FlipEW || p.FlipNS) {
		return errors.New("turn the map and change its size one at a time")
	}
	return nil
}

func (p Placement) scale() float64 {
	if p.Stretch {
		return float64(p.Size-1) / float64(p.From-1)
	}
	return 1
}

// Point is where a place on the old map goes.
func (p Placement) Point(q Point) Point {
	c := float64(p.From-1) / 2
	x, y := q[0]-c, q[1]-c
	for range p.Turn {
		x, y = y, -x
	}
	if p.FlipEW {
		x = -x
	}
	if p.FlipNS {
		y = -y
	}
	k, d := p.scale(), float64(p.Size-1)/2
	if p.Stretch {
		return Point{x*k + d, y*k + d}
	}
	return Point{x + d + p.East, y + d + p.North}
}

// back is the place on the old map, which may be outside it, that a height on
// the new one comes from. It is only for placements that don't stretch.
func (p Placement) back(x, y int) (int, int) {
	if p.FlipEW {
		x = p.Size - 1 - x
	}
	if p.FlipNS {
		y = p.Size - 1 - y
	}
	n := p.Size
	switch p.Turn {
	case 1:
		x, y = n-1-y, x
	case 2:
		x, y = n-1-x, n-1-y
	case 3:
		x, y = y, n-1-x
	}
	move := (p.From - p.Size) / 2
	return x + move - int(p.East), y + move - int(p.North)
}

// Old says whether a place on the new map was on the old one.
func (p Placement) Old(x, y int) bool {
	x, y = p.back(x, y)
	return p.Stretch || x >= 0 && y >= 0 && x < p.From && y < p.From
}

// Process turns the settings that name a side.
func (p Placement) Process(q Process) Process {
	const around = "nesw"
	turn := func(sides string) (out string) {
		for _, s := range sides {
			i := strings.IndexRune(around, s) + p.Turn
			if p.FlipEW && i%2 == 1 || p.FlipNS && i%2 == 0 {
				i += 2
			}
			out += around[i%4 : i%4+1]
		}
		return out
	}
	q.Sides, q.Hold = turn(q.Sides), turn(q.Hold)
	return q
}

// Heights moves heights. New ground is at pad.
func (p Placement) Heights(ctx context.Context, m *Map, pad float32) (*Map, error) {
	if p.Stretch {
		h, err := Stretch(ctx, m.W, m.H, p.Size, p.Size, m.At)
		return &Map{p.Size, p.Size, h}, err
	}
	out := New(p.Size, p.Size)
	return out, out.eachRow(ctx, func(y int, row []float32) {
		for x := range row {
			if i, j := p.back(x, y); i >= 0 && j >= 0 && i < m.W && j < m.H {
				row[x] = m.At(i, j)
			} else {
				row[x] = pad
			}
		}
	})
}

// Area moves an area. New ground is in it if the nearest old ground was.
func (p Placement) Area(a Area) Area {
	out := make(Area, AreaBytes(p.Size))
	k := 1 / p.scale()
	Parallel(context.Background(), p.Size, func(y int) { // rows are whole bytes
		for x := range p.Size {
			i, j := int(math.Round(float64(x)*k)), int(math.Round(float64(y)*k))
			if !p.Stretch {
				i, j = p.back(x, y)
			}
			if a.Has(max(0, min(p.From-1, j))*p.From + max(0, min(p.From-1, i))) {
				at := y*p.Size + x
				out[at>>3] |= 1 << (at & 7)
			}
		}
	})
	return out
}

// Feature moves something drawn, keeping its settings within their limits.
func (p Placement) Feature(f Feature) Feature {
	points := make([]Point, len(f.Points))
	for i, q := range f.Points {
		points[i] = p.Point(q)
	}
	f.Points = points
	f.Turn += float64(90 * p.Turn)
	if p.FlipEW {
		f.Turn = -f.Turn
	}
	if p.FlipNS {
		f.Turn = 180 - f.Turn
	}
	f.Turn = math.Remainder(f.Turn, 360)
	if p.FlipEW != p.FlipNS && (f.Kind == "cliff" || f.Kind == "piece") {
		f.Flip = !f.Flip
	}
	if k := p.scale(); k != 1 {
		limit := features[f.Kind]
		fit := func(v float64, l limits) float64 {
			if l.high == 0 {
				return v
			}
			return max(l.low, min(l.high, v*k))
		}
		f.Blend = fit(f.Blend, limit.blend)
		if f.Kind == "piece" {
			f.Scale = max(0.1, min(10, f.Scale*k))
		} else {
			f.Width, f.Length = fit(f.Width, limit.width), fit(f.Length, limit.length)
		}
	}
	return f
}
