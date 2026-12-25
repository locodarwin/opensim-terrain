package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/locodarwin/opensim-terrain/internal/format"
	"github.com/locodarwin/opensim-terrain/internal/opensim"
	"github.com/locodarwin/opensim-terrain/internal/store"
	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// A region takes a map in one of two ways. If its machine sees a folder that
// this app sees too, it loads a .r32 file from there, and terrain can come back
// the same way. Otherwise it gets a link that works once and loads a .ter file
// from it: OpenSim can't load its other formats from a link. Nothing can be
// fetched then, so the backup stays on the region's machine.

// ---- Links that work without a password

// gifts are files that a simulator may fetch: whoever has the link gets it.
type gifts struct {
	mu   sync.Mutex
	open map[string]*gift
}

type gift struct {
	body  []byte
	taken bool
}

// offer makes a link's path. The caller has to call done to end it. taken says
// whether anyone followed the link.
func (g *gifts) offer(name string, body []byte) (path string, taken func() bool, done func()) {
	key := rand.Text()
	it := &gift{body: body}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.open == nil {
		g.open = map[string]*gift{}
	}
	g.open[key] = it
	return "/give/" + key + "/" + name, func() bool {
			g.mu.Lock()
			defer g.mu.Unlock()
			return it.taken
		}, func() {
			g.mu.Lock()
			defer g.mu.Unlock()
			delete(g.open, key)
		}
}

func (g *gifts) give(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	it := g.open[r.PathValue("key")]
	if it != nil {
		it.taken = true
	}
	g.mu.Unlock()
	if it == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(len(it.body))) // OpenSim wants to know
	w.Header().Set("Cache-Control", "no-store")
	w.Write(it.body)
}

// ---- The list

// simView is what the browser is told about a simulator: not the password.
type simView struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Address  string         `json:"address"`
	Password bool           `json:"password"` // it has one
	Folder   string         `json:"folder"`
	App      string         `json:"app"`
	Regions  []store.Region `json:"regions"`
	Backups  []store.Backup `json:"backups"`
}

func viewSim(v *store.Sim) simView {
	return simView{v.ID, v.Name, v.Address, v.Password != "", v.Folder, v.App, v.Regions, append([]store.Backup{}, v.Backups...)}
}

func (s *server) grid(w http.ResponseWriter, _ *http.Request) error {
	all, err := s.store.Sims()
	if err != nil {
		return err
	}
	out := struct {
		Share string    `json:"share"`
		Sims  []simView `json:"sims"`
	}{s.store.Share(), make([]simView, len(all))}
	for i, v := range all {
		out.Sims[i] = viewSim(v)
	}
	return sendJSON(w, out)
}

type simBody struct {
	Name     string         `json:"name"`
	Address  string         `json:"address"`
	Password *string        `json:"password"` // nil keeps the one it has
	Folder   string         `json:"folder"`
	App      string         `json:"app"`
	Regions  []store.Region `json:"regions"`
}

func (b simBody) sim() store.Sim {
	v := store.Sim{Name: b.Name, Address: b.Address, Folder: b.Folder, App: b.App, Regions: b.Regions}
	if b.Password != nil {
		v.Password = *b.Password
	}
	return v
}

func (s *server) addSim(w http.ResponseWriter, r *http.Request) error {
	var body simBody
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	v, err := s.store.AddSim(body.sim())
	if err != nil {
		return err
	}
	return sendJSON(w, viewSim(v))
}

func (s *server) setSim(w http.ResponseWriter, r *http.Request) error {
	var body simBody
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	v, err := s.store.SetSim(r.PathValue("id"), body.sim(), body.Password)
	if err != nil {
		return err
	}
	return sendJSON(w, viewSim(v))
}

func (s *server) deleteSim(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.DeleteSim(r.PathValue("id")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- Talking to it

// regionState is how a region answers.
type regionState struct {
	Name    string `json:"name"`
	People  *int   `json:"people"` // nil if the simulator won't say
	Size    int    `json:"size,omitempty"`
	Problem string `json:"problem,omitempty"`
}

func inWords(err error) string {
	var e opensim.Error
	if errors.As(err, &e) || errors.Is(err, opensim.ErrNoMethod) {
		return err.Error()
	}
	return ""
}

// people asks who is in a region. It is nil if the simulator won't say.
func people(ctx context.Context, a opensim.Admin, region string) (*int, error) {
	n, err := a.People(ctx, region)
	if errors.Is(err, opensim.ErrNoMethod) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// look asks after one region, quickly.
func (s *server) look(w http.ResponseWriter, r *http.Request) error {
	v, region, err := s.target(r)
	if err != nil {
		return err
	}
	n, err := people(r.Context(), v.Admin(), region.Name)
	if err != nil {
		return err
	}
	return sendJSON(w, regionState{Name: region.Name, People: n, Size: region.Size})
}

func (s *server) target(r *http.Request) (*store.Sim, store.Region, error) {
	v, err := s.store.Sim(r.PathValue("id"))
	if err != nil {
		return nil, store.Region{}, err
	}
	region, err := v.Region(r.PathValue("region"))
	return v, region, err
}

// testSim tries everything that sending needs, without changing any region.
func (s *server) testSim(w http.ResponseWriter, r *http.Request) error {
	v, err := s.store.Sim(r.PathValue("id"))
	if err != nil {
		return err
	}
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	ctx, a := r.Context(), v.Admin()
	out := struct {
		Version string        `json:"version"`
		Regions []regionState `json:"regions"`
		Problem string        `json:"problem,omitempty"` // with the simulator, or the way files go
		Sim     simView       `json:"sim"`
	}{Regions: []regionState{}}
	if out.Version, err = a.Version(ctx); err != nil && !errors.Is(err, opensim.ErrNoMethod) {
		if out.Problem = inWords(err); out.Problem == "" {
			return err
		}
		out.Sim = viewSim(v)
		return sendJSON(w, out)
	}
	sizes := map[string]int{}
	for _, region := range v.Regions {
		state := regionState{Name: region.Name, Size: region.Size}
		state.People, err = people(ctx, a, region.Name)
		if err == nil && v.Folder != "" && out.Problem == "" {
			var h *terrain.Map
			if h, err = s.fetchFrom(ctx, v, region.Name); err == nil {
				state.Size, sizes[region.Name] = h.W, h.W
			} else if errors.As(err, new(folderError)) {
				out.Problem, err = err.Error(), nil
			}
		}
		if err == nil && v.Folder == "" && out.Problem == "" {
			out.Problem, err = s.tryLink(ctx, v, region.Name)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if state.Problem = inWords(err); state.Problem == "" {
				return err
			}
		}
		out.Regions = append(out.Regions, state)
	}
	if v, err = s.store.SetSizes(v.ID, sizes); err != nil {
		return err
	}
	out.Sim = viewSim(v)
	return sendJSON(w, out)
}

// tryLink sees whether the simulator can follow a link to this app. It offers
// a kind of file that no region loads, so the terrain stays as it is.
func (s *server) tryLink(ctx context.Context, v *store.Sim, region string) (string, error) {
	path, taken, done := s.gifts.offer("hello.txt", []byte("hello"))
	defer done()
	err := v.Admin().Load(ctx, region, v.App+path)
	if taken() || err == nil {
		return "", nil
	}
	if errors.Is(err, opensim.ErrNoMethod) {
		return "", err
	}
	return fmt.Sprintf("the simulator can't reach this app at %s", v.App), nil
}

// folderError is about the folder that both can reach.
type folderError string

func (e folderError) Error() string { return string(e) }

// fetchFrom gets a region's terrain as it is now, through the shared folder.
func (s *server) fetchFrom(ctx context.Context, v *store.Sim, region string) (*terrain.Map, error) {
	name, take, err := s.store.Borrow()
	if err != nil {
		return nil, err
	}
	err = v.Admin().Save(ctx, region, v.Path(name))
	if err != nil {
		take(ctx) // whatever did arrive goes
		return nil, err
	}
	m, err := take(ctx)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, folderError(fmt.Sprintf("the simulator saved the terrain to %s, but nothing arrived in %s: they have to be the same folder, and the simulator needs to be allowed to write there", v.Folder, s.store.Share()))
	}
	return m, nil
}

// replaced is what came of replacing a region's terrain.
type replaced struct {
	Backup  *store.Backup `json:"backup"`
	Checked bool          `json:"checked"` // the region's terrain was read back and is the same
	Most    float64       `json:"most"`    // how far the most different height is off, in metres
	Sim     simView       `json:"sim"`
}

// replaceRegion puts terrain in a region, after a backup. from is where it
// already is on the simulator's machine, if it is there.
func (s *server) replaceRegion(ctx context.Context, v *store.Sim, region store.Region, h *terrain.Map, from, what string, backup bool) (*replaced, error) {
	turn := s.turn(v.Address + " " + region.Name)
	turn.Lock()
	defer turn.Unlock()
	a, out := v.Admin(), &replaced{}
	if h != nil && h.W != region.Size {
		return nil, badRequest(fmt.Sprintf("%s is %d m and this terrain is %d m; they have to be the same size", region.Name, region.Size, h.W))
	}
	if _, err := people(ctx, a, region.Name); err != nil {
		return nil, err
	}
	if v.Folder != "" {
		// Reading it first also says for certain how large the region is.
		now, err := s.fetchFrom(ctx, v, region.Name)
		if err != nil && (backup || !errors.As(err, new(folderError))) {
			return nil, noBackup(err)
		}
		if now != nil && now.W != region.Size {
			if _, err := s.store.SetSizes(v.ID, map[string]int{region.Name: now.W}); err != nil {
				return nil, err
			}
			return nil, badRequest(fmt.Sprintf("%s turns out to be %d m and this terrain is %d m; they have to be the same size", region.Name, now.W, region.Size))
		}
		if backup {
			if out.Backup, err = s.store.AddBackup(v.ID, store.Backup{Region: region.Name, Size: region.Size, Before: what}, now); err != nil {
				return nil, err
			}
		}
	} else if backup {
		file := fmt.Sprintf("terrain-backup-%s-%s-%s.r32", plain.ReplaceAllString(region.Name, "-"), time.Now().UTC().Format("20060102-150405"), rand.Text()[:4])
		err := a.Save(ctx, region.Name, file)
		if err == nil {
			// It says that it saved even if it couldn't. Loading the file
			// again shows that it is there, and changes nothing.
			err = a.Load(ctx, region.Name, file)
		}
		if err != nil {
			return nil, noBackup(err)
		}
		if out.Backup, err = s.store.AddBackup(v.ID, store.Backup{Region: region.Name, Size: region.Size, Before: what, File: file}, nil); err != nil {
			return nil, err
		}
	}

	// From here on it is finished even if the browser leaves.
	ctx = context.WithoutCancel(ctx)
	err := s.load(ctx, v, region.Name, h, from)
	if err != nil {
		return nil, err
	}
	if v.Folder != "" && h != nil {
		if now, err := s.fetchFrom(ctx, v, region.Name); err == nil && now.W == h.W {
			for i := range h.Heights {
				out.Most = max(out.Most, math.Abs(float64(now.Heights[i])-float64(h.Heights[i])))
			}
			out.Checked = out.Most == 0
			if !out.Checked {
				return nil, badRequest(fmt.Sprintf("%s took the terrain, but isn't the same as what was sent: the most different place is off by %.2f m", region.Name, out.Most))
			}
		}
	}
	if v, err = s.store.Sim(v.ID); err != nil {
		return nil, err
	}
	out.Sim = viewSim(v)
	return out, nil
}

var plain = regexp.MustCompile(`[^A-Za-z0-9]+`)

func noBackup(err error) error {
	var e folderError
	if words := inWords(err); words != "" {
		return badRequest("no backup could be made, so the region was left as it is: " + words)
	} else if errors.As(err, &e) {
		return badRequest("no backup could be made, so the region was left as it is: " + string(e))
	}
	return err
}

func (s *server) load(ctx context.Context, v *store.Sim, region string, h *terrain.Map, from string) error {
	a := v.Admin()
	switch {
	case h == nil:
		return a.Load(ctx, region, from)
	case v.Folder != "":
		name, done, err := s.store.Lend(h.WriteR32)
		if err != nil {
			return err
		}
		defer done()
		return a.Load(ctx, region, v.Path(name))
	}
	var b bytes.Buffer
	if err := format.Outputs["ter"].Write(&b, h); err != nil {
		return err
	}
	path, taken, done := s.gifts.offer("terrain.ter", b.Bytes())
	defer done()
	err := a.Load(ctx, region, v.App+path)
	if err != nil && !taken() && inWords(err) != "" {
		return badRequest(fmt.Sprintf("the simulator couldn't get the terrain from this app at %s: %v", v.App, err))
	}
	return err
}

// turn is held while a region's terrain is replaced.
func (s *server) turn(key string) *sync.Mutex {
	m, _ := s.turns.LoadOrStore(key, &sync.Mutex{})
	return m.(*sync.Mutex)
}

func (s *server) sendToRegion(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Map      string `json:"map"`
		Snapshot string `json:"snapshot"`
		Bare     bool   `json:"withoutBackup"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	v, region, err := s.target(r)
	if err != nil {
		return err
	}
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	m, h, err := s.store.Heights(body.Map, body.Snapshot)
	if err != nil {
		return err
	}
	done, err := s.replaceRegion(r.Context(), v, region, h, "", m.Name, !body.Bare)
	if err != nil {
		return err
	}
	return sendJSON(w, done)
}

// putBack puts a backup back in its region.
func (s *server) putBack(w http.ResponseWriter, r *http.Request) error {
	v, err := s.store.Sim(r.PathValue("id"))
	if err != nil {
		return err
	}
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	b, h, err := s.store.Backup(v, r.PathValue("backup"))
	if err != nil {
		return err
	}
	region, err := v.Region(b.Region)
	if err != nil {
		return err
	}
	done, err := s.replaceRegion(r.Context(), v, region, h, b.File, "the backup from "+b.Made.Format("2 January 2006, 15:04")+" UTC", true)
	if err != nil {
		return err
	}
	return sendJSON(w, done)
}

// fetchRegion makes a new map of a region's terrain, as it is now or as a
// backup has it.
func (s *server) fetchRegion(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Backup string `json:"backup"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	v, region, err := s.target(r)
	if err != nil {
		return err
	}
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	var h *terrain.Map
	when, name := time.Now().UTC(), region.Name
	if body.Backup != "" {
		var b store.Backup
		if b, h, err = s.store.Backup(v, body.Backup); err != nil {
			return err
		}
		if h == nil {
			return badRequest("that backup is on the simulator's machine, as " + b.File)
		}
		when, name = b.Made, b.Region+", backup"
	} else {
		if v.Folder == "" {
			return badRequest("terrain can only be fetched through a folder that the simulator and this app can both reach")
		}
		if h, err = s.fetchFrom(r.Context(), v, region.Name); err != nil {
			return err
		}
		if _, err := s.store.SetSizes(v.ID, map[string]int{region.Name: h.W}); err != nil {
			return err
		}
	}
	for i, z := range h.Heights {
		if !(z >= terrain.MinHeight && z <= terrain.MaxHeight) { // not a number, or beyond what this app edits
			h.Heights[i] = float32(max(terrain.MinHeight, min(terrain.MaxHeight, float64(z))))
			if z != z {
				h.Heights[i] = 0
			}
		}
	}
	m, err := s.store.Create(name, h, 20, nil)
	if err != nil {
		return err
	}
	notes := fmt.Sprintf("The terrain of %s on %s as it was on %s UTC.", region.Name, v.Name, when.Format("2 January 2006, 15:04"))
	m, err = s.store.SetDetails(m.ID, store.Details{Notes: &notes})
	return sendMap(w, m, err)
}
