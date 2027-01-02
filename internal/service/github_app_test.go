package service

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sugetek/cot/internal/authz"
	"github.com/sugetek/cot/internal/egress"
	"github.com/sugetek/cot/internal/store"
)

func genRSAKeyPEM(t *testing.T) string {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)}))
}

func TestGitHubAppManifestAndTokenFlow(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.environment(t, e.alice, "myapp")
	e.svc.PublicURL = func() string { return "https://cot.example.com" }
	e.svc.HooksURL = func() string { return "https://cot.example.com" }

	pemKey := genRSAKeyPEM(t)
	var tokSeq atomic.Int32
	tokExp := time.Now().UTC().Add(time.Hour)

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /app-manifests/mcode/conversions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 101, "slug": "cot-acme", "name": "Cot acme", "html_url": "https://github.com/apps/cot-acme",
				"pem": pemKey, "webhook_secret": "whsec_org",
				"owner": map[string]any{"login": "acme", "type": "Organization"},
			})
		case "GET /app":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 101, "slug": "cot-acme", "name": "Cot acme", "html_url": "https://github.com/apps/cot-acme",
				"owner": map[string]any{"login": "acme", "type": "Organization"},
			})
		case "GET /app/installations":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 555, "account": map[string]any{"login": "acme", "type": "Organization"}, "repository_selection": "all"},
			})
		case "POST /app/installations/555/access_tokens":
			n := tokSeq.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":      fmt.Sprintf("ghs_inst_%d", n),
				"expires_at": tokExp.Format(time.RFC3339),
			})
		case "GET /installation/repositories":
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ghs_inst_") {
				w.WriteHeader(401)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"repositories": []map[string]any{
					{"full_name": "acme/web", "private": true, "default_branch": "main", "pushed_at": "2026-05-01T00:00:00Z"},
				},
			})
		case "GET /repos/acme/web/branches":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"name": "main"}, {"name": "dev"}})
		case "GET /users/cot-acme[bot]":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 8888, "login": "cot-acme[bot]"})
		case "GET /user":
			if r.Header.Get("Authorization") == "Bearer ghp_alice" {
				_ = json.NewEncoder(w).Encode(map[string]any{"id": 7, "login": "alicegh", "name": "Alice"})
				return
			}
			w.WriteHeader(403)
		case "GET /user/repos":
			if r.Header.Get("Authorization") == "Bearer ghp_alice" {
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{"full_name": "alicegh/personal", "default_branch": "main", "pushed_at": "2026-05-02T00:00:00Z"},
				})
				return
			}
			w.WriteHeader(403)
		default:
			t.Errorf("unexpected GitHub request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer api.Close()
	e.svc.GitHub.BaseURL = api.URL
	e.svc.GitHub.WebURL = "https://github.com"

	// Non-admin cannot manage the GitHub App.
	if _, err := e.svc.StartGitHubAppManifest(ctx, e.alice, "acme", ""); !errors.Is(err, authz.ErrDenied) {
		t.Fatalf("non-admin start: %v", err)
	}
	if err := e.svc.DeleteGitHubApp(ctx, e.alice); !errors.Is(err, authz.ErrDenied) {
		t.Fatalf("non-admin delete: %v", err)
	}

	// Admin starts the one-click manifest flow.
	start, err := e.svc.StartGitHubAppManifest(ctx, e.admin, "acme", "")
	if err != nil {
		t.Fatal(err)
	}
	su, err := url.Parse(start.StartURL)
	if err != nil {
		t.Fatal(err)
	}
	launchTok := su.Query().Get("token")
	action, manifestJSON, err := e.svc.ConsumeGitHubAppLaunch(e.admin, launchTok)
	if err != nil {
		t.Fatal(err)
	}
	// Launch token is one-time use.
	if _, _, err := e.svc.ConsumeGitHubAppLaunch(e.admin, launchTok); !errors.Is(err, ErrInvalid) {
		t.Fatalf("reused launch token: %v", err)
	}
	au, err := url.Parse(action)
	if err != nil || au.Path != "/organizations/acme/settings/apps/new" {
		t.Fatalf("action URL %q: %v", action, err)
	}
	state := au.Query().Get("state")
	var mf map[string]any
	if err := json.Unmarshal([]byte(manifestJSON), &mf); err != nil {
		t.Fatal(err)
	}
	if mf["redirect_url"] != "https://cot.example.com/github-app/callback" || mf["setup_url"] != "https://cot.example.com/github-app/installed" {
		t.Fatalf("manifest URLs: %+v", mf)
	}
	ha, _ := mf["hook_attributes"].(map[string]any)
	if ha["url"] != "https://cot.example.com/hooks/github-app" || ha["active"] != true {
		t.Fatalf("manifest hook_attributes: %+v", ha)
	}

	// Wrong state is rejected.
	if _, err := e.svc.CompleteGitHubAppManifest(ctx, e.admin, "mcode", "wrong-state"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("wrong state: %v", err)
	}
	// Valid callback creates the App and returns GitHub's install URL.
	installURL, err := e.svc.CompleteGitHubAppManifest(ctx, e.admin, "mcode", state)
	if err != nil {
		t.Fatal(err)
	}
	if installURL != "https://github.com/apps/cot-acme/installations/new" {
		t.Fatalf("installURL = %q", installURL)
	}

	// Before install completes, status is configured but not installed.
	// Admins see App metadata; regular members see only the shared summary.
	st, err := e.svc.GetGitHubApp(ctx, e.admin)
	if err != nil || !st.Configured || st.Installed || st.AppID != 101 || st.InstallURL == "" {
		t.Fatalf("admin pre-install status: %+v err=%v", st, err)
	}
	bobSt, err := e.svc.GetGitHubApp(ctx, e.bob)
	if err != nil || !bobSt.Configured || bobSt.Installed || bobSt.AppID != 0 || bobSt.InstallURL != "" || bobSt.WebhookURL != "" {
		t.Fatalf("member pre-install status should redact admin metadata: %+v err=%v", bobSt, err)
	}

	// Install callback binds installation 555 and mints a token.
	st, err = e.svc.CompleteGitHubAppInstall(ctx, e.admin, 555)
	if err != nil || !st.Installed || st.AccountLogin != "acme" || !st.WebhookEnabled || st.BotName != "cot-acme[bot]" {
		t.Fatalf("installed status: %+v err=%v", st, err)
	}

	// Bob (no personal token) now sees GitHub connected via the org App and can list org repos & branches.
	as, err := e.svc.ListAuth(ctx, e.bob)
	if err != nil {
		t.Fatal(err)
	}
	var ghConn *store.AuthConnection
	for _, a := range as {
		if a.ID == "gh" {
			ghConn = a.Connection
		}
	}
	if ghConn == nil || ghConn.Strategy != "github_app" || ghConn.AccountLabel != "acme" || ghConn.Status != "ok" {
		t.Fatalf("bob gh auth: %+v", ghConn)
	}
	repos, err := e.svc.GitHubRepos(ctx, e.bob)
	if err != nil || len(repos) != 1 || repos[0].FullName != "acme/web" {
		t.Fatalf("bob repos: %+v err=%v", repos, err)
	}
	branches, err := e.svc.GitHubBranches(ctx, e.bob, "acme/web")
	if err != nil || len(branches) != 2 {
		t.Fatalf("bob branches: %+v err=%v", branches, err)
	}

	// Sandbox for bob (with empty git identity) gets a stable ghs_ placeholder,
	// real token in egress proxy, and bot git identity.
	bobUser := *e.bob
	bobUser.GitName, bobUser.GitEmail = "", ""
	if err := e.svc.Store.UpdateUser(ctx, &bobUser); err != nil {
		t.Fatal(err)
	}
	x, err := e.svc.CreateSandbox(ctx, &bobUser, CloneReq{Environment: "myapp", Name: "b1"})
	if err != nil {
		t.Fatal(err)
	}
	env1 := e.svc.sandboxEnv(ctx, &bobUser, x)
	ph1 := env1["GH_TOKEN"]
	if !strings.HasPrefix(ph1, "ghs_cotph") || strings.Contains(ph1, "ghs_inst_") {
		t.Fatalf("expected stable placeholder, got %q", ph1)
	}
	if env1["GIT_AUTHOR_NAME"] != "cot-acme[bot]" || env1["GIT_AUTHOR_EMAIL"] != "8888+cot-acme[bot]@users.noreply.github.com" {
		t.Fatalf("bot git identity: name=%q email=%q", env1["GIT_AUTHOR_NAME"], env1["GIT_AUTHOR_EMAIL"])
	}
	proxySecs := e.fr.Instances[x.DriverRef].Secrets
	if len(proxySecs) != 1 || proxySecs[0].Placeholder != ph1 || proxySecs[0].Value != "ghs_inst_1" {
		t.Fatalf("proxy secrets before rotation: %+v", proxySecs)
	}

	// Force token near expiry and refresh: placeholder stays IDENTICAL, proxy gets ghs_inst_2.
	e.svc.ghApp.tokenMu.Lock()
	e.svc.ghApp.tokenExp = time.Now().Add(5 * time.Minute)
	e.svc.ghApp.tokenMu.Unlock()
	tokExp = time.Now().UTC().Add(time.Hour)
	e.svc.RefreshGitHubAppTokens(ctx)
	proxySecs2 := e.fr.Instances[x.DriverRef].Secrets
	if len(proxySecs2) != 1 || proxySecs2[0].Placeholder != ph1 || proxySecs2[0].Value != "ghs_inst_2" {
		t.Fatalf("proxy secrets after rotation: %+v (want placeholder %q, value ghs_inst_2)", proxySecs2, ph1)
	}

	// On-demand re-mint via GitHubRepos (with <15m left) caches ghs_inst_3 with a fresh 1h expiry;
	// RefreshGitHubAppTokens must still push ghs_inst_3 to already-running sandboxes.
	e.svc.ghApp.tokenMu.Lock()
	e.svc.ghApp.tokenExp = time.Now().Add(10 * time.Minute)
	e.svc.ghApp.tokenMu.Unlock()
	tokExp = time.Now().UTC().Add(time.Hour)
	if repos, err := e.svc.GitHubRepos(ctx, e.bob); err != nil || len(repos) != 1 {
		t.Fatalf("on-demand re-mint GitHubRepos: %+v err=%v", repos, err)
	}
	e.svc.RefreshGitHubAppTokens(ctx)
	proxySecs3 := e.fr.Instances[x.DriverRef].Secrets
	if len(proxySecs3) != 1 || proxySecs3[0].Placeholder != ph1 || proxySecs3[0].Value != "ghs_inst_3" {
		t.Fatalf("proxy secrets after on-demand refresh: %+v (want placeholder %q, value ghs_inst_3)", proxySecs3, ph1)
	}

	// If SetSecrets fails for a sandbox during refresh, pushedToken must not be
	// recorded so the next tick retries pushing the same minted token (ghs_inst_4).
	e.svc.ghApp.tokenMu.Lock()
	e.svc.ghApp.tokenExp = time.Now().Add(5 * time.Minute)
	e.svc.ghApp.tokenMu.Unlock()
	tokExp = time.Now().UTC().Add(time.Hour)
	e.fr.SetSecretsHook = func(string, []egress.Secret) error { return errors.New("proxy offline") }
	e.svc.RefreshGitHubAppTokens(ctx)
	if got := e.fr.Instances[x.DriverRef].Secrets; len(got) != 1 || got[0].Value != "ghs_inst_3" {
		t.Fatalf("expected old secret after failed push, got %+v", got)
	}
	mintsBeforeRetry := tokSeq.Load()
	e.fr.SetSecretsHook = nil
	e.svc.RefreshGitHubAppTokens(ctx)
	if tokSeq.Load() != mintsBeforeRetry {
		t.Fatalf("retry should push cached token without re-minting: got %d mints, want %d", tokSeq.Load(), mintsBeforeRetry)
	}
	if got := e.fr.Instances[x.DriverRef].Secrets; len(got) != 1 || got[0].Placeholder != ph1 || got[0].Value != "ghs_inst_4" {
		t.Fatalf("proxy secrets after retry: %+v (want placeholder %q, value ghs_inst_4)", got, ph1)
	}

	// Replacing the App via the manifest flow clears the previous App's token
	// from running sandboxes immediately (InstallationID becomes 0).
	start2, err := e.svc.StartGitHubAppManifest(ctx, e.admin, "acme", "")
	if err != nil {
		t.Fatal(err)
	}
	su2, err := url.Parse(start2.StartURL)
	if err != nil {
		t.Fatal(err)
	}
	action2, _, err := e.svc.ConsumeGitHubAppLaunch(e.admin, su2.Query().Get("token"))
	if err != nil {
		t.Fatal(err)
	}
	au2, err := url.Parse(action2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.CompleteGitHubAppManifest(ctx, e.admin, "mcode", au2.Query().Get("state")); err != nil {
		t.Fatal(err)
	}
	if len(e.fr.Instances[x.DriverRef].Secrets) != 0 {
		t.Fatalf("old app token remained after manifest replacement: %+v", e.fr.Instances[x.DriverRef].Secrets)
	}
	// Re-bind installation so the rest of the test runs against an installed App.
	if _, err := e.svc.CompleteGitHubAppInstall(ctx, e.admin, 555); err != nil {
		t.Fatal(err)
	}
	if got := e.fr.Instances[x.DriverRef].Secrets; len(got) != 1 || got[0].Placeholder != ph1 {
		t.Fatalf("proxy secrets after re-install: %+v", got)
	}

	// Alice connects a personal PAT: her calls use her personal token, while bob keeps using the org App.
	if _, err := e.svc.SetToken(ctx, e.alice, "gh", "ghp_alice", ""); err != nil {
		t.Fatal(err)
	}
	aliceRepos, err := e.svc.GitHubRepos(ctx, e.alice)
	if err != nil || len(aliceRepos) != 1 || aliceRepos[0].FullName != "alicegh/personal" {
		t.Fatalf("alice personal repos: %+v err=%v", aliceRepos, err)
	}
	// Removing alice's personal PAT falls back to the org App.
	if err := e.svc.RemoveAuth(ctx, e.alice, "gh"); err != nil {
		t.Fatal(err)
	}
	aliceRepos, err = e.svc.GitHubRepos(ctx, e.alice)
	if err != nil || len(aliceRepos) != 1 || aliceRepos[0].FullName != "acme/web" {
		t.Fatalf("alice fallback repos: %+v err=%v", aliceRepos, err)
	}

	// Deleting the GitHub App removes it and clears running sandbox proxy secrets.
	if err := e.svc.DeleteGitHubApp(ctx, e.admin); err != nil {
		t.Fatal(err)
	}
	if len(e.fr.Instances[x.DriverRef].Secrets) != 0 {
		t.Fatalf("secrets remained after app delete: %+v", e.fr.Instances[x.DriverRef].Secrets)
	}
	if _, err := e.svc.GitHubRepos(ctx, e.bob); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected not connected after delete: %v", err)
	}
}

func TestGitHubAppSharedWebhook(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.environment(t, e.alice, "myapp")
	e.svc.PublicURL = func() string { return "https://cot.example.com" }
	e.svc.HooksURL = func() string { return "https://cot.example.com" }

	pemKey := genRSAKeyPEM(t)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /app":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 202, "slug": "cot-bot", "name": "Cot Bot"})
		case "GET /app/installations":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 700, "account": map[string]any{"login": "acme", "type": "Organization"}},
			})
		case "POST /app/installations/700/access_tokens":
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "ghs_wh", "expires_at": time.Now().Add(time.Hour).Format(time.RFC3339)})
		case "GET /users/cot-bot[bot]":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 999, "login": "cot-bot[bot]"})
		default:
			w.WriteHeader(404)
		}
	}))
	defer api.Close()
	e.svc.GitHub.BaseURL = api.URL

	if _, err := e.svc.SetGitHubApp(ctx, e.admin, SetGitHubAppReq{
		AppID: 202, PrivateKey: pemKey, WebhookSecret: "app-wh-secret",
	}); err != nil {
		t.Fatal(err)
	}

	// Create a GitHub automation owned by alice; its HookView should show via_app.
	a, err := e.svc.CreateAutomation(ctx, e.alice, AutomationReq{
		Name: "triage", Trigger: TriggerGitHub, Enabled: true,
		GitHub: &GitHubTrigger{Events: []string{"issue_comment.created"}, Repo: "acme/web", Phrase: "@cot"},
		Spec:   AutomationSpec{Environment: "myapp", Harness: "echo", Prompt: "Respond to the comment."},
	})
	if err != nil {
		t.Fatal(err)
	}
	if a.Hook == nil || !a.Hook.ViaApp || a.Hook.AppAccount != "acme" {
		t.Fatalf("expected HookView.ViaApp, got %+v", a.Hook)
	}

	send := func(event, delivery, body, secret string) HookReply {
		h := http.Header{}
		h.Set("X-GitHub-Event", event)
		h.Set("X-GitHub-Delivery", delivery)
		h.Set("X-Hub-Signature-256", "sha256="+mac(secret, body))
		return e.svc.GitHubAppHook(ctx, h, []byte(body))
	}

	// Bad signature is rejected.
	if res := send("ping", "d0", `{}`, "wrong"); res.Status != http.StatusUnauthorized {
		t.Fatalf("bad sig: %+v", res)
	}
	// Ping succeeds.
	if res := send("ping", "d1", `{}`, "app-wh-secret"); res.Status != http.StatusOK {
		t.Fatalf("ping: %+v", res)
	}
	// Valid comment fans out to alice's automation.
	payload := `{"action":"created","installation":{"id":700},"repository":{"full_name":"acme/web"},"sender":{"login":"bob","type":"User"},"issue":{"number":4,"title":"Bug","html_url":"https://github.com/acme/web/issues/4","user":{"login":"bob"}},"comment":{"body":"@cot please fix","html_url":"https://github.com/acme/web/issues/4#issuecomment-1","author_association":"MEMBER","user":{"login":"bob"}}}`
	if res := send("issue_comment", "d2", payload, "app-wh-secret"); res.Status != http.StatusAccepted || fmt.Sprint(res.Body) != "map[message:started 1 run]" {
		t.Fatalf("matching event: %+v", res)
	}
	run := waitRun(t, e, a.ID, 1)
	if run.Trigger != TriggerGitHub || !strings.Contains(run.Detail, "Comment on #4") {
		t.Fatalf("run: %+v", run)
	}
	// Retry of the same delivery is deduplicated.
	if res := send("issue_comment", "d2", payload, "app-wh-secret"); res.Status != http.StatusOK {
		t.Fatalf("duplicate delivery: %+v", res)
	}

	// Installation deleted event clears installation_id.
	delPayload := `{"action":"deleted","installation":{"id":700}}`
	if res := send("installation", "d3", delPayload, "app-wh-secret"); res.Status != http.StatusOK {
		t.Fatalf("installation deleted: %+v", res)
	}
	st, err := e.svc.GetGitHubApp(ctx, e.admin)
	if err != nil || !st.Configured || st.Installed {
		t.Fatalf("expected uninstalled after deleted webhook: %+v err=%v", st, err)
	}
}
