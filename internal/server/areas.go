package server

import (
	"io"
	"net/http"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// area sends the places that are selected or protected, as one bit for each
// metre. It is empty if there are none.
func (s *server) area(w http.ResponseWriter, r *http.Request) error {
	a, err := s.store.Area(r.PathValue("id"), r.PathValue("kind"))
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(a)
	return nil
}

func (s *server) setArea(w http.ResponseWriter, r *http.Request) error {
	a, err := io.ReadAll(http.MaxBytesReader(w, r.Body, int64(terrain.AreaBytes(terrain.MaxSize))))
	if err != nil {
		return err
	}
	m, err := s.store.SetArea(r.PathValue("id"), r.PathValue("kind"), a)
	return sendMap(w, m, err)
}
