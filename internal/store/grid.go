package store

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/locodarwin/opensim-terrain/internal/opensim"
	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// ErrNoSim means that a simulator isn't in the list.
var ErrNoSim = errors.New("there is no such simulator")

// ErrNoBackup means that a backup is gone.
var ErrNoBackup = errors.New("there is no such backup")

// keepBackups is how many backups of each region are kept.
const keepBackups = 20

// Sim is a running OpenSim simulator and its regions.
type Sim struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Address  string    `json:"address"` // of its remote admin
	Password string    `json:"password"`
	Folder   string    `json:"folder,omitempty"` // where its machine sees the shared folder; "" if it doesn't
	App      string    `json:"app,omitempty"`    // where its machine sees this app
	Regions  []Region  `json:"regions"`
	Backups  []Backup  `json:"backups,omitempty"` // oldest first
	Created  time.Time `json:"created"`
}

// Region is a region of a simulator.
type Region struct {
	Name     string  `json:"name"`
	Size     int     `json:"size"`
	Location *[2]int `json:"location,omitempty"` // on the grid, if it is known
}

// Backup is a region's terrain as it was before it was replaced.
type Backup struct {
	ID     string    `json:"id"`
	Region string    `json:"region"`
	Size   int       `json:"size"`
	Made   time.Time `json:"made"`
	Before string    `json:"before"`         // what replaced it
	File   string    `json:"file,omitempty"` // on the simulator's machine; "" if it is here
}

// Admin is how to talk to the simulator.
func (s *Sim) Admin() opensim.Admin { return opensim.Admin{Address: s.Address, Password: s.Password} }

// Region finds a region by its exact name.
func (s *Sim) Region(name string) (Region, error) {
	i := slices.IndexFunc(s.Regions, func(r Region) bool { return r.Name == name })
	if i < 0 {
		return Region{}, bad("there is no region %q in that simulator's list", name)
	}
	return s.Regions[i], nil
}

// Path is where the simulator's machine sees a file in the shared folder.
func (s *Sim) Path(file string) string {
	if strings.Contains(s.Folder, `\`) {
		return strings.TrimRight(s.Folder, `\`) + `\` + file
	}
	return strings.TrimRight(s.Folder, "/") + "/" + file
}

func (s *Sim) check() error {
	s.Name = CleanName(s.Name)
	var err error
	if s.Address, err = opensim.CheckAddress(s.Address); err != nil {
		return bad("%v", err)
	}
	s.Folder, s.App = strings.TrimSpace(s.Folder), strings.TrimSpace(s.App)
	if s.Folder == "" {
		if s.App, err = opensim.CheckAddress(s.App); err != nil {
			return bad("say where the simulator can reach this app: %v", err)
		}
	}
	if len(s.Folder) > 1000 || len(s.Password) > 1000 || strings.ContainsAny(s.Folder, "\r\n\x00") {
		return bad("that folder or password can't be used")
	}
	if len(s.Regions) == 0 || len(s.Regions) > 1000 {
		return bad("a simulator needs a region")
	}
	seen := map[string]bool{}
	for i := range s.Regions {
		r := &s.Regions[i]
		if r.Name = strings.TrimSpace(r.Name); r.Name == "" || len(r.Name) > 200 {
			return bad("every region needs a name")
		}
		if seen[r.Name] {
			return bad("%s is in the list twice", r.Name)
		}
		seen[r.Name] = true
		if err := terrain.CheckSize(r.Size); err != nil {
			return bad("%s: %v", r.Name, err)
		}
	}
	return nil
}

func (s *Store) simPath(id string) string { return filepath.Join(s.dir, "sims", id+".json") }

func (s *Store) backupPath(id string) string { return filepath.Join(s.dir, "backups", id+".r32") }

// Sims lists the simulators by name.
func (s *Store) Sims() ([]*Sim, error) {
	all, err := records(filepath.Join(s.dir, "sims"), func(v *Sim, id string) { v.ID = id })
	slices.SortStableFunc(all, func(a, b *Sim) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return all, err
}

// Sim finds a simulator.
func (s *Store) Sim(id string) (*Sim, error) {
	if !validID.MatchString(id) {
		return nil, ErrNoSim
	}
	v := &Sim{}
	err := readRecord(s.simPath(id), v)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoSim
	}
	v.ID = id
	return v, err
}

// AddSim adds a simulator to the list.
func (s *Store) AddSim(v Sim) (*Sim, error) {
	if err := v.check(); err != nil {
		return nil, err
	}
	v.ID, v.Backups, v.Created = newID(), nil, time.Now().UTC()
	return &v, writeRecord(s.simPath(v.ID), v)
}

// SetSim rewrites a simulator, except for its backups. Without a password it
// keeps the one it has, unless the address is another: a password only goes
// where it was meant to.
func (s *Store) SetSim(id string, v Sim, password *string) (*Sim, error) {
	return s.changeSim(id, func(was *Sim) error {
		if err := v.check(); err != nil {
			return err
		}
		switch {
		case password != nil:
			v.Password = *password
		case v.Address != was.Address:
			return bad("the address is different, so type the password again")
		default:
			v.Password = was.Password
		}
		v.ID, v.Backups, v.Created = was.ID, was.Backups, was.Created
		*was = v
		return nil
	})
}

func (s *Store) changeSim(id string, f func(v *Sim) error) (*Sim, error) {
	l := s.lock("sim " + id)
	l.Lock()
	defer l.Unlock()
	v, err := s.Sim(id)
	if err != nil {
		return nil, err
	}
	if err := f(v); err != nil {
		return nil, err
	}
	return v, writeRecord(s.simPath(id), v)
}

// SetSizes corrects the sizes of regions.
func (s *Store) SetSizes(id string, sizes map[string]int) (*Sim, error) {
	return s.changeSim(id, func(v *Sim) error {
		for i, r := range v.Regions {
			if n := sizes[r.Name]; n > 0 {
				v.Regions[i].Size = n
			}
		}
		return nil
	})
}

// DeleteSim takes a simulator off the list, with the backups kept here.
func (s *Store) DeleteSim(id string) error {
	v, err := s.Sim(id)
	if err != nil {
		return err
	}
	if err := os.Remove(s.simPath(id)); err != nil {
		return err
	}
	for _, b := range v.Backups {
		if b.File == "" {
			os.Remove(s.backupPath(b.ID))
		}
	}
	return nil
}

// AddBackup records a backup. from is its heights as a .r32 file, or nil if
// it stays on the simulator's machine as b.File. The oldest of the region's
// backups goes if there are too many; one on the simulator's machine stays
// there, but isn't listed any more.
func (s *Store) AddBackup(sim string, b Backup, from *terrain.Map) (*Backup, error) {
	b.ID, b.Made, b.Before = newID(), time.Now().UTC(), CleanName(b.Before)
	if from != nil {
		if err := writeFile(s.backupPath(b.ID), from.WriteR32); err != nil {
			return nil, err
		}
	}
	var old []Backup
	_, err := s.changeSim(sim, func(v *Sim) error {
		v.Backups = append(v.Backups, b)
		n := 0
		for i := len(v.Backups) - 1; i >= 0; i-- {
			if v.Backups[i].Region != b.Region {
				continue
			}
			if n++; n > keepBackups {
				old = append(old, v.Backups[i])
				v.Backups = slices.Delete(v.Backups, i, i+1)
			}
		}
		return nil
	})
	if err != nil {
		if from != nil {
			os.Remove(s.backupPath(b.ID))
		}
		return nil, err
	}
	for _, o := range old {
		if o.File == "" {
			os.Remove(s.backupPath(o.ID))
		}
	}
	return &b, nil
}

func (v *Sim) backup(id string) (Backup, error) {
	i := slices.IndexFunc(v.Backups, func(b Backup) bool { return b.ID == id })
	if i < 0 {
		return Backup{}, ErrNoBackup
	}
	return v.Backups[i], nil
}

// Backup finds a backup of a simulator's region. The heights are nil if it is
// on the simulator's machine.
func (s *Store) Backup(v *Sim, id string) (Backup, *terrain.Map, error) {
	b, err := v.backup(id)
	if err != nil || b.File != "" {
		return b, nil, err
	}
	f, err := os.Open(s.backupPath(b.ID))
	if errors.Is(err, os.ErrNotExist) {
		return b, nil, ErrNoBackup
	}
	if err != nil {
		return b, nil, err
	}
	defer f.Close()
	m, err := terrain.ReadR32(f, b.Size)
	return b, m, err
}

// ---- The folder that simulators can reach too

// SetShare says which folder simulators can reach. Without it there is one
// among the data.
func (s *Store) SetShare(dir string) error {
	dir, err := filepath.Abs(dir)
	s.share = dir
	return err
}

// Share is the folder that simulators can reach.
func (s *Store) Share() string { return s.share }

// Lend puts a file in the shared folder under a name nobody else has. The
// caller takes it away again with the function that comes with it.
func (s *Store) Lend(fill func(io.Writer) error) (name string, done func(), err error) {
	if err := os.MkdirAll(s.share, 0o755); err != nil {
		return "", nil, err
	}
	name = "terrain-" + newID() + ".r32"
	at := filepath.Join(s.share, name)
	f, err := os.OpenFile(at, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", nil, err
	}
	err = fill(f)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(at)
		return "", nil, err
	}
	return name, func() { os.Remove(at) }, nil
}

// Borrow makes up a name for a file that a simulator will put in the shared
// folder. take waits for it to arrive, reads it and removes it; nil means that
// it didn't.
func (s *Store) Borrow() (name string, take func(ctx context.Context) (*terrain.Map, error), err error) {
	if err := os.MkdirAll(s.share, 0o755); err != nil {
		return "", nil, err
	}
	name = "terrain-" + newID() + ".r32"
	at := filepath.Join(s.share, name)
	return name, func(ctx context.Context) (*terrain.Map, error) {
		defer os.Remove(at)
		// It may take a moment to show up on a network drive.
		for try := range 40 {
			if try > 0 {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(50 * time.Millisecond):
				}
			}
			info, err := os.Stat(at)
			if err != nil {
				continue
			}
			size := sideOf(info.Size())
			if size == 0 {
				continue
			}
			f, err := os.Open(at)
			if err != nil {
				return nil, bad("%s arrived in the shared folder, but this app isn't allowed to read it", name)
			}
			defer f.Close()
			return terrain.ReadR32(f, size)
		}
		return nil, nil
	}, nil
}

// sideOf is the side of the region whose .r32 file has this many bytes, or 0.
func sideOf(bytes int64) int {
	for size := terrain.SizeStep; size <= terrain.MaxSize; size += terrain.SizeStep {
		if int64(size)*int64(size)*4 == bytes {
			return size
		}
	}
	return 0
}
