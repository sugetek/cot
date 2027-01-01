package agentd

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/sugetek/cot/internal/proto"
)

func TestAsk(t *testing.T) {
	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	req := proto.AskReq{Text: "hello", StartSessionReq: proto.StartSessionReq{Harness: "echo", Command: []string{exe}, UID: uint32(os.Getuid()),
		Env: map[string]string{"COT_TEST_ECHO": "1"}, MCPServers: []proto.MCPServer{{Name: "x", Type: "stdio", Command: "x"}}}}
	// Echo asks before it writes a file: nobody is there to allow it.
	got, err := mgr.Ask(context.Background(), req)
	if err != nil || !strings.Contains(got, "won't write the file") {
		t.Fatalf("answer: %q %v", got, err)
	}
	if n := len(mgr.List()); n != 0 {
		t.Fatalf("a question is among the sessions: %d", n)
	}
	req.Text = "use up the limit"
	if _, err := mgr.Ask(context.Background(), req); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("a failed turn: %v", err)
	}
	req.Command = []string{"/nonexistent"}
	if _, err := mgr.Ask(context.Background(), req); err == nil {
		t.Fatal("a missing agent")
	}
}
