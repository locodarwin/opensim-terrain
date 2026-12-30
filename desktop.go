package main

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// The desktop app runs this program with -desktop. It then answers only to that
// app's window, and stops when the app closes its input or dies.

const desktopHelp = "run for the desktop app: print the address of its window, and stop when the input ends"

// listenDesktop takes the port it had last time if that is free, because the
// window keeps its settings by address.
func listenDesktop(dir string) (net.Listener, error) {
	file := filepath.Join(dir, "desktop-port")
	had, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if port, err := strconv.ParseUint(strings.TrimSpace(string(had)), 10, 16); err == nil && port > 0 {
		if ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.FormatUint(port, 10))); err == nil {
			return ln, nil
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	if err := os.WriteFile(file, []byte(port+"\n"), 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}

func newWindowKey() string { return rand.Text() }
