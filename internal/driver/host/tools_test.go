package host

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sugetek/cot/internal/acp/echo"
	"github.com/sugetek/cot/internal/agentd"
	"github.com/sugetek/cot/internal/proto"
)

// The test binary stands in for both programs of a local session: the Echo
// agent, and `cotd mcp`.
func TestMain(m *testing.M) {
	var err error
	switch {
	case len(os.Args) > 1 && os.Args[1] == "mcp":
		err = agentd.ServeMCP(os.Stdin, os.Stdout, "test", os.Getenv)
	case os.Getenv("COT_TEST_ECHO") == "1":
		err = echo.Serve(os.Stdin, os.Stdout, time.Millisecond)
	default:
		os.Exit(m.Run())
	}
	if err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

// agentAPI calls an instance's agent runtime as cotd does.
func agentAPI(r *Runner, ref string) *http.Client {
	return &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return r.DialAgent(ctx, ref) }}}
}

func send(t *testing.T, c *http.Client, method, url, token string, body any) (int, string) {
	t.Helper()
	b, _ := json.Marshal(body)
	req, err := http.NewRequest(method, url, strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(out)
}

// events follows a session until an event of kind, and returns what it read.
func events(t *testing.T, c *http.Client, token, kind string) []proto.Event {
	t.Helper()
	req, _ := http.NewRequest("GET", "http://agent/v1/sessions/s1/events", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out []proto.Event
	for d := json.NewDecoder(res.Body); ; {
		var e proto.Event
		if err := d.Decode(&e); err != nil {
			t.Fatalf("no %s: %v; got %+v", kind, err, out)
		}
		out = append(out, e)
		if e.Kind == kind {
			return out
		}
	}
}

func TestToolsOverLoopback(t *testing.T) {
	r, folder := newRunner(t)
	r.AgentBinary, _ = os.Executable()
	defer r.Stop(context.Background(), "dir-1")
	c := agentAPI(r, "dir-1")

	code, body := send(t, c, "POST", "http://agent/v1/sessions", "tok", proto.StartSessionReq{
		ID: "s1", Harness: "echo", Command: []string{agentInSandbox}, Cwd: folder,
		Env: map[string]string{"COT_TEST_ECHO": "1"}, Follow: true,
	})
	if code != http.StatusCreated {
		t.Fatalf("start: %d %s", code, body)
	}
	events(t, c, "tok", proto.KindSessionStarted)
	// The harness is idle right after it says that it started.
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		code, body = send(t, c, "POST", "http://agent/v1/sessions/s1/prompt", "tok", proto.PromptReq{Text: `call follow_pull_request {"number":7}`})
		if code == http.StatusNoContent {
			break
		}
		if code != http.StatusConflict || time.Now().After(end) {
			t.Fatalf("prompt: %d %s", code, body)
		}
	}

	// The agent's MCP server reaches Cot, and gets the answer.
	evs := events(t, c, "tok", proto.KindFollowRequest)
	var req proto.FollowRequest
	if err := json.Unmarshal(evs[len(evs)-1].Payload, &req); err != nil || !req.On || req.Number != 7 {
		t.Fatalf("request: %+v %v", req, err)
	}
	code, body = send(t, c, "POST", "http://agent/v1/sessions/s1/answer", "tok", proto.ToolAnswer{RequestID: req.RequestID, Message: "following it"})
	if code != http.StatusNoContent {
		t.Fatalf("answer: %d %s", code, body)
	}
	var said strings.Builder
	for _, e := range events(t, c, "tok", proto.KindTurnCompleted) {
		said.Write(e.Payload)
	}
	if !strings.Contains(said.String(), "following it") {
		t.Errorf("the agent did not hear the answer: %s", said.String())
	}

	// The socket is on loopback, serves only the tools, and wants the token of
	// a session: not even the one of the agent's API.
	r.mu.Lock()
	addr := r.open["dir-1"].mgr.ToolAddr
	r.mu.Unlock()
	if !strings.HasPrefix(addr, "127.0.0.1:") {
		t.Fatalf("listens on %s", addr)
	}
	direct := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	for _, path := range []string{"/healthz", "/v1/sessions", "/v1/sessions/s1", "/v1/exec"} {
		if code, _ := send(t, direct, "GET", "http://"+addr+path, "tok", nil); code != http.StatusNotFound {
			t.Errorf("GET %s: %d", path, code)
		}
	}
	for _, tok := range []string{"", "tok", "wrong"} {
		if code, _ := send(t, direct, "POST", "http://"+addr+"/v1/tool/follow", tok, proto.FollowRequest{On: true}); code != http.StatusUnauthorized {
			t.Errorf("token %q: %d", tok, code)
		}
	}

	if err := r.Stop(context.Background(), "dir-1"); err != nil {
		t.Fatal(err)
	}
	if conn, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		conn.Close()
		t.Error("still listens after stop")
	}
}
