// Package cloud is a local cotd's client for a Cot server. The local cotd calls
// the server's API as its user: the server never calls the user's computer.
//
// In a tailnet or through an SSH tunnel, the server knows who calls from the
// connection. A server on the internet needs a session cookie, which the user
// gets by signing in in their browser (see package webauth).
package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

const (
	requestHeader = "X-Cot-Request"
	sessionCookie = "__Host-cot_session" // webauth.SessionCookie
	maxAnswer     = 256 << 20
)

// ErrSignIn: the server wants a sign-in in the browser first.
var ErrSignIn = errors.New("sign in to the server first")

// Error is an answer that refuses a request.
type Error struct {
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

// Client calls one server.
type Client struct {
	URL    string // scheme and host, without a slash at the end
	Cookie string // the session cookie's value, if the server needs one
}

// ParseAddress turns what a person types into a server's address. Outside this
// computer and tailnets, it must be https: requests carry a sign-in.
func ParseAddress(s string) (string, error) {
	s = strings.TrimSpace(s)
	bad := fmt.Errorf("%q is not an address, such as http://localhost:7780 or https://cot.example.com", s)
	if s == "" {
		return "", errors.New("type the address of your Cot server")
	}
	typed := strings.Contains(s, "://")
	if !typed {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(u.Host, " \t%") {
		return "", bad
	}
	if u.Scheme == "http" && !private(u.Hostname()) {
		if typed {
			return "", fmt.Errorf("%s needs https: outside your computer and tailnet, http would send your sign-in unprotected", u.Host)
		}
		u.Scheme = "https"
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

var tailnet4, tailnet6 = netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("fd7a:115c:a1e0::/48")

// private: traffic to the host stays on this computer or in the tailnet. The
// desktop app has the same rule (address.rs).
func private(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.IsLoopback() || tailnet4.Contains(ip) || tailnet6.Contains(ip)
	}
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	return h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".ts.net") || !strings.Contains(h, ".")
}

var transport = &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	TLSHandshakeTimeout:   10 * time.Second,
	ResponseHeaderTimeout: 5 * time.Minute, // it packs a session's work first
	IdleConnTimeout:       60 * time.Second,
}

// Find checks that a Cot server answers at address, and returns the address it
// settles on: in a tailnet, http://cot goes on to https://cot.<tailnet>.ts.net.
func Find(ctx context.Context, address string) (string, error) {
	at, err := ParseAddress(address)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	c := http.Client{Transport: transport, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 2 {
			return errors.New("too many redirects")
		}
		_, err := ParseAddress(r.URL.Scheme + "://" + r.URL.Host)
		return err
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at+"/ui-config.json", nil)
	if err != nil {
		return "", err
	}
	res, err := c.Do(req)
	if err != nil {
		return "", noAnswer(at, err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusMisdirectedRequest {
		return "", fmt.Errorf("Cot runs at %s but does not know that name. Add it there with cotd --web-host", at)
	}
	var cfg struct {
		Dev   *bool `json:"dev"`
		Local bool  `json:"local"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&cfg) != nil || cfg.Dev == nil {
		return "", fmt.Errorf("%s answers, but it is not a Cot server", at)
	}
	if cfg.Local {
		return "", errors.New("that is the Cot on this computer; give the address of your server")
	}
	return ParseAddress(res.Request.URL.Scheme + "://" + res.Request.URL.Host)
}

func noAnswer(at string, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err // without the address a second time
	}
	return fmt.Errorf("no answer from %s (%v). Check that Cot runs there, and that Tailscale is connected if you use it", at, err)
}

// http does not follow redirects: one could take the cookie or the work
// somewhere else.
func (c *Client) http() *http.Client {
	return &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (c *Client) send(ctx context.Context, method, path string, in any) (*http.Response, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set(requestHeader, "1")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Cookie != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: c.Cookie})
	}
	res, err := c.http().Do(req)
	if err != nil {
		if ctx.Err() == context.Canceled {
			return nil, ctx.Err()
		}
		return nil, noAnswer(c.URL, err)
	}
	return res, nil
}

// answer decodes a response into out, or into an error.
func (c *Client) answer(res *http.Response, out any) error {
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&e)
		switch {
		case e.Code == "signin":
			return ErrSignIn
		case e.Error != "":
		case res.StatusCode == http.StatusRequestEntityTooLarge:
			e.Error = "the proxy in front of " + c.URL + " refuses requests this large; raise its limit, or push your commits first"
		default:
			e.Error = fmt.Sprintf("%s answered %s", c.URL, res.Status)
		}
		return &Error{Status: res.StatusCode, Msg: strings.TrimPrefix(e.Error, "invalid request: ")}
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxAnswer)).Decode(out); err != nil {
		return fmt.Errorf("cannot read the answer of %s: %w", c.URL, err)
	}
	return nil
}

// Do calls the server's API. in and out may be nil.
func (c *Client) Do(ctx context.Context, method, path string, in, out any) error {
	res, err := c.send(ctx, method, "/api/v1"+path, in)
	if err != nil {
		return err
	}
	return c.answer(res, out)
}

// SignIn is a sign-in that waits for the user's browser.
type SignIn struct {
	ID     string `json:"id"`
	Code   string `json:"code"` // shown here and in the browser
	Secret string `json:"secret"`
	URL    string `json:"url"`
}

// StartSignIn asks the server for a sign-in.
func (c *Client) StartSignIn(ctx context.Context) (SignIn, error) {
	var s SignIn
	res, err := c.send(ctx, http.MethodPost, "/auth/handoff", struct{}{})
	if err == nil {
		err = c.answer(res, &s)
	}
	if err == nil && (s.ID == "" || !strings.HasPrefix(s.URL, c.URL+"/")) {
		err = fmt.Errorf("%s offers no sign-in that Cot knows", c.URL)
	}
	return s, err
}

// Poll returns the session cookie once the user has confirmed s, and "" until
// then.
func (c *Client) Poll(ctx context.Context, s SignIn) (string, error) {
	res, err := c.send(ctx, http.MethodPost, "/auth/handoff/poll", map[string]string{"id": s.ID, "secret": s.Secret})
	if err != nil {
		return "", err
	}
	waiting := res.StatusCode == http.StatusAccepted
	cookies := res.Cookies()
	if err := c.answer(res, nil); err != nil || waiting {
		return "", err
	}
	for _, k := range cookies {
		if k.Name == sessionCookie && k.Value != "" {
			return k.Value, nil
		}
	}
	return "", errors.New("the server did not finish the sign-in; start it again")
}

// SignOut ends the session of the cookie.
func (c *Client) SignOut(ctx context.Context) error {
	res, err := c.send(ctx, http.MethodPost, "/auth/signout", struct{}{})
	if err != nil {
		return err
	}
	return c.answer(res, nil)
}
