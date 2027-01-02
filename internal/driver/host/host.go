// Package host is the runner of a local cotd (cotd --local). It has no
// sandboxes: each instance is a folder of this machine, and agents, commands
// and terminals run in it directly, as the user who runs cotd and with that
// user's own logins. The agent runtime (package agentd) runs inside cotd. Only
// its tool routes, for cot's own MCP server, listen on loopback; the rest is
// reachable from nowhere else.
package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"

	"github.com/sugetek/cot/internal/agentd"
	"github.com/sugetek/cot/internal/egress"
	"github.com/sugetek/cot/internal/harness"
	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/runner"
)

// Driver is the driver name this runner reports.
const Driver = "host"

// ErrNoSandboxes is returned for anything that needs a sandbox.
var ErrNoSandboxes = errors.New("Cot works in folders on this computer and has no environments here; use a Cot server for them")

var errRoot = errors.New("sessions on this computer run as you, not as root; use sudo in the terminal")

// agentInSandbox is how the Echo harness names its program.
const agentInSandbox = "/usr/local/bin/cot-agent"

var refRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// Runner is a runner.Runner for folders of this machine.
type Runner struct {
	// Dir keeps which folder each instance is, and events of agents that
	// cotd has not stored yet.
	Dir string
	// AgentBinary runs the Echo test agent.
	AgentBinary string
	// Env replaces the user's environment, in tests.
	Env map[string]string

	envOnce sync.Once
	env     map[string]string

	mu   sync.Mutex
	open map[string]*instance // the running ones
}

var _ runner.Runner = (*Runner)(nil)

// saved is what Dir keeps about an instance.
type saved struct {
	Folder string `json:"folder"`
	Owner  string `json:"owner"`
	Token  string `json:"token"`
}

type instance struct {
	folder string
	mgr    *agentd.Manager
	srv    *http.Server
	ln     *pipeListener
	tools  *http.Server // cot's own MCP server calls it over loopback
}

func (r *Runner) path(ref string) (string, error) {
	if !refRe.MatchString(ref) {
		return "", fmt.Errorf("invalid instance name %q", ref)
	}
	return filepath.Join(r.Dir, ref), nil
}

func (r *Runner) load(ref string) (saved, error) {
	var s saved
	p, err := r.path(ref)
	if err != nil {
		return s, err
	}
	b, err := os.ReadFile(filepath.Join(p, "folder.json"))
	if errors.Is(err, os.ErrNotExist) {
		return s, fmt.Errorf("%w: %s", runner.ErrNotFound, ref)
	}
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	return s, err
}

// OpenFolder makes and starts an instance that works in folder.
func (r *Runner) OpenFolder(ctx context.Context, ref, owner, folder, token string) error {
	p, err := r.path(ref)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(p, 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(saved{Folder: folder, Owner: owner, Token: token})
	if err := os.WriteFile(filepath.Join(p, "folder.json"), b, 0o600); err != nil {
		return err
	}
	return r.StartSandbox(ctx, ref, owner, nil)
}

// StartSandbox makes an instance's agent runtime ready.
func (r *Runner) StartSandbox(_ context.Context, ref, _ string, _ []harness.Harness) error {
	s, err := r.load(ref)
	if err != nil {
		return err
	}
	if st, err := os.Stat(s.Folder); err != nil || !st.IsDir() {
		return fmt.Errorf("the folder %s is not there; put it back, or start a new session in another one", s.Folder)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.open[ref] != nil {
		return nil
	}
	// cotd itself serves as cot's MCP server (`cotd mcp`): there is no
	// cot-agent here.
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("cannot find the program of Cot: %w; start Cot again", err)
	}
	mgr, err := agentd.NewManager(filepath.Join(r.Dir, ref, "events"))
	if err != nil {
		return err
	}
	mgr.Prepare = r.prepare
	mgr.Files = filepath.Join(r.Dir, ref, "files")
	// The MCP server is a process of the agent's, so it needs a real socket.
	// Every user of this machine can connect: only the tool routes are there,
	// and they take the random token of a session.
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("cannot listen for the tools of the agent: %w", err)
	}
	mgr.ToolAddr, mgr.ToolCommand = tcp.Addr().String(), []string{exe, "mcp"}
	srv := &agentd.Server{Manager: mgr, Token: s.Token}
	i := &instance{folder: s.Folder, mgr: mgr, ln: newPipeListener()}
	i.srv = &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	i.tools = &http.Server{Handler: srv.ToolHandler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = i.srv.Serve(i.ln) }()
	go func() { _ = i.tools.Serve(tcp) }()
	if r.open == nil {
		r.open = map[string]*instance{}
	}
	r.open[ref] = i
	return nil
}

// prepare makes a start request, which is written for a sandbox, fit this
// machine.
func (r *Runner) prepare(req *proto.StartSessionReq) {
	req.UID = uint32(os.Getuid())
	env := r.merged(req.Env)
	req.Env = env
	if len(req.Command) == 0 {
		return
	}
	// cotd's own PATH can be shorter than the user's.
	cmd := append([]string{}, req.Command...)
	if cmd[0] == agentInSandbox {
		cmd[0] = r.AgentBinary
	} else if p := lookPath(cmd[0], env["PATH"]); p != "" {
		cmd[0] = p
	}
	req.Command = cmd
}

func lookPath(name, path string) string {
	if strings.Contains(name, "/") {
		return name
	}
	for _, d := range filepath.SplitList(path) {
		if !filepath.IsAbs(d) {
			continue // never a program that the folder brings along
		}
		p := filepath.Join(d, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

const pathMark = "__cot_path__"

// userEnv is the user's environment. An app started from the Dock has only
// the system's PATH, so the login shell is asked for the real one.
func (r *Runner) userEnv() map[string]string {
	r.envOnce.Do(func() {
		if r.Env != nil {
			r.env = r.Env
			return
		}
		env := map[string]string{}
		for _, kv := range os.Environ() {
			if k, v, ok := strings.Cut(kv, "="); ok && k != "" && k != "TERM" && k != "PWD" && k != "OLDPWD" && !strings.HasPrefix(k, "COT_") {
				env[k] = v
			}
		}
		if u, err := user.Current(); err == nil {
			env["HOME"], env["USER"], env["LOGNAME"] = u.HomeDir, u.Username, u.Username
		}
		if env["SHELL"] == "" {
			env["SHELL"] = "/bin/sh"
		}
		if p := shellPath(env); p != "" {
			env["PATH"] = p
		} else {
			env["PATH"] = strings.TrimPrefix(env["PATH"]+":/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin", ":")
		}
		r.env = env
	})
	return r.env
}

func shellPath(env map[string]string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res, err := run(ctx, []string{env["SHELL"], "-ilc", `printf '\n` + pathMark + `%s\n' "$PATH"`}, env, env["HOME"], "")
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(res.Stdout, "\n") {
		if p, ok := strings.CutPrefix(l, pathMark); ok {
			return strings.TrimSpace(p)
		}
	}
	return ""
}

func (r *Runner) merged(extra map[string]string) map[string]string {
	env := map[string]string{}
	for k, v := range r.userEnv() {
		env[k] = v
	}
	for k, v := range extra {
		env[k] = v
	}
	return env
}

func list(env map[string]string) []string {
	out := make([]string, 0, len(env))
	for k, v := range env {
		out = append(out, k+"="+v)
	}
	return out
}

func command(ctx context.Context, args []string, env map[string]string, dir string) *exec.Cmd {
	name := args[0]
	if p := lookPath(name, env["PATH"]); p != "" {
		name = p
	}
	cmd := exec.CommandContext(ctx, name, args[1:]...)
	cmd.Args[0] = args[0]
	cmd.Env, cmd.Dir = list(env), dir
	return cmd
}

func run(ctx context.Context, args []string, env map[string]string, dir, stdin string) (runner.ExecResult, error) {
	var stdout, stderr bytes.Buffer
	cmd := command(ctx, args, env, dir)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(stdin), &stdout, &stderr
	// Its children too, on a timeout.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		return runner.ExecResult{}, ctx.Err()
	}
	res := runner.ExecResult{Stdout: stdout.String(), Stderr: stderr.String()}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		res.Exit = ee.ExitCode()
		return res, nil
	}
	return res, err
}

// running returns an instance that was started.
func (r *Runner) running(ref string) (*instance, error) {
	r.mu.Lock()
	i := r.open[ref]
	r.mu.Unlock()
	if i != nil {
		return i, nil
	}
	if _, err := r.load(ref); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("%s is not running", ref)
}

// Exec runs a command as the user, whichever unprivileged uid req names.
func (r *Runner) Exec(ctx context.Context, ref string, req runner.ExecReq) (runner.ExecResult, error) {
	i, err := r.running(ref)
	if err != nil {
		return runner.ExecResult{}, err
	}
	if req.UID == 0 {
		return runner.ExecResult{}, errRoot
	}
	if len(req.Command) == 0 {
		return runner.ExecResult{}, errors.New("command is required")
	}
	if req.Cwd == "" {
		req.Cwd = i.folder
	}
	return run(ctx, req.Command, r.merged(req.Env), req.Cwd, req.Stdin)
}

// RunIn runs a command as the user in a folder that need not be open.
func (r *Runner) RunIn(ctx context.Context, folder string, req runner.ExecReq) (runner.ExecResult, error) {
	if req.UID == 0 {
		return runner.ExecResult{}, errRoot
	}
	return run(ctx, req.Command, r.merged(req.Env), folder, req.Stdin)
}

// Attach runs an interactive command on a PTY.
func (r *Runner) Attach(ctx context.Context, ref string, req runner.AttachReq, stream io.ReadWriter) (int, error) {
	i, err := r.running(ref)
	if err != nil {
		return -1, err
	}
	if req.UID == 0 {
		return -1, errRoot
	}
	if len(req.Command) == 0 {
		return -1, errors.New("command is required")
	}
	if req.Cwd == "" {
		req.Cwd = i.folder
	}
	env := r.merged(req.Env)
	if env["TERM"] == "" {
		env["TERM"] = "xterm-256color"
	}
	cmd := command(context.Background(), req.Command, env, req.Cwd)
	size := func(w, h int) *pty.Winsize { return &pty.Winsize{Cols: uint16(max(w, 1)), Rows: uint16(max(h, 1))} }
	if req.Width == 0 || req.Height == 0 {
		req.Width, req.Height = 80, 24
	}
	f, err := pty.StartWithSize(cmd, size(req.Width, req.Height))
	if err != nil {
		return -1, err
	}
	defer f.Close()
	exited, controlled := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(controlled)
		for {
			select {
			case <-exited:
				return
			case <-ctx.Done():
				// The shell leads its own process group (StartWithSize).
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP)
				select {
				case <-exited:
				case <-time.After(2 * time.Second):
					_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				}
				return
			case sz, ok := <-req.Resize:
				if !ok {
					req.Resize = nil
					continue
				}
				_ = pty.Setsize(f, size(sz.Width, sz.Height))
			}
		}
	}()
	go func() { _, _ = io.Copy(f, stream) }()
	copied := make(chan struct{})
	go func() { _, _ = io.Copy(stream, f); close(copied) }()
	_ = cmd.Wait()
	close(exited)
	<-controlled // no resize of a closed terminal
	// A program that the shell left running can keep the terminal open.
	select {
	case <-copied:
	case <-time.After(time.Second):
	}
	if ctx.Err() != nil {
		return -1, ctx.Err()
	}
	return cmd.ProcessState.ExitCode(), nil
}

// DialAgent connects to an instance's agent runtime, inside this process.
func (r *Runner) DialAgent(ctx context.Context, ref string) (net.Conn, error) {
	i, err := r.running(ref)
	if err != nil {
		return nil, err
	}
	return i.ln.dial(ctx)
}

func (r *Runner) StopSandbox(ctx context.Context, ref, _ string, _ []harness.Harness) error {
	return r.Stop(ctx, ref)
}

// Stop ends an instance's agents. The folder stays as it is.
func (r *Runner) Stop(_ context.Context, ref string) error {
	r.mu.Lock()
	i := r.open[ref]
	delete(r.open, ref)
	r.mu.Unlock()
	if i == nil {
		_, err := r.load(ref)
		return err
	}
	i.mgr.StopAll()
	return errors.Join(i.tools.Close(), i.srv.Close())
}

func (r *Runner) Start(ctx context.Context, ref string) error {
	return r.StartSandbox(ctx, ref, "", nil)
}

// Delete forgets an instance. It deletes only what Cot kept about it, never
// the folder.
func (r *Runner) Delete(ctx context.Context, ref string) error {
	if err := r.Stop(ctx, ref); err != nil {
		return err
	}
	p, err := r.path(ref)
	if err != nil {
		return err
	}
	return os.RemoveAll(p)
}

func (r *Runner) ListInstances(context.Context) ([]runner.InstanceState, error) {
	es, err := os.ReadDir(r.Dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	out := []runner.InstanceState{}
	for _, e := range es {
		s, err := r.load(e.Name())
		if err != nil {
			continue
		}
		st := "stopped"
		r.mu.Lock()
		if r.open[e.Name()] != nil {
			st = "running"
		}
		r.mu.Unlock()
		out = append(out, runner.InstanceState{Ref: e.Name(), Kind: "sandbox", Status: st, Owner: s.Owner})
	}
	return out, nil
}

func (r *Runner) Preflight(context.Context) (runner.PreflightReport, error) {
	return runner.PreflightReport{}, nil
}

func (r *Runner) Capabilities(context.Context) (runner.Info, error) {
	name, _ := os.Hostname()
	return runner.Info{Name: name, Driver: Driver, OS: runtime.GOOS, Arch: runtime.GOARCH, Labels: []string{}}, nil
}

// Sessions work in folders that belong to the user, so Cot frees nothing here.
func (r *Runner) DiskUsage(context.Context) (map[string]uint64, error) { return nil, nil }
func (r *Runner) Reclaim(context.Context) error                        { return nil }

// Nothing here is isolated, so there is no network policy and no proxy that
// could hold secrets.
func (r *Runner) EnsureNetworkPolicy(context.Context) error                 { return nil }
func (r *Runner) SetEgress(context.Context, string, egress.Policy) error    { return nil }
func (r *Runner) SetSecrets(context.Context, string, []egress.Secret) error { return nil }
func (r *Runner) DetachCredentials(context.Context, string) error           { return nil }
func (r *Runner) DeleteSnapshot(context.Context, string, string) error      { return runner.ErrNotFound }
func (r *Runner) CreateEnvironment(context.Context, runner.CreateEnvironmentReq) error {
	return ErrNoSandboxes
}
func (r *Runner) Snapshot(context.Context, runner.SnapshotReq) (runner.SnapshotResult, error) {
	return runner.SnapshotResult{}, ErrNoSandboxes
}
func (r *Runner) Fork(context.Context, runner.CloneReq) error { return ErrNoSandboxes }
func (r *Runner) Clone(context.Context, runner.CloneReq) (runner.CloneResult, error) {
	return runner.CloneResult{}, ErrNoSandboxes
}
func (r *Runner) AttachCredentials(context.Context, string, string, []harness.Harness) error {
	return nil
}

// There is no vault: agents use the logins the user has on this machine.

var errOwnLogin = errors.New("sessions on this computer use your own logins; sign in with the agent's own command in a terminal")

func (r *Runner) WriteVaultFile(context.Context, string, string, string, []byte) error {
	return errOwnLogin
}
func (r *Runner) ReadVaultFile(context.Context, string, string, string) ([]byte, error) {
	return nil, os.ErrNotExist
}
func (r *Runner) HasVaultFile(context.Context, string, string, string) bool { return false }
func (r *Runner) RemoveVaultHarness(context.Context, string, string) error  { return nil }
func (r *Runner) WipeUserVault(context.Context, string) error               { return nil }
func (r *Runner) ExportVault(context.Context, string, string, []string) (map[string][]byte, error) {
	return map[string][]byte{}, nil
}
func (r *Runner) ImportVault(context.Context, string, string, map[string][]byte) error {
	return errOwnLogin
}

// pipeListener accepts connections made with dial, in this process only.
type pipeListener struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func newPipeListener() *pipeListener {
	return &pipeListener{conns: make(chan net.Conn), done: make(chan struct{})}
}

func (l *pipeListener) dial(ctx context.Context) (net.Conn, error) {
	a, b := net.Pipe()
	select {
	case l.conns <- b:
		return a, nil
	case <-l.done:
		return nil, net.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error { l.once.Do(func() { close(l.done) }); return nil }

func (l *pipeListener) Addr() net.Addr { return pipeAddr{} }

type pipeAddr struct{}

func (pipeAddr) Network() string { return "pipe" }
func (pipeAddr) String() string  { return "agent" }
