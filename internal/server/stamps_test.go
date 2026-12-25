package server

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"

	"github.com/locodarwin/opensim-terrain/internal/store"
)

func TestStamps(t *testing.T) {
	c := client{t, handler(t, "")}
	add := func(query string, data []byte) (st store.Stamp) {
		t.Helper()
		if err := json.Unmarshal(c.do("POST", "/api/stamps?"+query, data, 200).Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	list := func() (all []store.Stamp) {
		t.Helper()
		json.Unmarshal(c.do("GET", "/api/stamps", nil, 200).Body.Bytes(), &all)
		return all
	}

	// A piece of a map: level ground at 50 with a 12 m bump north-east of the middle.
	const n = 65
	var b []byte
	for i := range n * n {
		h := float32(50)
		if i%n > 40 && i%n < 50 && i/n > 45 && i/n < 55 {
			h = 62
		}
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(h))
	}
	ground := add("file=ground.r32&name=My+bump", b)
	if ground.Name != "My bump" || ground.Side != n || math.Abs(ground.Height-12) > 1e-6 {
		t.Errorf("%+v", ground)
	}
	v := floats(c.do("GET", "/api/stamps/"+ground.ID, nil, 200).Body.Bytes())
	if len(v) != n*n || v[0] != 0 || v[50*n+45] != 1 || v[45*n+50] != 0 {
		t.Errorf("wrong values: %v %v %v", v[0], v[50*n+45], v[45*n+50])
	}

	// A wide picture, white along its top edge: that has to end up north.
	img := image.NewGray(image.Rect(0, 0, 40, 20))
	for x := range 40 {
		img.SetGray(x, 0, color.Gray{255})
	}
	var p bytes.Buffer
	png.Encode(&p, img)
	picture := add("file=ridge.png", p.Bytes())
	v = floats(c.do("GET", "/api/stamps/"+picture.ID, nil, 200).Body.Bytes())
	if picture.Name != "ridge" || picture.Side != 40 || v[29*40+20] != 1 || v[10*40+20] != 0 || v[35*40+20] != 0 {
		t.Errorf("%+v %v", picture, v[29*40+20])
	}

	if all := list(); len(all) != 2 || all[0].ID != ground.ID {
		t.Errorf("%+v", all)
	}
	c.do("DELETE", "/api/stamps/"+ground.ID, nil, 204)
	c.do("DELETE", "/api/stamps/"+ground.ID, nil, 404)
	c.do("GET", "/api/stamps/"+ground.ID, nil, 404)
	c.do("GET", "/api/stamps/..%2f..%2fmaps", nil, 404)
	if all := list(); len(all) != 1 {
		t.Errorf("%+v", all)
	}
	c.do("POST", "/api/stamps?file=flat.r32", make([]byte, 64), 400)
	c.do("POST", "/api/stamps?file=notes.txt", "hello", 400)
}
