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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testKey(t *testing.T) (*rsa.PrivateKey, []byte, []byte) {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pkcs1 := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)})
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	pkcs8 := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	return k, pkcs1, pkcs8
}

func TestAppJWT(t *testing.T) {
	key, pkcs1, pkcs8 := testKey(t)
	now := time.Unix(1_700_000_000, 0)
	for name, pemKey := range map[string][]byte{"pkcs1": pkcs1, "pkcs8": pkcs8} {
		tok, err := AppJWT(12345, pemKey, now)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		parts := strings.Split(tok, ".")
		if len(parts) != 3 {
			t.Fatalf("%s: bad jwt %q", name, tok)
		}
		sig, err := base64.RawURLEncoding.DecodeString(parts[2])
		if err != nil {
			t.Fatalf("%s: sig decode: %v", name, err)
		}
		sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, sum[:], sig); err != nil {
			t.Fatalf("%s: verify: %v", name, err)
		}
		rawClaims, _ := base64.RawURLEncoding.DecodeString(parts[1])
		var claims struct {
			ISS string `json:"iss"`
			IAT int64  `json:"iat"`
			EXP int64  `json:"exp"`
		}
		if err := json.Unmarshal(rawClaims, &claims); err != nil {
			t.Fatal(err)
		}
		if claims.ISS != "12345" || claims.IAT != now.Add(-60*time.Second).Unix() || claims.EXP != now.Add(9*time.Minute).Unix() {
			t.Fatalf("%s: claims %+v", name, claims)
		}
	}
}

func TestAppAPI(t *testing.T) {
	_, pkcs1, _ := testKey(t)
	exp := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /app-manifests/code123/conversions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 42, "slug": "cot-acme", "name": "Cot Acme", "html_url": "https://github.com/apps/cot-acme",
				"pem": string(pkcs1), "webhook_secret": "whsec_abc",
				"owner": map[string]any{"login": "acme", "type": "Organization"},
			})
		case "GET /app":
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
				w.WriteHeader(401)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 42, "slug": "cot-acme", "name": "Cot Acme"})
		case "GET /app/installations":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 9001, "account": map[string]any{"login": "acme", "type": "Organization"}, "repository_selection": "all"},
			})
		case "POST /app/installations/9001/access_tokens":
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "ghs_tok123", "expires_at": exp.Format(time.RFC3339)})
		case "GET /installation/repositories":
			if r.Header.Get("Authorization") != "Bearer ghs_tok123" {
				w.WriteHeader(401)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total_count": 3,
				"repositories": []map[string]any{
					{"full_name": "acme/old", "pushed_at": "2025-01-01T00:00:00Z"},
					{"full_name": "acme/archived", "archived": true, "pushed_at": "2026-06-01T00:00:00Z"},
					{"full_name": "acme/new", "pushed_at": "2026-01-01T00:00:00Z"},
				},
			})
		case "GET /users/cot-acme[bot]":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 77777, "login": "cot-acme[bot]"})
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	c := Client{BaseURL: srv.URL}
	ctx := context.Background()

	conv, err := c.ConvertManifest(ctx, "code123")
	if err != nil || conv.ID != 42 || conv.Slug != "cot-acme" || conv.WebhookSecret != "whsec_abc" {
		t.Fatalf("ConvertManifest: %+v err=%v", conv, err)
	}
	jwt, err := AppJWT(conv.ID, []byte(conv.PEM), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	info, err := c.App(ctx, jwt)
	if err != nil || info.Name != "Cot Acme" {
		t.Fatalf("App: %+v err=%v", info, err)
	}
	insts, err := c.Installations(ctx, jwt)
	if err != nil || len(insts) != 1 || insts[0].ID != 9001 || insts[0].Account.Login != "acme" {
		t.Fatalf("Installations: %+v err=%v", insts, err)
	}
	itok, err := c.CreateInstallationToken(ctx, jwt, 9001)
	if err != nil || itok.Token != "ghs_tok123" || !itok.ExpiresAt.Equal(exp) {
		t.Fatalf("CreateInstallationToken: %+v err=%v", itok, err)
	}
	repos, err := c.InstallationRepos(ctx, itok.Token)
	if err != nil || len(repos) != 2 || repos[0].FullName != "acme/new" || repos[1].FullName != "acme/old" {
		t.Fatalf("InstallationRepos: %+v err=%v", repos, err)
	}
	bot, err := c.BotUser(ctx, itok.Token, "cot-acme")
	if err != nil || bot.ID != 77777 {
		t.Fatalf("BotUser: %+v err=%v", bot, err)
	}
}
