// Package fakesim stands in for a simulator in tests. It answers remote admin
// the way OpenSim 0.9.3 does, its quirks included.
package fakesim

import (
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Region is a region's terrain, south row first.
type Region struct {
	Size    int
	Heights []float32
	People  int
}

// Sim is a simulator.
type Sim struct {
	Password string
	Dir      string          // what relative paths are relative to
	Without  map[string]bool // methods that aren't enabled
	Wait     time.Duration   // before it loads something

	mu      sync.Mutex
	Regions map[string]*Region
	Calls   []string
}

// New makes a simulator with a flat region of each size.
func New(password, dir string, sizes map[string]int) *Sim {
	s := &Sim{Password: password, Dir: dir, Regions: map[string]*Region{}}
	for name, size := range sizes {
		h := make([]float32, size*size)
		for i := range h {
			h[i] = 21
		}
		s.Regions[name] = &Region{Size: size, Heights: h}
	}
	return s
}

// Get returns a copy of a region's terrain.
func (s *Sim) Get(name string) []float32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]float32(nil), s.Regions[name].Heights...)
}

func (s *Sim) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var call struct {
		Method  string `xml:"methodName"`
		Members []struct {
			Name  string `xml:"name"`
			Value string `xml:"value>string"`
		} `xml:"params>param>value>struct>member"`
	}
	if r.Method != "POST" || xml.NewDecoder(r.Body).Decode(&call) != nil {
		http.NotFound(w, r)
		return
	}
	in := map[string]string{}
	for _, m := range call.Members {
		in[m.Name] = m.Value
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Calls = append(s.Calls, call.Method+" "+in["region_name"]+" "+in["filename"])
	if s.Without[call.Method] {
		answer(w, "fault", map[string]any{"faultCode": -32601, "faultString": "Requested method [" + call.Method + "] not found"})
		return
	}
	out, err := map[string]any{}, error(nil)
	if in["password"] != s.Password {
		err = fmt.Errorf("wrong password")
	} else {
		out, err = s.do(call.Method, in)
	}
	if err != nil {
		answer(w, "", map[string]any{"success": false, "error": err.Error()})
		return
	}
	out["success"] = true
	answer(w, "", out)
}

func (s *Sim) do(method string, in map[string]string) (map[string]any, error) {
	if method == "admin_get_opensim_version" {
		return map[string]any{"version": "Version: OpenSim 0.9.3.0 Nessie Dev  (SIM-0.3/0.8)"}, nil
	}
	region := s.Regions[in["region_name"]]
	if region == nil {
		return nil, fmt.Errorf("Region %s not found", in["region_name"])
	}
	file, link := in["filename"], strings.HasPrefix(in["filename"], "http")
	if !link && !filepath.IsAbs(file) {
		file = filepath.Join(s.Dir, file)
	}
	switch method {
	case "admin_get_agent_count":
		return map[string]any{"count": region.People}, nil
	case "admin_save_heightmap":
		b := make([]byte, 0, len(region.Heights)*4)
		for _, h := range region.Heights {
			b = binary.LittleEndian.AppendUint32(b, math.Float32bits(h))
		}
		os.WriteFile(file, b, 0o644) // it doesn't say if this fails
		return map[string]any{}, nil
	case "admin_load_heightmap":
		time.Sleep(s.Wait)
		if link {
			return map[string]any{}, region.fetch(file)
		}
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("unable to load heightmap: file %s not found (or permissions do not allow access", in["filename"])
		}
		if len(b) != region.Size*region.Size*4 {
			return nil, fmt.Errorf("Unable to load heightmap: wrong size, use a file with size %d x %d", region.Size, region.Size)
		}
		for i := range region.Heights {
			region.Heights[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
		}
		return map[string]any{}, nil
	}
	return nil, fmt.Errorf("the stand-in can't do %s", method)
}

// fetch loads a link. Only .ter works: OpenSim's other readers need to know
// how long the file is, which a download doesn't say.
func (r *Region) fetch(link string) error {
	res, err := http.Get(link)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("The remote server returned an error: (%d) %s.", res.StatusCode, http.StatusText(res.StatusCode))
	}
	if res.ContentLength <= 0 {
		return fmt.Errorf("%s returned an empty file", link)
	}
	if !strings.HasSuffix(link, ".ter") {
		return fmt.Errorf("Specified method is not supported.")
	}
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	at := func(i int) int { return int(int16(binary.LittleEndian.Uint16(b[i:]))) }
	size, scale, base, i := 0, 0.0, 0.0, 16
	for {
		tag := string(b[i : i+4])
		i += 4
		if tag == "ALTW" {
			scale, base = float64(at(i))/65536, float64(at(i+2))
			i += 4
			break
		}
		if tag == "SIZE" {
			size = at(i) + 1
		}
		if tag == "XPTS" {
			size = at(i)
		}
		i += 4
	}
	// A file of another size is laid over the corner without a word.
	for y := range min(size, r.Size) {
		for x := range min(size, r.Size) {
			r.Heights[y*r.Size+x] = float32(base + float64(at(i+2*(y*size+x)))*scale)
		}
	}
	return nil
}

func answer(w http.ResponseWriter, kind string, values map[string]any) {
	var b strings.Builder
	b.WriteString("<value><struct>")
	for k, v := range values {
		b.WriteString("<member><name>" + k + "</name><value>")
		switch v := v.(type) {
		case bool:
			n := 0
			if v {
				n = 1
			}
			fmt.Fprintf(&b, "<boolean>%d</boolean>", n)
		case int:
			fmt.Fprintf(&b, "<i4>%d</i4>", v)
		case string:
			b.WriteString("<string>")
			xml.EscapeText(&b, []byte(v))
			b.WriteString("</string>")
		}
		b.WriteString("</value></member>")
	}
	b.WriteString("</struct></value>")
	body := "<params><param>" + b.String() + "</param></params>"
	if kind == "fault" {
		body = "<fault>" + b.String() + "</fault>"
	}
	w.Header().Set("Content-Type", "text/xml")
	fmt.Fprint(w, `<?xml version="1.0" encoding="utf-8"?><methodResponse>`+body+`</methodResponse>`)
}
