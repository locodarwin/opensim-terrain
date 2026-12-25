package terrain

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
)

// Kinds lists the generators.
var Kinds = []string{"flat", "hills", "mountains", "island", "archipelago", "coast", "lagoon", "sketch",
	"volcano", "canyons", "mesas", "dunes", "valley"}

// Params describes a generated map. The same Params always give the same map.
type Params struct {
	Kind      string  `json:"kind"`
	Size      int     `json:"size"`
	Seed      uint64  `json:"seed"`
	Min       float64 `json:"min"` // the lowest height, in metres; flat uses only this
	Max       float64 `json:"max"`
	Feature   float64 `json:"feature"`   // distance between large features, in metres
	Roughness float64 `json:"roughness"` // 0 is smooth, 1 is rugged
	// East and North move the window that the map looks through, in metres.
	East  float64 `json:"east,omitempty"`
	North float64 `json:"north,omitempty"`
	// Curve reshapes the heights: how far up the ground at a fifth, two fifths
	// and so on of the way from Min to Max ends up, from 0 to 1. Empty changes
	// nothing.
	Curve []float64 `json:"curve,omitempty"`
	// Settings that only some kinds use. Zero values are left out, and mean a
	// usual one.
	Shore  float64 `json:"shore,omitempty"`  // coastal kinds: the height of the waterline
	Count  int     `json:"count,omitempty"`  // archipelago: how many islands
	Sides  string  `json:"sides,omitempty"`  // coast: the sides with land, some of "nesw"
	Angle  float64 `json:"angle,omitempty"`  // dunes and valley: where they run to, in degrees from north
	Sketch string  `json:"sketch,omitempty"` // sketch: what goes where, see readSketch
	// Step samples every Step metres for a quick preview. 1 is the full map.
	Step int `json:"-"`
}

// Check reports the first problem with p.
func (p Params) Check() error {
	if err := CheckSize(p.Size); err != nil {
		return err
	}
	if !slices.Contains(Kinds, p.Kind) {
		return fmt.Errorf("unknown kind of terrain %q", p.Kind)
	}
	// Written so that NaN fails too.
	if !(p.Min >= MinHeight && p.Max <= MaxHeight && p.Min <= p.Max) {
		return fmt.Errorf("heights must be from %d to %d, lowest first", MinHeight, MaxHeight)
	}
	if !(p.Feature >= 16 && p.Feature <= 8192) {
		return errors.New("feature size must be from 16 to 8192")
	}
	if !(p.Roughness >= 0 && p.Roughness <= 1) {
		return errors.New("roughness must be from 0 to 1")
	}
	if !(math.Abs(p.East) <= 1e6 && math.Abs(p.North) <= 1e6) {
		return errors.New("the map can be moved up to 1000 km")
	}
	if err := p.checkOptions(); err != nil {
		return err
	}
	if n := len(p.Curve); n != 0 && n != CurvePoints {
		return fmt.Errorf("a height curve needs %d points", CurvePoints)
	}
	last := 0.0
	for _, v := range p.Curve {
		if !(v >= last && v <= 1) {
			return errors.New("a height curve has to rise from 0 to 1")
		}
		last = v
	}
	if p.Step < 1 || p.Step > 16 || p.Step&(p.Step-1) != 0 {
		return errors.New("step must be 1, 2, 4, 8 or 16")
	}
	return nil
}

// Generate makes the map p describes. A preview has Size/Step heights a side.
func Generate(ctx context.Context, p Params) (*Map, error) {
	if err := p.Check(); err != nil {
		return nil, err
	}
	m := New(p.Size/p.Step, p.Size/p.Step)
	shape := p.shape()
	if shape == nil {
		for i := range m.Heights {
			m.Heights[i] = float32(p.Min)
		}
		return m, nil
	}
	err := Parallel(ctx, m.H, counted(ctx, m.H, 0, 0.95, func(y int) {
		row := m.Heights[y*m.W : (y+1)*m.W]
		for x := range row {
			row[x] = float32(shape(float64(x*p.Step)+p.East, float64(y*p.Step)+p.North))
		}
	}))
	if err != nil {
		return nil, err
	}
	// Stretch to the requested range, so the highest peak is exactly Max.
	lo, hi := m.Range()
	scale := 0.0
	if hi > lo {
		scale = 1 / float64(hi-lo)
	}
	bend := func(v float64) float64 { return v }
	if len(p.Curve) > 0 {
		bend = curve(p.Curve)
	}
	low, high := float32(p.Min), float32(p.Max)
	height := func(h float32) float64 { return p.Min + (p.Max-p.Min)*bend(float64(h-lo)*scale) }
	if slices.Contains(coastal, p.Kind) {
		// Land and sea are stretched separately, so the coast stays put.
		coast := max(p.Min, min(p.Max, p.Shore))
		height = func(h float32) float64 {
			if h < 0 {
				return coast - (coast-p.Min)*float64(h)/float64(min(lo, -1e-6))
			}
			return coast + (p.Max-coast)*bend(float64(h)/float64(max(hi, 1e-6)))
		}
	}
	err = m.eachRow(ctx, func(_ int, row []float32) {
		for x, h := range row {
			row[x] = max(low, min(high, float32(height(h))))
		}
	})
	return m, err
}

// shape returns the generator's height function in arbitrary units, or nil
// for a flat map.
func (p Params) shape() func(x, y float64) float64 {
	n := noise(mix(p.Seed))
	gain := 0.3 + 0.35*p.Roughness
	// Stop at features about 4 m across; finer ones only look like static.
	octaves := max(1, min(10, 1+int(math.Log2(p.Feature/4))))
	warp := func(x, y, strength float64) (float64, float64) {
		return x + strength*n.layer(101).fractal(x, y, 0.5, 3),
			y + strength*n.layer(102).fractal(x, y, 0.5, 3)
	}
	switch p.Kind {
	case "flat":
		return nil
	case "hills":
		return func(x, y float64) float64 {
			return n.fractal(x/p.Feature, y/p.Feature, gain, octaves)
		}
	case "mountains":
		return func(x, y float64) float64 {
			x, y = warp(x/p.Feature, y/p.Feature, 0.35)
			// The broad shape groups the ridges into ranges with valleys between.
			broad := smoothstep(-0.5, 0.5, n.layer(103).fractal(x/2, y/2, 0.5, 2))
			return n.ridged(x, y, gain, octaves) * (0.35 + 0.65*broad)
		}
	case "island":
		half := float64(p.Size) / 2
		return func(x, y float64) float64 {
			// Distance from the centre, 1 at the nearest edge, with a wandering
			// coast. The edge itself is always sea floor.
			dx, dy := x/half-1, y/half-1
			edge := max(math.Abs(dx), math.Abs(dy))
			u, v := x/p.Feature, y/p.Feature
			coast := math.Hypot(dx, dy) + 0.5*n.layer(104).fractal(u, v, 0.5, 5)
			land := (1 - smoothstep(0.1, 0.95, coast)) * (1 - smoothstep(0.75, 0.97, edge))
			relief := 0.5 + 0.5*n.fractal(u, v, gain, octaves)
			return land * (0.3 + 0.7*relief)
		}
	}
	return p.landform(n, gain, octaves)
}

// eachRow calls f for every row, using all processors, until ctx ends.
func (m *Map) eachRow(ctx context.Context, f func(y int, row []float32)) error {
	return Parallel(ctx, m.H, func(y int) { f(y, m.Heights[y*m.W:(y+1)*m.W]) })
}

// Parallel calls f for 0 to n-1, using all processors, until ctx ends.
func Parallel(ctx context.Context, n int, f func(i int)) error {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(n, runtime.GOMAXPROCS(0)) {
		wg.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				f(i)
			}
		})
	}
	wg.Wait()
	return ctx.Err()
}
