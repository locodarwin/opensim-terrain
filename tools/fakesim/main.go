// fakesim runs a stand-in for a simulator, to try the app's grid features
// without OpenSim. It has the regions Harbour (256 m) and Uplands (512 m), and
// the password "sesame".
package main

import (
	"flag"
	"log"
	"net/http"

	"github.com/locodarwin/opensim-terrain/internal/opensim/fakesim"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:9000", "address to listen on")
	dir := flag.String("dir", ".", "folder that relative paths are in")
	flag.Parse()
	sim := fakesim.New("sesame", *dir, map[string]int{"Harbour": 256, "Uplands": 512})
	log.Printf("a stand-in simulator is at http://%s/", *addr)
	log.Fatal(http.ListenAndServe(*addr, sim))
}
