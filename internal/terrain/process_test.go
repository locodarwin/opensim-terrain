package terrain

import (
	"context"
	"math"
	"runtime"
	"slices"
	"testing"
)

func run(t testing.TB, p Process, m *Map, step int) *Map {
	t.Helper()
	p.Water = 20
	before := slices.Clone(m.Heights)
	out, err := p.Run(context.Background(), m, step)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(before, m.Heights) {
		t.Errorf("%s changed the map it was given", p.Kind)
	}
	for i, h := range out.Heights {
		if !(h >= MinHeight && h <= MaxHeight) {
			t.Fatalf("%s made a height of %v at %d", p.Kind, h, i)
		}
	}
	return out
}

var usualProcess = map[string]Process{
	"rain":     {Kind: "rain", Strength: 0.5, Scale: 4},
	"rivers":   {Kind: "rivers", Count: 6, Width: 16, Depth: 3, Flood: true},
	"beaches":  {Kind: "beaches", Width: 24},
	"terraces": {Kind: "terraces", Height: 8, Strength: 1},
	"heights":  {Kind: "heights", Range: true, Low: 5, High: 60},
	"smooth":   {Kind: "smooth", Width: 30, Strength: 0.8},
	"roughen":  {Kind: "roughen", Width: 60, Height: 6, Seed: 3},
	"edges":    {Kind: "edges", Width: 100, Depth: 10, Sides: "nesw", Strength: 0.5, Seed: 3},
}

func TestProcessesWorkAtEverySize(t *testing.T) {
	for kind, p := range usualProcess {
		for size := SizeStep; size <= 1536; size += SizeStep {
			base := generate(t, params("mountains", size))
			for _, step := range []int{1, 4} {
				if m := run(t, p, base, step); m.W != size/step {
					t.Errorf("%s: %d m at step %d is %d wide", kind, size, step, m.W)
				}
			}
		}
	}
}

func TestProcessPreviewResemblesTheMap(t *testing.T) {
	base := generate(t, params("mountains", 1024))
	for kind, p := range usualProcess {
		full, small := run(t, p, base, 1), run(t, p, base, 4)
		sum, change := 0.0, 0.0
		for y := range small.H {
			for x := range small.W {
				sum += math.Abs(float64(small.At(x, y) - full.At(x*4, y*4)))
				change += math.Abs(float64(base.At(x*4, y*4) - full.At(x*4, y*4)))
			}
		}
		if sum > change*0.6 {
			t.Errorf("%s: the preview is off by %.2f m on average, of a change of %.2f", kind, sum/65536, change/65536)
		}
	}
}

// What is previewed has to be what is saved, whatever else the machine does.
func TestRainFallsTheSameTwice(t *testing.T) {
	base := generate(t, params("mountains", 768))
	a := run(t, usualProcess["rain"], base, 1)
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(3))
	if !slices.Equal(a.Heights, run(t, usualProcess["rain"], base, 1).Heights) {
		t.Error("two runs differ")
	}
}

func TestRainMovesSoilDownhill(t *testing.T) {
	base := generate(t, params("mountains", 1024))
	m := run(t, usualProcess["rain"], base, 1)
	var high, low, sum float64
	for i, h := range base.Heights {
		d := float64(m.Heights[i] - h)
		sum += d
		if h > 60 {
			high += d
		} else if h < 35 {
			low += d
		}
	}
	if high >= 0 || low <= 0 {
		t.Errorf("high ground changed by %.0f m³ and low ground by %.0f", high, low)
	}
	if mean := sum / float64(len(m.Heights)); math.Abs(mean) > 1 {
		t.Errorf("the map rose by %.2f m on average", mean)
	}
	steepest := func(m *Map) (s float64) {
		for y := range m.H {
			for x := 1; x < m.W; x++ {
				s = max(s, math.Abs(float64(m.At(x, y)-m.At(x-1, y))))
			}
		}
		return s
	}
	if a, b := steepest(base), steepest(m); b > a+3 {
		t.Errorf("the steepest step went from %.1f m to %.1f", a, b)
	}
}

func TestNoRainChangesNothing(t *testing.T) {
	base := generate(t, params("hills", 256))
	m := run(t, Process{Kind: "rain", Scale: 2}, base, 1)
	for i, h := range base.Heights {
		if math.Abs(float64(h-m.Heights[i])) > 1e-3 {
			t.Fatalf("height %d changed from %v to %v", i, h, m.Heights[i])
		}
	}
}

func TestRiversRunDownhill(t *testing.T) {
	for seed := range uint64(6) {
		for _, flood := range []bool{false, true} {
			p := params("mountains", 512)
			p.Seed = seed
			base := generate(t, p)
			r := Process{Kind: "rivers", Count: 8, Width: 16, Depth: 3, Flood: flood, Water: 20}
			f := drain(base.Heights, 512, 20, 1)
			lines := r.streams(f, 512, 1)
			if len(lines) < 2 || len(lines) > 8 {
				t.Fatalf("seed %d: %d rivers", seed, len(lines))
			}
			m := run(t, r, base, 1)
			for _, line := range lines {
				for i := 1; i < len(line); i++ {
					if line[i].bed < line[i-1].bed-1e-9 {
						t.Fatalf("seed %d: a bed climbs towards its mouth", seed)
					}
				}
				for _, s := range line {
					x, y := min(511, int(s.x)), min(511, int(s.y))
					if h := float64(m.At(x, y)); h > s.bed+2 {
						t.Fatalf("seed %d: the ground is %.1f m above the bed at %d,%d", seed, h-s.bed, x, y)
					}
				}
			}
			for i, h := range m.Heights {
				if h > base.Heights[i]+1e-3 {
					t.Fatalf("seed %d: a river raised the ground", seed)
				}
			}
		}
	}
}

func TestBeachesAreGentle(t *testing.T) {
	p := params("island", 512)
	p.Min, p.Max = 0, 120
	base := generate(t, p)
	m := run(t, usualProcess["beaches"], base, 1)
	shore := func(m *Map) (sum float64, n int) {
		for y := range m.H {
			for x := 1; x < m.W; x++ {
				a, b := m.At(x-1, y), m.At(x, y)
				if (a > 20) != (b > 20) {
					sum += math.Abs(float64(a - b))
					n++
				}
			}
		}
		return sum / float64(n), n
	}
	was, _ := shore(base)
	now, n := shore(m)
	if n == 0 || now > 0.12 || now > was/2 {
		t.Errorf("the shore's slope went from %.2f to %.2f", was, now)
	}
	for i, h := range base.Heights { // the coast stays where it is
		if (h > 20) != (m.Heights[i] > 20) {
			t.Fatalf("land and sea changed places at %d: %v to %v", i, h, m.Heights[i])
		}
	}
	steep := usualProcess["beaches"]
	steep.Cliffs = true
	cliffs := run(t, steep, base, 1)
	changed := func(m *Map) (n int) {
		for i, h := range base.Heights {
			if math.Abs(float64(h-m.Heights[i])) > 0.05 {
				n++
			}
		}
		return n
	}
	if changed(cliffs) >= changed(m) {
		t.Error("steep shores were not left alone")
	}
}

func TestTerracesAreLevel(t *testing.T) {
	base := generate(t, params("hills", 512))
	m := run(t, usualProcess["terraces"], base, 1)
	level := 0
	for i, h := range m.Heights {
		if base.Heights[i] <= 20 {
			if h != base.Heights[i] {
				t.Fatal("the sea floor changed")
			}
			continue
		}
		if f := math.Mod(float64(h)-20, 8); f < 0.5 || f > 7.9 {
			level++
		}
	}
	if share := float64(level) / float64(len(m.Heights)); share < 0.4 {
		t.Errorf("%.0f%% of the map is level", share*100)
	}
}

func TestBadProcessesAreRefused(t *testing.T) {
	for _, p := range []Process{
		{Kind: "lava"}, {Kind: "rain", Strength: 2, Scale: 2}, {Kind: "rain", Strength: 1, Scale: 3}, {Kind: "rain", Strength: math.NaN(), Scale: 2},
		{Kind: "rivers", Count: 0, Width: 10, Depth: 3}, {Kind: "rivers", Count: 3, Width: 1e9, Depth: 3}, {Kind: "beaches"},
		{Kind: "terraces", Strength: 1}, {Kind: "terraces", Strength: 1, Height: 5, Water: -5},
		{Kind: "heights", Raise: math.Inf(1)}, {Kind: "heights", Range: true, Low: 9, High: 3}, {Kind: "smooth"}, {Kind: "roughen", Height: 1},
		{Kind: "edges", Width: 100, Depth: 5}, {Kind: "edges", Width: 100, Depth: 5, Sides: "nx"}, {Kind: "combine", Mode: "x"},
	} {
		if p.Check() == nil {
			t.Errorf("%+v was accepted", p)
		}
	}
}

func BenchmarkProcess4096(b *testing.B) {
	base := generate(b, params("mountains", 4096))
	for kind, p := range usualProcess {
		b.Run(kind, func(b *testing.B) {
			for b.Loop() {
				run(b, p, base, 1)
			}
		})
	}
}
