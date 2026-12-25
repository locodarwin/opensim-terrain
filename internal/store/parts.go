package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// Part is a square of a landscape that is a map of its own: one region of
// several that are edited together.
type Part struct {
	Map  string `json:"map"`
	X    int    `json:"x"` // metres from the landscape's south-west corner
	Y    int    `json:"y"`
	Size int    `json:"size"`
	Rev  int    `json:"rev"` // the map's revision when the two were last the same
}

const maxParts = (terrain.MaxSize / terrain.SizeStep) * (terrain.MaxSize / terrain.SizeStep)

// SeaDeep is how far under the water ground is where a landscape has no region.
const SeaDeep = 10

// Landscape saves a map made of others side by side. Places without a region
// are sea, and protected.
func (s *Store) Landscape(name string, water float64, parts []Part) (*Map, error) {
	if len(parts) == 0 || len(parts) > maxParts {
		return nil, bad("choose the regions to put side by side")
	}
	size, seen := 0, map[string]bool{}
	taken := map[[2]int]bool{}
	grounds := make([]*terrain.Map, len(parts))
	for i := range parts {
		p := &parts[i]
		if seen[p.Map] {
			return nil, bad("a map can only be in one place")
		}
		seen[p.Map] = true
		m, h, err := s.Heights(p.Map, "")
		if err != nil {
			return nil, err
		}
		if m.Trashed != nil {
			return nil, bad("%s is in the trash", m.Name)
		}
		p.Size, p.Rev, grounds[i] = m.Size, m.Rev, h
		if p.X < 0 || p.Y < 0 || p.X%terrain.SizeStep != 0 || p.Y%terrain.SizeStep != 0 {
			return nil, bad("regions stand on a grid of %d m", terrain.SizeStep)
		}
		if p.X > terrain.MaxSize-p.Size || p.Y > terrain.MaxSize-p.Size {
			return nil, bad("that is more than %d m across, the most a landscape can be", terrain.MaxSize)
		}
		for y := p.Y; y < p.Y+p.Size; y += terrain.SizeStep {
			for x := p.X; x < p.X+p.Size; x += terrain.SizeStep {
				if taken[[2]int{x, y}] {
					return nil, bad("%s is on top of another region", m.Name)
				}
				taken[[2]int{x, y}] = true
			}
		}
		size = max(size, p.X+p.Size, p.Y+p.Size)
	}
	h, shut := terrain.New(size, size), make(terrain.Area, terrain.AreaBytes(size))
	for i := range h.Heights {
		h.Heights[i] = float32(max(terrain.MinHeight, water-SeaDeep))
	}
	gaps := false
	for y := 0; y < size; y += terrain.SizeStep {
		for x := 0; x < size; x += terrain.SizeStep {
			if taken[[2]int{x, y}] {
				continue
			}
			gaps = true
			for j := y; j < y+terrain.SizeStep; j++ {
				for i := (j*size + x) / 8; i < (j*size+x+terrain.SizeStep)/8; i++ {
					shut[i] = 0xff
				}
			}
		}
	}
	for i, p := range parts {
		h.Put(p.X, p.Y, grounds[i])
	}
	m := newMap(name, h, water)
	m.Parts, m.Synced, m.Areas.Protected = parts, 1, gaps
	m.setLayers([]Layer{{ID: newID(), Kind: Ground, Name: "Regions"}})
	return s.add(m, func(dir string) error {
		if gaps {
			err := writeFile(filepath.Join(dir, Protected+".bits"), func(w io.Writer) error {
				_, err := w.Write(shut)
				return err
			})
			if err != nil {
				return err
			}
		}
		return writeFile(filepath.Join(dir, "heights.r32"), h.WriteR32)
	})
}

// Squares are the regions a map divides into: its parts if it has any, or
// squares of one size, from the south-west along each row.
func (m *Map) Squares(size int) ([]Part, error) {
	if len(m.Parts) > 0 {
		return m.Parts, nil
	}
	if err := terrain.CheckSize(size); err != nil {
		return nil, bad("%v", err)
	}
	if m.Size%size != 0 {
		return nil, bad("a %d m map doesn't divide into %d m regions", m.Size, size)
	}
	parts := []Part{}
	for y := 0; y < m.Size; y += size {
		for x := 0; x < m.Size; x += size {
			parts = append(parts, Part{X: x, Y: y, Size: size})
		}
	}
	return parts, nil
}

// Split saves a map for each region of a large one, which becomes their
// landscape.
func (s *Store) Split(id string, rev, size int, name func(p Part) string) (*Map, error) {
	m, h, err := s.Heights(id, "")
	if err != nil {
		return nil, err
	}
	if rev != m.Rev {
		return nil, ErrConflict
	}
	if len(m.Parts) > 0 {
		return nil, bad("this map is a landscape of regions already")
	}
	if size == m.Size {
		return nil, bad("choose regions smaller than the map")
	}
	parts, err := m.Squares(size)
	if err != nil {
		return nil, err
	}
	undo := func() {
		for _, p := range parts {
			if p.Map != "" {
				s.Delete(p.Map)
			}
		}
	}
	for i := range parts {
		p := &parts[i]
		next := newMap(name(*p), &terrain.Map{W: size, H: size}, m.Water)
		next.Tags = cleanTags([]string{m.Name})
		next.setLayers([]Layer{{ID: newID(), Kind: Ground, Name: CleanName("From " + m.Name)}})
		ground := h.Part(p.X, p.Y, size, size)
		made, err := s.add(next, func(dir string) error {
			return writeFile(filepath.Join(dir, "heights.r32"), ground.WriteR32)
		})
		if err != nil {
			undo()
			return nil, err
		}
		p.Map, p.Rev = made.ID, made.Rev
	}
	out, err := s.change(id, func(m *Map) error {
		if len(m.Parts) > 0 || m.Rev != rev {
			return ErrConflict
		}
		m.Parts, m.Synced = parts, rev
		return nil
	})
	if err != nil {
		undo()
	}
	return out, err
}

// PartState says how a region stands to its landscape.
type PartState struct {
	Part
	Name  string `json:"name"`
	State string `json:"state"` // same, changed (by itself, since the two were the same) or gone
}

// PartStates looks up the regions of a landscape.
func (s *Store) PartStates(m *Map) ([]PartState, error) {
	out := make([]PartState, len(m.Parts))
	for i, p := range m.Parts {
		out[i] = PartState{Part: p, State: "same"}
		r, err := s.Get(p.Map)
		switch {
		case errors.Is(err, ErrNotFound) || err == nil && (r.Trashed != nil || r.Size != p.Size):
			out[i].State = "gone"
		case err != nil:
			return nil, err
		case r.Rev != p.Rev:
			out[i].State = "changed"
		}
		if r != nil {
			out[i].Name = r.Name
		}
	}
	return out, nil
}

// SendParts puts what was done to a landscape into its regions, as one undo
// step in each that differs. It gives how many did. Unless force is set, a
// region that was changed by itself stops it.
func (s *Store) SendParts(ctx context.Context, id string, rev int, force bool) (*Map, int, error) {
	m, h, err := s.Heights(id, "")
	if err != nil {
		return nil, 0, err
	}
	if m.Rev != rev {
		return nil, 0, ErrConflict
	}
	states, err := s.PartStates(m)
	if err != nil {
		return nil, 0, err
	}
	for _, p := range states {
		if p.State == "changed" && !force {
			return nil, 0, bad("%s was changed by itself since", p.Name)
		}
	}
	sent := 0
	revs := map[string]int{}
	for _, p := range states {
		if p.State == "gone" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, sent, err
		}
		r, was, err := s.Heights(p.Map, "")
		if err != nil {
			return nil, sent, err
		}
		revs[p.Map] = r.Rev
		patch := changed(was, h.Part(p.X, p.Y, p.Size, p.Size))
		if len(patch.Tiles) == 0 {
			continue
		}
		next, err := s.Edit(p.Map, r.Rev, CleanName("changes from "+m.Name), patch)
		if err != nil {
			return nil, sent, fmt.Errorf("updating %s: %w", r.Name, err)
		}
		if next.Rev != r.Rev {
			sent++
		}
		revs[p.Map] = next.Rev
	}
	out, err := s.setRevs(id, revs, rev)
	return out, sent, err
}

func (s *Store) setRevs(id string, revs map[string]int, synced int) (*Map, error) {
	return s.change(id, func(m *Map) error {
		for i, p := range m.Parts {
			if r, ok := revs[p.Map]; ok {
				m.Parts[i].Rev = r
			}
		}
		if synced > 0 {
			m.Synced = synced
		}
		return nil
	})
}

// TakeParts brings regions that were changed by themselves into the landscape,
// as one undo step.
func (s *Store) TakeParts(id string, rev int) (*Map, error) {
	m, h, err := s.Heights(id, "")
	if err != nil {
		return nil, err
	}
	if m.Rev != rev {
		return nil, ErrConflict
	}
	states, err := s.PartStates(m)
	if err != nil {
		return nil, err
	}
	next, revs := h.Clone(), map[string]int{}
	for _, p := range states {
		if p.State != "changed" {
			continue
		}
		r, is, err := s.Heights(p.Map, "")
		if err != nil {
			return nil, err
		}
		next.Put(p.X, p.Y, is)
		revs[p.Map] = r.Rev
	}
	if len(revs) == 0 {
		return m, nil
	}
	synced := 0
	was := m.Synced == m.Rev
	if m, err = s.Edit(id, rev, "changes from its regions", changed(h, next)); err != nil {
		return nil, err
	}
	if was {
		synced = m.Rev
	}
	return s.setRevs(id, revs, synced)
}

// Release makes a landscape an ordinary map again. Its regions stay.
func (s *Store) Release(id string) (*Map, error) {
	return s.change(id, func(m *Map) error {
		m.Parts, m.Synced = nil, 0
		return nil
	})
}
