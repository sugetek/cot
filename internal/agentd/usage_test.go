package agentd

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sugetek/cot/internal/acp"
	"github.com/sugetek/cot/internal/proto"
)

const usageText = "### Session\n- Context: 0 / 1048576 tokens (0%%)\n- Total tokens: 0\n\n### Quota\n- **Gemini Models**\n  - Weekly Limit Remaining: 80%% (resets 2027-01-09 22:36 UTC)\n  - Five Hour Limit Remaining: %d%% (resets 2027-01-02 05:10 UTC)\n- **Claude and GPT models**\n  - Weekly Limit Remaining: 100%%\n"

// usageAgent answers as Antigravity does: /usage by itself, slowly here, and a
// prompt that arrives meanwhile fails the test.
func usageAgent() {
	var conn *acp.Conn
	ready, busy, left := make(chan struct{}), make(chan struct{}, 1), 100
	say := func(u map[string]any) {
		_ = conn.Notify("session/update", map[string]any{"sessionId": "s", "update": u})
	}
	conn = acp.NewConn(os.Stdin, os.Stdout, func(_ context.Context, method string, params json.RawMessage) (any, error) {
		<-ready
		switch method {
		case "initialize":
			return map[string]any{"protocolVersion": acp.ProtocolVersion}, nil
		case "session/new":
			go say(map[string]any{"sessionUpdate": "available_commands_update", "availableCommands": []map[string]string{{"name": "usage"}}})
			return map[string]any{"sessionId": "s"}, nil
		case "session/prompt":
			select {
			case busy <- struct{}{}:
				defer func() { <-busy }()
			default:
				return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "two prompts at once"}
			}
			text := "Hello."
			if strings.Contains(string(params), `"/usage"`) {
				time.Sleep(300 * time.Millisecond)
				text = fmt.Sprintf(usageText, left)
			} else if strings.Contains(string(params), "fail") {
				left = 0
				return nil, &acp.Error{Code: -32603, Message: "Individual quota reached"}
			}
			say(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": text}})
			return map[string]any{"stopReason": "end_turn"}, nil
		}
		return map[string]any{}, nil
	})
	close(ready)
	<-conn.Done()
	os.Exit(0)
}

func TestUsageCommandReportsLimits(t *testing.T) {
	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer((&Server{Manager: mgr, Token: token}).Handler())
	defer ts.Close()
	c := client{t, ts.URL}
	exe, _ := os.Executable()
	c.do("POST", "/v1/sessions", proto.StartSessionReq{
		ID: "a", Harness: "antigravity", Command: []string{exe}, Cwd: t.TempDir(), UID: uint32(os.Getuid()),
		Env: map[string]string{"COT_TEST_USAGE_AGENT": "1"},
	}, 201)
	var last int64
	until := func(kind string) proto.Event {
		t.Helper()
		evs := stream(t, ts.URL, "a", last, func(e proto.Event) bool { return e.Kind == kind })
		for _, e := range evs {
			if strings.Contains(string(e.Payload), "### Quota") {
				t.Fatalf("the report shows in the conversation: %s %s", e.Kind, e.Payload)
			}
		}
		ev := evs[len(evs)-1]
		last = ev.Seq
		return ev
	}
	prompt := func(text string) { c.do("POST", "/v1/sessions/a/prompt", proto.PromptReq{Text: text}, 204) }

	// A message and a stop during the reading: neither reaches the agent early.
	until(proto.KindCommandsUpdated)
	time.Sleep(100 * time.Millisecond)
	prompt("stop me")
	c.do("POST", "/v1/sessions/a/cancel", nil, 204)
	if ev := until(proto.KindQuota); !strings.Contains(string(ev.Payload), `"gemini_models_weekly"`) {
		t.Fatalf("limits: %s", ev.Payload)
	}
	if ev := until(proto.KindTurnCompleted); !strings.Contains(string(ev.Payload), "cancelled") {
		t.Fatalf("the stopped turn: %s", ev.Payload)
	}
	prompt("hello")
	until(proto.KindTurnCompleted)
	// After a failure it asks at once, and the next message waits for it.
	prompt("fail")
	if ev := until(proto.KindTurnFailed); !strings.Contains(string(ev.Payload), "Individual quota") {
		t.Fatalf("the failed turn: %s", ev.Payload)
	}
	prompt("hello")
	if ev := until(proto.KindQuota); !strings.Contains(string(ev.Payload), `"exhausted"`) {
		t.Fatalf("limits after the failure: %s", ev.Payload)
	}
	until(proto.KindTurnCompleted)
}

func TestUsagePools(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skip(err)
	}
	got, _ := json.Marshal(usagePools(fmt.Sprintf(usageText, 0), tokyo))
	want := `[{"poolId":"gemini_models","label":"Gemini Models","state":"exhausted","meters":[` +
		`{"meterId":"gemini_models_weekly","label":"Gemini weekly limit","usedPercent":20,"window":"P7D","resetsAt":"2027-01-09T22:36:00Z","status":"ok"},` +
		`{"meterId":"gemini_models_5_hour","label":"Gemini 5-hour limit","usedPercent":100,"window":"PT5H","resetsAt":"2027-01-02T05:10:00Z","status":"exceeded"}]},` +
		`{"poolId":"claude_and_gpt_models","label":"Claude and GPT models","state":"available","meters":[` +
		`{"meterId":"claude_and_gpt_models_weekly","label":"Claude and GPT weekly limit","usedPercent":0,"window":"P7D","status":"ok"}]}]`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	for v, want := range map[string]string{
		"2027-01-09 22:36 JST": "2027-01-09T13:36:00Z",
		"2027-01-09 22:36 CST": "", // China or Chicago
		"soon":                 "",
	} {
		if got := usageReset(v, tokyo); got != want {
			t.Errorf("%s: %q, want %q", v, got, want)
		}
	}
	// What agy 1.6.2 says with an API key, and a limit that is not a percentage.
	for _, text := range []string{
		"### Session\n- Total tokens: 0\n\n### Quota\n- Account quota is not available with a Gemini API key; see https://aistudio.google.com/usage for the key's usage.",
		"### Quota\n- **Gemini Models**\n  - Weekly Limit: Quota info unavailable",
	} {
		if p := usagePools(text, tokyo); len(p) != 0 {
			t.Errorf("limits from %q: %v", text, p)
		}
	}
}
