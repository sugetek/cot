package service

import (
	"context"
	"errors"
	"io"
	"net"

	"github.com/sugetek/cot/internal/agentexec"
	"github.com/sugetek/cot/internal/runner"
	"github.com/sugetek/cot/internal/store"
)

// execIn runs a command in a running sandbox, through the sandbox's agent.
// Where the agent does not take it, because it is from an older Cot or not
// up, the runner runs it from outside.
func (s *Service) execIn(ctx context.Context, x *store.Sandbox, req runner.ExecReq) (runner.ExecResult, error) {
	if a, ok := s.execAgent(ctx, x); ok {
		res, err := a.Exec(ctx, req)
		if !errors.Is(err, agentexec.ErrUnavailable) {
			return res, err
		}
		s.Log.Debug("run a command without the agent", "sandbox", x.Name, "err", err)
	}
	return s.Runner.Exec(ctx, x.DriverRef, req)
}

// attachIn opens a terminal in a running sandbox, as execIn.
func (s *Service) attachIn(ctx context.Context, x *store.Sandbox, req runner.AttachReq, stream io.ReadWriter) (int, error) {
	if a, ok := s.execAgent(ctx, x); ok {
		code, err := a.Attach(ctx, req, stream)
		if !errors.Is(err, agentexec.ErrUnavailable) {
			return code, err
		}
		s.Log.Debug("open a terminal without the agent", "sandbox", x.Name, "err", err)
	}
	return s.Runner.Attach(ctx, x.DriverRef, req, stream)
}

// execAgent is the agent that runs the commands of x. A folder on the user's
// computer has none: cotd runs them there itself.
func (s *Service) execAgent(ctx context.Context, x *store.Sandbox) (agentexec.Agent, bool) {
	if x.Folder != "" {
		return agentexec.Agent{}, false
	}
	token, err := s.Store.SandboxAgentToken(ctx, x.ID)
	if err != nil || token == "" {
		return agentexec.Agent{}, false
	}
	return agentexec.Agent{Token: token, Dial: func(ctx context.Context) (net.Conn, error) {
		return s.Runner.DialAgent(ctx, x.DriverRef)
	}}, true
}
