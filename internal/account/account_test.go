package account

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func init() { rounds = 10 }

func book(t *testing.T) (*Book, string) {
	t.Helper()
	dir := t.TempDir()
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return b, dir
}

func TestSigningIn(t *testing.T) {
	b, dir := book(t)
	if list, _ := b.List(); len(list) != 0 {
		t.Fatal("a new folder has accounts")
	}
	ann, err := b.Add(" Ann ", "correct horse")
	if err != nil || !ann.First || ann.Name != "Ann" {
		t.Fatalf("%+v, %v", ann, err)
	}
	bob, err := b.Add("Bob", "battery staple")
	if err != nil || bob.First {
		t.Fatalf("%+v, %v", bob, err)
	}
	if _, err := b.Add("ANN", "something else"); err == nil {
		t.Error("two accounts can have the same name")
	}
	for _, short := range []string{"", "1234567"} {
		if _, err := b.Add("Eve", short); err == nil {
			t.Errorf("%q is a good password", short)
		}
	}
	for _, try := range [][2]string{{"Ann", "battery staple"}, {"Nobody", "correct horse"}, {"Ann", ""}, {"", ""}} {
		if _, err := b.SignIn(try[0], try[1]); !errors.Is(err, ErrWrong) {
			t.Errorf("%v signs in: %v", try, err)
		}
	}
	got, err := b.SignIn("ann", "correct horse")
	if err != nil || got.ID != ann.ID {
		t.Fatal(err)
	}

	now := time.Now()
	token, err := b.Session(got, now)
	if err != nil {
		t.Fatal(err)
	}
	who := func(b *Book, token string, at time.Time) string {
		a, err := b.Who(token, at)
		if err != nil {
			t.Fatal(err)
		}
		if a == nil {
			return ""
		}
		return a.Name
	}
	if who(b, token, now) != "Ann" || who(b, token, now.Add(29*24*time.Hour)) != "Ann" {
		t.Error("the session doesn't work")
	}
	other := bob.ID + token[strings.Index(token, "."):]
	longer := strings.Replace(token, "."+strings.Split(token, ".")[1]+".", ".99999999999.", 1)
	for _, bad := range []string{"", ".", "..", token + "x", token[1:], other, longer} {
		if who(b, bad, now) != "" {
			t.Errorf("%q is a session", bad)
		}
	}
	if who(b, token, now.Add(31*24*time.Hour)) != "" {
		t.Error("the session never ends")
	}

	// Another process, such as the command line, changes the password.
	b2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if who(b2, token, now) != "Ann" {
		t.Error("the session doesn't survive a restart")
	}
	if err := b2.SetPassword("ann", "brand new one"); err != nil {
		t.Fatal(err)
	}
	if who(b, token, now) != "" {
		t.Error("the session outlives the password")
	}
	if _, err := b.SignIn("Ann", "brand new one"); err != nil {
		t.Error(err)
	}
	if info, err := os.Stat(filepath.Join(dir, "accounts.json")); err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Errorf("others can read the file: %v %v", info.Mode(), err)
	}
	if text, _ := os.ReadFile(filepath.Join(dir, "accounts.json")); strings.Contains(string(text), "brand new") {
		t.Error("the password is in the file")
	}
	if gone, err := b.Remove("bob"); err != nil || gone.ID != bob.ID {
		t.Error(err)
	}
	if _, err := b.Remove("bob"); !errors.Is(err, ErrGone) {
		t.Error(err)
	}
}

func TestKeys(t *testing.T) {
	b, dir := book(t)
	ann, _ := b.Add("Ann", "correct horse")
	key, k, err := b.AddKey(ann.ID, "nightly script")
	if err != nil || len(key) < 30 {
		t.Fatal(key, err)
	}
	if a, _ := b.Who(key, time.Now()); a == nil || a.ID != ann.ID {
		t.Error("the key doesn't work")
	}
	if a, _ := b.Who(key+"x", time.Now()); a != nil {
		t.Error("any key works")
	}
	if text, _ := os.ReadFile(filepath.Join(dir, "accounts.json")); strings.Contains(string(text), key) {
		t.Error("the key is in the file")
	}
	b.SetPassword("Ann", "another password")
	if a, _ := b.Who(key, time.Now()); a == nil {
		t.Error("a new password ends the keys")
	}
	if err := b.RemoveKey(ann.ID, k.ID); err != nil {
		t.Error(err)
	}
	if a, _ := b.Who(key, time.Now()); a != nil {
		t.Error("a removed key works")
	}
	if b.RemoveKey(ann.ID, k.ID) == nil || b.RemoveKey("x", k.ID) == nil {
		t.Error("a key can be removed twice")
	}
	if _, _, err := b.AddKey(ann.ID, " "); err == nil {
		t.Error("a key needs no name")
	}
}
