package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/sugetek/cot/internal/acp/echo"
	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/store"
)

// long is a prompt that keeps the echo agent streaming for a few seconds.
func long(first string) string { return first + strings.Repeat(" word", 1500) }

// count is how often a session has an event of kind.
func count(t *testing.T, e *env, id, kind string) (n int) {
	t.Helper()
	evs, err := e.svc.Store.ListSessionEvents(context.Background(), id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range evs {
		if ev.Kind == kind {
			n++
		}
	}
	return n
}

// sentStarts is userTexts with each long prompt cut to its first word.
func sentStarts(t *testing.T, e *env, id string) string {
	t.Helper()
	return strings.ReplaceAll(userTexts(t, e, id), " word", "")
}

func steerEnv(t *testing.T) *env {
	t.Helper()
	e, _ := workEnv(t)
	e.fr.HarnessEnv[echo.SteeringEnv] = "1"
	return e
}

func TestSteeringHoldsDuringAnApprovalAndAtCommands(t *testing.T) {
	e := steerEnv(t)
	ctx := context.Background()
	s := startEcho(t, e, e.alice, long("one"))
	waitStatus(t, e, s.ID, store.SessionWaiting)
	for _, m := range []string{"two", "three", "/compact", "four"} {
		if err := e.svc.Prompt(ctx, e.alice, s.ID, m); err != nil {
			t.Fatal(err)
		}
	}
	if q := waitStatus(t, e, s.ID, store.SessionWaiting).Queue; len(q) != 4 {
		t.Fatalf("queued while an approval is open: %+v", q)
	}
	e.allow(t, s.ID)
	eventually(t, "the command's turn", func() bool { return count(t, e, s.ID, proto.KindTurnCompleted) == 2 })
	e.allow(t, s.ID) // the last one writes a file again
	eventually(t, "all sent", func() bool { return count(t, e, s.ID, proto.KindTurnCompleted) == 3 })
	// Two and three went into the running turn. The command got one of its own,
	// and what followed it waited.
	evs, _ := e.svc.Store.ListSessionEvents(ctx, s.ID, 0, 0)
	var got []string
	for _, ev := range evs {
		var m userMessage
		switch ev.Kind {
		case proto.KindUserMessage:
			_ = json.Unmarshal(ev.Payload, &m)
			got = append(got, strings.Fields(m.Text)[0])
		case proto.KindTurnCompleted:
			got = append(got, "|")
		}
	}
	if order := strings.Join(got, " "); order != "one two three | /compact | four |" {
		t.Fatalf("order: %s", order)
	}
}

func TestSteeringARunningTurn(t *testing.T) {
	e := steerEnv(t)
	ctx := context.Background()
	s, err := e.svc.StartSession(ctx, e.alice, StartSessionReq{Environment: "myapp", Harness: "echo", ModeID: "yolo", Prompt: long("one")})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, s.ID, store.SessionRunning)
	waitEvent(t, e.svc, e.alice, s.ID, 0, proto.KindAgentPlan)
	if err := e.svc.Prompt(ctx, e.alice, s.ID, "two"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, s.ID, store.SessionIdle)
	if got := sentStarts(t, e, s.ID); got != "one,two" || count(t, e, s.ID, proto.KindTurnCompleted) != 1 {
		t.Fatalf("sent %s in %d turns", got, count(t, e, s.ID, proto.KindTurnCompleted))
	}
	evs, _ := e.svc.Store.ListSessionEvents(ctx, s.ID, 0, 0)
	if !slices.ContainsFunc(evs, func(ev *store.SessionEvent) bool {
		return ev.Kind == proto.KindAgentMessage && strings.Contains(string(ev.Payload), "I also got: **two**")
	}) {
		t.Fatal("the agent did not get it")
	}
	// A failed turn is sent again with what was steered into it.
	m, ok := e.svc.lastMessage(ctx, s.ID)
	if !ok || !strings.HasPrefix(m.Text, "one") || !strings.HasSuffix(m.Text, "word\n\ntwo") {
		t.Fatalf("to send again: %q", m.Text[max(0, len(m.Text)-40):])
	}
}

// A message that the agent has can no longer be taken back.
func TestSteeredMessagesCannotBeRemoved(t *testing.T) {
	e, _ := workEnv(t)
	ctx := context.Background()
	s := startEcho(t, e, e.alice, "one")
	waitStatus(t, e, s.ID, store.SessionWaiting)
	if err := e.svc.Prompt(ctx, e.alice, s.ID, "two"); err != nil {
		t.Fatal(err)
	}
	q := waitStatus(t, e, s.ID, store.SessionWaiting).Queue
	e.svc.markSteered(s.ID, q[0].ID)
	if got, _ := e.svc.GetSession(ctx, e.alice, s.ID); !got.Queue[0].Steered {
		t.Fatalf("not marked: %+v", got.Queue)
	}
	for what, err := range map[string]error{
		"send":   e.svc.SendQueued(ctx, e.alice, s.ID, q[0].ID),
		"remove": e.svc.RemoveQueued(ctx, e.alice, s.ID, q[0].ID),
	} {
		if !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// olderAgent answers /steer as a cot-agent from before it does.
type olderAgent struct {
	next  http.RoundTripper
	asked chan struct{}
}

func (o olderAgent) RoundTrip(r *http.Request) (*http.Response, error) {
	if !strings.HasSuffix(r.URL.Path, "/steer") {
		return o.next.RoundTrip(r)
	}
	o.asked <- struct{}{}
	return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("404 page not found\n")), Request: r}, nil
}

func TestSteeringWithAnOlderAgent(t *testing.T) {
	e := steerEnv(t)
	ctx := context.Background()
	s := startEcho(t, e, e.alice, "one")
	waitStatus(t, e, s.ID, store.SessionWaiting)
	x, err := e.svc.Store.GetSandboxByID(ctx, s.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	c := e.svc.agentClient(x.DriverRef)
	asked := make(chan struct{}, 10)
	c.Transport = olderAgent{c.Transport, asked}
	for _, m := range []string{"two", "three"} {
		if err := e.svc.Prompt(ctx, e.alice, s.ID, m); err != nil {
			t.Fatal(err)
		}
	}
	e.allow(t, s.ID)
	// Each is sent at the end of a turn, as before, and nothing is said of it.
	eventually(t, "the second turn", func() bool { return userTexts(t, e, s.ID) == "one,two" })
	e.allow(t, s.ID)
	eventually(t, "the third turn", func() bool { return userTexts(t, e, s.ID) == "one,two,three" })
	if len(asked) != 1 {
		t.Fatalf("asked %d times", len(asked))
	}
}

func TestMessageThreadSteersAWorkingThread(t *testing.T) {
	e := newProject(t, nil)
	e.fr.HarnessEnv[echo.SteeringEnv] = "1"
	m := e.must(e.p.SessionID, "start_thread", map[string]any{"title": "Long", "task": long("work")})
	if !strings.HasPrefix(m, "Started") {
		t.Fatal(m)
	}
	id := e.get(e.alice).Threads[0].ID
	e.until("the thread at work", func() bool { return count(t, e.env, id, proto.KindAgentPlan) > 0 })
	e.must(e.p.SessionID, "message_thread", map[string]any{"thread": id, "message": "Now the tests"})
	if s, _ := e.svc.Store.GetSession(context.Background(), id); s.Status == store.SessionWaiting {
		e.allow(t, id)
	}
	e.until("the correction", func() bool { _, n := e.sent(id, FromCoordinator); return n == 2 })
	e.rest(id, 1)
	if n := count(t, e.env, id, proto.KindTurnCompleted); n != 1 || !strings.Contains(e.said(id), "I also got: **From the project's coordinator:\nNow the tests**") {
		t.Fatalf("%d turns, said %s", n, e.said(id)[max(0, len(e.said(id))-200):])
	}
}
