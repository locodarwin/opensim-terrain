package store

import (
	"io"
	"os"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// Areas says which kinds of area a map has. Each has a file of its own.
type Areas struct {
	Selected  bool `json:"selected,omitempty"`  // where tools work
	Protected bool `json:"protected,omitempty"` // where nothing changes the ground, except undo
}

const (
	Selected  = "selected"
	Protected = "protected"
)

func (a Areas) files() []string {
	files := []string{}
	if a.Selected {
		files = append(files, Selected+".bits")
	}
	if a.Protected {
		files = append(files, Protected+".bits")
	}
	return files
}

// flag is where the map says whether it has a kind of area.
func (m *Map) flag(kind string) *bool {
	switch kind {
	case Selected:
		return &m.Areas.Selected
	case Protected:
		return &m.Areas.Protected
	}
	return nil
}

// SetArea replaces one of a map's areas. An empty one removes it.
func (s *Store) SetArea(id, kind string, a terrain.Area) (*Map, error) {
	return s.change(id, func(m *Map) error {
		has := m.flag(kind)
		if has == nil {
			return bad("there is no such kind of area")
		}
		if len(a) == 0 {
			*has = false // the file is left, and overwritten next time
			return nil
		}
		if len(a) != terrain.AreaBytes(m.Size) {
			return bad("the area is for another size of map")
		}
		*has = true
		return writeFile(s.path(id, kind+".bits"), func(w io.Writer) error {
			_, err := w.Write(a)
			return err
		})
	})
}

func (s *Store) readArea(m *Map, kind string) (terrain.Area, error) {
	if has := m.flag(kind); has == nil {
		return nil, bad("there is no such kind of area")
	} else if !*has {
		return nil, nil
	}
	return os.ReadFile(s.path(m.ID, kind+".bits"))
}

// Area returns one of a map's areas, nil if it is empty.
func (s *Store) Area(id, kind string) (a terrain.Area, err error) {
	err = s.view(id, func(m *Map) error {
		a, err = s.readArea(m, kind)
		return err
	})
	return a, err
}

// protect takes the protected area out of a change.
func (s *Store) protect(m *Map, before, after *Patch) error {
	a, err := s.readArea(m, Protected)
	if err != nil || a == nil {
		return err
	}
	side := m.Size / Tile
	for i, t := range after.Tiles {
		x0, y0 := int(t)%side*Tile, int(t)/side*Tile
		for j := range Tile * Tile {
			if a.Has((y0+j/Tile)*m.Size + x0 + j%Tile) {
				at := i*tileBytes + j*4
				copy(after.Data[at:at+4], before.Data[at:])
			}
		}
	}
	return nil
}
