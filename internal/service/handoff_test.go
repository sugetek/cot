package service_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sugetek/cot/internal/api"
	"github.com/sugetek/cot/internal/auth"
	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/runner"
	"github.com/sugetek/cot/internal/service"
	"github.com/sugetek/cot/internal/store"
	"github.com/sugetek/cot/internal/web"
)

var ctx = context.Background()

// pair is a local cotd, connected to a server through its real API as alice.
type pair struct {
	t      *testing.T
	server service.GitServer
	local  service.LocalCot
	folder string // a clone of acme/app, on branch feature
	url    string
}

func newPair(t *testing.T) *pair {
	p := &pair{t: t, local: service.NewLocalCot(t), server: service.NewGitServer(t)}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewUnstartedServer(nil)
	guarded := web.Handler(web.Config{API: (&api.Server{Svc: p.server.Svc(), Log: log}).Handler(), Port: web.PortOf(srv.Listener.Addr().String())})
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		guarded.ServeHTTP(w, r.WithContext(auth.WithPeer(r.Context(), auth.Peer{UID: 2001, OK: true})))
	})
	srv.Start()
	t.Cleanup(srv.Close)
	p.url = srv.URL

	// Both sides reach "GitHub" in the server's directory.
	conf := "[url \"" + p.server.Hub() + "/\"]\n\tinsteadOf = https://github.com/\n\tinsteadOf = git@github.com:\n"
	if err := os.WriteFile(filepath.Join(p.local.H.Env["HOME"], ".gitconfig"), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	root, _ := filepath.EvalSymlinks(t.TempDir())
	p.folder = filepath.Join(root, "app")
	p.sh(`git clone -q "`+p.server.Hub()+`/acme/app.git" app; cd app; git remote set-url origin git@github.com:acme/app.git
printf '.env\n' >.gitignore; git add .; git commit -qm ignore; git push -q "`+p.server.Hub()+`/acme/app.git" HEAD:main; git fetch -q
git switch -qc feature; echo mine >mine.txt; git add .; git commit -qm mine
echo draft >draft.txt; echo SECRET >.env`, root)
	if _, err := p.local.Svc().ConnectCloud(ctx, p.local.Alice(), p.url); err != nil {
		t.Fatal(err)
	}
	return p
}

func (p *pair) sh(script string, dir ...string) string {
	p.t.Helper()
	d := p.folder
	if len(dir) > 0 {
		d = dir[0]
	}
	res, err := p.local.H.RunIn(ctx, d, runnerReq("set -e\n"+script))
	if err != nil || res.Exit != 0 {
		p.t.Fatalf("%s: %v %s", script, err, res.Stderr)
	}
	return strings.TrimSpace(res.Stdout)
}

func (p *pair) start(req service.StartSessionReq) *store.Session {
	p.t.Helper()
	req.Harness, req.ModeID = "echo", "yolo"
	if req.Folder == "" {
		req.Folder = p.folder
	}
	req.Prompt = "remember the blue door"
	s, err := p.local.Svc().StartSession(ctx, p.local.Alice(), req)
	if err != nil {
		p.t.Fatal(err)
	}
	service.WaitEvent(p.t, p.local.Svc(), p.local.Alice(), s.ID, 0, proto.KindTurnCompleted)
	p.sh("rm echo-*.txt", s.Folder) // Echo writes one with each turn
	return p.idle(s.ID)
}

// say sends a message and waits for the answer: Echo writes a file, also while
// the test's folders are removed.
func (p *pair) say(id, text string) {
	p.t.Helper()
	last := lastEvent(p.t, p.local.Svc(), id)
	if err := p.local.Svc().Prompt(ctx, p.local.Alice(), id, text); err != nil {
		p.t.Fatalf("%s: %v", text, err)
	}
	service.WaitEvent(p.t, p.local.Svc(), p.local.Alice(), id, last, proto.KindTurnCompleted)
	p.idle(id)
}

func (p *pair) idle(id string) *store.Session {
	p.t.Helper()
	for {
		s, err := p.local.Svc().GetSession(ctx, p.local.Alice(), id)
		if err != nil {
			p.t.Fatal(err)
		}
		if s.Status == store.SessionIdle {
			return s
		}
	}
}

// send continues a session on the server and waits until it is ready there.
func (p *pair) send(id string) (*store.Session, *store.Session) {
	p.t.Helper()
	s, err := p.local.Svc().ContinueInCloud(ctx, p.local.Alice(), id, "myapp")
	if err != nil {
		p.t.Fatal(err)
	}
	return s, p.server.Wait(s.Moved.Session, store.SessionIdle)
}

// texts are the messages of a session, for comparing.
func texts(t *testing.T, svc *service.Service, id string) string {
	t.Helper()
	evs, err := svc.Store.ListSessionEvents(ctx, id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, ev := range evs {
		var m struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(ev.Payload, &m)
		if ev.Kind == proto.KindUserMessage || ev.Kind == proto.KindSystemNotice {
			out = append(out, m.Text)
		}
	}
	return strings.Join(out, "\n")
}

// The server of the desktop app is connected once, and only if there is none.
func TestAdoptServer(t *testing.T) {
	p := newPair(t)
	svc, alice := p.local.Svc(), p.local.Alice()
	adopt := func(address, want string) {
		t.Helper()
		if err := svc.AdoptServer(ctx, alice.ID, address); err != nil {
			t.Fatal(err)
		}
		if st, err := svc.GetCloud(ctx, alice); err != nil || st.URL != want {
			t.Fatalf("connected to %+v, %v; want %s", st, err, want)
		}
	}
	adopt("http://127.0.0.1:1/", p.url) // one is connected
	if err := svc.DisconnectCloud(ctx, alice); err != nil {
		t.Fatal(err)
	}
	adopt(p.url+"/", p.url)
	if err := svc.DisconnectCloud(ctx, alice); err != nil {
		t.Fatal(err)
	}
	adopt("http://127.0.0.1:1/", "http://127.0.0.1:1") // out of reach
}

func TestHandoffRoundTrip(t *testing.T) {
	p := newPair(t)
	s := p.start(service.StartSessionReq{})

	out, err := p.local.Svc().Outgoing(ctx, p.local.Alice(), s.ID)
	if err != nil || out.Repo != "acme/app" || out.Branch != "feature" || out.Commits != 1 || len(out.Untracked) != 1 || len(out.Ignored) != 1 {
		t.Fatalf("outgoing: %s %+v %v", out.Repo, out.Summary, err)
	}

	s, c := p.send(s.ID)
	if s.Moved == nil || s.WorkspaceStatus != store.SandboxStopped || c.Title != s.Title || c.ModeID != "yolo" || c.Cwd != "/home/dev/app" {
		t.Errorf("sent: %+v\n%+v", s, c)
	}
	if got := p.server.Sh("git log --format=%s; git status --porcelain; cat draft.txt; ls -A; git branch --show-current", "app"); !strings.HasPrefix(got, "mine\nignore\nfirst\n?? draft.txt\ndraft\n") || strings.Contains(got, ".env") || !strings.Contains(got, "cot/remember-the-blue-door") {
		t.Errorf("in the cloud:\n%s", got)
	}
	if got := texts(t, p.server.Svc(), c.ID); !strings.Contains(got, "blue door") || !strings.Contains(got, "Continued from") {
		t.Errorf("conversation in the cloud: %s", got)
	}
	ch, err := p.server.Svc().SessionChanges(ctx, p.server.Alice(), c.ID, "all")
	if err != nil || len(ch.Repos) != 1 || !strings.Contains(ch.Repos[0].Patch, "mine.txt") || !strings.Contains(ch.Repos[0].Patch, "draft.txt") {
		t.Errorf("changes in the cloud: %+v %v", ch, err)
	}

	// This copy is only for reading now.
	for name, err := range map[string]error{
		"prompt": p.local.Svc().Prompt(ctx, p.local.Alice(), s.ID, "hi"),
		"again":  func() error { _, err := p.local.Svc().ContinueInCloud(ctx, p.local.Alice(), s.ID, "myapp"); return err }(),
		"agent":  func() error { _, err := p.local.Svc().SwitchAgent(ctx, p.local.Alice(), s.ID, "echo"); return err }(),
	} {
		if !errors.Is(err, service.ErrInvalid) || !strings.Contains(err.Error(), "continued on") {
			t.Errorf("%s after the move: %v", name, err)
		}
	}
	if s.Moved.URL != p.url+"/sessions/"+c.ID {
		t.Errorf("moved to %s", s.Moved.URL)
	}

	// The agent there hears what was said here.
	if err := p.server.Svc().Prompt(ctx, p.server.Alice(), c.ID, "go on"); err != nil {
		t.Fatal(err)
	}
	ev, _ := service.WaitEvent(t, p.server.Svc(), p.server.Alice(), c.ID, s.Moved.Event, proto.KindAgentMessage)
	if !strings.Contains(string(ev.Payload), "blue door") {
		t.Errorf("the agent got no summary: %s", ev.Payload)
	}
	service.WaitEvent(t, p.server.Svc(), p.server.Alice(), c.ID, ev.ID, proto.KindTurnCompleted)
	p.server.Wait(c.ID, store.SessionIdle)
	p.server.Sh("rm -f echo-*.txt; echo cloud >>mine.txt; git commit -qam cloud; echo more >>draft.txt", "app")

	// Back in the folder, which nobody touched.
	if l := p.check(c.ID, nil); !l.Ready || l.Repos[0].Folder != p.folder || !l.Repos[0].Sent {
		t.Errorf("landing: %+v", l)
	}
	sent := s.ID
	s, err = p.local.Svc().Arrive(ctx, p.local.Alice(), c.ID, service.ArriveReq{})
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != sent || s.Moved != nil || s.Folder != p.folder {
		t.Errorf("back: %+v", s)
	}
	if got := p.sh("git log --format=%s -1; git log --format=%s -1 feature; git branch --show-current | cut -c1-14; cat mine.txt draft.txt .env; git status --porcelain"); got != "cloud\nmine\ncot/remember-t\nmine\ncloud\ndraft\nmore\nSECRET\n?? draft.txt" {
		t.Errorf("the folder:\n%s", got)
	}
	evs, _ := p.local.Svc().Store.ListSessionEvents(ctx, s.ID, 0, 0)
	if n := string(evs[len(evs)-1].Payload); !strings.Contains(n, "Moved here from") || !strings.Contains(n, `"level":"note"`) { // info would vanish from the thread
		t.Errorf("where the work went: %s", n)
	}
	if got := texts(t, p.local.Svc(), s.ID); strings.Count(got, "blue door") != 1 || !strings.Contains(got, "go on") || strings.Contains(got, "Cloning") {
		t.Errorf("conversation back here: %s", got)
	}
	for i := 0; ; i++ { // shown before the next message
		if s, _ = p.local.Svc().GetSession(ctx, p.local.Alice(), sent); strings.Contains(string(s.Changes), `"files":2`) {
			break
		}
		if i == 100 {
			t.Fatalf("change totals: %s", s.Changes)
		}
		time.Sleep(50 * time.Millisecond)
	}
	c, _ = p.server.Svc().GetSession(ctx, p.server.Alice(), c.ID)
	if c.Moved == nil || c.WorkspaceStatus != store.SandboxStopped {
		t.Errorf("the cloud's copy is still open: %+v", c)
	}
	if err := p.server.Svc().DeleteSession(ctx, p.server.Alice(), c.ID, false); err != nil {
		t.Errorf("deleting the copy that moved: %v", err)
	}
	last := lastEvent(t, p.local.Svc(), s.ID)
	if err := p.local.Svc().Prompt(ctx, p.local.Alice(), s.ID, "and now"); err != nil {
		t.Fatal(err)
	}
	if ev, _ := service.WaitEvent(t, p.local.Svc(), p.local.Alice(), s.ID, last, proto.KindAgentMessage); !strings.Contains(string(ev.Payload), "go on") {
		t.Errorf("the agent here did not hear what happened: %s", ev.Payload)
	}
	service.WaitEvent(t, p.local.Svc(), p.local.Alice(), s.ID, last, proto.KindTurnCompleted)
	p.idle(s.ID)
	p.send(s.ID) // and once more
}

func lastEvent(t *testing.T, svc *service.Service, id string) int64 {
	t.Helper()
	evs, err := svc.Store.ListSessionEvents(ctx, id, 0, 0)
	if err != nil || len(evs) == 0 {
		t.Fatal(err)
	}
	return evs[len(evs)-1].ID
}

// A folder that changed since the session was sent stays as it is. The session
// can go into another checkout instead.
func TestReturnToChangedFolder(t *testing.T) {
	p := newPair(t)
	p.sh("mkdir sub; echo s >sub/s; git add sub; git commit -qm sub")
	s := p.start(service.StartSessionReq{Folder: p.folder + "/sub"})
	s, c := p.send(s.ID)
	if c.Cwd != "/home/dev/app/sub" {
		t.Errorf("works in %s", c.Cwd)
	}
	p.server.Sh("echo cloud >mine.txt", "app")
	p.sh("echo meanwhile >mine.txt")

	if _, err := p.local.Svc().Arrive(ctx, p.local.Alice(), c.ID, service.ArriveReq{}); err == nil || !strings.Contains(err.Error(), "local changes") {
		t.Errorf("a changed folder: %v", err)
	}
	if got := p.sh("cat mine.txt; git branch --show-current"); got != "meanwhile\nfeature" {
		t.Errorf("the folder: %s", got)
	}
	if s, _ = p.local.Svc().GetSession(ctx, p.local.Alice(), s.ID); s.Moved == nil {
		t.Error("open here although it did not move")
	}

	other := filepath.Join(filepath.Dir(p.folder), "other")
	p.sh(`git clone -q https://github.com/acme/app.git other`, filepath.Dir(p.folder))
	l := p.check(c.ID, nil)
	s, err := p.local.Svc().Arrive(ctx, p.local.Alice(), c.ID, service.ArriveReq{Folders: map[string]string{l.Repos[0].Path: other}})
	if err != nil {
		t.Fatal(err)
	}
	if s.Folder != other+"/sub" || s.Cwd != s.Folder {
		t.Errorf("works in %s", s.Folder)
	}
	if got := p.sh("cat ../mine.txt; git branch --show-current", s.Folder); !strings.HasPrefix(got, "cloud\ncot/") {
		t.Errorf("the other checkout: %s", got)
	}
	p.say(s.ID, "hi")
	ch, err := p.local.Svc().SessionChanges(ctx, p.local.Alice(), s.ID, "all")
	if err != nil || len(ch.Repos) != 1 || !strings.Contains(ch.Repos[0].Patch, "+cloud") {
		t.Errorf("changes: %+v %v", ch, err)
	}
	p.local.Svc().PauseLocal(ctx)
	if err := p.local.Svc().Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	p.say(s.ID, "after a restart")
}

func TestHandoffRefusals(t *testing.T) {
	p := newPair(t)
	svc, alice := p.local.Svc(), p.local.Alice()
	s := p.start(service.StartSessionReq{})
	refused := func(name, want string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	toCloud := func(who *store.User) error { _, err := svc.ContinueInCloud(ctx, who, s.ID, "myapp"); return err }

	// Other users cannot tell that the session exists, on either side.
	if err := toCloud(p.local.Bob()); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("bob: %v", err)
	}
	p.sh("git remote set-url origin ssh://git@example.com/x")
	refused("a remote the server cannot clone", "GitHub or an https", toCloud(alice))
	p.sh("git remote remove origin")
	refused("no remote", "origin", toCloud(alice))
	p.sh("git remote add origin https://github.com/acme/app.git; git fetch -q")
	refused("an environment that is not there", "", func() error { _, err := svc.ContinueInCloud(ctx, alice, s.ID, "nope"); return err }())
	if e, _ := svc.GetSession(ctx, alice, s.ID); e.Moved != nil {
		t.Error("closed here although nothing moved")
	}

	s, c := p.send(s.ID)
	for name, err := range map[string]error{
		"export": func() error {
			_, err := p.server.Svc().ExportSession(ctx, p.server.Bob(), c.ID, service.ExportReq{})
			return err
		}(),
		"moved":  p.server.Svc().SetMoved(ctx, p.server.Bob(), c.ID, "x"),
		"reopen": p.server.Svc().ReopenSession(ctx, p.server.Bob(), c.ID),
	} {
		if !errors.Is(err, store.ErrNotFound) {
			t.Errorf("bob: %s: %v", name, err)
		}
	}

	// Gone from the server: the copy here can be used again.
	if err := p.server.Svc().DeleteSession(ctx, p.server.Alice(), c.ID, true); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Arrive(ctx, alice, c.ID, service.ArriveReq{})
	refused("a session that is gone", "does not have that", err)
	if err := svc.ReopenSession(ctx, alice, s.ID); err != nil {
		t.Fatal(err)
	}
	p.say(s.ID, "hi")

	// A server is no local cotd, and the other way round.
	if _, err := p.server.Svc().GetCloud(ctx, p.server.Alice()); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a server's cloud: %v", err)
	}
	if _, err := svc.ImportSession(ctx, alice, service.Transfer{}); !errors.Is(err, service.ErrInvalid) {
		t.Errorf("import on a local cotd: %v", err)
	}
	if err := svc.DisconnectCloud(ctx, alice); err != nil {
		t.Fatal(err)
	}
	if st, err := svc.GetCloud(ctx, alice); err != nil || st.State != service.CloudNone {
		t.Errorf("after disconnecting: %+v %v", st, err)
	}
}

func TestImportDropsPermissionEvents(t *testing.T) {
	p := newPair(t)
	x := &service.Transfer{Environment: "myapp", Harness: "echo", Repo: "https://github.com/acme/app.git", Bundle: []byte("junk")}
	x.Images = []service.TransferImage{{ID: "i1", MimeType: "image/png", Data: []byte("x")}}
	x.Files = []service.TransferFile{{ID: "f1", Name: "../spec.md", Data: []byte("x")}}
	x.Events = []*store.SessionEvent{
		{TS: "2026-01-02T03:04:05Z", Kind: proto.KindPermissionReq, Payload: json.RawMessage(`{"request_id":"r","environment":{}}`)},
		{TS: "2026-01-02T03:04:05Z", Kind: proto.KindUserMessage, Payload: json.RawMessage(`{"text":"look","images":["i1","i-of-someone-else"],"files":[{"id":"f1","name":"spec.md","size":1},{"id":"f-of-someone-else","name":"x","size":1}]}`)},
	}
	r, err := p.server.Svc().ImportSession(ctx, p.server.Alice(), *x)
	if err != nil {
		t.Fatal(err)
	}
	// Junk never starts, and the message says so.
	p.server.Wait(r.Session, store.SessionEnded)
	evs, _ := p.server.Svc().Store.ListSessionEvents(ctx, r.Session, 0, 0)
	for _, ev := range evs {
		if ev.Kind == proto.KindPermissionReq {
			t.Error("took a permission request over")
		}
	}
	var m struct {
		Images []string
		Files  []store.Attachment
	}
	if err := json.Unmarshal(evs[0].Payload, &m); err != nil || len(m.Images) != 1 || m.Images[0] == "i1" {
		t.Errorf("images: %v %v", m.Images, err)
	}
	if _, err := p.server.Svc().SessionImage(ctx, p.server.Alice(), r.Session, m.Images[0]); err != nil {
		t.Errorf("the image: %v", err)
	}
	if len(m.Files) != 1 || m.Files[0].ID == "f1" {
		t.Errorf("files: %v", m.Files)
	} else if f, err := p.server.Svc().SessionAttachment(ctx, p.server.Alice(), r.Session, m.Files[0].ID); err != nil || f.Name != "spec.md" {
		t.Errorf("the file: %v %v", f, err)
	}
	for name, mod := range map[string]func(*service.Transfer){
		"a folder outside": func(x *service.Transfer) { x.Dir = "../../etc" },
		"no work":          func(x *service.Transfer) { x.Bundle = nil },
		"a program": func(x *service.Transfer) {
			x.Files = []service.TransferFile{{ID: "f1", Name: "x", Data: []byte("\x7fELF\x00")}}
		},
		"a script image": func(x *service.Transfer) { x.Images[0].MimeType = "image/svg+xml" },
	} {
		y := *x
		y.Images = append([]service.TransferImage{}, x.Images...)
		mod(&y)
		if _, err := p.server.Svc().ImportSession(ctx, p.server.Alice(), y); !errors.Is(err, service.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestLocalWorktree(t *testing.T) {
	p := newPair(t)
	before := p.sh("git status --porcelain; git branch --show-current")
	s := p.start(service.StartSessionReq{Worktree: true})
	if !strings.HasPrefix(s.Folder, p.local.Svc().Worktrees) || !strings.HasPrefix(p.sh("git branch --show-current", s.Folder), "cot/remember-the-blue-door-") {
		t.Errorf("works in %s", s.Folder)
	}
	if got := p.sh("git status --porcelain; git branch --show-current"); got != before {
		t.Errorf("the folder changed: %s", got)
	}
	if err := p.local.Svc().DeleteSession(ctx, p.local.Alice(), s.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Folder); err != nil {
		t.Error("deleting the session deleted its working copy")
	}
	if _, err := p.server.Svc().StartSession(ctx, p.server.Alice(), service.StartSessionReq{Harness: "echo", Worktree: true}); !errors.Is(err, service.ErrInvalid) {
		t.Errorf("a working copy on a server: %v", err)
	}
}

func runnerReq(script string) runner.ExecReq {
	return runner.ExecReq{UID: 1000, Command: []string{"sh", "-c", script}}
}

// The page of the local cotd shows the server's sessions through it.
func TestCloudRequests(t *testing.T) {
	p := newPair(t)
	_, c := p.send(p.start(service.StartSessionReq{}).ID)
	h := (&api.Server{Svc: p.local.Svc(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}).Handler()
	uid := 2001
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(auth.WithPeer(r.Context(), auth.Peer{UID: uid, OK: true})))
	}))
	defer srv.Close()
	ask := func(method, path, body string) (int, string) {
		t.Helper()
		rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(rctx, method, srv.URL+"/api/v1/local/cloud/api"+path, strings.NewReader(body))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out strings.Builder
		sc := bufio.NewScanner(res.Body)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() && sc.Text() != "event: ready" { // events do not end
			out.WriteString(sc.Text() + "\n")
		}
		return res.StatusCode, out.String()
	}

	if code, out := ask("GET", "/sessions", ""); code != 200 || !strings.Contains(out, c.ID) {
		t.Errorf("sessions: %d %s", code, out)
	}
	last := lastEvent(t, p.server.Svc(), c.ID)
	if code, out := ask("POST", "/sessions/"+c.ID+"/prompt", `{"text":"through the local one"}`); code != 200 {
		t.Fatalf("prompt: %d %s", code, out)
	}
	service.WaitEvent(t, p.server.Svc(), p.server.Alice(), c.ID, last, proto.KindTurnCompleted)
	if code, out := ask("GET", "/sessions/"+c.ID+"/events?after=0", ""); code != 200 || !strings.Contains(out, "through the local one") {
		t.Errorf("events: %d %s", code, out)
	}
	if code, out := ask("GET", "/sessions/nope", ""); code != 404 || !strings.Contains(out, "not_found") {
		t.Errorf("a session that is not there: %d %s", code, out)
	}

	// The server's settings, as far as the user may there: alice is no admin.
	if code, out := ask("GET", "/whoami", ""); code != 200 || !strings.Contains(out, `"alice"`) {
		t.Errorf("whoami: %d %s", code, out)
	}
	if code, out := ask("PUT", "/secrets", `{"scope":"personal","name":"THERE","value":"x"}`); code != 200 {
		t.Errorf("save a secret: %d %s", code, out)
	}
	if code, out := ask("GET", "/secrets", ""); code != 200 || !strings.Contains(out, "THERE") {
		t.Errorf("secrets: %d %s", code, out)
	}
	if code, out := ask("DELETE", "/secrets?scope=personal&name=THERE", ""); code != 200 {
		t.Errorf("delete a secret: %d %s", code, out)
	}
	if code, out := ask("GET", "/users", ""); code != 403 {
		t.Errorf("users, as a member: %d %s", code, out)
	}

	// Nothing else gets through.
	for _, r := range [][2]string{{"GET", "/automations"}, {"GET", "/push"}, {"POST", "/runners/join"}, {"POST", "/sessions/import"},
		{"POST", "/sessions/" + c.ID + "/export"}, {"POST", "/sessions/" + c.ID + "/moved"}, {"GET", "/sessions/%2e%2e"}, {"GET", "/sessions/..%2fusers"}} {
		if code, out := ask(r[0], r[1], "{}"); code != 404 && code != 405 {
			t.Errorf("%s %s: %d %s", r[0], r[1], code, out)
		}
	}
	uid = 4242
	if code, out := ask("GET", "/sessions", ""); code != 401 {
		t.Errorf("somebody else: %d %s", code, out)
	}
}
