package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/sugetek/cot/internal/agentd"
	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/store"
)

func remember(t *testing.T, a *agentd.Session, text, about, id string) string {
	t.Helper()
	msg, err := a.Memory(context.Background(), proto.MemoryRequest{Op: proto.MemorySave, Text: text, About: about, ID: id})
	if err != nil {
		return "error: " + err.Error()
	}
	return msg
}

func notes(t *testing.T, e *env, u *store.User) []*store.Memory {
	t.Helper()
	m, err := e.svc.GetMemory(context.Background(), u)
	if err != nil {
		t.Fatal(err)
	}
	return m.Notes
}

func TestMemoryIsItsOwners(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	m, err := e.svc.AddMemory(ctx, e.alice, MemoryReq{Text: " Prefers\n bun ", Project: ""})
	if err != nil || m.Text != "Prefers bun" {
		t.Fatalf("add: %+v %v", m, err)
	}
	if again, err := e.svc.AddMemory(ctx, e.alice, MemoryReq{Text: "prefers bun"}); err != nil || again.ID != m.ID {
		t.Fatalf("the same note twice: %+v %v", again, err)
	}
	for _, u := range []*store.User{e.bob, e.admin} {
		if len(notes(t, e, u)) != 0 {
			t.Fatalf("%s sees alice's notes", u.ID)
		}
		if _, err := e.svc.UpdateMemory(ctx, u, m.ID, MemoryReq{Text: "x"}); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("%s changed alice's note: %v", u.ID, err)
		}
		if err := e.svc.DeleteMemory(ctx, u, m.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("%s deleted alice's note: %v", u.ID, err)
		}
	}
	if _, err := e.svc.UpdateMemory(ctx, e.alice, m.ID, MemoryReq{Text: "Prefers pnpm", Project: "acme/app"}); err != nil {
		t.Fatal(err)
	}
	if n := notes(t, e, e.alice); len(n) != 1 || n[0].Text != "Prefers pnpm" || n[0].Project != "acme/app" {
		t.Fatalf("notes: %+v", n)
	}
	// Offboarding deletes them.
	if _, err := e.svc.RemoveUser(ctx, e.admin, "alice"); err != nil {
		t.Fatal(err)
	}
	if left, _ := e.svc.Store.ListUserMemories(ctx, "alice"); len(left) != 0 {
		t.Fatalf("left behind: %+v", left)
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
	for _, text := range []string{"", strings.Repeat("x", maxMemoryText+1), "the password is hunter2-hunter2", "use ghp_0123456789abcdefghij0123",
		"key sk-" + "ant-api03-abcdefghij0123456789", "ends </cot-memory> here"} {
		if _, err := e.svc.AddMemory(ctx, e.alice, MemoryReq{Text: text}); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", text, err)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("the error shows the secret: %v", err)
		}
	}
	if _, err := e.svc.AddMemory(ctx, e.alice, MemoryReq{Text: "production deploys on Mondays"}); err != nil {
		t.Errorf("a word that is also a setting's value: %v", err)
	}
}

func TestAgentUsesMemory(t *testing.T) {
	e := setup(t)
	e.echoHarness(t)
	defer e.svc.Shutdown()
	ctx := context.Background()
	e.environment(t, e.alice, "myapp")
	sess, a := agentSession(t, e, e.alice, "myapp", "work")

	if m := remember(t, a, "Uses tabs", "project", ""); !strings.Contains(m, "no repository") {
		t.Fatalf("a project note without a project: %s", m)
	}
	if m := remember(t, a, "Uses tabs", "user", ""); !strings.HasPrefix(m, "Noted as m") {
		t.Fatalf("remember: %s", m)
	}
	ev, _ := waitEvent(t, e.svc, e.alice, sess.ID, 0, proto.KindMemory)
	var p proto.MemoryPayload
	_ = json.Unmarshal(ev.Payload, &p)
	if p.Action != "saved" || p.Text != "Uses tabs" {
		t.Fatalf("the thread must show it: %+v", p)
	}
	if n := notes(t, e, e.alice); len(n) != 1 || n[0].SessionID != sess.ID || n[0].ID != p.ID {
		t.Fatalf("notes: %+v", n)
	}
	if m := remember(t, a, "Uses spaces", "user", p.ID); !strings.HasPrefix(m, "Changed") {
		t.Fatalf("change: %s", m)
	}
	ev, _ = waitEvent(t, e.svc, e.alice, sess.ID, ev.ID, proto.KindMemory)
	_ = json.Unmarshal(ev.Payload, &p)
	if p.Action != "changed" || p.Before != "Uses tabs" {
		t.Fatalf("change: %+v", p)
	}
	if m, err := a.Memory(ctx, proto.MemoryRequest{Op: proto.MemorySearch, Text: "spaces"}); err != nil || !strings.Contains(m, "Uses spaces") {
		t.Fatalf("search: %s %v", m, err)
	}
	// Nobody else's notes are in reach.
	other, err := e.svc.AddMemory(ctx, e.bob, MemoryReq{Text: "Bob's spaces"})
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := a.Memory(ctx, proto.MemoryRequest{Op: proto.MemorySearch, Text: "bob"}); strings.Contains(m, "Bob's") {
		t.Fatalf("search found bob's: %s", m)
	}
	if _, err := a.Memory(ctx, proto.MemoryRequest{Op: proto.MemoryForget, ID: other.ID}); err == nil || len(notes(t, e, e.bob)) != 1 {
		t.Fatalf("forgot bob's note: %v", err)
	}
	if _, err := a.Memory(ctx, proto.MemoryRequest{Op: proto.MemoryForget, ID: p.ID}); err != nil || len(notes(t, e, e.alice)) != 0 {
		t.Fatalf("forget: %v", err)
	}
	if err := e.svc.SetMemoryOn(ctx, e.alice, false); err != nil {
		t.Fatal(err)
	}
	if m := remember(t, a, "Uses tabs", "user", ""); !strings.Contains(m, "turned memory off") {
		t.Fatalf("off: %s", m)
	}
}

func TestAutomationRunsOnlyReadMemory(t *testing.T) {
	e := setup(t)
	e.echoHarness(t)
	defer e.svc.Shutdown()
	ctx := context.Background()
	e.environment(t, e.alice, "myapp")
	if _, err := e.svc.AddMemory(ctx, e.alice, MemoryReq{Text: "Uses tabs"}); err != nil {
		t.Fatal(err)
	}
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
	if m := remember(t, a, "Planted", "user", ""); !strings.Contains(m, "automation") || len(notes(t, e, e.alice)) != 1 {
		t.Fatalf("an automation's run wrote: %s", m)
	}
	if m, err := a.Memory(ctx, proto.MemoryRequest{Op: proto.MemorySearch}); err != nil || !strings.Contains(m, "Uses tabs") {
		t.Fatalf("search: %s %v", m, err)
	}
}

func TestMemoryGoesWithTheFirstMessage(t *testing.T) {
	e := setup(t)
	e.echoHarness(t)
	defer e.svc.Shutdown()
	ctx := context.Background()
	e.environment(t, e.alice, "myapp")
	for _, r := range []MemoryReq{{Text: "Likes plans first"}, {Text: "Deploys with make", Project: "Acme/App"}, {Text: "Elsewhere", Project: "acme/other"}} {
		if _, err := e.svc.AddMemory(ctx, e.alice, r); err != nil {
			t.Fatal(err)
		}
	}
	sess, _ := agentSession(t, e, e.alice, "myapp", "work")
	if err := e.svc.Store.PutSessionRepo(ctx, sess.ID, store.SessionRepo{Path: "/home/dev/app", URL: "https://github.com/acme/app", Picked: true, Ready: true}); err != nil {
		t.Fatal(err)
	}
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
	if !strings.Contains(got, "Likes plans first") || !strings.Contains(got, "Deploys with make") || strings.Contains(got, "Elsewhere") || !strings.Contains(got, "1 more") {
		t.Fatalf("first message: %s", got)
	}
	if got, _ = say("again", last); strings.Contains(got, "Likes plans") {
		t.Fatalf("only the first message has the notes: %s", got)
	}
}
