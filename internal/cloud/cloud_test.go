package cloud

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tuanna-hsp/cot/internal/audit"
	"github.com/tuanna-hsp/cot/internal/auth"
	"github.com/tuanna-hsp/cot/internal/store"
	"github.com/tuanna-hsp/cot/internal/web"
	"github.com/tuanna-hsp/cot/internal/webauth"
)

var ctx = context.Background()

func TestParseAddress(t *testing.T) {
	for in, want := range map[string]string{
		"localhost:7780": "http://localhost:7780", " http://127.0.0.1:7780/sessions/x?y#z ": "http://127.0.0.1:7780",
		"devbox": "http://devbox", "cot.tail1234.ts.net": "http://cot.tail1234.ts.net", "100.101.102.103": "http://100.101.102.103",
		"http://[fd7a:115c:a1e0::1]:80": "http://[fd7a:115c:a1e0::1]:80", "Cot.example.com": "https://cot.example.com",
	} {
		if got, err := ParseAddress(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"", "file:///etc/passwd", "javascript:alert(1)", "http://cot.example.com", "http://192.168.1.2:7780", "http://100.128.0.1", "http://me:pw@localhost", "a b"} {
		if got, err := ParseAddress(in); err == nil {
			t.Errorf("%q: took %q", in, got)
		}
	}
}

func TestFind(t *testing.T) {
	body, status := `{"dev":false,"local":false}`, 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/away/ui-config.json" {
			http.Redirect(w, r, "http://cot.example.com/", http.StatusFound)
			return
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	if at, err := Find(ctx, srv.URL+"/x"); err != nil || at != srv.URL {
		t.Errorf("%q %v", at, err)
	}
	for _, c := range []struct {
		body   string
		status int
		want   string
	}{{"<html>", 200, "not a Cot"}, {"{}", 200, "not a Cot"}, {"", 500, "not a Cot"}, {"", 421, "--web-host"}, {`{"dev":false,"local":true}`, 200, "on this computer"}} {
		body, status = c.body, c.status
		if _, err := Find(ctx, srv.URL); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

// TestSignIn signs in to a server on the internet, with the browser's part
// done in its database.
func TestSignIn(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "cot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.CreateUser(ctx, &store.User{ID: "alice", Role: store.RoleMember, SignInEmail: "alice@example.com"}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(nil)
	srv.StartTLS()
	defer srv.Close()
	old := transport.TLSClientConfig
	transport.TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig
	defer func() { transport.TLSClientConfig = old }()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a, err := webauth.New(webauth.Config{PublicURL: srv.URL, ClientID: "c", ClientSecret: "s", Store: st, Audit: &audit.Log{Store: st, Log: log}, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/away" {
			http.Redirect(w, r, "https://example.com/", http.StatusTemporaryRedirect)
			return
		}
		u, err := auth.Resolve(r, st)
		if err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"no","code":"signin"}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"`+u.ID+`"}`)
	})
	srv.Config.Handler = a.Identify(web.Handler(web.Config{API: api, Auth: a.Handler(), Hosts: []string{strings.TrimPrefix(srv.URL, "https://")}}))

	c := &Client{URL: srv.URL}
	if err := c.Do(ctx, "GET", "/whoami", nil, nil); !errors.Is(err, ErrSignIn) {
		t.Fatalf("not signed in: %v", err)
	}
	in, err := c.StartSignIn(ctx)
	if err != nil || in.Code == "" {
		t.Fatalf("%+v %v", in, err)
	}
	if k, err := c.Poll(ctx, in); k != "" || err != nil {
		t.Fatalf("before the browser: %q %v", k, err)
	}
	if err := st.SetHandoffUser(ctx, in.ID, "alice", "x"); err != nil {
		t.Fatal(err)
	}
	if err := st.ConfirmHandoff(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Poll(ctx, SignIn{ID: in.ID, Secret: "wrong"}); err == nil {
		t.Error("signed in with a wrong secret")
	}
	if c.Cookie, err = c.Poll(ctx, in); err != nil || c.Cookie == "" {
		t.Fatalf("after the browser: %v", err)
	}
	var me struct{ ID string }
	if err := c.Do(ctx, "GET", "/whoami", nil, &me); err != nil || me.ID != "alice" {
		t.Errorf("%+v %v", me, err)
	}
	if err := c.Do(ctx, "POST", "/away", nil, nil); err == nil {
		t.Error("followed a redirect with the cookie")
	}
	if err := c.SignOut(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Do(ctx, "GET", "/whoami", nil, nil); !errors.Is(err, ErrSignIn) {
		t.Errorf("after signing out: %v", err)
	}
}
