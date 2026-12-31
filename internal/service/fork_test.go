package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tuanna-hsp/cot/internal/runner"
	"github.com/tuanna-hsp/cot/internal/store"
)

func (g *gitEnvironment) sandboxOf(s *store.Session) *store.Sandbox {
	g.t.Helper()
	x, err := g.svc.Store.GetSandboxByID(context.Background(), s.SandboxID)
	if err != nil {
		g.t.Fatal(err)
	}
	return x
}

func TestForkSession(t *testing.T) {
	g := newGitEnv(t)
	ctx := context.Background()
	two := g.svc.Harnesses["echo"]
	two.ID, two.DisplayName = "echo2", "Echo Two"
	g.svc.Harnesses["echo2"] = two

	s := g.start(StartSessionReq{Title: "Fix the login", Prompt: "build the first thing", Repos: []RepoPick{{Repo: "acme/app"}, {Repo: "acme/web"}}})
	waitStatus(t, g.env, s.ID, store.SessionWaiting)
	if _, err := g.svc.ForkSession(ctx, g.alice, s.ID, ForkReq{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("forked while the agent waits for an answer: %v", err)
	}
	if err := g.svc.CancelTurn(ctx, g.alice, s.ID); err != nil {
		t.Fatal(err)
	}
	s = waitStatus(t, g.env, s.ID, store.SessionIdle)
	// A commit, an edit, a staged file and an untracked one.
	g.sh(`echo done >b.txt; git add b.txt; git commit -qm "Add b"; echo 4 >>a.txt; echo s >staged.txt; git add staged.txt; echo n >new.txt`, "app")
	status, head := g.sh("git status --porcelain", "app"), g.sh("git rev-parse HEAD", "app")

	if _, err := g.svc.ForkSession(ctx, g.bob, s.ID, ForkReq{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob forked alice's session: %v", err)
	}
	if _, err := g.svc.ForkSession(ctx, g.admin, s.ID, ForkReq{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("the admin forked alice's session: %v", err)
	}
	if _, err := g.svc.ForkSession(ctx, g.alice, s.ID, ForkReq{Harness: "gh"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a credential became the agent: %v", err)
	}

	f, err := g.svc.ForkSession(ctx, g.alice, s.ID, ForkReq{Harness: "echo2"})
	if err != nil {
		t.Fatal(err)
	}
	f = waitStatus(t, g.env, f.ID, store.SessionIdle)
	if f.ForkedFrom != s.ID || f.OwnerUserID != "alice" || f.HarnessID != "echo2" || f.Title != "Fix the login (fork)" || f.SandboxID == s.SandboxID ||
		f.Cwd != s.Cwd || f.Branch == s.Branch || !strings.HasPrefix(f.Branch, "cot/fix-the-login-") || strings.Join(f.Repos, " ") != "acme/app acme/web" {
		t.Fatalf("the fork: %+v", f)
	}

	// Its sandbox has its own token and name, and is for this session only.
	x, y := g.sandboxOf(s), g.sandboxOf(f)
	a, b := g.fr.Instances[x.DriverRef], g.fr.Instances[y.DriverRef]
	if b.Owner != "alice" || b.Token == "" || b.Token == a.Token || y.Name == x.Name || !y.Managed || y.BuildID != x.BuildID || y.Egress != x.Egress || y.Since() != x.CreatedAt {
		t.Fatalf("sandbox %+v, instance %+v", y, b)
	}

	// The same files, commit and index, on another branch in every repository.
	fork := g.homeOf(y.DriverRef)
	if got := g.sh("git status --porcelain", fork, "app"); got != status {
		t.Fatalf("status of the fork: %s\nof the original: %s", got, status)
	}
	if got := g.sh("git rev-parse HEAD", fork, "app"); got != head {
		t.Fatalf("the fork is at %s, not %s", got, head)
	}
	for _, r := range []string{"app", "web"} {
		if got := g.sh("git branch --show-current", fork, r); got != f.Branch {
			t.Fatalf("the fork's %s is on %s", r, got)
		}
		if got := g.sh("git branch --show-current", r); got != s.Branch {
			t.Fatalf("the original's %s is on %s", r, got)
		}
	}
	// It shows the work of both as changes since the base branch, and what is
	// not pushed keeps it from being deleted by mistake.
	if c := g.changes(f.ID, "all"); c.Repos[0].Files != 4 || c.Repos[0].Ahead != 1 || c.Repos[0].Unpushed != 1 {
		t.Fatalf("changes of the fork: %+v", c.Repos[0])
	}
	if w := g.svc.inspectWork(ctx, y); !w.Known || !w.Unsaved() {
		t.Fatalf("unsaved work of the fork: %+v", w)
	}
	g.sh("echo other >a.txt", fork, "app")
	if got := g.sh("tail -1 a.txt", "app"); got != "4" {
		t.Fatalf("a change in the fork shows in the original: %q", got)
	}

	// The conversation came along, the first message carries the summary, and
	// the original has neither.
	evs, _ := g.svc.Store.ListSessionEvents(ctx, s.ID, 0, 0)
	before := len(evs)
	if n := g.notices(f.ID); !strings.Contains(n, "Forked from “Fix the login”") {
		t.Fatalf("notices: %s", n)
	}
	if err := g.svc.SetMode(ctx, g.alice, f.ID, "yolo"); err != nil {
		t.Fatal(err)
	}
	r := lastReply(t, g.env, f.ID, "/help")
	if strings.Contains(r, "cot-handover") {
		t.Fatalf("a command got the summary: %s", r)
	}
	r = lastReply(t, g.env, f.ID, "try it another way")
	if !strings.Contains(r, "<cot-handover>") || !strings.Contains(r, "User: build the first thing") || !strings.Contains(r, "try it another way") {
		t.Fatalf("the fork's agent got: %s", r)
	}
	if r := lastReply(t, g.env, f.ID, "/more"); strings.Contains(r, "cot-handover") {
		t.Fatalf("the summary came twice: %s", r)
	}
	if evs, _ = g.svc.Store.ListSessionEvents(ctx, s.ID, 0, 0); len(evs) != before {
		t.Fatalf("the original got %d events", len(evs)-before)
	}

	if err := g.svc.DeleteSession(ctx, g.alice, s.ID, true); err != nil {
		t.Fatal(err)
	}
	if f, err = g.svc.GetSession(ctx, g.alice, f.ID); err != nil || f.ForkedFrom != s.ID {
		t.Fatalf("the fork after the original is gone: %+v %v", f, err)
	}
	if _, ok := g.fr.Instances[y.DriverRef]; !ok {
		t.Fatal("deleting the original deleted the fork's sandbox")
	}
	if got := g.sh("cat a.txt", fork, "app"); got != "other" {
		t.Fatalf("the fork's file: %q", got)
	}
}

// A failed copy leaves nothing behind, and says why.
func TestForkFails(t *testing.T) {
	g := newGitEnv(t)
	ctx := context.Background()
	s := waitStatus(t, g.env, g.start(StartSessionReq{Title: "One", Repos: []RepoPick{{Repo: "acme/app"}}}).ID, store.SessionIdle)
	g.fr.ForkHook = func(string, string) error { return errors.New("storage is 91% full") }
	if _, err := g.svc.ForkSession(ctx, g.alice, s.ID, ForkReq{}); err == nil || !strings.Contains(err.Error(), "storage is 91% full") {
		t.Fatalf("fork: %v", err)
	}
	g.fr.ForkHook = nil

	// It counts toward the limit of running sessions.
	one := 1
	if _, err := g.svc.SetMaxRunning(ctx, g.admin, "alice", one); err != nil {
		t.Fatal(err)
	}
	alice, _ := g.svc.Store.GetUser(ctx, "alice")
	if _, err := g.svc.ForkSession(ctx, alice, s.ID, ForkReq{}); !errors.Is(err, store.ErrQuota) || !strings.Contains(err.Error(), "no room for both") {
		t.Fatalf("over the limit: %v", err)
	}
	xs, _ := g.svc.ListMySessions(ctx, g.alice)
	if len(xs) != 1 {
		t.Fatalf("%d sessions", len(xs))
	}
	if xs, _ := g.svc.Store.ListSandboxes(ctx, "alice"); len(xs) != 1 {
		t.Fatalf("%d sandboxes", len(xs))
	}
	// The original is as usable as before.
	if err := g.svc.Prompt(ctx, g.alice, s.ID, "go on"); err != nil {
		t.Fatal(err)
	}
}

// A paused session is forked without starting it, and a fork's fork is one of
// the fork.
func TestForkPaused(t *testing.T) {
	g := newGitEnv(t)
	ctx := context.Background()
	s := waitStatus(t, g.env, g.start(StartSessionReq{Repos: []RepoPick{{Repo: "acme/app"}}}).ID, store.SessionIdle)
	if err := g.svc.StopSession(ctx, g.alice, s.ID); err != nil {
		t.Fatal(err)
	}
	f, err := g.svc.ForkSession(ctx, g.alice, s.ID, ForkReq{})
	if err != nil {
		t.Fatal(err)
	}
	f = waitStatus(t, g.env, f.ID, store.SessionIdle)
	if x := g.sandboxOf(s); x.Status != store.SandboxStopped {
		t.Fatalf("the original is %s", x.Status)
	}
	if f.Title != "" {
		t.Fatalf("title: %q", f.Title)
	}
	// Tools that are repositories stay on the branch they are on.
	g.sh("git clone -q "+g.hub+"/other/app.git tool", g.homeOf(g.sandboxOf(f).DriverRef))
	ff, err := g.svc.ForkSession(ctx, g.alice, f.ID, ForkReq{})
	if err != nil {
		t.Fatal(err)
	}
	ff = waitStatus(t, g.env, ff.ID, store.SessionIdle)
	home := g.homeOf(g.sandboxOf(ff).DriverRef)
	if ff.ForkedFrom != f.ID || g.sh("git branch --show-current", home, "tool") != "main" || g.sh("git branch --show-current", home, "app") != ff.Branch {
		t.Fatalf("fork of a fork: %+v", ff)
	}
}

func TestForkBranchScript(t *testing.T) {
	g := newGitEnv(t)
	fork := func(base, work, picked string) string {
		t.Helper()
		res, err := g.fr.ExecHook("", runner.ExecReq{Command: []string{"sh", "-c", forkBranchScript, "sh", filepath.Join(g.home, "r"), base, work, picked}})
		if err != nil || res.Exit != 0 {
			t.Fatalf("%v %+v", err, res)
		}
		return strings.TrimSpace(res.Stdout)
	}
	fresh := func(script string) {
		t.Helper()
		_ = os.RemoveAll(filepath.Join(g.home, "r"))
		g.sh("git clone -q " + g.hub + "/acme/app.git r; cd r; " + script)
	}
	branch := func() string { return g.sh("git branch --show-current", "r") }

	fresh("git switch -qc cot/a; echo x >>a.txt")
	fork("main", "cot/b", "1")
	fork("main", "cot/b", "1") // again, after a failed start
	if branch() != "cot/b" || g.sh("git status --porcelain", "r") != "M a.txt" {
		t.Fatalf("on %s: %s", branch(), g.sh("git status --porcelain", "r"))
	}
	fresh("git checkout -q --detach")
	if fork("main", "cot/b", "1"); branch() != "cot/b" {
		t.Fatalf("detached: on %q", branch())
	}
	// A merge with conflicts goes on in the fork.
	fresh("git switch -qc cot/a; echo a >a.txt; git commit -qam a; git switch -qc other main; echo o >a.txt; git commit -qam o; git switch -q cot/a; git merge other || true")
	fork("main", "cot/b", "1")
	if branch() != "cot/b" || g.sh("git status --porcelain", "r") != "UU a.txt" {
		t.Fatalf("a merge: on %s", branch())
	}
	g.sh("git commit -qam merged; git rev-parse cot/b^2", "r")
	// A rebase cannot change branches.
	fresh("git switch -qc cot/a; echo a >a.txt; git commit -qam a; git switch -qc other main; echo o >a.txt; git commit -qam o; git switch -q cot/a; git rebase other || true")
	if out := fork("main", "cot/b", "1"); out != "rebase" || branch() != "" {
		t.Fatalf("a rebase: %q on %s", out, branch())
	}
	// Not picked: only one that left its base branch.
	fresh("true")
	if fork("", "cot/b", "0"); branch() != "main" {
		t.Fatalf("an untouched repository is on %s", branch())
	}
	fresh("git switch -qc feature")
	if fork("", "cot/b", "0"); branch() != "cot/b" {
		t.Fatalf("a repository the agent worked in is on %s", branch())
	}
	// No commit yet.
	_ = os.RemoveAll(filepath.Join(g.home, "r"))
	g.sh("git init -q -b main r")
	if fork("", "cot/b", "1"); branch() != "cot/b" {
		t.Fatalf("an empty repository is on %s", branch())
	}
}
