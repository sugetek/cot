package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/store"
)

// fill gives every instance size n and the storage room for total.
func (e *env) fill(total, n uint64) {
	e.fr.Total = total
	for ref := range e.fr.Instances {
		e.fr.SetSize(ref, n)
	}
}

// paused starts a session in acme/app, pushes its branch and pauses it.
func (g *gitEnvironment) paused(title string, pushed bool) *store.Session {
	g.t.Helper()
	ctx := context.Background()
	s, err := g.svc.StartSession(ctx, g.alice, StartSessionReq{Environment: "myapp", Harness: "echo", Title: title, Repos: []RepoPick{{Repo: "acme/app"}}})
	if err != nil {
		g.t.Fatal(err)
	}
	s = waitStatus(g.t, g.env, s.ID, store.SessionIdle)
	g.sh(`cd app; git config user.name A; git config user.email a@b; echo work >work.txt; git add .; git commit -qm work`, g.homeOf(g.sandboxOf(s).DriverRef))
	if pushed {
		g.sh(`cd app; git push -q origin HEAD`, g.homeOf(g.sandboxOf(s).DriverRef))
	}
	// Starting it may hold the workspace a moment longer.
	eventually(g.t, "the session is paused", func() bool {
		ok, err := g.svc.tryPause(ctx, s.SandboxID, time.Now().Add(time.Hour), "paused")
		if err != nil {
			g.t.Fatal(err)
		}
		return ok
	})
	return waitStatus(g.t, g.env, s.ID, store.SessionEnded)
}

func TestStorageFreesAndReopens(t *testing.T) {
	g := newGitEnv(t)
	ctx := context.Background()
	shm := g.startupFiles()
	script := "echo ran >>~/ran"
	if _, err := g.svc.UpdateEnvironment(ctx, g.alice, "myapp", EnvironmentReq{StartupScript: &script}); err != nil {
		t.Fatal(err)
	}
	s := g.paused("Add work", true)
	x := g.sandboxOf(s)
	branch := branchesBefore(x, s)["/home/dev/app"]
	if branch == "" || branch == "main" {
		t.Fatalf("branch %q", branch)
	}

	// Nearly full, but the session and the build were used a moment ago.
	g.fill(100, 45)
	g.svc.CheckStorage(ctx)
	if g.sandboxOf(s).Status != store.SandboxStopped || len(g.fr.Instances) != 2 {
		t.Fatal("removed something that was just used")
	}
	// With room, old ones stay as well.
	g.svc.UnusedFor = time.Nanosecond
	g.fill(1000, 45)
	g.svc.CheckStorage(ctx)
	if g.sandboxOf(s).Status != store.SandboxStopped {
		t.Fatal("removed files without need")
	}
	g.fill(100, 45)
	g.svc.CheckStorage(ctx)
	if g.sandboxOf(s).Status != store.SandboxStopped || len(g.fr.Instances) != 1 {
		t.Fatal("the unused build goes first, and that was enough")
	}
	g.fill(100, 90)
	g.svc.CheckStorage(ctx)
	if x = g.sandboxOf(s); x.Status != store.SandboxFreed || g.fr.Instances[x.DriverRef] != nil || g.fr.Reclaimed == 0 {
		t.Fatalf("not freed: %+v", x)
	}
	s, _ = g.svc.Store.GetSession(ctx, s.ID)
	evs, _ := g.svc.Store.ListSessionEvents(ctx, s.ID, 0, 0)
	if last := evs[len(evs)-1]; last.Kind != proto.KindFilesFreed || !strings.Contains(string(last.Payload), "nearly full") {
		t.Fatalf("last event %s %s", last.Kind, last.Payload)
	}

	// What needs files says what to do. Reconcile leaves it alone.
	if _, err := g.svc.ResumeSession(ctx, g.alice, s.ID); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "Send a message") {
		t.Fatalf("resume: %v", err)
	}
	if err := g.svc.Reconcile(ctx); err != nil || g.sandboxOf(s).Status != store.SandboxFreed {
		t.Fatalf("reconcile: %v %s", err, g.sandboxOf(s).Status)
	}

	// A new sandbox has an empty home.
	for _, p := range []string{filepath.Join(g.home, "app"), filepath.Join(g.home, "ran"), shm + "/startup"} {
		if err := os.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.svc.Prompt(ctx, g.bob, s.ID, "hi"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob: %v", err)
	}
	if err := g.svc.Prompt(ctx, g.alice, s.ID, "go on"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, g.svc, g.alice, s.ID, evs[len(evs)-1].ID, proto.KindPermissionReq)
	x = g.sandboxOf(s)
	if x.Status != store.SandboxRunning || x.WorkJSON != "" {
		t.Fatalf("reopened: %+v", x)
	}
	if got := g.sh(`git -C app branch --show-current; cat app/work.txt`, g.home); got != branch+"\nwork" {
		t.Fatalf("files: %q", got)
	}
	// What the startup script made was gone too.
	if got := g.sh(`cat ran`, g.home); got != "ran" {
		t.Fatalf("startup script: %q", got)
	}
	repos, _ := g.svc.Store.ListSessionRepos(ctx, s.ID)
	if main := g.sh(`git -C app rev-parse origin/main`, g.home); !repos[0].Ready || repos[0].BaseSHA != main {
		t.Fatalf("repos: %+v, main %s", repos, main)
	}
	if w := g.svc.unsavedWork(ctx, x); !w.Known || w.Unsaved() {
		t.Fatalf("work: %+v", w)
	}
}

func TestStorageKeepsWork(t *testing.T) {
	g := newGitEnv(t)
	ctx := context.Background()
	s := g.paused("Unpushed", false)
	g.svc.UnusedFor = time.Nanosecond
	g.fill(100, 45)
	g.svc.CheckStorage(ctx)
	if g.sandboxOf(s).Status != store.SandboxStopped {
		t.Fatal("removed unpushed work")
	}
	if err := g.svc.FreeSession(ctx, g.alice, s.ID); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "not pushed") {
		t.Fatalf("free: %v", err)
	}
	if err := g.svc.FreeSession(ctx, g.bob, s.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob: %v", err)
	}
}

// A branch that was merged and deleted does not come back.
func TestReopenAfterMerge(t *testing.T) {
	g := newGitEnv(t)
	ctx := context.Background()
	s := g.paused("Merged", true)
	if err := g.svc.FreeSession(ctx, g.alice, s.ID); err != nil {
		t.Fatal(err)
	}
	b := branchesBefore(g.sandboxOf(s), s)["/home/dev/app"]
	g.sh(`cd acme/app.git; git update-ref refs/heads/main refs/heads/`+b+`; git update-ref -d refs/heads/`+b, g.hub)
	_ = os.RemoveAll(filepath.Join(g.home, "app"))
	if err := g.svc.Prompt(ctx, g.alice, s.ID, "go on"); err != nil {
		t.Fatal(err)
	}
	_, evs := waitEvent(t, g.svc, g.alice, s.ID, 0, proto.KindPermissionReq)
	told := false
	for _, ev := range evs {
		told = told || strings.Contains(string(ev.Payload), "not on the remote any more")
	}
	if got := g.sh(`cat app/work.txt`, g.home); got != "work" || !told {
		t.Fatalf("files %q, told %v", got, told)
	}
}

// A reopening that fails leaves the session as it was, to try again.
func TestReopenFails(t *testing.T) {
	g := newGitEnv(t)
	ctx := context.Background()
	s := g.paused("Again", true)
	if err := g.svc.FreeSession(ctx, g.alice, s.ID); err != nil {
		t.Fatal(err)
	}
	_ = os.RemoveAll(filepath.Join(g.home, "app"))
	g.sh(`mv acme/app.git acme/away.git`, g.hub)
	if err := g.svc.Prompt(ctx, g.alice, s.ID, "go on"); err != nil {
		t.Fatal(err)
	}
	s = waitStatus(t, g.env, s.ID, store.SessionEnded)
	x := g.sandboxOf(s)
	for end := time.Now().Add(5 * time.Second); x.Status != store.SandboxFreed && time.Now().Before(end); x = g.sandboxOf(s) {
		time.Sleep(10 * time.Millisecond)
	}
	if x.Status != store.SandboxFreed || g.fr.Instances[x.DriverRef] != nil || len(s.Queue) != 1 {
		t.Fatalf("after a failure: %s, queue %v", x.Status, s.Queue)
	}
	g.sh(`mv acme/away.git acme/app.git`, g.hub)
	if err := g.svc.SendQueued(ctx, g.alice, s.ID, s.Queue[0].ID); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, g.svc, g.alice, s.ID, 0, proto.KindPermissionReq)

	// cotd stopped while it opened one: it is freed again.
	repos, _ := g.svc.Store.ListSessionRepos(ctx, s.ID)
	repos[0].Ready = false
	if err := g.svc.Store.PutSessionRepo(ctx, s.ID, repos[0]); err != nil {
		t.Fatal(err)
	}
	if err := g.svc.Reconcile(ctx); err != nil || g.sandboxOf(s).Status != store.SandboxFreed {
		t.Fatalf("reconcile: %v %s", err, g.sandboxOf(s).Status)
	}
}

func TestStorageDropsUnusedBuilds(t *testing.T) {
	e, _ := workEnv(t)
	ctx := context.Background()
	s := startEcho(t, e, e.alice, "")
	waitStatus(t, e, s.ID, store.SessionIdle)
	e.svc.UnusedFor = time.Nanosecond
	e.fill(100, 41)
	e.svc.CheckStorage(ctx)
	if bs, _ := e.svc.Store.ListBuilds(ctx, "", ""); len(bs) != 0 || len(e.fr.Instances) != 1 {
		t.Fatalf("%d builds, %d instances", len(bs), len(e.fr.Instances))
	}
	startEcho(t, e, e.alice, "")
	waitStatus(t, e, s.ID, store.SessionIdle)
}

func TestStorageView(t *testing.T) {
	g := newGitEnv(t)
	ctx := context.Background()
	s := g.paused("Secret title", true)
	g.fill(100, 41)
	ms, err := g.svc.GetStorage(ctx, g.alice)
	if err != nil || len(ms) != 1 {
		t.Fatal(ms, err)
	}
	if m := ms[0]; m.State != "high" || m.Used != 82 || len(m.Builds) != 1 || m.Builds[0].Size != 41 || len(m.Sessions) != 1 || m.Sessions[0].ID != s.ID || m.Sessions[0].Kept != "" || m.Others != 0 {
		t.Fatalf("alice: %+v", m)
	}
	// Nobody sees the sessions of others, admins included.
	ms, _ = g.svc.GetStorage(ctx, g.admin)
	if b, _ := json.Marshal(ms); strings.Contains(string(b), "Secret") || strings.Contains(string(b), s.ID) || ms[0].Others != 1 || ms[0].OthersSize != 41 {
		t.Fatalf("admin: %s", b)
	}
}

func TestAutomationsWaitForRoom(t *testing.T) {
	e, _ := workEnv(t)
	ctx := context.Background()
	s := startEcho(t, e, e.alice, "")
	waitStatus(t, e, s.ID, store.SessionIdle)
	v, err := e.svc.CreateAutomation(ctx, e.alice, AutomationReq{Name: "Daily", Schedule: "0 9 * * *", Enabled: true,
		Spec: AutomationSpec{Environment: "myapp", Harness: "echo", Prompt: "go"}})
	if err != nil {
		t.Fatal(err)
	}
	e.fill(100, 49)
	e.svc.CheckStorage(ctx)
	if r, _ := e.svc.RunAutomation(ctx, e.alice, v.ID); !strings.Contains(r.Error, "full") || r.SessionID != "" {
		t.Fatalf("manual run: %+v", r)
	}
	e.svc.RoomWait = 200 * time.Millisecond
	if r := e.svc.runAutomation(ctx, v.Automation, "schedule", nil); !strings.Contains(r.Error, "full") {
		t.Fatalf("still full: %+v", r)
	}
	e.svc.RoomWait = 20 * time.Second
	done := make(chan *store.AutomationRun)
	go func() { done <- e.svc.runAutomation(ctx, v.Automation, "schedule", nil) }()
	for end := time.Now().Add(5 * time.Second); e.svc.waitingRuns(v.ID) == 0 && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	if as, _ := e.svc.ListAutomations(ctx, e.alice); as[0].Waiting != 1 {
		t.Fatalf("waiting: %d", as[0].Waiting)
	}
	if r := e.svc.runAutomation(ctx, v.Automation, "schedule", nil); !strings.Contains(r.Error, "earlier run") {
		t.Fatalf("second run: %+v", r)
	}
	e.fill(1000, 49)
	e.svc.CheckStorage(ctx)
	if r := <-done; r.Error != "" || r.SessionID == "" {
		t.Fatalf("with room again: %+v", r)
	}
}

// Only the admins hear that the disk fills up, once, and again when it is full.
func TestStorageAlerts(t *testing.T) {
	e, _ := workEnv(t)
	ctx := context.Background()
	web := &pushServer{code: 201}
	e.svc.Push.Transport = web
	s := startEcho(t, e, e.alice, "")
	waitStatus(t, e, s.ID, store.SessionIdle)
	if _, err := e.svc.GetPush(ctx, e.admin); err != nil {
		t.Fatal(err)
	}
	for u, b := range map[*store.User]string{e.admin: "admin", e.alice: "alice"} {
		if err := e.svc.SetPush(ctx, u, browser(b, true)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		total uint64
		want  string
	}{{1000, ""}, {128, "admin high"}, {126, ""}, {104, "admin high"}, {104, ""}, {128, ""}, {1000, ""}, {128, "admin high"}} {
		e.fill(c.total, 50) // the build and the session
		e.svc.CheckStorage(ctx)
		if got := web.take(); got != c.want {
			t.Fatalf("100 of %d: %q, want %q", c.total, got, c.want)
		}
		// On screen, members see it only when it stops them.
		admin, _ := e.svc.GetStorageWarning(ctx, e.admin)
		member, _ := e.svc.GetStorageWarning(ctx, e.alice)
		if (admin.State != "ok") != (c.total < 1000) || (member.State == "full") != (c.total == 104) || member.State == "high" {
			t.Fatalf("100 of %d: admin sees %+v, member %+v", c.total, admin, member)
		}
	}
}
