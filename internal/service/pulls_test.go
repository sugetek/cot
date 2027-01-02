package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/sugetek/cot/internal/runner"
	"github.com/sugetek/cot/internal/store"
)

func TestPullEventsOf(t *testing.T) {
	pr := `{"action":%q,"repository":{"full_name":"Acme/App"},"pull_request":{"number":7,"head":{"ref":"cot/x","repo":{"full_name":%q}}}}`
	for _, c := range []struct {
		name, kind, body string
		want             []pullEvent
	}{
		{"merged", "pull_request", fmt.Sprintf(pr, "closed", "Acme/App"), []pullEvent{{Repo: "acme/app", Branch: "cot/x", Number: 7}}},
		{"opened", "pull_request", fmt.Sprintf(pr, "opened", "Acme/App"), []pullEvent{{Repo: "acme/app", Branch: "cot/x", Number: 7, Opened: true}}},
		{"from a fork", "pull_request", fmt.Sprintf(pr, "closed", "eve/app"), []pullEvent{{Repo: "acme/app", Number: 7}}},
		{"labeled", "pull_request", fmt.Sprintf(pr, "labeled", "Acme/App"), nil},
		{"check run", "check_run", `{"action":"completed","repository":{"full_name":"acme/app"},"check_run":{"check_suite":{"head_branch":"cot/x","pull_requests":[{"number":7},{"number":8}]}}}`,
			[]pullEvent{{Repo: "acme/app", Branch: "cot/x", Number: 7}, {Repo: "acme/app", Branch: "cot/x", Number: 8}}},
		{"workflow run", "workflow_run", `{"action":"completed","repository":{"full_name":"acme/app"},"workflow_run":{"head_branch":"cot/x","head_repository":{"full_name":"acme/app"},"pull_requests":[]}}`,
			[]pullEvent{{Repo: "acme/app", Branch: "cot/x"}}},
		{"workflow run of a fork", "workflow_run", `{"action":"completed","repository":{"full_name":"acme/app"},"workflow_run":{"head_branch":"cot/x","head_repository":{"full_name":"eve/app"}}}`, nil},
		{"push", "push", `{"ref":"refs/heads/cot/x","repository":{"full_name":"acme/app"}}`, nil},
		{"not JSON", "pull_request", `{`, nil},
	} {
		if got := pullEventsOf(c.kind, []byte(c.body)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

// connectApp gives f an App, and returns what posts its events.
func (f *followEnv) connectApp() func(kind, body, secret string) HookReply {
	f.t.Helper()
	ctx := context.Background()
	sealed, err := f.svc.Secrets.Seal(githubAppWebhookLabel, "app-secret")
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.svc.Store.PutGitHubApp(ctx, &store.GitHubApp{AppID: 1, AppSlug: "cot", WebhookSecret: sealed, PrivateKey: []byte("x")}); err != nil {
		f.t.Fatal(err)
	}
	return func(kind, body, secret string) HookReply {
		h := http.Header{}
		h.Set("X-GitHub-Event", kind)
		h.Set("X-Hub-Signature-256", "sha256="+mac(secret, body))
		return f.svc.GitHubAppHook(ctx, h, []byte(body))
	}
}

func (f *followEnv) storedPR() string {
	e, err := f.svc.Store.GetSession(context.Background(), f.id)
	if err != nil {
		f.t.Fatal(err)
	}
	var t Totals
	_ = json.Unmarshal(e.Changes, &t)
	if len(t.Git) == 0 || t.Git[0].PR == nil {
		return ""
	}
	return t.Git[0].PR.State
}

const (
	checkRunEvent = `{"action":"completed","sender":{"login":"ci[bot]","type":"Bot"},"repository":{"full_name":"Acme/App"},"check_run":{"check_suite":{"head_branch":"cot/x","pull_requests":[{"number":7}]}}}`
	pullEventJSON = `{"action":%q,"repository":{"full_name":"acme/app"},"pull_request":{"number":7,"head":{"ref":"cot/x","repo":{"full_name":"acme/app"}}}}`
)

// Nothing here calls CheckFollows or reads the session: the events do it.
func TestAppEventsReachFollowers(t *testing.T) {
	f := newFollowEnv(t)
	send := f.connectApp()
	f.follow(true)
	f.set("c1", "completed", "failure")
	if r := send("check_run", checkRunEvent, "wrong"); r.Status != http.StatusUnauthorized || len(f.svc.pullEvents.due) != 0 {
		t.Fatalf("forged: %+v", r)
	}
	f.mu.Lock()
	before := f.asked
	f.mu.Unlock()
	for range 20 { // the jobs of a workflow
		if r := send("check_run", checkRunEvent, "app-secret"); r.Status != http.StatusAccepted {
			t.Fatalf("check run: %+v", r)
		}
	}
	eventually(t, "the message about failed checks", func() bool { return f.told() == 1 })
	f.settle()
	f.mu.Lock()
	n := f.asked - before
	f.mu.Unlock()
	if n > 2 { // one, or two if the events took longer than pullSettle
		t.Fatalf("asked GitHub %d times for one burst", n)
	}
	f.finish()

	f.rememberPR()
	f.mu.Lock()
	f.opened, f.pr = true, `,"merged_at":"2026-12-31T00:00:00Z"`
	f.mu.Unlock()
	send("pull_request", fmt.Sprintf(pullEventJSON, "closed"), "app-secret")
	eventually(t, "following to end", func() bool { return !f.following() })
	eventually(t, "the note", func() bool { return strings.Contains(f.lastNotice(), "it is merged.") })
}

func TestAppEventsUpdateSessions(t *testing.T) {
	f := newFollowEnv(t)
	send := f.connectApp()
	ctx := context.Background()
	// Pushed and opened during a turn: the stored totals know neither.
	f.fr.ExecHook = func(_ string, req runner.ExecReq) (runner.ExecResult, error) {
		switch req.Command[2] {
		case listReposScript:
			return runner.ExecResult{Stdout: "/home/dev/app\tabc\tmain\t\n"}, nil
		case changesScript:
			return runner.ExecResult{Stdout: "branch\tcot/x\nbase\tmain\nremote\thttps://github.com/acme/app\npushed\t1\n"}, nil
		}
		return runner.ExecResult{}, nil
	}
	old, _ := json.Marshal(Totals{Git: []RepoChanges{{Path: "/home/dev/app", GitHub: "acme/app", Branch: "cot/x"}}})
	if err := f.svc.Store.SetSessionChanges(ctx, f.id, old); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.opened = true
	f.mu.Unlock()
	send("pull_request", fmt.Sprintf(pullEventJSON, "opened"), "app-secret")
	eventually(t, "the new pull request", func() bool { return f.storedPR() == "open" })

	// Merged while nobody follows it or has the session open, and it is paused.
	if err := f.svc.StopSession(ctx, f.alice, f.id); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, f.env, f.id, store.SessionEnded)
	f.mu.Lock()
	f.pr = `,"merged_at":"2026-12-31T00:00:00Z"`
	f.mu.Unlock()
	send("pull_request", fmt.Sprintf(pullEventJSON, "closed"), "app-secret")
	eventually(t, "the merge", func() bool { return f.storedPR() == "merged" })
	if e, _ := f.svc.Store.GetSession(ctx, f.id); e.WorkspaceStatus != store.SandboxStopped {
		t.Fatalf("the merge resumed it: %s", e.WorkspaceStatus)
	}
}

// An event during a check is not lost: the running check looks again.
func TestFollowChecksAgain(t *testing.T) {
	f := newFollowEnv(t)
	f.follow(true)
	key := store.Follow{SessionID: f.id, Repo: "acme/app", Number: 7}
	f.svc.following.Store(key, false) // one is running
	f.svc.checkFollow(context.Background(), key)
	if again, _ := f.svc.following.Load(key); again != true {
		t.Fatalf("not noted: %v", again)
	}
	f.svc.following.Delete(key)
}
