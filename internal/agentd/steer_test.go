package agentd

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sugetek/cot/internal/acp"
	"github.com/sugetek/cot/internal/proto"
)

// steerAgent keeps each turn open until it is steered "finish" or cancelled.
// COT_TEST_STEER_AGENT says whether it advertises steering and has the method.
// Before a turn waits it writes the prompt's text, so a test knows it runs.
func steerAgent() {
	kind := os.Getenv("COT_TEST_STEER_AGENT")
	end := make(chan string, 1)
	var conn *acp.Conn
	ready := make(chan struct{})
	say := func(text string) {
		_ = conn.Notify("session/update", map[string]any{"sessionId": "s", "update": map[string]any{
			"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": text}}})
	}
	conn = acp.NewConn(os.Stdin, os.Stdout, func(_ context.Context, method string, params json.RawMessage) (any, error) {
		<-ready
		var p struct {
			Prompt []struct {
				Text string `json:"text"`
			} `json:"prompt"`
			Meta struct {
				Steering struct {
					IdleBehavior string `json:"idleBehavior"`
				} `json:"steering"`
			} `json:"_meta"`
		}
		_ = json.Unmarshal(params, &p)
		text := ""
		if len(p.Prompt) > 0 {
			text = p.Prompt[0].Text
		}
		switch method {
		case "initialize":
			res := map[string]any{"protocolVersion": acp.ProtocolVersion}
			if kind != "none" {
				res["_meta"] = map[string]any{"steering": map[string]bool{"supported": true}}
			}
			return res, nil
		case "session/new":
			return map[string]any{"sessionId": "s"}, nil
		case "session/prompt":
			say("working ")
			if text != "quiet" {
				_ = conn.Notify("session/update", map[string]any{"sessionId": "s", "update": map[string]any{"sessionUpdate": "plan", "entries": []any{}}})
			}
			stop := <-end
			if stop == "reply" {
				time.Sleep(100 * time.Millisecond) // after the answer to the steer
				_ = conn.Notify("session/update", map[string]any{"sessionId": "s", "update": map[string]any{
					"sessionUpdate": "agent_message_chunk", "messageId": "b", "content": map[string]string{"type": "text", "text": "answer"}}})
				stop = "end_turn"
			}
			return map[string]any{"stopReason": stop}, nil
		case "session/cancel":
			end <- "cancelled"
			return nil, nil
		case steeringMethod:
			if kind == "missing" {
				break
			}
			if p.Meta.Steering.IdleBehavior != "promptRequired" {
				return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "the agent would start a turn of its own"}
			}
			switch text {
			case "too late":
				return map[string]any{"outcome": "promptRequired"}, nil
			case "reply":
				defer func() { end <- "reply" }()
			case "finish":
				defer func() { end <- "end_turn" }()
			}
			return map[string]any{"outcome": "injected"}, nil
		}
		return nil, &acp.Error{Code: acp.CodeMethodNotFound, Message: method}
	})
	close(ready)
	<-conn.Done()
	os.Exit(0)
}

type steerTest struct {
	client
	t   *testing.T
	mgr *Manager
}

func newSteerTest(t *testing.T, kind string) steerTest {
	t.Helper()
	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.StopAll)
	ts := httptest.NewServer((&Server{Manager: mgr, Token: token}).Handler())
	t.Cleanup(ts.Close)
	c := steerTest{client{t, ts.URL}, t, mgr}
	exe, _ := os.Executable()
	c.do("POST", "/v1/sessions", proto.StartSessionReq{ID: "s1", Harness: "x", Command: []string{exe}, Cwd: t.TempDir(),
		UID: uint32(os.Getuid()), Env: map[string]string{"COT_TEST_STEER_AGENT": kind}}, 201)
	c.until(proto.KindSessionStarted)
	return c
}

func (c steerTest) until(kind string) []proto.Event {
	return stream(c.t, c.url, "s1", 0, func(e proto.Event) bool { return e.Kind == kind })
}

func (c steerTest) steer(id, text string) string {
	c.t.Helper()
	var res proto.SteerRes
	_ = json.Unmarshal(c.do("POST", "/v1/sessions/s1/steer", proto.SteerReq{ID: id, PromptReq: proto.PromptReq{Text: text}}, 200), &res)
	return res.Outcome
}

// waitSaid waits until the agent has said words that are only streamed: not in
// the history yet.
func (c steerTest) waitSaid() {
	c.t.Helper()
	sess, err := c.mgr.Get("s1")
	if err != nil {
		c.t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		sess.mu.Lock()
		said := sess.msgBuf.Len() > 0
		sess.mu.Unlock()
		if said {
			return
		}
		if time.Now().After(end) {
			c.t.Fatal("the agent said nothing")
		}
	}
}

// history is the durable events, with what they say.
func history(evs []proto.Event) string {
	var out []string
	for _, e := range evs {
		var p struct{ Text, ID string }
		_ = json.Unmarshal(e.Payload, &p)
		switch e.Kind {
		case proto.KindAgentMessage:
			out = append(out, "said "+strings.TrimSpace(p.Text))
		case proto.KindMessageSteered:
			out = append(out, "steered "+p.ID)
		case proto.KindTurnCompleted:
			out = append(out, "done")
		}
	}
	return strings.Join(out, ", ")
}

func TestSteer(t *testing.T) {
	c := newSteerTest(t, "yes")
	if got := c.steer("q0", "nothing runs"); got != proto.SteerLater {
		t.Fatalf("while idle: %s", got)
	}
	c.do("POST", "/v1/sessions/s1/prompt", proto.PromptReq{Text: "go"}, 204)
	c.until(proto.KindAgentPlan) // the turn runs, and what it said is stored
	if got := c.steer("q1", "too late"); got != proto.SteerLater {
		t.Fatalf("promptRequired: %s", got)
	}
	for range 2 { // a repeat, as after a lost answer
		if got := c.steer("q2", "also this"); got != proto.SteerInjected {
			t.Fatalf("steer: %s", got)
		}
	}
	c.steer("q3", "finish")
	want := "said working, steered q2, steered q3, done"
	if got := history(c.until(proto.KindTurnCompleted)); got != want {
		t.Fatalf("history: %s", got)
	}
}

func TestSteeredMessageFollowsWhatTheAgentWasSaying(t *testing.T) {
	c := newSteerTest(t, "yes")
	c.do("POST", "/v1/sessions/s1/prompt", proto.PromptReq{Text: "quiet"}, 204)
	c.waitSaid()
	c.steer("q1", "finish")
	if got := history(c.until(proto.KindTurnCompleted)); got != "said working, steered q1, done" {
		t.Fatalf("history: %s", got)
	}
}

func TestSteeredMessageComesBeforeTheReplyToIt(t *testing.T) {
	c := newSteerTest(t, "yes")
	c.do("POST", "/v1/sessions/s1/prompt", proto.PromptReq{Text: "quiet"}, 204)
	c.waitSaid()
	c.steer("q1", "reply")
	if got := history(c.until(proto.KindTurnCompleted)); got != "said working, steered q1, said answer, done" {
		t.Fatalf("history: %s", got)
	}
}

func TestSteerWaits(t *testing.T) {
	// A command is a turn of its own.
	c := newSteerTest(t, "yes")
	c.do("POST", "/v1/sessions/s1/prompt", proto.PromptReq{Text: "/compact"}, 204)
	c.until(proto.KindAgentPlan)
	if got := c.steer("q1", "also"); got != proto.SteerLater {
		t.Fatalf("into a command: %s", got)
	}
	// A cancelled turn gets nothing either.
	c.do("POST", "/v1/sessions/s1/cancel", nil, 204)
	evs := c.until(proto.KindTurnCompleted)
	if got := c.steer("q2", "also"); got != proto.SteerLater || slices.ContainsFunc(evs, func(e proto.Event) bool { return e.Kind == proto.KindMessageSteered }) {
		t.Fatalf("after a cancel: %s", got)
	}
}

func TestSteerUnsupported(t *testing.T) {
	for _, kind := range []string{"none", "missing"} {
		c := newSteerTest(t, kind)
		c.do("POST", "/v1/sessions/s1/prompt", proto.PromptReq{Text: "go"}, 204)
		c.until(proto.KindAgentPlan)
		if got := c.steer("q1", "also"); got != proto.SteerUnsupported {
			t.Errorf("%s: %s", kind, got)
		}
	}
}
