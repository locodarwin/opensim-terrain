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
	b, err := json.Marshal(st)
	if err != nil {
		return nil, err
	}
	// Written last: a stamp exists once its details do.
	return st, writeFile(s.stampPath(st.ID, ".json"), func(w io.Writer) error {
		_, err := w.Write(b)
		return err
	})
}

// Stamps lists the saved stamps, oldest first.
func (s *Store) Stamps() ([]*Stamp, error) {
	files, err := os.ReadDir(filepath.Join(s.dir, "stamps"))
	if err != nil {
		return nil, err
	}
	stamps := []*Stamp{}
	for _, f := range files {
		id, ok := strings.CutSuffix(f.Name(), ".json")
		if !ok || !validID.MatchString(id) {
			continue
		}
		b, err := os.ReadFile(s.stampPath(id, ".json"))
		st := &Stamp{}
		if err == nil {
			err = json.Unmarshal(b, st)
		}
		if err != nil {
			log.Printf("stamp %s: %v", id, err)
			continue
		}
		st.ID = id
		stamps = append(stamps, st)
	}
	slices.SortStableFunc(stamps, func(a, b *Stamp) int { return a.Created.Compare(b.Created) })
	return stamps, nil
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
