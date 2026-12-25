package format

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"slices"
	"sync"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// Output is a kind of file a map can be saved as.
type Output struct {
	Ext string
	// OpenSim says whether a region can load it.
	OpenSim bool
	write   func(w io.Writer, m *terrain.Map) error
	// stored is the height that would be read back.
	stored func(m *terrain.Map) func(h float32) float32
}

// Outputs are the kinds of file a map can be saved as, by name.
var Outputs = map[string]Output{
	"r32":  {".r32", true, func(w io.Writer, m *terrain.Map) error { return m.WriteR32(w) }, nil},
	"ter":  {".ter", true, writeTerragen, terragenStored},
	"raw":  {".raw", true, writeLLRaw, llrawStored},
	"png":  {".png", false, writePNG, pngStored},
	"tiff": {".tif", false, writeTIFF, nil},
}

// Loss is what saving a map in some format would lose.
type Loss struct {
	Most    float64 `json:"most"`    // the largest change to a height, in metres
	Changed int     `json:"changed"` // heights that would be off by more than 10 cm
	Low     float64 `json:"low"`     // for images, what black and white stand for
	High    float64 `json:"high"`
}

// Loss measures what saving m this way would lose.
func (o Output) Loss(m *terrain.Map) Loss {
	low, high := imageRange(m)
	l := Loss{Low: low, High: high}
	if o.stored == nil {
		return l
	}
	stored := o.stored(m)
	for _, h := range m.Heights {
		d := math.Abs(float64(stored(h) - h))
		l.Most = max(l.Most, d)
		if d > 0.1 {
			l.Changed++
		}
	}
	return l
}

// Suffix goes in the file's name. For images it records the heights, which the
// file itself can't.
func (o Output) Suffix(m *terrain.Map) string {
	if o.Ext == ".png" {
		low, high := imageRange(m)
		return fmt.Sprintf("_%gm_to_%gm", low, high)
	}
	return ""
}

// Write saves m.
func (o Output) Write(w io.Writer, m *terrain.Map) error {
	b := bufio.NewWriterSize(w, 1<<18)
	if err := o.write(b, m); err != nil {
		return err
	}
	return b.Flush()
}

// llraw lists the heights Second Life's format can hold, lowest first. Each is
// one byte times another over 128, so the steps are uneven.
var llraw = sync.OnceValue(func() (t []llrawHeight) {
	for i := range 256 {
		for j := range 256 {
			t = append(t, llrawHeight{float32(i) * (float32(j) / 128), byte(i), byte(j)})
		}
	}
	slices.SortStableFunc(t, func(a, b llrawHeight) int {
		if a.height < b.height {
			return -1
		} else if a.height > b.height {
			return 1
		}
		return 0
	})
	return t
})

type llrawHeight struct {
	height   float32
	red, grn byte
}

func nearestLLRaw(t []llrawHeight, h float32) llrawHeight {
	i, _ := slices.BinarySearchFunc(t, h, func(e llrawHeight, h float32) int {
		if e.height < h {
			return -1
		}
		return 1
	})
	if i == len(t) || i > 0 && h-t[i-1].height < t[i].height-h {
		i--
	}
	return t[i]
}

func llrawStored(*terrain.Map) func(float32) float32 {
	t := llraw()
	return func(h float32) float32 { return nearestLLRaw(t, h).height }
}

func writeLLRaw(w io.Writer, m *terrain.Map) error {
	t := llraw()
	row := make([]byte, m.W*13)
	for y := m.H - 1; y >= 0; y-- {
		for x := range m.W {
			e := nearestLLRaw(t, m.At(x, y))
			// The other channels are what OpenSim and Second Life write.
			copy(row[x*13:], []byte{e.red, e.grn, 20, 0, 0, 0, 0, 255, 255, 255, 255, e.red, e.grn})
		}
		if _, err := w.Write(row); err != nil {
			return err
		}
	}
	return nil
}

// terragenScale picks the whole-metre middle and range a .ter file stores.
func terragenScale(m *terrain.Map) (base, scale float64) {
	lo, hi := m.Range()
	base = math.Round((float64(lo) + float64(hi)) / 2)
	// Steps run from -32768 to 32767, so the top needs a little more room.
	half := max(base-float64(lo), (float64(hi)-base)*32768/32767)
	return base, max(1, math.Ceil(2*half))
}

func terragenStep(h float32, base, scale float64) int16 {
	return int16(max(-32768, min(32767, math.Round((float64(h)-base)*65536/scale))))
}

func terragenStored(m *terrain.Map) func(float32) float32 {
	base, scale := terragenScale(m)
	return func(h float32) float32 {
		return float32(base + float64(terragenStep(h, base, scale))*scale/65536)
	}
}

func writeTerragen(w io.Writer, m *terrain.Map) error {
	base, scale := terragenScale(m)
	le := binary.LittleEndian
	b := []byte("TERRAGENTERRAIN SIZE")
	b = le.AppendUint32(b, uint32(m.W-1))
	b = le.AppendUint32(append(b, "XPTS"...), uint32(m.W))
	b = le.AppendUint32(append(b, "YPTS"...), uint32(m.H))
	b = append(b, "SCAL"...)
	for range 3 { // a metre to a step, each way
		b = le.AppendUint32(b, math.Float32bits(1))
	}
	b = append(b, "ALTW"...)
	b = le.AppendUint16(b, uint16(int16(scale)))
	b = le.AppendUint16(b, uint16(int16(base)))
	for y := range m.H {
		for x := range m.W {
			b = le.AppendUint16(b, uint16(terragenStep(m.At(x, y), base, scale)))
		}
		if _, err := w.Write(b); err != nil {
			return err
		}
		b = b[:0]
	}
	_, err := io.WriteString(w, "EOF ")
	return err
}

// imageRange is what black and white stand for: the map's range in whole
// metres, so the numbers are easy to retype.
func imageRange(m *terrain.Map) (low, high float64) {
	lo, hi := m.Range()
	low, high = math.Floor(float64(lo)), math.Ceil(float64(hi))
	if low == high {
		high++
	}
	return low, high
}

func grey(h float32, low, high float64) uint16 {
	return uint16(math.Round(max(0, min(1, (float64(h)-low)/(high-low))) * 65535))
}

func pngStored(m *terrain.Map) func(float32) float32 {
	low, high := imageRange(m)
	return func(h float32) float32 {
		return float32(low + float64(grey(h, low, high))/65535*(high-low))
	}
}

func writePNG(w io.Writer, m *terrain.Map) error {
	low, high := imageRange(m)
	img := image.NewGray16(image.Rect(0, 0, m.W, m.H))
	for y := range m.H {
		row := img.Pix[(m.H-1-y)*img.Stride:]
		for x := range m.W {
			binary.BigEndian.PutUint16(row[x*2:], grey(m.At(x, y), low, high))
		}
	}
	e := png.Encoder{CompressionLevel: png.BestSpeed}
	return e.Encode(w, img)
}

// writeTIFF saves 32-bit heights in metres, uncompressed, which every program
// that reads floating-point TIFF files can open.
func writeTIFF(w io.Writer, m *terrain.Map) error {
	le := binary.LittleEndian
	type entry struct {
		tag, kind uint16
		value     uint32
	}
	entries := []entry{
		{256, 4, uint32(m.W)}, {257, 4, uint32(m.H)}, {258, 3, 32}, {259, 3, 1}, {262, 3, 1},
		{273, 4, 0}, {277, 3, 1}, {278, 4, uint32(m.H)}, {279, 4, uint32(m.W * m.H * 4)}, {284, 3, 1}, {339, 3, 3},
	}
	start := 8 + 2 + 12*len(entries) + 4
	b := append([]byte("II*\x00"), 8, 0, 0, 0)
	b = le.AppendUint16(b, uint16(len(entries)))
	for _, e := range entries {
		if e.tag == 273 {
			e.value = uint32(start)
		}
		b = le.AppendUint16(b, e.tag)
		b = le.AppendUint16(b, e.kind)
		b = le.AppendUint32(b, 1)
		b = le.AppendUint32(b, e.value)
	}
	b = le.AppendUint32(b, 0)
	for y := m.H - 1; y >= 0; y-- {
		for x := range m.W {
			b = le.AppendUint32(b, math.Float32bits(m.At(x, y)))
		}
		if _, err := w.Write(b); err != nil {
			return err
		}
		b = b[:0]
	}
	return nil
}
