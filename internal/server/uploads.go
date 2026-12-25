package server

import (
	"crypto/rand"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/locodarwin/opensim-terrain/internal/format"
)

// maxUploads is how many uploaded files wait to be turned into maps. Each can
// take 256 MiB once decoded, though 64 MiB is usual for the largest region.
const maxUploads = 6

// maxUpload is the most an uploaded file can hold. A 4096 map in Second Life's
// format, the largest a region can produce, is 208 MiB.
const maxUpload = 384 << 20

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
	f, err := os.OpenFile(u.path(up.id), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	_, err = io.Copy(f, r)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(f.Name())
		return nil, err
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

// decode reads the file, as kind and width say if it has no header.
func (u *uploads) decode(up *upload, kind string, width int) (*format.Grid, error) {
	data, err := os.ReadFile(u.path(up.id))
	if err != nil {
		return nil, err
	}
	g, err := format.Decode(up.name, data, kind, width)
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
