// Package github is the small part of the GitHub REST API Cot needs:
// listing a user's repositories and opening pull requests with their token.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Client calls the API. Tokens are passed per call and only sent to BaseURL.
type Client struct {
	BaseURL string // default https://api.github.com
	WebURL  string // default https://github.com
	HTTP    *http.Client
}

// Web returns GitHub's web origin without a trailing slash.
func (c *Client) Web() string {
	if c.WebURL != "" {
		return strings.TrimSuffix(c.WebURL, "/")
	}
	return "https://github.com"
}

// Error is an API error response.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string {
	switch e.Status {
	case http.StatusUnauthorized:
		return "GitHub rejected your token; replace it in Settings → Credentials"
	case http.StatusForbidden, http.StatusNotFound:
		return fmt.Sprintf("GitHub: %s (your token may lack access to this repository)", e.Message)
	}
	return "GitHub: " + e.Message
}

func (c *Client) do(ctx context.Context, token, method, path string, body, out any) error {
	base := c.BaseURL
	if base == "" {
		base = "https://api.github.com"
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "cot")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	res, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("reach GitHub: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		var e struct {
			Message string `json:"message"`
			Errors  []struct {
				Message string `json:"message"`
			} `json:"errors"`
		}
		_ = json.Unmarshal(data, &e)
		msg := e.Message
		for _, x := range e.Errors {
			if x.Message != "" {
				msg += ": " + x.Message
			}
		}
		if msg == "" {
			msg = res.Status
		}
		return &Error{Status: res.StatusCode, Message: msg}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

// User is the token's owner.
type User struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Name  string `json:"name"`
}

// User returns the token's owner.
func (c *Client) User(ctx context.Context, token string) (User, error) {
	var u User
	err := c.do(ctx, token, "GET", "/user", nil, &u)
	return u, err
}

// Repo is a repository the user can access.
type Repo struct {
	FullName      string `json:"full_name"`
	Private       bool   `json:"private"`
	DefaultBranch string `json:"default_branch"`
	PushedAt      string `json:"pushed_at"`
	Archived      bool   `json:"archived"`
}

// Repos lists the user's repositories, most recently pushed first.
func (c *Client) Repos(ctx context.Context, token string) ([]Repo, error) {
	out := []Repo{}
	for page := 1; page <= 5; page++ {
		var rs []Repo
		if err := c.do(ctx, token, "GET", fmt.Sprintf("/user/repos?per_page=100&sort=pushed&page=%d", page), nil, &rs); err != nil {
			return nil, err
		}
		for _, r := range rs {
			if !r.Archived {
				out = append(out, r)
			}
		}
		if len(rs) < 100 {
			break
		}
	}
	return out, nil
}

// Branches lists up to 300 branches of owner/name.
func (c *Client) Branches(ctx context.Context, token, repo string) ([]string, error) {
	if !ValidRepo(repo) {
		return nil, errors.New("invalid repository name")
	}
	out := []string{}
	for page := 1; page <= 3; page++ {
		var bs []struct {
			Name string `json:"name"`
		}
		if err := c.do(ctx, token, "GET", fmt.Sprintf("/repos/%s/branches?per_page=100&page=%d", repo, page), nil, &bs); err != nil {
			return nil, err
		}
		for _, b := range bs {
			out = append(out, b.Name)
		}
		if len(bs) < 100 {
			break
		}
	}
	return out, nil
}

// PR is a pull request.
type PR struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	Title  string `json:"title"`
	State  string `json:"state"`          // open | draft | merged | closed
	Head   string `json:"head,omitempty"` // the commit it was opened or merged at
	Checks Checks `json:"checks"`
}

// Check is a failed check of a commit. Others choose its name.
type Check struct {
	Name string
	URL  string
}

// Checks counts the check runs of a PR's head commit.
type Checks struct {
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Pending int `json:"pending"`
}

// Open reports whether the pull request can still be merged.
func (p *PR) Open() bool { return p.State == "open" || p.State == "draft" }

type apiPR struct {
	Number   int     `json:"number"`
	HTMLURL  string  `json:"html_url"`
	Title    string  `json:"title"`
	State    string  `json:"state"`
	Draft    bool    `json:"draft"`
	MergedAt *string `json:"merged_at"`
	Head     struct {
		SHA string `json:"sha"`
	} `json:"head"`
}

func (p apiPR) pr() *PR {
	st := p.State
	if p.MergedAt != nil {
		st = "merged"
	} else if st == "open" && p.Draft {
		st = "draft"
	}
	return &PR{Number: p.Number, URL: p.HTMLURL, Title: p.Title, State: st, Head: p.Head.SHA}
}

// FindPR returns the newest PR from branch (in the same repository), or nil.
func (c *Client) FindPR(ctx context.Context, token, repo, branch string) (*PR, error) {
	if !ValidRepo(repo) {
		return nil, errors.New("invalid repository name")
	}
	owner, _, _ := strings.Cut(repo, "/")
	q := url.Values{"head": {owner + ":" + branch}, "state": {"all"}, "per_page": {"1"}}
	var ps []apiPR
	if err := c.do(ctx, token, "GET", "/repos/"+repo+"/pulls?"+q.Encode(), nil, &ps); err != nil || len(ps) == 0 {
		return nil, err
	}
	pr := ps[0].pr()
	if pr.Open() {
		// Optional: tokens often lack the permission.
		pr.Checks, _, _ = c.checks(ctx, token, repo, pr.Head)
	}
	return pr, nil
}

// PR returns a pull request with its checks, and the checks that failed on its
// own account: not the ones that were cancelled or wait for an approval.
// Unlike FindPR it fails if it cannot read the checks of an open one.
func (c *Client) PR(ctx context.Context, token, repo string, number int) (*PR, []Check, error) {
	if !ValidRepo(repo) {
		return nil, nil, errors.New("invalid repository name")
	}
	var p apiPR
	if err := c.do(ctx, token, "GET", fmt.Sprintf("/repos/%s/pulls/%d", repo, number), nil, &p); err != nil {
		return nil, nil, err
	}
	pr := p.pr()
	if !pr.Open() {
		return pr, nil, nil
	}
	var failed []Check
	var err error
	pr.Checks, failed, err = c.checks(ctx, token, repo, pr.Head)
	return pr, failed, err
}

type run struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	HTMLURL    string `json:"html_url"`
}

// checks reads the checks of a commit. Fine-grained tokens cannot read the
// check runs of private repositories, only the workflow runs of GitHub Actions.
func (c *Client) checks(ctx context.Context, token, repo, sha string) (Checks, []Check, error) {
	runs, err := c.runs(ctx, token, "/repos/"+repo+"/commits/"+url.PathEscape(sha)+"/check-runs?")
	var ge *Error
	if errors.As(err, &ge) && (ge.Status == http.StatusForbidden || ge.Status == http.StatusNotFound) {
		if wf, werr := c.runs(ctx, token, "/repos/"+repo+"/actions/runs?head_sha="+url.QueryEscape(sha)+"&"); werr == nil {
			runs, err = wf, nil
		}
	}
	var n Checks
	var failed []Check
	if err != nil {
		return n, nil, err
	}
	for _, r := range runs {
		switch {
		case r.Status != "completed":
			n.Pending++
		case r.Conclusion == "success" || r.Conclusion == "neutral" || r.Conclusion == "skipped":
			n.Passed++
		default:
			n.Failed++
			switch r.Conclusion {
			case "failure", "timed_out", "startup_failure":
				failed = append(failed, Check{Name: r.Name, URL: r.HTMLURL})
			}
		}
	}
	if len(failed) > 0 && n.Pending == 0 {
		// A job has no check run before the jobs that it needs are done.
		if n.Pending, err = c.openSuites(ctx, token, repo, sha); err != nil {
			return n, nil, err
		}
	}
	return n, failed, nil
}

// openSuites counts the workflow runs of a commit that go on. Other apps'
// suites do not count: one that reports nothing stays queued forever.
func (c *Client) openSuites(ctx context.Context, token, repo, sha string) (int, error) {
	var res struct {
		CheckSuites []struct {
			Status string `json:"status"`
			App    *struct {
				Slug string `json:"slug"`
			} `json:"app"`
		} `json:"check_suites"`
	}
	err := c.do(ctx, token, "GET", "/repos/"+repo+"/commits/"+url.PathEscape(sha)+"/check-suites?per_page=100", nil, &res)
	var ge *Error
	if errors.As(err, &ge) && (ge.Status == http.StatusForbidden || ge.Status == http.StatusNotFound) {
		return 0, nil // the token may not: go by the check runs alone
	}
	n := 0
	for _, x := range res.CheckSuites {
		if x.Status != "completed" && x.App != nil && x.App.Slug == "github-actions" {
			n++
		}
	}
	return n, err
}

// runs reads up to 1000 check runs or workflow runs. path ends with ? or &.
func (c *Client) runs(ctx context.Context, token, path string) ([]run, error) {
	var out []run
	for page := 1; page <= 10; page++ {
		var res struct {
			CheckRuns    []run `json:"check_runs"`
			WorkflowRuns []run `json:"workflow_runs"`
		}
		if err := c.do(ctx, token, "GET", fmt.Sprintf("%sper_page=100&page=%d", path, page), nil, &res); err != nil {
			return nil, err
		}
		got := append(res.CheckRuns, res.WorkflowRuns...)
		out = append(out, got...)
		if len(got) < 100 {
			break
		}
	}
	return out, nil
}

var repoRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)

// ValidRepo reports whether s is an owner/name pair.
func ValidRepo(s string) bool {
	_, name, _ := strings.Cut(s, "/")
	return repoRe.MatchString(s) && name != "." && name != ".."
}

var remoteRe = regexp.MustCompile(`^(?:https://(?:[^/@]*@)?github\.com/|git@github\.com:|ssh://git@github\.com/)([^/]+/[^/]+?)(?:\.git)?/?$`)

// RepoOf returns owner/name of a github.com remote URL, or "".
func RepoOf(remote string) string {
	m := remoteRe.FindStringSubmatch(strings.TrimSpace(remote))
	if m == nil || !ValidRepo(m[1]) {
		return ""
	}
	return m[1]
}
