package server

import (
	"io"
	"net/http"
	"strconv"

	"github.com/locodarwin/opensim-terrain/internal/store"
)

// setTexture takes an image as the request's body, for one of the four ground
// textures. An empty one puts the usual texture back.
func (s *server) setTexture(w http.ResponseWriter, r *http.Request) error {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, store.MaxTextureFile))
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		return badRequest("the request doesn't say which texture")
	}
	m, err := s.store.SetTexture(r.PathValue("id"), n, b)
	return sendMap(w, m, err)
}

func (s *server) texture(w http.ResponseWriter, r *http.Request) error {
	b, err := s.store.Texture(r.PathValue("id"), r.PathValue("file"))
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", http.DetectContentType(b)) // it was checked to be an image
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Write(b)
	return nil
}
