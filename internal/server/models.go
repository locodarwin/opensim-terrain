package server

import (
	"bytes"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/url"
	"strconv"

	"github.com/locodarwin/opensim-terrain/internal/format"
	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// numbers reads settings from an address, remembering the first problem.
type numbers struct {
	url.Values
	err error
}

func (q *numbers) get(name string, usual float64) float64 {
	if !q.Has(name) {
		return usual
	}
	v, err := strconv.ParseFloat(q.Get(name), 64)
	if (err != nil || v != v) && q.err == nil {
		q.err = badRequest(name + " isn't a usable number")
	}
	return v
}

// picture draws a map from above, north at the top, for a region's map tile.
func (s *server) picture(w http.ResponseWriter, r *http.Request) error {
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	m, heights, err := s.store.Heights(r.PathValue("id"), "")
	if err != nil {
		return err
	}
	q := numbers{Values: r.URL.Query()}
	side := int(q.get("side", float64(m.Size)))
	if q.err != nil {
		return q.err
	}
	if side < 64 || side > terrain.MaxSize {
		return badRequest("a picture can be 64 to 4096 pixels wide")
	}
	img := mapPicture(heights, side, m.Water, true)
	name, ext := q.Get("name"), ".png"
	if name == "" {
		name = m.Name + "-map"
	}
	if q.Get("format") == "jpg" {
		ext = ".jpg"
	}
	attach(w, fileName(name)+ext)
	if ext == ".jpg" {
		jpeg.Encode(w, img, &jpeg.Options{Quality: 92}) // an error means the browser went away
		return nil
	}
	(&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(w, img)
	return nil
}

// model sends a map as a 3D model.
func (s *server) model(w http.ResponseWriter, r *http.Request) error {
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	m, heights, err := s.store.Heights(r.PathValue("id"), "")
	if err != nil {
		return err
	}
	q := numbers{Values: r.URL.Query()}
	spec := format.Model{Every: int(q.get("every", float64(max(1, m.Size/1024)))), Stretch: q.get("stretch", 1),
		Water: m.Water, Sea: q.Get("sea") != "", Width: q.get("width", 200), Base: q.get("base", 3)}
	if q.err != nil {
		return q.err
	}
	if err := spec.Check(); err != nil {
		return badRequest(err.Error())
	}
	kind := q.Get("format")
	if kind != "glb" && kind != "stl" {
		return badRequest("unknown kind of model")
	}
	name := q.Get("name")
	if name == "" {
		name = m.Name
	}
	attach(w, fileName(name)+"."+kind)
	if kind == "stl" {
		spec.WriteSTL(w, heights) // an error means the browser went away
		return nil
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, mapPicture(heights, min(m.Size, 2048), m.Water, false), &jpeg.Options{Quality: 90}); err != nil {
		return err
	}
	spec.Picture = b.Bytes()
	spec.WriteGLB(w, heights)
	return nil
}

// uploadPicture draws an uploaded piece of the world, to choose an area from.
func (s *server) uploadPicture(w http.ResponseWriter, r *http.Request) error {
	up := s.uploads.get(r.PathValue("id"))
	if up == nil {
		return badRequest("the uploaded file is gone; upload it again")
	}
	g := up.decoded()
	if g == nil || g.Elevation == nil {
		return badRequest("this file isn't a piece of the world")
	}
	e := g.Elevation
	ow, oh := e.OverviewW, e.OverviewH
	img := relief(ow, oh, e.East*float64(e.W)/float64(ow), e.North*float64(e.H)/float64(oh), 0.01, e.High, true,
		func(x, y int) float64 { return float64(e.Overview[min(y, oh-1)*ow+min(x, ow-1)]) })
	for i, empty := range e.Empty { // hatched where there is no data
		if empty {
			c := color.RGBA{70, 70, 74, 255}
			if (i%ow+i/ow)%12 < 6 {
				c = color.RGBA{96, 96, 100, 255}
			}
			img.SetRGBA(i%ow, oh-1-i/ow, c)
		}
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	jpeg.Encode(w, img, &jpeg.Options{Quality: 88})
	return nil
}
