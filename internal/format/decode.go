// Package format reads and writes the height files other programs use, and
// fits what it reads to a region.
package format

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// maxSamples bounds what is decoded: 8192 x 8192.
var maxSamples = 8192 * 8192

// Kinds of file. The raw ones have no header, so what they hold is a guess
// from the file's name and length that a person can correct.
const (
	R32     = "r32"     // 32-bit floats, OpenSim's own
	LLRaw   = "llraw"   // Second Life's 13-channel raw
	Raw16   = "raw16"   // 16-bit, low byte first
	Raw16BE = "raw16be" // 16-bit, high byte first
	Raw8    = "raw8"    // 8-bit
	Terra   = "ter"
	Image   = "image"
	TIFF    = "tiff"
)

// Grid is a decoded file: rows from west to east, southernmost first.
type Grid struct {
	Kind    string
	W, H    int
	Heights []float32
	// Metres means the values are heights. Otherwise they run from 0 to 1 and
	// Low and High suggest what those stand for.
	Metres    bool
	Low, High float64
	// Kinds lists what a file without a header could be.
	Kinds []string
	// Note is something worth telling the person.
	Note string
	// Parts names the regions in an archive that has several.
	Parts []string
	// Water is the region's water level, if the file has it.
	Water float64
	// Elevation is set for a piece of the real world, instead of Heights.
	Elevation *Elevation
}

// How says how to read a file. The zero value means guess.
type How struct {
	Kind  string // for a file without a header, what it holds
	Width int    // and how many samples are in a row
	Part  int    // which of the regions in an archive
}

// Open reads a height file, leaving in it what isn't needed yet. The file has
// to stay for as long as an Elevation from it is used.
func Open(name string, f io.ReaderAt, size int64, how How) (*Grid, error) {
	var head [8]byte
	f.ReadAt(head[:], 0) // a short file is dealt with below
	switch ext := strings.ToLower(filepath.Ext(name)); {
	case ext == ".oar":
		return decodeOAR(f, size, how)
	case ext == ".hgt":
		return decodeHGT(name, f, size)
	case isTIFF(head[:]):
		d, err := readIFD(f, size)
		if err != nil {
			return nil, err
		}
		if e, err := d.elevation(); e != nil || err != nil {
			return &Grid{Kind: TIFF, Metres: true, Elevation: e}, err
		}
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(io.NewSectionReader(f, 0, size), data); err != nil {
		return nil, err
	}
	return Decode(name, data, how.Kind, how.Width)
}

// Decode reads a height file. For files without a header, kind and width say
// how to read it; empty and 0 mean guess.
func Decode(name string, data []byte, kind string, width int) (*Grid, error) {
	var g *Grid
	var err error
	ext := strings.ToLower(filepath.Ext(name))
	switch {
	case bytes.HasPrefix(data, []byte("TERRAGENTERRAIN ")):
		g, err = decodeTerragen(data)
	case isTIFF(data):
		g, err = decodeTIFF(data)
	case bytes.HasPrefix(data, []byte("\x89PNG")), bytes.HasPrefix(data, []byte("\xff\xd8\xff")):
		g, err = decodeImage(data)
	case ext == ".r32" || ext == ".f32" || ext == ".raw" || ext == ".r16" || ext == ".r8":
		g, err = decodeRaw(ext, data, kind, width)
	default:
		return nil, errors.New("this kind of file isn't supported; use .r32, .raw, .ter, .png, .jpg, .tif, .hgt or .oar")
	}
	if err != nil {
		return nil, err
	}
	for _, h := range g.Heights {
		if math.IsNaN(float64(h)) || math.IsInf(float64(h), 0) {
			return nil, errors.New("the file has values that aren't numbers")
		}
	}
	if !g.Metres {
		if low, high, ok := rangeInName(name); ok {
			g.Low, g.High = low, high
			g.Note = "The heights come from the file's name."
		}
	}
	return g, nil
}

var nameRange = regexp.MustCompile(`_(-?\d+(?:\.\d+)?)m_to_(-?\d+(?:\.\d+)?)m`)

// rangeInName finds the heights that this app puts in the names of its images.
func rangeInName(name string) (low, high float64, ok bool) {
	m := nameRange.FindStringSubmatch(name)
	if m == nil {
		return 0, 0, false
	}
	low, _ = strconv.ParseFloat(m[1], 64)
	high, _ = strconv.ParseFloat(m[2], 64)
	return low, high, low < high
}

func checkSamples(w, h int) error {
	if w < 2 || h < 2 {
		return errors.New("the file is too small to be terrain")
	}
	if w > maxSamples/h {
		return fmt.Errorf("the file is %d x %d; the most this app reads is 8192 x 8192", w, h)
	}
	return nil
}

var sampleBytes = map[string]int{R32: 4, LLRaw: 13, Raw16: 2, Raw16BE: 2, Raw8: 1}

func decodeRaw(ext string, data []byte, kind string, width int) (*Grid, error) {
	order := []string{LLRaw, Raw16, R32, Raw8}
	switch ext {
	case ".r32", ".f32":
		order = []string{R32}
	case ".r16":
		order = []string{Raw16}
	case ".r8":
		order = []string{Raw8}
	}
	side := func(kind string) int { // 0 if the file can't be a square of this kind
		n := int(math.Round(math.Sqrt(float64(len(data) / sampleBytes[kind]))))
		if n*n*sampleBytes[kind] != len(data) {
			return 0
		}
		return n
	}
	if kind == "" {
		kind = order[0]
		for _, k := range order {
			if side(k) > 0 && (k != R32 || ext != ".raw" || plausible(data)) {
				kind = k
				break
			}
		}
		if kind == Raw16 && smoother(data, max(width, side(kind))) {
			kind = Raw16BE
		}
	}
	size := sampleBytes[kind]
	if size == 0 {
		return nil, fmt.Errorf("unknown kind of file %q", kind)
	}
	w := width
	if w == 0 {
		w = side(kind)
	}
	if w == 0 {
		return nil, ErrWidth
	}
	if len(data)%(w*size) != 0 {
		return nil, fmt.Errorf("a file of this length can't be %d wide", w)
	}
	h := len(data) / (w * size)
	if err := checkSamples(w, h); err != nil {
		return nil, err
	}
	g := &Grid{Kind: kind, W: w, H: h, Heights: make([]float32, w*h)}
	if ext == ".raw" {
		g.Kinds = []string{LLRaw, Raw16, Raw16BE, R32, Raw8}
	} else if ext == ".r16" {
		g.Kinds = []string{Raw16, Raw16BE}
	}
	northFirst := true
	var sample func(b []byte) float32
	switch kind {
	case R32:
		g.Metres, northFirst = true, false
		sample = func(b []byte) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(b)) }
	case LLRaw:
		g.Metres = true
		sample = func(b []byte) float32 { return float32(b[0]) * (float32(b[1]) / 128) }
	case Raw16:
		sample = func(b []byte) float32 { return float32(binary.LittleEndian.Uint16(b)) / 65535 }
	case Raw16BE:
		sample = func(b []byte) float32 { return float32(binary.BigEndian.Uint16(b)) / 65535 }
	case Raw8:
		sample = func(b []byte) float32 { return float32(b[0]) / 255 }
	}
	for y := range h {
		row := y
		if northFirst {
			row = h - 1 - y
		}
		for x := range w {
			g.Heights[row*w+x] = sample(data[(y*w+x)*size:])
		}
	}
	if !g.Metres {
		g.Low, g.High = 0, 128
	}
	return g, nil
}

// plausible reports whether data could be heights as 32-bit floats. An 8-bit
// file can have the same length.
func plausible(data []byte) bool {
	for i := 0; i+4 <= len(data); i += 4 {
		h := math.Abs(float64(math.Float32frombits(binary.LittleEndian.Uint32(data[i:]))))
		if !(h == 0 || h > 1e-6 && h < 20000) {
			return false
		}
	}
	return true
}

// ErrWidth means the file has no header and isn't square.
var ErrWidth = errors.New("this file doesn't say its size and isn't square; enter its width")

// smoother reports whether 16-bit samples vary less read high byte first.
// Terrain changes gradually, and in the wrong order it looks like static.
func smoother(data []byte, width int) bool {
	var little, big float64
	for i := 2; i+1 < len(data) && i < 1<<21; i += 2 {
		if width > 0 && i/2%width == 0 {
			continue
		}
		little += math.Abs(float64(binary.LittleEndian.Uint16(data[i:])) - float64(binary.LittleEndian.Uint16(data[i-2:])))
		big += math.Abs(float64(binary.BigEndian.Uint16(data[i:])) - float64(binary.BigEndian.Uint16(data[i-2:])))
	}
	return big < little
}

func decodeTerragen(data []byte) (*Grid, error) {
	broken := errors.New("the .ter file is damaged")
	w, h := 0, 0
	for p := 16; p+8 <= len(data); {
		tag, v := string(data[p:p+4]), data[p+4:]
		n := int(int16(binary.LittleEndian.Uint16(v)))
		p += 8
		switch tag {
		case "SIZE":
			w, h = n+1, n+1
		case "XPTS":
			w = n
		case "YPTS":
			h = n
		case "SCAL":
			p += 8
		case "ALTW":
			if err := checkSamples(w, h); err != nil {
				return nil, err
			}
			base := float64(int16(binary.LittleEndian.Uint16(v[2:])))
			if len(data)-p < w*h*2 {
				return nil, broken
			}
			g := &Grid{Kind: Terra, W: w, H: h, Metres: true, Heights: make([]float32, w*h)}
			for i := range g.Heights {
				s := float64(int16(binary.LittleEndian.Uint16(data[p+i*2:])))
				g.Heights[i] = float32(base + s*float64(n)/65536)
			}
			return g, nil
		}
	}
	return nil, broken
}

func decodeImage(data []byte) (*Grid, error) {
	c, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("the image is damaged")
	}
	if err := checkSamples(c.Width, c.Height); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("the image is damaged")
	}
	b := img.Bounds()
	g := &Grid{Kind: Image, W: b.Dx(), H: b.Dy(), Heights: make([]float32, b.Dx()*b.Dy()), High: 128}
	deep := false
	switch img.(type) {
	case *image.Gray16, *image.NRGBA64, *image.RGBA64:
		deep = true
	}
	for y := range g.H {
		row := g.Heights[(g.H-1-y)*g.W:]
		for x := range g.W {
			switch img := img.(type) {
			case *image.Gray:
				row[x] = float32(img.GrayAt(b.Min.X+x, b.Min.Y+y).Y) / 255
			case *image.Gray16:
				row[x] = float32(img.Gray16At(b.Min.X+x, b.Min.Y+y).Y) / 65535
			default:
				// Brightness as OpenSim measures it, ignoring transparency.
				c := color.NRGBA64Model.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA64)
				row[x] = (float32(max(c.R, c.G, c.B)) + float32(min(c.R, c.G, c.B))) / 2 / 65535
			}
		}
	}
	if !deep {
		g.Note = "This image has only 256 levels, so slopes will have small steps."
	}
	return g, nil
}
