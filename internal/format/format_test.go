package format

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

func load(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func decode(t *testing.T, name string, data []byte) *Grid {
	t.Helper()
	g, err := Decode(name, data, "", 0)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return g
}

// The files in testdata were written by tifffile and Pillow. f32.bin and
// u16.bin hold the values they should have, northernmost row first.
func TestFilesFromOtherPrograms(t *testing.T) {
	const w, h = 97, 61
	f32, u16 := load(t, "f32.bin"), load(t, "u16.bin")
	float := func(i int) float64 {
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(f32[i*4:])))
	}
	short := func(i int) float64 { return float64(binary.LittleEndian.Uint16(u16[i*2:])) }
	files, _ := filepath.Glob("testdata/*.[tp][in][fg]")
	if len(files) != 13 {
		t.Fatalf("%d files", len(files))
	}
	for _, file := range files {
		name := filepath.Base(file)
		if strings.HasPrefix(name, "geo") {
			continue // see TestGeoTIFF
		}
		g := decode(t, name, load(t, name))
		if g.W != w || g.H != h {
			t.Errorf("%s: %d x %d", name, g.W, g.H)
			continue
		}
		want, metres := float, true
		switch {
		case strings.HasPrefix(name, "i16"):
			want = func(i int) float64 { return float64(int16(float32(float(i)) * 10)) }
		case strings.HasPrefix(name, "u16"):
			want, metres = func(i int) float64 { return short(i) / 65535 }, false
		case strings.HasPrefix(name, "u8"):
			want, metres = func(i int) float64 { return float64(int(short(i))>>8) / 255 }, false
		}
		if g.Metres != metres {
			t.Errorf("%s: metres is %v", name, g.Metres)
		}
		for i := range w * h {
			got := float64(g.Heights[(h-1-i/w)*w+i%w])
			if math.Abs(got-want(i)) > 1e-5 {
				t.Errorf("%s: %v at %d, want %v", name, got, i, want(i))
				break
			}
		}
	}
}

func hills(t *testing.T, size int, low, high float64) *terrain.Map {
	t.Helper()
	m, err := terrain.Generate(context.Background(), terrain.Params{
		Kind: "mountains", Size: size, Seed: 3, Min: low, Max: high, Feature: 100, Roughness: 0.6, Step: 1})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestWhatIsSavedReadsBack(t *testing.T) {
	for name, most := range map[string]float64{"r32": 0, "tiff": 0, "ter": 0.003, "png": 0.003, "raw": 0.5} {
		o := Outputs[name]
		m := hills(t, 256, 3, 180)
		var b bytes.Buffer
		if err := o.Write(&b, m); err != nil {
			t.Fatal(err)
		}
		g := decode(t, "x"+o.Suffix(m)+o.Ext, b.Bytes())
		back, limited, err := g.Fit(context.Background(), Fit{Size: 256, Low: g.Low, High: g.High})
		if err != nil || limited != 0 {
			t.Fatalf("%s: %v, %d limited", name, err, limited)
		}
		worst := 0.0
		for i := range m.Heights {
			worst = max(worst, math.Abs(float64(back.Heights[i]-m.Heights[i])))
		}
		loss := o.Loss(m)
		if worst > most || math.Abs(worst-loss.Most) > 0.001 {
			t.Errorf("%s: off by %v, and says %v", name, worst, loss.Most)
		}
	}
}

func TestLossWarnsAboutHeightsAFormatCannotHold(t *testing.T) {
	m := hills(t, 256, -50, 700)
	if l := Outputs["raw"].Loss(m); l.Most < 150 || l.Changed == 0 {
		t.Errorf("raw: %+v", l)
	}
	if l := Outputs["ter"].Loss(m); l.Most > 0.01 || l.Changed != 0 {
		t.Errorf("ter: %+v", l)
	}
	flat := terrain.New(256, 256)
	for i := range flat.Heights {
		flat.Heights[i] = 21.37
	}
	for _, name := range []string{"ter", "png"} {
		if l := Outputs[name].Loss(flat); l.Most > 0.001 {
			t.Errorf("flat %s: %+v", name, l)
		}
	}
}

func TestRawFilesAreRecognised(t *testing.T) {
	m := hills(t, 256, 3, 180)
	var little, big, eight []byte
	for y := 255; y >= 0; y-- { // northernmost first
		for x := range 256 {
			v := uint16(m.At(x, y) * 300)
			little = binary.LittleEndian.AppendUint16(little, v)
			big = binary.BigEndian.AppendUint16(big, v)
			eight = append(eight, byte(v>>8))
		}
	}
	var ll bytes.Buffer
	Outputs["raw"].Write(&ll, m)
	for kind, data := range map[string][]byte{Raw16: little, Raw16BE: big, Raw8: eight, LLRaw: ll.Bytes()} {
		g := decode(t, "map.raw", data)
		if g.Kind != kind || g.W != 256 {
			t.Errorf("%s was taken for %s, %d wide", kind, g.Kind, g.W)
			continue
		}
		scale := map[string]float32{Raw16: 65535. / 300, Raw16BE: 65535. / 300, Raw8: 255 * 256. / 300, LLRaw: 1}[kind]
		if d := g.Heights[20*256+200]*scale - m.At(200, 20); d > 1 || d < -1 {
			t.Errorf("%s: off by %v", kind, d)
		}
	}
	if _, err := Decode("map.raw", little[:256*90*2], "", 0); !errors.Is(err, ErrWidth) {
		t.Errorf("a file that isn't square gave %v", err)
	}
	if g, err := Decode("map.raw", little[:256*90*2], Raw16, 256); err != nil || g.H != 90 {
		t.Errorf("with a width: %v", err)
	}
}

// Letters on a grid, seen with north at the top.
func TestTurnsAndFlips(t *testing.T) {
	picture := func(rows string) *Grid {
		lines := strings.Fields(rows)
		g := &Grid{W: len(lines[0]), H: len(lines), Metres: true}
		for i := len(lines) - 1; i >= 0; i-- {
			for _, c := range lines[i] {
				g.Heights = append(g.Heights, float32(c))
			}
		}
		return g
	}
	for name, c := range map[string]struct {
		f    Fit
		want string
	}{
		"nothing":            {Fit{}, "abc def"},
		"quarter turn":       {Fit{Turn: 1}, "da eb fc"},
		"half turn":          {Fit{Turn: 2}, "fed cba"},
		"three quarters":     {Fit{Turn: 3}, "cf be ad"},
		"east-west":          {Fit{FlipEW: true}, "cba fed"},
		"north-south":        {Fit{FlipNS: true}, "def abc"},
		"turned and flipped": {Fit{Turn: 1, FlipEW: true}, "ad be cf"},
	} {
		c.f.Size, c.f.Keep = 256, true
		m, _, err := picture("abc def").Fit(context.Background(), c.f)
		if err != nil {
			t.Fatal(err)
		}
		want := picture(c.want)
		x0, y0 := -((want.W - 256) / 2), -((want.H - 256) / 2)
		for i, h := range want.Heights {
			if got := m.At(x0+i%want.W, y0+i/want.W); got != h {
				t.Errorf("%s: %c where %c should be", name, rune(got), rune(h))
			}
		}
	}
}

func TestFittingToAnotherSize(t *testing.T) {
	// A slope stays a slope, whichever way it's resized.
	for _, n := range []int{129, 200, 257, 513, 1000} {
		g := &Grid{W: n, H: n, Metres: true}
		for y := range n {
			for x := range n {
				g.Heights = append(g.Heights, float32(100*float64(x)/float64(n-1)+50*float64(y)/float64(n-1)))
			}
		}
		m, _, err := g.Fit(context.Background(), Fit{Size: 256})
		if err != nil {
			t.Fatal(err)
		}
		for y := range 256 {
			for x := range 256 {
				want := (100*float64(x) + 50*float64(y)) / 255
				if d := math.Abs(float64(m.At(x, y)) - want); d > 0.5 {
					t.Fatalf("%d: off by %v at %d, %d", n, d, x, y)
				}
			}
		}
	}
	// A cliff doesn't ring when enlarged.
	g := &Grid{W: 64, H: 64, Metres: true, Heights: make([]float32, 64*64)}
	for i := range g.Heights {
		if i%64 > 30 {
			g.Heights[i] = 80
		}
	}
	m, _, _ := g.Fit(context.Background(), Fit{Size: 512})
	if lo, hi := m.Range(); lo < 0 || hi > 80 {
		t.Errorf("a cliff from 0 to 80 became %v to %v", lo, hi)
	}
	// Keeping the scale crops, pads and moves.
	m, _, _ = g.Fit(context.Background(), Fit{Size: 256, Keep: true, East: 96, North: 96, Pad: 7})
	if m.At(255, 255) != 80 || m.At(192, 192) != 0 || m.At(191, 255) != 7 || m.At(0, 0) != 7 {
		t.Error("the file isn't in the north-east corner")
	}
	// Heights OpenSim can't use are limited and counted.
	g.Heights[0], g.Heights[1] = -9999, 9999
	m, limited, _ := g.Fit(context.Background(), Fit{Size: 256, Keep: true})
	if lo, hi := m.Range(); limited != 2 || lo != -100 || hi != 4000 {
		t.Errorf("%d limited, %v to %v", limited, lo, hi)
	}
}

// Damaged files have to give an error, never a crash.
func FuzzDecode(f *testing.F) {
	defer func(n int) { maxSamples = n }(maxSamples)
	maxSamples = 256 * 256
	files, _ := filepath.Glob("testdata/*.*")
	for _, name := range files {
		b, _ := os.ReadFile(name)
		f.Add(filepath.Base(name), b)
	}
	f.Add("N10E010.hgt", make([]byte, 8))
	f.Add("x.oar", make([]byte, 1024))
	f.Add("x.ter", []byte("TERRAGENTERRAIN SIZE\x01\x00\x00\x00ALTW\x01\x00\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00"))
	f.Fuzz(func(t *testing.T, name string, data []byte) {
		g, err := Open(name, bytes.NewReader(data), int64(len(data)), How{})
		if err == nil && g.Elevation == nil && len(g.Heights) != g.W*g.H {
			t.Errorf("%d heights for %d x %d", len(g.Heights), g.W, g.H)
		}
	})
}
