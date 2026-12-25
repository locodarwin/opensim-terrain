package terrain

import (
	"context"
	"math"
	"math/rand/v2"
	"slices"
)

// Drops of rain run downhill, picking up soil where they are quick and leaving
// it where they slow down. They fall on a coarse copy of the map first, which
// gives wide valleys, then on finer ones for the gullies.

const (
	dropBlock  = 128 // a block of the grid that one processor works on
	dropLife   = 56  // steps of one place each
	dropRadius = 2   // with the life, less than half a block
	dropPasses = 6
)

func (p Process) rain(ctx context.Context, base, out *Map, step int) error {
	n := out.W
	work := coarser(base.Heights, base.W, step)
	before := slices.Clone(work)
	var scales []int // in heights of work
	for s := p.Scale; s >= step; s /= 2 {
		if n*step/s >= 64 {
			scales = append(scales, s/step)
		}
	}
	all, sofar := 0.0, 0.0 // in places of the grids
	for _, s := range scales {
		all += float64(n/s) * float64(n/s)
	}
	for _, s := range scales {
		grid, side := work, n/s
		from := sofar / all
		sofar += float64(side) * float64(side)
		if s > 1 {
			grid = coarser(work, n, s)
		}
		was := slices.Clone(grid)
		cell := float64(s * step)
		if err := p.shower(ctx, grid, side, cell, from, sofar/all); err != nil {
			return err
		}
		if err := crumble(ctx, grid, was, side, float32(cell)); err != nil {
			return err
		}
		if s > 1 {
			for i := range grid {
				grid[i] -= was[i]
			}
			if err := addFiner(ctx, work, n, grid, side, s); err != nil {
				return err
			}
		}
	}
	for i := range out.Heights {
		out.Heights[i] += work[i] - before[i]
	}
	return nil
}

// crumble lets the walls the water cut slip until they are no steeper than 60
// degrees, or than the ground was before.
func crumble(ctx context.Context, h, was []float32, n int, cell float32) error {
	next := make([]float32, len(h))
	for range 6 {
		err := Parallel(ctx, n, func(y int) {
			for x := range n {
				i := y*n + x
				move := float32(0)
				for k, j := range [4]int{i - 1, i + 1, i - n, i + n} {
					if k == 0 && x == 0 || k == 1 && x == n-1 || k == 2 && y == 0 || k == 3 && y == n-1 {
						continue
					}
					d := h[j] - h[i]
					most := max(1.7*cell, max(was[j]-was[i], was[i]-was[j]))
					if d > most {
						move += (d - most) / 5
					} else if d < -most {
						move += (d + most) / 5
					}
				}
				next[i] = h[i] + move
			}
		})
		if err != nil {
			return err
		}
		copy(h, next)
	}
	return nil
}

// coarser averages squares of s by s heights.
func coarser(h []float32, n, s int) []float32 {
	if s == 1 {
		return slices.Clone(h)
	}
	side := n / s
	out := make([]float32, side*side)
	Parallel(context.Background(), side, func(y int) {
		for x := range side {
			sum := float32(0)
			for j := range s {
				for _, v := range h[(y*s+j)*n+x*s : (y*s+j)*n+x*s+s] {
					sum += v
				}
			}
			out[y*side+x] = sum / float32(s*s)
		}
	})
	return out
}

// addFiner adds a coarse grid to one s times as fine, as a smooth surface.
func addFiner(ctx context.Context, h []float32, n int, coarse []float32, side, s int) error {
	type mix struct {
		at [4]int
		w  [4]float32
	}
	mixes := make([]mix, n)
	for i := range mixes {
		v := (float64(i)+0.5)/float64(s) - 0.5
		k := math.Floor(v)
		t := v - k
		u := 1 - t
		mixes[i].w = [4]float32{float32(u * u * u / 6), float32((3*t*t*t - 6*t*t + 4) / 6), float32((3*u*u*u - 6*u*u + 4) / 6), float32(t * t * t / 6)}
		for j := range 4 {
			mixes[i].at[j] = max(0, min(side-1, int(k)+j-1))
		}
	}
	return Parallel(ctx, n, func(y int) {
		line := make([]float32, side) // the four coarse rows, mixed
		my := mixes[y]
		for j, r := range my.at {
			for x, v := range coarse[r*side : (r+1)*side] {
				line[x] += v * my.w[j]
			}
		}
		row := h[y*n : (y+1)*n]
		for x := range row {
			m := &mixes[x]
			row[x] += line[m.at[0]]*m.w[0] + line[m.at[1]]*m.w[1] + line[m.at[2]]*m.w[2] + line[m.at[3]]*m.w[3]
		}
	})
}

// shower lets it rain on a grid whose places are cell metres apart. Blocks far
// enough apart for their drops never to meet are worked on at the same time,
// so the result doesn't depend on how many processors there are.
// It is the part of the work from one share to another.
func (p Process) shower(ctx context.Context, h []float32, n int, cell, from, to float64) error {
	for i := range h {
		h[i] /= float32(cell) // so that a slope is the same at every scale
	}
	water := float32(p.Water / cell)
	drops := int(p.Strength * 0.2 * dropBlock * dropBlock / dropPasses)
	blocks := n/dropBlock + 2
	for pass := range dropPasses {
		// Shift the blocks each time, so their edges don't show.
		shiftX, shiftY := (pass*53)%dropBlock, (pass*89)%dropBlock
		for colour := range 4 {
			var list [][2]int
			for by := colour / 2; by < blocks; by += 2 {
				for bx := colour % 2; bx < blocks; bx += 2 {
					list = append(list, [2]int{bx, by})
				}
			}
			part, parts := float64(pass*4+colour), float64(dropPasses*4)
			err := Parallel(ctx, len(list), counted(ctx, len(list), from+(to-from)*part/parts, from+(to-from)*(part+1)/parts, func(i int) {
				b := list[i]
				r := rand.New(rand.NewPCG(uint64(pass*4+colour), uint64(b[1])<<32|uint64(b[0])))
				x0, y0 := b[0]*dropBlock-shiftX, b[1]*dropBlock-shiftY
				for range drops {
					x, y := float32(x0)+r.Float32()*dropBlock, float32(y0)+r.Float32()*dropBlock
					drop(h, n, x, y, water)
				}
			}))
			if err != nil {
				return err
			}
		}
	}
	for i := range h {
		h[i] *= float32(cell)
	}
	return ctx.Err()
}

// drop follows one drop from x, y until it dries up, leaves or reaches the sea.
func drop(h []float32, n int, x, y, water float32) {
	const (
		inertia  = 0.1
		carry    = 3.0
		take     = 0.15
		leave    = 0.2
		dry      = 0.985
		leastFal = 0.01
	)
	edge := float32(n - 2)
	if !(x >= 1 && y >= 1 && x < edge && y < edge) {
		return
	}
	var dirX, dirY, soil float32
	speed, wet := float32(1), float32(1)
	for range dropLife {
		cx, cy := int(x), int(y)
		u, v := x-float32(cx), y-float32(cy)
		i := cy*n + cx
		sw, se, nw, ne := h[i], h[i+1], h[i+n], h[i+n+1]
		here := (sw*(1-u)+se*u)*(1-v) + (nw*(1-u)+ne*u)*v
		gx, gy := (se-sw)*(1-v)+(ne-nw)*v, (nw-sw)*(1-u)+(ne-se)*u
		dirX, dirY = dirX*inertia-gx*(1-inertia), dirY*inertia-gy*(1-inertia)
		l := float32(math.Sqrt(float64(dirX*dirX + dirY*dirY)))
		if l < 1e-6 {
			return
		}
		dirX, dirY = dirX/l, dirY/l
		x, y = x+dirX, y+dirY
		if !(x >= 1 && y >= 1 && x < edge && y < edge) {
			return
		}
		kx, ky := int(x), int(y)
		a, b := x-float32(kx), y-float32(ky)
		k := ky*n + kx
		there := (h[k]*(1-a)+h[k+1]*a)*(1-b) + (h[k+n]*(1-a)+h[k+n+1]*a)*b
		fall := here - there
		can := max(fall, leastFal) * speed * wet * carry
		if here < water {
			can = 0 // still water carries nothing
		}
		if soil > can || fall < 0 {
			give := (soil - can) * leave
			if fall < 0 {
				give = min(-fall, soil) // fill the hollow
			}
			soil -= give
			h[i] += give * (1 - u) * (1 - v)
			h[i+1] += give * u * (1 - v)
			h[i+n] += give * (1 - u) * v
			h[i+n+1] += give * u * v
			if here < water && soil < 1e-4 {
				return
			}
		} else {
			got := min((can-soil)*take, fall/2)
			// Nothing comes in over the edge to make up for what leaves there.
			got *= min(1, min(x, y, edge-x, edge-y)/16)
			soil += got
			// Take it from round about, or the drops dig slots.
			for j := range dropBrush {
				q := &dropBrush[j]
				ax, ay := cx+q.dx, cy+q.dy
				if ax >= 0 && ay >= 0 && ax < n && ay < n {
					h[ay*n+ax] -= got * q.w
				}
			}
		}
		speed = float32(math.Sqrt(float64(max(0, speed*speed+fall*4))))
		speed = min(speed, 4)
		wet *= dry
	}
}

type brushPoint struct {
	dx, dy int
	w      float32
}

var dropBrush = func() (out []brushPoint) {
	sum := 0.0
	for dy := -dropRadius; dy <= dropRadius; dy++ {
		for dx := -dropRadius; dx <= dropRadius; dx++ {
			if w := dropRadius + 0.5 - math.Hypot(float64(dx), float64(dy)); w > 0 {
				out = append(out, brushPoint{dx, dy, float32(w)})
				sum += w
			}
		}
	}
	for i := range out {
		out[i].w /= float32(sum)
	}
	return out
}()
