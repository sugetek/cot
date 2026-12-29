package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Local signs in the browser of the one user of a local cotd (cotd --local).
// macOS does not say who owns a loopback connection, so other users of the
// machine could connect too. A cookie tells them apart: the user gets it for
// a token that works once, which cotd gives out only on its Unix socket and
// its own output.
type Local struct {
	UID int

	mu       sync.Mutex
	tokens   map[[32]byte]time.Time // when they expire
	sessions map[[32]byte]bool      // until cotd stops
}

const (
	localCookie   = "cot_local"
	localTokenTTL = 10 * time.Minute
	// LocalPath is where a token is exchanged for the cookie.
	LocalPath = "/auth/local"
)

var errOpenLocal = fmt.Errorf("%w: this window is not signed in; open Cot again from the app, or with the address that cotd --local prints when it starts", ErrUnauthenticated)

func localSecret() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// Path returns a path that signs in the browser that opens it first.
func (l *Local) Path() string {
	t := localSecret()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.tokens == nil {
		l.tokens = map[[32]byte]time.Time{}
	}
	for k, exp := range l.tokens {
		if time.Now().After(exp) {
			delete(l.tokens, k)
		}
	}
	l.tokens[sha256.Sum256([]byte(t))] = time.Now().Add(localTokenTTL)
	return LocalPath + "?token=" + t
}

// Handler serves LocalPath.
func (l *Local) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET "+LocalPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		k := sha256.Sum256([]byte(r.URL.Query().Get("token")))
		l.mu.Lock()
		exp, ok := l.tokens[k]
		delete(l.tokens, k)
		l.mu.Unlock()
		if !ok || time.Now().After(exp) {
			http.Error(w, "This address was used already or has expired. Open Cot again from the app, or restart cotd --local for a new one.", http.StatusForbidden)
			return
		}
		s := localSecret()
		l.mu.Lock()
		if l.sessions == nil {
			l.sessions = map[[32]byte]bool{}
		}
		l.sessions[sha256.Sum256([]byte(s))] = true
		l.mu.Unlock()
		http.SetCookie(w, &http.Cookie{Name: localCookie, Value: s, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
	return m
}

// Identify says who sent each request: the user if it has the cookie, else
// nobody.
func (l *Local) Identify(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := WithWebSession(r.Context(), "", errOpenLocal)
		if c, err := r.Cookie(localCookie); err == nil {
			l.mu.Lock()
			ok := l.sessions[sha256.Sum256([]byte(c.Value))]
			l.mu.Unlock()
			if ok {
				ctx = WithPeer(r.Context(), Peer{UID: l.UID, PID: -1, OK: true})
			}
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
