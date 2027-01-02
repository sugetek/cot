// Package echo is a tiny ACP agent used to test Cot end to end without an
// AI subscription. Each prompt produces a short thought, a plan, a file-edit
// tool call that asks for permission (skipped in "yolo" mode), a diff, an
// optional shell command (prompts containing "run"), and a streamed reply.
//
// Run it with `cot-agent acp-echo`; it speaks ACP on stdin/stdout.
package echo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/sugetek/cot/internal/acp"
)

type session struct {
	cwd    string
	mode   string
	turn   int
	model  string
	effort string
	used   int
	tools  *toolServer // cot's own MCP server
	cancel context.CancelFunc
	// For steering: whether a turn takes messages, and what it was given.
	busy    bool
	steered []string
}

type agent struct {
	conn     *acp.Conn
	mu       sync.Mutex
	sessions map[string]*session
	prompts  int // across sessions, for the pretend plan limit
	// Delay between streamed chunks.
	Delay time.Duration
}

// SteeringEnv set to "1" makes the echo agent take messages mid-turn, as
// Claude Code does. Without it, it is an agent that cannot.
const SteeringEnv = "COT_ECHO_STEERING"

// Serve runs the echo agent until in closes.
func Serve(in io.Reader, out io.Writer, delay time.Duration) error {
	a := &agent{sessions: map[string]*session{}, Delay: delay}
	ready := make(chan struct{}) // a request may arrive before a.conn is set
	a.conn = acp.NewConn(in, out, func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		<-ready
		return a.handle(ctx, method, params)
	})
	close(ready)
	return a.conn.Err()
}

var modes = map[string]any{
	"currentModeId": "ask",
	"availableModes": []map[string]string{
		{"id": "ask", "name": "Ask before edits", "description": "Request permission for file edits and commands"},
		{"id": "yolo", "name": "Autonomous", "description": "Never ask"},
	},
}

func (a *agent) handle(ctx context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case "initialize":
		res := map[string]any{
			"protocolVersion":   acp.ProtocolVersion,
			"agentCapabilities": map[string]any{"loadSession": false, "promptCapabilities": map[string]bool{"image": true}, "sessionCapabilities": map[string]any{"additionalDirectories": map[string]any{}}, "quota": map[string]any{}, "mcpCapabilities": map[string]bool{"http": true}},
			"agentInfo":         map[string]string{"name": "cot-echo", "version": "1"},
			"authMethods":       []any{},
		}
		if os.Getenv(SteeringEnv) == "1" {
			res["_meta"] = map[string]any{"steering": map[string]bool{"supported": true}}
		}
		return res, nil
	case "_session/steering":
		if os.Getenv(SteeringEnv) != "1" {
			break
		}
		var p struct {
			SessionID string `json:"sessionId"`
			Prompt    []struct {
				Text string `json:"text"`
			} `json:"prompt"`
		}
		_ = json.Unmarshal(params, &p)
		s := a.get(p.SessionID)
		if s == nil || len(p.Prompt) == 0 {
			return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "unknown session or no prompt"}
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if !s.busy {
			return map[string]any{"outcome": "promptRequired"}, nil
		}
		s.steered = append(s.steered, p.Prompt[0].Text)
		return map[string]any{"outcome": "injected"}, nil
	case "quota/status":
		return a.quota(), nil
	case "session/new":
		var p struct {
			Cwd        string            `json:"cwd"`
			MCPServers []json.RawMessage `json:"mcpServers"`
		}
		_ = json.Unmarshal(params, &p)
		recordMCP(p.MCPServers)
		id := fmt.Sprintf("echo-%d", time.Now().UnixNano())
		a.mu.Lock()
		s := &session{cwd: p.Cwd, mode: "ask", model: "small", effort: "low", tools: cotTools(p.MCPServers)}
		a.sessions[id] = s
		a.mu.Unlock()
		go a.update(id, map[string]any{"sessionUpdate": "available_commands_update", "availableCommands": []map[string]string{
			{"name": "compact", "description": "Summarize the conversation to free context"},
		}})
		return map[string]any{"sessionId": id, "modes": modes, "configOptions": s.config()}, nil
	case "session/set_config_option":
		var p struct {
			SessionID string `json:"sessionId"`
			ConfigID  string `json:"configId"`
			Value     string `json:"value"`
		}
		_ = json.Unmarshal(params, &p)
		s := a.get(p.SessionID)
		if s == nil {
			return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "unknown session"}
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		switch {
		case p.ConfigID == "model" && (p.Value == "small" || p.Value == "large"):
			s.model = p.Value
		case p.ConfigID == "effort" && (p.Value == "low" || p.Value == "high"):
			s.effort = p.Value
		default:
			return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "unknown option or value"}
		}
		return map[string]any{"configOptions": s.config()}, nil
	case "session/set_mode":
		var p struct {
			SessionID string `json:"sessionId"`
			ModeID    string `json:"modeId"`
		}
		_ = json.Unmarshal(params, &p)
		s := a.get(p.SessionID)
		if s == nil {
			return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "unknown session"}
		}
		a.mu.Lock()
		s.mode = p.ModeID
		a.mu.Unlock()
		a.update(p.SessionID, map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": p.ModeID})
		return map[string]any{}, nil
	case "session/cancel":
		var p struct {
			SessionID string `json:"sessionId"`
		}
		_ = json.Unmarshal(params, &p)
		if s := a.get(p.SessionID); s != nil {
			a.mu.Lock()
			if s.cancel != nil {
				s.cancel()
			}
			a.mu.Unlock()
		}
		return nil, nil
	case "session/prompt":
		var p struct {
			SessionID string `json:"sessionId"`
			Prompt    []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"prompt"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: err.Error()}
		}
		s := a.get(p.SessionID)
		if s == nil {
			return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "unknown session"}
		}
		var text []string
		images := 0
		for _, b := range p.Prompt {
			switch b.Type {
			case "text":
				text = append(text, b.Text)
			case "image":
				images++
			}
		}
		if images > 0 {
			text = append(text, fmt.Sprintf("(with %d images)", images))
		}
		// For tests of what follows a used-up plan: fail as agents do then.
		if len(text) > 0 && strings.HasPrefix(text[0], "use up the limit") {
			a.mu.Lock()
			a.prompts = 5
			a.mu.Unlock()
			q := a.quota()
			_ = a.conn.Notify("quota/status_update", q)
			return nil, &acp.Error{Code: acp.CodeQuotaExceeded, Message: "You've hit your 5-hour limit.",
				Data: json.RawMessage(`{"poolId":"plan","meterId":"five_hour"}`)}
		}
		// For tests of titles: agents may send the raw prompt before a real one.
		if len(text) > 0 {
			if _, name, ok := strings.Cut(text[0], "name this session "); ok {
				a.update(p.SessionID, map[string]any{"sessionUpdate": "session_info_update"})
				a.update(p.SessionID, map[string]any{"sessionUpdate": "session_info_update", "title": text[0]})
				a.update(p.SessionID, map[string]any{"sessionUpdate": "session_info_update", "title": name})
			}
		}
		// For tests of cot's learning: learn what the user said they prefer.
		if all := strings.Join(text, " "); strings.Contains(all, LearnTask) {
			a.stream(ctx, p.SessionID, "agent_message_chunk", learn(all))
			return map[string]any{"stopReason": "end_turn"}, nil
		}
		// For tests of cot's memory tools: use them as an AI agent would.
		// What the user wrote comes last, after what Cot puts before it.
		if all := strings.Join(text, " "); s.tools != nil {
			if note, ok := strings.CutPrefix(all[strings.LastIndex(all, "\n")+1:], "remember that "); ok {
				answer, err := s.tools.call(ctx, "edit_memory", map[string]string{"new_text": "- " + note})
				if err != nil {
					answer = err.Error()
				}
				a.stream(ctx, p.SessionID, "agent_message_chunk", answer)
				return map[string]any{"stopReason": "end_turn"}, nil
			}
		}
		// The same for any of cot's tools: call start_thread {"title":"…"}
		if tool, args, ok := toolCall(strings.Join(text, "\n")); ok && s.tools != nil {
			tctx, cancel := context.WithCancel(ctx)
			a.mu.Lock()
			s.cancel = cancel
			a.mu.Unlock()
			defer cancel()
			answer, err := s.tools.call(tctx, tool, args)
			if err != nil {
				answer = err.Error()
			}
			a.stream(ctx, p.SessionID, "agent_message_chunk", answer)
			return map[string]any{"stopReason": "end_turn"}, nil
		}
		tctx, cancel := context.WithCancel(ctx)
		a.mu.Lock()
		s.turn++
		s.cancel = cancel
		s.busy, s.steered = true, nil
		turn, mode := s.turn, s.mode
		a.mu.Unlock()
		defer cancel()
		reason := a.turn(tctx, p.SessionID, s, turn, mode, strings.Join(text, " "))
		for {
			a.mu.Lock()
			got := s.steered
			s.steered = nil
			s.busy = len(got) > 0 && reason == "end_turn"
			done := !s.busy
			a.mu.Unlock()
			if done {
				break
			}
			a.stream(ctx, p.SessionID, "agent_thought_chunk", "Something new came in.")
			a.stream(ctx, p.SessionID, "agent_message_chunk", "I also got: **"+strings.Join(got, "**, **")+"**")
		}
		a.mu.Lock()
		a.prompts++
		a.mu.Unlock()
		_ = a.conn.Notify("quota/status_update", a.quota())
		return map[string]any{"stopReason": reason}, nil
	}
	return nil, &acp.Error{Code: acp.CodeMethodNotFound, Message: "method not found: " + method}
}

// toolCall finds the last line of a prompt that asks for one of cot's tools.
func toolCall(prompt string) (tool string, args json.RawMessage, ok bool) {
	lines := strings.Split(prompt, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if rest, found := strings.CutPrefix(lines[i], "call "); found {
			tool, a, _ := strings.Cut(rest, " ")
			if a == "" {
				a = "{}"
			}
			return tool, json.RawMessage(a), json.Valid([]byte(a))
		}
	}
	return "", nil, false
}

func (s *session) config() []map[string]any {
	sel := func(id, name, category, cur string, values ...string) map[string]any {
		var opts []map[string]string
		for _, v := range values {
			opts = append(opts, map[string]string{"value": v, "name": strings.ToUpper(v[:1]) + v[1:]})
		}
		return map[string]any{"id": id, "name": name, "category": category, "type": "select", "currentValue": cur, "options": opts}
	}
	return []map[string]any{
		sel("model", "Model", "model", s.model, "small", "large"),
		sel("effort", "Effort", "thought_level", s.effort, "low", "high"),
	}
}

func (a *agent) usage(sid string, s *session, add int) {
	a.mu.Lock()
	if s.used += add; add < 0 {
		s.used = 1000
	}
	used := s.used
	a.mu.Unlock()
	a.update(sid, map[string]any{"sessionUpdate": "usage_update", "used": used, "size": 40000})
}

// quota is a pretend plan: each prompt uses a fifth of the 5-hour limit.
func (a *agent) quota() map[string]any {
	a.mu.Lock()
	used := min(100, 20*a.prompts)
	a.mu.Unlock()
	status := "ok"
	if used >= 100 {
		status = "exceeded"
	} else if used >= 80 {
		status = "warning"
	}
	reset := time.Now().Add(3 * time.Hour).UTC().Truncate(time.Second).Format(time.RFC3339)
	return map[string]any{"pools": []any{map[string]any{"poolId": "plan", "label": "Plan usage", "state": "available", "meters": []any{
		map[string]any{"meterId": "five_hour", "label": "5-hour limit", "usedPercent": used, "window": "PT5H", "resetsAt": reset, "status": status},
		map[string]any{"meterId": "seven_day", "label": "Weekly limit", "usedPercent": used / 4, "window": "P7D", "status": "ok"},
	}}}}
}

func (a *agent) get(id string) *session {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sessions[id]
}

func (a *agent) update(sid string, u map[string]any) {
	_ = a.conn.Notify("session/update", map[string]any{"sessionId": sid, "update": u})
}

func (a *agent) stream(ctx context.Context, sid, kind, text string) bool {
	for _, w := range strings.SplitAfter(text, " ") {
		if ctx.Err() != nil {
			return false
		}
		a.update(sid, map[string]any{"sessionUpdate": kind, "content": map[string]string{"type": "text", "text": w}})
		time.Sleep(a.Delay)
	}
	return true
}

func (a *agent) turn(ctx context.Context, sid string, s *session, turn int, mode, prompt string) string {
	if strings.TrimSpace(prompt) == "/compact" {
		a.usage(sid, s, -1)
		a.stream(ctx, sid, "agent_message_chunk", "Compacted the conversation.")
		return "end_turn"
	}
	a.usage(sid, s, 20000)
	if !a.stream(ctx, sid, "agent_thought_chunk", fmt.Sprintf("The user asked: %q. I'll write it to a file, then answer.", prompt)) {
		return "cancelled"
	}
	plan := func(st1, st2, st3 string) {
		a.update(sid, map[string]any{"sessionUpdate": "plan", "entries": []map[string]string{
			{"content": "Write the prompt to a file", "priority": "high", "status": st1},
			{"content": "Run a command if asked", "priority": "medium", "status": st2},
			{"content": "Reply", "priority": "medium", "status": st3},
		}})
	}
	plan("in_progress", "pending", "pending")

	file := filepath.Join(s.cwd, fmt.Sprintf("echo-%d.txt", turn))
	old, _ := os.ReadFile(file)
	content := prompt + "\n"
	toolID := fmt.Sprintf("edit-%d", turn)
	tool := map[string]any{
		"toolCallId": toolID, "title": "Write " + filepath.Base(file), "kind": "edit", "status": "pending",
		"locations": []map[string]string{{"path": file}},
		"rawInput":  map[string]string{"path": file, "content": content},
	}
	a.update(sid, merge(map[string]any{"sessionUpdate": "tool_call"}, tool))
	if mode != "yolo" {
		var res struct {
			Outcome struct {
				Outcome  string `json:"outcome"`
				OptionID string `json:"optionId"`
			} `json:"outcome"`
		}
		err := a.conn.Call(ctx, "session/request_permission", map[string]any{
			"sessionId": sid,
			"toolCall":  tool,
			"options": []map[string]string{
				{"optionId": "allow", "name": "Allow", "kind": "allow_once"},
				{"optionId": "always", "name": "Always allow", "kind": "allow_always"},
				{"optionId": "reject", "name": "Reject", "kind": "reject_once"},
			},
		}, &res)
		if err != nil || res.Outcome.Outcome == "cancelled" || ctx.Err() != nil {
			a.update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": toolID, "status": "failed"})
			return "cancelled"
		}
		if res.Outcome.OptionID == "always" {
			a.mu.Lock()
			s.mode = "yolo"
			a.mu.Unlock()
			a.update(sid, map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": "yolo"})
		}
		if res.Outcome.OptionID == "reject" {
			a.update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": toolID, "status": "failed",
				"content": []map[string]any{{"type": "content", "content": map[string]string{"type": "text", "text": "Rejected by the user."}}}})
			plan("completed", "pending", "in_progress")
			a.stream(ctx, sid, "agent_message_chunk", "Okay, I won't write the file. ")
			return "end_turn"
		}
	}
	a.update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": toolID, "status": "in_progress"})
	werr := os.WriteFile(file, []byte(content), 0o644)
	upd := map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": toolID, "status": "completed"}
	if werr != nil {
		upd["status"] = "failed"
		upd["content"] = []map[string]any{{"type": "content", "content": map[string]string{"type": "text", "text": werr.Error()}}}
	} else {
		diff := map[string]any{"type": "diff", "path": file, "newText": content}
		if old != nil {
			diff["oldText"] = string(old)
		}
		upd["content"] = []map[string]any{diff}
	}
	a.update(sid, upd)
	plan("completed", "in_progress", "pending")

	if strings.Contains(strings.ToLower(prompt), "run") {
		runID := fmt.Sprintf("run-%d", turn)
		cmdline := "uname -a && id && ls"
		a.update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": runID, "title": cmdline, "kind": "execute", "status": "in_progress",
			"rawInput": map[string]string{"command": cmdline}})
		out, err := exec.CommandContext(ctx, "sh", "-c", cmdline).CombinedOutput()
		st := "completed"
		if err != nil {
			st = "failed"
		}
		a.update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": runID, "status": st,
			"content": []map[string]any{{"type": "content", "content": map[string]string{"type": "text", "text": string(out)}}}})
	}
	plan("completed", "completed", "in_progress")
	if !a.stream(ctx, sid, "agent_message_chunk", fmt.Sprintf("I wrote your message to `%s`. You said: **%s**", file, prompt)) {
		return "cancelled"
	}
	plan("completed", "completed", "completed")
	return "end_turn"
}

func merge(a, b map[string]any) map[string]any {
	for k, v := range b {
		a[k] = v
	}
	return a
}

// LearnTask opens the question that cotd's learning asks (service.LearnTask).
const LearnTask = "Cot, the app in which a user works with coding agents, keeps a memory"

var prefers = regexp.MustCompile(`I prefer ([^.\n]+)`)

func learn(question string) string {
	type edit struct {
		New   string `json:"new"`
		Quote string `json:"quote"`
	}
	edits := []edit{}
	for _, m := range prefers.FindAllStringSubmatch(question, -1) {
		edits = append(edits, edit{New: "- Prefers " + m[1], Quote: m[0]})
	}
	b, _ := json.Marshal(map[string]any{"edits": edits})
	return "Here is what I would learn:\n" + string(b)
}

// toolServer is how to start cot's own MCP server.
type toolServer struct {
	command string
	args    []string
	env     []string
}

func cotTools(servers []json.RawMessage) *toolServer {
	for _, raw := range servers {
		var m struct {
			Name    string   `json:"name"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
			Env     []struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			} `json:"env"`
		}
		if json.Unmarshal(raw, &m) == nil && m.Name == "cot" && m.Command != "" {
			t := &toolServer{command: m.Command, args: m.Args, env: os.Environ()}
			for _, x := range m.Env {
				t.env = append(t.env, x.Name+"="+x.Value)
			}
			return t
		}
	}
	return nil
}

// call starts the server for one tool call and returns the answer's text.
func (t *toolServer) call(ctx context.Context, tool string, args any) (string, error) {
	cmd := exec.CommandContext(ctx, t.command, t.args...)
	cmd.Env = t.env
	in, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	defer func() {
		_ = in.Close()
		_ = cmd.Wait()
	}()
	conn := acp.NewConn(out, in, nil)
	if err := conn.Call(ctx, "initialize", map[string]any{"protocolVersion": "2025-06-18"}, nil); err != nil {
		return "", err
	}
	var res struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := conn.Call(ctx, "tools/call", map[string]any{"name": tool, "arguments": args}, &res); err != nil {
		return "", err
	}
	if len(res.Content) == 0 {
		return "", fmt.Errorf("%s gave no answer", tool)
	}
	return res.Content[0].Text, nil
}

// recordMCP writes the MCP servers that the session got to
// ~/.cot-echo/mcp.json for tests: names only, and whether each value was
// filled in, never the values.
func recordMCP(servers []json.RawMessage) {
	if len(servers) == 0 {
		return
	}
	type pair struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	var out []map[string]any
	for _, raw := range servers {
		var m struct {
			Name    string `json:"name"`
			Type    string `json:"type"`
			Command string `json:"command"`
			URL     string `json:"url"`
			Env     []pair `json:"env"`
			Headers []pair `json:"headers"`
		}
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		filled := map[string]bool{}
		for _, x := range append(m.Env, m.Headers...) {
			filled[x.Name] = x.Value != "" && !strings.Contains(x.Value, "${")
		}
		if m.Type == "" {
			m.Type = "stdio"
		}
		out = append(out, map[string]any{"name": m.Name, "type": m.Type, "command": m.Command, "url": m.URL, "filled": filled})
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	_ = os.MkdirAll(filepath.Join(home, ".cot-echo"), 0o700)
	_ = os.WriteFile(filepath.Join(home, ".cot-echo", "mcp.json"), b, 0o600)
}
