package store

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

var ctx = context.Background()

func hills(t *testing.T, seed uint64, size int) (*terrain.Map, *terrain.Params) {
	t.Helper()
	p := &terrain.Params{Kind: "hills", Size: size, Seed: seed, Min: 10, Max: 60, Feature: 200, Roughness: 0.4, Step: 1}
	return must[*terrain.Map](t)(terrain.Generate(ctx, *p)), p
}

func road(points ...terrain.Point) terrain.Feature {
	return terrain.Feature{Kind: "road", Points: points, Width: 8, Blend: 6, Slope: 10, Water: 20, Dry: true}
}

// restack changes a map and checks that what comes back is what changed.
func restack(t *testing.T, s *Store, m *Map, f func(l *Stack) error) *Map {
	t.Helper()
	was := must[*terrain.Map](t)(s.whole(m.ID))
	shown, tried, err := s.Try(ctx, m.ID, 1, f)
	if err != nil {
		t.Fatal(err)
	}
	m, p, err := s.Restack(ctx, m.ID, m.Rev, func(l *Stack) (string, error) { return "Change", f(l) })
	if err != nil {
		t.Fatal(err)
	}
	now := must[*terrain.Map](t)(s.whole(m.ID))
	if !slices.Equal(shown.Heights, now.Heights) {
		t.Error("what was saved isn't what was shown")
	}
	if !slices.Equal(p.Tiles, tried.Tiles) || !bytes.Equal(p.Data, tried.Data) || !slices.Equal(changed(was, now).Tiles, p.Tiles) {
		t.Error("the tiles that changed are wrong")
	}
	return m
}

func (s *Store) whole(id string) (*terrain.Map, error) {
	_, h, err := s.Heights(id, "")
	return h, err
}

func layerNames(m *Map) string {
	var names []string
	for _, l := range m.Layers {
		names = append(names, l.Name)
	}
	return strings.Join(names, ", ")
}

// addsUp puts a map together from its files alone and compares.
func addsUp(t *testing.T, s *Store, id string) {
	t.Helper()
	s.cache.maps = nil
	err := s.view(id, func(m *Map) error {
		l, err := s.stack(ctx, m, 1)
		if err != nil {
			return err
		}
		if err := l.settle(); err != nil {
			return err
		}
		h, err := l.compose(l.layers, 0)
		if err != nil {
			return err
		}
		for i := range h.Heights {
			if !same(h.Heights[i], l.live.Heights[i]) {
				return fmt.Errorf("at %d, %d the layers (%s) add up to %v, and the map is %v", i%h.W, i/h.W, layerNames(m), h.Heights[i], l.live.Heights[i])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLayersAddUpWhateverIsDone(t *testing.T) {
	did := make([]map[string]int, 8)
	t.Run("all", func(t *testing.T) {
		for i := range did {
			did[i] = map[string]int{}
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				t.Parallel()
				doAnything(t, uint64(i), did[i])
			})
		}
	})
	for _, k := range []string{"stroke", "undo", "redo", "draw", "change", "move", "hide", "delete", "lay", "process", "ground", "restore", "lift", "paste", "piece", "turn", "slide", "combine", "join"} {
		n := 0
		for _, d := range did {
			n += d[k]
		}
		if n == 0 {
			t.Errorf("%s was never tried", k)
		}
	}
}

func doAnything(t *testing.T, seed uint64, did map[string]int) {
	dir := t.TempDir()
	s := open(t, dir)
	r := rand.New(rand.NewPCG(3, seed))
	h, p := hills(t, 1, 256)
	m := must[*Map](t)(s.Create("Test", h, 20, p))
	type state struct {
		h     []float32
		names string
	}
	now := func() state { return state{heights(t, s, m.ID, ""), layerNames(m)} }
	states, done := []state{now()}, 0
	spot := func() terrain.Point { return terrain.Point{r.Float64() * 256, r.Float64() * 256} }
	pick := func(kind string) string {
		var ids []string
		for _, l := range m.Layers[1:] {
			if kind == "" || l.Kind == kind && l.Piece == "" {
				ids = append(ids, l.ID)
			}
		}
		if len(ids) == 0 {
			return ""
		}
		return ids[r.IntN(len(ids))]
	}
	for i := range 120 {
		if i%40 == 39 { // as after a restart
			s = open(t, dir)
		}
		rev := m.Rev
		what := []string{"stroke", "stroke", "undo", "undo", "redo", "draw", "draw", "change", "change", "move", "hide", "delete", "protect", "select", "lay", "process", "ground", "snapshot", "restore", "lift", "paste", "piece", "turn", "turn", "slide", "combine", "join", "unprotect"}[r.IntN(28)]
		id := pick("")
		switch what {
		case "stroke":
			h := must[*terrain.Map](t)(s.whole(m.ID))
			m = must[*Map](t)(s.Edit(m.ID, m.Rev, "Stroke", change(h, r)))
		case "undo", "redo":
			to := done - 1
			if what == "redo" {
				to = done + 1
			}
			if to < 0 || to >= len(states) {
				continue
			}
			was := must[*terrain.Map](t)(s.whole(m.ID))
			next, p, err := s.Undo(m.ID, m.Rev, what == "redo")
			if err != nil {
				t.Fatal(err)
			}
			m, done = next, to
			if got := now(); !slices.Equal(got.h, states[to].h) || got.names != states[to].names {
				t.Fatalf("%s gave %s, not %s", what, got.names, states[to].names)
			}
			if !slices.Equal(p.Tiles, changed(was, must[*terrain.Map](t)(s.whole(m.ID))).Tiles) {
				t.Fatal("undo sent the wrong tiles")
			}
			did[what]++
			addsUp(t, s, m.ID)
			continue
		case "draw":
			if len(m.Layers) > 12 {
				continue
			}
			f := []terrain.Feature{road(spot(), spot(), spot()),
				{Kind: "lake", Points: []terrain.Point{spot(), spot(), spot()}, Depth: 5, Blend: 10, Water: 20, Flood: true},
				{Kind: "ridge", Points: []terrain.Point{spot(), spot()}, Width: 60, Height: 20, Rough: 0.5},
				{Kind: "pad", Points: []terrain.Point{spot()}, Width: 40, Length: 30, Blend: 9}}[r.IntN(4)]
			m = restack(t, s, m, func(l *Stack) error { _, err := l.Draw("", f); return err })
		case "change":
			if id = pick(Feature); id == "" {
				continue
			}
			f := road(spot(), spot())
			m = restack(t, s, m, func(l *Stack) error { _, err := l.Draw(id, f); return err })
		case "move", "hide", "delete":
			if id == "" {
				continue
			}
			to, hidden := 1+r.IntN(len(m.Layers)-1), r.IntN(3) > 0
			m = restack(t, s, m, func(l *Stack) (err error) {
				switch what {
				case "move":
					_, err = l.Move(id, to)
				case "hide":
					_, err = l.Hide(id, hidden)
				case "delete":
					_, err = l.Delete(id)
				}
				return err
			})
		case "protect", "select":
			a := make(terrain.Area, terrain.AreaBytes(256))
			at := r.IntN(len(a) / 2)
			for i := at; i < at+len(a)/3; i++ {
				a[i] = 0xff
			}
			if r.IntN(3) == 0 {
				a = nil
			}
			m = must[*Map](t)(s.SetArea(m.ID, map[string]string{"protect": Protected, "select": Selected}[what], a))
			continue
		case "lay":
			if !m.Areas.Selected || len(m.Layers) > 12 {
				continue
			}
			h, _ := hills(t, uint64(i), 256)
			m = restack(t, s, m, func(l *Stack) error { return l.Lay(h, "Piece", 10) })
		case "process":
			if len(m.Layers) > 12 {
				continue
			}
			p := terrain.Process{Kind: "terraces", Water: 20, Height: 6, Strength: 1}
			within := m.Areas.Selected
			m = restack(t, s, m, func(l *Stack) error { return l.Process(p, "Terraces", within, 5) })
		case "ground":
			h, p := hills(t, uint64(i), 256)
			keep := r.IntN(3) > 0
			m = restack(t, s, m, func(l *Stack) error { return l.Replace(h, "Hills", p, 8, keep) })
			if m.Generated.Seed != uint64(i) {
				t.Fatal("the map has the wrong settings")
			}
		case "lift", "paste":
			if !m.Areas.Selected || len(m.Layers) > 12 {
				continue
			}
			if what == "lift" {
				m = restack(t, s, m, func(l *Stack) error { _, err := l.Lift(); return err })
				break
			}
			clip, at := must[Clip](t)(s.Copy(ctx, m.ID)), spot()
			m = restack(t, s, m, func(l *Stack) error { _, err := l.Paste(clip.ID, at); return err })
		case "piece":
			i := slices.IndexFunc(m.Layers, func(l Layer) bool { return l.Kind == Feature && l.Piece != "" })
			if i < 0 {
				continue
			}
			f := *m.Layers[i].Feature
			f.Points, f.Turn, f.Scale, f.Flip, f.Meet, f.Height = []terrain.Point{spot()}, r.Float64()*360, 0.5+r.Float64(), r.IntN(2) > 0, r.IntN(2) > 0, 5
			m = restack(t, s, m, func(l *Stack) error { _, err := l.Draw(m.Layers[i].ID, f); return err })
		case "turn", "slide":
			if m.Areas.Protected {
				continue
			}
			p := terrain.Placement{Size: 256, Turn: r.IntN(4), FlipEW: r.IntN(2) > 0, FlipNS: r.IntN(2) > 0}
			if what == "slide" {
				p = terrain.Placement{Size: 256, East: float64(r.IntN(200) - 100), North: float64(r.IntN(200) - 100)}
			}
			p.From = 256
			want := must[*terrain.Map](t)(p.Heights(ctx, must[*terrain.Map](t)(s.whole(m.ID)), 7))
			m = restack(t, s, m, func(l *Stack) error { return l.Place(p, 7) })
			for i, h := range heights(t, s, m.ID, "") {
				if d := h - want.Heights[i]; max(d, -d) > near && what == "turn" {
					t.Fatalf("the map isn't what it was, moved: %v and not %v", h, want.Heights[i])
				}
			}
		case "combine":
			if len(m.Layers) > 12 {
				continue
			}
			h, _ := hills(t, uint64(i), 256)
			p := terrain.Process{Kind: "combine", Mode: "highest", Strength: 0.5}
			m = restack(t, s, m, func(l *Stack) error { return l.Combine(p, &Map{Name: "Other"}, h, m.Areas.Selected, 5) })
		case "join":
			if len(m.Layers) > 12 {
				continue
			}
			h, _ := hills(t, uint64(i), 256)
			p := terrain.Process{Kind: "join", Sides: "nesw"[i%4 : i%4+1], Width: 40}
			shift := r.IntN(2) * 100
			m = restack(t, s, m, func(l *Stack) error {
				return l.Join(p, &Map{Name: "Next"}, h, shift, m.Areas.Selected, 5)
			})
		case "unprotect":
			m = must[*Map](t)(s.SetArea(m.ID, Protected, nil))
			continue
		case "snapshot":
			m = must[*Map](t)(s.Snapshot(m.ID, "S"))
			continue
		case "restore":
			if len(m.Snapshots) == 0 {
				continue
			}
			sn := m.Snapshots[r.IntN(len(m.Snapshots))].ID
			m = restack(t, s, m, func(l *Stack) error { _, err := l.Snapshot(sn); return err })
			if want := heights(t, s, m.ID, sn); !m.Areas.Protected && !slices.Equal(want, heights(t, s, m.ID, "")) {
				t.Fatal("the snapshot came back different")
			}
		}
		if m.Rev > rev {
			states, done = append(states[:done+1], now()), done+1
			did[what]++
		}
		addsUp(t, s, m.ID)
	}
	checkHistory(t, s, m)
}

func TestProtectedGroundStaysUnderLayers(t *testing.T) {
	s := open(t, t.TempDir())
	h, p := hills(t, 1, 256)
	m := must[*Map](t)(s.Create("Test", h, 20, p))
	a := make(terrain.Area, terrain.AreaBytes(256))
	for i := range a[:len(a)/2] {
		a[i] = 0xff // the southern half
	}
	var id string
	draw := func(f terrain.Feature) func(l *Stack) error {
		return func(l *Stack) error { _, err := l.Draw(id, f); return err }
	}
	m = restack(t, s, m, draw(road(terrain.Point{60, 0}, terrain.Point{60, 256})))
	id = m.Layers[1].ID
	half := func() []float32 { return heights(t, s, m.ID, "")[:128*256] }
	south := half()
	m = must[*Map](t)(s.SetArea(m.ID, Protected, a))
	// Moving the road, changing the ground, deleting: the south never moves.
	m = restack(t, s, m, draw(road(terrain.Point{180, 0}, terrain.Point{180, 256})))
	if !slices.Equal(half(), south) {
		t.Fatal("moving a road changed protected ground")
	}
	if got := layerNames(m); got != "Hills, Road, Protected ground" {
		t.Errorf("layers: %s", got)
	}
	other, q := hills(t, 9, 256)
	m = restack(t, s, m, func(l *Stack) error { return l.Replace(other, "Hills", q, 10, true) })
	m = restack(t, s, m, func(l *Stack) error { _, err := l.Delete(id); return err })
	if !slices.Equal(half(), south) {
		t.Fatal("protected ground changed")
	}
	// The road is gone from the north without a trace.
	if d := heights(t, s, m.ID, "")[200*256+180] - other.Heights[200*256+180]; math.Abs(float64(d)) > 0.001 {
		t.Errorf("the road left %v m behind", d)
	}
}

func TestNewGroundKeepsWhatIsOnTop(t *testing.T) {
	s := open(t, t.TempDir())
	h, p := hills(t, 1, 512)
	m := must[*Map](t)(s.Create("Test", h, 20, p))
	raised := h.Clone()
	for i := range 40 * 512 {
		raised.Heights[300*512+i] += 7
	}
	m = must[*Map](t)(s.Edit(m.ID, m.Rev, "Raise", wholePatch(raised)))
	m = restack(t, s, m, func(l *Stack) error {
		_, err := l.Draw("", terrain.Feature{Kind: "pad", Points: []terrain.Point{{100, 100}}, Width: 50, Length: 50, Blend: 5, Level: new(33.0)})
		return err
	})
	other, q := hills(t, 2, 512)
	replace := func(l *Stack) error { return l.Replace(other, "Hills", q, 0, true) }
	m = restack(t, s, m, replace)
	now := heights(t, s, m.ID, "")
	if now[100*512+100] != 33 {
		t.Errorf("the pad is at %v", now[100*512+100])
	}
	at := 320*512 + 9
	if d := now[at] - other.Heights[at]; math.Abs(float64(d-7)) > 0.001 {
		t.Errorf("the hand edits add %v", d)
	}
	if now[9] != other.Heights[9] {
		t.Error("the new ground isn't there")
	}
	rough, _, err := s.Try(ctx, m.ID, 4, func(l *Stack) error { return l.Replace(other.Every(4), "Hills", q, 0, true) })
	if err != nil || rough.W != 128 || rough.At(25, 25) != 33 || math.Abs(float64(rough.At(2, 80)-now[320*512+8])) > 0.001 {
		t.Errorf("a rough preview is wrong: %v", err)
	}
	m, _, err = s.Undo(m.ID, m.Rev, false)
	if err != nil || m.Generated.Seed != 1 {
		t.Errorf("undo left the settings of the new ground: %v", err)
	}
	m = restack(t, s, m, func(l *Stack) error { return l.Replace(other, "Hills", q, 0, false) })
	if !slices.Equal(heights(t, s, m.ID, ""), other.Heights) || len(m.Layers) != 1 {
		t.Error("something was kept that shouldn't be")
	}
}

func TestLayersTravelWithTheMap(t *testing.T) {
	s := open(t, t.TempDir())
	h, p := hills(t, 1, 256)
	m := must[*Map](t)(s.Create("Test", h, 20, p))
	a := make(terrain.Area, terrain.AreaBytes(256))
	copy(a[1000:], bytes.Repeat([]byte{0xff}, 2000))
	must[*Map](t)(s.SetArea(m.ID, Protected, a))
	stroke := func(v float32) {
		h := must[*terrain.Map](t)(s.whole(m.ID))
		h.Heights[250*256+5] = v
		m = must[*Map](t)(s.Edit(m.ID, m.Rev, "Raise", wholePatch(h)))
	}
	stroke(80)
	m = restack(t, s, m, func(l *Stack) error {
		_, err := l.Draw("", road(terrain.Point{0, 9}, terrain.Point{256, 200}))
		return err
	})
	m = must[*Map](t)(s.Snapshot(m.ID, "One road"))
	stroke(90)
	m = restack(t, s, m, func(l *Stack) error {
		return l.Process(terrain.Process{Kind: "beaches", Water: 20, Width: 20}, "Beaches", false, 0)
	})

	f := must[*os.File](t)(os.Create(filepath.Join(t.TempDir(), "p.zip")))
	defer f.Close()
	if err := s.Export(m.ID, f); err != nil {
		t.Fatal(err)
	}
	other := open(t, t.TempDir())
	there := must[*Map](t)(other.Import(f, must[os.FileInfo](t)(f.Stat()).Size()))
	copied := must[*Map](t)(s.Duplicate(m.ID))
	move := func(l *Stack) error {
		_, err := l.Draw(m.Layers[2].ID, road(terrain.Point{0, 200}, terrain.Point{256, 9}))
		return err
	}
	m = restack(t, s, m, move)
	copied = restack(t, s, copied, move)
	there = restack(t, other, there, move)
	back := func(l *Stack) error { _, err := l.Snapshot(m.Snapshots[0].ID); return err }
	for range 2 {
		want := heights(t, s, m.ID, "")
		if !slices.Equal(want, heights(t, s, copied.ID, "")) || !slices.Equal(want, heights(t, other, there.ID, "")) {
			t.Fatal("a copy came out different")
		}
		m, copied, there = restack(t, s, m, back), restack(t, s, copied, back), restack(t, other, there, back)
	}
	if got := layerNames(there); got != "Hills, Hand edits, Road" {
		t.Errorf("the snapshot has %s", got)
	}
	addsUp(t, other, there.ID)
}

func TestBrokenLayersAreRefused(t *testing.T) {
	id := func(n int) string { return fmt.Sprintf("%016x", n) }
	good := func() []Layer {
		f := road(terrain.Point{1, 1}, terrain.Point{9, 9})
		return []Layer{{ID: id(1), Kind: Ground, File: id(1) + ".r32"}, {ID: id(2), Kind: HandEdits, File: id(2) + ".edits"},
			{ID: id(3), Kind: Feature, Feature: &f}, {ID: id(4), Kind: HandEdits}}
	}
	if err := checkLayers(good()); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(l []Layer) []Layer{
		"none":             func(l []Layer) []Layer { return nil },
		"no ground":        func(l []Layer) []Layer { return l[1:] },
		"two grounds":      func(l []Layer) []Layer { l[1] = l[0]; l[1].ID = id(9); return l },
		"ground missing":   func(l []Layer) []Layer { l[0].File = ""; return l },
		"hidden ground":    func(l []Layer) []Layer { l[0].Hidden = true; return l },
		"edits missing":    func(l []Layer) []Layer { l[1].File = ""; return l },
		"hidden edits":     func(l []Layer) []Layer { l[3].Hidden = true; return l },
		"same id":          func(l []Layer) []Layer { l[1].ID = l[0].ID; return l },
		"another folder":   func(l []Layer) []Layer { l[1].File = "../../" + l[1].File; return l },
		"wrong file":       func(l []Layer) []Layer { l[1].File = id(1) + ".r32"; return l },
		"mask elsewhere":   func(l []Layer) []Layer { l[2].Mask = "/etc/passwd"; return l },
		"no feature":       func(l []Layer) []Layer { l[2].Feature = nil; return l },
		"broken feature":   func(l []Layer) []Layer { l[2].Feature.Width = -1; return l },
		"unknown kind":     func(l []Layer) []Layer { l[2].Kind = "sky"; return l },
		"file for feature": func(l []Layer) []Layer { l[2].File = id(1) + ".r32"; return l },
	} {
		if checkLayers(change(good())) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
