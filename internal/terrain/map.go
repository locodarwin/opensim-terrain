// Package terrain holds heightmaps, the generators that make them and the
// file formats OpenSim reads.
package terrain

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
)

// Limits OpenSim puts on regions and terrain heights.
const (
	SizeStep  = 256
	MaxSize   = 4096
	MinHeight = -100
	MaxHeight = 4000
)

// Map is a heightmap with one height per metre. Heights are stored in rows
// running west to east, starting with the southernmost row, as OpenSim does.
type Map struct {
	W, H    int
	Heights []float32
}

// New returns a map with every height at zero.
func New(w, h int) *Map {
	return &Map{W: w, H: h, Heights: make([]float32, w*h)}
}

// At returns the height x metres east and y metres north of the south-west corner.
func (m *Map) At(x, y int) float32 { return m.Heights[y*m.W+x] }

// Clone copies the map.
func (m *Map) Clone() *Map {
	out := New(m.W, m.H)
	Parallel(context.Background(), m.H, func(y int) { copy(out.Heights[y*m.W:(y+1)*m.W], m.Heights[y*m.W:]) })
	return out
}

// Every is the map with only one height every step metres. At 1 it is m itself.
func (m *Map) Every(step int) *Map {
	if step == 1 {
		return m
	}
	out := New(m.W/step, m.H/step)
	for i := range out.Heights {
		out.Heights[i] = m.At(i%out.W*step, i/out.W*step)
	}
	return out
}

// Range returns the lowest and highest heights.
func (m *Map) Range() (lo, hi float32) {
	lo, hi = float32(math.Inf(1)), float32(math.Inf(-1))
	for _, h := range m.Heights {
		lo, hi = min(lo, h), max(hi, h)
	}
	return lo, hi
}

// CheckSize reports whether OpenSim supports a square region of this size.
func CheckSize(size int) error {
	if size < SizeStep || size > MaxSize || size%SizeStep != 0 {
		return fmt.Errorf("size must be a multiple of %d from %d to %d", SizeStep, SizeStep, MaxSize)
	}
	return nil
}

// ReadR32 reads a square .r32 file of a known size.
func ReadR32(r io.Reader, size int) (*Map, error) {
	m := New(size, size)
	buf := make([]byte, size*4)
	for y := range size {
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		row := m.Heights[y*size : (y+1)*size]
		for x := range row {
			row[x] = math.Float32frombits(binary.LittleEndian.Uint32(buf[x*4:]))
		}
	}
	return m, nil
}

// WriteR32 writes the map as an OpenSim .r32 file: 32-bit little-endian
// floats, southernmost row first, with no header.
func (m *Map) WriteR32(w io.Writer) error {
	const chunk = 1 << 16
	buf := make([]byte, 0, chunk*4)
	for rest := m.Heights; len(rest) > 0; {
		n := min(chunk, len(rest))
		buf = buf[:0]
		for _, h := range rest[:n] {
			buf = binary.LittleEndian.AppendUint32(buf, math.Float32bits(h))
		}
		if _, err := w.Write(buf); err != nil {
			return err
		}
		rest = rest[n:]
	}
	return nil
}
