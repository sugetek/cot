package agentd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/sugetek/cot/internal/acp"
	"github.com/sugetek/cot/internal/proto"
)

const mcpInstructions = `Cot runs this session in a sandbox made from an environment. Its setup script runs as root on a fresh Debian image when a session first needs the environment, and its result is cached. Its startup script runs once in each new session, and not when a paused one resumes. Its network access is open or limited to an allowlist of hosts. To install tools or let the sandbox reach a host for good, read the environment with get_environment and propose a change with propose_environment_change: the user approves it in Cot.`

// localInstructions open the instructions of a session without an environment,
// such as one in a folder of the user's computer.
const localInstructions = `Cot runs this session.`

var environmentTools = []map[string]any{
	{
		"name":        "get_environment",
		"description": "Read the environment of this session: its setup script, startup script and network access, and whether the user may change it.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		"annotations": map[string]any{"readOnlyHint": true},
	},
	{
		"name": "propose_environment_change",
		"description": "Ask the user to change the environment of this session. Read it with get_environment first. " +
			"Give only the fields to change, each in full: a script replaces the current one, egress_allow replaces the allowlist. " +
			"The user sees the change and applies or rejects it in Cot; this call waits for the answer. " +
			"New scripts take effect in sessions started after the change, network access when its sandbox starts. " +
			"Keep secrets out of scripts: builds that leave credentials behind are refused.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"setup_script":   map[string]any{"type": "string", "description": "The whole new setup script: bash, run as root on Debian 13 when the environment is built."},
				"startup_script": map[string]any{"type": "string", "description": "The whole new startup script, run once in each new session, not when a paused one resumes."},
				"egress_mode":    map[string]any{"type": "string", "enum": []string{"open", "allowlist"}, "description": "open reaches any host; allowlist only the hosts in egress_allow and those always allowed."},
				"egress_allow":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "The whole new allowlist: host names such as github.com, or *.example.com for its subdomains."},
				"reason":         map[string]any{"type": "string", "description": "Why the change is needed, in a sentence the user reads before approving."},
			},
			"required": []string{"reason"},
		},
	},
}

// ServeMCP serves cot's MCP server on r and w (`cot-agent mcp` and `cotd
// mcp`). The variables that toolServer sets, read with getenv, say which agent
// to ask, as which session, and which tools it has: those of its environment,
// of the user's memory, of its role in a project, and for pull requests.
func ServeMCP(r io.Reader, w io.Writer, version string, getenv func(string) string) error {
	addr, token := getenv("COT_AGENT_ADDR"), getenv("COT_TOOL_TOKEN")
	instructions, tools := mcpInstructions, environmentTools
	if getenv("COT_TOOL_NO_ENVIRONMENT") != "" {
		instructions, tools = localInstructions, []map[string]any{}
	}
	if getenv("COT_TOOL_MEMORY") != "" {
		instructions += " " + memoryInstructions
		tools = append(tools[:len(tools):len(tools)], memoryToolsFor(getenv("COT_TOOL_PROJECT"))...)
	}
	if project := getenv("COT_TOOL_PROJECT"); project != "" {
		instructions += " " + projectInstructions
		tools = append(tools[:len(tools):len(tools)], projectTools(project)...)
	}
	if getenv("COT_TOOL_FOLLOW") != "" {
		instructions += " " + followInstructions
		tools = append(tools[:len(tools):len(tools)], followTools...)
	}
	t := &toolClient{base: "http://" + addr, token: token}
	conn := acp.NewConn(r, w, func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		switch method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			_ = json.Unmarshal(params, &p)
			if p.ProtocolVersion == "" {
				p.ProtocolVersion = "2025-06-18"
			}
			return map[string]any{
				"protocolVersion": p.ProtocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]string{"name": ToolServerName, "version": version},
				"instructions":    instructions,
			}, nil
		case "ping":
			return map[string]any{}, nil
		case "tools/list":
			return map[string]any{"tools": tools}, nil
		case "tools/call":
			var p struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			if err := json.Unmarshal(params, &p); err != nil {
				return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: err.Error()}
			}
			text, err := t.call(ctx, p.Name, p.Arguments)
			if err != nil {
				return toolResult(err.Error(), true), nil
			}
			return toolResult(text, false), nil
		}
		if strings.HasPrefix(method, "notifications/") {
			return nil, nil
		}
		return nil, &acp.Error{Code: acp.CodeMethodNotFound, Message: "method not found: " + method}
	})
	<-conn.Done()
	return conn.Err()
}

func toolResult(text string, isErr bool) map[string]any {
	return map[string]any{"content": []map[string]string{{"type": "text", "text": text}}, "isError": isErr}
}

type toolClient struct {
	base, token string
}

func (t *toolClient) call(ctx context.Context, name string, args json.RawMessage) (string, error) {
	switch name {
	case "get_environment":
		var env proto.EnvironmentInfo
		if err := t.do(ctx, "GET", "environment", nil, &env); err != nil {
			return "", err
		}
		b, _ := json.MarshalIndent(env, "", "  ")
		return string(b), nil
	case "propose_environment_change":
		var c proto.EnvironmentChange
		if len(args) > 0 {
			if err := json.Unmarshal(args, &c); err != nil {
				return "", fmt.Errorf("invalid arguments: %v", err)
			}
		}
		c.Environment = ""
		if strings.TrimSpace(c.Reason) == "" {
			return "", errors.New("give the reason for the change")
		}
		var res struct {
			Message string `json:"message"`
		}
		if err := t.do(ctx, "POST", "environment", c, &res); err != nil {
			return "", err
		}
		return res.Message, nil
	}
	if req, ok, err := memoryCall(name, args); ok {
		if err != nil {
			return "", err
		}
		var res struct {
			Message string `json:"message"`
		}
		err := t.do(ctx, "POST", "memory", req, &res)
		return res.Message, err
	}
	if name == followPullRequest {
		req, err := followCall(args)
		if err != nil {
			return "", err
		}
		var res struct {
			Message string `json:"message"`
		}
		err = t.do(ctx, "POST", "follow", req, &res)
		return res.Message, err
	}
	if isProjectTool(name) {
		var res struct {
			Message string `json:"message"`
		}
		err := t.do(ctx, "POST", "project", proto.ProjectRequest{Op: name, Args: args}, &res)
		return res.Message, err
	}
	return "", fmt.Errorf("unknown tool %q", name)
}

func (t *toolClient) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, t.base+"/v1/tool/"+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+t.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach cot-agent: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return errors.New(e.Error)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
