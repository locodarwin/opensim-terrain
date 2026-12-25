package format

import (
	"context"
	"errors"
	"math"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// Fit says how to turn a decoded file into a region's terrain.
type Fit struct {
	Size   int  `json:"size"`   // the region's size
	Turn   int  `json:"turn"`   // quarter turns clockwise, seen from above
	FlipEW bool `json:"flipEW"` // after turning
	FlipNS bool `json:"flipNS"`
	// Low and High are the heights that 0 and 1 stand for, if the file's
	// values aren't metres.
	Low  float64 `json:"low"`
	High float64 `json:"high"`
	// Keep leaves one sample per metre and crops or pads. Otherwise the file
	// is stretched to the region.
	Keep  bool    `json:"keep"`
	East  int     `json:"east"` // with Keep, metres to move it from the centre
	North int     `json:"north"`
	Pad   float64 `json:"pad"` // with Keep, the height of ground it doesn't cover
}

// Check reports the first problem with f.
func (f Fit) Check() error {
	if err := terrain.CheckSize(f.Size); err != nil {
		return err
	}
	ok := func(h float64) bool { return h >= -100000 && h <= 100000 }
	if !ok(f.Low) || !ok(f.High) {
		return errors.New("the heights for black and white aren't usable")
	}
	if !(f.Pad >= terrain.MinHeight && f.Pad <= terrain.MaxHeight) {
		return errors.New("the height for new ground is out of range")
	}
	if f.Turn < 0 || f.Turn > 3 || max(f.East, f.North, -f.East, -f.North) > 100000 {
		return errors.New("the turn or position isn't usable")
	}
	return nil
}

// Suggest returns the size of region a grid suits best.
func (g *Grid) Suggest() int {
	n := (max(g.W, g.H) + terrain.SizeStep/2) / terrain.SizeStep * terrain.SizeStep
	return max(terrain.SizeStep, min(terrain.MaxSize, n))
}

// Fit makes a region's terrain from g. It also returns how many heights were
// beyond what OpenSim allows and had to be limited.
func (g *Grid) Fit(ctx context.Context, f Fit) (*terrain.Map, int, error) {
	if err := f.Check(); err != nil {
		return nil, 0, err
	}
	w, h := g.W, g.H
	if f.Turn%2 == 1 {
		w, h = h, w
	}
	// at reads the turned and flipped grid.
	at := func(x, y int) float32 {
		if f.FlipEW {
			x = w - 1 - x
		}
		if f.FlipNS {
			y = h - 1 - y
		}
		switch f.Turn { // y runs north
		case 1:
			x, y = g.W-1-y, x
		case 2:
			x, y = g.W-1-x, g.H-1-y
		case 3:
			x, y = y, g.H-1-x
		}
		return g.Heights[y*g.W+x]
	}
	out := terrain.New(f.Size, f.Size)
	var err error
	if f.Keep {
		x0, y0 := (w-f.Size)/2-f.East, (h-f.Size)/2-f.North
		err = terrain.Parallel(ctx, f.Size, func(y int) {
			row := out.Heights[y*f.Size : (y+1)*f.Size]
			for x := range row {
				if sx, sy := x+x0, y+y0; sx >= 0 && sy >= 0 && sx < w && sy < h {
					row[x] = g.metres(at(sx, sy), f)
				} else {
					row[x] = float32(f.Pad)
				}
			}
		})
	} else {
		out.Heights, err = stretch(ctx, w, h, f.Size, f.Size, func(x, y int) float32 { return g.metres(at(x, y), f) })
	}
	if err != nil {
		return nil, 0, err
	}
	limited := 0
	for i, v := range out.Heights {
		if c := max(terrain.MinHeight, min(terrain.MaxHeight, v)); c != v {
			out.Heights[i] = c
			limited++
		}
	}
	return out, limited, nil
}

// stretch resamples a w by h grid, read through at, to toW by toH.
func stretch(ctx context.Context, w, h, toW, toH int, at func(x, y int) float32) ([]float32, error) {
	return resample(ctx, w, weights(w, toW), weights(h, toH), h, at)
}

// resample mixes a grid of w by h samples into one for each pair of taps.
func resample(ctx context.Context, w int, across, up []tap, h int, at func(x, y int) float32) ([]float32, error) {
	toW, toH := len(across), len(up)
	// First across each row, then up each column.
	wide, out := make([]float32, toW*h), make([]float32, toW*toH)
	err := terrain.Parallel(ctx, h, func(y int) {
		line := make([]float32, w)
		for x := range line {
			line[x] = at(x, y)
		}
		for x := range toW {
			wide[y*toW+x] = across[x].of(func(i int) float32 { return line[i] })
		}
	})
	if err != nil {
		return nil, err
	}
	return out, terrain.Parallel(ctx, toH, func(y int) {
		for x := range toW {
			out[y*toW+x] = up[y].of(func(i int) float32 { return wide[i*toW+x] })
		}
	})
}

func (g *Grid) metres(v float32, f Fit) float32 {
	if g.Metres {
		return v
	}
	return float32(f.Low + float64(v)*(f.High-f.Low))
}

// tap is how one output sample is mixed from input samples.
type tap struct {
	from  int
	parts []float32
	bound int // for enlarging: the sample just before, so the result can stay between its neighbours
}

func (t tap) of(at func(i int) float32) float32 {
	if len(t.parts) == 1 {
		return at(t.from)
	}
	var sum float32
	for i, p := range t.parts {
		sum += p * at(t.from+i)
	}
	if t.bound >= 0 {
		a, b := at(t.bound), at(t.bound+1)
		sum = max(min(a, b), min(max(a, b), sum))
	}
	return sum
}

// weights works out how n samples become size of them, with both ends lined
// up. Enlarging draws a smooth curve through the samples; shrinking averages.
func weights(n, size int) []tap {
	return spread(n, size, 0, float64(n-1)/float64(size-1))
}

// spread works out how to take size samples from n, the first at start and
// then every scale.
func spread(n, size int, start, scale float64) []tap {
	taps := make([]tap, size)
	for i := range taps {
		at := max(0, min(float64(n-1), start+float64(i)*scale))
		if scale == 1 && at == math.Trunc(at) {
			taps[i] = tap{from: int(at), parts: []float32{1}, bound: -1}
			continue
		}
		var from, to int
		var weight func(j int) float64
		bound := -1
		if scale <= 1 {
			bound = min(n-2, int(at))
			from, to = bound-1, bound+2
			weight = func(j int) float64 { // Catmull-Rom
				d := math.Abs(at - float64(j))
				if d < 1 {
					return 1.5*d*d*d - 2.5*d*d + 1
				}
				return max(0, 2-d) * max(0, 2-d) * (1 - d) / 2
			}
		} else {
			from, to = int(math.Ceil(at-scale)), int(math.Floor(at+scale))
			weight = func(j int) float64 { return max(1e-9, 1-math.Abs(at-float64(j))/scale) }
		}
		from, to = max(0, from), min(n-1, to)
		parts, sum := make([]float32, to-from+1), 0.0
		for j := range parts {
			sum += weight(from + j)
		}
		for j := range parts {
			parts[j] = float32(weight(from+j) / sum)
		}
		taps[i] = tap{from, parts, bound}
	}
	return taps
}
