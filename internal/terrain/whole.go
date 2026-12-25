package terrain

import (
	"context"
	"errors"
	"math"
	"strings"
)

// The plainer tools for a whole map. See Process for their settings.

// heights raises or lowers the ground, or stretches it between two heights.
func (p Process) heights(ctx context.Context, base, m *Map) error {
	add, scale, from := p.Raise, 1.0, 0.0
	if p.Range {
		lo, hi := math.Inf(1), math.Inf(-1)
		for i, h := range base.Heights {
			if p.Open == nil || p.Open(i) {
				lo, hi = min(lo, float64(h)), max(hi, float64(h))
			}
		}
		if lo > hi {
			return nil // nothing may change
		}
		from, add = lo, p.Low
		if hi > lo {
			scale = (p.High - p.Low) / (hi - lo)
		}
	}
	return m.eachRow(ctx, func(_ int, row []float32) {
		for x, h := range row {
			row[x] = float32((float64(h)-from)*scale + add)
		}
	})
}

// smooth averages the ground with what is around it.
func (p Process) smooth(ctx context.Context, base, m *Map, step int) error {
	even := base.Clone()
	if err := blur(ctx, even.Heights, even.W, max(1, int(math.Round(p.Width/2)))); err != nil {
		return err
	}
	even = even.Every(step)
	return m.eachRow(ctx, func(y int, row []float32) {
		for x, h := range row {
			row[x] = float32(lerp(float64(h), float64(even.At(x, y)), p.Strength))
		}
	})
}

// roughen adds bumps like those of natural ground.
func (p Process) roughen(ctx context.Context, m *Map, step int) error {
	n := noise(p.Seed).layer(77)
	octaves := max(1, min(8, int(math.Log2(p.Width))))
	return m.eachRow(ctx, func(y int, row []float32) {
		for x := range row {
			row[x] += float32(1.6 * p.Height * n.fractal(float64(x*step)/p.Width, float64(y*step)/p.Width, 0.5, octaves))
		}
	})
}

// edges lowers the sides of the map into the sea, which never raises anything.
func (p Process) edges(ctx context.Context, m *Map, step int) error {
	n := noise(p.Seed).layer(78)
	size, floor := float64(m.W*step-1), p.Water-p.Depth
	bay := max(60, p.Width*0.8) // how far apart the bays are
	has := func(side string) bool { return strings.Contains(p.Sides, side) }
	return m.eachRow(ctx, func(j int, row []float32) {
		y := float64(j * step)
		for i, h := range row {
			x := float64(i * step)
			// How far in from each edge, as a share of the slope. Multiplying what
			// is left to go rounds the corners off.
			out := 1.0
			for _, d := range [4]struct {
				on   bool
				away float64
			}{{has("w"), x}, {has("e"), size - x}, {has("s"), y}, {has("n"), size - y}} {
				if d.on && d.away < p.Width {
					out *= d.away / p.Width
				}
			}
			if out >= 1 {
				continue
			}
			// The shore wanders in and out, but the very edge stays down.
			out = max(0, min(1, out+p.Strength*0.5*n.fractal(x/bay, y/bay, 0.5, 5)*min(1, 4*out)*(1-out)*4*0.5))
			row[i] = min(h, float32(lerp(floor, float64(h), smoothstep(0, 1, out))))
		}
	})
}

// combine puts another map of the same size together with this one.
func (p Process) combine(ctx context.Context, m *Map, step int) error {
	if p.With == nil || p.With.W != m.W*step {
		return errors.New("the other map is missing")
	}
	return m.eachRow(ctx, func(y int, row []float32) {
		for x, v := range row {
			h, o := float64(v), float64(p.With.At(x*step, y*step))
			to := h
			switch p.Mode {
			case "add":
				to = h + (o-p.Level)*p.Strength
			case "subtract":
				to = h - (o-p.Level)*p.Strength
			case "highest":
				to = lerp(h, max(h, o), p.Strength)
			case "lowest":
				to = lerp(h, min(h, o), p.Strength)
			case "blend":
				to = lerp(h, o, p.Strength)
			}
			row[x] = float32(to)
		}
	})
}

// fill smooths over the places it may change, leading from the ground around
// them.
func (p Process) fill(m *Map, step int) error {
	if p.Open == nil {
		return nil
	}
	full := m.W * step
	for i := range m.Heights {
		if p.Open(i/m.W*step*full + i%m.W*step) {
			m.Heights[i] = float32(math.NaN())
		}
	}
	if !FillVoids(m.Heights, m.W, m.H) {
		clear(m.Heights) // all of the map was moved away
	}
	return nil
}
