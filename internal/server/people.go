package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/locodarwin/opensim-terrain/internal/account"
	"github.com/locodarwin/opensim-terrain/internal/store"
)

// People are the accounts, each with a folder of maps of its own. While there
// are none, everybody shares the one folder.
type People struct {
	book  *account.Book
	root  *store.Store
	dir   string
	share string // the folder that simulators can reach, if it is set

	mu    sync.Mutex
	homes map[string]*store.Store

	tries tries
	busy  chan struct{} // held while a password is checked, which is hard work on purpose
}

// NewPeople reads the accounts in a data folder. root has the maps that are
// there without accounts; the first account gets them. share is the folder that
// simulators can reach, or "" for one in each account's own folder.
func NewPeople(dir string, root *store.Store, share string) (*People, error) {
	book, err := account.Open(dir)
	if err != nil {
		return nil, err
	}
	return &People{book: book, root: root, dir: dir, share: share, homes: map[string]*store.Store{}, busy: make(chan struct{}, 4)}, nil
}

// Any says whether there are accounts.
func (p *People) Any() (bool, error) {
	if p == nil {
		return false, nil
	}
	list, err := p.book.List()
	return len(list) > 0, err
}

// Folder is where an account's maps are, below a data folder.
func Folder(dir string, a *account.Account) string {
	if a.First {
		return dir
	}
	return filepath.Join(dir, "accounts", a.ID)
}

func (p *People) home(a *account.Account) (*store.Store, error) {
	if a.First {
		return p.root, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if st := p.homes[a.ID]; st != nil {
		return st, nil
	}
	st, err := store.Open(Folder(p.dir, a))
	if err != nil {
		return nil, err
	}
	if p.share != "" {
		if err := st.SetShare(p.share); err != nil {
			return nil, err
		}
	}
	p.homes[a.ID] = st
	return st, nil
}

// Stores opens every folder of maps.
func (p *People) Stores() ([]*store.Store, error) {
	list, err := p.book.List()
	if err != nil {
		return nil, err
	}
	out := []*store.Store{p.root}
	for _, a := range list {
		st, err := p.home(&a)
		if err != nil {
			return nil, err
		}
		if st != p.root {
			out = append(out, st)
		}
	}
	return out, nil
}

// ---- Wrong passwords

// tries slows down guessing.
type tries struct {
	mu   sync.Mutex
	list map[string]*try
}

type try struct {
	n     int
	since time.Time
}

const (
	maxTries = 10
	tryTime  = 15 * time.Minute
)

func (t *tries) wrong(who string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.list == nil || len(t.list) > 10_000 {
		t.list = map[string]*try{}
	}
	v := t.list[who]
	if v == nil || time.Since(v.since) > tryTime {
		v = &try{since: time.Now()}
		t.list[who] = v
	}
	v.n++
}

func (t *tries) tooMany(who string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	v := t.list[who]
	return v != nil && v.n >= maxTries && time.Since(v.since) <= tryTime
}

func (t *tries) right(who string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.list, who)
}

// ---- Who a request is from

const cookieName = "terrain_session"

// guest is who a request is from.
type guest struct {
	account *account.Account
	script  bool // it came with a key, not from someone who signed in
}

type guestKey struct{}

func guestOf(r *http.Request) guest {
	g, _ := r.Context().Value(guestKey{}).(guest)
	return g
}

func (p *People) who(r *http.Request) (guest, error) {
	if key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		a, err := p.book.Who(strings.TrimSpace(key), time.Now())
		return guest{a, true}, err
	}
	c, err := r.Cookie(cookieName)
	if err != nil || strings.HasPrefix(c.Value, "terrain_") {
		return guest{}, nil
	}
	a, err := p.book.Who(c.Value, time.Now())
	return guest{a, false}, err
}

func (p *People) remember(w http.ResponseWriter, r *http.Request, a *account.Account) error {
	c := &http.Cookie{
		Name: cookieName, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	}
	if a != nil {
		token, err := p.book.Session(a, time.Now())
		if err != nil {
			return err
		}
		c.Value, c.MaxAge = token, account.SessionDays*24*3600
	}
	http.SetCookie(w, c)
	return nil
}

// tooSoon is a refusal after too many wrong passwords.
type tooSoon string

func (e tooSoon) Error() string { return string(e) }

// check looks at a password, unless there were too many wrong ones.
func (p *People) check(r *http.Request, name, password string) (*account.Account, error) {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	who := strings.ToLower(strings.TrimSpace(name)) + " " + host
	if p.tries.tooMany(who) {
		return nil, tooSoon("too many wrong passwords; wait a quarter of an hour")
	}
	select {
	case p.busy <- struct{}{}:
	case <-r.Context().Done():
		return nil, r.Context().Err()
	}
	a, err := p.book.SignIn(name, password)
	<-p.busy
	if errors.Is(err, account.ErrWrong) {
		p.tries.wrong(who)
	} else if err == nil {
		p.tries.right(who)
	}
	return a, err
}

func (p *People) signIn(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	a, err := p.check(r, body.Name, body.Password)
	if err != nil {
		return err
	}
	if err := p.remember(w, r, a); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (p *People) signOut(w http.ResponseWriter, r *http.Request) error {
	if err := p.remember(w, r, nil); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type keyView struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Created time.Time `json:"created"`
	Key     string    `json:"key,omitempty"` // only when it is new
}

// session says who is signed in. The account is null if there are none.
func (s *server) session(w http.ResponseWriter, r *http.Request) error {
	type person struct {
		Name string    `json:"name"`
		Keys []keyView `json:"keys"`
	}
	var out struct {
		Account *person `json:"account"`
	}
	if a := guestOf(r).account; a != nil {
		out.Account = &person{Name: a.Name, Keys: []keyView{}}
		for _, k := range a.Keys {
			out.Account.Keys = append(out.Account.Keys, keyView{ID: k.ID, Name: k.Name, Created: k.Created})
		}
	}
	return sendJSON(w, out)
}

// inPerson finds the account that is signed in. Scripts can't do what needs it.
func inPerson(r *http.Request) (*account.Account, error) {
	g := guestOf(r)
	if g.account == nil {
		return nil, badRequest("there are no accounts")
	}
	if g.script {
		return nil, forbidden("a key can't do this; sign in instead")
	}
	return g.account, nil
}

type forbidden string

func (e forbidden) Error() string { return string(e) }

func (s *server) setPassword(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	a, err := inPerson(r)
	if err != nil {
		return err
	}
	if err := account.CheckPassword(body.New); err != nil {
		return err
	}
	if _, err := s.people.check(r, a.Name, body.Old); errors.Is(err, account.ErrWrong) {
		return badRequest("the old password is wrong")
	} else if err != nil {
		return err
	}
	if err := s.people.book.SetPassword(a.Name, body.New); err != nil {
		return err
	}
	if a, err = s.people.book.SignIn(a.Name, body.New); err != nil {
		return err
	}
	if err := s.people.remember(w, r, a); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *server) addKey(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	a, err := inPerson(r)
	if err != nil {
		return err
	}
	key, k, err := s.people.book.AddKey(a.ID, body.Name)
	if err != nil {
		return err
	}
	return sendJSON(w, keyView{k.ID, k.Name, k.Created, key})
}

func (s *server) removeKey(w http.ResponseWriter, r *http.Request) error {
	a, err := inPerson(r)
	if err != nil {
		return err
	}
	if err := s.people.book.RemoveKey(a.ID, r.PathValue("key")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- Which maps a request is about

// gate sends a request to the maps of whoever it is from. Without accounts
// that is everybody's.
func (p *People) gate(static *assets, everybody http.Handler, app func(*store.Store) http.Handler) http.Handler {
	var mu sync.Mutex
	apps := map[*store.Store]http.Handler{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := func() error {
			some, err := p.Any()
			if err != nil {
				return err
			}
			if !some {
				everybody.ServeHTTP(w, r)
				return nil
			}
			if r.URL.Path == "/api/session" && r.Method == "POST" {
				return p.signIn(w, r)
			}
			if r.URL.Path == "/api/session" && r.Method == "DELETE" {
				return p.signOut(w, r)
			}
			g, err := p.who(r)
			if err != nil {
				return err
			}
			if g.account == nil {
				switch {
				case strings.HasPrefix(r.URL.Path, "/api/"):
					http.Error(w, "you are signed out; reload the page to sign in again", http.StatusUnauthorized)
				case r.URL.Path == "/" || r.URL.Path == "/index.html":
					static.serve(w, r, "/signin.html")
				default:
					static.ServeHTTP(w, r) // the app itself is no secret
				}
				return nil
			}
			st, err := p.home(g.account)
			if err != nil {
				return err
			}
			mu.Lock()
			h := apps[st]
			if h == nil {
				h = app(st)
				apps[st] = h
			}
			mu.Unlock()
			h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), guestKey{}, g)))
			return nil
		}(); err != nil {
			fail(w, r, err)
		}
	})
}
