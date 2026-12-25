package store

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"slices"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// Tile is the side of the squares edits are saved and undone in, in metres.
// It divides every region size.
const (
	Tile      = 64
	tileBytes = Tile * Tile * 4
)

// Patch is new heights for some of a map's tiles. Tiles are numbered from the
// south-west corner, eastward and then northward, and are listed in order.
// Data holds each tile's heights in turn, in .r32 layout.
type Patch struct {
	Tiles []uint32
	Data  []byte
}

// ReadPatch reads a patch for a map: a count, the tile numbers, then the data,
// all little-endian. It refuses heights OpenSim couldn't use.
func ReadPatch(r io.Reader, size int) (*Patch, error) {
	p, err := readTiles(r, size)
	if err != nil {
		return nil, err
	}
	p.Data = make([]byte, len(p.Tiles)*tileBytes)
	if _, err := io.ReadFull(r, p.Data); err != nil {
		return nil, bad("the edit is cut short")
	}
	for i := 0; i < len(p.Data); i += 4 {
		h := math.Float32frombits(binary.LittleEndian.Uint32(p.Data[i:]))
		if !(h >= terrain.MinHeight && h <= terrain.MaxHeight) {
			return nil, bad("heights must be from %d to %d", terrain.MinHeight, terrain.MaxHeight)
		}
	}
	return p, nil
}

func readTiles(r io.Reader, size int) (*Patch, error) {
	var count uint32
	if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
		return nil, bad("the edit is cut short")
	}
	side := uint32(size / Tile)
	if count > side*side {
		return nil, bad("the edit has too many tiles")
	}
	p := &Patch{Tiles: make([]uint32, count)}
	if err := binary.Read(r, binary.LittleEndian, p.Tiles); err != nil {
		return nil, bad("the edit is cut short")
	}
	for i, t := range p.Tiles {
		if t >= side*side || i > 0 && t <= p.Tiles[i-1] {
			return nil, bad("the edit's tiles are out of order")
		}
	}
	return p, nil
}

func (p *Patch) writeHeader(w io.Writer) error {
	return binary.Write(w, binary.LittleEndian, append([]uint32{uint32(len(p.Tiles))}, p.Tiles...))
}

// Write sends the patch in the form ReadPatch takes.
func (p *Patch) Write(w io.Writer) error {
	if err := p.writeHeader(w); err != nil {
		return err
	}
	_, err := w.Write(p.Data)
	return err
}

// Len is how many bytes Write sends.
func (p *Patch) Len() int { return 4 + 4*len(p.Tiles) + len(p.Data) }

// eachBand reads the rows of a heights file that hold the given tiles, a
// tile's height at a time, and calls f for each tile with its place in the
// band. With write set, the bands are written back.
func eachBand(file *os.File, size int, tiles []uint32, write bool, f func(i int, band []byte, at int)) error {
	side := size / Tile
	band := make([]byte, Tile*size*4)
	for i := 0; i < len(tiles); {
		row := int(tiles[i]) / side
		end := i
		for end < len(tiles) && int(tiles[end])/side == row {
			end++
		}
		offset := int64(row) * int64(len(band))
		if !write || end-i < side { // a full band needs no reading before it's replaced
			if _, err := file.ReadAt(band, offset); err != nil && !(errors.Is(err, io.EOF) && row == side-1) {
				return err
			}
		}
		for ; i < end; i++ {
			f(i, band, int(tiles[i])%side*Tile*4)
		}
		if write {
			if _, err := file.WriteAt(band, offset); err != nil {
				return err
			}
		}
	}
	return nil
}

// readPatch returns what a heights file holds at the given tiles.
func readPatch(file *os.File, size int, tiles []uint32) (*Patch, error) {
	p := &Patch{Tiles: tiles, Data: make([]byte, len(tiles)*tileBytes)}
	err := eachBand(file, size, tiles, false, func(i int, band []byte, at int) {
		out := p.Data[i*tileBytes:]
		for y := range Tile {
			copy(out[y*Tile*4:(y+1)*Tile*4], band[y*size*4+at:])
		}
	})
	return p, err
}

// apply writes the patch into a heights file.
func (p *Patch) apply(file *os.File, size int) error {
	return eachBand(file, size, p.Tiles, true, func(i int, band []byte, at int) {
		in := p.Data[i*tileBytes:]
		for y := range Tile {
			copy(band[y*size*4+at:], in[y*Tile*4:(y+1)*Tile*4])
		}
	})
}

// wholePatch turns a full map into a patch of every tile.
func wholePatch(m *terrain.Map) *Patch {
	side := m.W / Tile
	p := &Patch{Tiles: make([]uint32, side*side), Data: make([]byte, side*side*tileBytes)}
	for t := range p.Tiles {
		p.Tiles[t] = uint32(t)
		out := p.Data[t*tileBytes:]
		for y := range Tile {
			from := (t/side*Tile+y)*m.W + t%side*Tile
			for x, h := range m.Heights[from : from+Tile] {
				binary.LittleEndian.PutUint32(out[(y*Tile+x)*4:], math.Float32bits(h))
			}
		}
	}
	return p
}

// dropSame removes the tiles that are the same in both patches.
func dropSame(before, after *Patch) {
	kept := 0
	for i := range after.Tiles {
		a, b := after.Data[i*tileBytes:(i+1)*tileBytes], before.Data[i*tileBytes:(i+1)*tileBytes]
		if slices.Equal(a, b) {
			continue
		}
		if kept != i {
			copy(after.Data[kept*tileBytes:], a)
			copy(before.Data[kept*tileBytes:], b)
			after.Tiles[kept] = after.Tiles[i]
		}
		kept++
	}
	after.Tiles = after.Tiles[:kept]
	before.Tiles = after.Tiles
	after.Data = after.Data[:kept*tileBytes]
	before.Data = before.Data[:kept*tileBytes]
}
