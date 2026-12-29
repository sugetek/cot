package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLocalSignIn(t *testing.T) {
	l := &Local{UID: 501}
	open := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		l.Handler().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	who := func(c *http.Cookie) (p Peer, refused bool) {
		r := httptest.NewRequest("GET", "/api/v1/whoami", nil)
		if c != nil {
			r.AddCookie(c)
		}
		l.Identify(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			p = PeerFrom(r.Context())
			web, ok := r.Context().Value(webKey).(webCaller)
			refused = ok && web.err != nil
		})).ServeHTTP(httptest.NewRecorder(), r)
		return p, refused
	}

	path := l.Path()
	w := open(path)
	if w.Code != http.StatusSeeOther || len(w.Result().Cookies()) != 1 {
		t.Fatalf("first use: %d %v", w.Code, w.Result().Cookies())
	}
	c := w.Result().Cookies()[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie %+v", c)
	}
	if p, refused := who(c); refused || !p.OK || p.UID != 501 {
		t.Errorf("with the cookie: %+v refused=%v", p, refused)
	}
	if w := open(path); w.Code != http.StatusForbidden {
		t.Errorf("second use: %d", w.Code)
	}
	for name, c := range map[string]*http.Cookie{"none": nil, "forged": {Name: localCookie, Value: "x"}, "empty": {Name: localCookie}} {
		if p, refused := who(c); !refused || p.OK {
			t.Errorf("%s cookie: %+v refused=%v", name, p, refused)
		}
	}
	for _, p := range []string{LocalPath, LocalPath + "?token=", LocalPath + "?token=x"} {
		if w := open(p); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
	late := l.Path()
	for k := range l.tokens {
		l.tokens[k] = time.Now().Add(-time.Second)
	}
	if w := open(late); w.Code != http.StatusForbidden {
		t.Errorf("expired: %d", w.Code)
	}
}
