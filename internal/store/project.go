package store

import (
	"archive/zip"
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// project is what a project file says about its map.
type project struct {
	Format    string          `json:"format"`
	Version   int             `json:"version"`
	Name      string          `json:"name"`
	Notes     string          `json:"notes"`
	Tags      []string        `json:"tags"`
	Size      int             `json:"size"`
	Water     float64         `json:"water"`
	Created   time.Time       `json:"created"`
	Generated *terrain.Params `json:"generated,omitempty"`
	Snapshots []Snapshot      `json:"snapshots"`
	Areas     Areas           `json:"areas"`
	Views     []View          `json:"views,omitempty"`
	Soil      *Soil           `json:"soil,omitempty"`
	Layers    []Layer         `json:"layers"`
}

const (
	projectFormat = "opensim-terrain project"
	maxDetails    = 32 << 20 // bytes; many layers with long lines
)

// Export writes a map, its details and its snapshots as one ZIP file.
func (s *Store) Export(id string, w io.Writer) error {
	return s.view(id, func(m *Map) error {
		z := zip.NewWriter(w)
		f, err := z.Create("project.json")
		if err != nil {
			return err
		}
		e := json.NewEncoder(f)
		e.SetIndent("", "  ")
		err = e.Encode(project{projectFormat, 1, m.Name, m.Notes, m.Tags, m.Size, m.Water, m.Created, m.Generated, m.Snapshots, m.Areas, m.Views, m.Soil, m.Layers})
		if err != nil {
			return err
		}
		files, err := s.files(m)
		if err != nil {
			return err
		}
		for _, name := range files {
			f, err := z.Create(filepath.ToSlash(name))
			if err != nil {
				return err
			}
			in, err := os.Open(s.path(id, name))
			if err != nil {
				return err
			}
			_, err = io.Copy(f, in)
			in.Close()
			if err != nil {
				return err
			}
		}
		return z.Close()
	})
}

// Import adds the map in a project file.
func (s *Store) Import(r io.ReaderAt, size int64) (*Map, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, bad("this is not a project file")
	}
	f, err := z.Open("project.json")
	if err != nil {
		return nil, bad("this ZIP file is not a project from OpenSim Terrain")
	}
	defer f.Close()
	var p project
	if err := json.NewDecoder(io.LimitReader(f, maxDetails)).Decode(&p); err != nil || p.Format != projectFormat {
		return nil, bad("this ZIP file is not a project from OpenSim Terrain")
	}
	if p.Version != 1 {
		return nil, bad("this project needs a newer version of OpenSim Terrain")
	}
	if err := terrain.CheckSize(p.Size); err != nil {
		return nil, bad("the project is damaged: %v", err)
	}
	if len(p.Snapshots) > 1000 || len(p.Notes) > 20000 || !(p.Water >= 0 && p.Water <= terrain.MaxHeight) {
		return nil, bad("the project is damaged")
	}
	m := &Map{Name: CleanName(p.Name), Notes: p.Notes, Tags: cleanTags(p.Tags), Size: p.Size, Water: p.Water,
		Created: p.Created, Updated: time.Now().UTC(), Rev: 1, Generated: p.Generated, Areas: p.Areas, Layers: p.Layers}
	if m.Generated != nil {
		g := *m.Generated
		g.Step = 1
		if g.Check() != nil {
			m.Generated = nil
		}
	}
	if m.Views, err = checkViews(p.Views); err != nil {
		return nil, err
	}
	if m.Soil = p.Soil; m.Soil != nil {
		if err := m.Soil.check(); err != nil {
			return nil, err
		}
		for _, f := range m.Soil.files() {
			if !validTexture.MatchString(f) {
				return nil, bad("the project is damaged")
			}
		}
	}
	if len(m.Layers) == 0 { // from an older version
		m.Layers = []Layer{{ID: newID(), Kind: Ground, Name: groundName(m.Generated), From: m.Generated}}
	}
	if err := checkLayers(m.Layers); err != nil {
		return nil, err
	}
	stacks, ofSnapshots := [][]Layer{m.Layers}, map[string][]Layer{}
	from := append([]string{"heights.r32"}, m.Areas.files()...)
	from = append(from, m.Soil.files()...)
	for _, sn := range p.Snapshots {
		if !validID.MatchString(sn.ID) || m.snapshot(sn.ID) >= 0 {
			return nil, bad("the project is damaged")
		}
		m.Snapshots = append(m.Snapshots, Snapshot{sn.ID, CleanName(sn.Name), sn.Created, sn.Layers})
		from = append(from, path.Join("snapshots", sn.ID+".r32"))
		if sn.Layers {
			f, err := z.Open(path.Join("snapshots", sn.ID+".layers"))
			if err != nil {
				return nil, bad("the project is damaged: the layers of %q are missing", sn.Name)
			}
			var layers []Layer
			err = json.NewDecoder(io.LimitReader(f, maxDetails)).Decode(&layers)
			f.Close()
			if err != nil {
				return nil, bad("the project is damaged: the layers of %q can't be read", sn.Name)
			}
			if err := checkLayers(layers); err != nil {
				return nil, err
			}
			stacks = append(stacks, layers)
			ofSnapshots[sn.ID] = layers
		}
	}
	for _, name := range layerFiles(stacks) {
		from = append(from, path.Join("layers", name))
	}
	return s.add(m, func(dir string) error {
		for _, name := range from {
			in, err := z.Open(name)
			if err != nil {
				return bad("the project is damaged: %s is missing", name)
			}
			err = writeFile(filepath.Join(dir, filepath.FromSlash(name)), func(w io.Writer) error {
				return importLayer(w, in, name, p.Size)
			})
			in.Close()
			if err != nil {
				return err
			}
		}
		for id, layers := range ofSnapshots {
			if err := s.writeJSON(filepath.Join(dir, "snapshots", id+".layers"), layers); err != nil {
				return err
			}
		}
		return nil
	})
}

// copyArea copies exactly one area.
func copyArea(w io.Writer, r io.Reader, name string, size int) error {
	if _, err := io.CopyN(w, r, int64(terrain.AreaBytes(size))); err != nil {
		return bad("the project is damaged: %s is cut short", name)
	}
	return nil
}

// copyHeights copies exactly one map's worth of usable heights.
func copyHeights(w io.Writer, r io.Reader, size int) error {
	row := make([]byte, size*4)
	for range size {
		if _, err := io.ReadFull(r, row); err != nil {
			return bad("the project is damaged: its heights are cut short")
		}
		for i := 0; i < len(row); i += 4 {
			h := math.Float32frombits(binary.LittleEndian.Uint32(row[i:]))
			if !(h >= terrain.MinHeight && h <= terrain.MaxHeight) {
				return bad("the project has heights outside %d to %d", terrain.MinHeight, terrain.MaxHeight)
			}
		}
		if _, err := w.Write(row); err != nil {
			return err
		}
	}
	return nil
}
