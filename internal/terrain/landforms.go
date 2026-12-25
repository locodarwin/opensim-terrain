package terrain

import (
	"cmp"
	"errors"
	"math"
	"slices"
	"strings"
)

// coastal lists the generators that place their coast at Params.Shore. Their
// shapes are below 0 for sea and above it for land.
var coastal = []string{"archipelago", "coast", "lagoon", "sketch"}

const maxIslands = 20

// checkOptions reports the first problem with the settings that only some
// kinds use.
func (p Params) checkOptions() error {
	if !(p.Shore >= MinHeight && p.Shore <= MaxHeight) {
		return errors.New("the waterline is out of range")
	}
	if !(math.Abs(p.Angle) <= 360) {
		return errors.New("the direction must be up to 360 degrees")
	}
	if p.Count < 0 || p.Count > maxIslands {
		return errors.New("there can be up to 20 islands")
	}
	if strings.Trim(p.Sides, "nesw") != "" || len(p.Sides) > 4 {
		return errors.New("the sides with land must be some of n, e, s and w")
	}
	if p.Sketch != "" {
		if _, err := readSketch(p.Sketch); err != nil {
			return err
		}
	}
	return nil
}

// landform returns the height function of the generators in this file, or nil.
func (p Params) landform(n noise, gain float64, octaves int) func(x, y float64) float64 {
	size, f := float64(p.Size), p.Feature
	relief := func(x, y float64) float64 { // 0 to 1
		return max(0, min(1, 0.5+0.75*n.layer(200).fractal(x/f, y/f, gain, octaves)))
	}
	// shore turns how far inland a place is, from -1 for deep sea to 1, into a
	// height: a gentle beach, then land that rises as its relief says.
	shore := func(v, rough float64) float64 {
		if v < 0 {
			v = min(1, -v)
			return -(0.35*v + 0.65*smoothstep(0, 1, v))
		}
		v = min(1, v)
		return 0.05*min(1, v*8) + 0.95*smoothstep(0, 1, v)*(0.12+0.88*rough)
	}
	angle := p.Angle * math.Pi / 180
	east, north := math.Sincos(angle) // the direction p.Angle points in

	switch p.Kind {
	case "archipelago":
		islands := p.islands(n)
		return func(x, y float64) float64 {
			coast := 0.8 * n.layer(201).fractal(x/f, y/f, 0.55, octaves)
			edge := max(math.Abs(2*x/size-1), math.Abs(2*y/size-1))
			rough := relief(x, y)
			// Bend the ground the islands stand on, so they aren't round.
			u, w := x/size*3.5, y/size*3.5
			x, y = x+0.13*size*n.layer(202).fractal(u, w, 0.4, 2), y+0.13*size*n.layer(203).fractal(u, w, 0.4, 2)
			v, second := -1.0, -1.0
			for _, i := range islands {
				d := 1 - math.Hypot(x-i.x, y-i.y)/i.r
				if d > v {
					v, d = d, v
				}
				second = max(second, d)
			}
			v = min(v, 1.5*(v-second)-0.25) // water between neighbours
			v += coast*(1-0.8*smoothstep(0, 0.7, v)) - 1.5*smoothstep(0.80, 1, edge)
			return shore(1.4*v, rough)
		}

	case "coast":
		sides := cmp.Or(p.Sides, "n")
		opposite := map[byte]byte{'n': 's', 's': 'n', 'e': 'w', 'w': 'e'}
		return func(x, y float64) float64 {
			near := map[byte]float64{'n': 1 - y/size, 's': y / size, 'e': 1 - x/size, 'w': x / size}
			land, sea := 0.0, 0.0
			for _, s := range []byte("nesw") {
				d := max(0, near[s]) + 0.04
				if strings.IndexByte(sides, s) >= 0 {
					land += 1 / (d * d)
				} else if len(sides) == 1 && s != opposite[sides[0]] {
					sea += 0.08 / (d * d) // the coast runs from one of these to the other
				} else {
					sea += 1 / (d * d)
				}
			}
			v := (land - sea) / (land + sea)
			v += 0.7 * (1 - v*v) * n.layer(201).fractal(x/f, y/f, 0.55, octaves)
			return shore(1.3*v, relief(x, y))
		}

	case "lagoon":
		// A ring of low land with a few ways in for boats.
		var gaps []float64
		for i := range 2 + int(unit(n, 11)*2) {
			gaps = append(gaps, 2*math.Pi*(unit(n, 12)+(float64(i)+0.5*unit(n, 13+uint64(i)))/3))
		}
		return func(x, y float64) float64 {
			dx, dy := 2*x/size-1, 2*y/size-1
			wander := n.layer(201).fractal(x/f, y/f, 0.5, octaves)
			ring := math.Hypot(dx, dy) + 0.24*n.layer(202).fractal(1.7*x/size, 1.7*y/size, 0.5, 3) + 0.2*wander
			across := (ring - 0.62) / 0.17
			v := 1 - across*across
			a := math.Atan2(dy, dx) + 0.5*wander
			for _, g := range gaps {
				off := math.Abs(math.Remainder(a-g, 2*math.Pi)) * ring
				v -= 1.6 * (1 - smoothstep(0.03, 0.16, off))
			}
			v = 0.8*v + 0.35*wander
			// The lagoon itself is shallow.
			v = max(v, -0.32+0.12*wander-0.7*smoothstep(0.6, 0.85, ring))
			return shore(max(-1, v), relief(x, y))
		}

	case "sketch":
		land, hills, peaks := sketchFields(p.Sketch)
		cell := size / sketchSide
		return func(x, y float64) float64 {
			// Wander about a little, so the coast doesn't show the brush.
			u := x/cell - 0.5 + 2.6*n.layer(202).fractal(x/(6*cell), y/(6*cell), 0.6, 5)
			v := y/cell - 0.5 + 2.6*n.layer(203).fractal(x/(6*cell), y/(6*cell), 0.6, 5)
			inland := land.at(u, v)
			inland += 0.5 * (1 - inland*inland) * n.layer(201).fractal(x/f, y/f, 0.55, octaves)
			if inland < 0 {
				return shore(0.9*inland, 0)
			}
			hill, peak := max(0, hills.at(u, v)), max(0, peaks.at(u, v))
			h := 0.05*min(1, inland*2) + 0.04*relief(x, y)*inland
			h += hill * inland * (0.1 + 0.3*relief(x, y))
			if peak > 0 {
				h += peak * inland * (0.2 + 0.7*n.ridged(x/f, y/f, gain, octaves))
			}
			return h
		}

	case "volcano":
		// Coordinates that go round the cone without a seam.
		return func(x, y float64) float64 {
			dx, dy := 2*x/size-1, 2*y/size-1
			d := math.Hypot(dx, dy)
			c, s := dx/max(d, 1e-9), dy/max(d, 1e-9)
			outline := n.layer(202).fractal(1.1*c+9, 1.1*s, 0.5, 4)
			r := d / (0.86 + 0.22*outline)
			detail := n.layer(201).fractal(x/f*2, y/f*2, gain, octaves)
			lip := 0.13 + 0.03*n.layer(203).fractal(1.5*c, 1.5*s+5, 0.5, 3)
			if r >= 1 {
				return 0.02 * detail * (1 - smoothstep(1, 1.4, r))
			}
			gully := n.layer(204).ridged(2.2*c+1.1*r, 2.2*s+0.9*r, 0.55, 5)
			cone := func(r float64) float64 { return math.Pow(1-r, 1.7) }
			h := cone(r) * (1 - 0.32*smoothstep(lip, 0.4, r)*(1-gully))
			h += (0.02 + 0.10*p.Roughness*r*(1-r)*4) * detail * smoothstep(0, 0.1, 1-r)
			if r < lip {
				floor := cone(lip) * (0.72 + 0.03*detail)
				h = floor + (h-(cone(r)-cone(lip))-floor)*smoothstep(0.35, 1, r/lip)
			}
			return h
		}

	case "canyons":
		return func(x, y float64) float64 {
			u, v := x/f, y/f
			u, v = u+0.35*n.layer(202).fractal(u, v, 0.5, 4), v+0.35*n.layer(203).fractal(u, v, 0.5, 4)
			// Rivers run where slow noise crosses zero, side canyons where a
			// quicker one does.
			river := math.Abs(n.layer(204).fractal(u*0.7, v*0.7, 0.35, 2)) / 0.26
			side := 0.35 + math.Abs(n.layer(205).fractal(u*1.4, v*1.4, 0.35, 2))/0.24
			away := min(river, side) + 0.10*(0.3+p.Roughness)*n.layer(206).fractal(u*5, v*5, 0.5, max(1, octaves-2))
			h := ledges(max(0, min(1, away)), 4, 0.6)
			return h*0.9 + 0.1*relief(x, y)*h + 0.012*n.layer(207).fractal(u*4, v*4, gain, 4)
		}

	case "mesas":
		return func(x, y float64) float64 {
			u, v := x/f, y/f
			rough := 0.05 * (0.4 + p.Roughness) * n.layer(206).fractal(u*6, v*6, 0.55, max(1, octaves-2))
			block := n.layer(204).fractal(u*1.2, v*1.2, 0.45, 3) + rough
			step := func(at float64) float64 { // a cliff above a slope of fallen rock
				return 0.7*smoothstep(at, at+0.045, block) + 0.3*smoothstep(at-0.14, at+0.01, block)
			}
			plain := 0.08 * relief(x, y)
			return plain + 0.60*step(0.10) + 0.32*step(0.30) + 0.02*relief(x*3, y*3)
		}

	case "dunes":
		ridges := func(x, y, length float64, l noise) float64 {
			along, across := x*east+y*north, x*north-y*east
			bend := l.fractal(across/length/1.6, along/length/3, 0.5, 3)
			t := along/length + 0.9*bend
			t -= math.Floor(t)
			// Up a long slope with the wind, then down the steep lee side.
			h := smoothstep(0, 0.74, t)
			if t > 0.74 {
				h = 1 - (t-0.74)/0.26
				h *= 1 + 0.25*(1-h)
			}
			return h * (0.35 + 0.65*smoothstep(-0.45, 0.4, l.layer(9).fractal(across/length/2, along/length/2, 0.5, 2)))
		}
		return func(x, y float64) float64 {
			big := ridges(x, y, f, n.layer(204))
			small := ridges(x, y, f/3.7, n.layer(205))
			return big + (0.08+0.12*p.Roughness)*small + 0.35*n.layer(206).fractal(x/f/3, y/f/3, 0.5, 2)
		}

	case "valley":
		return func(x, y float64) float64 {
			dx, dy := x-size/2, y-size/2
			across, along := dx*north-dy*east, dx*east+dy*north
			d := math.Abs(across+0.22*size*n.layer(202).fractal(along/size*1.6, 3.7, 0.5, 2)) / (size / 2)
			d += 0.09 * n.layer(203).fractal(x/f, y/f, 0.5, 4)
			wall := smoothstep(0.13, 0.95, d)
			u, v := x/f, y/f
			u, v = u+0.3*n.layer(101).fractal(u, v, 0.5, 3), v+0.3*n.layer(102).fractal(u, v, 0.5, 3)
			return wall*(0.45+0.75*n.ridged(u, v, gain, octaves)) + 0.03*relief(x, y) - 0.05*along/size
		}
	}
	return nil
}

// ledges turns a slope into cliffs with flatter ground between them. steep is
// how much of each rise the cliff takes.
func ledges(v float64, count int, steep float64) float64 {
	v *= float64(count)
	k := math.Floor(v)
	t := v - k
	return (k + (1-steep)*t + steep*smoothstep(0.55, 0.85, t)) / float64(count)
}

type island struct{ x, y, r float64 }

// islands places p.Count islands well apart, some bigger than others.
func (p Params) islands(n noise) []island {
	count := cmp.Or(p.Count, 6)
	size := float64(p.Size)
	usual := 0.36 * size / math.Sqrt(float64(count))
	var out []island
	next := uint64(1000)
	random := func() float64 { next++; return unit(n, next) }
	for i := range count {
		r := usual * (0.65 + 0.6*random())
		if i == 0 {
			r = usual * 1.25
		}
		// Of a few places, take the one furthest from the others.
		best, room := island{}, math.Inf(-1)
		for range 24 {
			margin := min(0.30, 0.1+r/size*0.75)
			c := island{size * (margin + (1-2*margin)*random()), size * (margin + (1-2*margin)*random()), r}
			gap := math.Inf(1)
			for _, o := range out {
				gap = min(gap, math.Hypot(c.x-o.x, c.y-o.y)-(o.r+r))
			}
			if gap > room {
				best, room = c, gap
			}
		}
		out = append(out, best)
	}
	return out
}

// A sketch is a square of letters, southernmost row first, that says roughly
// what goes where. Runs are written as a length and a letter: "120s8l" is 120
// squares of sea and 8 of land.
const sketchSide = 64

const sketchLetters = "slhm" // sea, land, hills, mountains

func readSketch(s string) ([]byte, error) {
	bad := errors.New("the sketch is damaged")
	out := make([]byte, 0, sketchSide*sketchSide)
	run := 0
	for _, c := range []byte(s) {
		if c >= '0' && c <= '9' {
			run = run*10 + int(c-'0')
			if run > sketchSide*sketchSide {
				return nil, bad
			}
			continue
		}
		k := strings.IndexByte(sketchLetters, c)
		if k < 0 || len(out)+max(1, run) > cap(out) {
			return nil, bad
		}
		out = append(out, slices.Repeat([]byte{byte(k)}, max(1, run))...)
		run = 0
	}
	if len(out) != cap(out) || run != 0 {
		return nil, bad
	}
	return out, nil
}

// grid holds a value for each square of a sketch.
type grid [sketchSide * sketchSide]float64

// at reads a grid between its squares as a smooth surface (a cubic B-spline).
func (g *grid) at(x, y float64) float64 {
	weights := func(t float64) [4]float64 {
		u := 1 - t
		return [4]float64{u * u * u / 6, (3*t*t*t - 6*t*t + 4) / 6, (3*u*u*u - 6*u*u + 4) / 6, t * t * t / 6}
	}
	fx, fy := math.Floor(x), math.Floor(y)
	wx, wy := weights(x-fx), weights(y-fy)
	clamp := func(v float64) int { return int(max(0, min(sketchSide-1, v))) }
	sum := 0.0
	for j, a := range wy {
		row := clamp(fy+float64(j)-1) * sketchSide
		for i, b := range wx {
			sum += a * b * g[row+clamp(fx+float64(i)-1)]
		}
	}
	return sum
}

// soften averages each square with its neighbours.
func (g *grid) soften() {
	old := *g
	for y := range sketchSide {
		for x := range sketchSide {
			sum := 0.0
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					i, j := max(0, min(sketchSide-1, x+dx)), max(0, min(sketchSide-1, y+dy))
					sum += old[j*sketchSide+i]
				}
			}
			g[y*sketchSide+x] = sum / 9
		}
	}
}

// sketchFields says, for each square, whether it is land (1) or sea (-1), and
// how hilly and how mountainous it is. Hills rise gradually from flat land.
func sketchFields(s string) (land, hills, peaks *grid) {
	land, hills, peaks = &grid{}, &grid{}, &grid{}
	squares, err := readSketch(s)
	if err != nil {
		squares = make([]byte, sketchSide*sketchSide)
	}
	for i, k := range squares {
		land[i] = -1
		if k > 0 {
			land[i] = 1
		}
		if k >= 2 {
			hills[i] = 1
		}
		if k == 3 {
			peaks[i] = 1
		}
	}
	for range 2 {
		land.soften()
		hills.soften()
	}
	for range 3 {
		peaks.soften()
	}
	return land, hills, peaks
}
