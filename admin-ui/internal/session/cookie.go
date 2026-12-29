package session

import "net/http"

// The prefix __Host- lets the browser take the cookie only from this host, with Secure and for all paths.
const cookieName = "__Host-session"

// NewCookie has the settings of all cookies of the admin UI. No script and no other site gets it.
// maxAge is in seconds: 0 keeps the cookie until the browser closes, and -1 deletes it.
func NewCookie(name, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: name, Value: value, MaxAge: maxAge, Path: "/", Secure: true, HttpOnly: true,
		// The answer of the identity provider comes from another site, so Strict would hide the cookie there.
		SameSite: http.SameSiteLaxMode,
	}
}

// SetCookie gives the browser the ID. The database decides how long it works.
func SetCookie(w http.ResponseWriter, id string) {
	http.SetCookie(w, NewCookie(cookieName, id, 0))
}

// DeleteCookie takes the ID away from the browser.
func DeleteCookie(w http.ResponseWriter) {
	http.SetCookie(w, NewCookie(cookieName, "", -1))
}

// IDOf is the session ID of the browser, or an empty text.
func IDOf(r *http.Request) string {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return cookie.Value
}
