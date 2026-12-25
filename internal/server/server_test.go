package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/locodarwin/opensim-terrain/internal/store"
	"github.com/locodarwin/opensim-terrain/web"
)

const hills = "/api/terrain.r32?kind=hills&size=256&seed=3&min=10&max=60&feature=128&roughness=0.5"

func handler(t *testing.T, password string) http.Handler {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(web.Files, st, password, Version{Number: "1.2.3"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func get(t *testing.T, password, path string, change ...func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	h := handler(t, password)
	r := httptest.NewRequest("GET", path, nil)
	for _, f := range change {
		f(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestTerrainIsAnR32File(t *testing.T) {
	w := get(t, "", hills)
	if w.Code != 200 || w.Body.Len() != 256*256*4 {
		t.Fatalf("status %d, %d bytes", w.Code, w.Body.Len())
	}
	if d := w.Header().Get("Content-Disposition"); !strings.Contains(d, `"hills-256-3.r32"`) {
		t.Errorf("named %s", d)
	}
	if n := get(t, "", hills+"&step=4").Body.Len(); n != 64*64*4 {
		t.Errorf("the preview is %d bytes", n)
	}
}

func TestBadRequestsSayWhy(t *testing.T) {
	for path, want := range map[string]string{
		strings.Replace(hills, "size=256", "size=257", 1): "multiple of 256",
		strings.Replace(hills, "seed=3", "seed=x", 1):     "seed is not a valid number",
		strings.Replace(hills, "max=60", "max=NaN", 1):    "heights must be",
	} {
		if w := get(t, "", path); w.Code != 400 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %q", path, w.Code, w.Body)
		}
	}
}

func TestPassword(t *testing.T) {
	auth := func(p string) func(*http.Request) {
		return func(r *http.Request) { r.SetBasicAuth("anyone", p) }
	}
	for _, path := range []string{"/", hills} {
		if c := get(t, "secret", path).Code; c != 401 {
			t.Errorf("%s without a password: %d", path, c)
		}
		if c := get(t, "secret", path, auth("wrong")).Code; c != 401 {
			t.Errorf("%s with a wrong password: %d", path, c)
		}
		if c := get(t, "secret", path, auth("secret")).Code; c != 200 {
			t.Errorf("%s with the password: %d", path, c)
		}
	}
	if c := get(t, "secret", "/healthz").Code; c != 200 {
		t.Errorf("health check: %d", c)
	}
}

func TestStaticFiles(t *testing.T) {
	for _, path := range []string{"/", "/app.js", "/view.js", "/tiles.js", "/style.css", "/vendor/three.module.js"} {
		if w := get(t, "", path); w.Code != 200 || w.Body.Len() == 0 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	if c := get(t, "", "/nothing").Code; c != 404 {
		t.Errorf("a missing file gave %d", c)
	}
	etag := get(t, "", "/app.js").Header().Get("ETag")
	if c := get(t, "", "/app.js", func(r *http.Request) { r.Header.Set("If-None-Match", etag) }).Code; c != 304 {
		t.Errorf("an unchanged file gave %d", c)
	}
}

// withPassword sends the password along with every request.
func withPassword(h http.Handler, password string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.SetBasicAuth("", password)
		h.ServeHTTP(w, r)
	})
}
