package server

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/locodarwin/opensim-terrain/internal/store"
)

type layerAnswer struct {
	Map   mapView `json:"map"`
	Drawn string  `json:"drawn"`
}

func (c client) layers(id, body string) (v layerAnswer, p *store.Patch) {
	c.t.Helper()
	raw := c.do("POST", "/api/maps/"+id+"/layers", body, 200).Body.Bytes()
	n := binary.LittleEndian.Uint32(raw)
	if err := json.Unmarshal(raw[4:4+n], &v); err != nil {
		c.t.Fatal(err)
	}
	p, err := store.ReadPatch(bytes.NewReader(raw[4+n:]), 256)
	if err != nil {
		c.t.Fatal(err)
	}
	return v, p
}

func TestDrawingMovingAndRemovingARoad(t *testing.T) {
	c := client{t, handler(t, "")}
	m := c.json("POST", "/api/maps", `{"name":"A","water":20,"source":`+hillsSource+`}`)
	bare := c.heights(m.ID)
	road := func(x int) string {
		return fmt.Sprintf(`"feature":{"kind":"road","points":[[%d,20],[%d,230]],"width":8,"blend":6,"slope":10,"water":20,"dry":true}`, x, x)
	}
	_, tried := c.layers(m.ID, `{"try":true,`+road(60)+`}`)
	if len(tried.Tiles) == 0 || !slices.Equal(bare, c.heights(m.ID)) {
		t.Fatal("trying a road should show it and change nothing")
	}
	a, p := c.layers(m.ID, `{"rev":1,`+road(60)+`}`)
	if !slices.Equal(p.Tiles, tried.Tiles) || !bytes.Equal(p.Data, tried.Data) {
		t.Error("what was saved isn't what was shown")
	}
	l := a.Map.Layers
	if len(l) != 2 || l[0].Name != "Hills" || l[1].Name != "Road" || l[1].ID != a.Drawn || l[1].Feature.Width != 8 || a.Map.Undo != "drawing the road" {
		t.Fatalf("%+v", a.Map)
	}
	c.do("POST", "/api/maps/"+m.ID+"/layers", `{"rev":1,`+road(90)+`}`, 409)
	first := c.heights(m.ID)
	b, _ := c.layers(m.ID, fmt.Sprintf(`{"rev":%d,"id":%q,%s}`, a.Map.Rev, a.Drawn, road(200)))
	if len(b.Map.Layers) != 2 || b.Drawn != a.Drawn {
		t.Errorf("moving it made another: %+v", b.Map.Layers)
	}
	now := c.heights(m.ID)
	if now[100*256+60] != bare[100*256+60] || now[100*256+200] == bare[100*256+200] {
		t.Error("the road didn't move")
	}
	for _, step := range []string{`"name":"Main street"`, `"hidden":true`} {
		b, _ = c.layers(m.ID, fmt.Sprintf(`{"rev":%d,"id":%q,%s}`, b.Map.Rev, a.Drawn, step))
	}
	if b.Map.Undo != "hiding Main street" || !slices.Equal(bare, c.heights(m.ID)) {
		t.Errorf("after hiding the road: %q", b.Map.Undo)
	}
	b, _ = c.layers(m.ID, fmt.Sprintf(`{"rev":%d,"id":%q,"delete":true}`, b.Map.Rev, a.Drawn))
	if len(b.Map.Layers) != 1 {
		t.Errorf("%+v", b.Map.Layers)
	}
	for range 4 {
		c.do("POST", fmt.Sprintf("/api/maps/%s/undo?rev=%d", m.ID, c.json("GET", "/api/maps/"+m.ID, nil).Rev), nil, 200)
	}
	if !slices.Equal(first, c.heights(m.ID)) {
		t.Error("undoing didn't bring the first road back")
	}
	rev := c.json("GET", "/api/maps/"+m.ID, nil).Rev
	for _, body := range []string{``, `,"feature":{"kind":"road"}`, `,"id":"x","delete":true`, `,"id":"` + l[0].ID + `","hidden":true`} {
		c.do("POST", "/api/maps/"+m.ID+"/layers", fmt.Sprintf(`{"rev":%d%s}`, rev, body), 400)
	}
}

func TestNewTerrainCanKeepWhatIsOnTop(t *testing.T) {
	c := client{t, handler(t, "")}
	m := c.json("POST", "/api/maps", `{"name":"A","water":20,"source":`+hillsSource+`}`)
	a, _ := c.layers(m.ID, `{"rev":1,"feature":{"kind":"pad","points":[[100,100]],"width":40,"length":40,"blend":5,"level":33}}`)
	at := "/api/maps/" + m.ID
	source := fmt.Sprintf(flatSource, `,"into":{"map":"`+m.ID+`","keep":true}`)
	for _, step := range []int{1, 4} {
		h := floats(c.do("POST", "/api/preview", fmt.Sprintf(`{"step":%d,"source":%s}`, step, source), 200).Body.Bytes())
		if side := 256 / step; h[100/step*side+100/step] != 33 || h[0] != 25 {
			t.Errorf("step %d: the pad is at %v", step, h[100/step*side+100/step])
		}
	}
	fresh := c.json("POST", "/api/maps", `{"name":"B","water":20,"source":`+source+`}`)
	m = c.json("POST", at+"/replace", fmt.Sprintf(`{"rev":%d,"source":%s}`, a.Map.Rev, source))
	if h := c.heights(m.ID); h[100*256+100] != 33 || h[0] != 25 || !slices.Equal(h, c.heights(fresh.ID)) {
		t.Error("the pad is gone")
	}
	if len(m.Layers) != 2 || m.Generated.Kind != "flat" || m.Layers[0].Name != "Flat" || fresh.Generated.Kind != "flat" || len(fresh.Layers) != 2 {
		t.Errorf("%+v", m)
	}
	// The copy has a pad of its own.
	c.layers(fresh.ID, fmt.Sprintf(`{"rev":1,"id":%q,"delete":true}`, fresh.Layers[1].ID))
	if c.heights(fresh.ID)[100*256+100] != 25 || c.heights(m.ID)[100*256+100] != 33 {
		t.Error("the copy isn't on its own")
	}
	m = c.json("POST", at+"/replace", fmt.Sprintf(`{"rev":%d,"source":%s}`, m.Rev, fmt.Sprintf(flatSource, "")))
	if len(m.Layers) != 1 || c.heights(m.ID)[100*256+100] != 25 {
		t.Error("the pad was kept without being asked")
	}
}
