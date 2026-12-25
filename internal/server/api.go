package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/locodarwin/opensim-terrain/internal/account"
	"github.com/locodarwin/opensim-terrain/internal/format"
	"github.com/locodarwin/opensim-terrain/internal/opensim"
	"github.com/locodarwin/opensim-terrain/internal/store"
	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// calls are the web API. web/api.html documents the ones meant for scripts.
func (s *server) calls() map[string]func(w http.ResponseWriter, r *http.Request) error {
	return map[string]func(w http.ResponseWriter, r *http.Request) error{
		"GET /api/maps":                              s.listMaps,
		"POST /api/maps":                             s.createMap,
		"GET /api/maps/{id}":                         s.getMap,
		"PATCH /api/maps/{id}":                       s.setDetails,
		"DELETE /api/maps/{id}":                      s.deleteMap,
		"POST /api/maps/{id}/restore":                s.restoreMap,
		"POST /api/maps/{id}/duplicate":              s.duplicateMap,
		"GET /api/maps/{id}/heights":                 s.heights,
		"GET /api/maps/{id}/thumb.png":               s.thumb,
		"POST /api/maps/{id}/edit":                   s.edit,
		"POST /api/maps/{id}/undo":                   s.undo,
		"POST /api/maps/{id}/replace":                s.replace,
		"POST /api/maps/{id}/layers":                 s.changeLayers,
		"POST /api/maps/{id}/copy":                   s.copyGround,
		"POST /api/maps/{id}/snapshots":              s.snapshot,
		"DELETE /api/maps/{id}/snapshots/{snapshot}": s.deleteSnapshot,
		"GET /api/maps/{id}/download":                s.download,
		"GET /api/maps/{id}/loss":                    s.loss,
		"GET /api/maps/{id}/check":                   s.check,
		"GET /api/maps/{id}/regions":                 s.regions,
		"GET /api/maps/{id}/regions.zip":             s.regionsZIP,
		"POST /api/maps/{id}/split":                  s.split,
		"GET /api/maps/{id}/parts":                   s.parts,
		"POST /api/maps/{id}/parts":                  s.syncParts,
		"POST /api/landscapes":                       s.landscape,
		"GET /api/maps/{id}/picture":                 s.picture,
		"GET /api/maps/{id}/model":                   s.model,
		"GET /api/uploads/{id}/picture.jpg":          s.uploadPicture,
		"GET /api/maps/{id}/project":                 s.project,
		"POST /api/preview":                          s.preview,
		"POST /api/uploads":                          s.upload,
		"POST /api/uploads/{id}":                     s.readUpload,
		"DELETE /api/uploads/{id}":                   s.dropUpload,
		"GET /api/maps/{id}/areas/{kind}":            s.area,
		"PUT /api/maps/{id}/areas/{kind}":            s.setArea,
		"PUT /api/maps/{id}/textures/{n}":            s.setTexture,
		"GET /api/maps/{id}/textures/{file}":         s.texture,
		"GET /api/jobs/{name}":                       s.job,
		"GET /api/grid":                              s.grid,
		"POST /api/grid":                             s.addSim,
		"PUT /api/grid/{id}":                         s.setSim,
		"DELETE /api/grid/{id}":                      s.deleteSim,
		"POST /api/grid/{id}/test":                   s.testSim,
		"GET /api/grid/{id}/regions/{region}":        s.look,
		"POST /api/grid/{id}/regions/{region}/send":  s.sendToRegion,
		"POST /api/grid/{id}/regions/{region}/fetch": s.fetchRegion,
		"POST /api/grid/{id}/backups/{backup}":       s.putBack,
		"GET /api/session":                           s.session,
		"POST /api/session/password":                 s.setPassword,
		"POST /api/session/keys":                     s.addKey,
		"DELETE /api/session/keys/{key}":             s.removeKey,
		"GET /api/about":                             s.about,
		"GET /api/thumb.png":                         s.sample,
		"GET /api/presets":                           s.listPresets,
		"POST /api/presets":                          s.addPreset,
		"DELETE /api/presets/{id}":                   s.deletePreset,
		"GET /api/stamps":                            s.listStamps,
		"POST /api/stamps":                           s.addStamp,
		"GET /api/stamps/{id}":                       s.stamp,
		"DELETE /api/stamps/{id}":                    s.deleteStamp,
	}
}

func (s *server) routes(mux *http.ServeMux) {
	for pattern, h := range s.calls() {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := h(w, r); err != nil {
				fail(w, r, err)
			}
		})
	}
}

// badRequest is a problem with what was asked, in words for the person.
type badRequest string

func (e badRequest) Error() string { return string(e) }

func fail(w http.ResponseWriter, r *http.Request, err error) {
	code := http.StatusInternalServerError
	var bad store.BadError
	var worse badRequest
	var large *http.MaxBytesError
	switch {
	case r.Context().Err() != nil:
		return // the browser went away
	case errors.As(err, &bad), errors.As(err, &worse), errors.As(err, new(folderError)), errors.As(err, new(account.Problem)):
		code = http.StatusBadRequest
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrNoStamp), errors.Is(err, store.ErrNoPreset),
		errors.Is(err, store.ErrNoSim), errors.Is(err, store.ErrNoBackup):
		code = http.StatusNotFound
	case errors.As(err, new(opensim.Error)), errors.Is(err, opensim.ErrNoMethod):
		code = http.StatusBadGateway
	case errors.As(err, new(forbidden)):
		code = http.StatusForbidden
	case errors.As(err, new(tooSoon)):
		code = http.StatusTooManyRequests
	case errors.Is(err, store.ErrConflict):
		code = http.StatusConflict
	case errors.As(err, &large):
		code = http.StatusRequestEntityTooLarge
		err = fmt.Errorf("the file is too large; the most is %d MB", large.Limit>>20)
	default:
		log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
		err = errors.New("something went wrong on the server; its log says more")
	}
	http.Error(w, err.Error(), code)
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return badRequest("the request isn't valid: " + err.Error())
	}
	return nil
}

func sendJSON(w http.ResponseWriter, v any) error {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	return json.NewEncoder(w).Encode(v)
}

// mapView is what the browser is told about a map.
type mapView struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	Notes     string           `json:"notes"`
	Tags      []string         `json:"tags"`
	Size      int              `json:"size"`
	Water     float64          `json:"water"`
	Created   time.Time        `json:"created"`
	Updated   time.Time        `json:"updated"`
	Trashed   *time.Time       `json:"trashed,omitempty"`
	DaysLeft  int              `json:"daysLeft,omitempty"`
	Rev       int              `json:"rev"`
	Generated *terrain.Params  `json:"generated,omitempty"`
	Snapshots []store.Snapshot `json:"snapshots"`
	Areas     store.Areas      `json:"areas"`
	Views     []store.View     `json:"views"`
	Soil      *store.Soil      `json:"soil,omitempty"`
	Parts     []store.Part     `json:"parts,omitempty"` // the maps this one is a landscape of
	Layers    []layerView      `json:"layers"`          // from the bottom up
	Undo      string           `json:"undo"`            // what undoing would take back; empty for nothing
	Redo      string           `json:"redo"`
}

// layerView is what the browser is told about a layer.
type layerView struct {
	ID      string           `json:"id"`
	Kind    string           `json:"kind"`
	Name    string           `json:"name"`
	Hidden  bool             `json:"hidden,omitempty"`
	Partial bool             `json:"partial,omitempty"` // it was kept out of part of the map
	Joins   string           `json:"joins,omitempty"`   // the side that it matches to a neighbour
	Feature *terrain.Feature `json:"feature,omitempty"`
}

func view(m *store.Map) mapView {
	v := mapView{ID: m.ID, Name: m.Name, Notes: m.Notes, Tags: m.Tags, Size: m.Size, Water: m.Water,
		Created: m.Created, Updated: m.Updated, Trashed: m.Trashed, Rev: m.Rev, Generated: m.Generated, Snapshots: m.Snapshots, Areas: m.Areas, Views: m.Views, Soil: m.Soil, Parts: m.Parts}
	for _, l := range m.Layers {
		joins := ""
		if l.Kind == store.Process && l.Process.Kind == "join" && !l.Hidden {
			joins = l.Process.Sides
		}
		v.Layers = append(v.Layers, layerView{l.ID, l.Kind, l.Name, l.Hidden, l.Mask != "", joins, l.Feature})
	}
	if m.Done > 0 {
		v.Undo = m.History[m.Done-1].Label
	}
	if m.Done < len(m.History) {
		v.Redo = m.History[m.Done].Label
	}
	if m.Trashed != nil {
		left := store.TrashDays*24*time.Hour - time.Since(*m.Trashed)
		v.DaysLeft = max(1, int((left+12*time.Hour)/(24*time.Hour)))
	}
	return v
}

func sendMap(w http.ResponseWriter, m *store.Map, err error) error {
	if err != nil {
		return err
	}
	return sendJSON(w, view(m))
}

func (s *server) listMaps(w http.ResponseWriter, r *http.Request) error {
	maps, err := s.store.List()
	if err != nil {
		return err
	}
	views := make([]mapView, len(maps))
	for i, m := range maps {
		views[i] = view(m)
	}
	return sendJSON(w, views)
}

func (s *server) getMap(w http.ResponseWriter, r *http.Request) error {
	m, err := s.store.Get(r.PathValue("id"))
	return sendMap(w, m, err)
}

func (s *server) setDetails(w http.ResponseWriter, r *http.Request) error {
	var d store.Details
	if err := readJSON(w, r, &d); err != nil {
		return err
	}
	m, err := s.store.SetDetails(r.PathValue("id"), d)
	return sendMap(w, m, err)
}

func (s *server) deleteMap(w http.ResponseWriter, r *http.Request) error {
	if r.URL.Query().Has("forever") {
		if err := s.store.Delete(r.PathValue("id")); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	m, err := s.store.Trash(r.PathValue("id"))
	return sendMap(w, m, err)
}

func (s *server) restoreMap(w http.ResponseWriter, r *http.Request) error {
	m, err := s.store.Restore(r.PathValue("id"))
	return sendMap(w, m, err)
}

func (s *server) duplicateMap(w http.ResponseWriter, r *http.Request) error {
	m, err := s.store.Duplicate(r.PathValue("id"))
	return sendMap(w, m, err)
}

// source is where new terrain comes from: a generator, an uploaded file, a
// snapshot of the same map, or something done to a map as it is now.
type source struct {
	Generate *terrain.Params `json:"generate"`
	Upload   string          `json:"upload"`
	Fit      *format.Fit     `json:"fit"`
	Area     *format.Area    `json:"area"` // instead of fit, for a piece of the real world
	Snapshot string          `json:"snapshot"`
	Process  *process        `json:"process"`
	Resize   *resize         `json:"resize"`
	Into     *into           `json:"into"`
}

type process struct {
	Map   string `json:"map"`
	Other string `json:"other"` // the map to combine it with, or its neighbour
	Shift int    `json:"shift"` // how many metres further along the edge the neighbour starts
	terrain.Process
}

var processLabels = map[string]string{"rain": "Rain erosion", "rivers": "Rivers", "beaches": "Beaches", "terraces": "Terraces",
	"heights": "New heights", "smooth": "Smoothed", "roughen": "Roughened", "edges": "Lowered edges", "combine": "Combined", "fill": "Filled in"}

// resize puts the land on a map of another size, or slides it across this one.
type resize struct {
	Map     string  `json:"map"`
	Size    int     `json:"size"`
	Stretch bool    `json:"stretch"`
	East    float64 `json:"east"` // how far from the middle the land goes
	North   float64 `json:"north"`
	Pad     float64 `json:"pad"` // the height of new ground
}

func (z resize) placement() (terrain.Placement, float32, error) {
	if !(z.Pad >= terrain.MinHeight && z.Pad <= terrain.MaxHeight) {
		return terrain.Placement{}, 0, badRequest("the height of the new ground is out of range")
	}
	return terrain.Placement{Size: z.Size, Stretch: z.Stretch, East: z.East, North: z.North}, float32(z.Pad), nil
}

// into says to lay the terrain into a map instead of replacing all of it.
// Protected ground stays as it is.
type into struct {
	Map    string  `json:"map"`
	Within bool    `json:"within"` // only in the selected area
	Blend  float64 `json:"blend"`  // metres to fade in over
	Keep   bool    `json:"keep"`   // leave what is on top of the ground
}

type made struct {
	heights *terrain.Map
	params  *terrain.Params
	name    string // of the ground it makes
	label   string // of the undo step
	limited int
}

// make produces new terrain. The caller has entered.
func (s *server) make(ctx context.Context, src source, step int) (*made, error) {
	switch {
	case src.Generate != nil:
		p := *src.Generate
		p.Step = max(1, step)
		if err := p.Check(); err != nil {
			return nil, badRequest(err.Error())
		}
		m, err := terrain.Generate(ctx, p)
		return &made{heights: m, params: &p, name: strings.ToUpper(p.Kind[:1]) + p.Kind[1:], label: "Generate " + p.Kind}, err
	case src.Upload != "" && (src.Fit != nil || src.Area != nil):
		up := s.uploads.get(src.Upload)
		if up == nil {
			return nil, badRequest("the uploaded file is gone; upload it again")
		}
		g := up.decoded()
		if g == nil {
			return nil, badRequest("the uploaded file hasn't been read")
		}
		if (g.Elevation != nil) != (src.Area != nil) {
			return nil, badRequest("the request doesn't say how to use this kind of file")
		}
		if src.Area != nil {
			m, limited, err := s.uploads.area(ctx, up, g, *src.Area, max(1, step))
			return &made{heights: m, name: up.name, label: "Import " + up.name, limited: limited}, err
		}
		if err := src.Fit.Check(); err != nil {
			return nil, badRequest(err.Error())
		}
		m, limited, err := g.Fit(ctx, *src.Fit)
		return &made{heights: m, name: up.name, label: "Import " + up.name, limited: limited}, err
	}
	return nil, badRequest("the request doesn't say what terrain to use")
}

// put finds out how a source changes a map. The change gives its undo step a
// name. t is the terrain, if it had to be made.
func (s *server) put(ctx context.Context, src source, step int) (change func(*store.Stack) (string, error), t *made, err error) {
	in := into{}
	if src.Into != nil {
		in = *src.Into
	}
	if !(in.Blend >= 0 && in.Blend <= terrain.MaxSize) {
		return nil, nil, badRequest("the width of the blend is out of range")
	}
	switch {
	case src.Snapshot != "":
		return func(l *store.Stack) (string, error) {
			name, err := l.Snapshot(src.Snapshot)
			return "Restore " + name, err
		}, nil, nil
	case src.Resize != nil:
		p, pad, err := src.Resize.placement()
		return func(l *store.Stack) (string, error) { return "moving the land", l.Place(p, pad) }, nil, err
	case src.Process != nil && (src.Process.Kind == "combine" || src.Process.Kind == "join"):
		// Read before the first map is locked, or two of these could wait for
		// each other.
		other, with, err := s.store.Heights(src.Process.Other, "")
		if errors.Is(err, store.ErrNotFound) {
			err = badRequest("choose the other map")
		}
		if err != nil {
			return nil, nil, err
		}
		if src.Process.Kind == "join" {
			return func(l *store.Stack) (string, error) {
				return "matching a neighbour", l.Join(src.Process.Process, other, with, src.Process.Shift, in.Within, in.Blend)
			}, nil, nil
		}
		return func(l *store.Stack) (string, error) {
			return "combining two maps", l.Combine(src.Process.Process, other, with, in.Within, in.Blend)
		}, nil, nil
	case src.Process != nil:
		name := processLabels[src.Process.Kind]
		return func(l *store.Stack) (string, error) {
			return name, l.Process(src.Process.Process, name, in.Within, in.Blend)
		}, nil, nil
	}
	if t, err = s.make(ctx, src, step); err != nil {
		return nil, nil, err
	}
	return func(l *store.Stack) (string, error) {
		if in.Within {
			return t.label, l.Lay(t.heights, t.name, in.Blend)
		}
		return t.label, l.Replace(t.heights, t.name, t.params, in.Blend, in.Keep)
	}, t, nil
}

func (s *server) createMap(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name   string  `json:"name"`
		Water  float64 `json:"water"`
		Source source  `json:"source"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	if !(body.Water >= 0 && body.Water <= terrain.MaxHeight) {
		return badRequest("the water level is out of range")
	}
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	if z := body.Source.Resize; z != nil {
		p, pad, err := z.placement()
		if err != nil {
			return err
		}
		m, err := s.store.Resize(context.WithoutCancel(r.Context()), z.Map, body.Name, body.Water, p, pad)
		return sendMap(w, m, err)
	}
	if body.Source.Process != nil || body.Source.Into != nil {
		// A copy of a map with something done to it.
		return s.createFrom(w, r, body.Name, body.Water, body.Source)
	}
	t, err := s.make(r.Context(), body.Source, 1)
	if err != nil {
		return err
	}
	m, err := s.store.Create(body.Name, t.heights, body.Water, t.params)
	return sendMap(w, m, err)
}

func (s *server) createFrom(w http.ResponseWriter, r *http.Request, name string, water float64, src source) error {
	change, _, err := s.put(r.Context(), src, 1)
	if err != nil {
		return err
	}
	m, err := s.store.CreateFrom(context.WithoutCancel(r.Context()), src.mapID(), name, water, func(t *store.Stack) error {
		_, err := change(t)
		return err
	})
	return sendMap(w, m, err)
}

// mapID is the map a source changes, if any.
func (src source) mapID() string {
	if src.Process != nil {
		return src.Process.Map
	}
	if src.Resize != nil {
		return src.Resize.Map
	}
	if src.Into != nil {
		return src.Into.Map
	}
	return ""
}

func (s *server) replace(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Rev    int    `json:"rev"`
		Source source `json:"source"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	change, _, err := s.put(r.Context(), body.Source, 1)
	if err != nil {
		return err
	}
	m, _, err := s.store.Restack(context.WithoutCancel(r.Context()), r.PathValue("id"), body.Rev, change)
	return sendMap(w, m, err)
}

// preview sends the terrain a source would make, as .r32.
func (s *server) preview(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Step   int    `json:"step"`
		Source source `json:"source"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	ctx, end := s.jobs.follow(r)
	defer end()
	id := body.Source.mapID()
	if id == "" {
		t, err := s.make(ctx, body.Source, body.Step)
		if err != nil {
			return err
		}
		w.Header().Set("X-Limited", strconv.Itoa(t.limited))
		return sendHeights(w, r, t.heights)
	}
	step := max(1, body.Step)
	if step > 16 || step&(step-1) != 0 {
		return badRequest("step must be 1, 2, 4, 8 or 16")
	}
	if z := body.Source.Resize; z != nil {
		p, pad, err := z.placement()
		if err != nil {
			return err
		}
		h, err := s.store.Resized(ctx, z.Map, p, pad)
		if err != nil {
			return err
		}
		return sendHeights(w, r, h.Every(step))
	}
	change, t, err := s.put(ctx, body.Source, step)
	if err != nil {
		return err
	}
	h, _, err := s.store.Try(ctx, id, step, func(l *store.Stack) error { _, err := change(l); return err })
	if err != nil {
		return err
	}
	if t != nil {
		w.Header().Set("X-Limited", strconv.Itoa(t.limited))
	}
	return sendHeights(w, r, h)
}

func sendHeights(w http.ResponseWriter, r *http.Request, m *terrain.Map) error {
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Length", strconv.Itoa(len(m.Heights)*4))
	h.Set("Cache-Control", "no-store")
	m.WriteR32(w) // an error means the browser went away
	return nil
}

func (s *server) heights(w http.ResponseWriter, r *http.Request) error {
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	// Read it all before sending, so a slow connection doesn't hold up edits.
	m, heights, err := s.store.Heights(r.PathValue("id"), r.URL.Query().Get("snapshot"))
	if err != nil {
		return err
	}
	w.Header().Set("X-Rev", strconv.Itoa(m.Rev))
	return sendHeights(w, r, heights)
}

func (s *server) thumb(w http.ResponseWriter, r *http.Request) error {
	var b bytes.Buffer
	err := s.store.ViewHeights(r.PathValue("id"), "", func(m *store.Map, f *os.File) error {
		img, err := mapThumbnail(f, m.Size, m.Water)
		if err != nil {
			return err
		}
		return png.Encode(&b, img)
	})
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/png")
	// The address has the revision in it, so a picture never goes stale.
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Write(b.Bytes())
	return nil
}

func revision(r *http.Request) (int, error) {
	rev, err := strconv.Atoi(r.URL.Query().Get("rev"))
	if err != nil {
		return 0, badRequest("the request doesn't say which revision it is for")
	}
	return rev, nil
}

// edit applies the tiles that a brush stroke changed.
func (s *server) edit(w http.ResponseWriter, r *http.Request) error {
	rev, err := revision(r)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	m, err := s.store.Get(id)
	if err != nil {
		return err
	}
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	most := int64(m.Size)*int64(m.Size)*4 + 1<<20
	p, err := store.ReadPatch(http.MaxBytesReader(w, r.Body, most), m.Size)
	if err != nil {
		return err
	}
	label := store.CleanName(r.URL.Query().Get("label"))
	m, err = s.store.Edit(id, rev, label, p)
	return sendMap(w, m, err)
}

// undo takes back a step, or puts one back.
func (s *server) undo(w http.ResponseWriter, r *http.Request) error {
	rev, err := revision(r)
	if err != nil {
		return err
	}
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	m, p, err := s.store.Undo(r.PathValue("id"), rev, r.URL.Query().Has("redo"))
	if err != nil {
		return err
	}
	return sendPatch(w, view(m), p)
}

// sendPatch sends the length of some details, the details as JSON, then the
// tiles that changed.
func sendPatch(w http.ResponseWriter, about any, p *store.Patch) error {
	details, err := json.Marshal(about)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(4+len(details)+p.Len()))
	w.Write(binary.LittleEndian.AppendUint32(nil, uint32(len(details))))
	w.Write(details)
	p.Write(w)
	return nil
}

func (s *server) snapshot(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	m, err := s.store.Snapshot(r.PathValue("id"), body.Name)
	return sendMap(w, m, err)
}

func (s *server) deleteSnapshot(w http.ResponseWriter, r *http.Request) error {
	m, err := s.store.DeleteSnapshot(r.PathValue("id"), r.PathValue("snapshot"))
	return sendMap(w, m, err)
}

// fileName makes a name that OpenSim's console and every file system can take:
// the console splits commands at spaces.
func fileName(name string) string {
	name = strings.Map(func(c rune) rune {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_', c == '.':
			return c
		case c == ' ':
			return '-'
		}
		return -1
	}, name)
	name = strings.TrimLeft(name, ".-")
	if len(name) > 80 {
		name = name[:80]
	}
	if name == "" {
		return "terrain"
	}
	return name
}

func attach(w http.ResponseWriter, name string) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
}

func (s *server) output(r *http.Request) (format.Output, *store.Map, *terrain.Map, error) {
	o, ok := format.Outputs[r.URL.Query().Get("format")]
	if !ok {
		return o, nil, nil, badRequest("unknown kind of file")
	}
	m, heights, err := s.store.Heights(r.PathValue("id"), "")
	return o, m, heights, err
}

func (s *server) download(w http.ResponseWriter, r *http.Request) error {
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	o, m, heights, err := s.output(r)
	if err != nil {
		return err
	}
	name := r.URL.Query().Get("name")
	if name == "" {
		name = m.Name
	}
	attach(w, fileName(name)+o.Suffix(heights)+o.Ext)
	o.Write(w, heights) // an error means the browser went away
	return nil
}

func (s *server) loss(w http.ResponseWriter, r *http.Request) error {
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	o, _, heights, err := s.output(r)
	if err != nil {
		return err
	}
	return sendJSON(w, struct {
		format.Loss
		OpenSim bool   `json:"openSim"`
		Suffix  string `json:"suffix"`
		Ext     string `json:"ext"`
	}{o.Loss(heights), o.OpenSim, o.Suffix(heights), o.Ext})
}

func (s *server) project(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	m, err := s.store.Get(id)
	if err != nil {
		return err
	}
	// Write it to disk first, so a slow connection doesn't hold up edits.
	f, err := os.CreateTemp(s.store.TempDir(), "project-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err := s.store.Export(id, f); err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	attach(w, fileName(m.Name)+".terrain.zip")
	io.Copy(w, f)
	return nil
}

// uploadView describes an uploaded file. Problem says why it can't be used
// yet, if a person can put that right.
type uploadView struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Kinds   []string `json:"kinds"`
	W       int      `json:"w"`
	H       int      `json:"h"`
	Metres  bool     `json:"metres"`
	Low     float64  `json:"low"`
	High    float64  `json:"high"`
	Size    int      `json:"size"`
	Note    string   `json:"note"`
	Problem string   `json:"problem"`
	Parts   []string `json:"parts,omitempty"` // the regions of an archive
	Part    int      `json:"part"`
	Water   float64  `json:"water,omitempty"`
	World   *world   `json:"world,omitempty"` // set for a piece of the real world
	Map     *mapView `json:"map,omitempty"`   // set if the file was a project, which is already added
}

// world describes measured heights of the real world. Distances are in metres.
type world struct {
	East  float64 `json:"east"` // from one sample to the next
	North float64 `json:"north"`
	Wide  float64 `json:"wide"` // all of it
	High  float64 `json:"high"`
	Most  float64 `json:"most"`  // the largest square in it
	Void  float64 `json:"void"`  // the share without data
	Place string  `json:"place"` // where it is
	// A good place to start, in metres from the south-west.
	MiddleEast  float64 `json:"middleEast"`
	MiddleNorth float64 `json:"middleNorth"`
}

// upload takes a file as the request's body.
func (s *server) upload(w http.ResponseWriter, r *http.Request) error {
	name := path.Base(strings.ReplaceAll(r.URL.Query().Get("name"), `\`, "/"))
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	most := int64(maxUpload)
	if strings.EqualFold(path.Ext(name), ".oar") {
		most = maxArchive // only the terrain is kept
	}
	up, err := s.uploads.add(store.CleanName(name), http.MaxBytesReader(w, r.Body, most))
	if err != nil {
		return err
	}
	if strings.EqualFold(path.Ext(up.name), ".zip") {
		defer s.uploads.remove(up.id)
		f, err := os.Open(s.uploads.path(up.id))
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return err
		}
		m, err := s.store.Import(f, info.Size())
		if err != nil {
			return err
		}
		v := view(m)
		return sendJSON(w, uploadView{Map: &v})
	}
	return s.describeUpload(w, up, format.How{})
}

// readUpload reads an uploaded file again, as the person says.
func (s *server) readUpload(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Kind  string `json:"kind"`
		Width int    `json:"width"`
		Part  int    `json:"part"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	up := s.uploads.get(r.PathValue("id"))
	if up == nil {
		return badRequest("the uploaded file is gone; upload it again")
	}
	if body.Width < 0 || body.Width > 1<<16 {
		return badRequest("the width isn't usable")
	}
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	return s.describeUpload(w, up, format.How{Kind: body.Kind, Width: body.Width, Part: body.Part})
}

func (s *server) describeUpload(w http.ResponseWriter, up *upload, how format.How) error {
	g, err := s.uploads.decode(up, how)
	if err != nil {
		if ext := strings.ToLower(path.Ext(up.name)); ext == ".raw" || ext == ".r16" {
			return sendJSON(w, uploadView{ID: up.id, Name: up.name, Problem: err.Error(), Kind: how.Kind, W: how.Width,
				Kinds: []string{format.LLRaw, format.Raw16, format.Raw16BE, format.R32, format.Raw8}})
		}
		s.uploads.remove(up.id)
		return badRequest(err.Error())
	}
	v := uploadView{ID: up.id, Name: up.name, Kind: g.Kind, Kinds: g.Kinds, W: g.W, H: g.H,
		Metres: g.Metres, Low: g.Low, High: g.High, Size: g.Suggest(), Note: g.Note, Parts: g.Parts, Part: how.Part, Water: g.Water}
	if e := g.Elevation; e != nil {
		v.W, v.H, v.Low, v.High, v.Size = e.W, e.H, e.Low, e.High, 1024
		v.World = &world{e.East, e.North, e.East * float64(e.W), e.North * float64(e.H), e.Most(), e.Void, e.Place,
			e.MiddleEast * e.East * float64(e.W), e.MiddleNorth * e.North * float64(e.H)}
	}
	return sendJSON(w, v)
}

func (s *server) dropUpload(w http.ResponseWriter, r *http.Request) error {
	s.uploads.remove(r.PathValue("id"))
	w.WriteHeader(http.StatusNoContent)
	return nil
}
