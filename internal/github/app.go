package github

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ParsePrivateKey parses a GitHub App's RSA private key PEM (PKCS#1 or PKCS#8).
func ParsePrivateKey(pemBytes []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("private key is not a PEM block")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("private key must be an RSA key in PKCS#1 or PKCS#8 PEM format")
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("private key must be an RSA key")
	}
	return rk, nil
}

// AppJWT signs a short-lived RS256 JWT authenticating as a GitHub App.
func AppJWT(appID int64, pemBytes []byte, now time.Time) (string, error) {
	if appID <= 0 {
		return "", errors.New("app ID must be positive")
	}
	key, err := ParsePrivateKey(pemBytes)
	if err != nil {
		return "", err
	}
	hdr, _ := json.Marshal(struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
	}{Alg: "RS256", Typ: "JWT"})
	claims, _ := json.Marshal(struct {
		IAT int64  `json:"iat"`
		EXP int64  `json:"exp"`
		ISS string `json:"iss"`
	}{
		IAT: now.Add(-60 * time.Second).Unix(),
		EXP: now.Add(9 * time.Minute).Unix(),
		ISS: strconv.FormatInt(appID, 10),
	})
	signing := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", fmt.Errorf("sign GitHub App JWT: %w", err)
	}
	return signing + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// AppInfo is a GitHub App's metadata from GET /app.
type AppInfo struct {
	ID      int64  `json:"id"`
	Slug    string `json:"slug"`
	Name    string `json:"name"`
	HTMLURL string `json:"html_url"`
	Owner   struct {
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"owner"`
}

// ManifestApp is the App created by POST /app-manifests/{code}/conversions.
type ManifestApp struct {
	AppInfo
	PEM           string `json:"pem"`
	WebhookSecret string `json:"webhook_secret"`
}

// Installation is an account where a GitHub App is installed.
type Installation struct {
	ID      int64 `json:"id"`
	Account struct {
		Login string `json:"login"`
		Type  string `json:"type"` // Organization | User
	} `json:"account"`
	RepositorySelection string `json:"repository_selection"` // all | selected
	HTMLURL             string `json:"html_url"`
}

// InstallationToken is a short-lived token scoped to an App installation.
type InstallationToken struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// ConvertManifest exchanges a GitHub App manifest code for the newly created App.
func (c *Client) ConvertManifest(ctx context.Context, code string) (*ManifestApp, error) {
	if code == "" || strings.ContainsAny(code, "/?&# \t\r\n") {
		return nil, errors.New("invalid GitHub App manifest code")
	}
	var out ManifestApp
	if err := c.do(ctx, "", "POST", "/app-manifests/"+url.PathEscape(code)+"/conversions", nil, &out); err != nil {
		return nil, err
	}
	if out.ID <= 0 || out.PEM == "" {
		return nil, errors.New("GitHub returned an incomplete App manifest response")
	}
	return &out, nil
}

// App returns metadata for the GitHub App authenticated by jwt.
func (c *Client) App(ctx context.Context, jwt string) (*AppInfo, error) {
	var out AppInfo
	if err := c.do(ctx, jwt, "GET", "/app", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Installations lists installations of the GitHub App authenticated by jwt.
func (c *Client) Installations(ctx context.Context, jwt string) ([]Installation, error) {
	var out []Installation
	for page := 1; page <= 5; page++ {
		var batch []Installation
		if err := c.do(ctx, jwt, "GET", fmt.Sprintf("/app/installations?per_page=100&page=%d", page), nil, &batch); err != nil {
			return nil, err
		}
		out = append(out, batch...)
		if len(batch) < 100 {
			break
		}
	}
	return out, nil
}

// CreateInstallationToken mints an access token for one installation.
func (c *Client) CreateInstallationToken(ctx context.Context, jwt string, installationID int64) (*InstallationToken, error) {
	if installationID <= 0 {
		return nil, errors.New("installation ID must be positive")
	}
	var out InstallationToken
	if err := c.do(ctx, jwt, "POST", fmt.Sprintf("/app/installations/%d/access_tokens", installationID), nil, &out); err != nil {
		return nil, err
	}
	if out.Token == "" {
		return nil, errors.New("GitHub returned an empty installation token")
	}
	return &out, nil
}

// InstallationRepos lists the repositories an installation token can access,
// most recently pushed first.
func (c *Client) InstallationRepos(ctx context.Context, token string) ([]Repo, error) {
	out := []Repo{}
	for page := 1; page <= 5; page++ {
		var res struct {
			Repositories []Repo `json:"repositories"`
		}
		if err := c.do(ctx, token, "GET", fmt.Sprintf("/installation/repositories?per_page=100&page=%d", page), nil, &res); err != nil {
			return nil, err
		}
		for _, r := range res.Repositories {
			if !r.Archived {
				out = append(out, r)
			}
		}
		if len(res.Repositories) < 100 {
			break
		}
	}
	slices.SortFunc(out, func(a, b Repo) int {
		return strings.Compare(b.PushedAt, a.PushedAt)
	})
	return out, nil
}

// BotUser returns the GitHub user record for an App's bot (<slug>[bot]), used
// to form its noreply commit email.
func (c *Client) BotUser(ctx context.Context, token, slug string) (User, error) {
	if slug == "" {
		return User{}, errors.New("empty app slug")
	}
	var u User
	err := c.do(ctx, token, "GET", "/users/"+url.PathEscape(slug+"[bot]"), nil, &u)
	return u, err
}
