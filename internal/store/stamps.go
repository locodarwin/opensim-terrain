package store

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// Stamp is a shape to press into the ground, kept for use on any map. Its
// values are in a file of their own: side by side floats in .r32 layout.
type Stamp struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Side    int       `json:"side"`
	Height  float64   `json:"height"` // metres between its lowest and highest points
	Created time.Time `json:"created"`
}

func (s *Store) stampPath(id, ext string) string { return filepath.Join(s.dir, "stamps", id+ext) }

// AddStamp saves a stamp.
func (s *Store) AddStamp(name string, side int, height float64, values []float32) (*Stamp, error) {
	st := &Stamp{ID: newID(), Name: CleanName(name), Side: side, Height: height, Created: time.Now().UTC()}
	m := terrain.Map{W: side, H: side, Heights: values}
	if err := writeFile(s.stampPath(st.ID, ".r32"), m.WriteR32); err != nil {
		return nil, err
	}
	// Written last: a stamp exists once its details do.
	return st, writeRecord(s.stampPath(st.ID, ".json"), st)
}

// Stamps lists the saved stamps, oldest first.
func (s *Store) Stamps() ([]*Stamp, error) {
	stamps, err := records(filepath.Join(s.dir, "stamps"), func(st *Stamp, id string) { st.ID = id })
	slices.SortStableFunc(stamps, func(a, b *Stamp) int { return a.Created.Compare(b.Created) })
	return stamps, err
}

// records reads every .json file in a folder. One that can't be read is left
// out, with a line in the log.
func records[T any](dir string, name func(v *T, id string)) ([]*T, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := []*T{}
	for _, f := range files {
		id, ok := strings.CutSuffix(f.Name(), ".json")
		if !ok || !validID.MatchString(id) {
			continue
		}
		v := new(T)
		if err := readRecord(filepath.Join(dir, f.Name()), v); err != nil {
			log.Printf("%s: %v", filepath.Join(dir, f.Name()), err)
			continue
		}
		name(v, id)
		out = append(out, v)
	}
	return out, nil
}

func readRecord(name string, v any) error {
	b, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func writeRecord(name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeFile(name, func(w io.Writer) error {
		_, err := w.Write(b)
		return err
	})
}

// OpenStamp opens a stamp's values.
func (s *Store) OpenStamp(id string) (*os.File, error) {
	if !validID.MatchString(id) {
		return nil, ErrNoStamp
	}
	f, err := os.Open(s.stampPath(id, ".r32"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoStamp
	}
	return f, err
}

// DeleteStamp removes a stamp for good. Maps it was used on don't change.
func (s *Store) DeleteStamp(id string) error {
	if !validID.MatchString(id) {
		return ErrNoStamp
	}
	err := os.Remove(s.stampPath(id, ".json"))
	if errors.Is(err, os.ErrNotExist) {
		return ErrNoStamp
	}
	if err != nil {
		return err
	}
	return os.Remove(s.stampPath(id, ".r32"))
}
