package store

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"slices"
	"testing"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

func half(size int) terrain.Area { // the southern one
	a := make(terrain.Area, terrain.AreaBytes(size))
	for i := range a[:len(a)/2] {
		a[i] = 0xff
	}
	return a
}

func TestTurningKeepsLayers(t *testing.T) {
	s := open(t, t.TempDir())
	h, p := hills(t, 1, 256)
	m := must[*Map](t)(s.Create("Test", h, 20, p))
	m = restack(t, s, m, func(l *Stack) error {
		return l.Process(terrain.Process{Kind: "rain", Strength: 0.5, Scale: 2}, "Rain", false, 0)
	})
	m = restack(t, s, m, func(l *Stack) error {
		_, err := l.Draw("", road(terrain.Point{20, 30}, terrain.Point{200, 90}))
		return err
	})
	m = restack(t, s, m, func(l *Stack) error {
		return l.Process(terrain.Process{Kind: "terraces", Height: 5, Strength: 1}, "Terraces", false, 0)
	})
	m = restack(t, s, m, func(l *Stack) error { return l.Place(terrain.Placement{Size: 256, Turn: 1}, 0) })
	if got := layerNames(m); got != "Hills, Rain, Road, Terraces" {
		t.Fatalf("layers: %s", got)
	}
	// The road can still be moved, and terraces still follow the ground.
	if m.Layers[2].Kind != Feature || m.Layers[3].Kind != Process {
		t.Errorf("a layer lost its settings: %s, %s", m.Layers[2].Kind, m.Layers[3].Kind)
	}
	if q := m.Layers[2].Feature.Points[0]; q != (terrain.Point{30, 235}) {
		t.Errorf("the road starts at %v", q)
	}
	if m.Generated != nil {
		t.Error("the settings that made the ground don't make it any more")
	}
	addsUp(t, s, m.ID)
	must[*Map](t)(s.SetArea(m.ID, Protected, half(256)))
	if _, _, err := s.Try(ctx, m.ID, 1, func(l *Stack) error { return l.Place(terrain.Placement{Size: 256, Turn: 1}, 0) }); err == nil {
		t.Error("protected ground was turned")
	}
}

func TestResizing(t *testing.T) {
	s := open(t, t.TempDir())
	h, p := hills(t, 1, 512)
	m := must[*Map](t)(s.Create("Test", h, 20, p))
	m = restack(t, s, m, func(l *Stack) error {
		_, err := l.Draw("", road(terrain.Point{100, 100}, terrain.Point{400, 300}))
		return err
	})
	was := must[*terrain.Map](t)(s.whole(m.ID))
	for _, p := range []terrain.Placement{{Size: 768}, {Size: 256, East: 40, North: -30}, {Size: 1024, Stretch: true}, {Size: 256, Stretch: true}} {
		next := must[*Map](t)(s.Resize(ctx, m.ID, "", 20, p, 5))
		if next.Size != p.Size || next.Name != "Test" {
			t.Fatalf("made %+v", next)
		}
		if n := len(next.Layers); (n == 1) != p.Stretch {
			t.Errorf("%+v has %d layers", p, n)
		}
		addsUp(t, s, next.ID)
		now := must[*terrain.Map](t)(s.whole(next.ID))
		shown := must[*terrain.Map](t)(s.Resized(ctx, m.ID, p, 5))
		if !slices.Equal(now.Heights, shown.Heights) {
			t.Error("what was saved isn't what was shown")
		}
		q := p
		q.From = 512
		at := q.Point(terrain.Point{256, 256})
		x, y := int(math.Round(at[0])), int(math.Round(at[1]))
		if d := now.At(x, y) - was.At(256, 256); max(d, -d) > 1 {
			t.Errorf("%+v: the middle is %v m off", p, d)
		}
		if p.Size == 768 && now.At(0, 0) != 5 {
			t.Errorf("new ground is at %v", now.At(0, 0))
		}
	}
	if !slices.Equal(was.Heights, heights(t, s, m.ID, "")) {
		t.Error("the first map changed")
	}
}

func TestPiecesTravelWithTheMap(t *testing.T) {
	s := open(t, t.TempDir())
	h, p := hills(t, 1, 256)
	m := must[*Map](t)(s.Create("Test", h, 20, p))
	if _, err := s.Copy(ctx, m.ID); err == nil {
		t.Error("nothing was copied")
	}
	m = must[*Map](t)(s.SetArea(m.ID, Selected, half(256)))
	clip := must[Clip](t)(s.Copy(ctx, m.ID))
	if clip.W != 256 || clip.H != 128 || clip.At != (terrain.Point{127.5, 63.5}) {
		t.Errorf("copied %+v", clip)
	}
	big, _ := hills(t, 5, 512)
	o := must[*Map](t)(s.Create("Other", big, 20, nil))
	o = restack(t, s, o, func(l *Stack) error { _, err := l.Paste(clip.ID, terrain.Point{300, 300}); return err })
	o = restack(t, s, o, func(l *Stack) error {
		f := *o.Layers[1].Feature
		f.Meet, f.Blend = false, 0
		_, err := l.Draw(o.Layers[1].ID, f)
		return err
	})
	if at := must[*terrain.Map](t)(s.whole(o.ID)).At(300, 300); at != h.At(128, 64) && at != h.At(127, 63) && at != h.At(128, 63) && at != h.At(127, 64) {
		t.Errorf("the middle of the piece is at %v, and it was %v", at, h.At(127, 63))
	}
	other, _ := hills(t, 6, 512)
	o = restack(t, s, o, func(l *Stack) error {
		return l.Combine(terrain.Process{Kind: "combine", Mode: "highest", Strength: 1}, m, other, false, 0)
	})
	views := []View{{Name: " From  above ", Top: true, At: [6]float64{0.5, 0.5, 9, 0.5, 0.5, 0.1}}}
	o = must[*Map](t)(s.SetDetails(o.ID, Details{Views: &views}))
	if _, err := s.SetDetails(o.ID, Details{Views: &[]View{{At: [6]float64{1e9}}}}); err == nil {
		t.Error("a view from far away was kept")
	}
	var picture bytes.Buffer
	png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 8, 8)))
	o = must[*Map](t)(s.SetTexture(o.ID, 2, picture.Bytes()))
	o = must[*Map](t)(s.SetDetails(o.ID, Details{Soil: &Soil{Low: [4]float64{1, 2, 3, 4}, Span: [4]float64{9, 9, 9, 9}}}))
	if o.Soil.Images[2] == "" || o.Soil.Low[3] != 4 {
		t.Errorf("the textures are %+v", o.Soil)
	}
	for n, b := range map[int][]byte{0: []byte("no image"), 7: picture.Bytes()} {
		if _, err := s.SetTexture(o.ID, n, b); err == nil {
			t.Errorf("texture %d was taken", n)
		}
	}
	var b bytes.Buffer
	if err := s.Export(o.ID, &b); err != nil {
		t.Fatal(err)
	}
	c := must[*Map](t)(s.Import(bytes.NewReader(b.Bytes()), int64(b.Len())))
	if !slices.Equal(heights(t, s, c.ID, ""), heights(t, s, o.ID, "")) || layerNames(c) != layerNames(o) {
		t.Errorf("came back with %s", layerNames(c))
	}
	if len(c.Views) != 1 || c.Views[0].Name != "From above" || c.Views[0] != o.Views[0] {
		t.Errorf("the views came back as %+v", c.Views)
	}
	if kept, err := s.Texture(c.ID, c.Soil.Images[2]); err != nil || !bytes.Equal(kept, picture.Bytes()) || *c.Soil != *o.Soil {
		t.Errorf("the textures came back as %+v: %v", c.Soil, err)
	}
	if _, err := s.Texture(c.ID, "map.json"); err == nil {
		t.Error("another file was sent as a texture")
	}
	next := must[*Map](t)(s.Resize(ctx, c.ID, "", 20, terrain.Placement{Size: 256}, 0))
	if _, err := s.Texture(next.ID, next.Soil.Images[2]); err != nil {
		t.Error(err)
	}
	must[*Map](t)(s.SetTexture(next.ID, 2, nil))
	if _, err := s.Texture(c.ID, c.Soil.Images[2]); err != nil {
		t.Error("another map lost its texture")
	}
	addsUp(t, s, c.ID)
	d := must[*Map](t)(s.Duplicate(c.ID))
	addsUp(t, s, d.ID)
	if _, _, err := s.Try(ctx, o.ID, 1, func(l *Stack) error { _, err := l.Paste("../../x", terrain.Point{}); return err }); err == nil {
		t.Error("a strange name was taken")
	}
	if _, _, err := s.Try(ctx, o.ID, 1, func(l *Stack) error { _, err := l.Draw("", *o.Layers[1].Feature); return err }); err == nil {
		t.Error("a piece was drawn from nothing")
	}
}
