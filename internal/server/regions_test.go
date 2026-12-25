package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
)

func TestRegionsOfALargeMap(t *testing.T) {
	c := client{t, handler(t, "")}
	m := c.json("POST", "/api/maps", `{"name":"Big one","water":20,"source":`+strings.Replace(hillsSource, "256", "512", 1)+`}`)
	at := "/api/maps/" + m.ID
	var list []region
	json.Unmarshal(c.do("GET", at+"/regions?size=256&east=990&north=1010", nil, 200).Body.Bytes(), &list)
	if len(list) != 4 || list[1].Name != "Big-one-2-1" || list[2].Location != [2]int{990, 1011} || list[3].Commands[1] != "terrain load Big-one-2-2.r32" {
		t.Fatalf("%+v", list)
	}
	b := c.do("GET", at+"/regions.zip?size=256&east=990&north=1010&format=r32", nil, 200).Body.Bytes()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		f, err := z.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		b, _ := io.ReadAll(f)
		return b
	}
	all, ne := c.heights(m.ID), floats(read("Big-one-2-2.r32"))
	if len(ne) != 256*256 || !slices.Equal(ne[:256], all[256*512+256:256*512+512]) {
		t.Error("the north-eastern file isn't that part of the map")
	}
	if got := string(read("load-commands.txt")); !strings.HasPrefix(got, "change region Big-one-1-1\nterrain load Big-one-1-1.r32\nchange region Big-one-2-1\n") {
		t.Errorf("commands: %q", got)
	}
	if got := string(read("Regions.ini")); !strings.Contains(got, "[Big-one-1-2]\nRegionUUID = ") || !strings.Contains(got, "Location = 990,1011\nSizeX = 256\n") {
		t.Errorf("Regions.ini: %q", got)
	}
	for _, q := range []string{"size=300", "size=768", "size=256&format=png", "size=256&east=-1", "size=x"} {
		c.do("GET", at+"/regions.zip?"+q, nil, 400)
	}

	c.do("POST", at+"/split", `{"rev":7,"size":256,"name":"Big"}`, 409)
	m = c.json("POST", at+"/split", fmt.Sprintf(`{"rev":%d,"size":256,"name":"Big one"}`, m.Rev))
	if len(m.Parts) != 4 {
		t.Fatalf("%+v", m.Parts)
	}
	var now struct {
		Parts  []struct{ Name, State string }
		Unsent bool
	}
	json.Unmarshal(c.do("GET", at+"/parts", nil, 200).Body.Bytes(), &now)
	if now.Unsent || now.Parts[3].Name != "Big one-2-2" || now.Parts[3].State != "same" {
		t.Errorf("%+v", now)
	}
	c.do("PATCH", "/api/maps/"+m.Parts[0].Map, `{"name":"Harbour"}`, 200)
	c.do("PATCH", "/api/maps/"+m.Parts[1].Map, `{"name":"harbour"}`, 200)
	json.Unmarshal(c.do("GET", at+"/regions", nil, 200).Body.Bytes(), &list)
	if list[0].Name != "Harbour" || list[1].Name != "harbour-2" {
		t.Errorf("regions are called %s and %s", list[0].Name, list[1].Name)
	}
	var done struct {
		Map  mapView
		Sent int
	}
	m = c.json("POST", at+"/replace", fmt.Sprintf(`{"rev":%d,"source":{"process":{"map":%q,"kind":"heights","raise":2}}}`, m.Rev, m.ID))
	json.Unmarshal(c.do("POST", at+"/parts", fmt.Sprintf(`{"rev":%d,"do":"send"}`, m.Rev), 200).Body.Bytes(), &done)
	if done.Sent != 4 || done.Map.ID != m.ID {
		t.Errorf("%+v", done)
	}
	c.do("POST", at+"/parts", fmt.Sprintf(`{"rev":%d,"do":"take"}`, m.Rev), 200)
	c.do("POST", at+"/parts", fmt.Sprintf(`{"rev":%d,"do":"dance"}`, m.Rev), 400)
	c.do("POST", at+"/parts", fmt.Sprintf(`{"rev":%d,"do":"release"}`, m.Rev), 200)
	all4 := fmt.Sprintf(`{"name":"Again","water":20,"parts":[{"map":%q},{"map":%q,"x":256}]}`, m.Parts[0].Map, m.Parts[1].Map)
	if l := c.json("POST", "/api/landscapes", all4); l.Size != 512 || len(l.Parts) != 2 || !l.Areas.Protected {
		t.Errorf("%+v", l)
	}
	c.do("POST", "/api/landscapes", `{"name":"No","water":20,"parts":[{"map":"0000000000000000"}]}`, 400)
}

func TestChecksAndNeighbours(t *testing.T) {
	c := client{t, handler(t, "")}
	a := c.json("POST", "/api/maps", `{"name":"A","water":20,"source":`+hillsSource+`}`)
	b := c.json("POST", "/api/maps", `{"name":"B","water":20,"source":`+strings.Replace(hillsSource, `"seed":3`, `"seed":9`, 1)+`}`)
	var found struct {
		Findings []struct {
			Kind, Side string
			Count      int
		}
	}
	json.Unmarshal(c.do("GET", "/api/maps/"+a.ID+"/check", nil, 200).Body.Bytes(), &found)
	if len(found.Findings) == 0 || found.Findings[0].Kind != "edge" {
		t.Errorf("%+v", found)
	}
	source := `{"process":{"map":"` + a.ID + `","other":"` + b.ID + `","kind":"join","sides":"w","width":60}}`
	shown := floats(c.do("POST", "/api/preview", `{"source":`+source+`}`, 200).Body.Bytes())
	a = c.json("POST", "/api/maps/"+a.ID+"/replace", fmt.Sprintf(`{"rev":%d,"source":%s}`, a.Rev, source))
	next := c.heights(b.ID)
	for y := range 256 {
		if d := shown[y*256] - next[y*256+255]; max(d, -d) > 1e-3 {
			t.Fatalf("off by %v at %d", d, y)
		}
	}
	if !slices.Equal(shown, c.heights(a.ID)) || a.Layers[1].Name != "Matched to B" || a.Layers[1].Joins != "w" {
		t.Errorf("%+v", a.Layers)
	}
	c.do("POST", "/api/preview", `{"source":`+strings.Replace(source, b.ID, a.ID, 1)+`}`, 400)
	c.do("POST", "/api/preview", `{"source":`+strings.Replace(source, `"sides":"w"`, `"sides":"q"`, 1)+`}`, 400)
	c.do("POST", "/api/preview", `{"source":`+strings.Replace(source, b.ID, "0000000000000000", 1)+`}`, 400)
}
