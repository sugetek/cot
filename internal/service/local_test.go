package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sugetek/cot/internal/driver/host"
	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/store"
)

// localSetup is a service like that of cotd --local, and a repository on
// branch feature, one commit ahead of origin/main.
func localSetup(t *testing.T) (*env, *host.Runner, string) {
	t.Helper()
	if os.Getuid() == 0 {
		t.Skip("local mode does not run as root")
	}
	e := setup(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	userHome := t.TempDir()
	h := &host.Runner{Dir: filepath.Join(t.TempDir(), "sessions"), AgentBinary: exe, Env: map[string]string{
		"PATH": os.Getenv("PATH"), "HOME": userHome, "SHELL": "/bin/sh", "COT_TEST_ECHO": "1",
		"GIT_AUTHOR_NAME": "A", "GIT_AUTHOR_EMAIL": "a@example.com", "GIT_COMMITTER_NAME": "A", "GIT_COMMITTER_EMAIL": "a@example.com"}}
	e.svc.Runner, e.svc.Folders = h, h
	e.svc.Harnesses = LocalHarnesses(e.svc.Harnesses)

	folder, _ := filepath.EvalSymlinks(t.TempDir())
	cmd := exec.Command("sh", "-c", `set -e
git init -q -b main . && echo one >a.txt && git add . && git commit -qm one
git init -q --bare "$HOME/origin.git" && git remote add origin "$HOME/origin.git" && git push -q origin main && git remote set-head origin main
git switch -qc feature && echo two >b.txt && git add . && git commit -qm two
mkdir sub && echo sub >sub/c.txt`)
	cmd.Dir = folder
	for k, v := range h.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return e, h, folder
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestLocalSession(t *testing.T) {
	e, h, folder := localSetup(t)
	ctx := context.Background()
	defer e.svc.Shutdown()
	head, refs := gitIn(t, folder, "rev-parse", "HEAD"), gitIn(t, folder, "for-each-ref")

	s, err := e.svc.StartSession(ctx, e.alice, StartSessionReq{Harness: "echo", Folder: folder, ModeID: "yolo", Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if s.Folder != folder || s.Environment != "" {
		t.Errorf("folder %q, environment %q", s.Folder, s.Environment)
	}
	done, _ := waitEvent(t, e.svc, e.alice, s.ID, 0, proto.KindTurnCompleted)

	// The user's branch and home are as they were.
	if b := gitIn(t, folder, "branch", "--show-current"); b != "feature" {
		t.Errorf("on branch %s", b)
	}
	if got := gitIn(t, folder, "for-each-ref"); got != refs || gitIn(t, folder, "rev-parse", "HEAD") != head {
		t.Errorf("refs changed:\n%s", got)
	}
	for _, d := range []string{".agents", ".claude"} {
		if _, err := os.Stat(filepath.Join(h.Env["HOME"], d)); err == nil {
			t.Errorf("wrote ~/%s", d)
		}
	}

	// Files and changes work on the folder itself.
	f, err := e.svc.ReadFile(ctx, e.alice, s.ID, "a.txt")
	if err != nil || f.Content != "one\n" {
		t.Fatalf("%+v %v", f, err)
	}
	if _, err := e.svc.WriteFile(ctx, e.alice, s.ID, File{Path: "a.txt", Content: "changed\n", Version: f.Version}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(folder, "a.txt")); string(b) != "changed\n" {
		t.Errorf("a.txt is %q", b)
	}
	png := "\x89PNG\r\n\x1a\n" + strings.Repeat("x", 200) // base64 wraps lines this long
	if err := os.WriteFile(filepath.Join(folder, "p.png"), []byte(png), 0o600); err != nil {
		t.Fatal(err)
	}
	if im, err := e.svc.ReadImage(ctx, e.alice, s.ID, "p.png"); err != nil || string(im.Data) != png {
		t.Errorf("image: %v", err)
	}
	c, err := e.svc.SessionChanges(ctx, e.alice, s.ID, "all")
	if err != nil || len(c.Repos) != 1 {
		t.Fatalf("%+v %v", c, err)
	}
	r := c.Repos[0]
	// b.txt was committed before the session: not its change.
	if r.Error != "" || r.Path != folder || r.Branch != "feature" || r.Base != "main" || r.OnBase || !strings.Contains(r.Patch, "changed") || strings.Contains(r.Patch, "b.txt") {
		t.Errorf("changes: %+v", r)
	}

	// Others see nothing, as with every session.
	if _, err := e.svc.GetSession(ctx, e.admin, s.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("admin: %v", err)
	}

	// After a pause, the conversation goes on.
	e.svc.PauseLocal(ctx)
	if s, _ = e.svc.GetSession(ctx, e.alice, s.ID); s.Status != store.SessionEnded || s.WorkspaceStatus != store.SandboxStopped {
		t.Fatalf("after closing: %s, %s", s.Status, s.WorkspaceStatus)
	}
	if err := e.svc.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Prompt(ctx, e.alice, s.ID, "again"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, e.svc, e.alice, s.ID, done.ID, proto.KindTurnCompleted)

	// Deleting needs no confirmation, since the work stays.
	if err := e.svc.DeleteSession(ctx, e.alice, s.ID, false); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(folder, "a.txt")); string(b) != "changed\n" {
		t.Errorf("after deleting the session, a.txt is %q", b)
	}
	if left, _ := os.ReadDir(h.Dir); len(left) != 0 {
		t.Errorf("Cot left %v", left)
	}
}

func TestLocalSubfolder(t *testing.T) {
	e, _, folder := localSetup(t)
	ctx := context.Background()
	defer e.svc.Shutdown()
	s, err := e.svc.StartSession(ctx, e.alice, StartSessionReq{Harness: "echo", Folder: folder + "/sub", ModeID: "yolo", Prompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	waitEvent(t, e.svc, e.alice, s.ID, 0, proto.KindTurnCompleted)
	c, err := e.svc.SessionChanges(ctx, e.alice, s.ID, "all")
	if err != nil || len(c.Repos) != 1 || c.Repos[0].Path != folder {
		t.Fatalf("the repository around the folder: %+v %v", c.Repos, err)
	}
	run, err := e.svc.SessionShell(ctx, e.alice, s.ID, ShellReq{Command: []string{"pwd"}, Width: 80, Height: 24})
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if code, err := run(ctx, &rw{strings.NewReader(""), &out}); err != nil || code != 0 || !strings.Contains(out.String(), folder+"/sub") {
		t.Errorf("terminal: %d %v %q", code, err, out.String())
	}
	e.svc.PauseLocal(ctx)
}

func TestLocalRefusals(t *testing.T) {
	e, h, folder := localSetup(t)
	ctx := context.Background()
	userHome, _ := os.UserHomeDir()
	for name, req := range map[string]StartSessionReq{
		"no folder":     {},
		"relative":      {Folder: "code"},
		"missing":       {Folder: folder + "/nope"},
		"file":          {Folder: folder + "/a.txt"},
		"root":          {Folder: "/"},
		"home":          {Folder: userHome},
		"tilde":         {Folder: "~"},
		"with repos":    {Folder: folder, Repos: []RepoPick{{Repo: "a/b"}}},
		"with env":      {Folder: folder, Environment: "default"},
		"another agent": {Folder: folder, Harness: "cursor"},
		"only a branch": {Folder: folder, Base: "main"},
		"odd branch":    {Folder: folder, Worktree: true, Base: "-x"},
		"no branch":     {Folder: folder, Worktree: true, Base: "nope"},
	} {
		if req.Harness == "" {
			req.Harness = "echo"
		}
		if _, err := e.svc.StartSession(ctx, e.alice, req); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// An agent that is not installed: the session says how to get it.
	h.Env["PATH"] = "/usr/bin:/bin"
	s, err := e.svc.StartSession(ctx, e.alice, StartSessionReq{Harness: "codex", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	defer e.svc.Shutdown()
	ev, _ := waitEvent(t, e.svc, e.alice, s.ID, 0, proto.KindSystemNotice)
	if !strings.Contains(string(ev.Payload), "npm install -g") {
		t.Errorf("notice: %s", ev.Payload)
	}
	// A server never opens folders.
	e.svc.Folders = nil
	if _, err := e.svc.StartSession(ctx, e.alice, StartSessionReq{Harness: "echo", Folder: folder}); !errors.Is(err, ErrInvalid) {
		t.Errorf("on a server: %v", err)
	}
}

func TestWorktreeFromAnotherBranch(t *testing.T) {
	e, _, folder := localSetup(t)
	defer e.svc.Shutdown()
	e.svc.Worktrees = filepath.Join(t.TempDir(), "wt")
	ctx := context.Background()
	info, err := e.svc.Folder(ctx, e.alice, folder)
	if err != nil || !info.Git || info.Branch != "feature" || len(info.Branches) != 2 {
		t.Fatalf("%+v %v", info, err)
	}
	s, err := e.svc.StartSession(ctx, e.alice, StartSessionReq{Harness: "echo", Folder: folder, Worktree: true, Base: "main", Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	waitEvent(t, e.svc, e.alice, s.ID, 0, proto.KindUserMessage)
	rs, err := e.svc.Store.ListSessionRepos(ctx, s.ID)
	if err != nil || len(rs) != 1 || !rs[0].Ready || rs[0].BaseBranch != "main" || rs[0].BaseSHA != gitIn(t, folder, "rev-parse", "main") {
		t.Errorf("%+v %v", rs, err)
	}
	if on := gitIn(t, folder, "branch", "--show-current"); on != "feature" {
		t.Errorf("the folder is on %s", on)
	}
	// A server does not look into folders.
	e.svc.Folders = nil
	if _, err := e.svc.Folder(ctx, e.alice, folder); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("on a server: %v", err)
	}
}

func TestUnusedWorktreeIsRemoved(t *testing.T) {
	e, _, folder := localSetup(t)
	defer e.svc.Shutdown()
	e.svc.Worktrees = filepath.Join(t.TempDir(), "wt")
	refs := gitIn(t, folder, "for-each-ref")
	_, err := e.svc.StartSession(context.Background(), e.alice, StartSessionReq{Harness: "echo", Folder: folder, Worktree: true,
		imported: func(string) error { return errors.New("no") }})
	if err == nil {
		t.Fatal("started")
	}
	if left, _ := os.ReadDir(e.svc.Worktrees); len(left) != 0 || gitIn(t, folder, "for-each-ref") != refs {
		t.Errorf("left %v", left)
	}
}

func TestLocalGitRules(t *testing.T) {
	for text, want := range map[string]bool{
		"Commit all changes and create a pull request": true, "Push": true, "open a PR": true,
		"fix the login": false, "/commit": false, "improve the prompt": false,
	} {
		got := localGitRules(text)
		if strings.Contains(got, "Never force-push") != want || !strings.HasSuffix(got, text) {
			t.Errorf("%q: rules %v, want %v", text, !want, want)
		}
	}
}
