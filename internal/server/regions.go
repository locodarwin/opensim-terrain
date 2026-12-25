package server

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/locodarwin/opensim-terrain/internal/format"
	"github.com/locodarwin/opensim-terrain/internal/store"
	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// check looks for what may be wrong with a map before it goes to a region.
func (s *server) check(w http.ResponseWriter, r *http.Request) error {
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	m, h, err := s.store.Heights(r.PathValue("id"), "")
	if err != nil {
		return err
	}
	found, err := h.Survey(r.Context(), m.Water)
	if err != nil {
		return err
	}
	return sendJSON(w, struct {
		Rev      int               `json:"rev"`
		Findings []terrain.Finding `json:"findings"`
	}{m.Rev, found})
}

// ---- Several regions from one map

// region is one of the regions a map divides into.
type region struct {
	Name     string   `json:"name"`
	X        int      `json:"x"` // metres from the map's south-west corner
	Y        int      `json:"y"`
	Size     int      `json:"size"`
	Location [2]int   `json:"location"` // on the grid, in units of 256 m
	File     string   `json:"file"`
	Commands []string `json:"commands"`
}

// squareName tells regions of one map apart by column and row, from the
// south-west.
func squareName(name string, p store.Part) string {
	return fmt.Sprintf("%s-%d-%d", name, p.X/p.Size+1, p.Y/p.Size+1)
}

// regionsOf says how a map divides into regions, as the request asks.
func (s *server) regionsOf(r *http.Request, m *store.Map) ([]region, format.Output, error) {
	q := r.URL.Query()
	number := func(name string, usual, high int) (int, error) {
		if q.Get(name) == "" {
			return usual, nil
		}
		n, err := strconv.Atoi(q.Get(name))
		if err != nil || n < 0 || n > high {
			return 0, badRequest("the " + name + " of the regions is out of range")
		}
		return n, nil
	}
	o, ok := format.Outputs[q.Get("format")]
	if q.Get("format") == "" {
		o, ok = format.Outputs["r32"], true
	}
	if !ok || !o.OpenSim {
		return nil, o, badRequest("a region can't load that kind of file")
	}
	size, err := number("size", terrain.SizeStep, terrain.MaxSize)
	if err != nil {
		return nil, o, err
	}
	east, err := number("east", 1000, 1<<20)
	if err != nil {
		return nil, o, err
	}
	north, err := number("north", 1000, 1<<20)
	if err != nil {
		return nil, o, err
	}
	parts, err := m.Squares(size)
	if err != nil {
		return nil, o, err
	}
	names := map[string]string{}
	if len(m.Parts) > 0 {
		states, err := s.store.PartStates(m)
		if err != nil {
			return nil, o, err
		}
		for _, p := range states {
			names[p.Map] = p.Name
		}
	}
	base := q.Get("name")
	if base == "" {
		base = m.Name
	}
	base = fileName(base)
	out, used := make([]region, len(parts)), map[string]bool{}
	for i, p := range parts {
		name := squareName(base, p)
		if own := names[p.Map]; own != "" {
			name = fileName(own)
			for n := 2; used[strings.ToLower(name)]; n++ {
				name = fmt.Sprintf("%s-%d", fileName(own), n)
			}
		}
		used[strings.ToLower(name)] = true
		file := name + o.Ext
		out[i] = region{name, p.X, p.Y, p.Size, [2]int{east + p.X/terrain.SizeStep, north + p.Y/terrain.SizeStep}, file,
			[]string{"change region " + name, "terrain load " + file}}
	}
	return out, o, nil
}

// regions lists the regions a map divides into, with their load commands.
func (s *server) regions(w http.ResponseWriter, r *http.Request) error {
	m, err := s.store.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	list, _, err := s.regionsOf(r, m)
	if err != nil {
		return err
	}
	return sendJSON(w, list)
}

func uuid() string {
	var b [16]byte
	rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// regionsZIP sends a terrain file for each region, with the commands that load
// them and a start on Regions.ini.
func (s *server) regionsZIP(w http.ResponseWriter, r *http.Request) error {
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	m, h, err := s.store.Heights(r.PathValue("id"), "")
	if err != nil {
		return err
	}
	list, o, err := s.regionsOf(r, m)
	if err != nil {
		return err
	}
	name := r.URL.Query().Get("name")
	if name == "" {
		name = m.Name
	}
	attach(w, fileName(name)+"-regions.zip")
	z := zip.NewWriter(w)
	defer z.Close()
	var commands, ini strings.Builder
	ini.WriteString("; A start for new regions. Check the ports and addresses before using it.\n; Regions that already exist keep their own RegionUUID.\n")
	for i, g := range list {
		f, err := z.Create(g.File)
		if err != nil {
			return nil // the browser went away
		}
		if o.Write(f, h.Part(g.X, g.Y, g.Size, g.Size)) != nil {
			return nil
		}
		for _, c := range g.Commands {
			commands.WriteString(c + "\n")
		}
		fmt.Fprintf(&ini, "\n[%s]\nRegionUUID = %s\nLocation = %d,%d\nSizeX = %d\nSizeY = %d\nInternalAddress = 0.0.0.0\nInternalPort = %d\nExternalHostName = SYSTEMIP\n",
			g.Name, uuid(), g.Location[0], g.Location[1], g.Size, g.Size, 9000+i)
	}
	for _, t := range [][2]string{{"load-commands.txt", commands.String()}, {"Regions.ini", ini.String()}} {
		if f, err := z.Create(t[0]); err == nil {
			io.WriteString(f, t[1])
		}
	}
	return nil
}

// ---- Regions edited together

// landscape puts maps side by side as one new map.
func (s *server) landscape(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name  string  `json:"name"`
		Water float64 `json:"water"`
		Parts []struct {
			Map string `json:"map"`
			X   int    `json:"x"`
			Y   int    `json:"y"`
		} `json:"parts"`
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
	parts := make([]store.Part, len(body.Parts))
	for i, p := range body.Parts {
		parts[i] = store.Part{Map: p.Map, X: p.X, Y: p.Y}
	}
	m, err := s.store.Landscape(body.Name, body.Water, parts)
	if errors.Is(err, store.ErrNotFound) {
		err = badRequest("one of those maps is gone")
	}
	return sendMap(w, m, err)
}

// split makes a map for each region of a large one.
func (s *server) split(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Rev  int    `json:"rev"`
		Size int    `json:"size"`
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	m, err := s.store.Split(r.PathValue("id"), body.Rev, body.Size, func(p store.Part) string { return squareName(store.CleanName(body.Name), p) })
	return sendMap(w, m, err)
}

// parts says how a landscape's regions stand to it.
func (s *server) parts(w http.ResponseWriter, r *http.Request) error {
	m, err := s.store.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	states, err := s.store.PartStates(m)
	if err != nil {
		return err
	}
	return sendJSON(w, struct {
		Parts  []store.PartState `json:"parts"`
		Unsent bool              `json:"unsent"` // the landscape was changed since they were last the same
	}{states, len(m.Parts) > 0 && m.Synced != m.Rev})
}

// syncParts sends a landscape's changes to its regions, takes theirs in, or
// lets them go.
func (s *server) syncParts(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Rev   int    `json:"rev"`
		Do    string `json:"do"`    // send, take or release
		Force bool   `json:"force"` // send: replace what was changed in a region by itself
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	id := r.PathValue("id")
	var answer struct {
		Map  mapView `json:"map"`
		Sent int     `json:"sent"` // how many regions are different now
	}
	var m *store.Map
	var err error
	switch body.Do {
	case "send":
		m, answer.Sent, err = s.store.SendParts(context.WithoutCancel(r.Context()), id, body.Rev, body.Force)
	case "take":
		m, err = s.store.TakeParts(id, body.Rev)
	case "release":
		m, err = s.store.Release(id)
	default:
		err = badRequest("the request doesn't say what to do with the regions")
	}
	if err != nil {
		return err
	}
	answer.Map = view(m)
	return sendJSON(w, answer)
}
