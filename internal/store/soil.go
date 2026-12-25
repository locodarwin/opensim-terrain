package store

import (
	"bytes"
	"image"
	_ "image/jpeg" // textures can be either
	_ "image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// Soil is how a viewer paints the ground: four textures, one above another.
// The corners are in OpenSim's order: south-west, north-west, south-east,
// north-east. The viewer calls the two heights Low and High, but it uses the
// second as the span from the first, not as a height.
type Soil struct {
	Low    [4]float64 `json:"low"`    // where the second texture starts to show
	Span   [4]float64 `json:"span"`   // metres from there; at three quarters of it only the last one is left
	Images [4]string  `json:"images"` // files with other textures than the usual ones
}

func (s Soil) check() error {
	for i := range 4 {
		if !(math.Abs(s.Low[i]) <= terrain.MaxHeight && s.Span[i] >= 0 && s.Span[i] <= terrain.MaxHeight) {
			return bad("a texture height is out of range")
		}
	}
	return nil
}

const (
	maxTexture     = 1024     // pixels along a side
	MaxTextureFile = 12 << 20 // bytes
)

var validTexture = regexp.MustCompile(`^[0-9a-f]{16}\.tex$`)

func (s *Soil) files() []string {
	var files []string
	if s != nil {
		for _, f := range s.Images {
			if f != "" {
				files = append(files, f)
			}
		}
	}
	return files
}

// usualSoil is what OpenSim starts a region with.
func usualSoil() *Soil {
	return &Soil{Low: [4]float64{10, 10, 10, 10}, Span: [4]float64{60, 60, 60, 60}}
}

func checkTexture(b []byte) error {
	c, kind, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || kind != "png" && kind != "jpeg" {
		return bad("a ground texture has to be a PNG or JPEG image")
	}
	if c.Width > maxTexture || c.Height > maxTexture {
		return bad("a ground texture can be up to %d pixels wide", maxTexture)
	}
	if _, _, err := image.Decode(bytes.NewReader(b)); err != nil {
		return bad("the image is damaged: %v", err)
	}
	return nil
}

// SetTexture gives a map its own ground texture in place of one of the four,
// counted from 0. An empty one puts the usual texture back.
func (s *Store) SetTexture(id string, n int, b []byte) (*Map, error) {
	if n < 0 || n > 3 {
		return nil, bad("there are four ground textures")
	}
	if len(b) > 0 {
		if err := checkTexture(b); err != nil {
			return nil, err
		}
	}
	return s.change(id, func(m *Map) error {
		soil := usualSoil()
		if m.Soil != nil {
			*soil = *m.Soil
		}
		was := soil.Images[n]
		soil.Images[n] = ""
		if len(b) > 0 {
			soil.Images[n] = newID() + ".tex"
			if err := writeFile(s.path(id, soil.Images[n]), func(w io.Writer) error { _, err := w.Write(b); return err }); err != nil {
				return err
			}
		}
		m.Soil = soil
		if was != "" {
			os.Remove(s.path(id, was)) // nothing can bring it back
		}
		return nil
	})
}

// Texture reads one of a map's own ground textures.
func (s *Store) Texture(id, file string) (b []byte, err error) {
	err = s.view(id, func(m *Map) error {
		for _, f := range m.Soil.files() {
			if f == file {
				b, err = os.ReadFile(s.path(id, f))
				return err
			}
		}
		return ErrNotFound
	})
	return b, err
}

func (s *Store) copyTextures(m *Map, dir string) error {
	for _, f := range m.Soil.files() {
		if err := copyFile(filepath.Join(dir, f), s.path(m.ID, f)); err != nil {
			return err
		}
	}
	return nil
}

// importTexture copies a texture that came from outside.
func importTexture(w io.Writer, r io.Reader) error {
	b, err := io.ReadAll(io.LimitReader(r, MaxTextureFile+1))
	if err != nil {
		return err
	}
	if len(b) > MaxTextureFile {
		return bad("the project is damaged: a ground texture is too large")
	}
	if err := checkTexture(b); err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}
