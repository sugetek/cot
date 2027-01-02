package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/sugetek/cot/internal/authz"
	"github.com/sugetek/cot/internal/github"
	"github.com/sugetek/cot/internal/store"
)

const (
	githubAppKeyLabel     = "github-app\x00private-key"
	githubAppWebhookLabel = "github-app\x00webhook-secret"

	// Refresh an installation token before it expires (GitHub issues 60m tokens).
	ghTokenRefreshLead = 15 * time.Minute
	ghTokenTickLead    = 20 * time.Minute
	ghManifestTTL      = 10 * time.Minute
)

// GitHubAppRefreshEvery is how often cotd refreshes cached GitHub App
// installation tokens and pushes them to running sandboxes' egress proxies.
const GitHubAppRefreshEvery = 10 * time.Minute

var githubOrgRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`)

type ghManifestPending struct {
	UserID   string
	Org      string
	Action   string
	Manifest string
	Expires  time.Time
}

type ghAppState struct {
	tokenMu     sync.Mutex
	token       string
	pushedToken string
	tokenInstID int64
	tokenExp    time.Time

	manifestMu sync.Mutex
	launches   map[string]ghManifestPending
	states     map[string]ghManifestPending
}

func (g *ghAppState) clearToken() {
	g.tokenMu.Lock()
	g.token, g.pushedToken, g.tokenInstID, g.tokenExp = "", "", 0, time.Time{}
	g.tokenMu.Unlock()
}

// GitHubAppStatus describes the organization-wide GitHub App configuration.
// Secrets are never included.
type GitHubAppStatus struct {
	Configured     bool   `json:"configured"`
	Installed      bool   `json:"installed"`
	AppID          int64  `json:"app_id,omitempty"`
	AppSlug        string `json:"app_slug,omitempty"`
	AppName        string `json:"app_name,omitempty"`
	BotName        string `json:"bot_name,omitempty"`
	HTMLURL        string `json:"html_url,omitempty"`
	InstallURL     string `json:"install_url,omitempty"`
	ConfigureURL   string `json:"configure_url,omitempty"`
	AccountLogin   string `json:"account_login,omitempty"`
	AccountType    string `json:"account_type,omitempty"`
	InstallationID int64  `json:"installation_id,omitempty"`
	WebhookEnabled bool   `json:"webhook_enabled,omitempty"`
	WebhookURL     string `json:"webhook_url,omitempty"`
	PublicURL      string `json:"public_url,omitempty"`
	UpdatedBy      string `json:"updated_by,omitempty"`
	UpdatedAt      string `json:"updated_at,omitempty"`
}

// ManifestStart is returned when starting the one-click GitHub App manifest flow.
type ManifestStart struct {
	StartURL string `json:"start_url"`
}

// SetGitHubAppReq manually connects an existing GitHub App.
type SetGitHubAppReq struct {
	AppID          int64  `json:"app_id"`
	PrivateKey     string `json:"private_key"`
	InstallationID int64  `json:"installation_id,omitempty"`
	WebhookSecret  string `json:"webhook_secret,omitempty"`
}

// botGitIdentity returns the Git author/committer name and email for an App's bot.
func botGitIdentity(app *store.GitHubApp) (name, email string) {
	if app == nil || app.AppSlug == "" {
		return "", ""
	}
	login := app.AppSlug + "[bot]"
	id := app.BotUserID
	if id <= 0 {
		id = app.AppID
	}
	return login, fmt.Sprintf("%d+%s@users.noreply.github.com", id, login)
}

func (s *Service) githubAppWebhookURL() string {
	if s.HooksURL == nil {
		return ""
	}
	base := strings.TrimSuffix(s.HooksURL(), "/")
	if base == "" {
		return ""
	}
	return base + "/hooks/github-app"
}

func (s *Service) githubAppStatus(app *store.GitHubApp) *GitHubAppStatus {
	st := &GitHubAppStatus{
		WebhookURL: s.githubAppWebhookURL(),
	}
	if s.PublicURL != nil {
		st.PublicURL = strings.TrimSuffix(s.PublicURL(), "/")
	}
	if app == nil {
		return st
	}
	web := s.GitHub.Web()
	st.Configured = true
	st.Installed = app.InstallationID > 0
	st.AppID = app.AppID
	st.AppSlug = app.AppSlug
	st.AppName = app.AppName
	if app.AppSlug != "" {
		st.BotName = app.AppSlug + "[bot]"
		st.InstallURL = web + "/apps/" + url.PathEscape(app.AppSlug) + "/installations/new"
	}
	st.HTMLURL = app.HTMLURL
	st.AccountLogin = app.AccountLogin
	st.AccountType = app.AccountType
	st.InstallationID = app.InstallationID
	if app.InstallationID > 0 {
		if strings.EqualFold(app.AccountType, "Organization") && app.AccountLogin != "" {
			st.ConfigureURL = fmt.Sprintf("%s/organizations/%s/settings/installations/%d", web, url.PathEscape(app.AccountLogin), app.InstallationID)
		} else {
			st.ConfigureURL = fmt.Sprintf("%s/settings/installations/%d", web, app.InstallationID)
		}
	}
	st.WebhookEnabled = len(app.WebhookSecret) > 0 && st.WebhookURL != ""
	st.UpdatedBy = app.UpdatedBy
	st.UpdatedAt = app.UpdatedAt
	return st
}

// GetGitHubApp returns the status of the organization GitHub App.
// Non-admins receive only the shared connection summary needed by the UI.
func (s *Service) GetGitHubApp(ctx context.Context, actor *store.User) (*GitHubAppStatus, error) {
	if err := authz.Can(actor, authz.ReadShared, authz.Resource{}); err != nil {
		return nil, err
	}
	app, err := s.Store.GetGitHubApp(ctx)
	if errors.Is(err, store.ErrNotFound) {
		app = nil
	} else if err != nil {
		return nil, err
	}
	st := s.githubAppStatus(app)
	if actor.Role != store.RoleAdmin {
		return &GitHubAppStatus{
			Configured:   st.Configured,
			Installed:    st.Installed,
			AccountLogin: st.AccountLogin,
			BotName:      st.BotName,
		}, nil
	}
	return st, nil
}

// StartGitHubAppManifest prepares a one-click GitHub App manifest registration.
// requestOrigin is used only when PublicURL is not configured.
func (s *Service) StartGitHubAppManifest(ctx context.Context, actor *store.User, org, requestOrigin string) (*ManifestStart, error) {
	if err := authz.Can(actor, authz.GitHubAppManage, authz.Resource{}); err != nil {
		return nil, err
	}
	org = strings.TrimSpace(org)
	if org != "" && !githubOrgRe.MatchString(org) {
		return nil, invalid("invalid GitHub organization name %q", org)
	}
	baseURL := ""
	if s.PublicURL != nil {
		baseURL = strings.TrimSuffix(s.PublicURL(), "/")
	}
	if baseURL == "" {
		baseURL = strings.TrimSuffix(requestOrigin, "/")
	}
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, invalid("Cot has no public URL; start cotd with --public-url or connect an existing app")
	}
	baseURL = u.Scheme + "://" + u.Host

	name := "Cot"
	if org != "" {
		name = "Cot " + org
	} else if h := u.Hostname(); h != "" && h != "localhost" && h != "127.0.0.1" {
		name = "Cot " + h
	}
	if len(name) > 34 {
		name = strings.TrimRight(name[:34], " -.")
	}

	hookAttr := map[string]any{"active": false}
	if wh := s.githubAppWebhookURL(); wh != "" {
		hookAttr = map[string]any{"url": wh, "active": true}
	}
	manifest := map[string]any{
		"name":            name,
		"url":             baseURL,
		"hook_attributes": hookAttr,
		"redirect_url":    baseURL + "/github-app/callback",
		"setup_url":       baseURL + "/github-app/installed",
		"setup_on_update": true,
		"public":          false,
		"default_permissions": map[string]string{
			"contents":      "write",
			"pull_requests": "write",
			"issues":        "write",
			"checks":        "read",
			"actions":       "read",
			"metadata":      "read",
		},
		"default_events": []string{
			"pull_request",
			"pull_request_review",
			"issues",
			"issue_comment",
			"push",
			"workflow_run",
			"check_run",
		},
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}

	launch := randomToken()
	state := randomToken()
	action := s.GitHub.Web() + "/settings/apps/new?state=" + url.QueryEscape(state)
	if org != "" {
		action = s.GitHub.Web() + "/organizations/" + url.PathEscape(org) + "/settings/apps/new?state=" + url.QueryEscape(state)
	}
	pending := ghManifestPending{
		UserID:   actor.ID,
		Org:      org,
		Action:   action,
		Manifest: string(manifestBytes),
		Expires:  time.Now().Add(ghManifestTTL),
	}

	s.ghApp.manifestMu.Lock()
	s.sweepManifestsLocked()
	if s.ghApp.launches == nil {
		s.ghApp.launches = map[string]ghManifestPending{}
		s.ghApp.states = map[string]ghManifestPending{}
	}
	s.ghApp.launches[launch] = pending
	s.ghApp.states[state] = pending
	s.ghApp.manifestMu.Unlock()

	return &ManifestStart{StartURL: "/github-app/start?token=" + url.QueryEscape(launch)}, nil
}

func (s *Service) sweepManifestsLocked() {
	now := time.Now()
	for k, v := range s.ghApp.launches {
		if now.After(v.Expires) {
			delete(s.ghApp.launches, k)
		}
	}
	for k, v := range s.ghApp.states {
		if now.After(v.Expires) {
			delete(s.ghApp.states, k)
		}
	}
}

// ConsumeGitHubAppLaunch pops a one-time manifest launch token for actor and
// returns the GitHub form action URL and manifest JSON.
func (s *Service) ConsumeGitHubAppLaunch(actor *store.User, launchToken string) (actionURL, manifestJSON string, err error) {
	if err := authz.Can(actor, authz.GitHubAppManage, authz.Resource{}); err != nil {
		return "", "", err
	}
	s.ghApp.manifestMu.Lock()
	defer s.ghApp.manifestMu.Unlock()
	s.sweepManifestsLocked()
	p, ok := s.ghApp.launches[launchToken]
	if !ok || p.UserID != actor.ID {
		return "", "", invalid("this GitHub App setup link expired; start again from Settings")
	}
	delete(s.ghApp.launches, launchToken)
	return p.Action, p.Manifest, nil
}

// CompleteGitHubAppManifest handles GitHub's redirect after App creation,
// exchanges code for credentials, saves them sealed, and returns the URL to
// install the App on the organization.
func (s *Service) CompleteGitHubAppManifest(ctx context.Context, actor *store.User, code, state string) (string, error) {
	if err := authz.Can(actor, authz.GitHubAppManage, authz.Resource{}); err != nil {
		return "", err
	}
	if code == "" || state == "" {
		return "", invalid("GitHub did not return an authorization code")
	}
	s.ghApp.manifestMu.Lock()
	s.sweepManifestsLocked()
	p, ok := s.ghApp.states[state]
	if ok && p.UserID == actor.ID {
		delete(s.ghApp.states, state)
	} else {
		ok = false
	}
	s.ghApp.manifestMu.Unlock()
	if !ok {
		return "", invalid("this GitHub App setup expired or started in another session; try again from Settings")
	}

	conv, err := s.GitHub.ConvertManifest(ctx, code)
	if err != nil {
		return "", fmt.Errorf("create GitHub App: %w", ghErr(err))
	}
	if _, err := github.ParsePrivateKey([]byte(conv.PEM)); err != nil {
		return "", fmt.Errorf("GitHub returned an unreadable private key: %w", err)
	}
	sealedKey, err := s.Secrets.Seal(githubAppKeyLabel, conv.PEM)
	if err != nil {
		return "", fmt.Errorf("encrypt GitHub App private key: %w", err)
	}
	var sealedWH []byte
	if conv.WebhookSecret != "" {
		sealedWH, err = s.Secrets.Seal(githubAppWebhookLabel, conv.WebhookSecret)
		if err != nil {
			return "", fmt.Errorf("encrypt GitHub App webhook secret: %w", err)
		}
	}
	botID := int64(0)
	if bu, err := s.GitHub.BotUser(ctx, "", conv.Slug); err == nil && bu.ID > 0 {
		botID = bu.ID
	}

	app := &store.GitHubApp{
		AppID:         conv.ID,
		AppSlug:       conv.Slug,
		AppName:       conv.Name,
		HTMLURL:       conv.HTMLURL,
		AccountLogin:  conv.Owner.Login,
		AccountType:   conv.Owner.Type,
		BotUserID:     botID,
		PrivateKey:    sealedKey,
		WebhookSecret: sealedWH,
		UpdatedBy:     actor.ID,
	}
	if err := s.Store.PutGitHubApp(ctx, app); err != nil {
		return "", err
	}
	s.ghApp.clearToken()
	s.refreshGitHubAppSandboxes(ctx)
	s.Audit.Record(ctx, actor.ID, "github_app.create", "github_app", fmt.Sprint(app.AppID), map[string]any{
		"slug": app.AppSlug, "owner": app.AccountLogin,
	})
	return s.githubAppStatus(app).InstallURL, nil
}

// CompleteGitHubAppInstall verifies and binds an installation ID after the
// admin installs the App on GitHub.
func (s *Service) CompleteGitHubAppInstall(ctx context.Context, actor *store.User, installationID int64) (*GitHubAppStatus, error) {
	if err := authz.Can(actor, authz.GitHubAppManage, authz.Resource{}); err != nil {
		return nil, err
	}
	return s.bindGitHubAppInstallation(ctx, actor, installationID)
}

// SyncGitHubApp re-queries GitHub for installations of the configured App and
// binds installationID (or the sole installation when installationID is 0).
func (s *Service) SyncGitHubApp(ctx context.Context, actor *store.User, installationID int64) (*GitHubAppStatus, error) {
	if err := authz.Can(actor, authz.GitHubAppManage, authz.Resource{}); err != nil {
		return nil, err
	}
	return s.bindGitHubAppInstallation(ctx, actor, installationID)
}

// ListGitHubAppInstallations returns all installations of the configured App.
func (s *Service) ListGitHubAppInstallations(ctx context.Context, actor *store.User) ([]github.Installation, error) {
	if err := authz.Can(actor, authz.GitHubAppManage, authz.Resource{}); err != nil {
		return nil, err
	}
	app, err := s.Store.GetGitHubApp(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return []github.Installation{}, nil
	}
	if err != nil {
		return nil, err
	}
	jwt, err := s.appJWT(app)
	if err != nil {
		return nil, err
	}
	insts, err := s.GitHub.Installations(ctx, jwt)
	if err != nil {
		return nil, ghErr(err)
	}
	if insts == nil {
		insts = []github.Installation{}
	}
	return insts, nil
}

// SetGitHubApp manually connects an existing GitHub App by ID and PEM private key.
func (s *Service) SetGitHubApp(ctx context.Context, actor *store.User, req SetGitHubAppReq) (*GitHubAppStatus, error) {
	if err := authz.Can(actor, authz.GitHubAppManage, authz.Resource{}); err != nil {
		return nil, err
	}
	if req.AppID <= 0 {
		return nil, invalid("app ID must be a positive number")
	}
	pemKey := strings.TrimSpace(req.PrivateKey)
	if _, err := github.ParsePrivateKey([]byte(pemKey)); err != nil {
		return nil, invalid("%v", err)
	}
	jwt, err := github.AppJWT(req.AppID, []byte(pemKey), time.Now())
	if err != nil {
		return nil, invalid("%v", err)
	}
	info, err := s.GitHub.App(ctx, jwt)
	if err != nil {
		return nil, invalid("GitHub rejected this App ID or private key: %v", ghErr(err))
	}
	insts, err := s.GitHub.Installations(ctx, jwt)
	if err != nil {
		return nil, ghErr(err)
	}
	var chosen *github.Installation
	if req.InstallationID > 0 {
		for i := range insts {
			if insts[i].ID == req.InstallationID {
				chosen = &insts[i]
				break
			}
		}
		if chosen == nil {
			return nil, invalid("installation %d does not belong to %s", req.InstallationID, info.Name)
		}
	} else if len(insts) == 1 {
		chosen = &insts[0]
	}

	sealedKey, err := s.Secrets.Seal(githubAppKeyLabel, pemKey)
	if err != nil {
		return nil, fmt.Errorf("encrypt GitHub App private key: %w", err)
	}
	var sealedWH []byte
	if wh := strings.TrimSpace(req.WebhookSecret); wh != "" {
		sealedWH, err = s.Secrets.Seal(githubAppWebhookLabel, wh)
		if err != nil {
			return nil, fmt.Errorf("encrypt GitHub App webhook secret: %w", err)
		}
	}

	app := &store.GitHubApp{
		AppID:         info.ID,
		AppSlug:       info.Slug,
		AppName:       info.Name,
		HTMLURL:       info.HTMLURL,
		AccountLogin:  info.Owner.Login,
		AccountType:   info.Owner.Type,
		PrivateKey:    sealedKey,
		WebhookSecret: sealedWH,
		UpdatedBy:     actor.ID,
	}
	var minted *github.InstallationToken
	if chosen != nil {
		tok, err := s.GitHub.CreateInstallationToken(ctx, jwt, chosen.ID)
		if err != nil {
			return nil, ghErr(err)
		}
		minted = tok
		app.InstallationID = chosen.ID
		app.AccountLogin = chosen.Account.Login
		app.AccountType = chosen.Account.Type
		if bu, err := s.GitHub.BotUser(ctx, tok.Token, info.Slug); err == nil && bu.ID > 0 {
			app.BotUserID = bu.ID
		}
	} else if bu, err := s.GitHub.BotUser(ctx, "", info.Slug); err == nil && bu.ID > 0 {
		app.BotUserID = bu.ID
	}

	if err := s.Store.PutGitHubApp(ctx, app); err != nil {
		return nil, err
	}
	if minted != nil {
		s.cacheAppToken(chosen.ID, minted)
	} else {
		s.ghApp.clearToken()
	}
	s.Audit.Record(ctx, actor.ID, "github_app.set", "github_app", fmt.Sprint(app.AppID), map[string]any{
		"slug": app.AppSlug, "account": app.AccountLogin, "installation_id": app.InstallationID,
	})
	s.refreshGitHubAppSandboxes(ctx)
	return s.githubAppStatus(app), nil
}

// DeleteGitHubApp removes the organization GitHub App configuration.
func (s *Service) DeleteGitHubApp(ctx context.Context, actor *store.User) error {
	if err := authz.Can(actor, authz.GitHubAppManage, authz.Resource{}); err != nil {
		return err
	}
	app, err := s.Store.GetGitHubApp(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := s.Store.DeleteGitHubApp(ctx); err != nil {
		return err
	}
	s.ghApp.clearToken()
	s.Audit.Record(ctx, actor.ID, "github_app.delete", "github_app", fmt.Sprint(app.AppID), map[string]any{
		"slug": app.AppSlug, "account": app.AccountLogin,
	})
	s.refreshGitHubAppSandboxes(ctx)
	return nil
}

func (s *Service) bindGitHubAppInstallation(ctx context.Context, actor *store.User, installationID int64) (*GitHubAppStatus, error) {
	app, err := s.Store.GetGitHubApp(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return nil, invalid("no GitHub App is configured yet")
	}
	if err != nil {
		return nil, err
	}
	jwt, err := s.appJWT(app)
	if err != nil {
		return nil, err
	}
	insts, err := s.GitHub.Installations(ctx, jwt)
	if err != nil {
		return nil, ghErr(err)
	}
	var chosen *github.Installation
	switch {
	case installationID > 0:
		for i := range insts {
			if insts[i].ID == installationID {
				chosen = &insts[i]
				break
			}
		}
		if chosen == nil {
			return nil, invalid("installation %d was not found for %s", installationID, app.AppName)
		}
	case len(insts) == 0:
		app.InstallationID = 0
		app.UpdatedBy = actor.ID
		if err := s.Store.PutGitHubApp(ctx, app); err != nil {
			return nil, err
		}
		s.ghApp.clearToken()
		s.refreshGitHubAppSandboxes(ctx)
		return s.githubAppStatus(app), nil
	case len(insts) == 1:
		chosen = &insts[0]
	default:
		// Keep current installation if still valid, otherwise require selection.
		for i := range insts {
			if insts[i].ID == app.InstallationID {
				chosen = &insts[i]
				break
			}
		}
		if chosen == nil {
			return nil, invalid("the GitHub App is installed on %d accounts; pick one in Settings → GitHub App", len(insts))
		}
	}

	tok, err := s.GitHub.CreateInstallationToken(ctx, jwt, chosen.ID)
	if err != nil {
		return nil, ghErr(err)
	}
	app.InstallationID = chosen.ID
	app.AccountLogin = chosen.Account.Login
	app.AccountType = chosen.Account.Type
	app.UpdatedBy = actor.ID
	if app.BotUserID <= 0 && app.AppSlug != "" {
		if bu, err := s.GitHub.BotUser(ctx, tok.Token, app.AppSlug); err == nil && bu.ID > 0 {
			app.BotUserID = bu.ID
		}
	}
	if err := s.Store.PutGitHubApp(ctx, app); err != nil {
		return nil, err
	}
	s.cacheAppToken(chosen.ID, tok)
	s.Audit.Record(ctx, actor.ID, "github_app.install", "github_app", fmt.Sprint(app.AppID), map[string]any{
		"account": app.AccountLogin, "installation_id": app.InstallationID,
	})
	s.refreshGitHubAppSandboxes(ctx)
	return s.githubAppStatus(app), nil
}

func (s *Service) appJWT(app *store.GitHubApp) (string, error) {
	pemStr, err := s.Secrets.Open(githubAppKeyLabel, app.PrivateKey)
	if err != nil {
		return "", fmt.Errorf("read GitHub App private key: %w", err)
	}
	return github.AppJWT(app.AppID, []byte(pemStr), time.Now())
}

func (s *Service) cacheAppToken(instID int64, tok *github.InstallationToken) {
	exp := tok.ExpiresAt
	if exp.IsZero() {
		exp = time.Now().Add(time.Hour)
	}
	s.ghApp.tokenMu.Lock()
	s.ghApp.token = tok.Token
	s.ghApp.tokenInstID = instID
	s.ghApp.tokenExp = exp
	s.ghApp.tokenMu.Unlock()
}

// githubAppToken returns a valid installation token for the configured org
// GitHub App, minting and caching a fresh one when needed.
func (s *Service) githubAppToken(ctx context.Context) (string, *store.GitHubApp, error) {
	app, err := s.Store.GetGitHubApp(ctx)
	if errors.Is(err, store.ErrNotFound) || (err == nil && app.InstallationID <= 0) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	s.ghApp.tokenMu.Lock()
	if s.ghApp.token != "" && s.ghApp.tokenInstID == app.InstallationID && time.Until(s.ghApp.tokenExp) > ghTokenRefreshLead {
		tok := s.ghApp.token
		s.ghApp.tokenMu.Unlock()
		return tok, app, nil
	}
	s.ghApp.tokenMu.Unlock()

	return s.mintGitHubAppToken(ctx, app)
}

func (s *Service) mintGitHubAppToken(ctx context.Context, app *store.GitHubApp) (string, *store.GitHubApp, error) {
	jwt, err := s.appJWT(app)
	if err != nil {
		return "", app, err
	}
	tok, err := s.GitHub.CreateInstallationToken(ctx, jwt, app.InstallationID)
	if err != nil {
		return "", app, err
	}
	s.cacheAppToken(app.InstallationID, tok)
	return tok.Token, app, nil
}

// RefreshGitHubAppTokens mints a fresh installation token before expiry and
// pushes it to the egress proxies of running sandboxes that rely on the App.
// It also pushes tokens that were re-minted on demand since the last push.
func (s *Service) RefreshGitHubAppTokens(ctx context.Context) {
	app, err := s.Store.GetGitHubApp(ctx)
	if err != nil || app.InstallationID <= 0 {
		return
	}
	s.ghApp.tokenMu.Lock()
	tok := s.ghApp.token
	fresh := tok != "" && s.ghApp.tokenInstID == app.InstallationID && time.Until(s.ghApp.tokenExp) > ghTokenTickLead
	pushed := s.ghApp.pushedToken
	s.ghApp.tokenMu.Unlock()

	if !fresh {
		if tok, _, err = s.mintGitHubAppToken(ctx, app); err != nil {
			s.Log.Warn("refresh GitHub App installation token", "err", err)
			return
		}
	}
	if tok != "" && tok != pushed {
		if s.refreshGitHubAppSandboxes(ctx) {
			s.ghApp.tokenMu.Lock()
			if s.ghApp.token == tok {
				s.ghApp.pushedToken = tok
			}
			s.ghApp.tokenMu.Unlock()
		}
	}
}

// refreshGitHubAppSandboxes updates the egress proxy secrets of all running
// sandboxes whose owners do not have a personal GitHub token. It returns true
// only when every eligible running sandbox was updated.
func (s *Service) refreshGitHubAppSandboxes(ctx context.Context) bool {
	sbxs, err := s.Store.ListSandboxes(ctx, "")
	if err != nil {
		s.Log.Warn("refresh GitHub App sandboxes", "err", err)
		return false
	}
	ok := true
	for _, x := range sbxs {
		if x.Status != store.SandboxRunning || x.Folder != "" {
			continue
		}
		owner, err := s.Store.GetUser(ctx, x.OwnerUserID)
		if err != nil {
			ok = false
			continue
		}
		if s.personalGitHubToken(ctx, owner) != "" {
			continue
		}
		if _, err := s.sandboxEnvWithErr(ctx, owner, x); err != nil {
			ok = false
		}
	}
	return ok
}
