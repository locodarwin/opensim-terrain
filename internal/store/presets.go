package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// Preset is settings for a generator, kept under a name. It fits any size of
// map: Feature is a share of the map's side.
type Preset struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	Min       float64   `json:"min"`
	Max       float64   `json:"max"`
	Feature   float64   `json:"feature"`
	Roughness float64   `json:"roughness"`
	Curve     []float64 `json:"curve,omitempty"`
	Count     int       `json:"count,omitempty"`
	Sides     string    `json:"sides,omitempty"`
	Angle     float64   `json:"angle,omitempty"`
	Sketch    string    `json:"sketch,omitempty"`
	Created   time.Time `json:"created"`
}

func (s *Store) presetPath(id string) string { return filepath.Join(s.dir, "presets", id+".json") }

// AddPreset saves a preset.
func (s *Store) AddPreset(p Preset) (*Preset, error) {
	const size = 1024
	if !(p.Feature > 0 && p.Feature <= 32) {
		return nil, bad("the feature size isn't usable")
	}
	try := terrain.Params{Kind: p.Kind, Size: size, Min: p.Min, Max: p.Max, Roughness: p.Roughness, Curve: p.Curve,
		Count: p.Count, Sides: p.Sides, Angle: p.Angle, Sketch: p.Sketch,
		Feature: max(16, min(8192, p.Feature*size)), Step: 1}
	if err := try.Check(); err != nil {
		return nil, bad("%v", err)
	}
	p.ID, p.Name, p.Created = newID(), CleanName(p.Name), time.Now().UTC()
	return &p, writeRecord(s.presetPath(p.ID), p)
}

// Presets lists the saved presets by name.
func (s *Store) Presets() ([]*Preset, error) {
	all, err := records(filepath.Join(s.dir, "presets"), func(p *Preset, id string) { p.ID = id })
	slices.SortStableFunc(all, func(a, b *Preset) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return all, err
}

// DeletePreset removes a preset for good.
func (s *Store) DeletePreset(id string) error {
	if !validID.MatchString(id) {
		return ErrNoPreset
	}
	err := os.Remove(s.presetPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return ErrNoPreset
	}
	return err
}
