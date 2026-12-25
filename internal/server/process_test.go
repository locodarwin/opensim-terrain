package server

import (
	"fmt"
	"slices"
	"testing"
)

func TestProcessesWorkOnTheOpenMap(t *testing.T) {
	c := client{t, handler(t, "")}
	m := c.json("POST", "/api/maps", `{"name":"A","water":20,"source":`+hillsSource+`}`)
	at := "/api/maps/" + m.ID
	for _, p := range [][2]string{
		{"Rain erosion", `"kind":"rain","strength":0.5,"scale":2`},
		{"Rivers", `"kind":"rivers","count":4,"width":12,"depth":3,"flood":true`},
		{"Beaches", `"kind":"beaches","width":20`},
		{"Terraces", `"kind":"terraces","height":6,"strength":1`},
	} {
		before := c.heights(m.ID)
		source := `{"process":{"map":"` + m.ID + `","water":20,` + p[1] + `}}`
		shown := floats(c.do("POST", "/api/preview", `{"source":`+source+`}`, 200).Body.Bytes())
		if n := len(floats(c.do("POST", "/api/preview", `{"step":2,"source":`+source+`}`, 200).Body.Bytes())); n != 128*128 {
			t.Errorf("%s: a rough preview has %d heights", p[0], n)
		}
		if !slices.Equal(before, c.heights(m.ID)) {
			t.Fatalf("%s: a preview changed the map", p[0])
		}
		m = c.json("POST", at+"/replace", fmt.Sprintf(`{"rev":%d,"source":%s}`, m.Rev, source))
		after := c.heights(m.ID)
		if !slices.Equal(after, shown) {
			t.Errorf("%s: what was saved isn't what was shown", p[0])
		}
		if slices.Equal(after, before) {
			t.Errorf("%s changed nothing", p[0])
		}
		if m.Undo != p[0] {
			t.Errorf("the step is called %q, not %q", m.Undo, p[0])
		}
		if m.Generated.Kind != "hills" {
			t.Errorf("%s: the map says it was made by %s", p[0], m.Generated.Kind)
		}
	}
	c.do("POST", "/api/preview", `{"source":{"process":{"map":"`+m.ID+`","kind":"lava"}}}`, 400)
	c.do("POST", "/api/preview", `{"source":{"process":{"map":"0000000000000000","kind":"beaches","width":20}}}`, 404)
}
