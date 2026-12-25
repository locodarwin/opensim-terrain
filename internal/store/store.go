// Package store keeps saved maps in a folder: one folder per map with its
// heights, its details, its snapshots and its undo history.
//
//	maps/<id>/map.json        details and the list of undo steps
//	maps/<id>/heights.r32     the map as it is now
//	maps/<id>/snapshots/*.r32 named copies
//	maps/<id>/history/*       one file per undo step: the tiles before and after
//	maps/<id>/layers/*        what the map is made of: see Layer
//	maps/<id>/*.bits          the areas that are selected and protected
//	stamps/<id>.json, .r32    shapes to press into any map
//	presets/<id>.json         settings for generating terrain
//	sims/<id>.json            running simulators and their regions, with passwords
//	backups/<id>.r32          what was in a region before it was replaced
//	share/                    files on their way to and from simulators
//	tmp/                      work in progress, emptied at start
package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// TrashDays is how long a deleted map can be restored.
const TrashDays = 30

// How much undo history a map keeps, in bytes and steps. The latest step is
// always kept.
const (
	maxHistory = 512 << 20
	maxSteps   = 500
)

var (
	ErrNotFound = errors.New("there is no such map")
	ErrNoStamp  = errors.New("there is no such stamp")
	ErrNoPreset = errors.New("there is no such preset")
	ErrConflict = errors.New("this map was changed somewhere else, perhaps in another tab; reload the page to see it")
)

// BadError is a request that can't be done as asked.
type BadError struct{ msg string }

func (e BadError) Error() string { return e.msg }

func bad(format string, a ...any) error { return BadError{fmt.Sprintf(format, a...)} }

// Map is a saved map's details.
type Map struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Notes     string          `json:"notes"`
	Tags      []string        `json:"tags"`
	Size      int             `json:"size"`
	Water     float64         `json:"water"`
	Created   time.Time       `json:"created"`
	Updated   time.Time       `json:"updated"`
	Trashed   *time.Time      `json:"trashed,omitempty"`
	Rev       int             `json:"rev"`                 // goes up with every change to the heights
	Generated *terrain.Params `json:"generated,omitempty"` // the settings that made the ground
	Snapshots []Snapshot      `json:"snapshots"`
	Areas     Areas           `json:"areas"`
	Views     []View          `json:"views,omitempty"`
	Parts     []Part          `json:"parts,omitempty"`  // the maps that this one is a landscape of
	Synced    int             `json:"synced,omitempty"` // the revision that last went to them, or came from them
	Soil      *Soil           `json:"soil,omitempty"`   // nil until it is changed
	Layers    []Layer         `json:"layers"`           // from the bottom up; never empty
	History   []Step          `json:"history"`
	Done      int             `json:"done"` // how many of History are in effect; the rest can be redone
	NextStep  int             `json:"nextStep"`
	Last      *lastStep       `json:"last,omitempty"`
}

// View is a place to look at a map from.
type View struct {
	Name string     `json:"name"`
	Top  bool       `json:"top,omitempty"` // straight down
	At   [6]float64 `json:"at"`            // the camera, then what it looks at: east, north and up, as shares of the map's side
}

// checkViews cleans up a list of views.
func checkViews(views []View) ([]View, error) {
	if len(views) > 100 {
		return nil, bad("a map can have up to 100 views")
	}
	for i := range views {
		views[i].Name = CleanName(views[i].Name)
		for _, v := range views[i].At {
			if !(math.Abs(v) <= 1000) {
				return nil, bad("that view is out of range")
			}
		}
	}
	return views, nil
}

// Snapshot is a named copy of a map's heights.
type Snapshot struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Created time.Time `json:"created"`
	Layers  bool      `json:"layers,omitempty"` // it has a list of layers; those from older versions don't
}

// Step is one change that can be undone.
type Step struct {
	ID     int       `json:"id"`
	Label  string    `json:"label"`
	Time   time.Time `json:"time"`
	Bytes  int64     `json:"bytes"`
	Layers bool      `json:"layers,omitempty"` // it changed the list of layers, which is in a file beside it
}

// lastStep is the latest thing done to the heights. It is recorded before the
// heights are written, so an interrupted write can be finished.
type lastStep struct {
	Step int  `json:"step"`
	Undo bool `json:"undo"`
}

// Store is a folder of maps.
type Store struct {
	dir   string
	share string // the folder that simulators can reach
	cache cache

	mu    sync.Mutex
	locks map[string]*mapLock
}

type mapLock struct {
	sync.RWMutex
	checked bool // the last step is known to be fully written
}

// Open opens or makes a folder of maps.
func Open(dir string) (*Store, error) {
	tmp := filepath.Join(dir, "tmp")
	if err := os.RemoveAll(tmp); err != nil {
		return nil, err
	}
	for _, d := range []string{filepath.Join(dir, "maps"), filepath.Join(dir, "stamps"), filepath.Join(dir, "presets"), filepath.Join(dir, "sims"), filepath.Join(dir, "backups"), tmp} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	s := &Store{dir: dir, locks: map[string]*mapLock{}}
	return s, s.SetShare(filepath.Join(dir, "share"))
}

// TempDir is a folder for work in progress on the same disk as the maps.
func (s *Store) TempDir() string { return filepath.Join(s.dir, "tmp") }

func (s *Store) path(id string, more ...string) string {
	return filepath.Join(append([]string{s.dir, "maps", id}, more...)...)
}

var validID = regexp.MustCompile(`^[0-9a-f]{16}$`)

func newID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Store) lock(id string) *mapLock {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.locks[id]
	if l == nil {
		l = &mapLock{}
		s.locks[id] = l
	}
	return l
}

func (s *Store) read(id string) (*Map, error) {
	if !validID.MatchString(id) {
		return nil, ErrNotFound
	}
	b, err := os.ReadFile(s.path(id, "map.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	m := &Map{}
	if err := json.Unmarshal(b, m); err != nil {
		return nil, fmt.Errorf("map %s: %w", id, err)
	}
	m.ID = id
	if len(m.Layers) == 0 { // from a version without them
		m.Layers = []Layer{{ID: "0000000000000000", Kind: Ground, Name: groundName(m.Generated), From: m.Generated}}
	}
	return m, nil
}

func groundName(from *terrain.Params) string {
	if from == nil || from.Kind == "" {
		return "Ground"
	}
	return strings.ToUpper(from.Kind[:1]) + from.Kind[1:]
}

func (s *Store) write(dir string, m *Map) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(dir, "map.json"), func(w io.Writer) error {
		_, err := w.Write(b)
		return err
	})
}

// writeFile replaces a file in one step: a crash leaves the old one or the new.
func writeFile(name string, fill func(io.Writer) error) error {
	f, err := os.OpenFile(name+".new", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	err = fill(f)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), name)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// change runs f with the map locked. f may alter the details, which are then
// saved, or return an error to leave everything alone.
func (s *Store) change(id string, f func(m *Map) error) (*Map, error) {
	l := s.lock(id)
	l.Lock()
	defer l.Unlock()
	m, err := s.recovered(id, l)
	if err != nil {
		return nil, err
	}
	if err := f(m); err != nil {
		l.checked = false // it may have stopped halfway, so look again next time
		return nil, err
	}
	return m, s.write(s.path(id), m)
}

// recovered reads a map's details and, the first time, finishes a write to its
// heights that a crash may have cut short.
func (s *Store) recovered(id string, l *mapLock) (*Map, error) {
	m, err := s.read(id)
	if err != nil || l.checked {
		return m, err
	}
	if m.Last != nil {
		before, after, err := s.readStep(m, m.Last.Step)
		if err != nil {
			return nil, err
		}
		if m.Last.Undo {
			after = before
		}
		if err := s.applyTo(m, after); err != nil {
			return nil, err
		}
	}
	l.checked = true
	return m, nil
}

// Get returns a map's details.
func (s *Store) Get(id string) (*Map, error) {
	l := s.lock(id)
	l.RLock()
	defer l.RUnlock()
	return s.read(id)
}

// List returns every map, trashed ones too, latest change first.
func (s *Store) List() ([]*Map, error) {
	dirs, err := os.ReadDir(filepath.Join(s.dir, "maps"))
	if err != nil {
		return nil, err
	}
	maps := []*Map{}
	for _, d := range dirs {
		m, err := s.Get(d.Name())
		if err != nil {
			if !errors.Is(err, ErrNotFound) {
				log.Print(err)
			}
			continue
		}
		maps = append(maps, m)
	}
	slices.SortStableFunc(maps, func(a, b *Map) int { return b.Updated.Compare(a.Updated) })
	return maps, nil
}

// CleanName makes a name fit to store.
func CleanName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if r := []rune(name); len(r) > 120 {
		name = string(r[:120])
	}
	if name == "" {
		name = "Untitled"
	}
	return name
}

// Create saves a new map.
func (s *Store) Create(name string, h *terrain.Map, water float64, from *terrain.Params) (*Map, error) {
	if h.W != h.H {
		return nil, bad("maps must be square")
	}
	if err := terrain.CheckSize(h.W); err != nil {
		return nil, err
	}
	m := newMap(name, h, water)
	m.setLayers([]Layer{{ID: newID(), Kind: Ground, Name: groundName(from), From: from}})
	return s.add(m, func(dir string) error {
		return writeFile(filepath.Join(dir, "heights.r32"), h.WriteR32)
	})
}

func newMap(name string, h *terrain.Map, water float64) *Map {
	now := time.Now().UTC()
	return &Map{Name: CleanName(name), Size: h.W, Water: water, Created: now, Updated: now, Rev: 1}
}

// add builds a map's folder out of sight, then puts it in place.
func (s *Store) add(m *Map, fill func(dir string) error) (*Map, error) {
	m.ID = newID()
	m.Tags = append([]string{}, m.Tags...)
	m.Snapshots = append([]Snapshot{}, m.Snapshots...)
	m.History = []Step{}
	dir := filepath.Join(s.TempDir(), m.ID)
	defer os.RemoveAll(dir)
	for _, d := range []string{"snapshots", "history", "layers"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return nil, err
		}
	}
	if err := fill(dir); err != nil {
		return nil, err
	}
	if err := s.write(dir, m); err != nil {
		return nil, err
	}
	return m, os.Rename(dir, s.path(m.ID))
}

// Details are the parts of a map a person can rewrite. Nil leaves one alone.
type Details struct {
	Name  *string   `json:"name"`
	Notes *string   `json:"notes"`
	Tags  *[]string `json:"tags"`
	Water *float64  `json:"water"`
	Views *[]View   `json:"views"`
	Soil  *Soil     `json:"soil"` // its images are left as they are
}

// SetDetails rewrites a map's details.
func (s *Store) SetDetails(id string, d Details) (*Map, error) {
	return s.change(id, func(m *Map) error {
		if d.Name != nil {
			m.Name = CleanName(*d.Name)
		}
		if d.Notes != nil {
			if len(*d.Notes) > 20000 {
				return bad("the notes are too long")
			}
			m.Notes = *d.Notes
		}
		if d.Tags != nil {
			m.Tags = cleanTags(*d.Tags)
		}
		if d.Water != nil {
			if !(*d.Water >= 0 && *d.Water <= terrain.MaxHeight) {
				return bad("the water level must be from 0 to %d", terrain.MaxHeight)
			}
			m.Water = *d.Water
		}
		if d.Views != nil {
			views, err := checkViews(*d.Views)
			if err != nil {
				return err
			}
			m.Views = views
		}
		if d.Soil != nil {
			if err := d.Soil.check(); err != nil {
				return err
			}
			soil := &Soil{Low: d.Soil.Low, Span: d.Soil.Span}
			if m.Soil != nil {
				soil.Images = m.Soil.Images
			}
			m.Soil = soil
		}
		if d.Name != nil || d.Notes != nil || d.Tags != nil {
			m.Updated = time.Now().UTC()
		}
		return nil
	})
}

func cleanTags(tags []string) []string {
	out := []string{}
	for _, t := range tags {
		t = strings.ToLower(strings.Join(strings.Fields(t), " "))
		if r := []rune(t); len(r) > 40 {
			t = string(r[:40])
		}
		if t != "" && !slices.Contains(out, t) && len(out) < 20 {
			out = append(out, t)
		}
	}
	return out
}

// Trash marks a map deleted. It can be restored for TrashDays days.
func (s *Store) Trash(id string) (*Map, error) {
	return s.change(id, func(m *Map) error {
		if m.Trashed == nil {
			now := time.Now().UTC()
			m.Trashed = &now
		}
		return nil
	})
}

// Restore takes a map out of the trash.
func (s *Store) Restore(id string) (*Map, error) {
	return s.change(id, func(m *Map) error { m.Trashed = nil; return nil })
}

// Delete removes a map for good. It has to be in the trash.
func (s *Store) Delete(id string) error {
	l := s.lock(id)
	l.Lock()
	defer l.Unlock()
	m, err := s.read(id)
	if err != nil {
		return err
	}
	if m.Trashed == nil {
		return bad("move the map to the trash first")
	}
	gone := filepath.Join(s.TempDir(), id+"-deleted")
	if err := os.Rename(s.path(id), gone); err != nil {
		return err
	}
	return os.RemoveAll(gone)
}

// Purge deletes maps that have been in the trash too long.
func (s *Store) Purge(now time.Time) error {
	maps, err := s.List()
	if err != nil {
		return err
	}
	for _, m := range maps {
		if m.Trashed != nil && now.Sub(*m.Trashed) > TrashDays*24*time.Hour {
			if err := s.Delete(m.ID); err != nil {
				return err
			}
			log.Printf("deleted %q: it was in the trash for %d days", m.Name, TrashDays)
		}
	}
	return nil
}

// Duplicate copies a map with its snapshots, but not its undo history.
func (s *Store) Duplicate(id string) (*Map, error) {
	var out *Map
	err := s.view(id, func(m *Map) error {
		c := *m
		c.Name = CleanName(strings.TrimSuffix(m.Name, " copy") + " copy")
		c.Created = time.Now().UTC()
		c.Updated, c.Trashed = c.Created, nil
		c.Rev, c.Done, c.NextStep, c.Last = 1, 0, 0, nil
		c.Parts, c.Synced = nil, 0 // the regions stay with the first one
		var err error
		out, err = s.add(&c, func(dir string) error {
			files, err := s.files(m)
			if err != nil {
				return err
			}
			for _, f := range files {
				if err := copyFile(filepath.Join(dir, f), s.path(id, f)); err != nil {
					return err
				}
			}
			return nil
		})
		return err
	})
	return out, err
}

// files lists the files of a map, without its undo history.
func (s *Store) files(m *Map) ([]string, error) {
	files := append([]string{"heights.r32"}, m.Areas.files()...)
	files = append(files, m.Soil.files()...)
	for _, sn := range m.Snapshots {
		files = append(files, filepath.Join("snapshots", sn.ID+".r32"))
		if sn.Layers {
			files = append(files, filepath.Join("snapshots", sn.ID+".layers"))
		}
	}
	stacks, err := s.stacks(m, false)
	for _, f := range layerFiles(stacks) {
		files = append(files, filepath.Join("layers", f))
	}
	return files, err
}

func copyFile(to, from string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	return writeFile(to, func(w io.Writer) error {
		_, err := io.Copy(w, in)
		return err
	})
}

// view runs f while nothing can change the map.
func (s *Store) view(id string, f func(m *Map) error) error {
	l := s.lock(id)
	l.RLock()
	if !l.checked {
		l.RUnlock()
		if _, err := s.change(id, func(*Map) error { return nil }); err != nil {
			return err
		}
		l.RLock()
	}
	defer l.RUnlock()
	m, err := s.read(id)
	if err != nil {
		return err
	}
	return f(m)
}

// ViewHeights calls f with a map's heights file, or a snapshot's.
func (s *Store) ViewHeights(id, snapshot string, f func(m *Map, r *os.File) error) error {
	return s.view(id, func(m *Map) error {
		name := s.path(id, "heights.r32")
		if snapshot != "" {
			if m.snapshot(snapshot) < 0 {
				return bad("there is no such snapshot")
			}
			name = s.path(id, "snapshots", snapshot+".r32")
		}
		file, err := os.Open(name)
		if err != nil {
			return err
		}
		defer file.Close()
		return f(m, file)
	})
}

// Heights reads a whole map.
func (s *Store) Heights(id, snapshot string) (*Map, *terrain.Map, error) {
	var details *Map
	var heights *terrain.Map
	err := s.ViewHeights(id, snapshot, func(m *Map, r *os.File) (err error) {
		details = m
		heights, err = terrain.ReadR32(r, m.Size)
		return err
	})
	return details, heights, err
}

func (m *Map) snapshot(id string) int {
	return slices.IndexFunc(m.Snapshots, func(sn Snapshot) bool { return sn.ID == id })
}

// Snapshot keeps a named copy of the map as it is now.
func (s *Store) Snapshot(id, name string) (*Map, error) {
	return s.change(id, func(m *Map) error {
		sn := Snapshot{ID: newID(), Name: CleanName(name), Created: time.Now().UTC(), Layers: true}
		m.Snapshots = append(m.Snapshots, sn)
		if err := s.writeJSON(s.path(id, "snapshots", sn.ID+".layers"), m.Layers); err != nil {
			return err
		}
		return copyFile(s.path(id, "snapshots", sn.ID+".r32"), s.path(id, "heights.r32"))
	})
}

// DeleteSnapshot removes a snapshot for good.
func (s *Store) DeleteSnapshot(id, snapshot string) (*Map, error) {
	m, err := s.change(id, func(m *Map) error {
		i := m.snapshot(snapshot)
		if i < 0 {
			return bad("there is no such snapshot")
		}
		m.Snapshots = slices.Delete(m.Snapshots, i, i+1)
		return nil
	})
	if err == nil {
		os.Remove(s.path(id, "snapshots", snapshot+".r32"))
		os.Remove(s.path(id, "snapshots", snapshot+".layers"))
		_, err = s.change(id, s.sweep)
	}
	return m, err
}

// Edit applies a patch as one undo step. rev is the revision the edit was made
// on; if the map has moved on, nothing changes and ErrConflict is returned.
func (s *Store) Edit(id string, rev int, label string, p *Patch) (*Map, error) {
	return s.change(id, func(m *Map) error {
		if rev != m.Rev {
			return ErrConflict
		}
		before, err := s.before(m, p)
		if err != nil || len(p.Tiles) == 0 {
			return err
		}
		layers, size, err := s.forStroke(m)
		if err != nil {
			return err
		}
		return s.record(m, label, before, p, layers, size)
	})
}

// Replace puts new heights in a map as one undo step, and nothing on top of
// them. from is how they were generated, if they were.
func (s *Store) Replace(id string, rev int, label string, h *terrain.Map, from *terrain.Params) (*Map, error) {
	m, _, err := s.Restack(context.Background(), id, rev, func(t *Stack) (string, error) {
		return label, t.Replace(h, groundName(from), from, 0, false)
	})
	return m, err
}

// before gives what is at a patch's tiles now. It takes protected ground, and
// tiles that wouldn't change, out of the patch.
func (s *Store) before(m *Map, after *Patch) (*Patch, error) {
	file, err := os.Open(s.path(m.ID, "heights.r32"))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	before, err := readPatch(file, m.Size, after.Tiles)
	if err != nil {
		return nil, err
	}
	if err := s.protect(m, before, after); err != nil {
		return nil, err
	}
	dropSame(before, after)
	return before, nil
}

// record makes a change that can be undone. size is how large the files are
// that were written for its layers.
func (s *Store) record(m *Map, label string, before, after *Patch, layers []Layer, size int64) error {
	step := Step{ID: m.NextStep, Label: label, Time: time.Now().UTC(), Bytes: int64(2*len(after.Data)) + size}
	err := writeFile(s.stepPath(m, step.ID), func(w io.Writer) error {
		if err := before.Write(w); err != nil {
			return err
		}
		_, err := w.Write(after.Data)
		return err
	})
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(layers, m.Layers) {
		step.Layers = true
		if err := s.writeJSON(s.stepPath(m, step.ID)+".layers", layerChange{m.Layers, layers}); err != nil {
			return err
		}
		m.setLayers(layers)
	}
	drop := slices.Clone(m.History[m.Done:]) // a new change ends what could be redone
	m.History = append(m.History[:m.Done:m.Done], step)
	total := int64(0)
	for i := len(m.History) - 1; i >= 0; i-- {
		total += m.History[i].Bytes
		if i < len(m.History)-1 && (total > maxHistory || len(m.History)-i > maxSteps) {
			drop = append(drop, m.History[:i+1]...)
			m.History = slices.Clone(m.History[i+1:])
			break
		}
	}
	m.Done, m.NextStep = len(m.History), step.ID+1
	if err := s.move(m, after, step.ID, false); err != nil {
		return err
	}
	for _, d := range drop {
		os.Remove(s.stepPath(m, d.ID))
		os.Remove(s.stepPath(m, d.ID) + ".layers")
	}
	if !slices.ContainsFunc(drop, func(d Step) bool { return d.Layers }) {
		return nil
	}
	return s.sweep(m)
}

func (m *Map) setLayers(layers []Layer) {
	m.Layers = layers
	m.Generated = layers[0].From
}

// move records what is about to happen, then writes the heights.
func (s *Store) move(m *Map, p *Patch, step int, undo bool) error {
	m.Rev++
	m.Updated = time.Now().UTC()
	m.Last = &lastStep{step, undo}
	if err := s.write(s.path(m.ID), m); err != nil {
		return err
	}
	return s.applyTo(m, p)
}

func (s *Store) applyTo(m *Map, p *Patch) error {
	file, err := os.OpenFile(s.path(m.ID, "heights.r32"), os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := p.apply(file, m.Size); err != nil {
		return err
	}
	return file.Sync()
}

func (s *Store) stepPath(m *Map, step int) string {
	return s.path(m.ID, "history", strconv.Itoa(step))
}

func (s *Store) readStep(m *Map, step int) (before, after *Patch, err error) {
	b, err := os.ReadFile(s.stepPath(m, step))
	if err != nil {
		return nil, nil, err
	}
	r := bytes.NewReader(b)
	before, err = readTiles(r, m.Size)
	if err != nil {
		return nil, nil, err
	}
	data := b[len(b)-r.Len():]
	n := len(before.Tiles) * tileBytes
	if len(data) != 2*n {
		return nil, nil, fmt.Errorf("map %s: undo step %d is damaged", m.ID, step)
	}
	before.Data = data[:n]
	return before, &Patch{Tiles: before.Tiles, Data: data[n:]}, nil
}

// Undo takes back the latest step, or with redo puts the next one back. It
// returns the tiles that changed.
func (s *Store) Undo(id string, rev int, redo bool) (*Map, *Patch, error) {
	var changed *Patch
	m, err := s.change(id, func(m *Map) error {
		if rev != m.Rev {
			return ErrConflict
		}
		i := m.Done - 1
		if redo {
			i = m.Done
		}
		if i < 0 {
			return bad("there is nothing to undo")
		}
		if i >= len(m.History) {
			return bad("there is nothing to redo")
		}
		before, after, err := s.readStep(m, m.History[i].ID)
		if err != nil {
			return err
		}
		changed = before
		m.Done = i
		if redo {
			changed = after
			m.Done = i + 1
		}
		if m.History[i].Layers {
			c, err := readJSON[layerChange](s.stepPath(m, m.History[i].ID) + ".layers")
			if err != nil {
				return err
			}
			if redo {
				m.setLayers(c.After)
			} else {
				m.setLayers(c.Before)
			}
		}
		return s.move(m, changed, m.History[i].ID, !redo)
	})
	return m, changed, err
}
