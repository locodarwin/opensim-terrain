package terrain

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
)

// Piece is ground cut out of a map, to put down somewhere else. Places that
// weren't in it are NaN.
type Piece struct {
	*Map
	Away *Map // how far each place is from the edge of the piece, in metres
}

// Cut takes the area out of a map. The point is the middle of the piece.
func Cut(ctx context.Context, m *Map, a Area) (*Piece, Point, error) {
	west, south, east, north := m.W, m.H, -1, -1
	for i := range m.Heights {
		if a.Has(i) {
			x, y := i%m.W, i/m.W
			west, east, south, north = min(west, x), max(east, x), min(south, y), max(north, y)
		}
	}
	if east < 0 {
		return nil, Point{}, errors.New("nothing is selected")
	}
	p := New(east-west+1, north-south+1)
	for i := range p.Heights {
		at := (south+i/p.W)*m.W + west + i%p.W
		p.Heights[i] = float32(math.NaN())
		if a.Has(at) {
			p.Heights[i] = m.Heights[at]
		}
	}
	piece, err := NewPiece(ctx, p)
	return piece, Point{float64(west+east) / 2, float64(south+north) / 2}, err
}

// NewPiece measures how far everything is from the edge.
func NewPiece(ctx context.Context, m *Map) (*Piece, error) {
	n := max(m.W, m.H) + 2
	d, err := distances(ctx, n, func(x, y int) bool {
		return x < 1 || y < 1 || x > m.W || y > m.H || m.At(x-1, y-1) != m.At(x-1, y-1)
	})
	if err != nil {
		return nil, err
	}
	away := New(m.W, m.H)
	for i := range away.Heights {
		away.Heights[i] = d[(i/m.W+1)*n+i%m.W+1]
	}
	return &Piece{m, away}, nil
}

// Write saves a piece: its width and height, then its heights.
func (p *Piece) Write(w io.Writer) error {
	b := binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(nil, uint32(p.W)), uint32(p.H))
	if _, err := w.Write(b); err != nil {
		return err
	}
	return p.WriteR32(w)
}

// ReadPiece reads a saved piece, trusting nothing in it.
func ReadPiece(ctx context.Context, r io.Reader) (*Piece, error) {
	broken := errors.New("the piece of ground is damaged")
	b := bufio.NewReaderSize(r, 1<<16)
	var head [8]byte
	if _, err := io.ReadFull(b, head[:]); err != nil {
		return nil, broken
	}
	w, h := binary.LittleEndian.Uint32(head[:]), binary.LittleEndian.Uint32(head[4:])
	if w < 1 || h < 1 || w > MaxSize || h > MaxSize {
		return nil, broken
	}
	m := New(int(w), int(h))
	row := make([]byte, w*4)
	some := false
	for i := range m.Heights {
		x := i % m.W
		if x == 0 {
			if _, err := io.ReadFull(b, row); err != nil {
				return nil, broken
			}
		}
		v := math.Float32frombits(binary.LittleEndian.Uint32(row[x*4:]))
		if v == v {
			some = true
			if v < MinHeight || v > MaxHeight {
				return nil, broken
			}
		}
		m.Heights[i] = v
	}
	if !some {
		return nil, broken
	}
	return NewPiece(ctx, m)
}

// piece puts a piece of ground down, turned, mirrored and scaled about its
// middle.
func (f Feature) piece(ctx context.Context, m *Map, step int) error {
	p := f.Piece
	if p == nil || float64(p.W) != f.Width || float64(p.H) != f.Length {
		return errors.New("the piece of ground is missing")
	}
	c := f.Points[0]
	midX, midY := float64(p.W-1)/2, float64(p.H-1)/2
	turn := math.Mod(f.Turn+720, 360)
	if q := turn / 90; f.Scale == 1 && q == math.Trunc(q) {
		// Line its places up with the map's, so nothing is lost.
		rx, ry := midX, midY
		if int(q)%2 == 1 {
			rx, ry = ry, rx
		}
		c = Point{math.Round(c[0]-rx) + rx, math.Round(c[1]-ry) + ry}
	}
	sin, cos := math.Sincos(turn * math.Pi / 180)
	if q := turn / 90; q == math.Trunc(q) {
		sin, cos = math.Round(sin), math.Round(cos)
	}
	// from finds a place on the map in the piece: a height, and how far that is
	// from the edge. Outside it gives false.
	from := func(x, y float64) (h float32, away float64, ok bool) {
		x, y = x-c[0], y-c[1]
		x, y = (x*cos-y*sin)/f.Scale, (x*sin+y*cos)/f.Scale
		if f.Flip {
			x = -x
		}
		x, y = x+midX, y+midY
		nx, ny := int(math.Round(x)), int(math.Round(y))
		if nx < 0 || ny < 0 || nx >= p.W || ny >= p.H {
			return 0, 0, false
		}
		near := p.At(nx, ny)
		if near != near {
			return 0, 0, false
		}
		x0, y0 := int(math.Floor(x)), int(math.Floor(y))
		fx, fy := x-float64(x0), y-float64(y0)
		at := func(x, y int) (float64, float64) {
			if x < 0 || y < 0 || x >= p.W || y >= p.H {
				return float64(near), 0
			}
			if v := p.At(x, y); v == v {
				return float64(v), float64(p.Away.At(x, y))
			}
			return float64(near), 0
		}
		if fx == 0 && fy == 0 {
			return near, float64(p.Away.At(nx, ny)), true
		}
		a, da := at(x0, y0)
		b, db := at(x0+1, y0)
		d, dd := at(x0, y0+1)
		e, de := at(x0+1, y0+1)
		return float32(lerp(lerp(a, b, fx), lerp(d, e, fx), fy)), lerp(lerp(da, db, fx), lerp(dd, de, fx), fy), true
	}
	raise := f.Height
	reach := math.Hypot(midX+1, midY+1)*f.Scale + 1
	cell := float64(step)
	x0, x1 := max(0, int((c[0]-reach)/cell)), min(m.W, int((c[0]+reach)/cell)+2)
	if f.Meet {
		sums, counts := make([]float64, m.H), make([]int, m.H)
		edge := max(1.5, 1.5*cell/f.Scale)
		err := m.eachRow(ctx, func(y int, row []float32) {
			if math.Abs(float64(y)*cell-c[1]) > reach {
				return
			}
			for x := x0; x < x1; x++ {
				if h, away, ok := from(float64(x)*cell, float64(y)*cell); ok && away <= edge {
					sums[y] += float64(row[x]) - float64(h)
					counts[y]++
				}
			}
		})
		if err != nil {
			return err
		}
		sum, count := 0.0, 0
		for y := range sums {
			sum, count = sum+sums[y], count+counts[y]
		}
		if count > 0 {
			raise += sum / float64(count)
		}
	}
	return m.eachRow(ctx, func(y int, row []float32) {
		if math.Abs(float64(y)*cell-c[1]) > reach {
			return
		}
		for x := x0; x < x1; x++ {
			h, away, ok := from(float64(x)*cell, float64(y)*cell)
			if !ok {
				continue
			}
			if raise != 0 {
				h = float32(float64(h) + raise)
			}
			if d := away * f.Scale; d < f.Blend {
				h = float32(lerp(float64(row[x]), float64(h), smoothstep(0, f.Blend, d)))
			}
			row[x] = h
		}
	})
}
