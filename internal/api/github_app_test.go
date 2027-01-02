package api_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/sugetek/cot/internal/api"
	"github.com/sugetek/cot/internal/audit"
	"github.com/sugetek/cot/internal/auth"
	"github.com/sugetek/cot/internal/harness"
	"github.com/sugetek/cot/internal/runner/fake"
	"github.com/sugetek/cot/internal/seal"
	"github.com/sugetek/cot/internal/service"
	"github.com/sugetek/cot/internal/store/storetest"
	"github.com/sugetek/cot/internal/web"
)

func TestGitHubAppHTTPRoutes(t *testing.T) {
	ctx := context.Background()
	st := storetest.Open(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	box, err := seal.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)}))

	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /app-manifests/code-xyz/conversions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 77, "slug": "cot-org", "name": "Cot Org", "html_url": "https://github.com/apps/cot-org",
				"pem": pemKey, "webhook_secret": "s3cr3t",
				"owner": map[string]any{"login": "acme", "type": "Organization"},
			})
		case "GET /app/installations":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 999, "account": map[string]any{"login": "acme", "type": "Organization"}},
			})
		case "POST /app/installations/999/access_tokens":
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "ghs_ok", "expires_at": time.Now().Add(time.Hour).Format(time.RFC3339)})
		case "GET /users/cot-org[bot]":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 4321, "login": "cot-org[bot]"})
		default:
			w.WriteHeader(404)
		}
	}))
	defer gh.Close()

	svc := &service.Service{
		Store: st, Runner: fake.New(), RunnerID: "local", Harnesses: harness.Builtin(),
		Audit: &audit.Log{Store: st, Log: log}, Log: log, Secrets: box,
		PublicURL: func() string { return "https://cot.example.com" },
		HooksURL:  func() string { return "https://cot.example.com" },
	}
	svc.GitHub.BaseURL = gh.URL
	svc.GitHub.WebURL = "https://github.com"
	if err := svc.RegisterRunner(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.Bootstrap(ctx, "admin", 1000); err != nil {
		t.Fatal(err)
	}

	srv := &api.Server{Svc: svc, Log: log}
	h := web.Handler(web.Config{
		API:       srv.Handler(),
		Hooks:     srv.HooksHandler(),
		GitHubApp: srv.GitHubAppHandler(),
		Hosts:     []string{"cot.example.com"},
	})
	asAdmin := func(r *http.Request) *http.Request {
		r.Host = "cot.example.com"
		return r.WithContext(auth.WithWebSession(r.Context(), "admin", nil))
	}

	// 1. Start manifest flow via API.
	req := asAdmin(httptest.NewRequest("POST", "https://cot.example.com/api/v1/github-app/manifest", bytes.NewBufferString(`{"org":"acme"}`)))
	req.Header.Set(web.RequestHeader, "1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("manifest start: %d %s", w.Code, w.Body.String())
	}
	var start struct {
		StartURL string `json:"start_url"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &start); err != nil || !strings.HasPrefix(start.StartURL, "/github-app/start?token=") {
		t.Fatalf("start_url: %+v err=%v", start, err)
	}

	// 2. Load auto-submitting start page and extract state.
	w = httptest.NewRecorder()
	h.ServeHTTP(w, asAdmin(httptest.NewRequest("GET", "https://cot.example.com"+start.StartURL, nil)))
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Security-Policy"), "form-action https://github.com") {
		t.Fatalf("start page: %d csp=%q body=%s", w.Code, w.Header().Get("Content-Security-Policy"), w.Body.String())
	}
	m := regexp.MustCompile(`action="([^"]+)"`).FindStringSubmatch(w.Body.String())
	if len(m) != 2 {
		t.Fatalf("missing action in start page: %s", w.Body.String())
	}
	au, _ := url.Parse(m[1])
	state := au.Query().Get("state")

	// 3. Cross-site callback from GitHub converts manifest and redirects to install URL.
	cb := asAdmin(httptest.NewRequest("GET", "https://cot.example.com/github-app/callback?code=code-xyz&state="+url.QueryEscape(state), nil))
	cb.Header.Set("Sec-Fetch-Site", "cross-site")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, cb)
	if w.Code != http.StatusFound || w.Header().Get("Location") != "https://github.com/apps/cot-org/installations/new" {
		t.Fatalf("callback: %d loc=%q body=%s", w.Code, w.Header().Get("Location"), w.Body.String())
	}

	// 4. Cross-site setup_url redirect binds installation and redirects to Settings.
	inst := asAdmin(httptest.NewRequest("GET", "https://cot.example.com/github-app/installed?installation_id=999&setup_action=install", nil))
	inst.Header.Set("Sec-Fetch-Site", "cross-site")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, inst)
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/settings/github-app" {
		t.Fatalf("installed: %d loc=%q body=%s", w.Code, w.Header().Get("Location"), w.Body.String())
	}

	// The browser still calls the redirect to Settings cross-site.
	back := asAdmin(httptest.NewRequest("GET", "https://cot.example.com"+w.Header().Get("Location"), nil))
	back.Header.Set("Sec-Fetch-Site", "cross-site")
	back.Header.Set("Sec-Fetch-Mode", "navigate")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, back)
	if w.Code != 200 {
		t.Fatalf("back in Settings: %d %s", w.Code, w.Body.String())
	}

	// 5. Shared /hooks/github-app ping succeeds with the sealed webhook secret.
	body := `{}`
	mac := hmac.New(sha256.New, []byte("s3cr3t"))
	mac.Write([]byte(body))
	wh := httptest.NewRequest("POST", "https://cot.example.com/hooks/github-app", strings.NewReader(body))
	wh.Header.Set("X-GitHub-Event", "ping")
	wh.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, wh)
	if w.Code != 200 {
		t.Fatalf("webhook ping: %d %s", w.Code, w.Body.String())
	}
}
