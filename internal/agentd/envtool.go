package agentd

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/sugetek/cot/internal/proto"
)

// cot's own MCP server lets the agent read its session's environment and
// propose changes to it. The harness runs it as `cot-agent mcp` (`cotd mcp` in
// local mode), as the session's user; it calls back into this agent with a token
// of the session. That token only reads the environment and asks: cotd applies a change
// after the user approves it in the web UI, and only if they may edit it. It
// also reaches the user's memory (memtool.go), the session's project
// (projecttool.go) and the pull requests it follows (followtool.go), which cotd
// keeps.

// ToolServerName is the name the agent knows cot's MCP server by.
const ToolServerName = "cot"

const maxProposal = 256 << 10

// toolServer returns cot's MCP server for a session.
func (m *Manager) toolServer(token string, environment, memory bool, project string, follow bool) proto.MCPServer {
	cmd := m.ToolCommand
	if len(cmd) == 0 {
		cmd = []string{"/usr/local/bin/cot-agent", "mcp"}
	}
	addr := m.ToolAddr
	if addr == "" {
		addr = "127.0.0.1:7701"
	}
	env := []proto.NameValue{{Name: "COT_AGENT_ADDR", Value: addr}, {Name: "COT_TOOL_TOKEN", Value: token}}
	// Said as a "no", so that the server of a newer cot-agent under an older
	// agent keeps the tools.
	if !environment {
		env = append(env, proto.NameValue{Name: "COT_TOOL_NO_ENVIRONMENT", Value: "1"})
	}
	if memory {
		env = append(env, proto.NameValue{Name: "COT_TOOL_MEMORY", Value: "1"})
	}
	if project != "" {
		env = append(env, proto.NameValue{Name: "COT_TOOL_PROJECT", Value: project})
	}
	if follow {
		env = append(env, proto.NameValue{Name: "COT_TOOL_FOLLOW", Value: "1"})
	}
	return proto.MCPServer{Name: ToolServerName, Type: "stdio", Command: cmd[0], Args: cmd[1:], Env: env}
}

// withTools gives a start request cot's MCP server, in place of any of the
// same name, if the session has an environment, a memory, a project
// or pull requests to follow.
func (m *Manager) withTools(s *Session, req *proto.StartSessionReq) {
	if req.Environment == nil && !req.Memory && req.Project == "" && !req.Follow {
		return
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	s.env, s.toolToken = req.Environment, hex.EncodeToString(b)
	s.calls, s.memory, s.project, s.follow = map[string]chan proto.ToolAnswer{}, req.Memory, req.Project, req.Follow
	out := []proto.MCPServer{m.toolServer(s.toolToken, req.Environment != nil, req.Memory, req.Project, req.Follow)}
	for _, x := range req.MCPServers {
		if x.Name != ToolServerName {
			out = append(out, x)
		}
	}
	req.MCPServers = out
}

func (m *Manager) byToolToken(tok string) *Session {
	if tok == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		s.mu.Lock()
		ok := s.toolToken != "" && subtle.ConstantTimeCompare([]byte(s.toolToken), []byte(tok)) == 1
		s.mu.Unlock()
		if ok {
			return s
		}
	}
	return nil
}

// Environment returns the session's environment as it last heard of it.
func (s *Session) Environment() (*proto.EnvironmentInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.env == nil {
		return nil, errors.New("this session has no environment")
	}
	e := *s.env
	return &e, nil
}

// ProposeEnvironment asks the user to apply a change to the environment and
// waits for the answer, which it returns in words for the agent.
func (s *Session) ProposeEnvironment(ctx context.Context, c proto.EnvironmentChange) (string, error) {
	env, err := s.Environment()
	if err != nil {
		return "", err
	}
	if !env.Editable {
		return "", fmt.Errorf("the user may not change the environment %s: only its maintainers or an admin may. Tell the user what to change instead", env.Name)
	}
	if c.Empty() {
		return "", errors.New("give at least one of setup_script, startup_script, egress_mode and egress_allow")
	}
	if c.EgressMode != nil && *c.EgressMode != "open" && *c.EgressMode != "allowlist" {
		return "", errors.New(`egress_mode is "open" or "allowlist"`)
	}
	c.Environment = env.Name
	var what []string
	for _, x := range []struct {
		set  bool
		name string
	}{{c.SetupScript != nil, "setup script"}, {c.StartupScript != nil, "startup script"}, {c.EgressMode != nil || c.EgressAllow != nil, "network access"}} {
		if x.set {
			what = append(what, x.name)
		}
	}
	title := fmt.Sprintf("Change the %s of the environment %s", strings.Join(what, ", "), env.Name)
	ans := s.ask(ctx, proto.PermissionRequestedPayload{
		Tool: proto.ToolPayload{ToolCallID: "cot-environment-" + randomID(), Title: title, Kind: "other"},
		Options: []proto.PermissionOption{
			{OptionID: proto.OptionApply, Name: "Apply", Kind: "allow_once"},
			{OptionID: proto.OptionReject, Name: "Reject", Kind: "reject_once"},
		},
		Environment: &c,
	})
	switch ans.OptionID {
	case "":
		return "The request was cancelled: the user stopped the turn or it timed out. Nothing changed.", nil
	case proto.OptionApply:
		if ans.Message != "" {
			return ans.Message, nil
		}
		return "The user approved the change and it was applied.", nil
	}
	if ans.Message != "" {
		return ans.Message, nil
	}
	return "The user rejected the change. Nothing changed; ask them what they want instead.", nil
}

// ToolHandler serves only what cot's MCP server calls, for a listener that
// must not reach the rest of the agent's API.
func (s *Server) ToolHandler() http.Handler {
	mux := http.NewServeMux()
	s.toolRoutes(mux)
	return mux
}

// toolRoutes serve cot's MCP server with a session's tool token.
func (s *Server) toolRoutes(mux *http.ServeMux) {
	session := func(h func(http.ResponseWriter, *http.Request, *Session)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			sess := s.Manager.byToolToken(tok)
			if sess == nil {
				writeErr(w, http.StatusUnauthorized, errors.New("missing or wrong tool token"))
				return
			}
			h(w, r, sess)
		}
	}
	mux.HandleFunc("GET /v1/tool/environment", session(func(w http.ResponseWriter, r *http.Request, sess *Session) {
		env, err := sess.Environment()
		if err != nil {
			writeErr(w, http.StatusNotFound, err)
			return
		}
		writeJSON(w, 200, env)
	}))
	mux.HandleFunc("POST /v1/tool/memory", session(func(w http.ResponseWriter, r *http.Request, sess *Session) {
		var req proto.MemoryRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMemoryCall)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		msg, err := sess.Memory(r.Context(), req)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, 200, map[string]string{"message": msg})
	}))
	mux.HandleFunc("POST /v1/tool/follow", session(func(w http.ResponseWriter, r *http.Request, sess *Session) {
		var req proto.FollowRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		msg, err := sess.Follow(r.Context(), req)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, 200, map[string]string{"message": msg})
	}))
	mux.HandleFunc("POST /v1/tool/project", session(func(w http.ResponseWriter, r *http.Request, sess *Session) {
		var req proto.ProjectRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxProjectCall)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		msg, err := sess.Project(r.Context(), req)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, 200, map[string]string{"message": msg})
	}))
	mux.HandleFunc("POST /v1/tool/environment", session(func(w http.ResponseWriter, r *http.Request, sess *Session) {
		var c proto.EnvironmentChange
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxProposal)).Decode(&c); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		msg, err := sess.ProposeEnvironment(r.Context(), c)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, 200, map[string]string{"message": msg})
	}))
}
