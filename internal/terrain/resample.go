package terrain

import (
	"context"
	"math"
)

// Stretch resamples a w by h grid, read through at, to toW by toH.
func Stretch(ctx context.Context, w, h, toW, toH int, at func(x, y int) float32) ([]float32, error) {
	return Resample(ctx, w, weights(w, toW), weights(h, toH), h, at)
}

// Resample mixes a grid of w by h samples into one for each pair of taps.
func Resample(ctx context.Context, w int, across, up []Tap, h int, at func(x, y int) float32) ([]float32, error) {
	toW, toH := len(across), len(up)
	// First across each row, then up each column.
	wide, out := make([]float32, toW*h), make([]float32, toW*toH)
	err := Parallel(ctx, h, func(y int) {
		line := make([]float32, w)
		for x := range line {
			line[x] = at(x, y)
		}
		for x := range toW {
			wide[y*toW+x] = across[x].of(func(i int) float32 { return line[i] })
		}
	})
	if err != nil {
		return nil, err
	}
	return out, Parallel(ctx, toH, func(y int) {
		for x := range toW {
			out[y*toW+x] = up[y].of(func(i int) float32 { return wide[i*toW+x] })
		}
	})
}

// Tap is how one output sample is mixed from input samples.
type Tap struct {
	from  int
	parts []float32
	bound int // for enlarging: the sample just before, so the result can stay between its neighbours
}

func (t Tap) of(at func(i int) float32) float32 {
	if len(t.parts) == 1 {
		return at(t.from)
	}
	var sum float32
	for i, p := range t.parts {
		sum += p * at(t.from+i)
	}
	if t.bound >= 0 {
		a, b := at(t.bound), at(t.bound+1)
		sum = max(min(a, b), min(max(a, b), sum))
	}
	return sum
}

// weights works out how n samples become size of them, with both ends lined
// up. Enlarging draws a smooth curve through the samples; shrinking averages.
func weights(n, size int) []Tap {
	return Spread(n, size, 0, float64(n-1)/float64(size-1))
}

// Spread works out how to take size samples from n, the first at start and
// then every scale.
func Spread(n, size int, start, scale float64) []Tap {
	taps := make([]Tap, size)
	for i := range taps {
		at := max(0, min(float64(n-1), start+float64(i)*scale))
		if scale == 1 && at == math.Trunc(at) {
			taps[i] = Tap{from: int(at), parts: []float32{1}, bound: -1}
			continue
		}
		var from, to int
		var weight func(j int) float64
		bound := -1
		if scale <= 1 {
			bound = min(n-2, int(at))
			from, to = bound-1, bound+2
			weight = func(j int) float64 { // Catmull-Rom
				d := math.Abs(at - float64(j))
				if d < 1 {
					return 1.5*d*d*d - 2.5*d*d + 1
				}
				return max(0, 2-d) * max(0, 2-d) * (1 - d) / 2
			}
		} else {
			from, to = int(math.Ceil(at-scale)), int(math.Floor(at+scale))
			weight = func(j int) float64 { return max(1e-9, 1-math.Abs(at-float64(j))/scale) }
		}
		from, to = max(0, from), min(n-1, to)
		parts, sum := make([]float32, to-from+1), 0.0
		for j := range parts {
			sum += weight(from + j)
		}
		for j := range parts {
			parts[j] = float32(weight(from+j) / sum)
		}
		taps[i] = Tap{from, parts, bound}
	}
	return taps
}

// FillVoids gives places without data heights that lead smoothly from those
// around them. It is false if there is no data at all.
func FillVoids(h []float32, w, high int) bool {
	voids := 0
	for _, v := range h {
		if v != v {
			voids++
		}
	}
	if voids == 0 {
		return true
	}
	if voids == len(h) {
		return false
	}
	// Average what there is into half the size, fill that, and take from it.
	hw, hh := (w+1)/2, (high+1)/2
	half := make([]float32, hw*hh)
	for y := range hh {
		for x := range hw {
			var sum, n float32
			for j := y * 2; j < min(high, y*2+2); j++ {
				for i := x * 2; i < min(w, x*2+2); i++ {
					if v := h[j*w+i]; v == v {
						sum, n = sum+v, n+1
					}
				}
			}
			half[y*hw+x] = sum / n // none gives NaN
		}
	}
	FillVoids(half, hw, hh)
	hole := make([]int, 0, voids)
	for i, v := range h {
		if v == v {
			continue
		}
		hole = append(hole, i)
		fx, fy := max(0, float32(i%w)/2-0.25), max(0, float32(i/w)/2-0.25)
		x, y := int(fx), int(fy)
		x1, y1 := min(x+1, hw-1), min(y+1, hh-1)
		fx, fy = fx-float32(x), fy-float32(y)
		h[i] = (half[y*hw+x]*(1-fx)+half[y*hw+x1]*fx)*(1-fy) + (half[y1*hw+x]*(1-fx)+half[y1*hw+x1]*fx)*fy
	}
	// Let each place settle between its neighbours, which takes out the corners.
	for range 12 {
		for _, i := range hole {
			x, y := i%w, i/w
			sum, n := float32(0), float32(0)
			for _, j := range [4][2]int{{x - 1, y}, {x + 1, y}, {x, y - 1}, {x, y + 1}} {
				if j[0] >= 0 && j[1] >= 0 && j[0] < w && j[1] < high {
					sum, n = sum+h[j[1]*w+j[0]], n+1
				}
			}
			h[i] = sum / n
		}
	}
	return true
}
