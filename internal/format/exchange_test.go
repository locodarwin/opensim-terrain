package format

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"testing"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

func open(t *testing.T, name string, data []byte, how How) *Grid {
	t.Helper()
	g, err := Open(name, bytes.NewReader(data), int64(len(data)), how)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return g
}

func TestGeoTIFF(t *testing.T) {
	data := load(t, "geo-degrees.tif")
	g := open(t, "geo-degrees.tif", data, How{})
	e := g.Elevation
	if e == nil {
		t.Fatal("not taken as elevation")
	}
	// At 49.98 degrees north a degree is 71.7 km across and 111.2 km up.
	if e.W != 60 || e.H != 40 || math.Abs(e.East-71.7) > 0.1 || math.Abs(e.North-111.23) > 0.1 {
		t.Errorf("%d x %d samples, %v x %v m", e.W, e.H, e.East, e.North)
	}
	if e.Place != "49.96° N to 50° N, 10° E to 10.06° E" {
		t.Error(e.Place)
	}
	if e.Void < 0.0037 || e.Void > 0.0038 || e.Low != 100 || e.High != 237 {
		t.Error(e.Void, e.Low, e.High)
	}
	// 1024 m to true scale: the ground rises east by 1 m in 71.7 and falls
	// north by 2 in 111.2, holes included.
	for _, a := range []Area{
		{Size: 1024, Across: 1024, Stretch: 1, East: 1500, North: 2600, Sea: true},
		{Size: 256, Across: 1024, Stretch: 4, East: 1500, North: 2600, Sea: true},
		{Size: 1024, Across: 1024, Stretch: 1, East: 1550, North: 3180, Sea: true, Base: 5},
	} {
		m, limited, err := e.Fit(context.Background(), bytes.NewReader(data), a, 1)
		if err != nil || limited != 0 {
			t.Fatal(err, limited)
		}
		scale := a.Across / float64(a.Size)
		for _, at := range [][2]int{{3, 5}, {100, 200}, {250, 30}, {a.Size - 1, a.Size - 1}} {
			east := a.East - a.Across/2 + (float64(at[0])+0.5)*scale
			north := a.North - a.Across/2 + (float64(at[1])+0.5)*scale
			want := a.Base + 100 + (east/e.East - 0.5) + 2*((40*e.North-north)/e.North-0.5)
			if got := float64(m.At(at[0], at[1])); math.Abs(got-want) > 0.3 {
				t.Errorf("%+v: %v at %v, want %v", a, got, at, want)
			}
		}
	}
	// The whole of it, shrunk: true proportions make the heights shrink too.
	m, _, err := e.Fit(context.Background(), bytes.NewReader(data), Area{Size: 256, Across: e.Most(), Stretch: 1, Base: 21}, 1)
	if err != nil {
		t.Fatal(err)
	}
	lo, hi := m.Range()
	if math.Abs(float64(lo)-21) > 0.01 || hi > 30 || hi < 26 {
		t.Error(lo, hi)
	}
	for _, a := range []Area{{Size: 300, Across: 1000, Stretch: 1}, {Size: 256, Across: 1e6, Stretch: 1}, {Size: 256, Across: 1000, Stretch: math.NaN()},
		{Size: 256, Across: 1000, Stretch: 1, East: math.NaN()}} {
		if _, _, err := e.Fit(context.Background(), bytes.NewReader(data), a, 1); err == nil {
			t.Errorf("%+v was taken", a)
		}
	}
}

func TestHGT(t *testing.T) {
	const n = 1201
	data := make([]byte, n*n*2)
	for y := range n { // from the north
		for x := range n {
			v := int16(x/10 - y/10)
			if x < 300 && y < 300 {
				v = -32768
			}
			binary.BigEndian.PutUint16(data[(y*n+x)*2:], uint16(v))
		}
	}
	g := open(t, "s34E018.hgt", data, How{})
	e := g.Elevation
	if e.Place != "34° S to 33° S, 18° E to 19° E" || math.Abs(e.East*1200-93100) > 200 || math.Abs(e.North*1200-110915) > 100 {
		t.Error(e.Place, e.East*1200, e.North*1200)
	}
	if math.Abs(e.Void-0.0625) > 0.001 {
		t.Error(e.Void)
	}
	// The south-west is sea, 10 m under the water where it is far from land.
	m, _, err := e.Fit(context.Background(), bytes.NewReader(data), Area{Size: 512, Across: 80000, Stretch: 1, Sea: true, Base: 20, East: 45000, North: 55000}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if h := m.At(20, 20); h != 8 {
		t.Errorf("the sea floor is at %v", h)
	}
	if h := m.At(490, 40); h < 20 {
		t.Errorf("the land is at %v", h)
	}
	if _, err := Open("x.hgt", bytes.NewReader(data[:n*n]), n*n, How{}); err == nil {
		t.Error("half a file was taken")
	}
}

func archive(t *testing.T, files ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	w := tar.NewWriter(z)
	for i := 0; i < len(files); i += 2 {
		if err := w.WriteHeader(&tar.Header{Name: files[i], Size: int64(len(files[i+1])), Mode: 0o644, Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(files[i+1]))
	}
	w.Close()
	z.Close()
	return b.Bytes()
}

func TestOAR(t *testing.T) {
	r32 := func(side int, h float32) string {
		var b []byte
		for range side * side {
			b = binary.LittleEndian.AppendUint32(b, math.Float32bits(h))
		}
		return string(b)
	}
	in := archive(t, "archive.xml", "<archive/>", "assets/x.jp2", "not terrain",
		"regions/1_0/terrains/East Bay.r32", r32(512, 31), "regions/1_0/settings/East Bay.xml", "<RegionSettings><General><WaterHeight>25.5</WaterHeight></General></RegionSettings>",
		"regions/0_0/terrains/Harbour.r32", r32(256, 12), "regions/0_0/settings/Harbour.xml", "<WaterHeight>20</WaterHeight>")
	var small bytes.Buffer
	if err := StripOAR(&small, bytes.NewReader(in)); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(small.Bytes(), []byte("not terrain")) {
		t.Error("it kept more than the terrain")
	}
	for part, want := range []struct {
		side          int
		height, water float64
	}{{512, 31, 25.5}, {256, 12, 20}} {
		g := open(t, "mine.oar", small.Bytes(), How{Part: part})
		if g.W != want.side || float64(g.Heights[9]) != want.height || g.Water != want.water || len(g.Parts) != 2 || g.Parts[0] != "East Bay" {
			t.Errorf("%d: %d wide at %v, water %v, %q", part, g.W, g.Heights[9], g.Water, g.Parts)
		}
	}
	if _, err := Open("mine.oar", bytes.NewReader(small.Bytes()), int64(small.Len()), How{Part: 2}); err == nil {
		t.Error("a region that isn't there was read")
	}
	for name, bad := range map[string][]byte{"empty": archive(t, "archive.xml", "x"), "cut short": in[:len(in)/2], "something else": []byte("hello"), "nothing": nil} {
		if err := StripOAR(&bytes.Buffer{}, bytes.NewReader(bad)); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

// Every edge of a printable solid belongs to two faces that run opposite ways.
func TestSTLIsClosed(t *testing.T) {
	m := hills(t, 256, 5, 60)
	var b bytes.Buffer
	if err := (Model{Every: 16, Stretch: 2, Water: 20, Sea: true, Width: 200, Base: 3}).WriteSTL(&b, m); err != nil {
		t.Fatal(err)
	}
	data := b.Bytes()
	n := int(binary.LittleEndian.Uint32(data[80:]))
	if len(data) != 84+n*50 || n != 16*16*2+4*16*3 {
		t.Fatalf("%d faces in %d bytes", n, len(data))
	}
	type point [3]float32
	edges := map[[2]point]int{}
	volume, low, high := 0.0, float32(9), float32(0)
	for i := range n {
		var p [3]point
		for j := range 9 {
			p[j/3][j%3] = math.Float32frombits(binary.LittleEndian.Uint32(data[84+i*50+12+j*4:]))
		}
		for j := range 3 {
			edges[[2]point{p[j], p[(j+1)%3]}]++
			low, high = min(low, p[j][2]), max(high, p[j][2])
		}
		f := func(i, j int) float64 { return float64(p[i][j]) }
		volume += (f(0, 0)*(f(1, 1)*f(2, 2)-f(1, 2)*f(2, 1)) - f(0, 1)*(f(1, 0)*f(2, 2)-f(1, 2)*f(2, 0)) + f(0, 2)*(f(1, 0)*f(2, 1)-f(1, 1)*f(2, 0))) / 6
	}
	for e, count := range edges {
		if count != 1 || edges[[2]point{e[1], e[0]}] != 1 {
			t.Fatalf("an edge is open at %v", e)
		}
	}
	if low != 0 || high < 30 || high > 3+40*2*200/255.0+0.1 || volume < 200*200*3 || volume > 200*200*float64(high) {
		t.Errorf("from %v to %v mm, %v mm3", low, high, volume)
	}
}

func TestGLB(t *testing.T) {
	m := hills(t, 256, 5, 60)
	m.Heights[255*256] = 77 // the north-west corner
	var b bytes.Buffer
	if err := (Model{Every: 2, Stretch: 1, Water: 20, Sea: true, Picture: []byte("jpeg!")}).WriteGLB(&b, m); err != nil {
		t.Fatal(err)
	}
	data, le := b.Bytes(), binary.LittleEndian
	if string(data[:4]) != "glTF" || int(le.Uint32(data[8:])) != len(data) || len(data)%4 != 0 {
		t.Fatal("bad header")
	}
	n := int(le.Uint32(data[12:]))
	var doc struct {
		Accessors   []struct{ BufferView, Count int }
		BufferViews []struct{ ByteOffset, ByteLength int }
		Buffers     []struct{ ByteLength int }
		Nodes       []struct{ Name string }
	}
	if err := json.Unmarshal(data[20:20+n], &doc); err != nil {
		t.Fatal(err)
	}
	bin := data[28+n:]
	if len(bin) != doc.Buffers[0].ByteLength || len(doc.Nodes) != 2 || doc.Accessors[0].Count != 129*129 {
		t.Fatal(len(bin), doc.Nodes, doc.Accessors[0].Count)
	}
	last := doc.BufferViews[6]
	if string(bin[last.ByteOffset:last.ByteOffset+last.ByteLength]) != "jpeg!" {
		t.Error("the picture is out of place")
	}
	at := func(i int) float32 { return math.Float32frombits(le.Uint32(bin[(128*129*3+i)*4:])) }
	if at(0) != -127.5 || at(1) != 77 || at(2) != -127.5 {
		t.Errorf("the north-west corner is at %v %v %v", at(0), at(1), at(2))
	}
}

// Real files, when they are at hand: TERRAIN_DEM names a folder of them.
func TestRealElevation(t *testing.T) {
	dir := os.Getenv("TERRAIN_DEM")
	files, _ := os.ReadDir(dir)
	if dir == "" {
		t.Skip("TERRAIN_DEM isn't set")
	}
	for _, d := range files {
		f, err := os.Open(dir + "/" + d.Name())
		if err != nil {
			t.Fatal(err)
		}
		info, _ := f.Stat()
		g, err := Open(d.Name(), f, info.Size(), How{})
		if err != nil {
			t.Logf("%s: %v", d.Name(), err)
			continue
		}
		e := g.Elevation
		t.Logf("%s: %d x %d, %.2f x %.2f m, %.1f to %.1f m, void %.3f, %s", d.Name(), e.W, e.H, e.East, e.North, e.Low, e.High, e.Void, e.Place)
		m, _, err := e.Fit(context.Background(), f, Area{Size: 1024, Across: min(20000, e.Most()), East: float64(e.W) * e.East * 0.2, North: float64(e.H) * e.North * 0.85, Stretch: 1, Base: 21}, 1)
		if err != nil {
			t.Fatal(err)
		}
		out, _ := os.Create(os.Getenv("TERRAIN_OUT") + "/dem-" + d.Name() + ".r32")
		m.WriteR32(out)
		out.Close()
		lo, hi := m.Range()
		t.Log("   ", lo, hi)
	}
	_ = terrain.MaxSize
}
