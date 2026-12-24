package terrain

import "math"

// noise is seeded two-dimensional gradient noise. Values are roughly -1 to 1.
type noise uint64

// layer returns an independent noise field derived from the same seed.
func (n noise) layer(i uint64) noise { return noise(mix(uint64(n) + i*0x9e3779b97f4a7c15)) }

func mix(z uint64) uint64 {
	z = (z ^ z>>30) * 0xbf58476d1ce4e5b9
	z = (z ^ z>>27) * 0x94d049bb133111eb
	return z ^ z>>31
}

var gradients = func() (g [256][2]float64) {
	for i := range g {
		s, c := math.Sincos(2 * math.Pi * float64(i) / float64(len(g)))
		g[i] = [2]float64{c, s}
	}
	return g
}()

func (n noise) corner(ix, iy int64, dx, dy float64) float64 {
	h := mix(uint64(n) ^ uint64(ix)*0x9e3779b97f4a7c15 ^ uint64(iy)*0xc2b2ae3d27d4eb4f)
	g := &gradients[h>>56]
	return g[0]*dx + g[1]*dy
}

func (n noise) at(x, y float64) float64 {
	fx, fy := math.Floor(x), math.Floor(y)
	ix, iy := int64(fx), int64(fy)
	dx, dy := x-fx, y-fy
	u := dx * dx * dx * (dx*(dx*6-15) + 10)
	v := dy * dy * dy * (dy*(dy*6-15) + 10)
	south := lerp(n.corner(ix, iy, dx, dy), n.corner(ix+1, iy, dx-1, dy), u)
	north := lerp(n.corner(ix, iy+1, dx, dy-1), n.corner(ix+1, iy+1, dx-1, dy-1), u)
	return lerp(south, north, v) * math.Sqrt2
}

// octave moves a point into octave i, which has its own seeded offset and
// angle. Without them every octave would be zero at the same points, giving
// maps a visible grid.
func (n noise) octave(i int, x, y float64) (noise, float64, float64) {
	l := n.layer(uint64(i))
	turn := gradients[mix(uint64(l)+1)>>56]
	scale := float64(int(1) << i)
	x, y = x*scale, y*scale
	return l, x*turn[0] - y*turn[1] + unit(l, 2)*256, x*turn[1] + y*turn[0] + unit(l, 3)*256
}

// unit returns a number from 0 to 1 derived from the seed.
func unit(n noise, i uint64) float64 { return float64(mix(uint64(n)+i)>>11) / (1 << 53) }

// fractal sums octaves of noise. gain is how much of each octave's strength
// the next, finer one keeps.
func (n noise) fractal(x, y, gain float64, octaves int) float64 {
	sum, amp, total := 0.0, 1.0, 0.0
	for i := range octaves {
		l, u, v := n.octave(i, x, y)
		sum += amp * l.at(u, v)
		total += amp
		amp *= gain
	}
	return sum / total
}

// ridged sums octaves folded at zero, which turns crossings into sharp crests.
// Finer octaves are strongest on the crests, so valleys stay smooth. The
// result is 0 to 1.
func (n noise) ridged(x, y, gain float64, octaves int) float64 {
	sum, amp, total, weight := 0.0, 1.0, 0.0, 1.0
	for i := range octaves {
		l, u, v := n.octave(i, x, y)
		r := 1 - min(1, math.Abs(l.at(u, v)))
		r *= r
		sum += amp * weight * r
		total += amp
		weight = min(1, r*1.6)
		amp *= gain
	}
	return sum / total
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

func smoothstep(lo, hi, x float64) float64 {
	t := max(0, min(1, (x-lo)/(hi-lo)))
	return t * t * (3 - 2*t)
}
