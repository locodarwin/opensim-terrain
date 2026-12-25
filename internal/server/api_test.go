package server

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/locodarwin/opensim-terrain/internal/store"
)

// client talks to one server the way the browser does.
type client struct {
	t *testing.T
	h http.Handler
}

func (c client) do(method, path string, body any, want int) *httptest.ResponseRecorder {
	c.t.Helper()
	var b []byte
	switch body := body.(type) {
	case nil:
	case []byte:
		b = body
	case string:
		b = []byte(body)
	default:
		b, _ = json.Marshal(body)
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewReader(b)))
	if w.Code != want {
		c.t.Fatalf("%s %s gave %d, not %d: %s", method, path, w.Code, want, w.Body)
	}
	return w
}

func (c client) json(method, path string, body any) (v mapView) {
	c.t.Helper()
	if err := json.Unmarshal(c.do(method, path, body, 200).Body.Bytes(), &v); err != nil {
		c.t.Fatal(err)
	}
	return v
}

func (c client) heights(id string) []float32 {
	c.t.Helper()
	return floats(c.do("GET", "/api/maps/"+id+"/heights", nil, 200).Body.Bytes())
}

func floats(b []byte) []float32 {
	f := make([]float32, len(b)/4)
	for i := range f {
		f[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return f
}

const hillsSource = `{"generate":{"kind":"hills","size":256,"seed":3,"min":10,"max":60,"feature":128,"roughness":0.5}}`

func TestMakeEditUndoAndDownload(t *testing.T) {
	c := client{t, handler(t, "")}
	m := c.json("POST", "/api/maps", `{"name":"My  hills","water":20,"source":`+hillsSource+`}`)
	if m.Name != "My hills" || m.Size != 256 || m.Generated.Seed != 3 || m.Undo != "" {
		t.Fatalf("%+v", m)
	}
	before := c.heights(m.ID)

	var b bytes.Buffer
	p := &store.Patch{Tiles: []uint32{5}, Data: make([]byte, 64*64*4)}
	for i := range 64 * 64 {
		binary.LittleEndian.PutUint32(p.Data[i*4:], math.Float32bits(77))
	}
	p.Write(&b)
	stroke := b.Bytes()
	m = c.json("POST", "/api/maps/"+m.ID+"/edit?rev=1&label=Raise", stroke)
	if m.Undo != "Raise" || c.heights(m.ID)[64*256+64] != 77 {
		t.Errorf("the edit isn't there: %+v", m)
	}
	c.do("POST", "/api/maps/"+m.ID+"/edit?rev=1&label=Raise", stroke, 409)
	c.do("POST", "/api/maps/"+m.ID+"/edit?rev=2&label=Raise", stroke[:99], 400)

	raw := c.do("POST", "/api/maps/"+m.ID+"/undo?rev="+strconv.Itoa(m.Rev), nil, 200).Body.Bytes()
	n := binary.LittleEndian.Uint32(raw)
	json.Unmarshal(raw[4:4+n], &m)
	tiles, err := store.ReadPatch(bytes.NewReader(raw[4+n:]), 256)
	if err != nil || len(tiles.Tiles) != 1 || tiles.Tiles[0] != 5 || m.Redo != "Raise" || m.Undo != "" {
		t.Errorf("undo gave %v, %v, %+v", tiles, err, m)
	}
	after := c.heights(m.ID)
	for i := range before {
		if before[i] != after[i] {
			t.Fatal("undo didn't bring the heights back")
		}
	}

	d := c.do("GET", "/api/maps/"+m.ID+"/download?format=r32&name=Bay+%2f..%2f%22x", nil, 200)
	if !strings.Contains(d.Header().Get("Content-Disposition"), `filename="Bay-..x.r32"`) || d.Body.Len() != 256*256*4 {
		t.Errorf("%s, %d bytes", d.Header().Get("Content-Disposition"), d.Body.Len())
	}
	d = c.do("GET", "/api/maps/"+m.ID+"/download?format=png", nil, 200)
	if !strings.Contains(d.Header().Get("Content-Disposition"), `"My-hills_10m_to_60m.png"`) {
		t.Error(d.Header().Get("Content-Disposition"))
	}
	if _, err := png.Decode(c.do("GET", "/api/maps/"+m.ID+"/thumb.png?rev=1", nil, 200).Body); err != nil {
		t.Error(err)
	}
}

func TestSnapshotsReplaceAndTrash(t *testing.T) {
	c := client{t, handler(t, "")}
	m := c.json("POST", "/api/maps", `{"name":"A","water":20,"source":`+hillsSource+`}`)
	first := c.heights(m.ID)
	m = c.json("POST", "/api/maps/"+m.ID+"/snapshots", `{"name":"before"}`)
	flat := `{"generate":{"kind":"flat","size":256,"min":25,"max":25,"feature":128,"roughness":0,"seed":1}}`
	m = c.json("POST", "/api/maps/"+m.ID+"/replace", `{"rev":1,"source":`+flat+`}`)
	if m.Undo != "Generate flat" || c.heights(m.ID)[0] != 25 {
		t.Errorf("not replaced: %+v", m)
	}
	big := strings.Replace(flat, "256", "512", 1)
	c.do("POST", "/api/maps/"+m.ID+"/replace", `{"rev":2,"source":`+big+`}`, 400)
	m = c.json("POST", "/api/maps/"+m.ID+"/replace", `{"rev":2,"source":{"snapshot":"`+m.Snapshots[0].ID+`"}}`)
	if m.Undo != "Restore before" || c.heights(m.ID)[9] != first[9] {
		t.Errorf("not restored: %+v", m)
	}
	m = c.json("DELETE", "/api/maps/"+m.ID, nil)
	if m.DaysLeft != 30 {
		t.Errorf("%d days left", m.DaysLeft)
	}
	c.json("POST", "/api/maps/"+m.ID+"/restore", nil)
	c.do("DELETE", "/api/maps/"+m.ID+"?forever", nil, 400)
	c.json("DELETE", "/api/maps/"+m.ID, nil)
	c.do("DELETE", "/api/maps/"+m.ID+"?forever", nil, 204)
	c.do("GET", "/api/maps/"+m.ID, nil, 404)
}

func TestUploads(t *testing.T) {
	c := client{t, handler(t, "")}
	m := c.json("POST", "/api/maps", `{"name":"A","water":20,"source":`+hillsSource+`}`)
	want := c.heights(m.ID)
	send := func(name string, data []byte) (v uploadView) {
		t.Helper()
		json.Unmarshal(c.do("POST", "/api/uploads?name="+name, data, 200).Body.Bytes(), &v)
		return v
	}
	for _, f := range []string{"r32", "raw", "ter", "png", "tiff"} {
		d := c.do("GET", "/api/maps/"+m.ID+"/download?format="+f, nil, 200)
		name := strings.Split(d.Header().Get("Content-Disposition"), `"`)[1]
		v := send(name, d.Body.Bytes())
		src, _ := json.Marshal(map[string]any{"upload": v.ID, "fit": map[string]any{"size": v.Size, "low": v.Low, "high": v.High}})
		got := floats(c.do("POST", "/api/preview", `{"source":`+string(src)+`}`, 200).Body.Bytes())
		back := c.json("POST", "/api/maps", `{"name":"B","water":20,"source":`+string(src)+`}`)
		saved := c.heights(back.ID)
		for i := range want {
			if d := math.Abs(float64(saved[i] - want[i])); d > 0.3 || got[i] != saved[i] {
				t.Errorf("%s: off by %v", f, d)
				break
			}
		}
	}
	// A project file is added at once.
	d := c.do("GET", "/api/maps/"+m.ID+"/project", nil, 200)
	if v := send("A.terrain.zip", d.Body.Bytes()); v.Map == nil || v.Map.Name != "A" || c.heights(v.Map.ID)[5] != want[5] {
		t.Errorf("%+v", v)
	}
	// A raw file that isn't square needs its width.
	v := send("odd.raw", make([]byte, 300*100*2))
	if v.Problem == "" || len(v.Kinds) == 0 {
		t.Fatalf("%+v", v)
	}
	json.Unmarshal(c.do("POST", "/api/uploads/"+v.ID, `{"kind":"raw16","width":300}`, 200).Body.Bytes(), &v)
	if v.W != 300 || v.H != 100 || v.Size != 256 {
		t.Errorf("%+v", v)
	}
	c.do("POST", "/api/uploads?name=notes.txt", "hello", 400)
	c.do("POST", "/api/uploads?name=x.zip", "hello", 400)
	c.do("POST", "/api/uploads?name=x.png", "\x89PNG broken", 400)
}

func TestWholeMapTools(t *testing.T) {
	c := client{t, handler(t, "")}
	a := c.json("POST", "/api/maps", `{"name":"A","water":20,"source":`+hillsSource+`}`)
	b := c.json("POST", "/api/maps", `{"name":"B","water":20,"source":{"generate":{"kind":"mountains","size":512,"seed":3,"min":10,"max":90,"feature":128,"roughness":0.5}}}`)
	was := c.heights(a.ID)
	path := "/api/maps/" + a.ID

	combine := `{"process":{"map":"` + a.ID + `","kind":"combine","mode":"highest","strength":1,"other":"%s"}}`
	src := strings.Replace(combine, "%s", b.ID, 1)
	shown := floats(c.do("POST", "/api/preview", `{"step":1,"source":`+src+`}`, 200).Body.Bytes())
	a = c.json("POST", path+"/replace", `{"rev":1,"source":`+src+`}`)
	if !slices.Equal(shown, c.heights(a.ID)) || a.Undo != "combining two maps" || a.Layers[1].Name != "Highest of this and B" {
		t.Errorf("combined wrongly: %+v", a)
	}
	for _, other := range []string{a.ID, "", "../x", "0123456789abcdef"} {
		c.do("POST", "/api/preview", `{"step":1,"source":`+strings.Replace(combine, "%s", other, 1)+`}`, 400)
	}

	c.do("POST", path+"/layers", `{"rev":2,"turn":{"flipEW":true}}`, 200)
	now := c.heights(a.ID)
	for i, h := range shown {
		if now[i^255] != h {
			t.Fatal("it isn't mirrored")
		}
	}

	c.do("POST", path+"/copy", nil, 400) // nothing is selected
	c.do("PUT", path+"/areas/selected", bytes.Repeat([]byte{0xf0}, 256*256/8), 200)
	var clip store.Clip
	json.Unmarshal(c.do("POST", path+"/copy", nil, 200).Body.Bytes(), &clip)
	if clip.W != 252 || clip.H != 256 {
		t.Errorf("copied %+v", clip)
	}
	c.do("POST", "/api/maps/"+b.ID+"/layers", `{"rev":1,"paste":"`+clip.ID+`","at":[256,256]}`, 200)
	c.do("POST", "/api/maps/"+b.ID+"/layers", `{"rev":2,"paste":"0123456789abcdef","at":[256,256]}`, 400)
	c.do("POST", path+"/layers", `{"rev":3,"lift":true}`, 200)

	z := `{"resize":{"map":"` + a.ID + `","size":512,"pad":3}}`
	shown = floats(c.do("POST", "/api/preview", `{"step":1,"source":`+z+`}`, 200).Body.Bytes())
	big := c.json("POST", "/api/maps", `{"name":"Big","water":20,"source":`+z+`}`)
	if big.Size != 512 || !slices.Equal(shown, c.heights(big.ID)) || shown[0] != 3 {
		t.Errorf("resized wrongly: %+v", big)
	}
	c.do("POST", "/api/preview", `{"step":1,"source":{"resize":{"map":"`+a.ID+`","size":300}}}`, 400)
	for range 4 {
		a = c.json("GET", path, nil)
		c.do("POST", path+"/undo?rev="+strconv.Itoa(a.Rev), nil, map[bool]int{true: 200, false: 400}[a.Undo != ""])
	}
	if !slices.Equal(was, c.heights(a.ID)) {
		t.Error("undoing it all didn't bring the map back")
	}
}

func TestOtherWebsitesCannotChangeMaps(t *testing.T) {
	h := handler(t, "")
	r := httptest.NewRequest("POST", "/api/maps", strings.NewReader(`{"name":"A","water":20,"source":`+hillsSource+`}`))
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Errorf("a request from another website gave %d", w.Code)
	}
}

func TestArchivesModelsAndPictures(t *testing.T) {
	c := client{t, handler(t, "")}
	data, err := os.ReadFile("../format/testdata/geo-degrees.tif")
	if err != nil {
		t.Fatal(err)
	}
	// In a ZIP, as elevation data often comes.
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, _ := z.Create("data/n49e010.tif")
	f.Write(data)
	z.Close()
	var up uploadView
	json.Unmarshal(c.do("POST", "/api/uploads?name=n49.zip", b.Bytes(), 200).Body.Bytes(), &up)
	if up.World == nil || up.Name != "n49e010.tif" || up.World.Most < 4300 || up.World.Most > 4310 {
		t.Fatalf("%+v %+v", up, up.World)
	}
	if got := c.do("GET", "/api/uploads/"+up.ID+"/picture.jpg", nil, 200); got.Header().Get("Content-Type") != "image/jpeg" {
		t.Error("no picture of the data")
	}
	area := `{"upload":"` + up.ID + `","area":{"size":256,"across":1024,"east":2000,"north":2000,"stretch":4,"base":10}}`
	c.do("POST", "/api/preview", json.RawMessage(`{"step":4,"source":`+area+`}`), 200)
	c.do("POST", "/api/preview", json.RawMessage(`{"step":1,"source":{"upload":"`+up.ID+`","fit":{"size":256}}}`), 400)
	m := c.json("POST", "/api/maps", json.RawMessage(`{"name":"Peak","water":12,"source":`+area+`}`))
	if low := slices.Min(c.heights(m.ID)); low != 10 {
		t.Errorf("the lowest ground is at %v", low)
	}

	at := "/api/maps/" + m.ID
	img, err := png.Decode(c.do("GET", at+"/picture?side=128", nil, 200).Body)
	if err != nil || img.Bounds().Dx() != 128 {
		t.Error("the picture isn't right", err)
	}
	for _, bad := range []string{"/picture?side=1e9", "/picture?side=x", "/model?format=glb&every=0", "/model?format=stl&width=NaN", "/model?format=obj"} {
		c.do("GET", at+bad, nil, 400)
	}
	got := c.do("GET", at+"/model?format=stl&every=8&name=My+print", nil, 200)
	if d := got.Header().Get("Content-Disposition"); !strings.Contains(d, `"My-print.stl"`) || got.Body.Len() < 84+32*32*2*50 {
		t.Error(d, got.Body.Len())
	}
	if got := c.do("GET", at+"/model?format=glb&sea=1", nil, 200).Body.Bytes(); string(got[:4]) != "glTF" {
		t.Error("not a GLB file")
	}
	c.do("POST", "/api/uploads?name=x.oar", []byte("not an archive"), 400)
	c.do("POST", "/api/uploads?name=x.zip", []byte("not a zip"), 400)
}
