// opensim-terrain generates terrain for OpenSim regions in a web browser.
package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/locodarwin/opensim-terrain/internal/server"
	"github.com/locodarwin/opensim-terrain/internal/store"
	"github.com/locodarwin/opensim-terrain/web"
)

// version is raised with each release.
const version = "0.19.0"

func main() {
	log.SetFlags(0)
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	addr := flag.String("addr", envOr("TERRAIN_ADDR", "127.0.0.1:8347"), "address to listen on (TERRAIN_ADDR)")
	data := flag.String("data", envOr("TERRAIN_DATA", defaultData()), "folder to keep maps in (TERRAIN_DATA)")
	share := flag.String("share", os.Getenv("TERRAIN_SHARE"), "folder that simulators can reach too, to exchange terrain (TERRAIN_SHARE; share in the data folder by default)")
	desktop := flag.Bool("desktop", false, desktopHelp)
	show := flag.Bool("version", false, "say which version this is")
	flag.Usage = func() {
		fmt.Fprint(flag.CommandLine.Output(), "Usage: opensim-terrain [-addr host:port] [-data folder]\n"+
			"       opensim-terrain [-data folder] account add|password|remove <name>\n"+
			"       opensim-terrain [-data folder] account list\n\n"+
			"Set TERRAIN_PASSWORD to ask visitors for a password, or add accounts to give\n"+
			"each person maps of their own.\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *show {
		v := about()
		fmt.Println(strings.TrimSpace("opensim-terrain " + v.Number + " " + v.Commit + " " + v.Date))
		return nil
	}

	if flag.NArg() > 0 {
		return accounts(*data, flag.Args())
	}

	password := os.Getenv("TERRAIN_PASSWORD")
	if *desktop {
		password = "" // only its own window can reach it
		if *data == defaultData() {
			*data += "-desktop" // two running copies can't share a folder
		}
	}
	maps, err := store.Open(*data)
	if err != nil {
		return err
	}
	if *share != "" {
		if err := maps.SetShare(*share); err != nil {
			return err
		}
	}
	people, err := server.NewPeople(*data, maps, *share)
	if err != nil {
		return err
	}
	named, err := people.Any()
	if err != nil {
		return err
	}
	handler, err := server.New(web.Files, maps, password, about(), people)
	if err != nil {
		return err
	}
	var ln net.Listener
	if *desktop {
		ln, err = listenDesktop(*data)
	} else {
		ln, err = net.Listen("tcp", *addr)
	}
	if err != nil {
		return err
	}
	log.Printf("opensim-terrain is at http://%s/ and keeps maps in %s", ln.Addr(), *data)
	if tcp, ok := ln.Addr().(*net.TCPAddr); ok && !tcp.IP.IsLoopback() && password == "" && !named {
		log.Print("anyone who can reach this address can use it: set TERRAIN_PASSWORD to ask for a password, or add accounts")
	}
	if named && password != "" {
		log.Print("there are accounts, so TERRAIN_PASSWORD isn't used")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *desktop {
		key := newWindowKey()
		handler = server.ForWindow(key, handler)
		fmt.Printf("http://%s/?key=%s\n", ln.Addr(), key)
		go func() {
			io.Copy(io.Discard, os.Stdin)
			stop()
		}()
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() { // empty the trash of old maps, now and twice a day
		for ctx.Err() == nil {
			all, err := people.Stores()
			for _, st := range all {
				err = errors.Join(err, st.Purge(time.Now()))
			}
			if err != nil {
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

// commit is filled in by git when it exports the source.
//
//go:embed commit.txt
var commit string

// about says which version this is, with the commit it was built from if the
// build knew.
func about() server.Version {
	v := server.Version{Number: version}
	if !strings.HasPrefix(commit, "$") {
		v.Commit, v.Date, _ = strings.Cut(strings.TrimSpace(commit), " ")
		return v
	}
	info, _ := debug.ReadBuildInfo()
	if info == nil {
		return v
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			v.Commit = s.Value[:min(8, len(s.Value))]
		case "vcs.time":
			v.Date = strings.SplitN(s.Value, "T", 2)[0]
		}
	}
	return v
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
