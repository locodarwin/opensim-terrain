package server

import (
	"context"
	"math"
	"net/http"
	"sync"
	"sync/atomic"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// jobs says how far along slow requests are. The browser picks a name for a
// request and asks about it by that name while it waits.
type jobs struct {
	mu   sync.Mutex
	done map[string]*atomic.Uint64 // the bits of a float64 from 0 to 1
}

// follow makes work done with the context it returns tell about r's job, if it
// has a name. The caller has to call the function that comes with it.
func (j *jobs) follow(r *http.Request) (context.Context, func()) {
	name := r.URL.Query().Get("job")
	if name == "" || len(name) > 64 {
		return r.Context(), func() {}
	}
	share := new(atomic.Uint64)
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.done == nil {
		j.done = map[string]*atomic.Uint64{}
	}
	j.done[name] = share
	ctx := terrain.Track(r.Context(), func(v float64) {
		for {
			was := share.Load()
			if math.Float64frombits(was) >= v || share.CompareAndSwap(was, math.Float64bits(v)) {
				return
			}
		}
	})
	return ctx, func() {
		j.mu.Lock()
		defer j.mu.Unlock()
		if j.done[name] == share {
			delete(j.done, name)
		}
	}
}

// job answers how much of a job is done. One that isn't known counts as not
// begun: it may be waiting, or finished a moment ago.
func (s *server) job(w http.ResponseWriter, r *http.Request) error {
	s.jobs.mu.Lock()
	share := s.jobs.done[r.PathValue("name")]
	s.jobs.mu.Unlock()
	v := 0.0
	if share != nil {
		v = math.Float64frombits(share.Load())
	}
	return sendJSON(w, map[string]float64{"done": v})
}
