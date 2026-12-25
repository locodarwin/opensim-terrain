package server

import (
	"encoding/binary"
	"image"
	"image/color"
	"io"
	"math"
)

const thumbSize = 256

// mapThumbnail draws a saved map. It reads only the rows it needs.
func mapThumbnail(r io.ReaderAt, size int, water float64) (image.Image, error) {
	step := size / thumbSize
	row := make([]byte, size*4)
	// One extra row and column, repeated, to measure slopes at the edges.
	const n = thumbSize + 1
	h := make([]float64, n*n)
	for y := range n {
		if _, err := r.ReadAt(row, int64(min(y*step, size-1))*int64(len(row))); err != nil && err != io.EOF {
			return nil, err
		}
		for x := range n {
			h[y*n+x] = float64(math.Float32frombits(binary.LittleEndian.Uint32(row[min(x*step, size-1)*4:])))
		}
	}
	return thumbnail(h, thumbSize, float64(step), water), nil
}

// thumbnail draws a map from above, north at the top, lit from the north-west.
// h has one more row and column than the picture, to measure slopes with; its
// heights are step metres apart.
func thumbnail(h []float64, side int, step, water float64) image.Image {
	n := side + 1
	mix := func(a, b [3]float64, t float64) [3]float64 {
		t = max(0, min(1, t))
		for i := range a {
			a[i] += (b[i] - a[i]) * t
		}
		return a
	}
	img := image.NewRGBA(image.Rect(0, 0, side, side))
	for y := range side {
		for x := range side {
			here := h[y*n+x]
			dx, dy := (here-h[y*n+x+1])/step, (here-h[(y+1)*n+x])/step
			up := 1 / math.Sqrt(dx*dx+dy*dy+1)
			sun := max(0, (-0.55*dx+0.45*dy+0.62)*up)
			above := here - water
			c := mix([3]float64{98, 128, 62}, [3]float64{140, 150, 90}, above/90)
			c = mix(c, [3]float64{128, 121, 112}, (1-up-0.13)/0.19)
			c = mix(c, [3]float64{236, 240, 246}, (above-120)/40)
			c = mix([3]float64{205, 188, 142}, c, (above-1)/2.5)
			light := 0.45 + 0.8*sun
			if above < 0 {
				c = mix([3]float64{122, 164, 176}, [3]float64{52, 96, 122}, -above/18)
				light = 0.75 + 0.35*sun
			}
			px := func(v float64) uint8 { return uint8(max(0, min(255, v*light))) }
			img.SetRGBA(x, side-1-y, color.RGBA{px(c[0]), px(c[1]), px(c[2]), 255})
		}
	}
	return img
}
