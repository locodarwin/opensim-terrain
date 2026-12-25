package terrain

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

// Processes lists what Process.Kind can be.
var Processes = []string{"rain", "rivers", "beaches", "terraces", "heights", "smooth", "roughen", "edges", "combine", "join", "fill"}

// Process is something that works on a whole map: weather, water or a new
// shape. Each kind uses only some of the settings.
type Process struct {
	Kind     string  `json:"kind"`
	Water    float64 `json:"water"`    // the map's water level
	Strength float64 `json:"strength"` // rain, terraces: 0 to 1
	Scale    int     `json:"scale"`    // rain: how coarse the widest valleys are, 1 to 64
	Count    int     `json:"count"`    // rivers: how many, with the ones that join them
	Width    float64 `json:"width"`    // rivers, beaches: metres across
	Depth    float64 `json:"depth"`    // rivers: metres
	Flood    bool    `json:"flood"`    // rivers: cut low ground down until they hold water
	Height   float64 `json:"height"`   // terraces: metres from one to the next
	Cliffs   bool    `json:"cliffs"`   // beaches: leave steep shores as they are

	Raise float64 `json:"raise,omitempty"` // heights: metres to add
	Range bool    `json:"range,omitempty"` // heights: stretch to go from Low to High instead
	Low   float64 `json:"low,omitempty"`
	High  float64 `json:"high,omitempty"`
	Seed  uint64  `json:"seed,omitempty"`  // roughen, edges
	Sides string  `json:"sides,omitempty"` // edges: which, of n, e, s and w; join: one of them
	Hold  string  `json:"hold,omitempty"`  // join: sides that stay as they are
	Mode  string  `json:"mode,omitempty"`  // combine: add, subtract, highest, lowest or blend
	Level float64 `json:"level,omitempty"` // combine: the height that adds nothing

	// The places it may change, if not everywhere, the map to combine with, and
	// the heights just past the side to join, one row of them.
	Open func(i int) bool `json:"-"`
	With *Map             `json:"-"`
	Edge *Map             `json:"-"`
}

// Check reports the first problem with p.
func (p Process) Check() error {
	in := func(v, low, high float64) bool { return v >= low && v <= high }
	if !slices.Contains(Processes, p.Kind) {
		return errors.New("unknown kind of process")
	}
	if !in(p.Water, 0, MaxHeight) {
		return errors.New("the water level is out of range")
	}
	switch p.Kind {
	case "rain":
		if !in(p.Strength, 0, 1) {
			return errors.New("the amount of rain must be from 0 to 1")
		}
		if p.Scale < 1 || p.Scale > 64 || p.Scale&(p.Scale-1) != 0 {
			return errors.New("the size of the valleys must be 1, 2, 4, 8, 16, 32 or 64")
		}
	case "rivers":
		if p.Count < 1 || p.Count > 40 {
			return errors.New("there can be 1 to 40 rivers")
		}
		if !in(p.Width, 2, 200) || !in(p.Depth, 0.5, 50) {
			return errors.New("rivers can be 2 to 200 m wide and 0.5 to 50 m deep")
		}
	case "beaches":
		if !in(p.Width, 2, 200) {
			return errors.New("beaches can be 2 to 200 m wide")
		}
	case "terraces":
		if !in(p.Height, 0.5, 200) || !in(p.Strength, 0, 1) {
			return errors.New("terraces can be 0.5 to 200 m high")
		}
	case "heights":
		if !in(p.Raise, -5000, 5000) {
			return errors.New("the ground can be raised or lowered by up to 5000 m")
		}
		if p.Range && !(p.Low >= MinHeight && p.High <= MaxHeight && p.Low <= p.High) {
			return fmt.Errorf("the lowest height must be under the highest, from %d to %d", MinHeight, MaxHeight)
		}
	case "smooth":
		if !in(p.Width, 1, 200) || !in(p.Strength, 0, 1) {
			return errors.New("smoothing can reach 1 to 200 m")
		}
	case "roughen":
		if !in(p.Height, 0, 500) || !in(p.Width, 2, 2000) {
			return errors.New("bumps can be up to 500 m high and 2 to 2000 m across")
		}
	case "edges":
		if !in(p.Width, 8, 2048) || !in(p.Depth, 0, 100) || !in(p.Strength, 0, 1) {
			return errors.New("edges can slope over 8 to 2048 m, to 100 m under the water")
		}
		if p.Sides == "" || strings.Trim(p.Sides, "nesw") != "" || len(p.Sides) > 4 {
			return errors.New("choose which edges to lower")
		}
	case "join":
		if opposite[p.Sides] == "" || strings.Trim(p.Hold, "nesw") != "" || len(p.Hold) > 4 {
			return errors.New("choose which side the neighbour is on")
		}
		if !in(p.Width, 1, 2048) {
			return errors.New("the blend can be 1 to 2048 m wide")
		}
	case "combine":
		if !slices.Contains([]string{"add", "subtract", "highest", "lowest", "blend"}, p.Mode) {
			return errors.New("unknown way to combine")
		}
		if !in(p.Strength, 0, 1) || !in(p.Level, MinHeight, MaxHeight) {
			return errors.New("a setting is out of range")
		}
	}
	return nil
}

// Run works on base and returns the result, leaving base as it was. A preview
// has Size/step heights a side.
func (p Process) Run(ctx context.Context, base *Map, step int) (*Map, error) {
	if err := p.Check(); err != nil {
		return nil, err
	}
	if step < 1 || step > 16 || step&(step-1) != 0 {
		return nil, errors.New("step must be 1, 2, 4, 8 or 16")
	}
	out := base.Every(step)
	if step == 1 {
		out = base.Clone()
	}
	var err error
	switch p.Kind {
	case "rain":
		err = p.rain(ctx, base, out, step)
	case "rivers":
		err = p.rivers(ctx, base, out, step)
	case "beaches":
		err = p.beaches(ctx, out, step)
	case "terraces":
		err = p.terraces(ctx, out)
	case "heights":
		err = p.heights(ctx, base, out)
	case "smooth":
		err = p.smooth(ctx, base, out, step)
	case "roughen":
		err = p.roughen(ctx, out, step)
	case "edges":
		err = p.edges(ctx, out, step)
	case "combine":
		err = p.combine(ctx, out, step)
	case "join":
		err = p.join(ctx, base, out, step)
	case "fill":
		err = p.fill(out, step)
	}
	for i, h := range out.Heights {
		out.Heights[i] = max(MinHeight, min(MaxHeight, h))
	}
	return out, err
}

// terraces turns slopes into steps: level ground, then a steep edge.
// The first starts at the water.
func (p Process) terraces(ctx context.Context, m *Map) error {
	return m.eachRow(ctx, func(_ int, row []float32) {
		for x, h := range row {
			v := (float64(h) - p.Water) / p.Height
			k := math.Floor(v)
			if k < 0 {
				continue // the sea floor stays
			}
			t := (k+smoothstep(0.62, 1, v-k))*p.Height + p.Water
			// Level ground still falls a little, so it isn't dead flat and the
			// lowest stays above the water.
			t += 0.06 * (v - k) * p.Height * (1 - smoothstep(0.62, 1, v-k))
			row[x] = float32(lerp(float64(h), t, p.Strength))
		}
	})
}

// beaches gives the land a gentle slope into and out of the water.
func (p Process) beaches(ctx context.Context, m *Map, step int) error {
	n := m.W
	was := slices.Clone(m.Heights)
	wet := func(i int) bool { return float64(was[i]) <= p.Water }
	toWater, err := distances(ctx, n, func(x, y int) bool { return wet(y*n + x) })
	if err != nil {
		return err
	}
	toLand, err := distances(ctx, n, func(x, y int) bool { return !wet(y*n + x) })
	if err != nil {
		return err
	}
	// How high the land stands round about says whether a shore is steep.
	var rise []float32
	if p.Cliffs {
		rise = make([]float32, n*n)
		for i, h := range was {
			rise[i] = max(0, h-float32(p.Water))
		}
		if err := blur(ctx, rise, n, max(1, int(p.Width/2)/step)); err != nil {
			return err
		}
	}
	const slope = 0.09 // about 5 degrees
	return Parallel(ctx, n, func(y int) {
		for x := range n {
			i := y*n + x
			d := (float64(toWater[i]) - 0.5) * float64(step)
			if wet(i) {
				d = -(float64(toLand[i]) - 0.5) * float64(step)
			}
			if math.Abs(d) > p.Width {
				continue
			}
			w := 1 - smoothstep(0.35, 1, math.Abs(d)/p.Width)
			if rise != nil {
				w *= 1 - smoothstep(0.12, 0.22, float64(rise[i])/p.Width)
			}
			h, beach := float64(was[i]), p.Water+slope*d
			m.Heights[i] = float32(lerp(h, beach, w))
		}
	})
}

// blur averages each height with those up to r away, twice, along both axes.
func blur(ctx context.Context, h []float32, n, r int) error {
	line := func(at func(i int) *float32) {
		in := make([]float32, n)
		for i := range in {
			in[i] = *at(i)
		}
		get := func(i int) float64 { return float64(in[max(0, min(n-1, i))]) }
		sum := 0.0
		for i := -r; i <= r; i++ {
			sum += get(i)
		}
		for i := range n {
			*at(i) = float32(sum / float64(2*r+1))
			sum += get(i+r+1) - get(i-r)
		}
	}
	for range 2 {
		if err := Parallel(ctx, n, func(y int) { line(func(i int) *float32 { return &h[y*n+i] }) }); err != nil {
			return err
		}
		if err := Parallel(ctx, n, func(x int) { line(func(i int) *float32 { return &h[i*n+x] }) }); err != nil {
			return err
		}
	}
	return nil
}
