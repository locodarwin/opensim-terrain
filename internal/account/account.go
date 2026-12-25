// Package account keeps the people who can sign in, if there are any. Without
// accounts the app belongs to whoever can reach it.
package account

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Account is a person who can sign in.
type Account struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Salt    []byte    `json:"salt"`
	Hash    []byte    `json:"hash"`
	Rounds  int       `json:"rounds"`
	First   bool      `json:"first,omitempty"` // has the maps from before there were accounts
	Keys    []Key     `json:"keys,omitempty"`
	Created time.Time `json:"created"`
}

// Key lets a script in as an account.
type Key struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Hash    []byte    `json:"hash"`
	Created time.Time `json:"created"`
}

type file struct {
	Secret   []byte    `json:"secret"` // signs what browsers keep
	Accounts []Account `json:"accounts"`
}

// Book is the file with the accounts. Other processes may change it: it is
// read again whenever it is different.
type Book struct {
	path string

	mu   sync.Mutex
	read time.Time // when the file was last changed
	size int64
	now  file
}

// Problem is what is wrong, in words for the person.
type Problem string

func (p Problem) Error() string { return string(p) }

var (
	ErrWrong = Problem("the name or the password is wrong")
	ErrGone  = Problem("there is no such account")
)

// SessionDays is how long a browser stays signed in.
const SessionDays = 30

// rounds makes guessing slow. It can go up: each account remembers its own.
var rounds = 600_000

// Open opens the accounts in a data folder.
func Open(dir string) (*Book, error) {
	b := &Book{path: filepath.Join(dir, "accounts.json")}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b, b.refresh()
}

func (b *Book) refresh() error {
	info, err := os.Stat(b.path)
	if errors.Is(err, os.ErrNotExist) {
		b.now, b.read, b.size = file{}, time.Time{}, 0
		return nil
	}
	if err != nil {
		return err
	}
	if info.ModTime().Equal(b.read) && info.Size() == b.size {
		return nil
	}
	data, err := os.ReadFile(b.path)
	if err != nil {
		return err
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return fmt.Errorf("%s: %w", b.path, err)
	}
	b.now, b.read, b.size = f, info.ModTime(), info.Size()
	return nil
}

func (b *Book) change(f func(now *file) error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.refresh(); err != nil {
		return err
	}
	next := file{Secret: b.now.Secret, Accounts: slices.Clone(b.now.Accounts)}
	if err := f(&next); err != nil {
		return err
	}
	if len(next.Secret) == 0 {
		next.Secret = random(32)
	}
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(b.path), "accounts-*.new") // only its owner can read it
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp.Name(), b.path)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return err
	}
	b.read = time.Time{} // read it again
	return b.refresh()
}

// view calls f with the accounts as they are now.
func (b *Book) view(f func(now *file)) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.refresh(); err != nil {
		return err
	}
	f(&b.now)
	return nil
}

func random(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

func find(list []Account, name string) int {
	return slices.IndexFunc(list, func(a Account) bool { return strings.EqualFold(a.Name, name) })
}

// List lists the accounts, oldest first.
func (b *Book) List() (out []Account, err error) {
	err = b.view(func(now *file) { out = slices.Clone(now.Accounts) })
	return out, err
}

// CheckPassword says what is wrong with a new password.
func CheckPassword(password string) error {
	if len([]rune(password)) < 8 {
		return Problem("a password needs at least 8 characters")
	}
	if len(password) > 1000 {
		return Problem("that password is too long")
	}
	return nil
}

func (a *Account) setPassword(password string) error {
	if err := CheckPassword(password); err != nil {
		return err
	}
	a.Salt, a.Rounds = random(16), rounds
	hash, err := pbkdf2.Key(sha256.New, password, a.Salt, a.Rounds, 32)
	a.Hash = hash
	return err
}

// Add adds an account. The first one gets the maps that are there already.
func (b *Book) Add(name, password string) (*Account, error) {
	name = strings.TrimSpace(name)
	if n := len([]rune(name)); n == 0 || n > 60 || strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return nil, Problem("a name needs 1 to 60 characters")
	}
	a := Account{ID: hex.EncodeToString(random(8)), Name: name, Created: time.Now().UTC()}
	if err := a.setPassword(password); err != nil {
		return nil, err
	}
	return &a, b.change(func(now *file) error {
		if find(now.Accounts, name) >= 0 {
			return Problem("there is already an account called " + name)
		}
		a.First = len(now.Accounts) == 0
		now.Accounts = append(now.Accounts, a)
		return nil
	})
}

// edit changes the account that is wanted.
func (b *Book) edit(is func(a Account) bool, f func(a *Account) error) error {
	return b.change(func(now *file) error {
		i := slices.IndexFunc(now.Accounts, is)
		if i < 0 {
			return ErrGone
		}
		a := now.Accounts[i]
		a.Keys = slices.Clone(a.Keys)
		err := f(&a)
		now.Accounts[i] = a
		return err
	})
}

// Remove removes an account and returns it. Its maps stay where they are.
func (b *Book) Remove(name string) (gone *Account, err error) {
	err = b.change(func(now *file) error {
		i := find(now.Accounts, name)
		if i < 0 {
			return ErrGone
		}
		a := now.Accounts[i]
		gone = &a
		now.Accounts = slices.Delete(now.Accounts, i, i+1)
		return nil
	})
	return gone, err
}

// SetPassword changes a password, which signs the account out everywhere.
func (b *Book) SetPassword(name, password string) error {
	return b.edit(func(a Account) bool { return strings.EqualFold(a.Name, name) }, func(a *Account) error { return a.setPassword(password) })
}

// matches is slow on purpose.
func (a *Account) matches(password string) bool {
	hash, err := pbkdf2.Key(sha256.New, password, a.Salt, a.Rounds, 32)
	return err == nil && len(a.Hash) == len(hash) && subtle.ConstantTimeCompare(hash, a.Hash) == 1
}

// SignIn checks a name and a password. It takes as long for a name that isn't
// there, so that nobody can find out which are.
func (b *Book) SignIn(name, password string) (*Account, error) {
	var a *Account
	if err := b.view(func(now *file) {
		if i := find(now.Accounts, strings.TrimSpace(name)); i >= 0 {
			found := now.Accounts[i]
			a = &found
		}
	}); err != nil {
		return nil, err
	}
	if len(password) > 1000 {
		return nil, ErrWrong
	}
	if a == nil {
		(&Account{Salt: make([]byte, 16), Rounds: rounds}).matches(password)
		return nil, ErrWrong
	}
	if !a.matches(password) {
		return nil, ErrWrong
	}
	return a, nil
}

// ---- What a browser keeps

func (f *file) sign(a *Account, until string) string {
	m := hmac.New(sha256.New, f.Secret)
	m.Write([]byte(a.ID + "." + until + "."))
	m.Write(a.Hash) // another password makes it worthless
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Session makes what a browser shows to stay signed in.
func (b *Book) Session(a *Account, at time.Time) (token string, err error) {
	until := strconv.FormatInt(at.Add(SessionDays*24*time.Hour).Unix(), 10)
	err = b.view(func(now *file) { token = a.ID + "." + until + "." + now.sign(a, until) })
	return token, err
}

// Who finds whose session or key it is. It is nil if it is nobody's.
func (b *Book) Who(token string, at time.Time) (who *Account, err error) {
	err = b.view(func(now *file) {
		if strings.HasPrefix(token, keyStart) {
			hash := sha256.Sum256([]byte(token))
			for _, a := range now.Accounts {
				if slices.ContainsFunc(a.Keys, func(k Key) bool { return subtle.ConstantTimeCompare(k.Hash, hash[:]) == 1 }) {
					who = &a
					return
				}
			}
			return
		}
		parts := strings.Split(token, ".")
		if len(parts) != 3 || len(now.Secret) == 0 {
			return
		}
		i := slices.IndexFunc(now.Accounts, func(a Account) bool { return a.ID == parts[0] })
		until, err := strconv.ParseInt(parts[1], 10, 64)
		if i < 0 || err != nil || at.Unix() > until {
			return
		}
		if a := now.Accounts[i]; hmac.Equal([]byte(now.sign(&a, parts[1])), []byte(parts[2])) {
			who = &a
		}
	})
	return who, err
}

// ---- Keys for scripts

const keyStart = "terrain_"

// AddKey makes a key. It is shown this once: only a hash is kept.
func (b *Book) AddKey(account, name string) (key string, k Key, err error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 120 {
		return "", k, Problem("give the key a name, such as what it is for")
	}
	key = keyStart + strings.ToLower(rand.Text())
	hash := sha256.Sum256([]byte(key))
	k = Key{ID: hex.EncodeToString(random(8)), Name: name, Hash: hash[:], Created: time.Now().UTC()}
	return key, k, b.edit(func(a Account) bool { return a.ID == account }, func(a *Account) error {
		if len(a.Keys) >= 50 {
			return Problem("50 keys are the most; remove some first")
		}
		a.Keys = append(a.Keys, k)
		return nil
	})
}

// RemoveKey makes a key worthless.
func (b *Book) RemoveKey(account, id string) error {
	return b.edit(func(a Account) bool { return a.ID == account }, func(a *Account) error {
		n := len(a.Keys)
		if a.Keys = slices.DeleteFunc(a.Keys, func(k Key) bool { return k.ID == id }); len(a.Keys) == n {
			return Problem("there is no such key")
		}
		return nil
	})
}
