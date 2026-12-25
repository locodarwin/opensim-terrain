package terrain

import (
	"context"
	"math"
	"slices"
	"testing"
)

func draw(t testing.TB, f Feature, base *Map, step int) *Map {
	t.Helper()
	f.Water = 20
	m := base.Every(step).Clone()
	if err := f.Run(context.Background(), m, step); err != nil {
		t.Fatal(err)
	}
	for i, h := range m.Heights {
		if !(h >= MinHeight && h <= MaxHeight) {
			t.Fatalf("%s made a height of %v at %d", f.Kind, h, i)
		}
	}
	return m
}

var across = []Point{{60, 90}, {200, 380}, {330, 160}, {450, 430}}
var ring = []Point{{150, 150}, {350, 130}, {380, 300}, {260, 260}, {170, 330}}

var usualFeature = map[string]Feature{
	"road":    {Points: across, Curved: true, Width: 10, Blend: 12, Slope: 10, Dry: true},
	"river":   {Points: across, Curved: true, Width: 16, Depth: 3, Flood: true},
	"channel": {Points: across, Curved: true, Width: 40, Depth: 6, Blend: 10},
	"lake":    {Points: ring, Curved: true, Depth: 6, Blend: 20, Flood: true},
	"harbour": {Points: ring, Depth: 8, Blend: 3},
	"pad":     {Points: []Point{{250, 240}}, Width: 80, Length: 50, Turn: 30, Blend: 15},
	"ridge":   {Points: across, Curved: true, Width: 80, Height: 30},
	"valley":  {Points: across, Curved: true, Width: 80, Height: 30},
	"cliff":   {Points: across, Curved: true, Width: 90, Height: 30, Slope: 70},
}

func init() {
	for k, f := range usualFeature {
		f.Kind = k
		usualFeature[k] = f
	}
}

func TestFeaturesStayWhereTheyAreDrawn(t *testing.T) {
	base := generate(t, params("mountains", 512))
	for kind, f := range usualFeature {
		m := draw(t, f, base, 1)
		if slices.Equal(m.Heights, base.Heights) {
			t.Errorf("%s changed nothing", kind)
		}
		if m.At(505, 5) != base.At(505, 5) || m.At(5, 505) != base.At(5, 505) {
			t.Errorf("%s changed ground far away", kind)
		}
		small := draw(t, f, base, 4)
		sum, change := 0.0, 0.0
		for y := range small.H {
			for x := range small.W {
				sum += math.Abs(float64(small.At(x, y) - m.At(x*4, y*4)))
				change += math.Abs(float64(base.At(x*4, y*4) - m.At(x*4, y*4)))
			}
		}
		if sum > change*0.25 {
			t.Errorf("%s: a rough preview is off by %.0f%%", kind, sum/change*100)
		}
		// Off the edge, and folded up at one place.
		f.Points = slices.Clone(f.Points)
		for i := range f.Points {
			f.Points[i][0] -= 700
		}
		draw(t, f, base, 1)
		for i := range f.Points {
			f.Points[i] = Point{100, 100}
		}
		draw(t, f, base, 1)
	}
}

func TestRoadsAreGentleAndLevelAcross(t *testing.T) {
	base := generate(t, params("mountains", 512))
	f := usualFeature["road"]
	m := draw(t, f, base, 1)
	l := f.line(1)
	for i := 10; i < len(l.p)-10; i++ {
		a, b := m.about(l.p[i-5], 1), m.about(l.p[i+5], 1)
		slope := math.Abs(a-b) / (l.along[i+5] - l.along[i-5])
		if slope > f.Slope/100+0.01 {
			t.Fatalf("a slope of %.1f%% at %v", slope*100, l.p[i])
		}
		dx, dy := l.p[i+1][0]-l.p[i][0], l.p[i+1][1]-l.p[i][1]
		k := (f.Width/2 - 1.5) / math.Hypot(dx, dy)
		left, right := m.about(Point{l.p[i][0] - dy*k, l.p[i][1] + dx*k}, 1), m.about(Point{l.p[i][0] + dy*k, l.p[i][1] - dx*k}, 1)
		if math.Abs(left-right) > 0.35 {
			t.Fatalf("%.2f m from side to side at %v", left-right, l.p[i])
		}
		if m.about(l.p[i], 1) < 20.5 {
			t.Fatalf("under water at %v", l.p[i])
		}
	}
}

func TestRiversNeverRunUphill(t *testing.T) {
	base := generate(t, params("mountains", 512))
	for _, flood := range []bool{false, true} {
		for _, turned := range []bool{false, true} {
			f := usualFeature["river"]
			f.Flood = flood
			f.Points = slices.Clone(f.Points)
			if turned {
				slices.Reverse(f.Points)
			}
			m := draw(t, f, base, 1)
			l := f.line(2)
			if m.about(l.p[0], 1) < m.about(l.p[len(l.p)-1], 1) {
				slices.Reverse(l.p)
			}
			lowest := math.Inf(1)
			for _, p := range l.p {
				h := max(m.about(p, 1), 20-f.Depth) // the sea floor may be uneven
				if h > lowest+0.25 {
					t.Fatalf("flood %v: it climbs to %.2f from %.2f at %v", flood, h, lowest, p)
				}
				lowest = min(lowest, h)
				if h > max(base.about(p, 1)-f.Depth*0.5, 20-f.Depth+0.1) {
					t.Fatalf("flood %v turned %v: no channel at %v: %.1f was %.1f, before that %.1f", flood, turned, p, h, base.about(p, 1), lowest)
				}
			}
		}
	}
}

func TestBoatsHaveWater(t *testing.T) {
	base := generate(t, params("mountains", 512))
	f := usualFeature["channel"]
	m := draw(t, f, base, 1)
	for _, p := range f.line(2).p {
		if h := m.about(p, 1); h > 20-f.Depth+0.01 {
			t.Fatalf("only %.2f m deep at %v", 20-h, p)
		}
	}
	for kind, deep := range map[string]Point{"lake": {300, 200}, "harbour": {300, 200}} {
		f := usualFeature[kind]
		m := draw(t, f, base, 1)
		if h := float64(m.At(int(deep[0]), int(deep[1]))); h > 20-f.Depth+0.01 {
			t.Errorf("the %s is %.2f m deep", kind, 20-h)
		}
		for i, h := range m.Heights {
			if h > base.Heights[i]+0.001 {
				t.Fatalf("the %s raised the ground", kind)
			}
		}
	}
	// High up, a lake keeps the level of its lowest shore, so none runs out.
	for i := range base.Heights {
		base.Heights[i] += 40
	}
	f = usualFeature["lake"]
	f.Flood = false
	f.Depth = 5
	m = draw(t, f, base, 1)
	l := f.line(4)
	low := slices.Min(l.ground(base, 1))
	if h := float64(m.At(300, 200)); math.Abs(h-(low-5)) > 0.2 && h != float64(base.At(300, 200)) {
		t.Errorf("the bottom is at %.2f, and the lowest shore at %.2f", h, low)
	}
}

func TestPadsAreLevel(t *testing.T) {
	base := generate(t, params("mountains", 512))
	for _, round := range []bool{false, true} {
		f := usualFeature["pad"]
		f.Round = round
		m := draw(t, f, base, 1)
		top := m.At(250, 240)
		sum, n := 0.0, 0.0
		for y := 225; y <= 255; y++ {
			for x := 240; x <= 260; x++ {
				if m.At(x, y) != top {
					t.Fatalf("round %v: %v at %d, %d and %v in the middle", round, m.At(x, y), x, y, top)
				}
			}
		}
		for i, h := range m.Heights {
			if h == top {
				sum += float64(base.Heights[i])
				n++
			}
		}
		if want := map[bool]float64{false: 80 * 50, true: math.Pi * 40 * 40}[round]; math.Abs(n-want) > want*0.05 {
			t.Errorf("round %v: %v square metres are level, not %v", round, n, want)
		}
		if math.Abs(sum/n-float64(top)) > 0.5 {
			t.Errorf("round %v: it is at %v, and the ground was %v on average", round, top, sum/n)
		}
	}
	f := usualFeature["pad"]
	f.Level = new(77.0)
	if m := draw(t, f, base, 1); m.At(250, 240) != 77 {
		t.Errorf("asked for 77 m and got %v", m.At(250, 240))
	}
	// Turned clockwise, its north end points east.
	f = Feature{Kind: "pad", Points: []Point{{250, 250}}, Width: 10, Length: 100, Turn: 45, Level: new(77.0)}
	if m := draw(t, f, base, 1); m.At(280, 280) != 77 || m.At(220, 280) == 77 {
		t.Error("it turned the wrong way")
	}
}

func TestRidgesValleysAndCliffs(t *testing.T) {
	flat := New(512, 512)
	for i := range flat.Heights {
		flat.Heights[i] = 50
	}
	line := []Point{{100, 256}, {400, 256}}
	at := func(f Feature, x, y int) float64 {
		f.Points = line
		return float64(draw(t, f, flat, 1).At(x, y))
	}
	for _, c := range []struct {
		name string
		f    Feature
		x, y int
		want float64
	}{
		{"the crest of a ridge", usualFeature["ridge"], 250, 256, 80},
		{"the foot of a ridge", usualFeature["ridge"], 250, 298, 50},
		{"the end of a ridge", usualFeature["ridge"], 100, 256, 50},
		{"the floor of a valley", usualFeature["valley"], 250, 256, 20},
		{"the high side of a cliff", usualFeature["cliff"], 250, 263, 80},
		{"the low side of a cliff", usualFeature["cliff"], 250, 249, 50},
		{"far behind a cliff", usualFeature["cliff"], 250, 370, 50},
	} {
		if h := at(c.f, c.x, c.y); math.Abs(h-c.want) > 1 {
			t.Errorf("%s is at %.1f, not %v", c.name, h, c.want)
		}
	}
	f := usualFeature["cliff"]
	f.Flip = true
	if h := at(f, 250, 249); math.Abs(h-80) > 1 {
		t.Errorf("flipped, the other side is at %.1f", h)
	}
}

// The browser draws the same curve; web/test/draw.test.mjs has these numbers too.
func TestLinesBendAsInTheBrowser(t *testing.T) {
	got := bend(Point{0, 0}, Point{100, 0}, Point{120, 60}, Point{300, 80}, 0.25)
	if math.Abs(got[0]-107.2044) > 0.001 || math.Abs(got[1]-12.1012) > 0.001 {
		t.Errorf("%.4f, %.4f", got[0], got[1])
	}
}

func TestFeaturesThatCannotBeDrawn(t *testing.T) {
	for name, change := range map[string]func(f *Feature){
		"unknown":       func(f *Feature) { f.Kind = "moat" },
		"one point":     func(f *Feature) { f.Points = f.Points[:1] },
		"far away":      func(f *Feature) { f.Points[0][0] = 1e9 },
		"not a number":  func(f *Feature) { f.Points[0][0] = math.NaN() },
		"too wide":      func(f *Feature) { f.Width = 1e6 },
		"no slope":      func(f *Feature) { f.Slope = 0 },
		"too many":      func(f *Feature) { f.Points = make([]Point, maxPoints+1) },
		"water missing": func(f *Feature) { f.Water = math.NaN() },
	} {
		f := usualFeature["road"]
		f.Points = slices.Clone(f.Points)
		change(&f)
		if f.Run(context.Background(), New(256, 256), 1) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func BenchmarkFeatures(b *testing.B) {
	base := generate(b, params("mountains", 4096))
	for kind, f := range usualFeature {
		f.Points = slices.Clone(f.Points)
		for i := range f.Points {
			f.Points[i] = Point{f.Points[i][0] * 8, f.Points[i][1] * 8}
		}
		b.Run(kind, func(b *testing.B) {
			m := base.Clone()
			for b.Loop() {
				f.Run(context.Background(), m, 1)
			}
		})
	}
}
