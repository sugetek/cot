// Package agentexec runs commands and terminals in a sandbox through its
// cot-agent, which starts them like any other program. Incus attaches a new
// process to the container from outside instead, which can stall when several
// commands start at once in a container whose system calls it intercepts.
package agentexec

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/runner"
)

// ErrUnavailable means that the agent did not take the command, so nothing
// ran and the caller may run it another way.
var ErrUnavailable = errors.New("the sandbox agent does not take commands")

// takeTimeout is how long the agent has to take a command.
const takeTimeout = 5 * time.Second

// hangup is how long a terminal has to end after its context did. The agent
// kills it after two seconds.
const hangup = 3 * time.Second

// Agent is how to reach the agent of one sandbox.
type Agent struct {
	Dial  func(context.Context) (net.Conn, error)
	Token string
}

// open connects to the agent and lets it start a command.
func (a Agent) open(ctx context.Context, start proto.ExecStart) (net.Conn, *bufio.Reader, error) {
	p, err := json.Marshal(start)
	if err != nil {
		return nil, nil, err
	}
	tctx, cancel := context.WithTimeout(ctx, takeTimeout)
	defer cancel()
	conn, br, err := a.upgrade(tctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	// From here on the command may run, so a failure is final.
	if err := proto.WriteFrame(conn, proto.FrameStart, p); err != nil {
		conn.Close()
		return nil, nil, fmt.Errorf("sandbox agent: %w", err)
	}
	return conn, br, nil
}

func (a Agent) upgrade(ctx context.Context) (net.Conn, *bufio.Reader, error) {
	conn, err := a.Dial(ctx)
	if err != nil {
		return nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	br := bufio.NewReaderSize(conn, 64<<10)
	err = func() error {
		req, err := http.NewRequest(http.MethodGet, "http://agent/v1/exec", nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+a.Token)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", proto.ExecUpgrade)
		if err := req.Write(conn); err != nil {
			return err
		}
		res, err := http.ReadResponse(br, req)
		if err != nil {
			return err
		}
		if res.StatusCode != http.StatusSwitchingProtocols {
			return fmt.Errorf("HTTP %d", res.StatusCode)
		}
		return nil
	}()
	if !stop() && err == nil {
		err = ctx.Err()
	}
	if err != nil {
		conn.Close()
		return nil, nil, err
	}
	return conn, br, nil
}

// wait passes on output until the command ends.
func wait(br *bufio.Reader, stdout, stderr io.Writer) (int, error) {
	for {
		typ, p, err := proto.ReadFrame(br)
		if err != nil {
			return -1, fmt.Errorf("the connection to the sandbox agent ended: %w", err)
		}
		switch typ {
		case proto.FrameData:
			_, err = stdout.Write(p)
		case proto.FrameStderr:
			_, err = stderr.Write(p)
		case proto.FrameExit:
			var ex proto.ExecExit
			if err := json.Unmarshal(p, &ex); err != nil {
				return -1, err
			}
			if ex.Error != "" {
				return -1, errors.New(ex.Error)
			}
			return ex.Code, nil
		}
		if err != nil {
			return -1, err
		}
	}
}

// Exec runs a command and waits for it. When ctx ends, the agent stops it.
func (a Agent) Exec(ctx context.Context, req runner.ExecReq) (runner.ExecResult, error) {
	conn, br, err := a.open(ctx, proto.ExecStart{Command: req.Command, UID: req.UID, Env: req.Env, Cwd: req.Cwd})
	if err != nil {
		return runner.ExecResult{}, err
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	go func() {
		w := &proto.FrameWriter{W: conn}
		if _, err := w.Stream(proto.FrameData).Write([]byte(req.Stdin)); err == nil {
			_ = w.Frame(proto.FrameInputEnd, nil)
		}
	}()
	var stdout, stderr bytes.Buffer
	code, err := wait(br, &stdout, &stderr)
	if ctx.Err() != nil {
		return runner.ExecResult{}, ctx.Err()
	}
	if err != nil {
		return runner.ExecResult{}, err
	}
	return runner.ExecResult{Stdout: stdout.String(), Stderr: stderr.String(), Exit: code}, nil
}

// Attach runs a command on a terminal wired to stream. When ctx ends, the
// terminal is hung up, and Attach waits for its programs to take that in.
func (a Agent) Attach(ctx context.Context, req runner.AttachReq, stream io.ReadWriter) (int, error) {
	conn, br, err := a.open(ctx, proto.ExecStart{Command: req.Command, UID: req.UID, Env: req.Env, Cwd: req.Cwd,
		TTY: true, Cols: req.Width, Rows: req.Height})
	if err != nil {
		return -1, err
	}
	defer conn.Close()
	w := &proto.FrameWriter{W: conn}
	defer context.AfterFunc(ctx, func() {
		_ = conn.SetDeadline(time.Now().Add(hangup))
		_ = w.Frame(proto.FrameHangup, nil)
	})()
	done := make(chan struct{})
	defer close(done)
	go func() { _, _ = io.Copy(w.Stream(proto.FrameData), stream) }()
	go func() {
		for {
			select {
			case <-done:
				return
			case sz, ok := <-req.Resize: // a nil channel never answers
				if !ok {
					return
				}
				b, _ := json.Marshal(proto.ExecSize{Cols: sz.Width, Rows: sz.Height})
				if w.Frame(proto.FrameResize, b) != nil {
					return
				}
			}
		}
	}()
	code, err := wait(br, stream, stream)
	if ctx.Err() != nil {
		return -1, ctx.Err()
	}
	return code, err
}
