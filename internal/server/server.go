// Package server serves the web app and generates maps for it.
package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/locodarwin/opensim-terrain/internal/store"
	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// maxBusy bounds memory: work on a 4096 map can take a few times 64 MiB.
const maxBusy = 4

type server struct {
	store   *store.Store
	uploads uploads
	jobs    jobs
	gifts   gifts
	turns   sync.Map // of *sync.Mutex, by region
	version Version
	busy    chan struct{} // held by requests that work on whole maps
}

// Version says which app this is.
type Version struct {
	Number string `json:"version"`
	Commit string `json:"commit,omitempty"` // if it was built from a repository
	Date   string `json:"date,omitempty"`   // of the commit
}

func (s *server) about(w http.ResponseWriter, _ *http.Request) error { return sendJSON(w, s.version) }

// New returns the app's handler, which keeps maps in st. With a password,
// every request except the health check needs it; the user name is ignored.
func New(files fs.FS, st *store.Store, password string, version Version) (http.Handler, error) {
	static, err := loadStatic(files)
	if err != nil {
		return nil, err
	}
	s := &server{store: st, uploads: uploads{dir: st.TempDir()}, busy: make(chan struct{}, maxBusy), version: version}
	app := http.NewServeMux()
	app.Handle("GET /", static)
	app.HandleFunc("GET /api/terrain.r32", s.terrain)
	s.routes(app)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("GET /give/{key}/{name}", s.gifts.give) // simulators have no password
	// Other websites open in the same browser must not be able to change maps.
	mux.Handle("/", http.NewCrossOriginProtection().Handler(requirePassword(password, app)))
	return mux, nil
}

// enter waits for a turn to do heavy work. It is false if the browser left.
func (s *server) enter(r *http.Request) bool {
	select {
	case s.busy <- struct{}{}:
		return true
	case <-r.Context().Done():
		return false
	}
}

func (s *server) leave() { <-s.busy }

func requirePassword(password string, next http.Handler) http.Handler {
	if password == "" {
		return next
	}
	want := sha256.Sum256([]byte(password))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, given, _ := r.BasicAuth()
		got := sha256.Sum256([]byte(given))
		if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="OpenSim Terrain", charset="UTF-8"`)
			http.Error(w, "a password is needed", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// terrain sends a generated map. The body is a .r32 file: what the browser
// draws and what OpenSim loads are the same bytes.
func (s *server) terrain(w http.ResponseWriter, r *http.Request) {
	p, err := parseParams(r.URL.Query())
	if err == nil {
		err = p.Check()
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if !s.enter(r) {
		return
	}
	defer s.leave()
	m, err := terrain.Generate(r.Context(), p)
	if err != nil {
		return // the browser went away
	}
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Length", strconv.Itoa(len(m.Heights)*4))
	h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%d-%d.r32"`, p.Kind, p.Size, p.Seed))
	h.Set("Cache-Control", "no-store")
	if err := m.WriteR32(w); err != nil && r.Context().Err() == nil {
		log.Printf("sending a map: %v", err)
	}
}

func parseParams(q url.Values) (terrain.Params, error) {
	p := terrain.Params{Kind: q.Get("kind"), Step: 1}
	var firstErr error
	number := func(name string, parse func(string) error) {
		if err := parse(q.Get(name)); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("%s is not a valid number", name)
		}
	}
	float := func(name string, to *float64) {
		number(name, func(s string) (err error) { *to, err = strconv.ParseFloat(s, 64); return })
	}
	number("size", func(s string) (err error) { p.Size, err = strconv.Atoi(s); return })
	number("seed", func(s string) error {
		n, err := strconv.ParseUint(s, 10, 32)
		p.Seed = n
		return err
	})
	float("min", &p.Min)
	float("max", &p.Max)
	float("feature", &p.Feature)
	float("roughness", &p.Roughness)
	if q.Has("east") {
		float("east", &p.East)
	}
	if q.Has("north") {
		float("north", &p.North)
	}
	if q.Has("shore") {
		float("shore", &p.Shore)
	}
	if q.Has("angle") {
		float("angle", &p.Angle)
	}
	if q.Has("count") {
		number("count", func(s string) (err error) { p.Count, err = strconv.Atoi(s); return })
	}
	p.Sides, p.Sketch = q.Get("sides"), q.Get("sketch")
	if c := q.Get("curve"); c != "" {
		for _, v := range strings.Split(c, ",") {
			number("curve", func(string) error {
				f, err := strconv.ParseFloat(v, 64)
				p.Curve = append(p.Curve, f)
				return err
			})
		}
	}
	if q.Has("step") {
		number("step", func(s string) (err error) { p.Step, err = strconv.Atoi(s); return })
	}
	return p, firstErr
}

type asset struct {
	mime, etag  string
	plain, gzip []byte
}

// loadStatic compresses the embedded files once, at start.
func loadStatic(files fs.FS) (http.Handler, error) {
	assets := map[string]asset{}
	err := fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		if _, err := z.Write(body); err != nil {
			return err
		}
		if err := z.Close(); err != nil {
			return err
		}
		kind := mime.TypeByExtension(path.Ext(name))
		if path.Ext(name) == ".js" {
			kind = "text/javascript; charset=utf-8" // some systems register another type
		}
		sum := sha256.Sum256(body)
		assets["/"+name] = asset{kind, `"` + hex.EncodeToString(sum[:8]) + `"`, body, b.Bytes()}
		return nil
	})
	if err != nil {
		return nil, err
	}
	assets["/"] = assets["/index.html"]
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, ok := assets[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		h := w.Header()
		h.Set("Content-Type", a.mime)
		h.Set("ETag", a.etag)
		h.Set("Cache-Control", "no-cache") // ask each time, so an upgrade shows at once
		h.Set("Vary", "Accept-Encoding")
		h.Set("X-Content-Type-Options", "nosniff")
		if r.Header.Get("If-None-Match") == a.etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		body := a.plain
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			h.Set("Content-Encoding", "gzip")
			body = a.gzip
		}
		h.Set("Content-Length", strconv.Itoa(len(body)))
		w.Write(body)
	}), nil
}
