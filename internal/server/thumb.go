package server

import (
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"io"
	"math"
	"slices"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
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
	return relief(side, side, step, step, water, slices.Max(h), true, func(x, y int) float64 { return h[y*n+x] })
}

// mapPicture draws all of a map, side pixels across.
func mapPicture(m *terrain.Map, side int, water float64, lit bool) image.Image {
	step := float64(m.W) / float64(side)
	_, top := m.Range()
	at := func(i int) int { return min(m.W-1, int((float64(i)+0.5)*step)) }
	if side >= m.W {
		return relief(side, side, step, step, water, float64(top), lit, func(x, y int) float64 { return float64(m.At(at(x), at(y))) })
	}
	// Average the ground under each pixel, so small shapes don't flicker.
	small := make([]float64, (side+1)*(side+1))
	terrain.Parallel(context.Background(), side+1, func(y int) {
		for x := range side + 1 {
			x0, y0 := int(float64(min(x, side-1))*step), int(float64(min(y, side-1))*step)
			x1, y1 := max(x0+1, min(m.W, int(float64(x0)+step))), max(y0+1, min(m.W, int(float64(y0)+step)))
			sum := 0.0
			for j := y0; j < y1; j++ {
				for _, v := range m.Heights[j*m.W+x0 : j*m.W+x1] {
					sum += float64(v)
				}
			}
			small[y*(side+1)+x] = sum / float64((x1-x0)*(y1-y0))
		}
	})
	return relief(side, side, step, step, water, float64(top), lit, func(x, y int) float64 { return small[y*(side+1)+x] })
}

// relief draws ground from above. at gives heights from the south-west corner
// up to and including column w and row h; they are stepX and stepY metres
// apart, and high is the highest. Unlit, it shows only colours, for a model that has lights of its own.
func relief(w, h int, stepX, stepY, water, high float64, lit bool, at func(x, y int) float64) *image.RGBA {
	mix := func(a, b [3]float64, t float64) [3]float64 {
		t = max(0, min(1, t))
		for i := range a {
			a[i] += (b[i] - a[i]) * t
		}
		return a
	}
	// Only the top of the tallest maps is white, as in the 3D view.
	tall := max(1, 0.62*(high-water)/110)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	terrain.Parallel(context.Background(), h, func(y int) {
		for x := range w {
			here := at(x, y)
			dx, dy := (here-at(x+1, y))/stepX, (here-at(x, y+1))/stepY
			up := 1 / math.Sqrt(dx*dx+dy*dy+1)
			sun := max(0, (-0.55*dx+0.45*dy+0.62)*up)
			above := here - water
			c := mix([3]float64{98, 128, 62}, [3]float64{140, 150, 90}, above/tall/90)
			c = mix(c, [3]float64{128, 121, 112}, (1-up-0.13)/0.19)
			c = mix(c, [3]float64{236, 240, 246}, (above/tall-120)/40)
			c = mix([3]float64{205, 188, 142}, c, (above-1)/2.5)
			light := 0.45 + 0.8*sun
			if above < 0 {
				c = mix([3]float64{122, 164, 176}, [3]float64{52, 96, 122}, -above/18)
				light = 0.75 + 0.35*sun
			}
			if !lit {
				light = 1
			}
			px := func(v float64) uint8 { return uint8(max(0, min(255, v*light))) }
			img.SetRGBA(x, h-1-y, color.RGBA{px(c[0]), px(c[1]), px(c[2]), 255})
		}
	})
	return img
}
