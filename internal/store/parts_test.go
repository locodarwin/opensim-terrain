package store

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

func (s *Store) bump(t *testing.T, id string, x, y int, by float32) *Map {
	t.Helper()
	m, h, err := s.Heights(id, "")
	if err != nil {
		t.Fatal(err)
	}
	now := h.Clone()
	now.Heights[y*h.W+x] += by
	return must[*Map](t)(s.Edit(id, m.Rev, "Bump", changed(h, now)))
}

func states(t *testing.T, s *Store, id string) string {
	t.Helper()
	all := must[[]PartState](t)(s.PartStates(must[*Map](t)(s.Get(id))))
	out := []string{}
	for _, p := range all {
		out = append(out, p.State)
	}
	return strings.Join(out, " ")
}

func TestSplittingAndEditingTogether(t *testing.T) {
	s := open(t, t.TempDir())
	h, p := hills(t, 1, 512)
	m := must[*Map](t)(s.Create("Land", h, 25, p))
	if _, err := s.Split(m.ID, m.Rev, 512, func(Part) string { return "x" }); err == nil {
		t.Error("split into one")
	}
	if _, err := s.Split(m.ID, m.Rev, 384, func(Part) string { return "x" }); err == nil {
		t.Error("split into regions of a size that doesn't fit")
	}
	m = must[*Map](t)(s.Split(m.ID, m.Rev, 256, func(p Part) string { return "Land " + string(rune('A'+p.X/256+p.Y/128)) }))
	if len(m.Parts) != 4 || states(t, s, m.ID) != "same same same same" || m.Synced != m.Rev {
		t.Fatalf("made %+v", m.Parts)
	}
	ne := m.Parts[3]
	r, was, err := s.Heights(ne.Map, "")
	if err != nil || r.Name != "Land D" || r.Water != 25 || ne.X != 256 || ne.Y != 256 || was.At(3, 5) != h.At(259, 261) {
		t.Fatalf("the north-eastern region is %+v at %+v, %v", r, ne, err)
	}

	// One stroke over the corner where all four meet.
	_, now, _ := s.Heights(m.ID, "")
	next := now.Clone()
	for y := 250; y < 262; y++ {
		for x := 250; x < 262; x++ {
			next.Heights[y*512+x] += 7
		}
	}
	m = must[*Map](t)(s.Edit(m.ID, m.Rev, "Raise", changed(now, next)))
	if m.Synced == m.Rev {
		t.Error("the landscape says its regions have the stroke")
	}
	m, sent, err := s.SendParts(ctx, m.ID, m.Rev, false)
	if err != nil || sent != 4 || m.Synced != m.Rev || states(t, s, m.ID) != "same same same same" {
		t.Fatalf("sent %d, %v, %s", sent, err, states(t, s, m.ID))
	}
	for _, p := range m.Parts {
		if !slices.Equal(heights(t, s, p.Map, ""), next.Part(p.X, p.Y, 256, 256).Heights) {
			t.Error("a region isn't what the landscape shows")
		}
	}
	if m, sent, err = s.SendParts(ctx, m.ID, m.Rev, false); err != nil || sent != 0 {
		t.Errorf("sent %d again, %v", sent, err)
	}

	// A region that was changed by itself.
	r = s.bump(t, m.Parts[1].Map, 10, 20, 3)
	if got := states(t, s, m.ID); got != "same changed same same" {
		t.Errorf("the regions are %s", got)
	}
	m = s.bump(t, m.ID, 0, 0, 1)
	if _, _, err := s.SendParts(ctx, m.ID, m.Rev, false); err == nil {
		t.Error("what was done to the region was replaced without asking")
	}
	m = must[*Map](t)(s.TakeParts(m.ID, m.Rev))
	if got := heights(t, s, m.ID, "")[20*512+266]; got != next.At(266, 20)+3 {
		t.Errorf("the change didn't come in: %v", got)
	}
	if m.Synced == m.Rev || states(t, s, m.ID) != "same same same same" {
		t.Error("the landscape's own change was forgotten")
	}
	if m, sent, err = s.SendParts(ctx, m.ID, m.Rev, false); err != nil || sent != 1 {
		t.Errorf("sent %d, %v", sent, err)
	}
	r = s.bump(t, m.Parts[1].Map, 10, 20, 3)
	if m, sent, err = s.SendParts(ctx, m.ID, m.Rev, true); err != nil || sent != 1 {
		t.Errorf("sent %d, %v", sent, err)
	}
	if got := must[*Map](t)(s.Get(r.ID)); got.History[got.Done-1].Label != "changes from Land" {
		t.Errorf("the step in the region is %+v", got.History)
	}

	must[*Map](t)(s.Trash(m.Parts[2].Map))
	if got := states(t, s, m.ID); got != "same same gone same" {
		t.Errorf("the regions are %s", got)
	}
	if _, _, err := s.SendParts(ctx, m.ID, m.Rev, false); err != nil {
		t.Error(err)
	}
	if c := must[*Map](t)(s.Duplicate(m.ID)); len(c.Parts) != 0 {
		t.Error("a copy has the same regions")
	}
	var file bytes.Buffer
	if err := s.Export(m.ID, &file); err != nil {
		t.Fatal(err)
	}
	if c := must[*Map](t)(s.Import(bytes.NewReader(file.Bytes()), int64(file.Len()))); len(c.Parts) != 0 {
		t.Error("a project has regions that may not be here")
	}
	if m = must[*Map](t)(s.Release(m.ID)); len(m.Parts) != 0 {
		t.Error("the regions weren't let go")
	}
}

func TestLandscapeOfDifferentSizes(t *testing.T) {
	s := open(t, t.TempDir())
	ids := []string{}
	for i, size := range []int{512, 256, 256} {
		h, p := hills(t, uint64(i), size)
		ids = append(ids, must[*Map](t)(s.Create("R", h, 20, p)).ID)
	}
	m := must[*Map](t)(s.Landscape("All", 20, []Part{{Map: ids[0]}, {Map: ids[1], X: 512}, {Map: ids[2], X: 512, Y: 512}}))
	if m.Size != 768 || !m.Areas.Protected {
		t.Fatalf("made %+v", m)
	}
	all := must[*terrain.Map](t)(s.whole(m.ID))
	if all.At(600, 300) != 10 || all.At(600, 10) != heights(t, s, ids[1], "")[10*256+88] {
		t.Errorf("a gap is at %v", all.At(600, 300))
	}
	if again := s.bump(t, m.ID, 600, 300, 5); again.Rev != m.Rev {
		t.Error("ground where there is no region changed")
	}
	s.bump(t, m.ID, 600, 600, 5)
	for _, wrong := range [][]Part{{}, {{Map: ids[0]}, {Map: ids[1]}}, {{Map: ids[0], X: 100}}, {{Map: ids[0]}, {Map: ids[0], X: 512}}, {{Map: ids[0], X: 3840}}, {{Map: "0000000000000000"}}, {{Map: ids[0], X: -256}}} {
		if _, err := s.Landscape("Wrong", 20, wrong); err == nil {
			t.Errorf("made a landscape of %+v", wrong)
		}
	}
	h, p := hills(t, 7, 256)
	o := must[*Map](t)(s.Create("Mine", h, 20, p))
	o = restack(t, s, o, func(l *Stack) error {
		big, _ := hills(t, 0, 512)
		return l.Join(terrain.Process{Kind: "join", Sides: "e", Width: 50}, m, big, -256, false, 0)
	})
	addsUp(t, s, o.ID)
	var file bytes.Buffer
	if err := s.Export(o.ID, &file); err != nil {
		t.Fatal(err)
	}
	c := must[*Map](t)(s.Import(bytes.NewReader(file.Bytes()), int64(file.Len())))
	addsUp(t, s, c.ID)
}
