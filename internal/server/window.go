package server

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// WindowKey is the cookie that the desktop app's window has.
const WindowKey = "terrain-window"

// ForWindow lets in only the desktop app's own window: without it, anyone else
// who uses the computer could open the maps, and so could a website that gives
// itself this computer's address. The window's first address has the key.
func ForWindow(key string, next http.Handler) http.Handler {
	is := func(given string) bool { return subtle.ConstantTimeCompare([]byte(given), []byte(key)) == 1 }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/give/") { // for simulators; its address is a secret
			next.ServeHTTP(w, r)
			return
		}
		if c, err := r.Cookie(WindowKey); err == nil && is(c.Value) {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/" && is(r.URL.Query().Get("key")) {
			http.SetCookie(w, &http.Cookie{Name: WindowKey, Value: key, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		http.Error(w, "this belongs to the OpenSim Terrain app on this computer", http.StatusForbidden)
	})
}
