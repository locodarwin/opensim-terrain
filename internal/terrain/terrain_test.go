package terrain

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"slices"
	"testing"
)

func params(kind string, size int) Params {
	return Params{Kind: kind, Size: size, Seed: 7, Min: 5, Max: 90, Feature: 200, Roughness: 0.5, Step: 1}
}

func generate(t testing.TB, p Params) *Map {
	t.Helper()
	m, err := Generate(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestEverySupportedSize(t *testing.T) {
	for size := SizeStep; size <= MaxSize; size += SizeStep {
		p := params("hills", size)
		p.Step = 16
		if m := generate(t, p); m.W != size/16 || m.H != size/16 {
			t.Errorf("size %d gave %d x %d", size, m.W, m.H)
		}
	}
	for _, size := range []int{-256, 0, 128, 300, 4352} {
		if CheckSize(size) == nil {
			t.Errorf("size %d was accepted", size)
		}
	}
}

func TestKindsFillTheHeightRange(t *testing.T) {
	for _, kind := range Kinds {
		m := generate(t, params(kind, 512))
		lo, hi := m.Range()
		want := float32(90)
		if kind == "flat" {
			want = 5
		}
		if lo != 5 || hi != want {
			t.Errorf("%s: heights run %v to %v", kind, lo, hi)
		}
	}
}

func TestSeedDecidesTheMap(t *testing.T) {
	for _, kind := range []string{"hills", "mountains", "island"} {
		p := params(kind, 256)
		first := generate(t, p)
		if !slices.Equal(first.Heights, generate(t, p).Heights) {
			t.Errorf("%s: the same seed gave two maps", kind)
		}
		p.Seed++
		if slices.Equal(first.Heights, generate(t, p).Heights) {
			t.Errorf("%s: two seeds gave the same map", kind)
		}
	}
}

func TestIslandIsSurroundedBySea(t *testing.T) {
	for seed := range uint64(20) {
		p := params("island", 256)
		p.Seed = seed
		m := generate(t, p)
		for i := range 256 {
			for _, h := range []float32{m.At(i, 0), m.At(i, 255), m.At(0, i), m.At(255, i)} {
				if h > 6 {
					t.Fatalf("seed %d: the edge is at %v", seed, h)
				}
			}
		}
	}
}

func TestNoJumpsBetweenNeighbours(t *testing.T) {
	for _, kind := range Kinds {
		m := generate(t, params(kind, 512))
		for y := range m.H {
			for x := 1; x < m.W; x++ {
				if d := math.Abs(float64(m.At(x, y) - m.At(x-1, y))); d > 8 {
					t.Fatalf("%s: a %.1f m step at %d,%d", kind, d, x, y)
				}
			}
		}
	}
}

func TestPreviewResemblesTheMap(t *testing.T) {
	for _, kind := range []string{"hills", "mountains", "island"} {
		p := params(kind, 1024)
		full := generate(t, p)
		p.Step = 4
		small := generate(t, p)
		for y := range small.H {
			for x := range small.W {
				if d := math.Abs(float64(small.At(x, y) - full.At(x*4, y*4))); d > 4 {
					t.Fatalf("%s: the preview is %.1f m off at %d,%d", kind, d, x, y)
				}
			}
		}
	}
}

func TestBadParamsAreRefused(t *testing.T) {
	for name, change := range map[string]func(*Params){
		"kind":      func(p *Params) { p.Kind = "sponge" },
		"size":      func(p *Params) { p.Size = 1000 },
		"too low":   func(p *Params) { p.Min = -101 },
		"too high":  func(p *Params) { p.Max = 4001 },
		"reversed":  func(p *Params) { p.Min, p.Max = 90, 5 },
		"nan":       func(p *Params) { p.Max = math.NaN() },
		"feature":   func(p *Params) { p.Feature = 0 },
		"roughness": func(p *Params) { p.Roughness = 2 },
		"step":      func(p *Params) { p.Step = 3 },
	} {
		p := params("hills", 256)
		change(&p)
		if _, err := Generate(context.Background(), p); err == nil {
			t.Errorf("bad %s was accepted", name)
		}
	}
}

func TestCancelledGenerationStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Generate(ctx, params("hills", 256)); err == nil {
		t.Error("a cancelled generation returned a map")
	}
}

// The layout has to match OpenSim's RAW32 loader: the first four bytes are the
// south-west corner and the next four are one metre east of it.
func TestR32Layout(t *testing.T) {
	m := New(512, 512)
	for y := range m.H {
		for x := range m.W {
			m.Heights[y*m.W+x] = float32(x) + float32(y)/1000
		}
	}
	var b bytes.Buffer
	if err := m.WriteR32(&b); err != nil {
		t.Fatal(err)
	}
	if b.Len() != 512*512*4 {
		t.Fatalf("the file is %d bytes", b.Len())
	}
	at := func(x, y int) float32 {
		return math.Float32frombits(binary.LittleEndian.Uint32(b.Bytes()[(y*512+x)*4:]))
	}
	for _, p := range [][2]int{{0, 0}, {1, 0}, {0, 1}, {500, 3}, {3, 500}, {511, 511}} {
		if at(p[0], p[1]) != m.At(p[0], p[1]) {
			t.Errorf("wrong height at %v", p)
		}
	}
}

func BenchmarkGenerate4096(b *testing.B) {
	for _, kind := range Kinds {
		b.Run(kind, func(b *testing.B) {
			for b.Loop() {
				generate(b, params(kind, 4096))
			}
		})
	}
}

// Gradient noise is zero at whole-number coordinates. If the layers line up,
// every map gets a summit at its corner and another every Feature metres.
func TestPeaksAreNotOnAGrid(t *testing.T) {
	for _, kind := range []string{"hills", "mountains"} {
		var sum, sumSquares float64
		const seeds = 60
		for seed := range uint64(seeds) {
			p := params(kind, 256)
			p.Seed, p.Min, p.Max, p.Feature, p.Step = seed, 0, 1, 128, 4
			h := float64(generate(t, p).At(32, 32)) // 128 m, 128 m
			sum += h
			sumSquares += h * h
		}
		mean := sum / seeds
		spread := math.Sqrt(sumSquares/seeds - mean*mean)
		if mean > 0.75 || spread < 0.12 {
			t.Errorf("%s: height at a grid point averages %.2f and varies by %.2f", kind, mean, spread)
		}
	}
}
