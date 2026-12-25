package terrain

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
)

// Point is a place in metres east and north of the south-west corner.
type Point [2]float64

// Feature is something drawn on a map. It is kept as its outline and settings,
// so it can be moved and changed afterwards. Each kind uses only some settings.
type Feature struct {
	Kind   string   `json:"kind"`
	Points []Point  `json:"points"` // along the line, around the outline, or the middle of a pad
	Curved bool     `json:"curved,omitempty"`
	Width  float64  `json:"width,omitempty"`  // metres across; for a cliff, how far back the high ground reaches
	Length float64  `json:"length,omitempty"` // pads: north to south, before turning
	Turn   float64  `json:"turn,omitempty"`   // pads: degrees clockwise
	Round  bool     `json:"round,omitempty"`  // pads: a circle, Width across
	Level  *float64 `json:"level,omitempty"`  // pads: how high; the average of the ground if not said
	Height float64  `json:"height,omitempty"` // ridges, valleys, cliffs
	Depth  float64  `json:"depth,omitempty"`  // what holds water
	Blend  float64  `json:"blend,omitempty"`  // metres over which an edge meets the ground, or a shore gets deep
	Slope  float64  `json:"slope,omitempty"`  // roads: the steepest, in percent; cliffs: degrees
	Rough  float64  `json:"rough,omitempty"`  // ridges, valleys, cliffs: 0 is even, 1 is ragged
	Water  float64  `json:"water,omitempty"`  // the map's water level
	Flood  bool     `json:"flood,omitempty"`  // rivers, lakes: cut down until they hold water
	Dry    bool     `json:"dry,omitempty"`    // roads: stay above the water
	Flip   bool     `json:"flip,omitempty"`   // cliffs: high on the right of the line, not the left; pieces: mirrored
	Scale  float64  `json:"scale,omitempty"`  // pieces: how much larger than it was
	Meet   bool     `json:"meet,omitempty"`   // pieces: raise or lower it to meet the ground at its edge

	Piece *Piece `json:"-"` // what is being put down
}

const maxPoints = 500

type limits struct{ low, high float64 }

// What each kind needs: how many points, whether they go around, and its
// settings with their limits.
var features = map[string]struct {
	points                                     int
	closed                                     bool
	width, height, depth, blend, slope, length limits
}{
	"road":    {points: 2, width: limits{1, 100}, blend: limits{0, 300}, slope: limits{0.5, 100}},
	"river":   {points: 2, width: limits{2, 300}, depth: limits{0.5, 100}},
	"channel": {points: 2, width: limits{2, 500}, depth: limits{0.5, 100}, blend: limits{1, 200}},
	"lake":    {points: 3, closed: true, depth: limits{0.5, 100}, blend: limits{1, 500}},
	"harbour": {points: 3, closed: true, depth: limits{0.5, 100}, blend: limits{1, 200}},
	"pad":     {points: 1, width: limits{1, 4096}, length: limits{0, 4096}, blend: limits{0, 1000}},
	"ridge":   {points: 2, width: limits{4, 2000}, height: limits{0.5, 1000}},
	"valley":  {points: 2, width: limits{4, 2000}, height: limits{0.5, 1000}},
	"piece":   {points: 1, width: limits{1, 4096}, length: limits{1, 4096}, height: limits{-1000, 1000}, blend: limits{0, 1000}},
	"cliff":   {points: 2, width: limits{2, 2000}, height: limits{0.5, 1000}, slope: limits{20, 88}},
}

// Check reports the first problem with f.
func (f Feature) Check() error {
	k, ok := features[f.Kind]
	if !ok {
		return errors.New("unknown kind of feature")
	}
	if len(f.Points) < k.points || k.points == 1 && len(f.Points) > 1 {
		return fmt.Errorf("a %s needs %d points", f.Kind, k.points)
	}
	if len(f.Points) > maxPoints {
		return fmt.Errorf("a line can have up to %d points", maxPoints)
	}
	for _, p := range f.Points {
		if !(math.Abs(p[0]) <= 2*MaxSize && math.Abs(p[1]) <= 2*MaxSize) {
			return errors.New("a point is too far from the map")
		}
	}
	for _, s := range []struct {
		name string
		v    float64
		limits
	}{
		{"width", f.Width, k.width}, {"length", f.Length, k.length}, {"height", f.Height, k.height},
		{"depth", f.Depth, k.depth}, {"edge", f.Blend, k.blend}, {"slope", f.Slope, k.slope},
	} {
		if s.high > 0 && !(s.v >= s.low && s.v <= s.high) {
			return fmt.Errorf("the %s of a %s must be from %g to %g", s.name, f.Kind, s.low, s.high)
		}
	}
	if f.Kind == "piece" && !(f.Scale >= 0.1 && f.Scale <= 10) {
		return errors.New("a piece can be made 10 times smaller or larger")
	}
	if !(f.Water >= 0 && f.Water <= MaxHeight) {
		return errors.New("the water level is out of range")
	}
	if f.Level != nil && !(*f.Level >= MinHeight && *f.Level <= MaxHeight) {
		return fmt.Errorf("heights must be from %d to %d", MinHeight, MaxHeight)
	}
	if !(f.Rough >= 0 && f.Rough <= 1) || !(math.Abs(f.Turn) <= 360) {
		return errors.New("a setting is out of range")
	}
	return nil
}

// Run draws f on m, which has a height every step metres.
func (f Feature) Run(ctx context.Context, m *Map, step int) error {
	if err := f.Check(); err != nil {
		return err
	}
	var err error
	switch f.Kind {
	case "road":
		err = f.road(ctx, m, step)
	case "river":
		err = f.river(ctx, m, step)
	case "channel", "lake", "harbour":
		err = f.basin(ctx, m, step)
	case "pad":
		err = f.pad(ctx, m, step)
	case "piece":
		err = f.piece(ctx, m, step)
	case "ridge", "valley":
		err = f.ridge(ctx, m, step)
	case "cliff":
		err = f.cliff(ctx, m, step)
	}
	if err != nil {
		return err
	}
	return m.eachRow(ctx, func(_ int, row []float32) {
		for x, h := range row {
			row[x] = max(MinHeight, min(MaxHeight, h))
		}
	})
}

// ---- Lines

// trace gives places all the way along the line, at most apart metres from one
// to the next. A closed line ends where it starts.
func (f Feature) trace(apart float64) []Point {
	closed := features[f.Kind].closed
	var p []Point
	for _, q := range f.Points {
		if len(p) == 0 || math.Hypot(q[0]-p[len(p)-1][0], q[1]-p[len(p)-1][1]) > 0.01 {
			p = append(p, q)
		}
	}
	n := len(p)
	if closed && n > 1 && p[0] == p[n-1] {
		p = p[:n-1]
		n--
	}
	if n == 1 {
		return []Point{p[0], {p[0][0] + 0.01, p[0][1]}}
	}
	at := func(i int) Point { // carries on past the ends
		switch {
		case closed:
			return p[(i+n)%n]
		case i < 0:
			return Point{2*p[0][0] - p[1][0], 2*p[0][1] - p[1][1]}
		case i >= n:
			return Point{2*p[n-1][0] - p[n-2][0], 2*p[n-1][1] - p[n-2][1]}
		}
		return p[i]
	}
	out := []Point{p[0]}
	last := n - 1
	if closed {
		last = n
	}
	for i := range last {
		a, b := at(i), at(i+1)
		k := int(math.Ceil(math.Hypot(b[0]-a[0], b[1]-a[1]) / apart))
		for j := 1; j < k; j++ {
			t := float64(j) / float64(k)
			if f.Curved && n > 2 {
				out = append(out, bend(at(i-1), a, b, at(i+2), t))
			} else {
				out = append(out, Point{lerp(a[0], b[0], t), lerp(a[1], b[1], t)})
			}
		}
		out = append(out, b)
	}
	return out
}

// bend is the place t of the way from b to c on a smooth curve through all
// four. It is a centripetal Catmull-Rom spline, which makes no loops. The
// browser draws the same one.
func bend(a, b, c, d Point, t float64) Point {
	gap := func(p, q Point) float64 { return max(1e-6, math.Sqrt(math.Hypot(q[0]-p[0], q[1]-p[1]))) }
	t1 := gap(a, b)
	t2 := t1 + gap(b, c)
	t3 := t2 + gap(c, d)
	t = lerp(t1, t2, t)
	mix := func(p, q Point, from, to float64) Point {
		k := (t - from) / (to - from)
		return Point{lerp(p[0], q[0], k), lerp(p[1], q[1], k)}
	}
	ab, bc, cd := mix(a, b, 0, t1), mix(b, c, t1, t2), mix(c, d, t2, t3)
	return mix(mix(ab, bc, 0, t2), mix(bc, cd, t1, t3), t1, t2)
}

// line is a traced line and how to find what is close to it.
type line struct {
	p      []Point
	along  []float64 // metres from the start
	value  []float64 // something known at each place, such as the height of a road; may be nil
	closed bool
}

func (f Feature) line(apart float64) *line {
	l := &line{p: f.trace(apart), closed: features[f.Kind].closed}
	l.along = make([]float64, len(l.p))
	for i := 1; i < len(l.p); i++ {
		l.along[i] = l.along[i-1] + math.Hypot(l.p[i][0]-l.p[i-1][0], l.p[i][1]-l.p[i-1][1])
	}
	return l
}

func (l *line) long() float64 { return l.along[len(l.along)-1] }

// near is where a place lies from a line.
type near struct {
	away  float64 // metres to the closest part of the line
	along float64 // metres from the start to there
	left  bool    // of the line, looking along it
	in    bool    // inside a closed line
	value float64 // the line's value about here, the closest parts counting most
}

// each gives f every place on the map within reach of the line, or inside it,
// and takes the new height.
func (l *line) each(ctx context.Context, m *Map, step int, reach float64, f func(x, y, h float64, n near) float64) error {
	cell := float64(step)
	type piece struct {
		i      int
		lo, hi int // rows
	}
	pieces := make([]piece, 0, len(l.p))
	west, east := math.Inf(1), math.Inf(-1)
	for i := 1; i < len(l.p); i++ {
		a, b := l.p[i-1], l.p[i]
		pieces = append(pieces, piece{i, int(math.Floor((min(a[1], b[1]) - reach) / cell)), int(math.Ceil((max(a[1], b[1]) + reach) / cell))})
		west, east = min(west, a[0], b[0]), max(east, a[0], b[0])
	}
	x0 := max(0, int(math.Floor((west-reach)/cell)))
	x1 := min(m.W, int(math.Ceil((east+reach)/cell))+1)
	if x0 >= x1 {
		return ctx.Err()
	}
	slices.SortFunc(pieces, func(a, b piece) int { return cmp.Compare(a.lo, b.lo) })
	return m.eachRow(ctx, func(y int, row []float32) {
		py := float64(y) * cell
		var cuts []float64 // where the row crosses a closed line
		var best []near
		var sharp, sum, total []float64
		for _, s := range pieces {
			if s.lo > y {
				break
			}
			if s.hi < y {
				continue
			}
			if best == nil {
				best = make([]near, x1-x0)
				floats := make([]float64, 3*(x1-x0))
				sharp, sum, total = floats[:x1-x0], floats[x1-x0:2*(x1-x0)], floats[2*(x1-x0):]
				for i := range best {
					best[i].away = math.Inf(1)
				}
			}
			a, b := l.p[s.i-1], l.p[s.i]
			if l.closed && (a[1] <= py) != (b[1] <= py) {
				cuts = append(cuts, a[0]+(b[0]-a[0])*(py-a[1])/(b[1]-a[1]))
			}
			dx, dy := b[0]-a[0], b[1]-a[1]
			long := math.Hypot(dx, dy)
			from := max(x0, int(math.Floor((min(a[0], b[0])-reach)/cell)))
			to := min(x1-1, int(math.Ceil((max(a[0], b[0])+reach)/cell)))
			for x := from; x <= to; x++ {
				px := float64(x)*cell - a[0]
				qy := py - a[1]
				t := max(0, min(1, (px*dx+qy*dy)/(long*long)))
				d := math.Hypot(px-t*dx, qy-t*dy)
				if d > reach {
					continue
				}
				n := &best[x-x0]
				side := (dx*qy - dy*px) / long // metres to the left
				// At a corner two pieces are as close; the one it is more to the
				// side of knows which side it is on.
				if d < n.away-1e-9 || d < n.away+1e-9 && math.Abs(side) > sharp[x-x0] {
					n.away, n.along, n.left, sharp[x-x0] = d, l.along[s.i-1]+t*long, side > 0, math.Abs(side)
				}
				if l.value != nil {
					w := 1 / (d*d + 1)
					w *= w * long
					sum[x-x0] += w * lerp(l.value[s.i-1], l.value[s.i], t)
					total[x-x0] += w
				}
			}
		}
		if best == nil {
			return
		}
		slices.Sort(cuts)
		k := 0
		for i := range best {
			px := float64(x0+i) * cell
			for k < len(cuts) && cuts[k] <= px {
				k++
			}
			n := &best[i]
			n.in = k%2 == 1
			if !n.in && math.IsInf(n.away, 1) {
				continue
			}
			if total[i] > 0 {
				n.value = sum[i] / total[i]
			}
			row[x0+i] = float32(f(px, py, float64(row[x0+i]), *n))
		}
	})
}

// about is the height of the ground at a place, or at the nearest edge.
func (m *Map) about(p Point, step int) float64 {
	x := max(0, min(float64(m.W-1), p[0]/float64(step)))
	y := max(0, min(float64(m.H-1), p[1]/float64(step)))
	i, j := min(m.W-2, int(x)), min(m.H-2, int(y))
	u, v := x-float64(i), y-float64(j)
	return lerp(lerp(float64(m.At(i, j)), float64(m.At(i+1, j)), u), lerp(float64(m.At(i, j+1)), float64(m.At(i+1, j+1)), u), v)
}

func (l *line) ground(m *Map, step int) []float64 {
	g := make([]float64, len(l.p))
	for i, p := range l.p {
		g[i] = m.about(p, step)
	}
	return g
}

// level averages values with those up to r places away. The ends stay.
func level(v []float64, r int) []float64 {
	out := make([]float64, len(v))
	for i := range v {
		k := min(r, i, len(v)-1-i)
		for _, w := range v[i-k : i+k+1] {
			out[i] += w / float64(2*k+1)
		}
	}
	return out
}

// ---- What can be drawn

// road is level from side to side and follows the ground no more steeply than
// it is allowed to, by cutting through rises and filling dips.
func (f Feature) road(ctx context.Context, m *Map, step int) error {
	half := f.Width / 2
	l := f.line(max(2, min(6, (half+f.Blend)/15)))
	g := l.ground(m, step)
	if f.Dry {
		for i := range g {
			g[i] = max(g[i], f.Water+1)
		}
	}
	apart := l.long() / float64(len(l.p)-1)
	g = level(g, max(1, int(max(6, f.Width)/apart)))
	// The lowest road that is never below the ground less the slope, and the
	// highest that is never above it: half way between is just as gentle.
	low, high := slices.Clone(g), slices.Clone(g)
	climb := func(i, j int) {
		most := f.Slope / 100 * math.Abs(l.along[i]-l.along[j])
		low[i] = min(low[i], low[j]+most)
		high[i] = max(high[i], high[j]-most)
	}
	for i := 1; i < len(g); i++ {
		climb(i, i-1)
	}
	for i := len(g) - 2; i >= 0; i-- {
		climb(i, i+1)
	}
	for i := range g {
		g[i] = (low[i] + high[i]) / 2
	}
	l.value = level(g, max(1, int(8/apart)))
	return l.each(ctx, m, step, half+f.Blend+0.5, func(_, _, h float64, n near) float64 {
		if n.away <= half {
			return n.value
		}
		return lerp(n.value, h, smoothstep(0, f.Blend+0.5, n.away-half))
	})
}

// river runs from the higher end to the lower one and never uphill.
func (f Feature) river(ctx context.Context, m *Map, step int) error {
	l := f.line(max(2, min(5, f.Width/4)))
	if m.about(l.p[0], step) > m.about(l.p[len(l.p)-1], step) {
		slices.Reverse(l.p) // the mouth comes first
	}
	g := l.ground(m, step)
	top := math.Inf(1)
	for i, h := range slices.Backward(g) {
		top = min(top, max(h, f.Water))
		g[i] = top
	}
	for i, h := range level(g, 3) {
		g[i] = min(g[i], h)
	}
	s := make([]station, len(l.p))
	for i, p := range l.p {
		s[i] = station{p[0], p[1], g[i] - f.Depth, f.Width / 2, f.Depth}
	}
	Process{Water: f.Water, Flood: f.Flood}.lay(s)
	l.value = make([]float64, len(s))
	for i := range s {
		l.value[i] = s[i].bed
	}
	deepest := 0.0 // how far down it cuts
	reach := 3 * f.Width
	for i, p := range l.p {
		for _, d := range [][2]float64{{0, 0}, {1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			deepest = max(deepest, m.about(Point{p[0] + d[0]*reach, p[1] + d[1]*reach}, step)-l.value[i])
		}
	}
	half := f.Width / 2
	return l.each(ctx, m, step, half+math.Sqrt(deepest*22)+4*float64(step), func(_, _, h float64, n near) float64 {
		u := min(1, n.away/half)
		return bank(h, n.value+f.Depth*u*u, 0.35, n.away-half)
	})
}

// bank is the ground out metres from the edge of the water, cut down to a
// slope that starts at edge and steepens, so a deep cut is a gorge.
func bank(h, edge, slope, out float64) float64 {
	if out > 0 {
		edge += out * (slope + out/22)
	}
	if h <= edge-1 {
		return h
	}
	k := max(0, 1-math.Abs(h-edge)) // round off the top
	return min(h, edge) - k*k/4
}

// basin digs a lake, a harbour or a channel for boats, with banks up to the
// ground around it.
func (f Feature) basin(ctx context.Context, m *Map, step int) error {
	apart := max(2, min(8, f.Blend/4))
	l := f.line(apart)
	surface, wide := f.Water, f.Width/2
	if l.closed {
		wide = l.widest()
		if f.Kind == "lake" && !f.Flood {
			surface = max(f.Water, slices.Min(l.ground(m, step)))
		}
	}
	shore := max(0.5, min(f.Blend, 0.8*wide)) // it gets as deep as it says somewhere
	steep := 0.35
	if f.Kind == "harbour" {
		steep = 2 // a quay
	}
	_, high := m.Range()
	reach := math.Sqrt(max(0, float64(high)-surface)*22) + 4*float64(step)
	if !l.closed {
		reach += wide
	}
	return l.each(ctx, m, step, reach, func(_, _, h float64, n near) float64 {
		in := wide - n.away
		if l.closed {
			in = n.away
			if !n.in {
				in = -n.away
			}
		}
		if in >= 0 {
			return min(h, surface-f.Depth*smoothstep(0, shore, in))
		}
		return bank(h, surface, steep, -in)
	})
}

// widest is about how far the place furthest inside a closed line is from it.
func (l *line) widest() float64 {
	const grid = 24
	x0, x1, y0, y1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for _, p := range l.p {
		x0, x1, y0, y1 = min(x0, p[0]), max(x1, p[0]), min(y0, p[1]), max(y1, p[1])
	}
	most := 0.0
	for i := range grid * grid {
		x, y := lerp(x0, x1, (float64(i%grid)+0.5)/grid), lerp(y0, y1, (float64(i/grid)+0.5)/grid)
		in, away := false, math.Inf(1)
		for j := 1; j < len(l.p); j++ {
			a, b := l.p[j-1], l.p[j]
			dx, dy := b[0]-a[0], b[1]-a[1]
			t := max(0, min(1, ((x-a[0])*dx+(y-a[1])*dy)/max(1e-9, dx*dx+dy*dy)))
			away = min(away, math.Hypot(x-a[0]-t*dx, y-a[1]-t*dy))
			if (a[1] <= y) != (b[1] <= y) && a[0]+dx*(y-a[1])/dy <= x {
				in = !in
			}
		}
		if in {
			most = max(most, away)
		}
	}
	return most
}

// pad is level ground to build on.
func (f Feature) pad(ctx context.Context, m *Map, step int) error {
	c, cell := f.Points[0], float64(step)
	sin, cos := math.Sincos(f.Turn * math.Pi / 180)
	w, l := f.Width/2, f.Length/2
	outside := func(x, y float64) float64 { // metres beyond the edge
		x, y = x-c[0], y-c[1]
		if f.Round {
			return math.Hypot(x, y) - w
		}
		x, y = math.Abs(x*cos-y*sin)-w, math.Abs(x*sin+y*cos)-l
		return math.Hypot(max(0, x), max(0, y)) + min(0, max(x, y))
	}
	reach := f.Blend + w
	if !f.Round {
		reach = f.Blend + math.Hypot(w, l)
	}
	top := 0.0
	if f.Level != nil {
		top = *f.Level
	} else {
		sum, count := 0.0, 0.0
		const grid = 48
		for i := range grid * grid {
			p := Point{c[0] + reach*(2*float64(i%grid)/(grid-1)-1), c[1] + reach*(2*float64(i/grid)/(grid-1)-1)}
			on := p[0] >= 0 && p[1] >= 0 && p[0] < float64(m.W)*cell && p[1] < float64(m.H)*cell
			if on && outside(p[0], p[1]) <= 0 {
				sum += m.about(p, step)
				count++
			}
		}
		top = m.about(c, step)
		if count > 0 {
			top = sum / count
		}
	}
	return m.eachRow(ctx, func(y int, row []float32) {
		py := float64(y) * cell
		if math.Abs(py-c[1]) > reach+1 {
			return
		}
		for x := max(0, int((c[0]-reach)/cell)-1); x < min(m.W, int((c[0]+reach)/cell)+2); x++ {
			d := outside(float64(x)*cell, py)
			if d <= 0 {
				row[x] = float32(top)
			} else if d < f.Blend {
				row[x] = float32(lerp(top, float64(row[x]), smoothstep(0, f.Blend, d)))
			}
		}
	})
}

// ridge raises the ground along a line, or lowers it for a valley. It fades
// out at both ends.
func (f Feature) ridge(ctx context.Context, m *Map, step int) error {
	half := f.Width / 2
	l := f.line(max(2, min(40, half/15)))
	fade := max(1, min(half*1.6, l.long()/2))
	n := noise(mix(6))
	up := f.Height
	if f.Kind == "valley" {
		up = -up
	}
	return l.each(ctx, m, step, half, func(x, y, h float64, at near) float64 {
		end := smoothstep(0, fade, min(at.along, l.long()-at.along))
		u := at.away / half
		// The crest wanders, rises and falls, and the sides get spurs.
		u = min(1, max(0, u+f.Rough*0.45*n.fractal(x/f.Width*2, y/f.Width*2, 0.5, 4)*(1-u)*min(1, 4*u+0.4)))
		tall := 1 + f.Rough*0.6*n.layer(7).fractal(x/f.Width*1.3, y/f.Width*1.3, 0.5, 4)
		side := lerp((1-u*u)*(1-u*u), math.Pow(1-u, 1.4), 0.35+0.4*f.Rough)
		return h + up*side*tall*end
	})
}

// cliff raises the ground on one side of a line. The high ground slopes back
// down to where it was over Width metres.
func (f Feature) cliff(ctx context.Context, m *Map, step int) error {
	face := f.Height / math.Tan(f.Slope*math.Pi/180) / 2 // on each side of the line
	back := max(f.Width, 2*face)
	l := f.line(max(2, min(20, back/15)))
	fade := max(1, min(back, l.long()/2))
	n := noise(mix(8))
	size := max(12, 1.5*f.Height)
	return l.each(ctx, m, step, back+face, func(x, y, h float64, at near) float64 {
		out := at.away
		if at.left == f.Flip {
			out = -out
		}
		out += f.Rough * 0.35 * size * n.fractal(x/size, y/size, 0.55, 4)
		end := smoothstep(0, fade, min(at.along, l.long()-at.along))
		up := smoothstep(-face, face, out) * (1 - smoothstep(face, back+face, at.away))
		return h + f.Height*up*end
	})
}
