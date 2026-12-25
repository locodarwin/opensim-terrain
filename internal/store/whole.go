package store

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// ---- Pieces of ground that are copied, pasted and moved

const clipDays = 7 // how long a copied piece can be pasted

// Clip is a piece of ground that was copied. It can be pasted into any map.
type Clip struct {
	ID   string        `json:"id"`
	W    int           `json:"w"`
	H    int           `json:"h"`
	At   terrain.Point `json:"at"` // its middle on the map it came from
	Name string        `json:"name"`
}

func (s *Store) clipPath(id string) string { return filepath.Join(s.dir, "clips", id+".piece") }

// Copy keeps the selected ground of a map for pasting.
func (s *Store) Copy(ctx context.Context, id string) (Clip, error) {
	c := Clip{ID: newID()}
	err := s.view(id, func(m *Map) error {
		t, err := s.stack(ctx, m, 1)
		if err != nil {
			return err
		}
		p, at, err := t.cut()
		if err != nil {
			return err
		}
		c.W, c.H, c.At, c.Name = p.W, p.H, at, m.Name
		dir := filepath.Dir(s.clipPath(c.ID))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		old, _ := os.ReadDir(dir)
		for _, f := range old {
			if info, err := f.Info(); err == nil && time.Since(info.ModTime()) > clipDays*24*time.Hour {
				os.Remove(filepath.Join(dir, f.Name()))
			}
		}
		return writeFile(s.clipPath(c.ID), p.Write)
	})
	return c, err
}

func (t *Stack) cut() (*terrain.Piece, terrain.Point, error) {
	a, err := t.s.readArea(t.m, Selected)
	if err != nil {
		return nil, terrain.Point{}, err
	}
	if a == nil {
		return nil, terrain.Point{}, bad("select some ground first")
	}
	return terrain.Cut(t.ctx, t.live, a)
}

// Paste puts a copied piece of ground on top. It gives the piece's layer.
func (t *Stack) Paste(clip string, at terrain.Point) (string, error) {
	if !validID.MatchString(clip) {
		return "", bad("there is nothing to paste")
	}
	f, err := os.Open(t.s.clipPath(clip))
	if err != nil {
		return "", bad("what was copied is gone; copy it again")
	}
	defer f.Close()
	p, err := terrain.ReadPiece(t.ctx, f)
	if err != nil {
		return "", err
	}
	if err := t.settle(); err != nil {
		return "", err
	}
	return t.putDown(p, at, t.nameFor("piece"))
}

// Lift takes the selected ground up, to be put down somewhere else. What is
// around it closes the hole. It gives the piece's layer.
func (t *Stack) Lift() (string, error) {
	p, at, err := t.cut()
	if err != nil {
		return "", err
	}
	if err := t.Process(terrain.Process{Kind: "fill"}, "Where ground was moved from", true, 0); err != nil {
		return "", err
	}
	return t.putDown(p, at, "Moved ground")
}

func (t *Stack) putDown(p *terrain.Piece, at terrain.Point, name string) (string, error) {
	f := terrain.Feature{Kind: "piece", Points: []terrain.Point{at}, Width: float64(p.W), Length: float64(p.H), Scale: 1, Meet: true, Blend: 10}
	if err := f.Check(); err != nil {
		return "", bad("%v", err)
	}
	l := Layer{Kind: Feature, Name: name, Feature: &f, Piece: newID() + ".piece"}
	t.fresh[l.Piece] = p
	if err := t.mask(&l, false); err != nil {
		return "", err
	}
	err := t.push(l)
	return t.layers[len(t.layers)-1].ID, err
}

func (t *Stack) piece(file string) (*terrain.Piece, error) {
	if p, ok := t.fresh[file].(*terrain.Piece); ok {
		return p, nil
	}
	key := t.m.ID + "/" + file
	if p, ok := t.s.cache.get(key).(*terrain.Piece); ok {
		return p, nil
	}
	f, err := os.Open(t.path(file))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	p, err := terrain.ReadPiece(t.ctx, f)
	if err == nil {
		t.s.cache.put(key, p, 8*len(p.Heights))
	}
	return p, err
}

// ---- Two maps

// Combine puts another map together with this one. A map of another size is
// stretched to fit.
func (t *Stack) Combine(p terrain.Process, m *Map, with *terrain.Map, within bool, blend float64) error {
	if m.ID == t.m.ID {
		return bad("choose another map to combine this one with")
	}
	if with.W != t.m.Size {
		h, err := terrain.Stretch(t.ctx, with.W, with.H, t.m.Size, t.m.Size, with.At)
		if err != nil {
			return err
		}
		with = &terrain.Map{W: t.m.Size, H: t.m.Size, Heights: h}
	}
	name := map[string]string{"add": "Added", "subtract": "Took away", "highest": "Highest of this and", "lowest": "Lowest of this and", "blend": "Blended with"}[p.Mode]
	if err := t.Process(p, CleanName(name+" "+m.Name), within, blend); err != nil {
		return err
	}
	l := &t.layers[len(t.layers)-1]
	l.With = newID() + ".r32"
	t.fresh[l.With] = with
	return nil
}

// Join brings one edge of this map to that of a neighbour. shift is how many
// metres further along the edge the neighbour starts.
func (t *Stack) Join(p terrain.Process, m *Map, neighbour *terrain.Map, shift int, within bool, blend float64) error {
	if m.ID == t.m.ID {
		return bad("choose another map as the neighbour")
	}
	if err := p.Check(); err != nil {
		return bad("%v", err)
	}
	edge, err := terrain.Beside(t.m.Size, p.Sides, neighbour, shift)
	if err != nil {
		return bad("%v", err)
	}
	if err := t.Process(p, CleanName("Matched to "+m.Name), within, blend); err != nil {
		return err
	}
	piece, err := terrain.NewPiece(t.ctx, edge)
	if err != nil {
		return err
	}
	l := &t.layers[len(t.layers)-1]
	l.Piece = newID() + ".piece"
	t.fresh[l.Piece] = piece
	return nil
}

// ---- Moving everything at once

// near is how far a moved layer may be off, in metres, before it is kept as the
// heights it added instead. Rounding alone can be this much where a step is
// sharp.
const near = 0.002

// Place turns or mirrors the whole map, or slides the land across it.
func (t *Stack) Place(p terrain.Placement, pad float32) error {
	if t.m.Areas.Protected {
		return bad("part of the map is protected; release it first")
	}
	p.From = t.m.Size
	if p.Size != p.From {
		return bad("that makes a map of another size")
	}
	next, err := t.placed(p, pad)
	if err != nil {
		return err
	}
	t.layers, t.fresh, t.whole, t.first = next.layers, next.fresh, next.whole, 0
	return nil
}

// placed gives the layers of a map with everything on it moved. Whatever comes
// out different in its new place, such as rain that ran another way, is kept
// as the heights it added.
func (t *Stack) placed(p terrain.Placement, pad float32) (*Stack, error) {
	if err := p.Check(); err != nil {
		return nil, bad("%v", err)
	}
	m := *t.m
	m.Size, m.Areas = p.Size, Areas{}
	n := &Stack{s: t.s, m: &m, ctx: t.ctx, step: 1, fresh: map[string]any{}}
	var err error
	if n.whole, err = p.Heights(t.ctx, t.live, pad); err != nil {
		return nil, err
	}
	n.live = n.whole
	ground := t.m.Layers[0]
	ground.ID, ground.From, ground.File = newID(), nil, newID()+".r32"
	n.layers = []Layer{ground}
	if p.Stretch || len(t.layers) == 1 {
		n.fresh[ground.File] = n.whole
		return n, nil
	}
	if err := t.settle(); err != nil {
		return nil, err
	}
	was, err := t.heights(t.layers[0].File)
	if err != nil {
		return nil, err
	}
	was = was.Clone()
	is, err := p.Heights(t.ctx, was, pad)
	if err != nil {
		return nil, err
	}
	n.fresh[ground.File] = is.Clone()
	for _, old := range t.layers[1:] {
		l, err := n.move(t, old, p)
		if err != nil {
			return nil, err
		}
		if l.Hidden {
			n.layers = append(n.layers, l)
			continue
		}
		if was, err = t.apply(was, old, was); err != nil {
			return nil, err
		}
		want, err := p.Heights(t.ctx, was, pad)
		if err != nil {
			return nil, err
		}
		before := is.Clone()
		if is, err = n.apply(is, l, is); err != nil {
			return nil, err
		}
		if !n.agree(is, want, p, l.Kind == Feature) {
			l = Layer{ID: l.ID, Kind: HandEdits, Name: l.Name, File: newID() + ".edits"}
			n.fresh[l.File] = difference(want, before)
			if is, err = n.apply(before, l, before); err != nil {
				return nil, err
			}
		}
		n.layers = append(n.layers, l)
	}
	n.whole, n.live = is, is
	for i := range n.layers {
		n.layers[i].ID = newID()
	}
	return n, nil
}

// agree says whether two maps are the same, or with inside, whether they are
// wherever there was ground before.
func (t *Stack) agree(a, b *terrain.Map, p terrain.Placement, inside bool) bool {
	ok := make([]bool, a.H)
	terrain.Parallel(t.ctx, a.H, func(y int) {
		for x := range a.W {
			i := y*a.W + x
			if d := a.Heights[i] - b.Heights[i]; max(d, -d) > near && !(inside && !p.Old(x, y)) {
				return
			}
		}
		ok[y] = true
	})
	return !slices.Contains(ok, false)
}

// move gives a layer of t its files and settings for its new place in n.
func (n *Stack) move(t *Stack, l Layer, p terrain.Placement) (Layer, error) {
	if l.Mask != "" {
		a, err := t.area(l.Mask)
		if err != nil {
			return l, err
		}
		l.Mask = newID() + ".bits"
		n.fresh[l.Mask] = p.Area(a)
	}
	for _, file := range []*string{&l.File, &l.With} {
		if *file == "" {
			continue
		}
		var h *terrain.Map
		var err error
		if l.Kind == HandEdits {
			h, err = t.edits(*file)
		} else {
			h, err = t.heights(*file)
		}
		if err == nil {
			h, err = p.Heights(t.ctx, h, 0)
		}
		if err != nil {
			return l, err
		}
		if l.Kind == HandEdits {
			*file = newID() + ".edits"
			n.fresh[*file] = tiled(p.Size, func(i int) (float32, bool) { return h.Heights[i], h.Heights[i] != 0 })
		} else {
			*file = newID() + ".r32"
			n.fresh[*file] = h
		}
	}
	if l.Piece != "" {
		piece, err := t.piece(l.Piece)
		if err != nil {
			return l, err
		}
		l.Piece = newID() + ".piece"
		n.fresh[l.Piece] = piece
	}
	if l.Feature != nil {
		f := p.Feature(*l.Feature)
		l.Feature = &f
	}
	if l.Process != nil {
		q := p.Process(*l.Process)
		l.Process = &q
	}
	return l, nil
}

// edits reads hand edits as one value for each place.
func (t *Stack) edits(file string) (*terrain.Map, error) {
	p, ok := t.fresh[file].(*Patch)
	if !ok {
		f, err := os.Open(t.path(file))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		if p, err = readEdits(f, t.m.Size); err != nil {
			return nil, err
		}
	}
	h := terrain.New(t.m.Size, t.m.Size)
	return h, p.add(t.ctx, h, 1)
}

// Resized gives a map's heights on a map of another size, without saving it.
func (s *Store) Resized(ctx context.Context, id string, p terrain.Placement, pad float32) (*terrain.Map, error) {
	var h *terrain.Map
	return h, s.view(id, func(m *Map) error {
		t, err := s.stack(ctx, m, 1)
		if err != nil {
			return err
		}
		p.From = m.Size
		n, err := t.placed(p, pad)
		if err == nil {
			h = n.whole
		}
		return err
	})
}

// Resize saves a map of another size, made from this one.
func (s *Store) Resize(ctx context.Context, id, name string, water float64, p terrain.Placement, pad float32) (*Map, error) {
	var out *Map
	err := s.view(id, func(m *Map) error {
		t, err := s.stack(ctx, m, 1)
		if err != nil {
			return err
		}
		p.From = m.Size
		n, err := t.placed(p, pad)
		if err != nil {
			return err
		}
		h, err := n.finish()
		if err != nil {
			return err
		}
		if name == "" {
			name = strings.TrimSpace(m.Name)
		}
		next := newMap(name, h, water)
		next.Soil = m.Soil
		next.setLayers(n.layers)
		out, err = s.add(next, func(dir string) error {
			if err := writeFile(filepath.Join(dir, "heights.r32"), h.WriteR32); err != nil {
				return err
			}
			if err := s.copyTextures(m, dir); err != nil {
				return err
			}
			_, err := n.write(filepath.Join(dir, "layers"))
			return err
		})
		return err
	})
	return out, err
}

// importPiece copies a piece of ground that came from outside.
func importPiece(w io.Writer, r io.Reader) error {
	p, err := terrain.ReadPiece(context.Background(), r)
	if err != nil {
		return bad("the project is damaged: %v", err)
	}
	return p.Write(w)
}
