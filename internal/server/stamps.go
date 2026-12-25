package server

import (
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/locodarwin/opensim-terrain/internal/format"
)

// maxStampFile is the most a file to make a stamp from can hold.
const maxStampFile = 64 << 20

func (s *server) listStamps(w http.ResponseWriter, r *http.Request) error {
	stamps, err := s.store.Stamps()
	if err != nil {
		return err
	}
	return sendJSON(w, stamps)
}

// addStamp makes a stamp from an image or height file, sent as the request's
// body. A piece of a map comes as a .r32 file.
func (s *server) addStamp(w http.ResponseWriter, r *http.Request) error {
	file := path.Base(strings.ReplaceAll(r.URL.Query().Get("file"), `\`, "/"))
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxStampFile))
	if err != nil {
		return err
	}
	g, err := format.Decode(file, data, "", 0)
	if err != nil {
		return badRequest(err.Error())
	}
	values, side, height, err := g.Stamp(r.Context())
	if err != nil {
		if r.Context().Err() != nil {
			return err
		}
		return badRequest(err.Error())
	}
	name := r.URL.Query().Get("name")
	if name == "" {
		name = strings.TrimSuffix(file, path.Ext(file))
	}
	st, err := s.store.AddStamp(name, side, height, values)
	if err != nil {
		return err
	}
	return sendJSON(w, st)
}

// stamp sends a stamp's values: a square of little-endian floats.
func (s *server) stamp(w http.ResponseWriter, r *http.Request) error {
	f, err := s.store.OpenStamp(r.PathValue("id"))
	if err != nil {
		return err
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable") // a stamp never changes
	io.Copy(w, f)
	return nil
}

func (s *server) deleteStamp(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.DeleteStamp(r.PathValue("id")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
