package terrain

import (
	"context"
	"math"
)

// Area is a set of places on a square map: one bit for each metre, lowest bit
// first, in the same order as heights. A nil Area is empty.
type Area []byte

// AreaBytes is how long an Area for a map of this size is.
func AreaBytes(size int) int { return size * size / 8 }

// Has reports whether the area holds place i.
func (a Area) Has(i int) bool { return a != nil && a[i>>3]>>(i&7)&1 != 0 }

// Merge puts next into base wherever open allows, fading in over blend metres
// from the places it doesn't. A preview has fewer heights than the map has
// metres; step is how many metres apart they are. open takes the place of a
// height on the full map.
func Merge(ctx context.Context, base, next *Map, step int, blend float64, open func(i int) bool) error {
	n := next.W
	full := n * step
	// How far each place is from the nearest closed one: first along its column,
	// then, from those, in any direction.
	const far = 1 << 20
	column := make([]float32, n*n)
	err := Parallel(ctx, n, func(x int) {
		d := float32(far)
		for y := range n {
			if d++; !open(y*step*full + x*step) {
				d = 0
			}
			column[y*n+x] = d
		}
		d = far
		for y := n - 1; y >= 0; y-- {
			d = min(d+1, column[y*n+x])
			column[y*n+x] = d
		}
	})
	if err != nil {
		return err
	}
	return Parallel(ctx, n, func(y int) {
		d := nearest(column[y*n : (y+1)*n])
		for x := range n {
			i := y*n + x
			w := 1.0
			if d[x] == 0 {
				w = 0
			} else if blend > 0 {
				w = smoothstep(0, blend, math.Sqrt(d[x])*float64(step))
			}
			next.Heights[i] = float32(lerp(float64(base.Heights[i]), float64(next.Heights[i]), w))
			if w == 0 {
				next.Heights[i] = base.Heights[i] // exactly
			}
		}
	})
}

// nearest gives, for each x, the least of (x-i)² + g[i]². It keeps the lowest
// of the parabolas that stand at each i.
func nearest(g []float32) []float64 {
	n := len(g)
	out := make([]float64, n)
	at, from := make([]int, n), make([]float64, n+1) // parabola k is lowest from from[k] to from[k+1]
	sq := func(i int) float64 { return float64(g[i])*float64(g[i]) + float64(i)*float64(i) }
	k := 0
	from[0], from[1] = math.Inf(-1), math.Inf(1)
	for i := 1; i < n; i++ {
		s := 0.0
		for {
			s = (sq(i) - sq(at[k])) / float64(2*(i-at[k]))
			if s > from[k] {
				break
			}
			k--
		}
		k++
		at[k], from[k], from[k+1] = i, s, math.Inf(1)
	}
	k = 0
	for x := range out {
		for from[k+1] < float64(x) {
			k++
		}
		d := float64(x - at[k])
		out[x] = d*d + float64(g[at[k]])*float64(g[at[k]])
	}
	return out
}
