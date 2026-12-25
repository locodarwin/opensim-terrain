package terrain

// CurvePoints is how many heights a curve sets, evenly spaced between the
// lowest and highest points, which stay where they are.
const CurvePoints = 4

// curve returns a smooth rising function from 0-1 to 0-1 through the given
// points. It never overshoots them (Fritsch and Carlson's method).
func curve(points []float64) func(float64) float64 {
	y := append(append([]float64{0}, points...), 1)
	n := len(y) - 1
	rise := make([]float64, n)
	for i := range rise {
		rise[i] = y[i+1] - y[i]
	}
	slope := make([]float64, n+1)
	slope[0], slope[n] = rise[0], rise[n-1]
	for i := 1; i < n; i++ {
		if rise[i-1] > 0 && rise[i] > 0 {
			slope[i] = 2 * rise[i-1] * rise[i] / (rise[i-1] + rise[i])
		}
	}
	return func(v float64) float64 {
		v *= float64(n)
		i := max(0, min(n-1, int(v)))
		t := v - float64(i)
		u := 1 - t
		return y[i]*(1+2*t)*u*u + slope[i]*t*u*u + y[i+1]*t*t*(3-2*t) - slope[i+1]*t*t*u
	}
}
