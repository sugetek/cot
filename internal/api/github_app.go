package api

import (
	"crypto/rand"
	"encoding/base64"
	"html/template"
	"net/http"
	"net/url"
	"strconv"

	"github.com/sugetek/cot/internal/auth"
	"github.com/sugetek/cot/internal/service"
	"github.com/sugetek/cot/internal/store"
)

func (s *Server) githubAppRoutes(m *http.ServeMux, v string) {
	svc := s.Svc
	m.HandleFunc("GET "+v+"/github-app", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		return svc.GetGitHubApp(r.Context(), u)
	}))
	m.HandleFunc("POST "+v+"/github-app/manifest", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		var req struct {
			Org string `json:"org"`
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		origin := r.Header.Get("Origin")
		if origin == "" && r.Host != "" {
			scheme := "http"
			if r.TLS != nil {
				scheme = "https"
			}
			origin = scheme + "://" + r.Host
		}
		return svc.StartGitHubAppManifest(r.Context(), u, req.Org, origin)
	}))
	m.HandleFunc("GET "+v+"/github-app/installations", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		return svc.ListGitHubAppInstallations(r.Context(), u)
	}))
	m.HandleFunc("POST "+v+"/github-app/sync", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		var req struct {
			InstallationID int64 `json:"installation_id"`
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return svc.SyncGitHubApp(r.Context(), u, req.InstallationID)
	}))
	m.HandleFunc("PUT "+v+"/github-app", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		var req service.SetGitHubAppReq
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return svc.SetGitHubApp(r.Context(), u, req)
	}))
	m.HandleFunc("DELETE "+v+"/github-app", s.wrap(func(w http.ResponseWriter, r *http.Request, u *store.User) (any, error) {
		return nil, svc.DeleteGitHubApp(r.Context(), u)
	}))
}

var ghStartTmpl = template.Must(template.New("ghstart").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>Create GitHub App — Cot</title>
<style>
body{font-family:system-ui,-apple-system,sans-serif;max-width:28rem;margin:12vh auto;padding:0 1.25rem;color:#111;background:#fafafa}
@media(prefers-color-scheme:dark){body{color:#eee;background:#111}}
button{padding:.55rem 1rem;border-radius:8px;border:0;background:#111;color:#fff;font:inherit;cursor:pointer}
@media(prefers-color-scheme:dark){button{background:#fff;color:#111}}
</style>
</head>
<body>
<p>Continuing to GitHub to create the Cot App…</p>
<form id="f" method="post" action="{{.Action}}">
<input type="hidden" name="manifest" value="{{.Manifest}}">
<button type="submit">Continue to GitHub</button>
</form>
<script nonce="{{.Nonce}}">document.getElementById("f").submit();</script>
</body>
</html>`))

var ghErrTmpl = template.Must(template.New("gherr").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>GitHub App setup — Cot</title>
<style>
body{font-family:system-ui,-apple-system,sans-serif;max-width:28rem;margin:12vh auto;padding:0 1.25rem;color:#111;background:#fafafa}
@media(prefers-color-scheme:dark){body{color:#eee;background:#111}a{color:#93c5fd}}
a{color:#2563eb}
</style>
</head>
<body>
<h1>GitHub App setup failed</h1>
<p>{{.Message}}</p>
<p><a href="/settings/github-app">Back to Settings</a></p>
</body>
</html>`))

func randomNonce() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func githubOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "https://github.com"
	}
	return u.Scheme + "://" + u.Host
}

// GitHubAppHandler serves the browser redirects for the one-click GitHub App
// manifest flow (/github-app/start, /github-app/callback, /github-app/installed).
// Every route resolves the signed-in Cot user and enforces admin authorization.
func (s *Server) GitHubAppHandler() http.Handler {
	m := http.NewServeMux()
	fail := func(w http.ResponseWriter, status int, msg string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		w.WriteHeader(status)
		_ = ghErrTmpl.Execute(w, struct{ Message string }{Message: msg})
	}
	resolveAdmin := func(w http.ResponseWriter, r *http.Request) (*store.User, bool) {
		u, err := auth.Resolve(r, s.Svc.Store)
		if err != nil {
			status, body := toError(err)
			fail(w, status, body.Error)
			return nil, false
		}
		return u, true
	}

	m.HandleFunc("GET /github-app/start", func(w http.ResponseWriter, r *http.Request) {
		u, ok := resolveAdmin(w, r)
		if !ok {
			return
		}
		action, manifest, err := s.Svc.ConsumeGitHubAppLaunch(u, r.URL.Query().Get("token"))
		if err != nil {
			status, body := toError(err)
			fail(w, status, body.Error)
			return
		}
		nonce := randomNonce()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy",
			"default-src 'none'; script-src 'nonce-"+nonce+"'; style-src 'unsafe-inline'; form-action "+githubOrigin(action)+"; frame-ancestors 'none'; base-uri 'none'")
		_ = ghStartTmpl.Execute(w, struct {
			Action   string
			Manifest string
			Nonce    string
		}{Action: action, Manifest: manifest, Nonce: nonce})
	})

	m.HandleFunc("GET /github-app/callback", func(w http.ResponseWriter, r *http.Request) {
		u, ok := resolveAdmin(w, r)
		if !ok {
			return
		}
		installURL, err := s.Svc.CompleteGitHubAppManifest(r.Context(), u, r.URL.Query().Get("code"), r.URL.Query().Get("state"))
		if err != nil {
			status, body := toError(err)
			fail(w, status, body.Error)
			return
		}
		if installURL == "" {
			http.Redirect(w, r, "/settings/github-app", http.StatusFound)
			return
		}
		http.Redirect(w, r, installURL, http.StatusFound)
	})

	// GitHub redirects the admin's browser to setup_url via GET without a CSRF
	// state parameter. This only binds an installation belonging to the
	// configured App (verified against GitHub) and requires an admin session.
	m.HandleFunc("GET /github-app/installed", func(w http.ResponseWriter, r *http.Request) {
		u, ok := resolveAdmin(w, r)
		if !ok {
			return
		}
		instID, _ := strconv.ParseInt(r.URL.Query().Get("installation_id"), 10, 64)
		if _, err := s.Svc.CompleteGitHubAppInstall(r.Context(), u, instID); err != nil {
			status, body := toError(err)
			fail(w, status, body.Error)
			return
		}
		http.Redirect(w, r, "/settings/github-app", http.StatusFound)
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		m.ServeHTTP(w, r)
	})
}
