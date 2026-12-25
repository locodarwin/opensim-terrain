package format

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

var errTIFF = errors.New("the TIFF file is damaged")

type ifd struct {
	data  []byte
	order binary.ByteOrder
	tags  map[uint16][]uint64
}

// readIFD reads the tags of a TIFF file's first image.
func readIFD(data []byte) (*ifd, error) {
	d := &ifd{data: data, order: binary.LittleEndian, tags: map[uint16][]uint64{}}
	if len(data) < 8 {
		return nil, errTIFF
	}
	if data[0] == 'M' {
		d.order = binary.BigEndian
	}
	at := uint64(d.order.Uint32(data[4:]))
	if at+2 > uint64(len(data)) {
		return nil, errTIFF
	}
	count := uint64(d.order.Uint16(data[at:]))
	if at+2+count*12 > uint64(len(data)) {
		return nil, errTIFF
	}
	for i := range count {
		e := data[at+2+i*12:]
		tag, kind, n := d.order.Uint16(e), d.order.Uint16(e[2:]), uint64(d.order.Uint32(e[4:]))
		size := map[uint16]uint64{1: 1, 3: 2, 4: 4, 5: 8}[kind]
		if size == 0 || n > uint64(len(data)) {
			continue
		}
		v := e[8:12]
		if size*n > 4 {
			from := uint64(d.order.Uint32(v))
			if from+size*n > uint64(len(data)) {
				continue
			}
			v = data[from : from+size*n]
		}
		values := make([]uint64, n)
		for j := range values {
			switch kind {
			case 1:
				values[j] = uint64(v[j])
			case 3:
				values[j] = uint64(d.order.Uint16(v[j*2:]))
			case 4:
				values[j] = uint64(d.order.Uint32(v[j*4:]))
			case 5:
				values[j] = uint64(d.order.Uint32(v[j*8:])) / max(1, uint64(d.order.Uint32(v[j*8+4:])))
			}
		}
		d.tags[tag] = values
	}
	return d, nil
}

func (d *ifd) one(tag uint16, fallback uint64) int {
	if v := d.tags[tag]; len(v) > 0 {
		return int(v[0])
	}
	return int(fallback)
}

// decodeTIFF reads the greyscale kinds that elevation data and terrain tools
// use: 8, 16 and 32-bit whole numbers and 32 and 64-bit floats, in strips or
// tiles, uncompressed or with PackBits, LZW or Deflate.
func decodeTIFF(data []byte) (*Grid, error) {
	d, err := readIFD(data)
	if err != nil {
		return nil, err
	}
	w, h := d.one(256, 0), d.one(257, 0)
	if err := checkSamples(w, h); err != nil {
		return nil, err
	}
	bits, channels, format := d.one(258, 1), d.one(277, 1), d.one(339, 1)
	compression, predictor := d.one(259, 1), d.one(317, 1)
	if channels < 1 || channels > 8 || channels > 1 && d.one(284, 1) != 1 {
		return nil, errors.New("this TIFF keeps its colours apart, which isn't supported; save it as greyscale")
	}
	sample := d.sample(bits, format)
	if sample == nil || d.one(262, 1) == 3 {
		return nil, fmt.Errorf("this kind of TIFF (%d-bit) isn't supported; save it as 16 or 32-bit greyscale", bits)
	}
	// Strips are tiles as wide as the image.
	tw, th := w, min(h, d.one(278, uint64(h)))
	offsets, counts := d.tags[273], d.tags[279]
	if d.tags[322] != nil {
		tw, th = d.one(322, 0), d.one(323, 0)
		offsets, counts = d.tags[324], d.tags[325]
	}
	if tw < 1 || th < 1 || checkSamples(max(2, tw), max(2, th)) != nil {
		return nil, errTIFF
	}
	across, down := (w+tw-1)/tw, (h+th-1)/th
	if len(offsets) < across*down || len(counts) < across*down {
		return nil, errTIFF
	}
	pixel := bits / 8 * channels
	g := &Grid{Kind: TIFF, W: w, H: h, Heights: make([]float32, w*h)}
	for i := range across * down {
		rows := th
		if d.tags[322] == nil {
			rows = min(th, h-i*th) // the last strip can be short
		}
		if offsets[i]+counts[i] > uint64(len(data)) {
			return nil, errTIFF
		}
		b, err := unpack(data[offsets[i]:offsets[i]+counts[i]], compression, tw*rows*pixel)
		if err != nil {
			return nil, err
		}
		if err := d.unpredict(b, predictor, tw, bits/8, channels); err != nil {
			return nil, err
		}
		x0, y0 := i%across*tw, i/across*th
		for y := y0; y < min(h, y0+rows); y++ {
			row := g.Heights[(h-1-y)*w:]
			for x := x0; x < min(w, x0+tw); x++ {
				row[x] = sample(b[((y-y0)*tw+x-x0)*pixel:])
			}
		}
	}
	g.describeTIFF(d, format, bits)
	return g, nil
}

func (d *ifd) sample(bits, format int) func(b []byte) float32 {
	switch {
	case bits == 8 && format == 1:
		return func(b []byte) float32 { return float32(b[0]) / 255 }
	case bits == 16 && format == 1:
		return func(b []byte) float32 { return float32(d.order.Uint16(b)) / 65535 }
	case bits == 16 && format == 2:
		return func(b []byte) float32 { return float32(int16(d.order.Uint16(b))) }
	case bits == 32 && format == 2:
		return func(b []byte) float32 { return float32(int32(d.order.Uint32(b))) }
	case bits == 32 && format == 3:
		return func(b []byte) float32 { return math.Float32frombits(d.order.Uint32(b)) }
	case bits == 64 && format == 3:
		return func(b []byte) float32 { return float32(math.Float64frombits(d.order.Uint64(b))) }
	}
	return nil
}

// describeTIFF works out whether the values are heights.
func (g *Grid) describeTIFF(d *ifd, format, bits int) {
	if format == 1 {
		g.High = 128
		if bits == 8 {
			g.Note = "This image has only 256 levels, so slopes will have small steps."
		}
		return
	}
	g.Metres = true
	if format != 3 {
		return
	}
	lo, hi := float32(math.Inf(1)), float32(math.Inf(-1))
	for _, v := range g.Heights {
		lo, hi = min(lo, v), max(hi, v)
	}
	if lo < 0 || hi > 1 || lo == hi {
		return
	}
	g.Metres, g.Low, g.High = false, 0, 128
	g.Note = "The values run from 0 to 1, so choose the heights they stand for."
	if d.one(282, 0) == g.W && d.one(283, 0) == g.H && d.one(296, 0) == 2 {
		// The way development versions of OpenSim save TIFF files: heights from
		// -256 to 3840 as 0 to 1, southernmost row first.
		g.Low, g.High = -256, 3840
		g.Note = "This looks like a TIFF saved by OpenSim, so it is read the way OpenSim reads it."
		for y := range g.H / 2 {
			a, b := g.Heights[y*g.W:(y+1)*g.W], g.Heights[(g.H-1-y)*g.W:]
			for x := range a {
				a[x], b[x] = b[x], a[x]
			}
		}
	}
}

func unpack(in []byte, compression, size int) ([]byte, error) {
	out := make([]byte, size)
	switch compression {
	case 1:
		if len(in) < size {
			return nil, errTIFF
		}
		copy(out, in)
	case 5:
		if !unpackLZW(in, out) {
			return nil, errTIFF
		}
	case 8, 32946:
		z, err := zlib.NewReader(bytes.NewReader(in))
		if err != nil {
			return nil, errTIFF
		}
		if _, err := io.ReadFull(z, out); err != nil {
			return nil, errTIFF
		}
	case 32773:
		n := 0
		for i := 0; n < size; {
			if i+1 >= len(in) {
				return nil, errTIFF
			}
			c := int(int8(in[i]))
			i++
			switch {
			case c >= 0:
				if i+c+1 > len(in) {
					return nil, errTIFF
				}
				n += copy(out[n:], in[i:i+c+1])
				i += c + 1
			case c > -128:
				for end := min(size, n+1-c); n < end; n++ {
					out[n] = in[i]
				}
				i++
			}
		}
	default:
		return nil, fmt.Errorf("this TIFF's compression (%d) isn't supported; save it uncompressed, or with LZW or Deflate", compression)
	}
	return out, nil
}

// unpackLZW fills out from TIFF's kind of LZW, which moves to longer codes one
// entry sooner than the kind in the standard library.
func unpackLZW(in, out []byte) bool {
	const clear, end = 256, 257
	var prefix [4096]int
	var suffix, first [4096]byte
	var length [4096]int
	for i := range 256 {
		suffix[i], first[i], length[i] = byte(i), byte(i), 1
	}
	next, width, last := 258, 9, -1
	n := 0
	acc, have := uint32(0), 0
	for n < len(out) {
		for have < width {
			if len(in) == 0 {
				return false
			}
			acc = acc<<8 | uint32(in[0])
			in = in[1:]
			have += 8
		}
		code := int(acc >> (have - width) & (1<<width - 1))
		have -= width
		if code == clear {
			next, width, last = 258, 9, -1
			continue
		}
		if code == end {
			return false
		}
		if last < 0 {
			if code > 255 {
				return false
			}
			out[n] = byte(code)
			n++
			last = code
			continue
		}
		if code > next || next > 4095 {
			return false
		}
		c := first[last]
		if code < next {
			c = first[code]
		}
		prefix[next], suffix[next], first[next], length[next] = last, c, first[last], length[last]+1
		next++
		at := n + length[code]
		for k, i := code, at-1; i >= n; i-- {
			if i < len(out) {
				out[i] = suffix[k]
			}
			k = prefix[k]
		}
		n = at
		last = code
		if next >= 1<<width-1 && width < 12 {
			width++
		}
	}
	return true
}

// unpredict undoes the differencing that makes images compress better.
func (d *ifd) unpredict(b []byte, predictor, width, size, channels int) error {
	stride := width * size * channels
	switch {
	case predictor == 1:
	case predictor == 2 && size <= 4:
		for row := b; len(row) >= stride; row = row[stride:] {
			for i := channels * size; i < stride; i += size {
				prev := row[i-channels*size:]
				switch size {
				case 1:
					row[i] += prev[0]
				case 2:
					d.order.PutUint16(row[i:], d.order.Uint16(row[i:])+d.order.Uint16(prev))
				case 4:
					d.order.PutUint32(row[i:], d.order.Uint32(row[i:])+d.order.Uint32(prev))
				}
			}
		}
	case predictor == 3:
		// Bytes are grouped by significance, highest first, then differenced.
		line := make([]byte, stride)
		n := width * channels
		for row := b; len(row) >= stride; row = row[stride:] {
			for i := channels; i < stride; i++ {
				row[i] += row[i-channels]
			}
			copy(line, row)
			for i := range n {
				for k := range size {
					to := k
					if d.order == binary.ByteOrder(binary.LittleEndian) {
						to = size - 1 - k
					}
					row[i*size+to] = line[k*n+i]
				}
			}
		}
	default:
		return errTIFF
	}
	return nil
}
