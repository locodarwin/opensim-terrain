package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"strings"
	"testing"

	"github.com/locodarwin/opensim-terrain/internal/store"
)

const flatSource = `{"generate":{"kind":"flat","size":256,"min":25,"max":25,"feature":128,"roughness":0,"seed":1}%s}`

// box is an area with the places in a box selected.
func box(x0, y0, x1, y1 int) []byte {
	a := make([]byte, 256*256/8)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			a[(y*256+x)/8] |= 1 << (x % 8)
		}
	}
	return a
}

func TestNewTerrainStaysInItsArea(t *testing.T) {
	c := client{t, handler(t, "")}
	m := c.json("POST", "/api/maps", `{"name":"A","water":20,"source":`+hillsSource+`}`)
	before := c.heights(m.ID)
	at := "/api/maps/" + m.ID
	source := fmt.Sprintf(flatSource, `,"into":{"map":"`+m.ID+`","within":true,"blend":10}`)
	c.do("POST", "/api/preview", `{"source":`+source+`}`, 400) // nothing is selected yet

	m = c.json("PUT", at+"/areas/selected", box(50, 60, 150, 160))
	m = c.json("PUT", at+"/areas/protected", box(90, 90, 110, 110))
	if !m.Areas.Selected || !m.Areas.Protected || m.Rev != 1 {
		t.Fatalf("%+v", m)
	}
	if got := c.do("GET", at+"/areas/selected", nil, 200).Body.Bytes(); !bytes.Equal(got, box(50, 60, 150, 160)) {
		t.Error("the selected area came back different")
	}
	shown := floats(c.do("POST", "/api/preview", `{"source":`+source+`}`, 200).Body.Bytes())
	rough := floats(c.do("POST", "/api/preview", `{"step":4,"source":`+source+`}`, 200).Body.Bytes())
	m = c.json("POST", at+"/replace", `{"rev":1,"source":`+source+`}`)
	after := c.heights(m.ID)
	for i := range after {
		x, y := i%256, i/256
		inside := x >= 50 && x < 150 && y >= 60 && y < 160 && !(x >= 90 && x < 110 && y >= 90 && y < 110)
		if after[i] != shown[i] || !inside && after[i] != before[i] {
			t.Fatalf("at %d, %d: %v before, %v shown, %v after", x, y, before[i], shown[i], after[i])
		}
	}
	if after[75*256+70] != 25 || after[100*256+51] == 25 || rough[(76/4)*64+68/4] != 25 || rough[0] != before[0] {
		t.Errorf("wrong heights inside: %v, %v, %v", after[75*256+70], after[100*256+51], rough[(76/4)*64+68/4])
	}
	if m.Generated.Kind != "hills" {
		t.Errorf("the map says it was made by %s", m.Generated.Kind)
	}

	// Whatever a request asks for, protected ground stays.
	m = c.json("POST", at+"/replace", `{"rev":2,"source":`+fmt.Sprintf(flatSource, "")+`}`)
	if h := c.heights(m.ID); h[100*256+100] != before[100*256+100] || h[0] != 25 {
		t.Errorf("protected ground went from %v to %v", before[100*256+100], h[100*256+100])
	}

	// A copy keeps its areas, and so does a project file.
	d := c.json("POST", at+"/duplicate", nil)
	var v uploadView
	json.Unmarshal(c.do("POST", "/api/uploads?name=x.zip", c.do("GET", at+"/project", nil, 200).Body.Bytes(), 200).Body.Bytes(), &v)
	for _, id := range []string{d.ID, v.Map.ID} {
		if got := c.do("GET", "/api/maps/"+id+"/areas/protected", nil, 200).Body.Bytes(); !bytes.Equal(got, box(90, 90, 110, 110)) {
			t.Error("a copy lost its protected area")
		}
	}

	m = c.json("PUT", at+"/areas/protected", nil)
	if m.Areas.Protected || c.do("GET", at+"/areas/protected", nil, 200).Body.Len() != 0 {
		t.Error("still protected")
	}
	c.do("PUT", at+"/areas/protected", make([]byte, 99), 400)
	c.do("PUT", at+"/areas/other", box(0, 0, 1, 1), 400)
	c.do("PUT", at+"/areas/..%2fheights", box(0, 0, 1, 1), 400)
}

func TestPresetsAndSamples(t *testing.T) {
	c := client{t, handler(t, "")}
	var p store.Preset
	b := c.do("POST", "/api/presets", `{"name":"My  moor","kind":"hills","min":10,"max":60,"feature":0.5,"roughness":0.3,"curve":[0.1,0.2,0.4,0.9]}`, 200)
	json.Unmarshal(b.Body.Bytes(), &p)
	var all []store.Preset
	json.Unmarshal(c.do("GET", "/api/presets", nil, 200).Body.Bytes(), &all)
	if len(all) != 1 || all[0].Name != "My moor" || all[0].Curve[3] != 0.9 || all[0].ID != p.ID {
		t.Errorf("%+v", all)
	}
	c.do("POST", "/api/presets", `{"name":"x","kind":"hills","min":10,"max":60,"feature":0.5,"roughness":0.3,"curve":[0.5,0.2,0.4,0.9]}`, 400)
	c.do("POST", "/api/presets", `{"name":"x","kind":"lava","min":10,"max":60,"feature":0.5,"roughness":0.3}`, 400)
	c.do("DELETE", "/api/presets/"+p.ID, nil, 204)
	c.do("DELETE", "/api/presets/"+p.ID, nil, 404)

	query := strings.TrimPrefix(hills, "/api/terrain.r32") + "&water=20&east=40&curve=0.1,0.2,0.4,0.9"
	for size, side := range map[string]int{"256": 256, "768": 192, "4096": 256} {
		img, err := png.Decode(c.do("GET", "/api/thumb.png"+strings.Replace(query, "size=256", "size="+size, 1), nil, 200).Body)
		if err != nil || img.Bounds().Dx() != side {
			t.Errorf("%s: %v %v", size, err, img.Bounds())
		}
	}
	c.do("GET", "/api/thumb.png"+strings.Replace(query, "0.4", "x", 1), nil, 400)
}
