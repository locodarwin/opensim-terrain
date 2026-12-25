package store

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func flat(size int, h float32) *terrain.Map {
	m := terrain.New(size, size)
	for i := range m.Heights {
		m.Heights[i] = h
	}
	return m
}

func heights(t *testing.T, s *Store, id, snapshot string) []float32 {
	t.Helper()
	_, h, err := s.Heights(id, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	return h.Heights
}

// change alters a few squares of a map. The patch has every tile, as Replace
// sends; the store has to work out which ones changed.
func change(m *terrain.Map, r *rand.Rand) *Patch {
	for range 1 + r.IntN(3) {
		x0, y0, n := r.IntN(m.W), r.IntN(m.H), 1+r.IntN(90)
		h := r.Float32() * 50
		for y := y0; y < min(m.H, y0+n); y++ {
			for x := x0; x < min(m.W, x0+n); x++ {
				m.Heights[y*m.W+x] = h
			}
		}
	}
	return wholePatch(m)
}

func TestEditsAndUndoMatchAModel(t *testing.T) {
	s := open(t, t.TempDir())
	r := rand.New(rand.NewPCG(1, 2))
	now := flat(512, 20)
	m := must[*Map](t)(s.Create("Test", now, 20, nil))
	states := [][]float32{slices.Clone(now.Heights)}
	done := 0
	for range 120 {
		var err error
		switch n := r.IntN(10); {
		case n < 5:
			copy(now.Heights, states[done])
			p := change(now, r)
			before := m.Rev
			m, err = s.Edit(m.ID, m.Rev, "Edit", p)
			if err == nil && m.Rev > before {
				states = append(states[:done+1], slices.Clone(now.Heights))
				done++
			}
		case n < 8 && done > 0:
			m, _, err = s.Undo(m.ID, m.Rev, false)
			done--
		case done < len(states)-1:
			m, _, err = s.Undo(m.ID, m.Rev, true)
			done++
		}
		if err != nil {
			t.Fatal(err)
		}
		if m.Done != done || len(m.History) != len(states)-1 {
			t.Fatalf("%d of %d steps, want %d of %d", m.Done, len(m.History), done, len(states)-1)
		}
		if !slices.Equal(heights(t, s, m.ID, ""), states[done]) {
			t.Fatal("the heights are wrong")
		}
	}
	checkHistory(t, s, m)
}

// checkHistory looks for files that nothing needs, or that are missing.
func checkHistory(t *testing.T, s *Store, m *Map) {
	t.Helper()
	want := len(m.History)
	for _, step := range m.History {
		if step.Layers {
			want++
		}
	}
	if files := must[[]os.DirEntry](t)(os.ReadDir(s.path(m.ID, "history"))); len(files) != want {
		t.Errorf("%d history files, not %d", len(files), want)
	}
	var there []string
	for _, f := range must[[]os.DirEntry](t)(os.ReadDir(s.path(m.ID, "layers"))) {
		there = append(there, f.Name())
	}
	needed := layerFiles(must[[][]Layer](t)(s.stacks(m, true)))
	slices.Sort(needed)
	if !slices.Equal(needed, there) {
		t.Errorf("layer files %v, not %v", there, needed)
	}
}

func TestUndoReturnsWhatChanged(t *testing.T) {
	s := open(t, t.TempDir())
	h := flat(256, 20)
	m := must[*Map](t)(s.Create("Test", h, 20, nil))
	h.Heights[70*256+200] = 33 // tile 3 across, 1 up
	m = must[*Map](t)(s.Edit(m.ID, m.Rev, "Raise", wholePatch(h)))
	m, p, err := s.Undo(m.ID, m.Rev, false)
	if err != nil || !slices.Equal(p.Tiles, []uint32{1*4 + 3}) {
		t.Fatalf("changed %v, %v", p, err)
	}
	var b bytes.Buffer
	if err := p.Write(&b); err != nil || b.Len() != p.Len() {
		t.Fatalf("wrote %d of %d bytes, %v", b.Len(), p.Len(), err)
	}
	again := must[*Patch](t)(ReadPatch(&b, 256))
	if !bytes.Equal(again.Data, p.Data) {
		t.Error("the patch changed on the way")
	}
	if _, _, err := s.Undo(m.ID, m.Rev, false); err == nil {
		t.Error("undid more than was done")
	}
}

// A crash can lose the heights after the step was recorded. Opening the map
// again has to finish the step, whichever way it was going.
func TestInterruptedWriteIsFinished(t *testing.T) {
	for _, step := range []string{"edit", "undo", "redo"} {
		dir := t.TempDir()
		s := open(t, dir)
		h := flat(256, 20)
		m := must[*Map](t)(s.Create("Test", h, 20, nil))
		h.Heights[5] = 44
		edited := slices.Clone(h.Heights)
		file := s.path(m.ID, "heights.r32")
		old := must[[]byte](t)(os.ReadFile(file))
		m = must[*Map](t)(s.Edit(m.ID, m.Rev, "Raise", wholePatch(h)))
		want := edited
		if step != "edit" {
			old = must[[]byte](t)(os.ReadFile(file))
			m, _, _ = s.Undo(m.ID, m.Rev, false)
			want = flat(256, 20).Heights
		}
		if step == "redo" {
			old = must[[]byte](t)(os.ReadFile(file))
			_, _, _ = s.Undo(m.ID, m.Rev, true)
			want = edited
		}
		if err := os.WriteFile(file, old, 0o600); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(heights(t, open(t, dir), m.ID, ""), want) {
			t.Errorf("the %s was lost", step)
		}
	}
}

func TestStaleEditIsRefused(t *testing.T) {
	s := open(t, t.TempDir())
	h := flat(256, 20)
	m := must[*Map](t)(s.Create("Test", h, 20, nil))
	h.Heights[0] = 30
	must[*Map](t)(s.Edit(m.ID, m.Rev, "First tab", wholePatch(h)))
	h.Heights[0] = 40
	if _, err := s.Edit(m.ID, m.Rev, "Second tab", wholePatch(h)); !errors.Is(err, ErrConflict) {
		t.Errorf("got %v", err)
	}
	if heights(t, s, m.ID, "")[0] != 30 {
		t.Error("the first tab's work was overwritten")
	}
}

func TestHistoryIsBounded(t *testing.T) {
	s := open(t, t.TempDir())
	h := flat(2048, 20)
	m := must[*Map](t)(s.Create("Test", h, 20, nil))
	for i := range 20 { // 32 MiB each
		m = must[*Map](t)(s.Replace(m.ID, m.Rev, "Fill", flat(2048, float32(i)), nil))
	}
	total := int64(0)
	for _, st := range m.History {
		total += st.Bytes
	}
	if total > maxHistory || len(m.History) < 10 {
		t.Errorf("%d steps, %d bytes", len(m.History), total)
	}
	checkHistory(t, s, m)
}

func TestSnapshotsDuplicatesAndProjects(t *testing.T) {
	s := open(t, t.TempDir())
	m := must[*Map](t)(s.Create("  Bay   View ", flat(256, 20), 21, nil))
	notes, tags := "For Harbor", []string{"Coast", "coast ", "", "Test Grid"}
	must[*Map](t)(s.SetDetails(m.ID, Details{Notes: &notes, Tags: &tags}))
	m = must[*Map](t)(s.Snapshot(m.ID, "before the river"))
	m = must[*Map](t)(s.Replace(m.ID, m.Rev, "Fill", flat(256, 50), nil))

	copied := must[*Map](t)(s.Duplicate(m.ID))
	name := filepath.Join(t.TempDir(), "p.zip")
	f := must[*os.File](t)(os.Create(name))
	defer f.Close()
	if err := s.Export(m.ID, f); err != nil {
		t.Fatal(err)
	}
	info := must[os.FileInfo](t)(f.Stat())
	other := open(t, t.TempDir())
	imported := must[*Map](t)(other.Import(f, info.Size()))

	for what, c := range map[string]struct {
		s *Store
		m *Map
	}{"original": {s, m}, "copy": {s, copied}, "import": {other, imported}} {
		if heights(t, c.s, c.m.ID, "")[9] != 50 || heights(t, c.s, c.m.ID, c.m.Snapshots[0].ID)[9] != 20 {
			t.Errorf("%s: wrong heights", what)
		}
		if c.m.Notes != notes || !slices.Equal(c.m.Tags, []string{"coast", "test grid"}) || c.m.Water != 21 {
			t.Errorf("%s: wrong details: %+v", what, c.m)
		}
	}
	if imported.Name != "Bay View" || copied.Name != "Bay View copy" {
		t.Errorf("named %q and %q", imported.Name, copied.Name)
	}
	m = must[*Map](t)(s.DeleteSnapshot(m.ID, m.Snapshots[0].ID))
	if len(m.Snapshots) != 0 || len(must[[]os.DirEntry](t)(os.ReadDir(s.path(m.ID, "snapshots")))) != 0 {
		t.Error("the snapshot is still there")
	}
}

func TestTrash(t *testing.T) {
	s := open(t, t.TempDir())
	m := must[*Map](t)(s.Create("Test", flat(256, 20), 20, nil))
	if s.Delete(m.ID) == nil {
		t.Error("deleted a map that wasn't in the trash")
	}
	must[*Map](t)(s.Trash(m.ID))
	if err := s.Purge(time.Now().Add(29 * 24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if m = must[*Map](t)(s.Restore(m.ID)); m.Trashed != nil {
		t.Error("still in the trash")
	}
	must[*Map](t)(s.Trash(m.ID))
	if err := s.Purge(time.Now().Add(31 * 24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(m.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestBadPatchesAndIDs(t *testing.T) {
	s := open(t, t.TempDir())
	for _, id := range []string{"", "..", "../../etc", "0123456789abcdeX", "0123456789abcdef"} {
		if _, err := s.Get(id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q gave %v", id, err)
		}
	}
	good := wholePatch(flat(256, 20))
	for name, change := range map[string]func(p *Patch){
		"not a number": func(p *Patch) { copy(p.Data, []byte{0, 0, 0xc0, 0x7f}) },
		"too high":     func(p *Patch) { copy(p.Data, []byte{0, 0, 0, 0x7f}) },
		"out of order": func(p *Patch) { p.Tiles[1] = 0 },
		"off the map":  func(p *Patch) { p.Tiles[15] = 16 },
		"cut short":    func(p *Patch) { p.Data = p.Data[:100] },
	} {
		p := &Patch{Tiles: slices.Clone(good.Tiles), Data: slices.Clone(good.Data)}
		change(p)
		var b bytes.Buffer
		p.Write(&b)
		if _, err := ReadPatch(&b, 256); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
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
