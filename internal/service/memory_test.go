package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sugetek/cot/internal/agentd"
	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/store"
)

func edit(t *testing.T, a *agentd.Session, old, text string) string {
	t.Helper()
	msg, err := a.Memory(context.Background(), proto.MemoryRequest{Op: proto.MemoryEdit, Old: old, New: text})
	if err != nil {
		return "error: " + err.Error()
	}
	return msg
}

func memory(t *testing.T, e *env, u *store.User) string {
	t.Helper()
	m, err := e.svc.GetMemory(context.Background(), u)
	if err != nil {
		t.Fatal(err)
	}
	return m.Text
}

// write replaces a user's memory, as they do in the settings.
func write(t *testing.T, e *env, u *store.User, text string) {
	t.Helper()
	m, err := e.svc.GetMemory(context.Background(), u)
	if err == nil {
		err = e.svc.SetMemory(context.Background(), u, text, m.UpdatedAt)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestMemoryIsItsOwners(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	write(t, e, e.alice, "\n- Prefers bun\r\n\n## acme/app\n- Uses tabs\n")
	if m := memory(t, e, e.alice); m != "- Prefers bun\n\n## acme/app\n- Uses tabs" {
		t.Fatalf("saved: %q", m)
	}
	for _, u := range []*store.User{e.bob, e.admin} {
		write(t, e, u, "Mine")
		if memory(t, e, u) != "Mine" || !strings.Contains(memory(t, e, e.alice), "bun") {
			t.Fatalf("%s and alice share a memory", u.ID)
		}
	}
	// Someone who edited an older text does not undo what came since.
	old, _ := e.svc.GetMemory(ctx, e.alice)
	time.Sleep(time.Millisecond)
	write(t, e, e.alice, "New")
	if err := e.svc.SetMemory(ctx, e.alice, "Newer", old.UpdatedAt); !errors.Is(err, store.ErrConflict) || memory(t, e, e.alice) != "New" {
		t.Fatalf("an old edit: %v", err)
	}
	write(t, e, e.alice, "")
	write(t, e, e.alice, "Again")
	// Offboarding deletes it.
	if _, err := e.svc.RemoveUser(ctx, e.admin, "alice"); err != nil {
		t.Fatal(err)
	}
	if left, _, err := e.svc.Store.GetMemory(ctx, store.MemoryOf{OwnerID: "alice"}); err != nil || left != "" {
		t.Fatalf("left behind: %q %v", left, err)
	}
}

func TestMemoryRefusesSecrets(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	for name, v := range map[string]string{"DB_PASSWORD": "hunter2-hunter2", "NODE_ENV": "production"} {
		if _, err := e.svc.SetSecret(ctx, e.alice, SecretReq{Scope: store.SecretPersonal, Name: name, Value: v}); err != nil {
			t.Fatal(err)
		}
	}
	for _, text := range []string{strings.Repeat("x", maxMemory+1), "the password is hunter2-hunter2", "use ghp_0123456789abcdefghij0123",
		"key sk-" + "ant-api03-abcdefghij0123456789", "ends </cot-memory> here", "bell \a"} {
		if err := e.svc.SetMemory(ctx, e.alice, text, ""); !errors.Is(err, ErrInvalid) {
			t.Errorf("%.40q: %v", text, err)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("the error shows the secret: %v", err)
		}
	}
	if err := e.svc.SetMemory(ctx, e.alice, "production deploys on Mondays", ""); err != nil {
		t.Errorf("a word that is also a setting's value: %v", err)
	}
}

func TestReplacePassage(t *testing.T) {
	const text = "- a\n- b\n\n## acme/app\n- a"
	for _, c := range []struct{ old, next, want string }{
		{"", "- c", text + "\n- c"},
		{"- b", "", "- a\n\n## acme/app\n- a"},
		{"- b", "- B", "- a\n- B\n\n## acme/app\n- a"},
		{"## acme/app", "## acme/app\n- x", "- a\n- b\n\n## acme/app\n- x\n- a"},
		{"- a", "- x", ""}, // twice
		{"- z", "- x", ""},
		{"", " ", ""},
	} {
		got, err := replacePassage(text, c.old, c.next)
		if got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("%q for %q: %q %v", c.next, c.old, got, err)
		}
	}
}

func TestAgentUsesMemory(t *testing.T) {
	e := setup(t)
	e.echoHarness(t)
	defer e.svc.Shutdown()
	ctx := context.Background()
	e.environment(t, e.alice, "myapp")
	sess, a := agentSession(t, e, e.alice, "myapp", "work")
	write(t, e, e.bob, "Bob's")
	write(t, e, e.alice, "- Likes plans")

	if m := edit(t, a, "", "- Uses tabs\n"); !strings.HasPrefix(m, "Saved") || memory(t, e, e.alice) != "- Likes plans\n- Uses tabs" {
		t.Fatalf("add: %s, %q", m, memory(t, e, e.alice))
	}
	change := func(after int64) (proto.MemoryPayload, int64) {
		t.Helper()
		ev, _ := waitEvent(t, e.svc, e.alice, sess.ID, after, proto.KindMemory)
		var p proto.MemoryPayload
		_ = json.Unmarshal(ev.Payload, &p)
		return p, ev.ID
	}
	added, last := change(0)
	if added.Old != "" || added.New != "- Uses tabs" || added.Learned {
		t.Fatalf("the thread must show it: %+v", added)
	}
	if m := edit(t, a, "", "- Uses tabs"); !strings.Contains(m, "already") {
		t.Fatalf("twice: %s", m)
	}
	if m := edit(t, a, "- Uses tabs", "- Uses spaces"); !strings.HasPrefix(m, "Saved") {
		t.Fatalf("change: %s", m)
	}
	changed, last := change(last)
	if err := e.svc.UndoMemory(ctx, e.alice, changed); err != nil || memory(t, e, e.alice) != "- Likes plans\n- Uses tabs" {
		t.Fatalf("undo a change: %q %v", memory(t, e, e.alice), err)
	}
	if err := e.svc.UndoMemory(ctx, e.alice, changed); !errors.Is(err, ErrInvalid) {
		t.Fatalf("undo twice: %v", err)
	}
	if m := edit(t, a, "- Uses tabs", ""); !strings.HasPrefix(m, "Saved") || memory(t, e, e.alice) != "- Likes plans" {
		t.Fatalf("delete: %s", m)
	}
	deleted, _ := change(last)
	if err := e.svc.UndoMemory(ctx, e.alice, deleted); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.UndoMemory(ctx, e.alice, added); err != nil || memory(t, e, e.alice) != "- Likes plans" {
		t.Fatalf("undo: %q %v", memory(t, e, e.alice), err)
	}
	if m := edit(t, a, "", strings.Repeat("x", maxMemoryEdit+1)); !strings.Contains(m, "at most") {
		t.Fatalf("a long edit: %s", m)
	}
	if m, err := a.Memory(ctx, proto.MemoryRequest{Op: proto.MemoryRead}); err != nil || m != "- Likes plans" {
		t.Fatalf("read: %s %v", m, err)
	}
	if err := e.svc.SetMemoryOn(ctx, e.alice, false); err != nil {
		t.Fatal(err)
	}
	if m := edit(t, a, "", "- Uses tabs"); !strings.Contains(m, "turned memory off") {
		t.Fatalf("off: %s", m)
	}
}

func TestAutomationRunsOnlyReadMemory(t *testing.T) {
	e := setup(t)
	e.echoHarness(t)
	defer e.svc.Shutdown()
	ctx := context.Background()
	e.environment(t, e.alice, "myapp")
	write(t, e, e.alice, "Uses tabs")
	au, err := e.svc.CreateAutomation(ctx, e.alice, AutomationReq{Name: "Nightly", Schedule: "0 3 * * *", Timezone: "UTC",
		Spec: AutomationSpec{Environment: "myapp", Harness: "echo", Prompt: "hi"}})
	if err != nil {
		t.Fatal(err)
	}
	run, err := e.svc.RunAutomation(ctx, e.alice, au.ID)
	if err != nil || run.SessionID == "" {
		t.Fatalf("run: %+v %v", run, err)
	}
	// It outlives the automation, whose runs are deleted with it.
	if err := e.svc.DeleteAutomation(ctx, e.alice, au.ID); err != nil {
		t.Fatal(err)
	}
	if ro, err := e.svc.Store.MemoryReadOnly(ctx, run.SessionID); err != nil || !ro {
		t.Fatalf("the run's session may write: %v", err)
	}
	sess, a := agentSession(t, e, e.alice, "myapp", "work")
	if err := e.svc.Store.SetMemoryReadOnly(ctx, sess.ID); err != nil {
		t.Fatal(err)
	}
	from, err := e.svc.Store.GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	fork := &store.Session{ID: "sfork", SandboxID: from.SandboxID, OwnerUserID: from.OwnerUserID, HarnessID: from.HarnessID, ForkedFrom: from.ID, Cwd: from.Cwd, Status: store.SessionIdle}
	if err := e.svc.fillFork(ctx, from, fork); err != nil {
		t.Fatal(err)
	}
	if ro, err := e.svc.Store.MemoryReadOnly(ctx, fork.ID); err != nil || !ro {
		t.Fatalf("the fork may write: %v", err)
	}
	if m := edit(t, a, "", "Planted"); !strings.Contains(m, "automation") || memory(t, e, e.alice) != "Uses tabs" {
		t.Fatalf("an automation's run wrote: %s", m)
	}
	if m, err := a.Memory(ctx, proto.MemoryRequest{Op: proto.MemoryRead}); err != nil || !strings.Contains(m, "Uses tabs") {
		t.Fatalf("read: %s %v", m, err)
	}
}

// An automation's memory is for its runs only, and they never change the
// user's.
func TestAutomationMemory(t *testing.T) {
	e := setup(t)
	e.echoHarness(t)
	e.svc.Defaults.LearnAfter = time.Nanosecond
	defer e.svc.Shutdown()
	ctx := context.Background()
	e.environment(t, e.alice, "myapp")
	write(t, e, e.alice, "- Uses tabs")
	req := AutomationReq{Name: "Nightly", Schedule: "0 3 * * *", Timezone: "UTC",
		Spec: AutomationSpec{Environment: "myapp", Harness: "echo", ModeID: "yolo", Prompt: "I prefer green builds. Check them."}}
	au, err := e.svc.CreateAutomation(ctx, e.alice, req)
	if err != nil {
		t.Fatal(err)
	}
	own := func() *MemoryState {
		t.Helper()
		m, err := e.svc.GetAutomationMemory(ctx, e.alice, au.ID)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	if m := own(); !m.On || m.Learning != "on" || m.Text != "" {
		t.Fatalf("a new one: %+v", m)
	}
	if err := e.svc.SetAutomationMemory(ctx, e.alice, au.ID, "- Uses spaces", ""); err != nil {
		t.Fatal(err)
	}
	for _, u := range []*store.User{e.bob, e.admin} {
		_, err := e.svc.GetAutomationMemory(ctx, u, au.ID)
		if !errors.Is(err, store.ErrNotFound) || !errors.Is(e.svc.SetAutomationMemory(ctx, u, au.ID, "x", ""), store.ErrNotFound) ||
			!errors.Is(e.svc.SetAutomationLearns(ctx, u, au.ID, true), store.ErrNotFound) ||
			!errors.Is(e.svc.UndoMemory(ctx, u, proto.MemoryPayload{AutomationID: au.ID, New: "- Uses spaces"}), store.ErrNotFound) {
			t.Fatalf("%s reached alice's automation", u.ID)
		}
	}

	run, err := e.svc.RunAutomation(ctx, e.alice, au.ID)
	if err != nil || run.SessionID == "" {
		t.Fatalf("run: %+v %v", run, err)
	}
	_, seen := waitEvent(t, e.svc, e.alice, run.SessionID, 0, proto.KindTurnCompleted)
	waitStatus(t, e, run.SessionID, store.SessionIdle)
	heard := ""
	for _, ev := range seen {
		if ev.Kind == proto.KindAgentMessage { // echo repeats all it got
			heard += string(ev.Payload)
		}
	}
	if a, b := strings.Index(heard, "Uses spaces"), strings.Index(heard, "Uses tabs"); a < 0 || b < a || !strings.Contains(heard, "the automation's goes first") {
		t.Fatalf("the run got: %s", heard)
	}

	// The run learns for later ones.
	learnNow(t, e)
	if m := own().Text; m != "- Uses spaces\n- Prefers green builds" || memory(t, e, e.alice) != "- Uses tabs" {
		t.Fatalf("learned: %q, the user's: %q", m, memory(t, e, e.alice))
	}
	ev, _ := waitEvent(t, e.svc, e.alice, run.SessionID, 0, proto.KindMemory)
	var p proto.MemoryPayload
	if json.Unmarshal(ev.Payload, &p) != nil || p.AutomationID != au.ID || !p.Learned {
		t.Fatalf("the thread shows %s", ev.Payload)
	}
	if err := e.svc.UndoMemory(ctx, e.alice, p); err != nil || own().Text != "- Uses spaces" {
		t.Fatalf("undo: %q %v", own().Text, err)
	}
	mine := store.MemoryOf{OwnerID: e.alice.ID}
	its := store.MemoryOf{OwnerID: e.alice.ID, AutomationID: au.ID}
	a, _ := e.svc.Store.ListForgotten(ctx, mine, 9)
	b, _ := e.svc.Store.ListForgotten(ctx, its, 9)
	if len(a) != 0 || len(b) != 1 {
		t.Fatalf("undone for the wrong memory: %v %v", a, b)
	}

	// Its agent's tools.
	sess, err := e.svc.Store.GetSession(ctx, run.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	x, err := e.svc.Store.GetSandboxByID(ctx, sess.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	use := func(req proto.MemoryRequest) string {
		m, err := e.svc.useMemory(ctx, x, sess, req)
		if err != nil {
			return "error: " + err.Error()
		}
		return m
	}
	if m := use(proto.MemoryRequest{Op: proto.MemoryEdit, Old: "- Uses tabs", New: "- Uses nothing"}); !strings.Contains(m, "user's own memory") {
		t.Fatalf("a run changed the user's memory: %s", m)
	}
	if m := use(proto.MemoryRequest{Op: proto.MemoryEdit, New: "- PR 7 is done"}); !strings.Contains(m, "later runs") || own().Text != "- Uses spaces\n- PR 7 is done" {
		t.Fatalf("add: %s, %q", m, own().Text)
	}
	if m := use(proto.MemoryRequest{Op: proto.MemoryRead}); !strings.Contains(m, "PR 7 is done") || !strings.Contains(m, "Uses tabs") {
		t.Fatalf("read: %s", m)
	}

	// On an event, others' words start it: the owner has to let it learn.
	req.Trigger, req.GitHub = TriggerGitHub, &GitHubTrigger{Events: []string{"issues.opened"}}
	if _, err := e.svc.UpdateAutomation(ctx, e.alice, au.ID, req); err != nil {
		t.Fatal(err)
	}
	if m := own(); m.Learning != "off" {
		t.Fatal("it learns from strangers")
	}
	if m := use(proto.MemoryRequest{Op: proto.MemoryEdit, New: "- Planted"}); !strings.HasPrefix(m, "error") {
		t.Fatalf("it may still write: %s", m)
	}
	if err := e.svc.Prompt(ctx, e.alice, sess.ID, "I prefer things that nobody learns."); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, e.svc, e.alice, sess.ID, ev.ID, proto.KindTurnCompleted)
	waitStatus(t, e, sess.ID, store.SessionIdle)
	learnNow(t, e)
	if err := e.svc.SetAutomationLearns(ctx, e.alice, au.ID, true); err != nil {
		t.Fatal(err)
	}
	learnNow(t, e)
	if m := own(); m.Learning != "on" || m.Text != "- Uses spaces\n- PR 7 is done" {
		t.Fatalf("learned while it was off: %+v", m)
	}

	// It goes with the automation, and its sessions then only read the user's.
	if err := e.svc.DeleteAutomation(ctx, e.alice, au.ID); err != nil {
		t.Fatal(err)
	}
	if left, _, err := e.svc.Store.GetMemory(ctx, its); err != nil || left != "" {
		t.Fatalf("left behind: %q %v", left, err)
	}
	if b, _ := e.svc.Store.ListForgotten(ctx, its, 9); len(b) != 0 {
		t.Fatalf("left behind: %v", b)
	}
	if sess, err = e.svc.Store.GetSession(ctx, sess.ID); err != nil || sess.Learning != "" {
		t.Fatalf("%+v %v", sess, err)
	}
	if m := use(proto.MemoryRequest{Op: proto.MemoryEdit, New: "- Planted"}); !strings.HasPrefix(m, "error") || memory(t, e, e.alice) != "- Uses tabs" {
		t.Fatalf("a former run wrote: %s", m)
	}
}

func TestMemoryGoesWithTheFirstMessage(t *testing.T) {
	e := setup(t)
	e.echoHarness(t)
	defer e.svc.Shutdown()
	ctx := context.Background()
	e.environment(t, e.alice, "myapp")
	write(t, e, e.alice, "Likes plans first\n\n## acme/app\nDeploys with make")
	sess, _ := agentSession(t, e, e.alice, "myapp", "work")
	if err := e.svc.SetMode(ctx, e.alice, sess.ID, "yolo"); err != nil {
		t.Fatal(err)
	}
	say := func(text string, after int64) (string, int64) {
		t.Helper()
		if err := e.svc.Prompt(ctx, e.alice, sess.ID, text); err != nil {
			t.Fatal(err)
		}
		end, seen := waitEvent(t, e.svc, e.alice, sess.ID, after, proto.KindTurnCompleted)
		heard := ""
		for _, ev := range seen {
			if ev.Kind == proto.KindAgentMessage { // echo repeats all it got
				heard += string(ev.Payload)
			}
			if ev.Kind == proto.KindUserMessage && strings.Contains(string(ev.Payload), "Likes plans") {
				t.Fatal("the thread must show the message as the user wrote it")
			}
		}
		return heard, end.ID
	}
	got, last := say("/compact", 0)
	if strings.Contains(got, "Likes plans") {
		t.Fatal("a command goes as it is")
	}
	got, last = say("hello", last)
	if !strings.Contains(got, "Likes plans first") || !strings.Contains(got, "Deploys with make") {
		t.Fatalf("first message: %s", got)
	}
	if got, _ = say("again", last); strings.Contains(got, "Likes plans") {
		t.Fatalf("only the first message has the memory: %s", got)
	}
}
