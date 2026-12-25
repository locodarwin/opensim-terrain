package terrain

import (
	"cmp"
	"container/heap"
	"context"
	"math"
	"slices"
)

const routeSide = 1024 // rivers find their way on a grid no finer than this

// rivers cuts channels where water would run. It works out where all the rain
// that falls ends up, then follows the biggest streams up from their mouths.
func (p Process) rivers(ctx context.Context, base, out *Map, step int) error {
	s := max(1, base.W/routeSide)
	n := base.W / s
	if n*s != base.W { // the sizes between: a grid that fits
		for base.W%s != 0 {
			s++
		}
		n = base.W / s
	}
	ground := coarser(base.Heights, base.W, s)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	f := drain(ground, n, p.Water, float64(s))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	lines := p.streams(f, n, float64(s))
	return p.carve(ctx, out, step, lines)
}

// flow says where the water on each place goes.
type flow struct {
	level []float32 // the ground, with hollows filled until they overflow
	to    []int32   // the next place, or -1 at the sea and the edge of the map
	area  []float32 // places whose water comes through here
	order []int32   // downstream places first
}

type spill struct {
	level float32
	at    int32
}
type spills []spill

func (q spills) Len() int           { return len(q) }
func (q spills) Less(i, j int) bool { return q[i].level < q[j].level }
func (q spills) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *spills) Push(v any)        { *q = append(*q, v.(spill)) }
func (q *spills) Pop() any {
	old := *q
	v := old[len(old)-1]
	*q = old[:len(old)-1]
	return v
}

var around = [8][2]int{{1, 0}, {0, 1}, {-1, 0}, {0, -1}, {1, 1}, {-1, 1}, {-1, -1}, {1, -1}}

func drain(ground []float32, n int, water, cell float64) *flow {
	f := &flow{level: make([]float32, n*n), to: make([]int32, n*n), area: make([]float32, n*n), order: make([]int32, 0, n*n)}
	// A little unevenness, so streams wander across level ground.
	wander := noise(mix(5))
	for i := range ground {
		x, y := float64(i%n)*cell, float64(i/n)*cell
		f.level[i] = ground[i] + float32(0.8*wander.fractal(x/60, y/60, 0.6, 4))
		f.to[i] = -2
	}
	// Flood the land from the sea and the edges inwards, lowest first. Each
	// place drains to the one it was reached from, unless another is steeper.
	var q spills
	seen := make([]bool, n*n)
	for i := range ground {
		x, y := i%n, i/n
		if float64(ground[i]) <= water || x == 0 || y == 0 || x == n-1 || y == n-1 {
			q = append(q, spill{f.level[i], int32(i)})
			seen[i], f.to[i] = true, -1
		}
	}
	heap.Init(&q)
	for q.Len() > 0 {
		c := heap.Pop(&q).(spill)
		i := int(c.at)
		f.order = append(f.order, c.at)
		x, y := i%n, i/n
		for _, d := range around {
			ax, ay := x+d[0], y+d[1]
			j := ay*n + ax
			if ax < 0 || ay < 0 || ax >= n || ay >= n || seen[j] {
				continue
			}
			seen[j] = true
			f.level[j] = max(f.level[j], c.level+1e-4)
			heap.Push(&q, spill{f.level[j], int32(j)})
		}
	}
	for _, i := range f.order {
		if f.to[i] == -1 {
			continue
		}
		x, y, best := int(i)%n, int(i)/n, float32(0)
		for k, d := range around {
			ax, ay := x+d[0], y+d[1]
			if ax < 0 || ay < 0 || ax >= n || ay >= n {
				continue
			}
			j := ay*n + ax
			fall := f.level[i] - f.level[j]
			if k >= 4 {
				fall *= math.Sqrt2 / 2
			}
			if fall > best {
				best, f.to[i] = fall, int32(j)
			}
		}
	}
	for _, i := range slices.Backward(f.order) {
		f.area[i]++
		if f.to[i] >= 0 {
			f.area[f.to[i]] += f.area[i]
		}
	}
	return f
}

// station is a point along a river. Places are in metres from the south-west.
type station struct{ x, y, bed, half, depth float64 }

// streams follows the biggest streams upwards and gives each a bed.
func (p Process) streams(f *flow, n int, cell float64) [][]station {
	up := func(i int32) (best int32, others []int32) { // what flows into i
		best = -1
		x, y := int(i)%n, int(i)/n
		for _, d := range around {
			ax, ay := x+d[0], y+d[1]
			if ax < 0 || ay < 0 || ax >= n || ay >= n {
				continue
			}
			j := int32(ay*n + ax)
			if f.to[j] != i {
				continue
			}
			if best < 0 || f.area[j] > f.area[best] {
				best, j = j, best
			}
			if j >= 0 {
				others = append(others, j)
			}
		}
		return best, others
	}
	spring := max(1500/cell/cell, 0.0015*float64(n*n)) // enough rain for a stream
	type start struct {
		at    int32
		river int // the one it joins, or -1
		place int
	}
	var ready []start
	for i, to := range f.to {
		if to == -1 && float64(f.area[i]) > spring {
			ready = append(ready, start{int32(i), -1, 0})
		}
	}
	var out [][]station
	var most float64
	shortest := max(40, 0.06*float64(n)*cell)
	for len(out) < p.Count && len(ready) > 0 {
		// The biggest that is left.
		b := 0
		for i := range ready {
			if f.area[ready[i].at] > f.area[ready[b].at] {
				b = i
			}
		}
		s := ready[b]
		ready = slices.Delete(ready, b, b+1)
		var cells []int32
		for at := s.at; at >= 0 && float64(f.area[at]) >= spring; at, _ = up(at) {
			cells = append(cells, at)
		}
		if float64(len(cells))*cell < shortest {
			continue
		}
		most = max(most, float64(f.area[s.at]))
		line := make([]station, len(cells))
		for i, c := range cells {
			size := math.Sqrt(min(1, float64(f.area[c])/most))
			size = 0.3 + 0.7*size
			line[i] = station{(float64(int(c)%n) + 0.5) * cell, (float64(int(c)/n) + 0.5) * cell, 0, size * p.Width / 2, size * p.Depth}
			line[i].bed = max(float64(f.level[c]), p.Water) - line[i].depth
		}
		if s.river >= 0 { // end on the river it joins
			main := out[s.river][s.place]
			main.half, main.depth = line[0].half, line[0].depth
			line = slices.Insert(line, 0, main)
		}
		smooth(line, max(2, int(10/cell)))
		p.lay(line)
		for i, c := range cells {
			if _, others := up(c); s.river < 0 || i > 0 {
				for _, o := range others {
					if float64(f.area[o]) > spring {
						place := i
						if s.river >= 0 {
							place++
						}
						ready = append(ready, start{o, len(out), place})
					}
				}
			}
		}
		out = append(out, line)
	}
	return out
}

// smooth takes the corners out of a line and evens its slope. The ends stay.
func smooth(line []station, r int) {
	for range 3 {
		was := slices.Clone(line)
		for i := range line {
			k := min(r, i, len(line)-1-i)
			var x, y, bed float64
			for _, s := range was[i-k : i+k+1] {
				x, y, bed = x+s.x, y+s.y, bed+s.bed
			}
			w := 1 / float64(2*k+1)
			line[i].x, line[i].y, line[i].bed = x*w, y*w, bed*w
		}
	}
}

// lay makes a bed fall all the way to its mouth, at the start of the line.
func (p Process) lay(line []station) {
	for i := 1; i < len(line); i++ {
		line[i].bed = max(line[i].bed, line[i-1].bed)
	}
	if !p.Flood {
		return
	}
	// Where the land is low, cut down until the sea comes in, then climb.
	const low, climb = 8, 0.5
	bed := math.Inf(-1)
	for i := range line {
		s := &line[i]
		if s.bed+s.depth < p.Water+low && (i == 0 || bed < p.Water) {
			s.bed = min(s.bed, p.Water-s.depth)
		} else if i > 0 {
			s.bed = min(s.bed, bed+climb*math.Hypot(s.x-line[i-1].x, s.y-line[i-1].y))
		}
		s.bed = max(s.bed, bed)
		bed = s.bed
	}
}

// carve cuts the lines into a map: a round bed, then banks up to the ground.
func (p Process) carve(ctx context.Context, m *Map, step int, lines [][]station) error {
	// Banks start gently and steepen, so a deep cut is a gorge.
	const bank, steepen = 0.35, 1.0 / 22
	type piece struct {
		a, b   station
		lo, hi int // rows it can reach
		reach  float64
	}
	var pieces []piece
	cell := float64(step)
	for _, line := range lines {
		for i := 1; i < len(line); i++ {
			a, b := line[i-1], line[i]
			cx, cy := int((a.x+b.x)/2/cell), int((a.y+b.y)/2/cell)
			above := 0.0 // how far down it has to cut
			r := int((b.half+40)/cell) + 1
			for y := max(0, cy-r); y <= min(m.H-1, cy+r); y += max(1, r/4) {
				for x := max(0, cx-r); x <= min(m.W-1, cx+r); x += max(1, r/4) {
					above = max(above, float64(m.At(x, y))-min(a.bed, b.bed))
				}
			}
			reach := max(a.half, b.half) + math.Sqrt(above/steepen) + 2*cell
			pieces = append(pieces, piece{a, b, int((min(a.y, b.y) - reach) / cell), int((max(a.y, b.y)+reach)/cell) + 1, reach})
		}
	}
	slices.SortFunc(pieces, func(a, b piece) int { return cmp.Compare(a.lo, b.lo) })
	return m.eachRow(ctx, func(y int, row []float32) {
		cut := make([]float64, len(row))
		for i := range cut {
			cut[i] = math.Inf(1)
		}
		py := float64(y) * cell
		for _, s := range pieces {
			if s.lo > y {
				break
			}
			if s.hi < y {
				continue
			}
			dx, dy := s.b.x-s.a.x, s.b.y-s.a.y
			l := max(1e-9, dx*dx+dy*dy)
			from, to := int((min(s.a.x, s.b.x)-s.reach)/cell), int((max(s.a.x, s.b.x)+s.reach)/cell)+1
			for x := max(0, from); x <= min(len(row)-1, to); x++ {
				px := float64(x) * cell
				t := max(0, min(1, ((px-s.a.x)*dx+(py-s.a.y)*dy)/l))
				d := math.Hypot(px-s.a.x-t*dx, py-s.a.y-t*dy)
				bed, half, depth := lerp(s.a.bed, s.b.bed, t), lerp(s.a.half, s.b.half, t), lerp(s.a.depth, s.b.depth, t)
				h := bed + depth*min(1, d/half)*min(1, d/half)
				if d > half {
					h += (d - half) * (bank + (d-half)*steepen)
				}
				cut[x] = min(cut[x], h)
			}
		}
		for x, h := range row {
			if c := cut[x]; c < float64(h)+1 {
				// Round off the top of the bank.
				k := max(0, 1-math.Abs(float64(h)-c))
				row[x] = float32(min(float64(h), c) - k*k/4)
			}
		}
	})
}
