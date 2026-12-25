// opensim-terrain generates terrain for OpenSim regions in a web browser.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/locodarwin/opensim-terrain/internal/server"
	"github.com/locodarwin/opensim-terrain/internal/store"
	"github.com/locodarwin/opensim-terrain/web"
)

func main() {
	log.SetFlags(0)
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	addr := flag.String("addr", envOr("TERRAIN_ADDR", "127.0.0.1:8347"), "address to listen on (TERRAIN_ADDR)")
	data := flag.String("data", envOr("TERRAIN_DATA", defaultData()), "folder to keep maps in (TERRAIN_DATA)")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Usage: opensim-terrain [-addr host:port] [-data folder]\n\n"+
			"Set TERRAIN_PASSWORD to ask visitors for a password.\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	password := os.Getenv("TERRAIN_PASSWORD")
	maps, err := store.Open(*data)
	if err != nil {
		return err
	}
	handler, err := server.New(web.Files, maps, password)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	log.Printf("opensim-terrain is at http://%s/ and keeps maps in %s", ln.Addr(), *data)
	if tcp, ok := ln.Addr().(*net.TCPAddr); ok && !tcp.IP.IsLoopback() && password == "" {
		log.Print("anyone who can reach this address can use it: set TERRAIN_PASSWORD to ask for a password")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() { // empty the trash of old maps, now and twice a day
		for ctx.Err() == nil {
			if err := maps.Purge(time.Now()); err != nil {
				log.Printf("emptying the trash: %v", err)
			}
			select {
			case <-ctx.Done():
			case <-time.After(12 * time.Hour):
			}
		}
	}()
	go func() {
		<-ctx.Done()
		grace, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(grace)
	}()
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

// defaultData is where a program's data usually goes on this system.
func defaultData() string {
	const name = "opensim-terrain"
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "windows" {
		return filepath.Join(envOr("LOCALAPPDATA", home), name)
	}
	return filepath.Join(envOr("XDG_DATA_HOME", filepath.Join(home, ".local", "share")), name)
}
