package format

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// Model says how to turn a map into a 3D model.
type Model struct {
	Every   int     // metres from one point to the next
	Stretch float64 // how much taller than true to scale
	Water   float64
	Sea     bool // GLB: add the water. STL: fill the water in, level.

	// GLB: a picture to lay over the ground, as a JPEG.
	Picture []byte

	// STL: how wide to print it and how thick to make the base, in millimetres.
	Width, Base float64
}

// Check reports the first problem with m.
func (m Model) Check() error {
	switch {
	case m.Every < 1 || m.Every > 64:
		return errors.New("points can be 1 to 64 m apart")
	case !(m.Stretch > 0 && m.Stretch <= 20):
		return errors.New("heights can be stretched up to 20 times")
	case !(m.Width >= 10 && m.Width <= 5000):
		return errors.New("a print can be 10 to 5000 mm wide")
	case !(m.Base >= 0.2 && m.Base <= 500):
		return errors.New("the base can be 0.2 to 500 mm thick")
	}
	return nil
}

// places are the metres along a side where the model has points. The last is
// always the edge.
func (m Model) places(size int) []int {
	var p []int
	for i := 0; i < size-1; i += m.Every {
		p = append(p, i)
	}
	return append(p, size-1)
}

// WriteSTL saves a closed solid for 3D printing, in millimetres.
func (m Model) WriteSTL(out io.Writer, t *terrain.Map) error {
	w := bufio.NewWriterSize(out, 1<<18)
	at := m.places(t.W)
	n := len(at)
	scale := m.Width / float64(t.W-1)
	height := func(x, y int) float64 {
		h := float64(t.At(at[x], at[y]))
		if m.Sea {
			h = max(h, m.Water)
		}
		return h
	}
	low := math.Inf(1)
	for y := range n {
		for x := range n {
			low = min(low, height(x, y))
		}
	}
	type point [3]float64
	top := func(x, y int) point {
		return point{float64(at[x]) * scale, float64(at[y]) * scale, (height(x, y)-low)*scale*m.Stretch + m.Base}
	}
	under := func(p point) point { return point{p[0], p[1], 0} }
	var head [84]byte
	copy(head[:], "Terrain, in millimetres")
	cells := (n - 1) * (n - 1)
	binary.LittleEndian.PutUint32(head[80:], uint32(cells*2+4*(n-1)*3))
	w.Write(head[:])
	var err error
	face := func(a, b, c point) {
		var u, v point
		for i := range 3 {
			u[i], v[i] = b[i]-a[i], c[i]-a[i]
		}
		q := point{u[1]*v[2] - u[2]*v[1], u[2]*v[0] - u[0]*v[2], u[0]*v[1] - u[1]*v[0]}
		if l := math.Sqrt(q[0]*q[0] + q[1]*q[1] + q[2]*q[2]); l > 0 {
			for i := range q {
				q[i] /= l
			}
		}
		var b50 [50]byte
		for i, p := range [4]point{q, a, b, c} {
			for j := range 3 {
				binary.LittleEndian.PutUint32(b50[i*12+j*4:], math.Float32bits(float32(p[j])))
			}
		}
		_, err = w.Write(b50[:])
	}
	for y := range n - 1 {
		for x := range n - 1 {
			a, b, c, d := top(x, y), top(x+1, y), top(x+1, y+1), top(x, y+1)
			face(a, b, c)
			face(a, c, d)
		}
		if err != nil {
			return err
		}
	}
	// Walls all round, anticlockwise from above, and the underside.
	middle := point{m.Width / 2, m.Width / 2, 0}
	edge := func(a, b point) {
		face(under(a), under(b), b)
		face(under(a), b, a)
		face(under(b), under(a), middle)
	}
	for i := range n - 1 {
		edge(top(i, 0), top(i+1, 0))
		edge(top(n-1, i), top(n-1, i+1))
		edge(top(n-1-i, n-1), top(n-2-i, n-1))
		edge(top(0, n-1-i), top(0, n-2-i))
	}
	if err != nil {
		return err
	}
	return w.Flush()
}

// WriteGLB saves a model for Blender, game engines and web pages, in metres,
// with its middle at the origin.
func (m Model) WriteGLB(out io.Writer, t *terrain.Map) error {
	at := m.places(t.W)
	n := len(at)
	half := float32(t.W-1) / 2
	le := binary.LittleEndian
	low, high := float32(math.Inf(1)), float32(math.Inf(-1))
	for _, y := range at {
		for _, x := range at {
			h := t.At(x, y) * float32(m.Stretch)
			low, high = min(low, h), max(high, h)
		}
	}
	type object = map[string]any
	points, faces := n*n, (n-1)*(n-1)*6
	sizes := []int{points * 12, points * 12, points * 8, faces * 4, 4 * 12, 6 * 4, (len(m.Picture) + 3) &^ 3}
	views, start := []object{}, 0
	for i, size := range sizes {
		v := object{"buffer": 0, "byteOffset": start, "byteLength": size}
		if i == 6 {
			v["byteLength"] = len(m.Picture)
		} else {
			v["target"] = 34962
			if i == 3 || i == 5 {
				v["target"] = 34963
			}
		}
		views = append(views, v)
		start += size
	}
	water := float32(m.Water * m.Stretch)
	doc := object{
		"asset":  object{"version": "2.0"},
		"scene":  0,
		"scenes": []object{{"nodes": []int{0}}},
		"nodes":  []object{{"mesh": 0, "name": "Terrain"}},
		"meshes": []object{{"name": "Terrain", "primitives": []object{{
			"attributes": object{"POSITION": 0, "NORMAL": 1, "TEXCOORD_0": 2}, "indices": 3, "material": 0}}}},
		"materials": []object{{"name": "Ground", "pbrMetallicRoughness": object{
			"baseColorTexture": object{"index": 0}, "metallicFactor": 0, "roughnessFactor": 1}}},
		"textures": []object{{"source": 0, "sampler": 0}},
		"samplers": []object{{"wrapS": 33071, "wrapT": 33071, "minFilter": 9987, "magFilter": 9729}},
		"images":   []object{{"bufferView": 6, "mimeType": "image/jpeg"}},
		"buffers":  []object{{"byteLength": start}},
		"accessors": []object{
			{"bufferView": 0, "componentType": 5126, "count": points, "type": "VEC3", "min": []float32{-half, low, -half}, "max": []float32{half, high, half}},
			{"bufferView": 1, "componentType": 5126, "count": points, "type": "VEC3"},
			{"bufferView": 2, "componentType": 5126, "count": points, "type": "VEC2"},
			{"bufferView": 3, "componentType": 5125, "count": faces, "type": "SCALAR"},
			{"bufferView": 4, "componentType": 5126, "count": 4, "type": "VEC3", "min": []float32{-half, water, -half}, "max": []float32{half, water, half}},
			{"bufferView": 5, "componentType": 5125, "count": 6, "type": "SCALAR"},
		},
	}
	if m.Sea {
		doc["scenes"] = []object{{"nodes": []int{0, 1}}}
		doc["nodes"] = append(doc["nodes"].([]object), object{"mesh": 1, "name": "Water"})
		doc["meshes"] = append(doc["meshes"].([]object), object{"name": "Water", "primitives": []object{{"attributes": object{"POSITION": 4}, "indices": 5, "material": 1}}})
		doc["materials"] = append(doc["materials"].([]object), object{"name": "Water", "alphaMode": "BLEND", "doubleSided": true, "pbrMetallicRoughness": object{
			"baseColorFactor": []float64{0.03, 0.16, 0.27, 0.62}, "metallicFactor": 0, "roughnessFactor": 0.15}})
	}
	doc["bufferViews"] = views
	text, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	for len(text)%4 != 0 {
		text = append(text, ' ')
	}
	if int64(start)+int64(len(text))+28 > math.MaxUint32 {
		return errors.New("the model is too large; put its points further apart")
	}
	w := bufio.NewWriterSize(out, 1<<18)
	word := func(v uint32) { w.Write(le.AppendUint32(nil, v)) }
	w.WriteString("glTF")
	word(2)
	word(uint32(28 + len(text) + start))
	word(uint32(len(text)))
	w.WriteString("JSON")
	w.Write(text)
	word(uint32(start))
	w.WriteString("BIN\x00")
	b := make([]byte, 0, 12)
	numbers := func(v ...float32) error {
		b = b[:0]
		for _, f := range v {
			b = le.AppendUint32(b, math.Float32bits(f))
		}
		_, err := w.Write(b)
		return err
	}
	each := func(f func(x, y int) error) {
		for y := 0; y < n && err == nil; y++ {
			for x := range n {
				err = f(x, y)
			}
		}
	}
	h := func(x, y int) float32 { return t.At(at[x], at[y]) * float32(m.Stretch) }
	each(func(x, y int) error { return numbers(float32(at[x])-half, h(x, y), half-float32(at[y])) })
	each(func(x, y int) error {
		x0, x1, y0, y1 := max(0, x-1), min(n-1, x+1), max(0, y-1), min(n-1, y+1)
		dx := float64(h(x1, y)-h(x0, y)) / float64(at[x1]-at[x0])
		dy := float64(h(x, y1)-h(x, y0)) / float64(at[y1]-at[y0])
		l := 1 / math.Sqrt(dx*dx+dy*dy+1)
		return numbers(float32(-dx*l), float32(l), float32(dy*l))
	})
	// Pictures have a pixel for each metre, so a point is in the middle of one.
	uv := func(i int) float32 { return (float32(at[i]) + 0.5) / float32(t.W) }
	each(func(x, y int) error { return numbers(uv(x), 1-uv(y)) })
	for y := 0; y < n-1 && err == nil; y++ {
		for x := range n - 1 {
			a := uint32(y*n + x)
			for _, i := range [6]uint32{a, a + 1, a + uint32(n) + 1, a, a + uint32(n) + 1, a + uint32(n)} {
				word(i)
			}
		}
	}
	numbers(-half, water, half, half, water, half, half, water, -half, -half, water, -half)
	for _, i := range []uint32{0, 1, 2, 0, 2, 3} {
		word(i)
	}
	w.Write(m.Picture)
	w.Write(make([]byte, sizes[6]-len(m.Picture)))
	if err != nil {
		return err
	}
	return w.Flush()
}
