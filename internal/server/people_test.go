package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/locodarwin/opensim-terrain/internal/store"
	"github.com/locodarwin/opensim-terrain/web"
)

// as sends requests with a cookie or a key.
func as(h http.Handler, header, value string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if value != "" {
			r.Header.Set(header, value)
		}
		h.ServeHTTP(w, r)
	})
}

func TestAccounts(t *testing.T) {
	dir := t.TempDir()
	root, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	people, err := NewPeople(dir, root, "")
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(web.Files, root, "everybody's", Version{}, people)
	if err != nil {
		t.Fatal(err)
	}
	anyone := client{t, h}
	anyone.do("GET", "/api/maps", nil, 401)
	shared := client{t, withPassword(h, "everybody's")}
	old := shared.json("POST", "/api/maps", `{"name":"Old","water":20,"source":`+hillsSource+`}`)
	if b := shared.do("GET", "/api/session", nil, 200).Body.String(); !strings.Contains(b, `"account":null`) {
		t.Error(b)
	}

	// From here on the accounts count, without a restart.
	if _, err := people.book.Add("Ann", "correct horse"); err != nil {
		t.Fatal(err)
	}
	if _, err := people.book.Add("Bob", "battery staple"); err != nil {
		t.Fatal(err)
	}
	shared.do("GET", "/api/maps", nil, 401)
	shared.do("GET", "/api/maps/"+old.ID, nil, 401)
	if b := anyone.do("GET", "/", nil, 200).Body.String(); !strings.Contains(b, `id="sign-in"`) {
		t.Error("strangers don't get the page to sign in")
	}
	anyone.do("GET", "/style.css", nil, 200)
	anyone.do("GET", "/healthz", nil, 200)
	anyone.do("POST", "/api/session", `{"name":"Ann","password":"battery staple"}`, 400)
	signIn := func(name, password string) client {
		t.Helper()
		w := anyone.do("POST", "/api/session", fmt.Sprintf(`{"name":%q,"password":%q}`, name, password), 204)
		c := w.Result().Cookies()[0]
		if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
			t.Errorf("%+v", c)
		}
		return client{t, as(h, "Cookie", c.Name+"="+c.Value)}
	}
	ann, bob := signIn("ann", "correct horse"), signIn("Bob", "battery staple")
	if b := ann.do("GET", "/", nil, 200).Body.String(); !strings.Contains(b, `id="tabs"`) {
		t.Error("Ann doesn't get the app")
	}

	// Ann was first, so the maps from before are hers. Bob can't see them.
	ann.do("GET", "/api/maps/"+old.ID, nil, 200)
	for _, path := range []string{"", "/heights", "/download?format=r32", "/thumb.png", "/project"} {
		bob.do("GET", "/api/maps/"+old.ID+path, nil, 404)
	}
	bob.do("DELETE", "/api/maps/"+old.ID, nil, 404)
	mine := bob.json("POST", "/api/maps", `{"name":"Bob's","water":20,"source":`+hillsSource+`}`)
	ann.do("GET", "/api/maps/"+mine.ID, nil, 404)
	if b := bob.do("GET", "/api/maps", nil, 200).Body.String(); strings.Contains(b, `"Old"`) || !strings.Contains(b, mine.ID) {
		t.Error("Bob's list is wrong")
	}

	// Keys get scripts in, but not further.
	key := parse[keyView](t, bob.do("POST", "/api/session/keys", `{"name":"backup"}`, 200))
	script := client{t, as(h, "Authorization", "Bearer "+key.Key)}
	script.do("GET", "/api/maps/"+mine.ID, nil, 200)
	script.do("POST", "/api/session/keys", `{"name":"more"}`, 403)
	script.do("POST", "/api/session/password", `{"old":"battery staple","new":"another one"}`, 403)
	if b := bob.do("GET", "/api/session", nil, 200).Body.String(); strings.Contains(b, key.Key) || !strings.Contains(b, `"backup"`) || strings.Contains(b, "hash") {
		t.Error(b)
	}
	client{t, as(h, "Cookie", cookieName+"="+key.Key)}.do("GET", "/api/maps", nil, 401)
	bob.do("DELETE", "/api/session/keys/"+key.ID, nil, 204)
	script.do("GET", "/api/maps", nil, 401)

	bob.do("POST", "/api/session/password", `{"old":"wrong","new":"another one"}`, 400)
	bob.do("POST", "/api/session/password", `{"old":"battery staple","new":"short"}`, 400)
	bob.do("POST", "/api/session/password", `{"old":"battery staple","new":"another one"}`, 204)
	bob.do("GET", "/api/maps", nil, 401) // the old cookie is over
	bob = signIn("Bob", "another one")

	// Someone else's website can't act for whoever is signed in.
	r := httptest.NewRequest("POST", "/api/maps", strings.NewReader(`{}`))
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	bob.h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Errorf("another website gets %d", w.Code)
	}

	for range maxTries {
		anyone.do("POST", "/api/session", `{"name":"Ann","password":"a guess"}`, 400)
	}
	anyone.do("POST", "/api/session", `{"name":"Ann","password":"correct horse"}`, 429)
	signIn("Bob", "another one")

	// Trash is emptied everywhere.
	bob.do("DELETE", "/api/maps/"+mine.ID, nil, 200)
	all, err := people.Stores()
	if err != nil || len(all) != 2 {
		t.Fatalf("%d folders, %v", len(all), err)
	}
	for _, st := range all {
		if err := st.Purge(time.Now().Add(40 * 24 * time.Hour)); err != nil {
			t.Error(err)
		}
	}
	bob.do("GET", "/api/maps/"+mine.ID, nil, 404)
	people.book.Remove("Bob")
	bob.do("GET", "/api/maps", nil, 401)
	if c := anyone.do("DELETE", "/api/session", nil, 204).Result().Cookies()[0]; c.MaxAge >= 0 || c.Value != "" {
		t.Errorf("%+v", c)
	}
}

// What the page about the API says has to be there.
func TestTheDocumentedCallsExist(t *testing.T) {
	page, err := web.Files.ReadFile("api.html")
	if err != nil {
		t.Fatal(err)
	}
	calls, n := (&server{}).calls(), 0
	for _, m := range regexp.MustCompile(`<dt><code>([A-Z]+ /[^<?]+)`).FindAllStringSubmatch(string(page), -1) {
		n++
		if calls[m[1]] == nil && m[1] != "GET /healthz" {
			t.Errorf("there is no %s", m[1])
		}
	}
	if n < 25 {
		t.Errorf("only %d calls are documented", n)
	}
}
