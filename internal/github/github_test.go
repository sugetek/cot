package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPRChecks(t *testing.T) {
	check := func(name, status, conclusion string) map[string]string {
		return map[string]string{"name": name, "status": status, "conclusion": conclusion, "html_url": "https://github.com/a/b/" + name}
	}
	var runs, workflows []map[string]string // nil: no permission
	suites := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := func(key string, all []map[string]string) {
			if all == nil {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			var n int
			_, _ = fmt.Sscan(r.URL.Query().Get("page"), &n)
			from := min(len(all), (n-1)*100)
			_ = json.NewEncoder(w).Encode(map[string]any{key: all[from:min(len(all), from+100)]})
		}
		switch r.URL.Path {
		case "/repos/a/b/pulls/3":
			fmt.Fprint(w, `{"number":3,"state":"open","head":{"sha":"abc"}}`)
		case "/repos/a/b/commits/abc/check-runs":
			page("check_runs", runs)
		case "/repos/a/b/commits/abc/check-suites":
			if suites == "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			fmt.Fprintf(w, `{"check_suites":[%s]}`, suites)
		case "/repos/a/b/actions/runs":
			if r.URL.Query().Get("head_sha") != "abc" {
				t.Errorf("runs of %s", r.URL)
			}
			page("workflow_runs", workflows)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL}
	ctx := context.Background()

	if _, _, err := c.PR(ctx, "", "a/b", 3); err == nil {
		t.Fatal("unreadable checks look like none")
	}
	workflows = []map[string]string{check("ci", "completed", "failure"), check("lint", "completed", "success")}
	pr, failed, err := c.PR(ctx, "", "a/b", 3)
	if err != nil || pr.Checks != (Checks{Passed: 1, Failed: 1}) || len(failed) != 1 || failed[0].Name != "ci" {
		t.Fatalf("workflow runs: %+v %v %v", pr, failed, err)
	}
	for i := range 100 {
		runs = append(runs, check(fmt.Sprint(i), "completed", "skipped"))
	}
	runs = append(runs, check("slow", "in_progress", ""), check("old", "completed", "cancelled"), check("late", "completed", "timed_out"))
	pr, failed, err = c.PR(ctx, "", "a/b", 3)
	if err != nil || pr.Checks != (Checks{Passed: 100, Failed: 2, Pending: 1}) || len(failed) != 1 || failed[0] != (Check{Name: "late", URL: "https://github.com/a/b/late"}) {
		t.Fatalf("second page: %+v %v %v", pr, failed, err)
	}

	// Between two jobs of a workflow no check is pending, but more will come.
	runs = []map[string]string{check("lint", "completed", "failure")}
	for _, x := range []struct {
		suites  string
		pending int
	}{
		{"", 0},
		{`{"status":"in_progress","app":{"slug":"github-actions"}}`, 1},
		{`{"status":"completed","app":{"slug":"github-actions"}},{"status":"queued","app":{"slug":"silent"}}`, 0},
	} {
		suites = x.suites
		if pr, failed, err = c.PR(ctx, "", "a/b", 3); err != nil || pr.Checks != (Checks{Failed: 1, Pending: x.pending}) || len(failed) != 1 {
			t.Fatalf("suites %s: %+v %v %v", x.suites, pr, failed, err)
		}
	}
}
