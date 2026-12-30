package main

import (
	"bufio"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTheDesktopPortStaysTheSame(t *testing.T) {
	dir := t.TempDir()
	listen := func() (string, io.Closer) {
		t.Helper()
		ln, err := listenDesktop(dir)
		if err != nil {
			t.Fatal(err)
		}
		return ln.Addr().String(), ln
	}
	first, ln := listen()
	other, ln2 := listen() // the port is taken
	if first == other {
		t.Fatal("two on one port")
	}
	ln.Close()
	ln2.Close()
	again, ln := listen()
	ln.Close()
	if again != other {
		t.Errorf("%s, then %s", other, again)
	}
}

// As the desktop app does it.
func TestDesktopStopsWithItsInput(t *testing.T) {
	program := filepath.Join(t.TempDir(), "terrain.exe")
	if out, err := exec.Command("go", "build", "-o", program, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	cmd := exec.Command(program, "-desktop", "-data", t.TempDir())
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	window, err := url.Parse(strings.TrimSpace(line))
	if err != nil || window.Hostname() != "127.0.0.1" || len(window.Query().Get("key")) < 20 {
		t.Fatalf("the window's address is %q", line)
	}
	res, err := http.Get("http://" + window.Host + "/")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Errorf("a stranger gets %d", res.StatusCode)
	}
	in.Close()
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	select {
	case err := <-ended:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(8 * time.Second):
		t.Error("it runs on after its input ended")
	}
}
