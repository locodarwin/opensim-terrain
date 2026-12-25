package format

import (
	"context"
	"errors"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// maxStamp is the most samples along a stamp's side.
const maxStamp = 1024

// Stamp turns a decoded file into a square to press into the ground: how far
// each point moves, as a share of height, which is in metres. Heights are
// measured from the edge of the piece, and in a picture black leaves the
// ground alone.
func (g *Grid) Stamp(ctx context.Context) (values []float32, side int, height float64, err error) {
	longest := max(g.W, g.H)
	side = min(maxStamp, longest)
	w, h := max(2, g.W*side/longest), max(2, g.H*side/longest)
	piece, err := terrain.Stretch(ctx, g.W, g.H, w, h, func(x, y int) float32 { return g.Heights[y*g.W+x] })
	if err != nil {
		return nil, 0, 0, err
	}
	height = 30
	base, scale := float32(0), float32(1)
	if g.Metres {
		var edge float64
		for x := range w {
			edge += float64(piece[x]) + float64(piece[(h-1)*w+x])
		}
		for y := range h {
			edge += float64(piece[y*w]) + float64(piece[y*w+w-1])
		}
		base = float32(edge / float64(2*(w+h)))
	}
	low, high := float32(0), float32(0)
	for _, v := range piece {
		low, high = min(low, v-base), max(high, v-base)
	}
	if high-low < 0.01 {
		return nil, 0, 0, errors.New("there is nothing to stamp: it is flat")
	}
	if g.Metres {
		if high-low > 5000 {
			return nil, 0, 0, errors.New("the heights in this file are too far apart for a stamp")
		}
		height, scale = float64(high-low), high-low
	}
	values = make([]float32, side*side)
	x0, y0 := (side-w)/2, (side-h)/2
	for y := range h {
		for x := range w {
			values[(y+y0)*side+x+x0] = (piece[y*w+x] - base) / scale
		}
	}
	return values, side, height, nil
}
