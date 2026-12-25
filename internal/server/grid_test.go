package server

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/locodarwin/opensim-terrain/internal/opensim/fakesim"
	"github.com/locodarwin/opensim-terrain/internal/store"
	"github.com/locodarwin/opensim-terrain/web"
)

// grid is an app and a simulator that can reach each other.
type grid struct {
	client
	sim      *fakesim.Sim
	at       string // the simulator's address
	app      string
	share    string
	password string
}

func newGrid(t *testing.T, password string) *grid {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(web.Files, st, password, Version{Number: "1.2.3"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	sim := fakesim.New("sesame & more", t.TempDir(), map[string]int{"Harbour": 256, "Uplands <1>": 512})
	app, grid0 := httptest.NewServer(h), httptest.NewServer(sim)
	t.Cleanup(app.Close)
	t.Cleanup(grid0.Close)
	return &grid{client{t, h}, sim, grid0.URL, app.URL, filepath.Join(dir, "share"), password}
}

func (g *grid) add(folder string) simView {
	g.t.Helper()
	b, _ := json.Marshal(map[string]any{"name": "Home", "address": g.at + "/", "password": "sesame & more", "folder": folder, "app": g.app,
		"regions": []map[string]any{{"name": "Harbour", "size": 256}, {"name": "Uplands <1>", "size": 256}}})
	return parse[simView](g.t, g.do("POST", "/api/grid", string(b), 200))
}

func parse[T any](t *testing.T, w *httptest.ResponseRecorder) (v T) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("%v: %s", err, w.Body)
	}
	return v
}

func (g *grid) hills(size int) mapView {
	return g.json("POST", "/api/maps", `{"name":"Hilly","water":20,"source":`+strings.Replace(hillsSource, "256", fmt.Sprint(size), 1)+`}`)
}

func most(a, b []float32) (d float64) {
	if len(a) != len(b) {
		return math.Inf(1)
	}
	for i := range a {
		d = max(d, math.Abs(float64(a[i]-b[i])))
	}
	return d
}

type tested struct {
	Version string
	Regions []regionState
	Problem string
	Sim     simView
}

func TestThroughAFolder(t *testing.T) {
	g := newGrid(t, "")
	v := g.add(g.share + "/")
	if list := g.do("GET", "/api/grid", nil, 200).Body.String(); strings.Contains(list, "sesame") || !strings.Contains(list, `"password":true`) {
		t.Errorf("the list gives the password away, or doesn't say there is one: %s", list)
	}
	at := "/api/grid/" + v.ID
	got := parse[tested](t, g.do("POST", at+"/test", nil, 200))
	if got.Problem != "" || len(got.Regions) != 2 || got.Regions[1].Size != 512 || got.Sim.Regions[1].Size != 512 || *got.Regions[0].People != 0 || !strings.HasPrefix(got.Version, "OpenSim 0.9.3.0") {
		t.Fatalf("%+v", got)
	}
	m, before := g.hills(256), g.sim.Get("Harbour")
	send := fmt.Sprintf(`{"map":%q}`, m.ID)
	r := parse[replaced](t, g.do("POST", at+"/regions/Harbour/send", send, 200))
	if !r.Checked || r.Backup == nil || r.Backup.Before != "Hilly" || r.Backup.File != "" || len(r.Sim.Backups) != 1 {
		t.Errorf("%+v", r)
	}
	if !slices.Equal(g.sim.Get("Harbour"), g.heights(m.ID)) {
		t.Error("the region has something else")
	}
	if left, _ := os.ReadDir(g.share); len(left) != 0 {
		t.Errorf("files were left in the shared folder: %v", left)
	}

	// Fetch it back, and the backup too.
	back := g.json("POST", at+"/regions/Harbour/fetch", `{}`)
	if back.Name != "Harbour" || back.Size != 256 || !slices.Equal(g.heights(back.ID), g.heights(m.ID)) || !strings.Contains(back.Notes, "Harbour on Home") {
		t.Errorf("%+v", back)
	}
	old := g.json("POST", at+"/regions/Harbour/fetch", fmt.Sprintf(`{"backup":%q}`, r.Backup.ID))
	if !slices.Equal(g.heights(old.ID), before) {
		t.Error("the backup isn't what was there")
	}
	r = parse[replaced](t, g.do("POST", at+"/backups/"+r.Backup.ID, nil, 200))
	if !slices.Equal(g.sim.Get("Harbour"), before) || len(r.Sim.Backups) != 2 {
		t.Error("the backup wasn't put back, or what it replaced wasn't kept")
	}
	name := "/regions/" + strings.NewReplacer(" ", "%20", "<", "%3C", ">", "%3E").Replace("Uplands <1>")
	if b := g.do("POST", at+name+"/send", send, 400).Body.String(); !strings.Contains(b, "512 m and this terrain is 256 m") {
		t.Error(b)
	}
	g.do("POST", at+name+"/send", fmt.Sprintf(`{"map":%q}`, g.hills(512).ID), 200)

	// Only so many are kept, for each region.
	for range 21 {
		r = parse[replaced](t, g.do("POST", at+"/regions/Harbour/send", send, 200))
	}
	files, _ := os.ReadDir(filepath.Join(g.share, "..", "backups"))
	if len(r.Sim.Backups) != 21 || len(files) != 21 {
		t.Errorf("%d backups are listed and %d are there", len(r.Sim.Backups), len(files))
	}
	g.do("DELETE", at, nil, 204)
	if files, _ := os.ReadDir(filepath.Join(g.share, "..", "backups")); len(files) != 0 {
		t.Error("backups of a deleted simulator are still there")
	}
	g.do("POST", at+"/test", nil, 404)
}

func TestThroughALink(t *testing.T) {
	g := newGrid(t, "visitors only")
	g.h = withPassword(g.h, "visitors only")
	v := g.add("")
	at := "/api/grid/" + v.ID
	before := g.sim.Get("Harbour")
	if got := parse[tested](t, g.do("POST", at+"/test", nil, 200)); got.Problem != "" || got.Regions[0].Problem != "" {
		t.Fatalf("%+v", got)
	}
	if !slices.Equal(before, g.sim.Get("Harbour")) {
		t.Error("trying it out changed the region")
	}
	m := g.hills(256)
	send := fmt.Sprintf(`{"map":%q}`, m.ID)
	r := parse[replaced](t, g.do("POST", at+"/regions/Harbour/send", send, 200))
	if r.Checked || r.Backup == nil || !strings.HasPrefix(r.Backup.File, "terrain-backup-Harbour-") {
		t.Errorf("%+v", r)
	}
	if d := most(g.sim.Get("Harbour"), g.heights(m.ID)); d > 0.01 {
		t.Errorf("the region is %v m off", d)
	}
	link := g.sim.Calls[len(g.sim.Calls)-1]
	link = link[strings.Index(link, "/give/"):]
	g.do("GET", link, nil, 404) // it is over
	g.do("POST", at+"/regions/Harbour/fetch", `{}`, 400)
	g.do("POST", at+"/regions/Harbour/fetch", fmt.Sprintf(`{"backup":%q}`, r.Backup.ID), 400)
	g.do("POST", at+"/backups/"+r.Backup.ID, nil, 200)
	if !slices.Equal(before, g.sim.Get("Harbour")) {
		t.Error("the backup wasn't put back")
	}

	// A simulator that can't write its backup doesn't say so.
	g.sim.Dir = "/nowhere/at/all"
	if b := g.do("POST", at+"/regions/Harbour/send", send, 400).Body.String(); !strings.Contains(b, "no backup could be made, so the region was left as it is") {
		t.Error(b)
	}
	if !slices.Equal(before, g.sim.Get("Harbour")) {
		t.Error("the region was changed without a backup")
	}
	g.do("POST", at+"/regions/Harbour/send", fmt.Sprintf(`{"map":%q,"withoutBackup":true}`, m.ID), 200)
}

func TestWhenTheGridSaysNo(t *testing.T) {
	g := newGrid(t, "")
	v := g.add(g.share)
	at, m := "/api/grid/"+v.ID, g.hills(256)
	send := fmt.Sprintf(`{"map":%q}`, m.ID)
	was := g.sim.Get("Harbour")
	says := func(method, path, body string, code int, words string) {
		t.Helper()
		if b := g.do(method, path, body, code).Body.String(); !strings.Contains(b, words) {
			t.Errorf("%s doesn't say %q", b, words)
		}
	}
	set := func(change map[string]any) string {
		all := map[string]any{"name": "Home", "address": g.at, "folder": g.share, "app": g.app, "regions": []map[string]any{{"name": "Harbour", "size": 256}}}
		for k, v := range change {
			all[k] = v
		}
		b, _ := json.Marshal(all)
		return string(b)
	}
	says("PUT", at, set(map[string]any{"address": "http://127.0.0.1:1"}), 400, "type the password again")
	g.do("PUT", at, set(nil), 200) // the password is still there
	g.do("GET", at+"/regions/Harbour", nil, 200)
	says("GET", at+"/regions/harbour", "", 400, "no region")
	g.do("PUT", at, set(map[string]any{"password": "wrong"}), 200)
	says("POST", at+"/regions/Harbour/send", send, 502, "password is wrong")
	g.do("PUT", at, set(map[string]any{"password": "sesame & more", "folder": t.TempDir()}), 200)
	says("POST", at+"/regions/Harbour/send", send, 400, "the same folder")
	if got := parse[tested](t, g.do("POST", at+"/test", nil, 200)); !strings.Contains(got.Problem, "same folder") {
		t.Errorf("%+v", got)
	}
	g.do("PUT", at, set(map[string]any{"regions": []map[string]any{{"name": "Nowhere", "size": 256}}}), 200)
	says("POST", at+"/regions/Nowhere/send", send, 502, "Region Nowhere not found")
	g.do("PUT", at, set(map[string]any{"password": "x", "address": g.app}), 200)
	says("POST", at+"/regions/Harbour/send", send, 502, "isn't a simulator")
	g.do("PUT", at, set(map[string]any{"password": "x", "address": "127.0.0.1:1"}), 200)
	says("POST", at+"/regions/Harbour/send", send, 502, "nothing answers at http://127.0.0.1:1")
	g.do("PUT", at, set(map[string]any{"password": "sesame & more", "folder": "", "app": "http://127.0.0.1:1"}), 200)
	if got := parse[tested](t, g.do("POST", at+"/test", nil, 200)); !strings.Contains(got.Problem, "can't reach this app") {
		t.Errorf("%+v", got)
	}
	says("POST", at+"/regions/Harbour/send", send, 400, "couldn't get the terrain")
	g.do("PUT", at, set(nil), 200)
	g.sim.Without = map[string]bool{"admin_get_agent_count": true, "admin_get_opensim_version": true}
	if got := parse[tested](t, g.do("POST", at+"/test", nil, 200)); got.Regions[0].People != nil || got.Regions[0].Problem != "" {
		t.Errorf("%+v", got)
	}
	g.sim.Without["admin_load_heightmap"] = true
	says("POST", at+"/regions/Harbour/send", send, 502, "doesn't allow that")
	if !slices.Equal(was, g.sim.Get("Harbour")) {
		t.Error("the region changed")
	}
	for _, change := range []map[string]any{{"address": "ftp://x"}, {"address": "http://a:b@x"}, {"regions": []int{}}, {"folder": "", "app": ""},
		{"regions": []map[string]any{{"name": "A", "size": 300}}}, {"regions": []map[string]any{{"name": "A", "size": 256}, {"name": "A", "size": 256}}}} {
		g.do("POST", "/api/grid", set(change), 400)
	}
}

// TestRealSimulator does it all with a real one. tools/regiontest/admin.sh runs
// this beside a simulator with a region called Test, 512 m.
func TestRealSimulator(t *testing.T) {
	address := os.Getenv("OPENSIM_ADDRESS")
	if address == "" {
		t.Skip("OPENSIM_ADDRESS isn't set")
	}
	g := newGrid(t, "")
	set := func(folder string) string {
		b, _ := json.Marshal(map[string]any{"name": "Real", "address": address, "password": "sesame & more", "folder": folder, "app": g.app,
			"regions": []map[string]any{{"name": "Test", "size": 512}}})
		return string(b)
	}
	at := "/api/grid/" + parse[simView](t, g.do("POST", "/api/grid", set(g.share), 200)).ID
	fetch := func() []float32 { return g.heights(g.json("POST", at+"/regions/Test/fetch", `{}`).ID) }
	before, m := fetch(), g.hills(512)
	mine, send := g.heights(m.ID), fmt.Sprintf(`{"map":%q}`, m.ID)
	for _, folder := range []string{g.share, ""} {
		g.do("PUT", at, set(folder), 200)
		got := parse[tested](t, g.do("POST", at+"/test", nil, 200))
		if got.Problem != "" || got.Regions[0].Problem != "" || got.Regions[0].Size != 512 || got.Regions[0].People == nil {
			t.Fatalf("folder %q: %+v", folder, got)
		}
		r := parse[replaced](t, g.do("POST", at+"/regions/Test/send", send, 200))
		g.do("PUT", at, set(g.share), 200)
		if d := most(fetch(), mine); d > 0.01 || (folder != "" && (d != 0 || !r.Checked)) {
			t.Errorf("folder %q: the region is %v m off", folder, d)
		}
		g.do("PUT", at, set(folder), 200)
		g.do("POST", at+"/backups/"+r.Backup.ID, nil, 200)
		g.do("PUT", at, set(g.share), 200)
		if !slices.Equal(fetch(), before) {
			t.Errorf("folder %q: the backup didn't bring back what was there", folder)
		}
	}
	if b := g.do("POST", at+"/regions/Test/send", fmt.Sprintf(`{"map":%q}`, g.hills(256).ID), 400).Body.String(); !strings.Contains(b, "same size") {
		t.Error(b)
	}
}
