package service

import (
	"context"
	"strings"
	"testing"

	"github.com/tuanna-hsp/cot/internal/proto"
	"github.com/tuanna-hsp/cot/internal/store"
)

func TestAgentNamesTheSession(t *testing.T) {
	e, _ := workEnv(t)
	ctx := context.Background()
	title := func(id string) string {
		t.Helper()
		s, err := e.svc.GetSession(ctx, e.alice, id)
		if err != nil {
			t.Fatal(err)
		}
		return s.Title
	}

	// Busy sessions count against the user's limit.
	done := func(id string) {
		t.Helper()
		waitStatus(t, e, id, store.SessionWaiting)
		e.allow(t, id)
		waitStatus(t, e, id, store.SessionIdle)
	}

	// The raw prompt that comes first is not taken for a title.
	s := startEcho(t, e, e.alice, "please name this session Fix  the login")
	if s.Title != "please name this session Fix the login" {
		t.Fatalf("before the agent runs: %q", s.Title)
	}
	branch := s.Branch
	eventually(t, "the agent's title", func() bool { return title(s.ID) == "Fix the login" })
	if got, _ := e.svc.GetSession(ctx, e.alice, s.ID); got.Branch != branch {
		t.Fatalf("the branch changed: %q", got.Branch)
	}

	// Only the first one counts.
	e.svc.agentTitle(ctx, s.ID, "Another")
	if got := title(s.ID); got != "Fix the login" {
		t.Fatalf("named twice: %q", got)
	}
	done(s.ID)

	// A user's name stays, also when they chose it before the agent did.
	s = startEcho(t, e, e.alice, "hello there")
	waitEvent(t, e.svc, e.alice, s.ID, 0, proto.KindPermissionReq)
	if err := e.svc.RenameSession(ctx, e.alice, s.ID, "Mine"); err != nil {
		t.Fatal(err)
	}
	e.svc.agentTitle(ctx, s.ID, "Not mine")
	if got := title(s.ID); got != "Mine" {
		t.Fatalf("the user's name was replaced: %q", got)
	}
	done(s.ID)

	// So does a name given at the start, as automations do.
	s, err := e.svc.StartSession(ctx, e.alice, StartSessionReq{Environment: "myapp", Harness: "echo", Title: "Nightly", Prompt: "name this session Other"})
	if err != nil {
		t.Fatal(err)
	}
	waitEvent(t, e.svc, e.alice, s.ID, 0, proto.KindPermissionReq)
	if got := title(s.ID); got != "Nightly" {
		t.Fatalf("the automation's name was replaced: %q", got)
	}
	done(s.ID)

	// A session that starts without a message is named by its first one.
	s = startEcho(t, e, e.alice, "")
	waitStatus(t, e, s.ID, store.SessionIdle)
	if err := e.svc.Prompt(ctx, e.alice, s.ID, "name this session Late"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a late title", func() bool { return title(s.ID) == "Late" })
}

func TestRepeatsPrompt(t *testing.T) {
	long := strings.Repeat("fix the login page ", 20)
	for _, c := range []struct {
		title, prompt string
		want          bool
	}{
		{"fix the login", "fix  the\nlogin", true},
		{"fix the login…", "fix the login page", true},
		{"fix the login...", "fix the login page", true},
		{long[:200], long, true},
		{handoverTag + " You are taking over", "go on", true},
		{"Fix the login", "Fix the login page, it crashes", false}, // a fine title
		{"Login page crash", "fix the login page", false},
	} {
		if got := repeatsPrompt(c.title, c.prompt); got != c.want {
			t.Errorf("%q from %q: %v", c.title, c.prompt, got)
		}
	}
}
