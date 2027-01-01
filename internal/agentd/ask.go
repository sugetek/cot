package agentd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/sugetek/cot/internal/proto"
)

// askWait is how long a question may take, start included.
const askWait = 3 * time.Minute

// Ask asks a harness one question in a throwaway conversation: an own process
// in an empty folder, without MCP servers, that is refused what it asks for.
// It is not among the sessions.
func (m *Manager) Ask(ctx context.Context, req proto.AskReq) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, askWait)
	defer cancel()
	dir, err := os.MkdirTemp("", "cot-ask-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	start := req.StartSessionReq
	if m.Prepare != nil {
		m.Prepare(&start) // may change the user
	}
	if int(start.UID) != os.Getuid() {
		if err := os.Chown(dir, int(start.UID), -1); err != nil {
			return "", err
		}
	}
	start.Cwd, start.AdditionalDirs, start.MCPServers, start.ProviderSessionID = dir, nil, nil, ""
	s := (&Manager{}).newSession("ask", start.Harness)
	s.refuse = true
	if err := s.start(start); err != nil {
		return "", err
	}
	defer s.Stop()
	if err := s.await(ctx, proto.KindSessionStarted); err != nil {
		return "", err
	}
	// The harness is idle right after it says that it started.
	for err = ErrBusy; err != nil; {
		if err = s.Prompt(proto.PromptReq{Text: req.Text}); errors.Is(err, ErrEnded) || ctx.Err() != nil {
			return "", err
		} else if err != nil {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if err := s.await(ctx, proto.KindTurnCompleted); err != nil {
		return "", err
	}
	var b strings.Builder
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ev := range s.outbox {
		if ev.Kind == proto.KindAgentMessage {
			b.WriteString(textOf(ev) + "\n")
		}
	}
	return strings.TrimSpace(b.String()), nil
}

// await waits for an event of a session that nobody acknowledges, or for its
// failure.
func (s *Session) await(ctx context.Context, kind string) error {
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	said := ""
	for seen := 0; ; {
		s.mu.Lock()
		evs := s.outbox[seen:]
		s.mu.Unlock()
		seen += len(evs)
		for _, ev := range evs {
			switch ev.Kind {
			case kind:
				return nil
			case proto.KindSystemNotice:
				said = textOf(ev)
			case proto.KindTurnFailed, proto.KindSessionEnded:
				return fmt.Errorf("the agent failed: %s %s", said, ev.Payload)
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the agent did not answer in time: %w", ctx.Err())
		case <-t.C:
		}
	}
}

func textOf(ev proto.Event) string {
	var p proto.TextPayload
	_ = json.Unmarshal(ev.Payload, &p)
	return p.Text
}
