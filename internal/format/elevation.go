package format

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// HGT is the format of the Shuttle Radar Topography Mission.
const HGT = "hgt"

// Elevation is measured heights of a piece of the real world. It reads what it
// needs from the file each time, because the file can be very large.
type Elevation struct {
	W, H        int     // samples
	East, North float64 // metres from one sample to the next
	Low, High   float64 // metres, as far as the overview shows
	Void        float64 // the share without data, from 0 to 1
	Place       string  // where it is, if the file says
	// The middle of the part that has data, as shares of the whole from the
	// south-west.
	MiddleEast, MiddleNorth float64

	// The whole of it at a lower resolution, southernmost row first.
	OverviewW, OverviewH int
	Overview             []float32
	Empty                []bool // where the overview had no data

	// window gives samples from x0, y0 as wide by high blocks, each the average of
	// stride samples a side. y runs down from the north. No data is NaN.
	window func(ctx context.Context, f io.ReaderAt, x0, y0, stride, wide, high int) ([]float32, error)
}

// Area says which piece of the world becomes a region, and how.
type Area struct {
	Size    int     `json:"size"`    // the region's size
	East    float64 `json:"east"`    // where its middle is, in real metres from the south-west corner of the data
	North   float64 `json:"north"`   //
	Across  float64 `json:"across"`  // how much of the world it covers, in real metres
	Stretch float64 `json:"stretch"` // how much taller than true to scale
	Sea     bool    `json:"sea"`     // put sea level at Base, instead of the lowest ground
	Base    float64 `json:"base"`
}

const overviewSize = 1024

// finish measures the data by making the overview.
func (e *Elevation) finish(f io.ReaderAt) error {
	stride := max(1, (max(e.W, e.H)+overviewSize-1)/overviewSize)
	e.OverviewW, e.OverviewH = e.W/stride, e.H/stride
	if e.OverviewW < 2 || e.OverviewH < 2 {
		return errors.New("the file is too small to be terrain")
	}
	o, err := e.window(context.Background(), f, 0, 0, stride, e.OverviewW, e.OverviewH)
	if err != nil {
		return err
	}
	e.Overview = make([]float32, len(o))
	e.Empty = make([]bool, len(o))
	voids := 0
	e.Low, e.High = math.Inf(1), math.Inf(-1)
	for i, v := range o {
		x, y := i%e.OverviewW, e.OverviewH-1-i/e.OverviewW
		to := y*e.OverviewW + x
		if v != v {
			voids++
			e.Empty[to] = true
		} else {
			e.Low, e.High = min(e.Low, float64(v)), max(e.High, float64(v))
			e.MiddleEast += float64(x) + 0.5
			e.MiddleNorth += float64(y) + 0.5
		}
		e.Overview[to] = v
	}
	e.Void = float64(voids) / float64(len(o))
	if voids == len(o) {
		return errors.New("the file has no heights in it")
	}
	e.MiddleEast /= float64((len(o) - voids) * e.OverviewW)
	e.MiddleNorth /= float64((len(o) - voids) * e.OverviewH)
	fillVoids(e.Overview, e.OverviewW, e.OverviewH)
	return nil
}

// Most is the largest square the data covers, in metres.
func (e *Elevation) Most() float64 { return min(float64(e.W)*e.East, float64(e.H)*e.North) }

// Fit makes a region's terrain from a piece of the data. A preview has
// Size/step heights a side. f is the file it was opened from. It also returns
// how many heights were limited.
func (e *Elevation) Fit(ctx context.Context, f io.ReaderAt, a Area, step int) (*terrain.Map, int, error) {
	if err := terrain.CheckSize(a.Size); err != nil {
		return nil, 0, err
	}
	most := e.Most()
	if !(a.Across >= min(most, 50) && a.Across <= most*1.001) {
		return nil, 0, fmt.Errorf("the region can cover %.0f to %.0f m of this data", min(most, 50), most)
	}
	if !(a.Stretch >= 0 && a.Stretch <= 100) {
		return nil, 0, errors.New("heights can be stretched 0 to 100 times")
	}
	if !(a.Base >= terrain.MinHeight && a.Base <= terrain.MaxHeight) || a.East != a.East || a.North != a.North {
		return nil, 0, errors.New("the height or position is out of range")
	}
	n := a.Size / step
	// Keep the square inside the data.
	inside := func(middle, total float64) float64 {
		return max(0, min(total-a.Across, middle-a.Across/2))
	}
	west, south := inside(a.East, float64(e.W)*e.East), inside(a.North, float64(e.H)*e.North)
	north := float64(e.H)*e.North - south - a.Across // from the top
	apart := a.Across / float64(n)                   // real metres from one height to the next
	stride := max(1, int(apart/max(e.East, e.North)))
	line := func(from, pitch float64, samples int) (first, count int, taps []tap) {
		scale := apart / pitch
		start := from/pitch + scale/2 - 0.5 // in samples; both are in the middle of their piece of ground
		first = max(0, int(start-scale)-2)
		last := min(samples, int(math.Ceil(start+float64(n)*scale+scale))+3)
		count = max(1, (last-first)/stride)
		s := float64(stride)
		return first, count, spread(count, n, (start-float64(first)-(s-1)/2)/s, scale/s)
	}
	x0, w, across := line(west, e.East, e.W)
	y0, h, down := line(north, e.North, e.H)
	if w < 2 || h < 2 {
		return nil, 0, errors.New("this area is too small for the detail in the data")
	}
	piece, err := e.window(ctx, f, x0, y0, stride, w, h)
	if err != nil {
		return nil, 0, err
	}
	if !fillVoids(piece, w, h) {
		return nil, 0, errors.New("there is no data in this area")
	}
	heights, err := resample(ctx, w, across, down, h, func(x, y int) float32 { return piece[y*w+x] })
	if err != nil {
		return nil, 0, err
	}
	out := terrain.New(n, n)
	low := math.Inf(1)
	for _, v := range heights {
		low = min(low, float64(v))
	}
	if a.Sea {
		low = 0
	}
	scale := a.Stretch * float64(a.Size) / a.Across
	limited := 0
	for y := range n {
		for x := range n {
			v := a.Base + (float64(heights[(n-1-y)*n+x])-low)*scale
			c := max(terrain.MinHeight, min(terrain.MaxHeight, v))
			if c != v {
				limited++
			}
			out.Heights[y*n+x] = float32(c)
		}
	}
	if a.Sea { // measured seas are flat, at sea level
		err = terrain.SeaFloor(ctx, out, a.Base, step)
	}
	return out, limited, err
}

// fillVoids gives places without data heights that lead smoothly from those
// around them. It is false if there is no data at all.
func fillVoids(h []float32, w, high int) bool {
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
	fillVoids(half, hw, hh)
	for i, v := range h {
		if v == v {
			continue
		}
		fx, fy := max(0, float32(i%w)/2-0.25), max(0, float32(i/w)/2-0.25)
		x, y := int(fx), int(fy)
		x1, y1 := min(x+1, hw-1), min(y+1, hh-1)
		fx, fy = fx-float32(x), fy-float32(y)
		h[i] = (half[y*hw+x]*(1-fx)+half[y*hw+x1]*fx)*(1-fy) + (half[y1*hw+x]*(1-fx)+half[y1*hw+x1]*fx)*fy
	}
	return true
}

// blocks makes a window function from one that gives single samples.
func blocks(each func(ctx context.Context, file io.ReaderAt, x0, y0, w, h int, f func(x, y int, v float32)) error) func(ctx context.Context, file io.ReaderAt, x0, y0, stride, wide, high int) ([]float32, error) {
	return func(ctx context.Context, file io.ReaderAt, x0, y0, stride, wide, high int) ([]float32, error) {
		out := make([]float32, wide*high)
		if stride == 1 {
			err := each(ctx, file, x0, y0, wide, high, func(x, y int, v float32) { out[(y-y0)*wide+x-x0] = v })
			return out, err
		}
		// A few rows of blocks at a time, so little is in memory at once.
		const rows = 64
		w := wide * stride
		part := make([]float32, w*rows*stride)
		for top := 0; top < high; top += rows {
			n := min(rows, high-top)
			from := y0 + top*stride
			err := each(ctx, file, x0, from, w, n*stride, func(x, y int, v float32) { part[(y-from)*w+x-x0] = v })
			if err != nil {
				return nil, err
			}
			err = terrain.Parallel(ctx, n, func(row int) {
				for x := range wide {
					var sum float64
					var count int
					for j := range stride {
						for _, v := range part[(row*stride+j)*w+x*stride:][:stride] {
							if v == v {
								sum += float64(v)
								count++
							}
						}
					}
					out[(top+row)*wide+x] = float32(sum / float64(count)) // none gives NaN
				}
			})
			if err != nil {
				return nil, err
			}
		}
		return out, nil
	}
}

// degree is how many metres a degree of longitude and of latitude are at a
// latitude.
func degree(lat float64) (east, north float64) {
	r := lat * math.Pi / 180
	return 111412.84*math.Cos(r) - 93.5*math.Cos(3*r) + 0.118*math.Cos(5*r),
		111132.92 - 559.82*math.Cos(2*r) + 1.175*math.Cos(4*r)
}

func place(south, west, north, east float64) string {
	one := func(v float64, plus, minus string) string {
		if v < 0 {
			v, plus = -v, minus
		}
		return strconv.FormatFloat(math.Round(v*1000)/1000, 'f', -1, 64) + "° " + plus
	}
	return fmt.Sprintf("%s to %s, %s to %s", one(south, "N", "S"), one(north, "N", "S"), one(west, "E", "W"), one(east, "E", "W"))
}

var hgtName = regexp.MustCompile(`(?i)([NS])(\d{1,2})([EW])(\d{1,3})`)

// decodeHGT reads a square degree of 16-bit heights in metres.
func decodeHGT(name string, f io.ReaderAt, size int64) (*Grid, error) {
	w := int(math.Round(math.Sqrt(float64(size / 2))))
	h := w
	if size == 1801*3601*2 { // far from the equator there are fewer to a row
		w, h = 1801, 3601
	}
	if w < 2 || w > 20000 || int64(w)*int64(h)*2 != size {
		return nil, errors.New("the .hgt file isn't a usual size, so it may be cut short")
	}
	e := &Elevation{W: w, H: h}
	g := &Grid{Kind: HGT, Metres: true, Elevation: e}
	lat := 0.0
	if m := hgtName.FindStringSubmatch(filepath.Base(name)); m != nil {
		south, _ := strconv.ParseFloat(m[2], 64)
		west, _ := strconv.ParseFloat(m[4], 64)
		if strings.EqualFold(m[1], "S") {
			south = -south
		}
		if strings.EqualFold(m[3], "W") {
			west = -west
		}
		if south > 89 || south < -90 {
			return nil, errors.New("the file's name gives a latitude that doesn't exist")
		}
		lat = south + 0.5
		e.Place = place(south, west, south+1, west+1)
	} else {
		g.Note = "The file's name doesn't say where it is, such as N46W122.hgt, so its width is a guess."
	}
	perEast, perNorth := degree(lat)
	e.East, e.North = perEast/float64(w-1), perNorth/float64(h-1)
	e.window = blocks(func(ctx context.Context, f io.ReaderAt, x0, y0, wide, high int, put func(x, y int, v float32)) error {
		problems := make([]error, high)
		err := terrain.Parallel(ctx, high, func(j int) {
			row := make([]byte, wide*2)
			if _, err := f.ReadAt(row, (int64(y0+j)*int64(w)+int64(x0))*2); err != nil && err != io.EOF {
				problems[j] = err
				return
			}
			for i := range wide {
				v := float32(int16(binary.BigEndian.Uint16(row[i*2:])))
				if v == -32768 {
					v = float32(math.NaN())
				}
				put(x0+i, y0+j, v)
			}
		})
		return errors.Join(append(problems, err)...)
	})
	if err := e.finish(f); err != nil {
		return nil, err
	}
	g.W, g.H, g.Low, g.High = w, h, e.Low, e.High
	return g, nil
}

// elevation describes a GeoTIFF of heights. It is nil if the file isn't one.
func (d *ifd) elevation() (*Elevation, error) {
	pitch, tie := d.doubles[33550], d.doubles[33922]
	if m := d.doubles[34264]; len(pitch) < 2 && len(m) >= 8 && m[1] == 0 && m[4] == 0 {
		pitch, tie = []float64{m[0], -m[5]}, []float64{0, 0, 0, m[3], m[7], 0}
	}
	if len(pitch) < 2 || !(pitch[0] > 0) || !(pitch[1] > 0) {
		return nil, nil
	}
	if d.one(277, 1) != 1 || d.one(258, 1) < 16 { // a photograph, not heights
		return nil, nil
	}
	p, err := d.picture()
	if err != nil {
		return nil, err
	}
	keys := map[uint64]uint64{}
	if k := d.tags[34735]; len(k) >= 4 {
		for i := 4; i+3 < len(k); i += 4 {
			if k[i+1] == 0 {
				keys[k[i]] = k[i+3]
			}
		}
	}
	e := &Elevation{W: p.w, H: p.h, East: pitch[0], North: pitch[1]}
	west, north := math.NaN(), math.NaN()
	if len(tie) >= 6 {
		west, north = tie[3]-tie[0]*pitch[0], tie[4]+tie[1]*pitch[1]
	}
	middle := north - float64(p.h)*pitch[1]/2
	units := map[uint64]float64{9001: 1, 9002: 0.3048, 9003: 1200.0 / 3937}
	switch {
	case keys[1024] == 2 || keys[1024] == 0 && pitch[0] < 0.1: // degrees
		if !(math.Abs(middle) < 90) {
			middle = 0
		} else {
			e.Place = place(north-float64(p.h)*pitch[1], west, north, west+float64(p.w)*pitch[0])
		}
		perEast, perNorth := degree(middle)
		e.East, e.North = pitch[0]*perEast, pitch[1]*perNorth
	case keys[3072] == 3857 || keys[3072] == 900913: // web maps grow away from the equator
		if middle == middle {
			grown := math.Cosh(middle / 6378137)
			e.East, e.North = e.East/grown, e.North/grown
		}
	default:
		if u := units[keys[3076]]; u > 0 {
			e.East, e.North = e.East*u, e.North*u
		}
	}
	none := math.NaN()
	if t := strings.TrimRight(strings.TrimSpace(d.texts[42113]), "\x00 "); t != "" {
		if v, err := strconv.ParseFloat(t, 64); err == nil {
			none = v
		}
	}
	tall := float32(1)
	if u := units[keys[4099]]; u > 0 {
		tall = float32(u)
	}
	sample := p.sample
	if p.format == 1 { // whole metres, not brightness
		sample = func(b []byte) float32 { return float32(d.order.Uint16(b)) }
	}
	empty := float32(none)
	p.sample = func(b []byte) float32 {
		v := sample(b)
		// Heights beyond any on Earth also mean there is no data.
		if v == empty || !(v > -12000 && v < 40000) {
			return float32(math.NaN())
		}
		return v * tall
	}
	e.window = blocks(p.each)
	return e, e.finish(d.file)
}
