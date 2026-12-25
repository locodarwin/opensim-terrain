package format

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

var errTIFF = errors.New("the TIFF file is damaged")

func isTIFF(head []byte) bool {
	for _, magic := range []string{"II*\x00", "MM\x00*", "II+\x00", "MM\x00+"} {
		if bytes.HasPrefix(head, []byte(magic)) {
			return true
		}
	}
	return false
}

type ifd struct {
	file    io.ReaderAt
	size    uint64
	order   binary.ByteOrder
	tags    map[uint16][]uint64
	doubles map[uint16][]float64
	texts   map[uint16]string
}

// read gives a piece of the file, or nil if it isn't all there.
func (d *ifd) read(at, n uint64) []byte {
	if at > d.size || n > d.size-at {
		return nil
	}
	b := make([]byte, n)
	if _, err := d.file.ReadAt(b, int64(at)); err != nil && err != io.EOF {
		return nil
	}
	return b
}

// readIFD reads the tags of a TIFF file's first image.
func readIFD(file io.ReaderAt, size int64) (*ifd, error) {
	d := &ifd{file: file, size: uint64(size), order: binary.LittleEndian,
		tags: map[uint16][]uint64{}, doubles: map[uint16][]float64{}, texts: map[uint16]string{}}
	head := d.read(0, 16)
	if head == nil {
		return nil, errTIFF
	}
	if head[0] == 'M' {
		d.order = binary.BigEndian
	}
	// Files over 4 GB use wider numbers for places in the file.
	big := d.order.Uint16(head[2:]) == 43
	at, entry, inline := uint64(d.order.Uint32(head[4:])), uint64(12), uint64(4)
	word := func(b []byte) uint64 { return uint64(d.order.Uint32(b)) }
	var count uint64
	if big {
		at, entry, inline, word = d.order.Uint64(head[8:]), 20, 8, d.order.Uint64
		b := d.read(at, 8)
		if b == nil {
			return nil, errTIFF
		}
		count, at = d.order.Uint64(b), at+8
	} else {
		b := d.read(at, 2)
		if b == nil {
			return nil, errTIFF
		}
		count, at = uint64(d.order.Uint16(b)), at+2
	}
	if count > 4096 {
		return nil, errTIFF
	}
	all := d.read(at, count*entry)
	if all == nil {
		return nil, errTIFF
	}
	for i := range count {
		e := all[i*entry:]
		tag, kind, n := d.order.Uint16(e), d.order.Uint16(e[2:]), word(e[4:])
		size := map[uint16]uint64{1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 12: 8, 16: 8}[kind]
		if size == 0 || n > d.size/size {
			continue
		}
		v := e[entry-inline : entry]
		if size*n > inline {
			if v = d.read(word(v), size*n); v == nil {
				continue
			}
		}
		if kind == 2 {
			d.texts[tag] = string(v[:n])
			continue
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
			case 12, 16:
				values[j] = d.order.Uint64(v[j*8:])
			}
		}
		if kind == 12 {
			for _, v := range values {
				d.doubles[tag] = append(d.doubles[tag], math.Float64frombits(v))
			}
			continue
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
	d, err := readIFD(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	p, err := d.picture()
	if err != nil {
		return nil, err
	}
	if err := checkSamples(p.w, p.h); err != nil {
		return nil, err
	}
	g := &Grid{Kind: TIFF, W: p.w, H: p.h, Heights: make([]float32, p.w*p.h)}
	err = p.each(context.Background(), d.file, 0, 0, p.w, p.h, func(x, y int, v float32) { g.Heights[(p.h-1-y)*p.w+x] = v })
	if err != nil {
		return nil, err
	}
	g.describeTIFF(d, p.format, p.bits)
	return g, nil
}

// picture is how a TIFF file's samples are laid out: in tiles, or in strips,
// which are tiles as wide as the image.
type picture struct {
	d                                              *ifd
	w, h, tw, th, across                           int
	bits, channels, format, compression, predictor int
	offsets, counts                                []uint64
	sample                                         func(b []byte) float32
}

func (d *ifd) picture() (*picture, error) {
	p := &picture{d: d, w: d.one(256, 0), h: d.one(257, 0), bits: d.one(258, 1), channels: d.one(277, 1), format: d.one(339, 1),
		compression: d.one(259, 1), predictor: d.one(317, 1), offsets: d.tags[273], counts: d.tags[279]}
	if p.w < 2 || p.h < 2 || p.w > 1<<20 || p.h > 1<<20 {
		return nil, errors.New("the size of this TIFF isn't usable")
	}
	if p.channels < 1 || p.channels > 8 || p.channels > 1 && d.one(284, 1) != 1 {
		return nil, errors.New("this TIFF keeps its colours apart, which isn't supported; save it as greyscale")
	}
	p.sample = d.sample(p.bits, p.format)
	if p.sample == nil || d.one(262, 1) == 3 {
		return nil, fmt.Errorf("this kind of TIFF (%d-bit) isn't supported; save it as 16 or 32-bit greyscale", p.bits)
	}
	p.tw, p.th = p.w, min(p.h, d.one(278, uint64(p.h)))
	if d.tags[322] != nil {
		p.tw, p.th = d.one(322, 0), d.one(323, 0)
		p.offsets, p.counts = d.tags[324], d.tags[325]
	}
	if p.tw < 1 || p.th < 1 || checkSamples(max(2, p.tw), max(2, p.th)) != nil {
		return nil, errTIFF
	}
	p.across = (p.w + p.tw - 1) / p.tw
	if n := p.across * ((p.h + p.th - 1) / p.th); len(p.offsets) < n || len(p.counts) < n {
		return nil, errTIFF
	}
	return p, nil
}

// each gives the samples of part of the image, y running down from the top.
// It works on several tiles at once, so put must only touch its own place.
func (p *picture) each(ctx context.Context, f io.ReaderAt, x0, y0, w, h int, put func(x, y int, v float32)) error {
	d := *p.d
	d.file = f
	var list []int
	for ty := y0 / p.th; ty*p.th < y0+h; ty++ {
		for tx := x0 / p.tw; tx*p.tw < x0+w; tx++ {
			list = append(list, ty*p.across+tx)
		}
	}
	pixel := p.bits / 8 * p.channels
	problems := make([]error, len(list))
	err := terrain.Parallel(ctx, len(list), func(k int) {
		i := list[k]
		left, top, rows := i%p.across*p.tw, i/p.across*p.th, p.th
		if p.d.tags[322] == nil {
			rows = min(p.th, p.h-top) // the last strip can be short
		}
		var b []byte
		if p.counts[i] > 0 || p.d.tags[322] == nil {
			raw := d.read(p.offsets[i], p.counts[i])
			if raw == nil {
				problems[k] = errTIFF
				return
			}
			if b, problems[k] = unpack(raw, p.compression, p.tw*rows*pixel); problems[k] != nil {
				return
			}
			if problems[k] = d.unpredict(b, p.predictor, p.tw, p.bits/8, p.channels); problems[k] != nil {
				return
			}
		}
		for y := max(y0, top); y < min(y0+h, top+rows, p.h); y++ {
			for x := max(x0, left); x < min(x0+w, left+p.tw, p.w); x++ {
				if b == nil { // a tile that was left out has no data
					put(x, y, float32(math.NaN()))
					continue
				}
				put(x, y, p.sample(b[((y-top)*p.tw+x-left)*pixel:]))
			}
		}
	})
	return errors.Join(append(problems, err)...)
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
