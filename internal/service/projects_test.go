package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sugetek/cot/internal/agentd"
	"github.com/sugetek/cot/internal/authz"
	"github.com/sugetek/cot/internal/github"
	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/store"
)

type projectEnv struct {
	*env
	t *testing.T
	p *ProjectView
}

// newProject makes a project of alice's whose conversation has begun.
func newProject(t *testing.T, change func(*ProjectReq)) *projectEnv {
	t.Helper()
	e := setup(t)
	e.echoHarness(t)
	var err error
	if e.alice, err = e.svc.SetMaxRunning(context.Background(), e.admin, "alice", 8); err != nil {
		t.Fatal(err)
	}
	e.svc.ReportWait = 10 * time.Millisecond
	t.Cleanup(e.svc.Shutdown)
	e.environment(t, e.alice, "myapp")
	req := ProjectReq{Name: "Billing", Goal: "Ship billing", Instructions: "Use tabs everywhere.",
		Spec: ProjectSpec{Environment: "myapp", Coordinator: AgentPick{Harness: "echo", ModeID: "yolo"}}}
	if change != nil {
		change(&req)
	}
	p, err := e.svc.CreateProject(context.Background(), e.alice, req)
	if err != nil {
		t.Fatal(err)
	}
	waitEvent(t, e.svc, e.alice, p.SessionID, 0, proto.KindSessionStarted)
	return &projectEnv{env: e, t: t, p: p}
}

func (e *projectEnv) get(u *store.User) *ProjectView {
	e.t.Helper()
	p, err := e.svc.GetProject(context.Background(), u, e.p.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

// agent is a session's side in its sandbox.
func (e *projectEnv) agent(id string) *agentd.Session {
	e.t.Helper()
	ctx := context.Background()
	s, err := e.svc.Store.GetSession(ctx, id)
	if err != nil {
		e.t.Fatal(err)
	}
	x, err := e.svc.Store.GetSandboxByID(ctx, s.SandboxID)
	if err != nil {
		e.t.Fatal(err)
	}
	a, err := e.fr.AgentSession(x.DriverRef, s.AgentRef)
	if err != nil {
		e.t.Fatal(err)
	}
	return a
}

// use calls a project tool as a session's agent does.
func (e *projectEnv) use(id, op string, args map[string]any) (string, error) {
	raw, _ := json.Marshal(args)
	return e.agent(id).Project(context.Background(), proto.ProjectRequest{Op: op, Args: raw})
}

func (e *projectEnv) must(id, op string, args map[string]any) string {
	e.t.Helper()
	m, err := e.use(id, op, args)
	if err != nil {
		e.t.Fatalf("%s: %v", op, err)
	}
	return m
}

// user returns the last message of a kind of sender in a session.
func (e *projectEnv) sent(id, from string) (last userMessage, n int) {
	e.t.Helper()
	evs, err := e.svc.Store.ListSessionEvents(context.Background(), id, 0, 0)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, ev := range evs {
		var m userMessage
		if ev.Kind == proto.KindUserMessage && json.Unmarshal(ev.Payload, &m) == nil && m.From == from {
			last, n = m, n+1
		}
	}
	return last, n
}

// said is all that an agent of a session wrote: echo repeats what it got.
func (e *projectEnv) said(id string) string {
	e.t.Helper()
	evs, err := e.svc.Store.ListSessionEvents(context.Background(), id, 0, 0)
	if err != nil {
		e.t.Fatal(err)
	}
	all := ""
	for _, ev := range evs {
		var m userMessage
		if ev.Kind == proto.KindAgentMessage && json.Unmarshal(ev.Payload, &m) == nil {
			all += m.Text + "\n"
		}
	}
	return all
}

func (e *projectEnv) until(what string, ok func() bool) {
	e.t.Helper()
	for end := time.Now().Add(15 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			e.t.Fatalf("timed out: %s", what)
		}
	}
}

// rest waits until a session did n turns and has nothing more to do.
func (e *projectEnv) rest(id string, n int) {
	e.t.Helper()
	e.until(fmt.Sprintf("%d turns", n), func() bool {
		evs, _ := e.svc.Store.ListSessionEvents(context.Background(), id, 0, 0)
		did := 0
		for _, ev := range evs {
			if ev.Kind == proto.KindTurnCompleted {
				did++
			}
		}
		return did >= n
	})
	waitStatus(e.t, e.env, id, store.SessionIdle)
}

// start has the coordinator start a thread, and waits for its first turn.
func (e *projectEnv) start(title, task string) string {
	e.t.Helper()
	m := e.must(e.p.SessionID, "start_thread", map[string]any{"title": title, "task": task})
	if !strings.HasPrefix(m, "Started") {
		e.t.Fatal(m)
	}
	for _, v := range e.get(e.alice).Threads {
		if v.Title == title {
			e.rest(v.ID, 1)
			return v.ID
		}
	}
	e.t.Fatal("the thread is not in the project")
	return ""
}

func TestProjectThreadsReportBack(t *testing.T) {
	e := newProject(t, nil)
	ctx := context.Background()
	id := e.start("Add invoices", "Write the invoice page")
	e.until("a report", func() bool { _, n := e.sent(e.p.SessionID, FromCot); return n == 1 })
	m, _ := e.sent(e.p.SessionID, FromCot)
	if len(m.Updates) != 1 || m.Updates[0].SessionID != id || m.Updates[0].Kind != "finished" || m.Updates[0].ByUser ||
		!strings.Contains(m.Text, "Cot sent this message, not the user") || !strings.Contains(m.Text, "Add invoices") {
		t.Fatalf("the report: %+v", m)
	}
	// The thread knows its project and who wrote to it.
	task, _ := e.sent(id, FromCoordinator)
	got := e.said(id)
	if task.Text != "Write the invoice page" || !strings.Contains(got, "Use tabs everywhere.") || !strings.Contains(got, "You are one of its threads") ||
		!strings.Contains(got, "From the project's coordinator:") {
		t.Fatalf("the thread got: %q and %s", task.Text, got)
	}
	e.rest(e.p.SessionID, 1) // it still shows as idle when the report is stored
	if c := e.said(e.p.SessionID); !strings.Contains(c, "You are its coordinator") || !strings.Contains(c, "Ship billing") {
		t.Fatalf("the coordinator got: %s", c)
	}
	if v := e.get(e.alice); v.Threads[0].Group != GroupDone || v.Needs != 0 || v.Working != 0 {
		t.Fatalf("the overview: %+v", v.Threads[0])
	}
	// The user's own words to a thread are marked as answered there.
	waitStatus(t, e.env, id, store.SessionIdle)
	if err := e.svc.SendMessage(ctx, e.alice, id, Message{Text: "One more thing"}); err != nil {
		t.Fatal(err)
	}
	e.until("a second report", func() bool { _, n := e.sent(e.p.SessionID, FromCot); return n == 2 })
	if m, _ := e.sent(e.p.SessionID, FromCot); !m.Updates[0].ByUser {
		t.Fatalf("who asked: %+v", m.Updates)
	}
	waitStatus(t, e.env, e.p.SessionID, store.SessionIdle)
	// What agents and Cot write is not the user's: nothing is learned from it.
	evs, _ := e.svc.Store.ListSessionEvents(ctx, e.p.SessionID, 0, 0)
	for _, l := range readTalk(evs).lines {
		if strings.HasPrefix(l, "User:") {
			t.Fatalf("learning takes a report for the user: %s", l)
		}
	}
	// The coordinator's other tools.
	if m := e.must(e.p.SessionID, "list_threads", nil); !strings.Contains(m, id) || !strings.Contains(m, "done") {
		t.Fatal(m)
	}
	if m := e.must(e.p.SessionID, "read_thread", map[string]any{"thread": id}); !strings.Contains(m, "Coordinator: Write the invoice page") || !strings.Contains(m, "User: One more thing") {
		t.Fatal(m)
	}
	e.must(e.p.SessionID, "message_thread", map[string]any{"thread": id, "message": "Now the tests"})
	e.until("the message", func() bool { _, n := e.sent(id, FromCoordinator); return n == 2 })
	waitStatus(t, e.env, id, store.SessionIdle)
	e.must(e.p.SessionID, "finish_thread", map[string]any{"thread": id})
	if s, _ := e.svc.Store.GetSession(ctx, id); s.DoneAt == "" {
		t.Fatal("not done")
	}
}

func TestProjectToolsStayInTheirProject(t *testing.T) {
	e := newProject(t, nil)
	ctx := context.Background()
	id := e.start("One", "work")
	other, _ := agentSession(t, e.env, e.alice, "myapp", "other")
	for _, op := range []string{"read_thread", "message_thread", "stop_thread", "finish_thread"} {
		for _, thread := range []string{other.ID, e.p.SessionID, "nope", ""} {
			if _, err := e.use(e.p.SessionID, op, map[string]any{"thread": thread, "message": "x"}); err == nil {
				t.Errorf("%s reached %q", op, thread)
			}
		}
	}
	for _, op := range coordinatorOnly {
		if _, err := e.use(id, op, map[string]any{"thread": id, "title": "x", "task": "x", "message": "x", "instructions": "x"}); err == nil {
			t.Errorf("a thread may %s", op)
		}
	}
	if _, err := e.use(other.ID, "list_automations", nil); err == nil {
		t.Error("a session outside of a project uses its tools")
	}
	// A question of a thread.
	waitStatus(t, e.env, id, store.SessionIdle)
	e.must(id, "ask_user", map[string]any{"question": "Which\ncurrency?"})
	if v := e.get(e.alice); v.Needs != 1 || v.Threads[0].Why != "Which currency?" {
		t.Fatalf("it asks: %+v", v.Threads[0])
	}
	if err := e.svc.SendMessage(ctx, e.alice, id, Message{Text: "Yen"}); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e.env, id, store.SessionIdle)
	if v := e.get(e.alice); v.Needs != 0 {
		t.Fatalf("answered: %+v", v.Threads[0])
	}
}

func TestProjectStarts(t *testing.T) {
	e := newProject(t, func(r *ProjectReq) { r.AskFirst = true })
	ctx := context.Background()
	m := e.must(e.p.SessionID, "start_thread", map[string]any{"title": "A", "task": "a"})
	e.must(e.p.SessionID, "start_thread", map[string]any{"title": "B", "task": "b"})
	v := e.get(e.alice)
	if !strings.HasPrefix(m, "Suggested") || len(v.Starts) != 2 || len(v.Threads) != 0 || v.Starts[0].State != store.StartSuggested {
		t.Fatalf("%s %+v", m, v.Starts)
	}
	if err := e.svc.StartSuggested(ctx, e.bob, e.p.ID, v.Starts[0].ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob: %v", err)
	}
	if err := e.svc.StartSuggested(ctx, e.alice, e.p.ID, v.Starts[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.StartSuggested(ctx, e.alice, e.p.ID, v.Starts[0].ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("twice: %v", err)
	}
	if err := e.svc.DismissStart(ctx, e.alice, e.p.ID, v.Starts[1].ID); err != nil {
		t.Fatal(err)
	}
	if v = e.get(e.alice); len(v.Starts) != 0 || len(v.Threads) != 1 {
		t.Fatalf("%+v %+v", v.Starts, v.Threads)
	}
	// Without room it waits, and starts once there is some.
	if _, err := e.svc.UpdateProject(ctx, e.alice, e.p.ID, ProjectReq{Name: "Billing", Spec: ProjectSpec{Environment: "myapp", Coordinator: AgentPick{Harness: "echo", ModeID: "yolo"}}, BasedOn: v.UpdatedAt}); err != nil {
		t.Fatal(err)
	}
	e.rest(v.Threads[0].ID, 1)
	pools, _ := json.Marshal([]map[string]any{{"label": "Plan", "state": "ok", "meters": []map[string]any{{"label": "5 hours", "status": "exceeded", "resets_at": time.Now().Add(time.Hour).Format(time.RFC3339)}}}})
	set := func(raw json.RawMessage) {
		if err := e.svc.Store.SetAgentQuota(ctx, "alice", "echo", raw); err != nil {
			t.Fatal(err)
		}
	}
	set(pools)
	m = e.must(e.p.SessionID, "start_thread", map[string]any{"title": "C", "task": "c"})
	if v = e.get(e.alice); len(v.Starts) != 1 || v.Starts[0].State != store.StartWaiting || !strings.Contains(v.Starts[0].Why, "5 hours") {
		t.Fatalf("%s %+v", m, v.Starts)
	}
	e.svc.CheckProjects(ctx)
	time.Sleep(50 * time.Millisecond)
	if len(e.get(e.alice).Starts) != 1 {
		t.Fatal("it started without room")
	}
	set(json.RawMessage("[]"))
	e.until("the waiting thread starts", func() bool {
		e.svc.CheckProjects(ctx)
		v := e.get(e.alice)
		return len(v.Starts) == 0 && len(v.Threads) == 2
	})
}

func TestProjectPause(t *testing.T) {
	e := newProject(t, nil)
	ctx := context.Background()
	id := e.start("One", "work")
	e.until("a report", func() bool { _, n := e.sent(e.p.SessionID, FromCot); return n == 1 })
	waitStatus(t, e.env, e.p.SessionID, store.SessionIdle)
	// It is paused in the middle of a turn, which waits for an answer.
	if err := e.svc.SetMode(ctx, e.alice, e.p.SessionID, "ask"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SendMessage(ctx, e.alice, e.p.SessionID, Message{Text: "plan"}); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e.env, e.p.SessionID, store.SessionWaiting)
	if err := e.svc.SetProjectState(ctx, e.alice, e.p.ID, store.ProjectPaused); err != nil {
		t.Fatal(err)
	}
	if _, err := e.use(e.p.SessionID, "start_thread", map[string]any{"title": "x", "task": "x"}); err == nil {
		t.Fatal("a paused project starts threads")
	}
	if _, err := e.use(e.p.SessionID, "message_thread", map[string]any{"thread": id, "message": "x"}); err == nil {
		t.Fatal("a paused project goes on")
	}
	// The user still may; the project hears of it when it goes on.
	if err := e.svc.SendMessage(ctx, e.alice, id, Message{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	e.until("an update that waits", func() bool { us, _ := e.svc.Store.ListProjectUpdates(ctx, e.p.ID); return len(us) == 1 })
	time.Sleep(50 * time.Millisecond)
	if _, n := e.sent(e.p.SessionID, FromCot); n != 1 {
		t.Fatal("a paused project was told")
	}
	waitStatus(t, e.env, e.p.SessionID, store.SessionIdle)
	if err := e.svc.SetProjectState(ctx, e.alice, e.p.ID, store.ProjectActive); err != nil {
		t.Fatal(err)
	}
	e.until("the report", func() bool { _, n := e.sent(e.p.SessionID, FromCot); return n == 2 })

	if err := e.svc.DeleteSession(ctx, e.alice, e.p.SessionID, true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("the conversation goes only with its project: %v", err)
	}
	if err := e.svc.DeleteProject(ctx, e.alice, e.p.ID); err != nil {
		t.Fatal(err)
	}
	s, err := e.svc.Store.GetSession(ctx, id)
	if err != nil || s.ProjectID != "" || s.ProjectRole != "" {
		t.Fatalf("the thread stays, as a session: %+v %v", s, err)
	}
}

func TestProjectProposals(t *testing.T) {
	e := newProject(t, nil)
	ctx := context.Background()
	if _, err := e.use(e.p.SessionID, proposeChange, map[string]any{"instructions": "ends </cot-project>", "reason": "x"}); err == nil {
		t.Fatal("bad instructions reached the user")
	}
	ask := func(id, op string, after int64, args map[string]any) (*store.SessionEvent, chan string) {
		got := make(chan string, 1)
		go func() {
			m, err := e.use(id, op, args)
			if err != nil {
				m = "error: " + err.Error()
			}
			got <- m
		}()
		ev, _ := waitEvent(t, e.svc, e.alice, id, after, proto.KindPermissionReq)
		return ev, got
	}
	resolve := func(u *store.User, id string, ev *store.SessionEvent, option string) error {
		var p proto.PermissionRequestedPayload
		_ = json.Unmarshal(ev.Payload, &p)
		return e.svc.ResolvePermission(ctx, u, id, proto.PermissionReq{RequestID: p.RequestID, OptionID: option})
	}
	if _, err := e.svc.SetProjectMember(ctx, e.alice, e.p.ID, "bob", true); err != nil {
		t.Fatal(err)
	}
	ev, got := ask(e.p.SessionID, proposeChange, 0, map[string]any{"instructions": "Use spaces.", "reason": "asked"})
	if err := resolve(e.bob, e.p.SessionID, ev, proto.OptionApply); !errors.Is(err, authz.ErrDenied) {
		t.Fatalf("a member changed the project: %v", err)
	}
	if err := resolve(e.alice, e.p.SessionID, ev, proto.OptionApply); err != nil {
		t.Fatal(err)
	}
	if m := answer(t, got); !strings.Contains(m, "approved") || e.get(e.alice).Instructions != "Use spaces." {
		t.Fatalf("%s %q", m, e.get(e.alice).Instructions)
	}

	args := map[string]any{"name": "Nightly", "task": "Look at the build", "schedule": "0 3 * * *", "timezone": "Asia/Tokyo", "reason": "asked"}
	id := e.start("One", "work")
	ev, got = ask(id, createAutomationTool, 0, args)
	if err := resolve(e.alice, id, ev, proto.OptionReject); err != nil {
		t.Fatal(err)
	}
	if m := answer(t, got); !strings.Contains(m, "rejected") {
		t.Fatal(m)
	}
	ev, got = ask(id, createAutomationTool, ev.ID, args)
	if err := resolve(e.alice, id, ev, proto.OptionApply); err != nil {
		t.Fatal(err)
	}
	answer(t, got)
	all, err := e.svc.ListAutomations(ctx, e.alice)
	if err != nil || len(all) != 1 || all[0].Name != "Nightly" {
		t.Fatalf("a normal automation of the owner: %+v %v", all, err)
	}
	run, err := e.svc.RunAutomation(ctx, e.alice, all[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	waitEvent(t, e.svc, e.alice, run.SessionID, 0, proto.KindTurnCompleted)
	waitStatus(t, e.env, run.SessionID, store.SessionIdle)
	if m := e.must(id, "read_automation", map[string]any{"automation": all[0].ID}); !strings.Contains(m, "Look at the build") || !strings.Contains(m, "finished") {
		t.Fatal(m)
	}
	// The owner's other automations are not for the members of a shared one.
	if _, err := e.svc.CreateAutomation(ctx, e.alice, AutomationReq{Name: "Private", Schedule: "0 3 * * *", Timezone: "UTC",
		Spec: AutomationSpec{Environment: "myapp", Harness: "echo", Prompt: "x"}}); err != nil {
		t.Fatal(err)
	}
	if m := e.must(id, "list_automations", nil); !strings.Contains(m, "Nightly") || strings.Contains(m, "Private") {
		t.Fatalf("shared: %s", m)
	}
	if _, err := e.svc.SetProjectMember(ctx, e.alice, e.p.ID, "bob", false); err != nil {
		t.Fatal(err)
	}
	if m := e.must(id, "list_automations", nil); !strings.Contains(m, "Private") {
		t.Fatalf("alone: %s", m)
	}
}

const (
	proposeChange        = "propose_project_change"
	createAutomationTool = "create_automation"
)

func TestSharedProject(t *testing.T) {
	e := newProject(t, nil)
	ctx := context.Background()
	svc := e.svc
	write(t, e.env, e.alice, "- Alice's own secret habit")
	id := e.start("One", "work")
	if !strings.Contains(e.said(id), "secret habit") {
		t.Fatal("alone, the owner's memory is used")
	}
	other, _ := agentSession(t, e.env, e.alice, "myapp", "other")

	// What a user who is no member may do: nothing, and they learn nothing.
	member := map[string]func(u *store.User) error{
		"see it": func(u *store.User) error { _, err := svc.GetProject(ctx, u, e.p.ID); return err },
		"read":   func(u *store.User) error { _, err := svc.GetSession(ctx, u, id); return err },
		"stream": func(u *store.User) error {
			_, _, stop, err := svc.SessionStream(ctx, u, id, 0)
			if err == nil {
				stop()
			}
			return err
		},
		"write":      func(u *store.User) error { return svc.SendMessage(ctx, u, id, Message{Text: "hello"}) },
		"changes":    func(u *store.User) error { _, err := svc.SessionFiles(ctx, u, id); return err },
		"its memory": func(u *store.User) error { _, err := svc.GetProjectMemory(ctx, u, e.p.ID); return err },
		"add a file": func(u *store.User) error {
			_, err := svc.AddProjectFile(ctx, u, e.p.ID, NewFile{Name: "a.txt", Data: []byte("a")})
			return err
		},
		"end a turn": func(u *store.User) error {
			err := svc.CancelTurn(ctx, u, id)
			if errors.Is(err, store.ErrNotFound) {
				return err
			}
			return nil
		},
		"see as read": func(u *store.User) error { return svc.SeeSession(ctx, u, id) },
	}
	owner := map[string]func(u *store.User) error{
		"change it":   func(u *store.User) error { _, err := svc.UpdateProject(ctx, u, e.p.ID, ProjectReq{}); return err },
		"pause it":    func(u *store.User) error { return svc.SetProjectState(ctx, u, e.p.ID, store.ProjectPaused) },
		"share it":    func(u *store.User) error { _, err := svc.SetProjectMember(ctx, u, e.p.ID, "root", true); return err },
		"delete it":   func(u *store.User) error { return svc.DeleteProject(ctx, u, e.p.ID) },
		"restart it":  func(u *store.User) error { _, err := svc.RestartProject(ctx, u, e.p.ID); return err },
		"delete":      func(u *store.User) error { return svc.DeleteSession(ctx, u, id, true) },
		"rename":      func(u *store.User) error { return svc.RenameSession(ctx, u, id, "x") },
		"take it out": func(u *store.User) error { return svc.SetSessionProject(ctx, u, id, "") },
		"write file":  func(u *store.User) error { _, err := svc.WriteFile(ctx, u, id, File{Path: "x"}); return err },
		"outside":     func(u *store.User) error { _, err := svc.GetSession(ctx, u, other.ID); return err },
	}
	for name, do := range member {
		for _, u := range []*store.User{e.bob, e.admin} {
			if err := do(u); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("a stranger may %s: %v", name, err)
			}
		}
	}
	if _, err := svc.SetProjectMember(ctx, e.alice, e.p.ID, "nobody", true); !errors.Is(err, ErrInvalid) {
		t.Errorf("a user who does not exist: %v", err)
	}
	if _, err := svc.SetProjectMember(ctx, e.alice, e.p.ID, "bob", true); err != nil {
		t.Fatal(err)
	}
	for name, do := range owner {
		if err := do(e.bob); !errors.Is(err, store.ErrNotFound) && !errors.Is(err, authz.ErrDenied) {
			t.Errorf("a member may %s: %v", name, err)
		}
	}
	for name, do := range member {
		if err := do(e.admin); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("an admin who is no member may %s: %v", name, err)
		}
		if err := do(e.bob); err != nil {
			t.Errorf("a member may not %s: %v", name, err)
		}
	}
	if ps, err := svc.ListProjects(ctx, e.bob); err != nil || len(ps) != 1 || ps[0].OwnerID != "alice" {
		t.Fatalf("bob's list: %+v %v", ps, err)
	}
	if es, _ := svc.ListMySessions(ctx, e.bob); len(es) != 0 {
		t.Fatal("bob has alice's sessions in the list of his own")
	}

	// The thread says who wrote, and the agent knows. Plan and sandbox are alice's.
	e.until("bob's message", func() bool { m, _ := e.sent(id, ""); return m.By == "bob" })
	waitStatus(t, e.env, id, store.SessionIdle)
	// Alice's own memory stays out of what is new.
	id2 := e.start("Two", "work")
	if got := e.said(id2); strings.Contains(got, "secret habit") || !strings.Contains(got, "Several people work") {
		t.Fatalf("a shared project's thread got: %s", got)
	}
	if err := svc.SendMessage(ctx, e.bob, id2, Message{Text: "ping"}); err != nil {
		t.Fatal(err)
	}
	e.until("the agent knows who wrote", func() bool { return strings.Contains(e.said(id2), "From bob:\nping") })
	if m, err := e.agent(id2).Memory(ctx, proto.MemoryRequest{Op: proto.MemoryEdit, New: "- x", Of: proto.OfUser}); err == nil {
		t.Fatalf("a shared thread writes to the owner's memory: %s", m)
	}
	if s, _ := svc.Store.GetSession(ctx, id2); s.OwnerUserID != "alice" {
		t.Fatal("threads are the owner's")
	}

	if err := svc.LeaveProject(ctx, e.bob, e.p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetSession(ctx, e.bob, id); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob left: %v", err)
	}
	// A project of someone who leaves Cot goes, and so do their memberships.
	if _, err := svc.SetProjectMember(ctx, e.alice, e.p.ID, "bob", true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RemoveUser(ctx, e.admin, "bob"); err != nil {
		t.Fatal(err)
	}
	if p := e.get(e.alice); p.Shared() {
		t.Fatalf("a removed user is a member still: %v", p.Members)
	}
}

func TestProjectMemory(t *testing.T) {
	e := newProject(t, nil)
	ctx := context.Background()
	write(t, e.env, e.alice, "- Likes green")
	id := e.start("One", "work")
	a := e.agent(id)
	save := func(of, text string) {
		t.Helper()
		if _, err := a.Memory(ctx, proto.MemoryRequest{Op: proto.MemoryEdit, New: text, Of: of}); err != nil {
			t.Fatal(err)
		}
	}
	save("", "- Deploys on Mondays")
	save(proto.OfUser, "- Is called Al")
	own := func() string {
		t.Helper()
		m, err := e.svc.GetProjectMemory(ctx, e.alice, e.p.ID)
		if err != nil {
			t.Fatal(err)
		}
		return m.Text
	}
	if own() != "- Deploys on Mondays" || memory(t, e.env, e.alice) != "- Likes green\n- Is called Al" {
		t.Fatalf("%q %q", own(), memory(t, e.env, e.alice))
	}
	id2 := e.start("Two", "work")
	got := e.said(id2)
	if i, j := strings.Index(got, "Deploys on Mondays"), strings.Index(got, "Likes green"); i < 0 || j < i || !strings.Contains(got, "the project's goes first") {
		t.Fatalf("both, the project's first: %s", got)
	}
	ev, _ := waitEvent(t, e.svc, e.alice, id, 0, proto.KindMemory)
	var p proto.MemoryPayload
	_ = json.Unmarshal(ev.Payload, &p)
	if err := e.svc.UndoMemory(ctx, e.bob, p); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob: %v", err)
	}
	if err := e.svc.UndoMemory(ctx, e.alice, p); err != nil || own() != "" {
		t.Fatalf("undo: %v %q", err, own())
	}
}

func TestProjectFiles(t *testing.T) {
	e := newProject(t, nil)
	ctx := context.Background()
	f, err := e.svc.AddProjectFile(ctx, e.alice, e.p.ID, NewFile{Name: "spec.md", Data: []byte("# Spec")})
	if err != nil {
		t.Fatal(err)
	}
	id := e.start("One", "work")
	if got := e.said(id); !strings.Contains(got, "Files of the project") || !strings.Contains(got, "spec") {
		t.Fatalf("the thread got: %s", got)
	}
	n := strings.Count(e.said(id), "Files of the project")
	if err := e.svc.SendMessage(ctx, e.alice, id, Message{Text: "again"}); err != nil {
		t.Fatal(err)
	}
	e.until("the second turn", func() bool { return strings.Contains(e.said(id), "again") })
	if strings.Count(e.said(id), "Files of the project") != n {
		t.Fatal("it is told of a file twice")
	}
	if got, err := e.svc.ProjectFile(ctx, e.alice, e.p.ID, f.ID); err != nil || string(got.Data) != "# Spec" {
		t.Fatalf("%+v %v", got, err)
	}
	// The same name replaces it.
	if _, err := e.svc.AddProjectFile(ctx, e.alice, e.p.ID, NewFile{Name: "spec.md", Data: []byte("# Two")}); err != nil {
		t.Fatal(err)
	}
	v := e.get(e.alice)
	if len(v.Files) != 1 {
		t.Fatalf("%+v", v.Files)
	}
	if err := e.svc.DeleteProjectFile(ctx, e.alice, e.p.ID, v.Files[0].ID); err != nil || len(e.get(e.alice).Files) != 0 {
		t.Fatal(err)
	}
	for _, bad := range []NewFile{{Name: "x.bin", Data: []byte{0, 1, 2, 3}}, {Name: "x.txt"}} {
		if _, err := e.svc.AddProjectFile(ctx, e.alice, e.p.ID, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", bad.Name, err)
		}
	}
}

func TestSessionJoinsProject(t *testing.T) {
	e := newProject(t, nil)
	ctx := context.Background()
	other, _ := agentSession(t, e.env, e.alice, "myapp", "other")
	if err := e.svc.SetMode(ctx, e.alice, other.ID, "yolo"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetSessionProject(ctx, e.alice, e.p.SessionID, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("the conversation stays: %v", err)
	}
	if err := e.svc.SetSessionProject(ctx, e.alice, other.ID, e.p.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SendMessage(ctx, e.alice, other.ID, Message{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	e.until("its report", func() bool { _, n := e.sent(e.p.SessionID, FromCot); return n == 1 })
	if !strings.Contains(e.said(other.ID), "Use tabs everywhere.") {
		t.Fatal("it did not get the instructions")
	}
	if err := e.svc.SetSessionProject(ctx, e.alice, other.ID, ""); err != nil || len(e.get(e.alice).Threads) != 0 {
		t.Fatal(err)
	}
}

func TestThreadGroups(t *testing.T) {
	e := setup(t)
	pr := func(state string, failed, pending int) json.RawMessage {
		p := &github.PR{Number: 7, State: state}
		p.Checks.Failed, p.Checks.Pending = failed, pending
		raw, _ := json.Marshal(Totals{Git: []RepoChanges{{GitHub: "acme/app", PR: p}}})
		return raw
	}
	for _, c := range []struct {
		s    store.Session
		want string
	}{
		{store.Session{Status: store.SessionWaiting}, GroupNeeds},
		{store.Session{Status: store.SessionRunning, Needs: "x"}, GroupWorking},
		{store.Session{Status: store.SessionIdle, Needs: "x"}, GroupNeeds},
		{store.Session{Status: store.SessionIdle, Failure: "x"}, GroupNeeds},
		{store.Session{Status: store.SessionIdle}, GroupDone},
		{store.Session{Status: store.SessionIdle, Changes: pr("open", 0, 0)}, GroupReview},
		{store.Session{Status: store.SessionIdle, Changes: pr("open", 0, 1)}, GroupWorking},
		{store.Session{Status: store.SessionIdle, Changes: pr("open", 1, 0)}, GroupNeeds},
		{store.Session{Status: store.SessionIdle, Changes: pr("merged", 1, 0)}, GroupDone},
		{store.Session{Status: store.SessionIdle, Changes: pr("open", 0, 0), DoneAt: "now"}, GroupDone},
	} {
		if got := e.svc.threadView(context.Background(), &c.s).Group; got != c.want {
			t.Errorf("%+v is %s, not %s", c.s, got, c.want)
		}
	}
}

func TestProjectLearns(t *testing.T) {
	e := newProject(t, nil)
	e.svc.Defaults.LearnAfter = time.Nanosecond
	ctx := context.Background()
	id := e.start("One", "I prefer what the coordinator says. Do it.")
	e.rest(e.p.SessionID, 1) // the report
	learnNow(t, e.env)
	m, err := e.svc.GetProjectMemory(ctx, e.alice, e.p.ID)
	if err != nil || m.Text != "" || memory(t, e.env, e.alice) != "" {
		t.Fatalf("learned from an agent's words: %+v %v", m, err)
	}
	if err := e.svc.SendMessage(ctx, e.alice, id, Message{Text: "I prefer tests before code. Please fix the build."}); err != nil {
		t.Fatal(err)
	}
	e.rest(id, 2)
	learnNow(t, e.env)
	if m, _ = e.svc.GetProjectMemory(ctx, e.alice, e.p.ID); m.Text != "- Prefers tests before code" || memory(t, e.env, e.alice) != "" {
		t.Fatalf("the project learned %q, the user %q", m.Text, memory(t, e.env, e.alice))
	}
}

// What Cot says by itself waits after the user stopped the conversation.
func TestStoppedProjectWaits(t *testing.T) {
	e := newProject(t, nil)
	ctx := context.Background()
	id := e.start("One", "work")
	e.rest(e.p.SessionID, 1)
	s, _ := e.svc.Store.GetSession(ctx, e.p.SessionID)
	e.svc.projectTurnEnded(ctx, s, true, false)
	if err := e.svc.SendMessage(ctx, e.alice, id, Message{Text: "more"}); err != nil {
		t.Fatal(err)
	}
	e.rest(id, 2)
	e.svc.CheckProjects(ctx)
	time.Sleep(100 * time.Millisecond)
	if _, n := e.sent(e.p.SessionID, FromCot); n != 1 {
		t.Fatal("it went on by itself")
	}
	if err := e.svc.SendMessage(ctx, e.alice, e.p.SessionID, Message{Text: "go on"}); err != nil {
		t.Fatal(err)
	}
	e.until("the report", func() bool { _, n := e.sent(e.p.SessionID, FromCot); return n == 2 })
}

func TestThreadsFollowTheirPullRequests(t *testing.T) {
	f := newFollowEnv(t)
	defer f.svc.Shutdown()
	ctx := context.Background()
	spec, _ := json.Marshal(ProjectSpec{Coordinator: AgentPick{Harness: "echo"}})
	p := &store.Project{ID: "p1", OwnerID: "alice", Name: "Billing", Spec: spec, State: store.ProjectActive}
	if err := f.svc.Store.CreateProject(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetSessionProject(ctx, f.alice, f.id, "p1"); err != nil {
		t.Fatal(err)
	}
	s, _ := f.svc.Store.GetSession(ctx, f.id)
	repos := []RepoChanges{{GitHub: "acme/app", PR: &github.PR{Number: 7, State: "open"}}}
	s.Changes, _ = json.Marshal(Totals{Git: repos}) // the stored ones may still be refreshed
	f.svc.followNew(ctx, s, repos)                  // it is not new: the user may have turned this off
	if f.following() {
		t.Fatal("it follows a pull request that it had")
	}
	s.Changes = nil
	f.svc.followNew(ctx, s, repos)
	if !f.following() {
		t.Fatal("it does not follow its new pull request")
	}
	// Paused, it is left alone.
	f.set("c1", "completed", "failure")
	if err := f.svc.SetProjectState(ctx, f.alice, "p1", store.ProjectPaused); err != nil {
		t.Fatal(err)
	}
	f.check()
	f.settle()
	if f.told() != 0 {
		t.Fatal("a paused project went on")
	}
	if err := f.svc.SetProjectState(ctx, f.alice, "p1", store.ProjectActive); err != nil {
		t.Fatal(err)
	}
	f.check()
	f.settle()
	if m, n := (&projectEnv{env: f.env, t: t}).sent(f.id, FromCot); n != 1 || !strings.Contains(m.Text, "Checks failed") {
		t.Fatalf("told %d times: %+v", n, m)
	}
	f.finish()
	// Merged on GitHub: the project hears it, and the overview shows it.
	f.rememberPR()
	f.mu.Lock()
	f.pr = `,"merged":true,"merged_at":"2026-01-01T00:00:00Z"`
	f.mu.Unlock()
	f.check()
	f.settle()
	us, _ := f.svc.Store.ListProjectUpdates(ctx, "p1")
	if !slices.ContainsFunc(us, func(u *store.ProjectUpdate) bool { return u.Kind == "pr" && strings.Contains(u.Text, "merged") }) {
		t.Fatalf("updates: %+v", us)
	}
}

// A sandbox with an agent from before projects would start a session without
// the project tools, so Cot refuses and the next try gets a new agent.
func TestProjectNeedsNewAgent(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.echoHarness(t)
	t.Cleanup(e.svc.Shutdown)
	e.environment(t, e.alice, "myapp")
	e.fr.AgentVersion = "v0.7.0"
	p, err := e.svc.CreateProject(ctx, e.alice, ProjectReq{Name: "Billing", Goal: "Ship billing",
		Spec: ProjectSpec{Environment: "myapp", Coordinator: AgentPick{Harness: "echo", ModeID: "yolo"}}})
	if err != nil {
		t.Fatal(err)
	}
	var s *store.Session
	for range 500 {
		if s, err = e.svc.Store.GetSession(ctx, p.SessionID); err != nil {
			t.Fatal(err)
		}
		if s.Status == store.SessionEnded {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if s.Status != store.SessionEnded || !strings.Contains(s.Failure, "too old for projects (v0.7.0)") {
		t.Fatalf("started with an old agent: %s %q", s.Status, s.Failure)
	}
	x, err := e.svc.Store.GetSandboxByID(ctx, s.SandboxID)
	if err != nil || x.Status != store.SandboxStopped {
		t.Fatalf("the sandbox keeps its old agent: %+v %v", x, err)
	}
}
