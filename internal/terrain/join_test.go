package terrain

import (
	"context"
	"math"
	"strings"
	"testing"
)

func joined(t *testing.T, m, neighbour *Map, side, hold string, shift, width, step int) *Map {
	t.Helper()
	edge, err := Beside(m.W, side, neighbour, shift)
	if err != nil {
		t.Fatal(err)
	}
	return run(t, Process{Kind: "join", Sides: side, Hold: hold, Width: float64(width), Edge: edge}, m, step)
}

func TestJoiningMeetsTheNeighbour(t *testing.T) {
	m, next := generate(t, params("mountains", 512)), generate(t, params("hills", 512))
	for _, side := range []string{"n", "e", "s", "w"} {
		out := joined(t, m, next, side, "", 0, 100, 1)
		for i := range 512 {
			x, y := out.onEdge(side, i, 0)
			u, v := next.onEdge(opposite[side], i, 0)
			if d := out.At(x, y) - next.At(u, v); max(d, -d) > 1e-3 {
				t.Fatalf("%s: at %d the edge is off by %v", side, i, d)
			}
			// Nothing further in than the blend changes.
			if x, y = out.onEdge(side, i, 100); out.At(x, y) != m.At(x, y) {
				t.Fatalf("%s: ground 100 m in changed", side)
			}
		}
		if a, b := bumpy(out), bumpy(m); a > 1.5*b {
			t.Errorf("%s: joining made the ground rough: %v, and it was %v", side, a, b)
		}
		rough := joined(t, m, next, side, "", 0, 100, 4)
		for i := range rough.Heights {
			if d := rough.Heights[i] - out.At(i%rough.W*4, i/rough.W*4); max(d, -d) > 1e-3 {
				t.Fatalf("%s: the preview is off by %v", side, d)
			}
		}
	}
}

func TestJoiningNeighboursOfOtherSizes(t *testing.T) {
	m, small := generate(t, params("hills", 512)), generate(t, params("flat", 256))
	out := joined(t, m, small, "e", "", 256, 60, 1)
	for y := range 512 {
		d := out.At(511, y) - small.At(0, max(0, y-256))
		if y >= 256 && max(d, -d) > 1e-3 {
			t.Fatalf("off by %v at %d", d, y)
		}
		if y < 256-60 && out.At(511, y) != m.At(511, y) {
			t.Fatalf("the edge changed at %d, where there is no neighbour", y)
		}
	}
	big := generate(t, params("mountains", 1024))
	out = joined(t, m, big, "n", "", -512, 60, 1)
	for x := range 512 {
		if d := out.At(x, 511) - big.At(x+512, 0); max(d, -d) > 1e-3 {
			t.Fatalf("off by %v at %d", d, x)
		}
	}
	if _, err := Beside(512, "n", small, 512); err == nil {
		t.Error("maps that don't touch were joined")
	}
}

func TestJoiningKeepsMatchedEdges(t *testing.T) {
	m := generate(t, params("hills", 256))
	first := joined(t, m, generate(t, params("mountains", 256)), "e", "", 0, 80, 1)
	both := joined(t, first, generate(t, params("mesas", 256)), "n", "e", 0, 80, 1)
	for y := range 256 {
		if first.At(255, y) != both.At(255, y) {
			t.Fatalf("the east edge moved at %d", y)
		}
	}
}

func TestSurvey(t *testing.T) {
	look := func(m *Map) string {
		found, err := m.Survey(context.Background(), 20)
		if err != nil {
			t.Fatal(err)
		}
		kinds := []string{}
		for _, f := range found {
			kinds = append(kinds, f.Kind+f.Side)
		}
		return strings.Join(kinds, " ")
	}
	m := New(256, 256)
	for i := range m.Heights {
		m.Heights[i] = 21
	}
	if got := look(m); got != "" {
		t.Errorf("flat ground has %q", got)
	}
	m.Heights[100*256+50] = 29
	m.Heights[180*256+60], m.Heights[180*256+61] = 12, 13
	found, _ := m.Survey(context.Background(), 20)
	if len(found) != 1 || found[0].Kind != "spike" || found[0].Count != 3 || found[0].Most != 9 || len(found[0].Places) != 2 || found[0].Places[0] != (Point{60, 180}) {
		t.Errorf("found %+v", found)
	}
	m = New(256, 256)
	for i := range m.Heights {
		if x := i % 256; x > 128 {
			m.Heights[i] = 50
		}
	}
	if got := look(m); got != "cliff edgen edgee edges" {
		t.Errorf("a cliff has %q", got)
	}
	m.Heights[5000] = MinHeight
	if got := look(m); !strings.HasPrefix(got, "limit spike cliff") {
		t.Errorf("a hole to the bottom has %q", got)
	}
	// Natural ground isn't full of spikes.
	for _, kind := range []string{"hills", "mountains", "canyons", "mesas", "dunes", "volcano"} {
		found, _ := generate(t, params(kind, 512)).Survey(context.Background(), 20)
		for _, f := range found {
			if f.Kind == "spike" || f.Kind == "limit" {
				t.Errorf("%s has %+v", kind, f)
			}
			if math.IsInf(f.Most, 0) || len(f.Places) == 0 {
				t.Errorf("%s: %+v", kind, f)
			}
		}
	}
}
