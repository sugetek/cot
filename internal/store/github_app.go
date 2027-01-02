package store

import (
	"context"
	"database/sql"
	"errors"
)

// GitHubApp is the organization-wide GitHub App configuration (singleton row).
// PrivateKey and WebhookSecret are sealed with the server's secrets key and
// never leave cotd.
type GitHubApp struct {
	AppID          int64  `json:"app_id"`
	AppSlug        string `json:"app_slug"`
	AppName        string `json:"app_name"`
	HTMLURL        string `json:"html_url,omitempty"`
	AccountLogin   string `json:"account_login,omitempty"`
	AccountType    string `json:"account_type,omitempty"`
	InstallationID int64  `json:"installation_id,omitempty"`
	BotUserID      int64  `json:"-"`
	PrivateKey     []byte `json:"-"`
	WebhookSecret  []byte `json:"-"`
	UpdatedBy      string `json:"updated_by,omitempty"`
	UpdatedAt      string `json:"updated_at,omitempty"`
}

// GetGitHubApp returns the configured GitHub App, or ErrNotFound.
func (s *Store) GetGitHubApp(ctx context.Context) (*GitHubApp, error) {
	var a GitHubApp
	err := s.db.QueryRowContext(ctx, `SELECT app_id, app_slug, app_name, html_url, account_login, account_type,
		installation_id, bot_user_id, private_key, webhook_secret, updated_by, updated_at
		FROM github_app WHERE id = 1`).Scan(
		&a.AppID, &a.AppSlug, &a.AppName, &a.HTMLURL, &a.AccountLogin, &a.AccountType,
		&a.InstallationID, &a.BotUserID, &a.PrivateKey, &a.WebhookSecret, &a.UpdatedBy, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// PutGitHubApp stores or replaces the GitHub App configuration.
func (s *Store) PutGitHubApp(ctx context.Context, a *GitHubApp) error {
	a.UpdatedAt = now()
	_, err := s.db.ExecContext(ctx, `INSERT INTO github_app (
			id, app_id, app_slug, app_name, html_url, account_login, account_type,
			installation_id, bot_user_id, private_key, webhook_secret, updated_by, updated_at
		) VALUES (1,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT (id) DO UPDATE SET
			app_id=excluded.app_id, app_slug=excluded.app_slug, app_name=excluded.app_name,
			html_url=excluded.html_url, account_login=excluded.account_login, account_type=excluded.account_type,
			installation_id=excluded.installation_id, bot_user_id=excluded.bot_user_id,
			private_key=excluded.private_key, webhook_secret=excluded.webhook_secret,
			updated_by=excluded.updated_by, updated_at=excluded.updated_at`,
		a.AppID, a.AppSlug, a.AppName, a.HTMLURL, a.AccountLogin, a.AccountType,
		a.InstallationID, a.BotUserID, a.PrivateKey, a.WebhookSecret, a.UpdatedBy, a.UpdatedAt)
	return mapErr(err)
}

// DeleteGitHubApp removes the GitHub App configuration.
func (s *Store) DeleteGitHubApp(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM github_app WHERE id = 1`)
	return mapErr(err)
}
