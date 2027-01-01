package service_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/service"
	"github.com/sugetek/cot/internal/store"
)

// startThere starts a session on the server, as its own page would.
func (p *pair) startThere(repos ...string) *store.Session {
	p.t.Helper()
	req := service.StartSessionReq{Environment: "myapp", Harness: "echo", ModeID: "yolo", Prompt: "remember the blue door"}
	for _, r := range repos {
		req.Repos = append(req.Repos, service.RepoPick{Repo: r})
	}
	e, err := p.server.Svc().StartSession(ctx, p.server.Alice(), req)
	if err != nil {
		p.t.Fatal(err)
	}
	service.WaitEvent(p.t, p.server.Svc(), p.server.Alice(), e.ID, 0, proto.KindTurnCompleted)
	p.server.Sh("rm -f */echo-*.txt echo-*.txt")
	return p.server.Wait(e.ID, store.SessionIdle)
}

func (p *pair) check(id string, folders map[string]string) *service.Landing {
	p.t.Helper()
	l, err := p.local.Svc().CheckArrival(ctx, p.local.Alice(), id, service.ArriveReq{Folders: folders})
	if err != nil {
		p.t.Fatal(err)
	}
	return l
}

const gitState = "git for-each-ref refs/heads; git symbolic-ref HEAD; git status --porcelain --ignored"

func TestArrive(t *testing.T) {
	p := newPair(t)
	// One local session in app makes the checkouts beside it known, too.
	p.start(service.StartSessionReq{})
	root := filepath.Dir(p.folder)
	web := filepath.Join(root, "my web")
	p.sh(`rm draft.txt; git switch -q main`)
	p.sh(`git clone -q https://github.com/acme/web.git "my web"`, root)

	c := p.startThere("acme/app", "acme/web")
	p.server.Sh(`git -C app commit -q --allow-empty -m empty
echo cloud >app/new.txt; git -C app add .; git -C app commit -qm cloud; echo more >>app/a.txt
echo web >web/web.txt; echo S >web/.env; echo .env >web/.gitignore`)

	l := p.check(c.ID, nil)
	if !l.Ready || len(l.Repos) != 2 || l.Repos[0].Folder != p.folder || l.Repos[0].Branch != "main" || l.Repos[1].Folder != web || l.Repos[1].Name != "acme/web" || len(l.Repos[1].Ignored) != 1 {
		t.Fatalf("landing: %+v", l)
	}
	s, err := p.local.Svc().Arrive(ctx, p.local.Alice(), c.ID, service.ArriveReq{})
	if err != nil {
		t.Fatal(err)
	}
	s = p.idle(s.ID)
	if s.Folder != p.folder || s.Title != c.Title || s.ModeID == "yolo" || strings.Join(s.Repos, " ") != "acme/app acme/web" {
		t.Errorf("here: %+v", s)
	}
	if got := p.sh("git log --format=%s -2; git branch --show-current; git status --porcelain; cat .env"); !strings.HasPrefix(got, "cloud\nempty\ncot/remember-the-blue-door") || !strings.HasSuffix(got, " M a.txt\nSECRET") {
		t.Errorf("app:\n%s", got)
	}
	if got := p.sh("git status --porcelain; cat web.txt; git rev-parse main origin/main | uniq | wc -l", web); got != "?? .gitignore\n?? web.txt\nweb\n1" {
		t.Errorf("web:\n%s", got)
	}
	if got := texts(t, p.local.Svc(), s.ID); strings.Count(got, "blue door") != 1 || !strings.Contains(got, "Moved here from") || !strings.Contains(got, "it was on main") {
		t.Errorf("conversation: %s", got)
	}
	ch, err := p.local.Svc().SessionChanges(ctx, p.local.Alice(), s.ID, "all")
	if err != nil || len(ch.Repos) != 2 || !strings.Contains(ch.Repos[0].Patch, "new.txt") || strings.Contains(ch.Repos[0].Patch, ".gitignore") || !strings.Contains(ch.Repos[1].Patch, "web.txt") {
		t.Errorf("changes: %+v %v", ch, err)
	}
	last := lastEvent(t, p.local.Svc(), s.ID)
	if err := p.local.Svc().SetMode(ctx, p.local.Alice(), s.ID, "yolo"); err != nil {
		t.Fatal(err)
	}
	if err := p.local.Svc().Prompt(ctx, p.local.Alice(), s.ID, "go on"); err != nil {
		t.Fatal(err)
	}
	if ev, _ := service.WaitEvent(t, p.local.Svc(), p.local.Alice(), s.ID, last, proto.KindAgentMessage); !strings.Contains(string(ev.Payload), "blue door") {
		t.Errorf("the agent got no summary: %s", ev.Payload)
	}
	service.WaitEvent(t, p.local.Svc(), p.local.Alice(), s.ID, last, proto.KindTurnCompleted)
	p.idle(s.ID)

	// The copy there is closed, and does not move again.
	if c, _ = p.server.Svc().GetSession(ctx, p.server.Alice(), c.ID); c.Moved == nil {
		t.Error("the server's copy is still open")
	}
	if _, err := p.local.Svc().Arrive(ctx, p.local.Alice(), c.ID, service.ArriveReq{}); err == nil || !strings.Contains(err.Error(), "continued on") {
		t.Errorf("moved twice: %v", err)
	}
	if _, err := p.local.Svc().ContinueInCloud(ctx, p.local.Alice(), s.ID, "myapp"); err == nil || !strings.Contains(err.Error(), "several repositories") {
		t.Errorf("sent without its second repository: %v", err)
	}
}

// Whatever is in the way, nothing moves and no checkout changes.
func TestArriveRefusals(t *testing.T) {
	p := newPair(t)
	root := filepath.Dir(p.folder)
	c := p.startThere("acme/app", "acme/web")
	p.server.Sh(`echo cloud >app/new.txt; echo .env >web/.gitignore; echo S >web/.env; git -C web add -f .; git -C web commit -qm env`)
	app, web := "/home/dev/app", "/home/dev/web"
	refused := func(name, want string, folders map[string]string) {
		t.Helper()
		before := p.sh(gitState)
		l := p.check(c.ID, folders)
		problems := ""
		for _, r := range l.Repos {
			problems += r.Problem + "\n"
		}
		if l.Ready || !strings.Contains(problems, want) {
			t.Errorf("%s: %q", name, problems)
		}
		if _, err := p.local.Svc().Arrive(ctx, p.local.Alice(), c.ID, service.ArriveReq{Folders: folders}); !errors.Is(err, service.ErrInvalid) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
		if got := p.sh(gitState); got != before {
			t.Errorf("%s: the checkout changed:\n%s", name, got)
		}
	}
	for _, r := range p.check(c.ID, nil).Repos { // where the fake server keeps them
		if strings.HasSuffix(r.Path, "/app") {
			app = r.Path
		} else {
			web = r.Path
		}
	}
	other := filepath.Join(root, "web")
	p.sh("git stash -qu")
	refused("nothing known", "no checkout of acme/app", nil)
	refused("another repository", "is a checkout of acme/app, not of acme/web", map[string]string{app: p.folder, web: p.folder})
	refused("no folder", "check that it exists", map[string]string{app: p.folder, web: other})
	p.sh("mkdir web", root)
	refused("no checkout", "not a Git checkout", map[string]string{app: p.folder, web: other})
	p.sh("rmdir web; git clone -q https://github.com/acme/web.git web", root)
	both := map[string]string{app: p.folder, web: other}
	p.sh("git stash pop -q")
	refused("local changes", "local changes", both)
	if l := p.check(c.ID, both); len(l.Repos[0].Changed) != 1 || l.Repos[0].Changed[0] != "draft.txt" {
		t.Errorf("changed: %+v", l.Repos[0])
	}
	p.sh("git stash -qu")

	// Only the second repository cannot take the work: the first stays as it is.
	p.sh("echo mine >.env; echo .env >>.git/info/exclude", other)
	before := p.sh(gitState)
	if _, err := p.local.Svc().Arrive(ctx, p.local.Alice(), c.ID, service.ArriveReq{Folders: both}); err == nil || !strings.Contains(err.Error(), "acme/web: ") || !strings.Contains(err.Error(), ".env") {
		t.Errorf("a file in the way: %v", err)
	}
	p.sh("rm .env", other)
	// Nor if the session cannot start.
	id := p.local.Svc().RunnerID
	p.local.Svc().RunnerID = "nope"
	if _, err := p.local.Svc().Arrive(ctx, p.local.Alice(), c.ID, service.ArriveReq{Folders: both}); err == nil {
		t.Error("started without a runner")
	}
	p.local.Svc().RunnerID = id
	if got := p.sh(gitState); got != before {
		t.Errorf("not undone:\n%s\nbefore:\n%s", got, before)
	}

	if c, _ = p.server.Svc().GetSession(ctx, p.server.Alice(), c.ID); c.Moved != nil {
		t.Error("closed on the server although it did not move")
	}
	if es, _ := p.local.Svc().ListMySessions(ctx, p.local.Alice()); len(es) != 0 {
		t.Errorf("left a session here: %+v", es[0])
	}
	if _, err := p.server.Svc().SessionDeparture(ctx, p.server.Bob(), c.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("bob: %v", err)
	}

	// One that came from here is brought back instead.
	s := p.start(service.StartSessionReq{})
	_, sent := p.send(s.ID)
	if _, err := p.local.Svc().CheckArrival(ctx, p.local.Alice(), sent.ID, service.ArriveReq{}); err == nil || !strings.Contains(err.Error(), "bring it back") {
		t.Errorf("one from here: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Error(err)
	}
}
