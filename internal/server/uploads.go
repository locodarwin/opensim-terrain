package server

import (
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/locodarwin/opensim-terrain/internal/format"
	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// maxUploads is how many uploaded files wait to be turned into maps. Each can
// take 256 MiB once decoded, though 64 MiB is usual for the largest region.
const maxUploads = 6

// maxUpload is the most an uploaded file can hold. A square degree of the
// United States measured every 10 metres is about 450 MiB.
const maxUpload = 1 << 30

// maxArchive is the largest region archive. Most of one is thrown away as it
// arrives.
const maxArchive = 32 << 30

// uploads are files a person is still choosing how to use.
type uploads struct {
	dir  string
	mu   sync.Mutex
	list []*upload // oldest first
}

type upload struct {
	id, name string
	mu       sync.Mutex
	grid     *format.Grid
}

func (u *uploads) path(id string) string { return filepath.Join(u.dir, "upload-"+id) }

// add saves a file.
func (u *uploads) add(name string, r io.Reader) (*upload, error) {
	up := &upload{id: rand.Text(), name: name}
	if strings.EqualFold(path.Ext(name), ".gz") && len(name) > 3 {
		z, err := gzip.NewReader(r)
		if err != nil {
			return nil, badRequest("the .gz file is damaged")
		}
		r, up.name = io.LimitReader(z, maxUpload), name[:len(name)-3]
	}
	f, err := os.OpenFile(u.path(up.id), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(path.Ext(up.name), ".oar") {
		err = format.StripOAR(f, r)
		var large *http.MaxBytesError
		if err != nil && !errors.As(err, &large) {
			err = badRequest(err.Error())
		}
	} else {
		_, err = io.Copy(f, r)
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(f.Name())
		return nil, err
	}
	if strings.EqualFold(path.Ext(name), ".zip") {
		if err := u.unzip(up); err != nil {
			os.Remove(f.Name())
			return nil, err
		}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.list = append(u.list, up)
	for len(u.list) > maxUploads {
		os.Remove(u.path(u.list[0].id))
		u.list = u.list[1:]
	}
	return up, nil
}

func (u *uploads) get(id string) *upload {
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, up := range u.list {
		if up.id == id {
			return up
		}
	}
	return nil
}

func (u *uploads) remove(id string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for i, up := range u.list {
		if up.id == id {
			os.Remove(u.path(id))
			u.list = append(u.list[:i:i], u.list[i+1:]...)
			return
		}
	}
}

// unzip takes a file of elevation data out of the ZIP file that it often comes
// in. Any other ZIP file is left as it is.
func (u *uploads) unzip(up *upload) error {
	z, err := zip.OpenReader(u.path(up.id))
	if err != nil {
		return badRequest("the .zip file is damaged")
	}
	defer z.Close()
	var best *zip.File
	for _, f := range z.File {
		switch strings.ToLower(path.Ext(f.Name)) {
		case ".hgt", ".tif", ".tiff":
			if best == nil || f.UncompressedSize64 > best.UncompressedSize64 {
				best = f
			}
		}
	}
	if best == nil {
		return nil
	}
	if best.UncompressedSize64 > maxUpload {
		return badRequest("the file in the .zip is too large")
	}
	in, err := best.Open()
	if err != nil {
		return badRequest("the .zip file is damaged")
	}
	defer in.Close()
	out, err := os.OpenFile(u.path(up.id)+"-out", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(in, maxUpload))
	if e := out.Close(); err == nil {
		err = e
	}
	z.Close() // before replacing it, which Windows needs
	if err == nil {
		err = os.Rename(out.Name(), u.path(up.id))
	}
	if err != nil {
		os.Remove(out.Name())
		return badRequest("the .zip file is damaged")
	}
	up.name = path.Base(best.Name)
	return nil
}

// area makes a region from a piece of the world in an uploaded file.
func (u *uploads) area(ctx context.Context, up *upload, g *format.Grid, a format.Area, step int) (*terrain.Map, int, error) {
	if step > 16 || step&(step-1) != 0 {
		return nil, 0, badRequest("step must be 1, 2, 4, 8 or 16")
	}
	f, err := os.Open(u.path(up.id))
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	m, limited, err := g.Elevation.Fit(ctx, f, a, step)
	if err != nil && ctx.Err() == nil {
		err = badRequest(err.Error())
	}
	return m, limited, err
}

// decode reads the file, as how says if that isn't plain.
func (u *uploads) decode(up *upload, how format.How) (*format.Grid, error) {
	f, err := os.Open(u.path(up.id))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	g, err := format.Open(up.name, f, info.Size(), how)
	up.mu.Lock()
	defer up.mu.Unlock()
	up.grid = g // nil if it failed, so an old reading isn't used by mistake
	return g, err
}

func (up *upload) decoded() *format.Grid {
	up.mu.Lock()
	defer up.mu.Unlock()
	return up.grid
}
