package store

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// Layer is one of the things a map is made of. They are listed from the bottom
// up: the ground, then hand edits, features and tools in the order they were
// added. What a layer holds never changes; a new version gets a new file, so
// undo only has to put the old list back.
//
// heights.r32 is always the finished map. The top layer often is only there:
// the ground of a map with nothing on it, and hand edits while they are on top,
// have no file of their own until something else is put over them.
type Layer struct {
	ID      string           `json:"id"`
	Kind    string           `json:"kind"`
	Name    string           `json:"name"`
	Hidden  bool             `json:"hidden,omitempty"`
	File    string           `json:"file,omitempty"`  // ground and terrain: heights; edits: what they add
	Mask    string           `json:"mask,omitempty"`  // the only places it may change, if not everywhere
	Blend   float64          `json:"blend,omitempty"` // metres to fade in over from the edge of those
	With    string           `json:"with,omitempty"`  // the other map that a process combines this one with
	Piece   string           `json:"piece,omitempty"` // the ground that a feature puts down, or a neighbour's edge
	From    *terrain.Params  `json:"from,omitempty"`  // the settings that made the ground
	Process *terrain.Process `json:"process,omitempty"`
	Feature *terrain.Feature `json:"feature,omitempty"`
}

// What Layer.Kind can be.
const (
	Ground    = "ground"
	HandEdits = "edits"
	Terrain   = "terrain" // laid into an area over the ground
	Process   = "process"
	Feature   = "feature"
)

// files lists what a layer keeps in files of its own.
func (l *Layer) files() []string {
	return slices.DeleteFunc([]string{l.File, l.Mask, l.With, l.Piece}, func(f string) bool { return f == "" })
}

const maxLayers = 200

// history/<step>.layers and snapshots/<id>.layers hold lists of layers.
type layerChange struct{ Before, After []Layer }

func (s *Store) writeJSON(name string, v any) error {
	return writeFile(name, func(w io.Writer) error { return json.NewEncoder(w).Encode(v) })
}

func readJSON[T any](name string) (v T, err error) {
	b, err := os.ReadFile(name)
	if err == nil {
		err = json.Unmarshal(b, &v)
	}
	return v, err
}

// onTop reports whether the top layer is hand edits that show, which are kept
// only in heights.r32.
func onTop(layers []Layer) bool {
	l := layers[len(layers)-1]
	return l.Kind == HandEdits && !l.Hidden
}

// Stack is a map's layers while they are being changed.
type Stack struct {
	s      *Store
	m      *Map
	ctx    context.Context
	step   int // metres between heights; 1 unless this is a rough preview
	layers []Layer
	first  int            // the lowest layer that has changed
	live   *terrain.Map   // the map before the change; not to be altered
	fresh  map[string]any // what goes in files that aren't written yet
	whole  *terrain.Map   // the finished map, if it's known without working it out
}

func (s *Store) stack(ctx context.Context, m *Map, step int) (*Stack, error) {
	t := &Stack{s: s, m: m, ctx: ctx, step: step, layers: slices.Clone(m.Layers), fresh: map[string]any{}}
	t.first = len(t.layers)
	key := liveKey(m)
	if t.live = s.cache.terrain(key); t.live == nil {
		f, err := os.Open(s.path(m.ID, "heights.r32"))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		if t.live, err = terrain.ReadR32(f, m.Size); err != nil {
			return nil, err
		}
		s.cache.put(key, t.live, 4*len(t.live.Heights))
	}
	return t, nil
}

func liveKey(m *Map) string { return fmt.Sprintf("%s at %d", m.ID, m.Rev) }

// Size is how large the map is, in metres.
func (t *Stack) Size() int { return t.m.Size }

// settle gives the layers that are only in heights.r32 contents of their own,
// so the list can be changed freely.
func (t *Stack) settle() error {
	defer func(step int) { t.step = step }(t.step)
	t.step = 1
	if t.layers[0].File == "" {
		t.layers[0].File = newID() + ".r32"
		t.fresh[t.layers[0].File] = t.live
	}
	top := len(t.layers) - 1
	if onTop(t.layers) && t.layers[top].File == "" {
		below, err := t.compose(t.layers[:top], top)
		if err != nil {
			return err
		}
		t.layers[top].File = newID() + ".edits"
		t.fresh[t.layers[top].File] = difference(t.live, below)
	}
	return nil
}

func (t *Stack) find(id string) (int, error) {
	i := slices.IndexFunc(t.layers, func(l Layer) bool { return l.ID == id })
	if i < 0 {
		return 0, bad("that layer is gone; perhaps it was undone")
	}
	return i, nil
}

// above finds a layer that isn't the ground.
func (t *Stack) above(id string) (int, error) {
	i, err := t.find(id)
	if i == 0 && err == nil {
		err = bad("the ground stays at the bottom")
	}
	return i, err
}

// open gives the places that may change: not protected ones, and with within
// only selected ones. Nil means everywhere.
func (t *Stack) open(within bool) (terrain.Area, error) {
	shut, err := t.s.readArea(t.m, Protected)
	if err != nil {
		return nil, err
	}
	var only terrain.Area
	if within {
		if only, err = t.s.readArea(t.m, Selected); err != nil {
			return nil, err
		}
	}
	if shut == nil && only == nil {
		return nil, nil
	}
	a := make(terrain.Area, terrain.AreaBytes(t.m.Size))
	for i := range a {
		a[i] = 0xff
		if only != nil {
			a[i] = only[i]
		}
		if shut != nil {
			a[i] &^= shut[i]
		}
	}
	return a, nil
}

func (t *Stack) mask(l *Layer, within bool) error {
	a, err := t.open(within)
	l.Mask = ""
	if a != nil {
		l.Mask = newID() + ".bits"
		t.fresh[l.Mask] = a
	}
	return err
}

func (t *Stack) push(l Layer) error {
	if len(t.layers) >= maxLayers {
		return bad("a map can have up to %d layers; delete some first", maxLayers)
	}
	l.ID = newID()
	t.layers = append(t.layers, l)
	return nil
}

func (t *Stack) checkSize(h *terrain.Map) error {
	if h.W != h.H || h.W*t.step != t.m.Size {
		return bad("this map is %d m, and the new terrain is %d m", t.m.Size, h.W*t.step)
	}
	return nil
}

// Replace puts new ground at the bottom, fading in over blend metres from
// protected places. With keep, what is on top of the ground stays.
func (t *Stack) Replace(h *terrain.Map, name string, from *terrain.Params, blend float64, keep bool) error {
	if err := t.checkSize(h); err != nil {
		return err
	}
	open, err := t.open(false)
	if err != nil {
		return err
	}
	if open != nil {
		was := t.live
		if keep && t.layers[0].File != "" {
			if was, err = t.heights(t.layers[0].File); err != nil {
				return err
			}
		}
		h = h.Clone()
		if err := terrain.Merge(t.ctx, was.Every(t.step), h, t.step, blend, open.Has); err != nil {
			return err
		}
	}
	t.first = 0
	if keep {
		if err := t.settle(); err != nil {
			return err
		}
	} else {
		t.layers = t.layers[:1]
		t.whole = h
	}
	l := &t.layers[0]
	l.ID, l.Name, l.From, l.File = newID(), CleanName(name), from, newID()+".r32"
	t.fresh[l.File] = h
	return nil
}

// Lay puts terrain over the selected area only.
func (t *Stack) Lay(h *terrain.Map, name string, blend float64) error {
	if err := t.checkSize(h); err != nil {
		return err
	}
	if !t.m.Areas.Selected {
		return bad("nothing is selected")
	}
	if t.step == 1 {
		if err := t.settle(); err != nil {
			return err
		}
	}
	l := Layer{Kind: Terrain, Name: CleanName(name), File: newID() + ".r32", Blend: blend}
	t.fresh[l.File] = h
	if err := t.mask(&l, true); err != nil {
		return err
	}
	return t.push(l)
}

// Process puts a tool that works on the whole map on top.
func (t *Stack) Process(p terrain.Process, name string, within bool, blend float64) error {
	if err := p.Check(); err != nil {
		return bad("%v", err)
	}
	if within && !t.m.Areas.Selected {
		return bad("nothing is selected")
	}
	if t.step == 1 {
		if err := t.settle(); err != nil {
			return err
		}
	}
	l := Layer{Kind: Process, Name: name, Process: &p}
	if err := t.mask(&l, within); err != nil {
		return err
	}
	if l.Mask != "" {
		l.Blend = blend
	}
	return t.push(l)
}

// Draw puts a feature on top, or with the id of one that's there, changes it.
// It gives the feature's layer.
func (t *Stack) Draw(id string, f terrain.Feature) (string, error) {
	if err := f.Check(); err != nil {
		return "", bad("%v", err)
	}
	if err := t.settle(); err != nil {
		return "", err
	}
	if id == "" {
		if f.Kind == "piece" {
			return "", bad("copy some ground to paste first")
		}
		l := Layer{Kind: Feature, Name: t.nameFor(f.Kind), Feature: &f}
		if err := t.mask(&l, true); err != nil {
			return "", err
		}
		err := t.push(l)
		return t.layers[len(t.layers)-1].ID, err
	}
	i, err := t.above(id)
	if err != nil {
		return "", err
	}
	l := &t.layers[i]
	if l.Kind != Feature {
		return "", bad("that layer wasn't drawn")
	}
	if (f.Kind == "piece") != (l.Piece != "") {
		return "", bad("a piece of ground can't become something else")
	}
	t.first = i
	l.Feature, l.Hidden = &f, false
	return id, t.mask(l, l.Piece == "")
}

var featureNames = map[string]string{"road": "Road", "river": "River", "channel": "Channel", "lake": "Lake", "harbour": "Harbour",
	"pad": "Building pad", "ridge": "Ridge", "valley": "Valley", "cliff": "Cliff", "piece": "Pasted ground"}

// nameFor gives a name no other layer has: "Road", then "Road 2".
func (t *Stack) nameFor(kind string) string {
	for n := 1; ; n++ {
		name := featureNames[kind]
		if n > 1 {
			name += " " + strconv.Itoa(n)
		}
		if !slices.ContainsFunc(t.layers, func(l Layer) bool { return l.Name == name }) {
			return name
		}
	}
}

// Delete takes a layer out and gives its name.
func (t *Stack) Delete(id string) (string, error) {
	i, err := t.above(id)
	if err != nil {
		return "", err
	}
	if err := t.settle(); err != nil {
		return "", err
	}
	name := t.layers[i].Name
	t.first = i
	t.layers = slices.Delete(t.layers, i, i+1)
	return name, nil
}

// Hide takes a layer's effect away until it is shown again.
func (t *Stack) Hide(id string, hidden bool) (string, error) {
	i, err := t.above(id)
	if err != nil {
		return "", err
	}
	if err := t.settle(); err != nil {
		return "", err
	}
	t.first = i
	t.layers[i].Hidden = hidden
	return t.layers[i].Name, nil
}

// Move puts a layer at another place in the list.
func (t *Stack) Move(id string, to int) (string, error) {
	i, err := t.above(id)
	if err != nil {
		return "", err
	}
	if to < 1 || to >= len(t.layers) {
		return "", bad("a layer can't go there")
	}
	if err := t.settle(); err != nil {
		return "", err
	}
	l := t.layers[i]
	t.first = min(i, to)
	t.layers = slices.Insert(slices.Delete(t.layers, i, i+1), to, l)
	return l.Name, nil
}

// Rename gives a layer another name.
func (t *Stack) Rename(id, name string) error {
	i, err := t.find(id)
	if err != nil {
		return err
	}
	t.layers[i].Name = CleanName(name)
	t.whole = t.live
	return nil
}

// Snapshot puts back a map as it was when a snapshot was taken.
func (t *Stack) Snapshot(id string) (string, error) {
	i := t.m.snapshot(id)
	if i < 0 {
		return "", bad("there is no such snapshot")
	}
	sn := t.m.Snapshots[i]
	f, err := os.Open(t.s.path(t.m.ID, "snapshots", id+".r32"))
	if err != nil {
		return "", err
	}
	defer f.Close()
	if t.whole, err = terrain.ReadR32(f, t.m.Size); err != nil {
		return "", err
	}
	t.first = 0
	t.layers = []Layer{{ID: newID(), Kind: Ground, Name: sn.Name}}
	if sn.Layers {
		t.layers, err = readJSON[[]Layer](t.s.path(t.m.ID, "snapshots", id+".layers"))
	}
	return sn.Name, err
}

// ---- Working out the map

func (t *Stack) path(file string) string { return t.s.path(t.m.ID, "layers", file) }

// heights gives a layer's heights: one for each metre, or if they are fresh, one
// for each step. They are not to be altered.
func (t *Stack) heights(file string) (*terrain.Map, error) {
	if h, ok := t.fresh[file].(*terrain.Map); ok {
		return h, nil
	}
	f, err := os.Open(t.path(file))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return terrain.ReadR32(f, t.m.Size)
}

func (t *Stack) area(file string) (terrain.Area, error) {
	if a, ok := t.fresh[file].(terrain.Area); ok {
		return a, nil
	}
	return os.ReadFile(t.path(file))
}

// result works out the finished map.
func (t *Stack) result() (*terrain.Map, error) {
	if t.whole != nil {
		return t.whole, nil
	}
	if t.step > 1 && t.first > 0 {
		// Only something new on top: the rest is what was there.
		h := t.live.Every(t.step)
		for i := t.first; i < len(t.layers); i++ {
			var err error
			if h, err = t.apply(h, t.layers[i], t.live); err != nil {
				return nil, err
			}
		}
		return h, nil
	}
	return t.compose(t.layers, t.first)
}

// compose puts layers together. The lowest ones are kept in memory, since
// what is above them is about to be changed again.
func (t *Stack) compose(layers []Layer, keep int) (*terrain.Map, error) {
	shown := make([]Layer, 0, len(layers))
	lowest := 0
	for i, l := range layers {
		if !l.Hidden {
			shown = append(shown, l)
			if i < keep {
				lowest = len(shown)
			}
		}
	}
	var h *terrain.Map
	start := 0
	if t.step == 1 {
		for i := len(shown); i > 0 && h == nil; i-- {
			if was := t.s.cache.terrain(t.key(shown[:i])); was != nil {
				h, start = was.Clone(), i
			}
		}
	}
	for i, l := range shown[start:] {
		var err error
		if h, err = t.apply(h, l, h); err != nil {
			return nil, err
		}
		if n := start + i + 1; n == lowest && t.step == 1 && !t.unwritten(shown[:n]) {
			t.s.cache.put(t.key(shown[:n]), h.Clone(), 4*len(h.Heights))
		}
	}
	return h, nil
}

// key names what layers add up to. Files never change, so neither does it.
func (t *Stack) key(layers []Layer) string {
	plain := slices.Clone(layers)
	for i := range plain {
		plain[i].ID, plain[i].Name, plain[i].From = "", "", nil
	}
	b, _ := json.Marshal(plain)
	return t.m.ID + string(b)
}

func (t *Stack) unwritten(layers []Layer) bool {
	return slices.ContainsFunc(layers, func(l Layer) bool {
		return slices.ContainsFunc(l.files(), func(f string) bool { return t.fresh[f] != nil })
	})
}

// apply puts a layer on h, which it may alter. full is h with every height.
func (t *Stack) apply(h *terrain.Map, l Layer, full *terrain.Map) (*terrain.Map, error) {
	var mask terrain.Area
	var err error
	if l.Mask != "" {
		if mask, err = t.area(l.Mask); err != nil {
			return nil, err
		}
	}
	next := h
	switch l.Kind {
	case Ground, Terrain:
		if next, err = t.heights(l.File); err != nil {
			return nil, err
		}
		if next.W*t.step != t.m.Size {
			next = next.Every(t.step)
		} else if t.fresh[l.File] != nil {
			next = next.Clone()
		}
	case HandEdits:
		p, ok := t.fresh[l.File].(*Patch)
		if !ok {
			b, err := os.ReadFile(t.path(l.File))
			if err != nil {
				return nil, err
			}
			if p, err = readEdits(bytes.NewReader(b), t.m.Size); err != nil {
				return nil, err
			}
		}
		return h, p.add(t.ctx, h, t.step)
	case Process:
		if full.W != t.m.Size {
			return h, nil // a rough preview does without the ones in between
		}
		p := *l.Process
		if mask != nil {
			p.Open = mask.Has
		}
		if l.With != "" {
			if p.With, err = t.heights(l.With); err != nil {
				return nil, err
			}
		}
		if l.Piece != "" {
			edge, err := t.piece(l.Piece)
			if err != nil {
				return nil, err
			}
			p.Edge = edge.Map
		}
		if next, err = p.Run(t.ctx, full, t.step); err != nil {
			return nil, err
		}
	case Feature:
		if mask != nil {
			next = h.Clone()
		}
		f := *l.Feature
		if l.Piece != "" {
			if f.Piece, err = t.piece(l.Piece); err != nil {
				return nil, err
			}
		}
		if err := f.Run(t.ctx, next, t.step); err != nil {
			return nil, err
		}
	}
	if mask == nil {
		return next, nil
	}
	return next, terrain.Merge(t.ctx, h, next, t.step, l.Blend, mask.Has)
}

// finish works out the map and says what has to be kept only in heights.r32.
// Protected ground stays as it was: if a layer would have changed it, the
// difference goes in with the hand edits.
func (t *Stack) finish() (*terrain.Map, error) {
	made, err := t.result()
	if err != nil {
		return nil, err
	}
	h := made
	if t.whole != nil { // which something else may be using
		h = made.Clone()
	}
	shut, err := t.s.readArea(t.m, Protected)
	if err != nil {
		return nil, err
	}
	was := t.live.Every(t.step)
	kept := make([]bool, h.H)
	err = terrain.Parallel(t.ctx, h.H, func(y int) {
		for x := range h.W {
			i := y*h.W + x
			if h.Heights[i] == was.Heights[i] {
				continue
			}
			rounding := same(h.Heights[i], was.Heights[i])
			if rounding && t.whole == nil || shut.Has(y*t.step*t.m.Size+x*t.step) {
				h.Heights[i] = was.Heights[i]
				kept[y] = kept[y] || !rounding
			}
		}
	})
	if err != nil || t.step > 1 {
		return h, err
	}
	if slices.Contains(kept, true) && !onTop(t.layers) {
		t.layers = append(t.layers, Layer{ID: newID(), Kind: HandEdits, Name: "Protected ground"})
	}
	if n := len(t.layers); n == 1 {
		t.layers[0].File = ""
	} else {
		if t.layers[0].File == "" { // a snapshot of bare ground, now under something
			t.layers[0].File = newID() + ".r32"
			t.fresh[t.layers[0].File] = made
		}
		if onTop(t.layers) {
			t.layers[n-1].File = ""
		}
	}
	return h, nil
}

// same allows for the rounding when hand edits are taken off and put back.
func same(a, b float32) bool {
	d := a - b
	return max(d, -d) <= 1e-4+3e-7*max(a, -a)
}

// difference is what has to be added to b to get a, leaving out rounding.
func difference(a, b *terrain.Map) *Patch {
	return tiled(a.W, func(i int) (float32, bool) {
		if same(a.Heights[i], b.Heights[i]) {
			return 0, false
		}
		return a.Heights[i] - b.Heights[i], true
	})
}

// changed is the tiles of a that are different in b.
func changed(a, b *terrain.Map) *Patch {
	return tiled(a.W, func(i int) (float32, bool) { return b.Heights[i], a.Heights[i] != b.Heights[i] })
}

// tiled makes a patch of the tiles where f says true for any place.
func tiled(size int, f func(i int) (float32, bool)) *Patch {
	side := size / Tile
	data := make([][]byte, side*side)
	terrain.Parallel(context.Background(), side*side, func(t int) {
		var out []byte
		at := t/side*Tile*size + t%side*Tile
		for j := range Tile * Tile {
			if _, some := f(at + j/Tile*size + j%Tile); some {
				out = make([]byte, tileBytes)
				break
			}
		}
		if out == nil {
			return
		}
		for j := range Tile * Tile {
			v, _ := f(at + j/Tile*size + j%Tile)
			binary.LittleEndian.PutUint32(out[j*4:], math.Float32bits(v))
		}
		data[t] = out
	})
	p := &Patch{}
	for t, d := range data {
		if d != nil {
			p.Tiles = append(p.Tiles, uint32(t))
		}
	}
	p.Data = slices.Concat(data...)
	return p
}

// add raises a map by the values in a patch.
func (p *Patch) add(ctx context.Context, m *terrain.Map, step int) error {
	side := m.W * step / Tile
	return terrain.Parallel(ctx, len(p.Tiles), func(i int) {
		t := int(p.Tiles[i])
		for y := 0; y < Tile; y += step {
			for x := 0; x < Tile; x += step {
				d := math.Float32frombits(binary.LittleEndian.Uint32(p.Data[i*tileBytes+(y*Tile+x)*4:]))
				at := &m.Heights[(t/side*Tile+y)/step*m.W+(t%side*Tile+x)/step]
				*at = max(terrain.MinHeight, min(terrain.MaxHeight, *at+d))
			}
		}
	})
}

// readEdits reads hand edits: a patch of what they add.
func readEdits(r io.Reader, size int) (*Patch, error) {
	return readValues(r, size, func(v float32) bool {
		return v >= terrain.MinHeight-terrain.MaxHeight && v <= terrain.MaxHeight-terrain.MinHeight
	})
}

// ---- Saving

// Try works out what changing a map's layers would do, without doing it. A
// preview has a height every step metres.
func (s *Store) Try(ctx context.Context, id string, step int, f func(t *Stack) error) (h *terrain.Map, p *Patch, err error) {
	err = s.view(id, func(m *Map) error {
		t, err := s.stack(ctx, m, step)
		if err != nil {
			return err
		}
		if err := f(t); err != nil {
			return err
		}
		if h, err = t.finish(); err == nil && step == 1 {
			p = changed(t.live, h)
		}
		return err
	})
	return h, p, err
}

// Restack changes a map's layers as one undo step. f gives the step's name. It
// returns the tiles that changed.
func (s *Store) Restack(ctx context.Context, id string, rev int, f func(t *Stack) (label string, err error)) (*Map, *Patch, error) {
	var after *Patch
	m, err := s.change(id, func(m *Map) error {
		if rev != m.Rev {
			return ErrConflict
		}
		t, err := s.stack(ctx, m, 1)
		if err != nil {
			return err
		}
		label, err := f(t)
		if err != nil {
			return err
		}
		h, err := t.finish()
		if err != nil {
			return err
		}
		after = changed(t.live, h)
		before, err := s.before(m, after)
		if err != nil {
			return err
		}
		if len(after.Tiles) == 0 && reflect.DeepEqual(t.layers, m.Layers) {
			return nil
		}
		size, err := t.write(t.path(""))
		if err != nil {
			return err
		}
		if err := s.record(m, label, before, after, t.layers, size); err != nil {
			return err
		}
		s.cache.put(liveKey(m), h, 4*len(h.Heights))
		return nil
	})
	return m, after, err
}

// CreateFrom saves a new map: a copy of another with its layers changed.
func (s *Store) CreateFrom(ctx context.Context, id, name string, water float64, f func(t *Stack) error) (*Map, error) {
	var out *Map
	err := s.view(id, func(m *Map) error {
		t, err := s.stack(ctx, m, 1)
		if err != nil {
			return err
		}
		if err := f(t); err != nil {
			return err
		}
		h, err := t.finish()
		if err != nil {
			return err
		}
		next := newMap(name, h, water)
		next.Soil, next.Views = m.Soil, m.Views
		next.setLayers(t.layers)
		out, err = s.add(next, func(dir string) error {
			if err := writeFile(filepath.Join(dir, "heights.r32"), h.WriteR32); err != nil {
				return err
			}
			if err := s.copyTextures(m, dir); err != nil {
				return err
			}
			for _, file := range layerFiles([][]Layer{t.layers}) {
				if t.fresh[file] == nil {
					if err := copyFile(filepath.Join(dir, "layers", file), t.path(file)); err != nil {
						return err
					}
				}
			}
			_, err := t.write(filepath.Join(dir, "layers"))
			return err
		})
		return err
	})
	return out, err
}

// write saves the new files that the layers need, and says how large they are.
func (t *Stack) write(dir string) (int64, error) {
	size := int64(0)
	for _, l := range t.layers {
		for _, file := range l.files() {
			v := t.fresh[file]
			if v == nil {
				continue
			}
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return 0, err
			}
			err := writeFile(filepath.Join(dir, file), func(w io.Writer) error {
				switch v := v.(type) {
				case *terrain.Map:
					size += int64(4 * len(v.Heights))
					return v.WriteR32(w)
				case *terrain.Piece:
					size += int64(4 * len(v.Heights))
					return v.Write(w)
				case *Patch:
					size += int64(v.Len())
					return v.Write(w)
				case terrain.Area:
					size += int64(len(v))
					_, err := w.Write(v)
					return err
				}
				return nil
			})
			if err != nil {
				return 0, err
			}
		}
	}
	return size, nil
}

// forStroke gives the layers a brush stroke goes into: hand edits on top. What
// was only in heights.r32 until now is copied before that changes.
func (s *Store) forStroke(m *Map) (layers []Layer, size int64, err error) {
	layers = slices.Clone(m.Layers)
	if onTop(layers) {
		layers[len(layers)-1].File = "" // heights.r32 has it
		return layers, 0, nil
	}
	if len(layers) >= maxLayers {
		return nil, 0, bad("a map can have up to %d layers; delete some first", maxLayers)
	}
	if layers[0].File == "" {
		layers[0].File = newID() + ".r32"
		if err := os.MkdirAll(s.path(m.ID, "layers"), 0o700); err != nil {
			return nil, 0, err
		}
		if err := copyFile(s.path(m.ID, "layers", layers[0].File), s.path(m.ID, "heights.r32")); err != nil {
			return nil, 0, err
		}
		size = int64(4 * m.Size * m.Size)
	}
	return append(layers, Layer{ID: newID(), Kind: HandEdits, Name: "Hand edits"}), size, nil
}

// stacks gives the lists of layers that a map may still need: its own, those
// of its snapshots and, with history, those that undo and redo go back to.
func (s *Store) stacks(m *Map, history bool) ([][]Layer, error) {
	all := [][]Layer{m.Layers}
	for _, sn := range m.Snapshots {
		if sn.Layers {
			layers, err := readJSON[[]Layer](s.path(m.ID, "snapshots", sn.ID+".layers"))
			if err != nil {
				return nil, err
			}
			all = append(all, layers)
		}
	}
	for _, step := range m.History {
		if history && step.Layers {
			c, err := readJSON[layerChange](s.stepPath(m, step.ID) + ".layers")
			if err != nil {
				return nil, err
			}
			all = append(all, c.Before, c.After)
		}
	}
	return all, nil
}

func layerFiles(stacks [][]Layer) []string {
	var files []string
	for _, layers := range stacks {
		for _, l := range layers {
			for _, f := range l.files() {
				if !slices.Contains(files, f) {
					files = append(files, f)
				}
			}
		}
	}
	return files
}

// sweep removes the files of layers that nothing can bring back.
func (s *Store) sweep(m *Map) error {
	dir, err := os.ReadDir(s.path(m.ID, "layers"))
	if err != nil || len(dir) == 0 {
		return nil // no layer ever had a file
	}
	stacks, err := s.stacks(m, true)
	if err != nil {
		return err
	}
	needed := layerFiles(stacks)
	for _, f := range dir {
		if !slices.Contains(needed, f.Name()) {
			os.Remove(s.path(m.ID, "layers", f.Name()))
		}
	}
	return nil
}

var validFile = map[string]*regexp.Regexp{
	Ground:    regexp.MustCompile(`^[0-9a-f]{16}\.r32$`),
	Terrain:   regexp.MustCompile(`^[0-9a-f]{16}\.r32$`),
	HandEdits: regexp.MustCompile(`^[0-9a-f]{16}\.edits$`),
	"mask":    regexp.MustCompile(`^[0-9a-f]{16}\.bits$`),
	"piece":   regexp.MustCompile(`^[0-9a-f]{16}\.piece$`),
}

// checkLayers looks over a list of layers that came from outside.
func checkLayers(layers []Layer) error {
	broken := bad("the project is damaged: its layers don't fit together")
	if len(layers) == 0 || len(layers) > maxLayers || layers[0].Hidden {
		return broken
	}
	seen := map[string]bool{}
	for i := range layers {
		l := &layers[i]
		l.Name = CleanName(l.Name)
		if l.From != nil {
			g := *l.From
			g.Step = 1
			if g.Check() != nil {
				l.From = nil
			}
		}
		// The files that are only in heights.r32.
		live := l.Kind == Ground && len(layers) == 1 || l.Kind == HandEdits && i == len(layers)-1 && !l.Hidden
		file, ok := validFile[l.Kind]
		switch {
		case !validID.MatchString(l.ID), seen[l.ID], (l.Kind == Ground) != (i == 0),
			!(l.Blend >= 0 && l.Blend <= terrain.MaxSize), l.Mask != "" && !validFile["mask"].MatchString(l.Mask),
			ok && !(live && l.File == "") && !file.MatchString(l.File), !ok && l.File != "",
			l.Kind == Process && (l.Process == nil || l.Process.Check() != nil),
			(l.With != "") != (l.Kind == Process && l.Process.Kind == "combine"), l.With != "" && !validFile[Terrain].MatchString(l.With),
			(l.Piece != "") != (l.Kind == Feature && l.Feature != nil && l.Feature.Kind == "piece" || l.Kind == Process && l.Process.Kind == "join"), l.Piece != "" && !validFile["piece"].MatchString(l.Piece),
			l.Kind == Feature && (l.Feature == nil || l.Feature.Check() != nil),
			!ok && l.Kind != Process && l.Kind != Feature:
			return broken
		}
		seen[l.ID] = true
	}
	return nil
}

// importLayer copies the file of a layer that came from outside.
func importLayer(w io.Writer, r io.Reader, name string, size int) error {
	switch filepath.Ext(name) {
	case ".r32":
		return copyHeights(w, r, size)
	case ".bits":
		return copyArea(w, r, name, size)
	case ".tex":
		return importTexture(w, r)
	case ".piece":
		return importPiece(w, r)
	}
	p, err := readEdits(r, size)
	if err != nil {
		return bad("the project is damaged: %v", err)
	}
	return p.Write(w)
}
