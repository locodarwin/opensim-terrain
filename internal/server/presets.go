package server

import (
	"image/png"
	"net/http"
	"strconv"

	"github.com/locodarwin/opensim-terrain/internal/store"
	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

func (s *server) listPresets(w http.ResponseWriter, r *http.Request) error {
	all, err := s.store.Presets()
	if err != nil {
		return err
	}
	return sendJSON(w, all)
}

func (s *server) addPreset(w http.ResponseWriter, r *http.Request) error {
	var p store.Preset
	if err := readJSON(w, r, &p); err != nil {
		return err
	}
	saved, err := s.store.AddPreset(p)
	if err != nil {
		return err
	}
	return sendJSON(w, saved)
}

func (s *server) deletePreset(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.DeletePreset(r.PathValue("id")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// sample draws a small picture of what a generator would make.
func (s *server) sample(w http.ResponseWriter, r *http.Request) error {
	p, err := parseParams(r.URL.Query())
	if err != nil {
		return badRequest(err.Error())
	}
	water, err := strconv.ParseFloat(r.URL.Query().Get("water"), 64)
	if err != nil {
		return badRequest("water is not a valid number")
	}
	for p.Step = 1; p.Size/p.Step > thumbSize; p.Step *= 2 {
	}
	if err := p.Check(); err != nil {
		return badRequest(err.Error())
	}
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	m, err := terrain.Generate(r.Context(), p)
	if err != nil {
		return err
	}
	n := m.W + 1
	h := make([]float64, n*n)
	for i := range h {
		h[i] = float64(m.At(min(i%n, m.W-1), min(i/n, m.W-1)))
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-cache")
	return png.Encode(w, thumbnail(h, m.W, float64(p.Step), water))
}
