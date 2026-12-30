package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOnlyTheAppsWindowGetsIn(t *testing.T) {
	h := ForWindow("secret", handler(t, ""))
	ask := func(path, cookie string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: WindowKey, Value: cookie})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, c := range []struct {
		path, cookie string
		want         int
	}{
		{"/", "", 403}, {"/?key=wrong", "", 403}, {"/?key=", "", 403}, {"/api/maps", "", 403},
		{"/api/maps?key=secret", "", 403}, {"/api/maps", "wrong", 403}, {"/healthz", "", 403},
		{"/", "secret", 200}, {"/api/maps", "secret", 200}, {"/give/none/map.r32", "", 404},
	} {
		if got := ask(c.path, c.cookie).Code; got != c.want {
			t.Errorf("%s with %q: %d, not %d", c.path, c.cookie, got, c.want)
		}
	}
	w := ask("/?key=secret", "")
	if w.Code != 303 || w.Header().Get("Location") != "/" {
		t.Fatalf("the window's first address: %d to %q", w.Code, w.Header().Get("Location"))
	}
	if c := w.Result().Cookies(); len(c) != 1 || c[0].Value != "secret" || !c[0].HttpOnly || c[0].SameSite != http.SameSiteStrictMode {
		t.Errorf("the cookie is %v", c)
	}
}
