package server

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

func TestJobs(t *testing.T) {
	s := &server{}
	ask := func(name string) float64 {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/jobs/"+name, nil)
		r.SetPathValue("name", name)
		if err := s.job(w, r); err != nil {
			t.Fatal(err)
		}
		var v struct{ Done float64 }
		json.Unmarshal(w.Body.Bytes(), &v)
		return v.Done
	}
	ctx, end := s.jobs.follow(httptest.NewRequest("POST", "/api/preview?job=abc", nil))
	if ask("abc") != 0 {
		t.Error("it is under way before it began")
	}
	if _, err := terrain.Generate(ctx, terrain.Params{Kind: "hills", Size: 256, Step: 1, Max: 50, Feature: 100}); err != nil {
		t.Fatal(err)
	}
	if v := ask("abc"); math.Abs(v-1) > 0.2 {
		t.Errorf("at the end %v was done", v)
	}
	end()
	if ask("abc") != 0 || len(s.jobs.done) != 0 {
		t.Error("a finished job is still there")
	}
	if ctx, _ := s.jobs.follow(httptest.NewRequest(http.MethodPost, "/api/preview", nil)); ctx == nil || len(s.jobs.done) != 0 {
		t.Error("a request without a name was followed")
	}
}
