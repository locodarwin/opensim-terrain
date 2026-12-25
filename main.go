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
	"syscall"
	"time"

	"github.com/locodarwin/opensim-terrain/internal/server"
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
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Usage: opensim-terrain [-addr host:port]\n\n"+
			"Set TERRAIN_PASSWORD to ask visitors for a password.\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	password := os.Getenv("TERRAIN_PASSWORD")
	handler, err := server.New(web.Files, password)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	log.Printf("opensim-terrain is at http://%s/", ln.Addr())
	if tcp, ok := ln.Addr().(*net.TCPAddr); ok && !tcp.IP.IsLoopback() && password == "" {
		log.Print("anyone who can reach this address can use it: set TERRAIN_PASSWORD to ask for a password")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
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
