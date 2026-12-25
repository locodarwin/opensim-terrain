package format

import (
	"context"
	"errors"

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
		out.Heights, err = terrain.Stretch(ctx, w, h, f.Size, f.Size, func(x, y int) float32 { return g.metres(at(x, y), f) })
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

func (g *Grid) metres(v float32, f Fit) float32 {
	if g.Metres {
		return v
	}
	return float32(f.Low + float64(v)*(f.High-f.Low))
}
