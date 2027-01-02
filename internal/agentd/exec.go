package agentd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"

	"github.com/sugetek/cot/internal/proto"
)

// killAfter is how long a command that is stopped has to end by itself.
const killAfter = 2 * time.Second

// maxTyped is how much input waits for a terminal program that reads none.
const maxTyped = 4 << 20

// runCommand serves GET /v1/exec (see proto.ExecUpgrade).
func runCommand(w http.ResponseWriter, r *http.Request) {
	conn, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err := io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: "+proto.ExecUpgrade+"\r\n\r\n"); err != nil {
		return
	}
	var start proto.ExecStart
	typ, p, err := proto.ReadFrame(rw)
	if err != nil || typ != proto.FrameStart || json.Unmarshal(p, &start) != nil {
		return
	}
	_ = conn.SetDeadline(time.Time{})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	in := &input{}
	in.cond.L = &in.mu
	defer in.close()
	if start.TTY {
		in.max = maxTyped
	}
	resize := make(chan proto.ExecSize, 1)
	go func() {
		defer cancel() // the caller left
		for {
			typ, p, err := proto.ReadFrame(rw)
			if err != nil {
				return
			}
			switch typ {
			case proto.FrameData:
				in.add(p)
			case proto.FrameInputEnd:
				in.end()
			case proto.FrameHangup:
				cancel()
			case proto.FrameResize:
				var sz proto.ExecSize
				if json.Unmarshal(p, &sz) != nil {
					continue
				}
				select { // only the last size counts
				case <-resize:
				default:
				}
				resize <- sz
			}
		}
	}()

	out := &proto.FrameWriter{W: conn}
	var code int
	if start.TTY {
		code, err = runTerminal(ctx, cancel, start, in, resize, out)
	} else {
		code, err = runPlain(ctx, start, in, out)
	}
	ex := proto.ExecExit{Code: code}
	if err != nil {
		ex.Error = err.Error()
	}
	b, _ := json.Marshal(ex)
	_ = out.Frame(proto.FrameExit, b)
}

// input keeps what arrived for a command until the command reads it, so that
// one that does not read holds up neither resizes nor a hangup.
type input struct {
	mu     sync.Mutex
	cond   sync.Cond
	b      []byte
	max    int // 0: no limit
	ended  bool
	closed bool
}

func (i *input) add(p []byte) {
	i.mu.Lock()
	defer i.mu.Unlock()
	for i.max > 0 && len(i.b) > i.max && !i.closed {
		i.cond.Wait()
	}
	if !i.closed && !i.ended {
		i.b = append(i.b, p...)
		i.cond.Broadcast()
	}
}

func (i *input) end() {
	i.mu.Lock()
	i.ended = true
	i.cond.Broadcast()
	i.mu.Unlock()
}

func (i *input) close() {
	i.mu.Lock()
	i.closed, i.b = true, nil
	i.cond.Broadcast()
	i.mu.Unlock()
}

func (i *input) Read(p []byte) (int, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	for len(i.b) == 0 && !i.ended && !i.closed {
		i.cond.Wait()
	}
	if len(i.b) == 0 {
		return 0, io.EOF
	}
	n := copy(p, i.b)
	i.b = i.b[n:]
	if len(i.b) == 0 {
		i.b = nil
	}
	i.cond.Broadcast()
	return n, nil
}

// commandFor prepares a command with the rights of its user. A program that
// does not exist gives a nil command and the exit code of a shell.
func commandFor(start proto.ExecStart) (*exec.Cmd, int, error) {
	if len(start.Command) == 0 || start.Command[0] == "" {
		return nil, -1, errors.New("command is required")
	}
	cred, err := credential(start.UID)
	if err != nil {
		return nil, -1, fmt.Errorf("user %d: %w", start.UID, err)
	}
	env := execEnv(start)
	dir := start.Cwd
	if dir == "" {
		dir = env["HOME"]
	}
	if st, err := os.Stat(dir); err != nil {
		return nil, -1, err
	} else if !st.IsDir() {
		return nil, -1, fmt.Errorf("%s is not a folder", dir)
	}
	path := findProgram(start.Command[0], env["PATH"], dir)
	if path == "" {
		return nil, 127, nil
	}
	cmd := &exec.Cmd{Path: path, Args: start.Command, Dir: dir, SysProcAttr: &syscall.SysProcAttr{Credential: cred, Setsid: true}}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	return cmd, 0, nil
}

func execEnv(start proto.ExecStart) map[string]string {
	env := map[string]string{
		"HOME": "/root", "USER": "root", "LANG": "C.UTF-8",
		"PATH": "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
	}
	if start.UID != 0 {
		env["HOME"] = "/home/dev"
	}
	if start.TTY {
		env["TERM"] = "xterm-256color"
	}
	for k, v := range start.Env {
		env[k] = v
	}
	if start.UID != 0 {
		env["USER"] = "dev"
	}
	return env
}

// findProgram looks for a program in the command's own PATH, not the agent's.
func findProgram(name, path, dir string) string {
	if strings.Contains(name, "/") {
		if filepath.IsAbs(name) {
			return name
		}
		return filepath.Join(dir, name)
	}
	for _, d := range filepath.SplitList(path) {
		if !filepath.IsAbs(d) {
			continue
		}
		p := filepath.Join(d, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// startCode is what a shell returns for a program that did not start, or an
// error when it was something else.
func startCode(err error) (int, error) {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return 127, nil
	case errors.Is(err, os.ErrPermission):
		return 126, nil
	}
	return -1, err
}

func exitStatus(cmd *exec.Cmd) int {
	if st, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && st.Signaled() {
		return 128 + int(st.Signal())
	}
	return cmd.ProcessState.ExitCode()
}

func notStarted(w io.Writer, name string, code int) {
	why := "command not found"
	if code == 126 {
		why = "permission denied"
	}
	fmt.Fprintf(w, "%s: %s\n", name, why)
}

func runPlain(ctx context.Context, start proto.ExecStart, in io.Reader, out *proto.FrameWriter) (int, error) {
	stderr := out.Stream(proto.FrameStderr)
	cmd, code, err := commandFor(start)
	if err != nil {
		return code, err
	}
	if cmd != nil {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out.Stream(proto.FrameData), stderr
		// A program that it left running may keep the output open.
		cmd.WaitDelay = time.Second
		err = cmd.Start()
	}
	if cmd == nil || err != nil {
		if err != nil {
			if code, err = startCode(err); err != nil {
				return code, err
			}
		}
		notStarted(stderr, start.Command[0], code)
		return code, nil
	}
	exited := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-exited:
		case <-ctx.Done():
			stopSession(cmd.Process.Pid)
		}
	}()
	_ = cmd.Wait()
	close(exited)
	<-stopped
	return exitStatus(cmd), nil
}

// stopSession ends a command and what it started, also in process groups of
// their own, as timeout(1) makes one.
func stopSession(sid int) {
	signalSession(sid, syscall.SIGTERM)
	for end := time.Now().Add(killAfter); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if len(sessionMembers(sid)) == 0 {
			return
		}
	}
	signalSession(sid, syscall.SIGKILL)
}

func signalSession(sid int, sig syscall.Signal) {
	for _, pid := range sessionMembers(sid) {
		_ = syscall.Kill(pid, sig)
	}
}

// sessionMembers lists the processes of a session that still run.
func sessionMembers(sid int) []int {
	var out []int
	files, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		// pid (name) state ppid pgrp session …; the name may hold anything.
		s := string(b)
		x := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
		if len(x) < 4 || x[0] == "Z" || x[3] != strconv.Itoa(sid) {
			continue
		}
		if pid, err := strconv.Atoi(filepath.Base(filepath.Dir(f))); err == nil {
			out = append(out, pid)
		}
	}
	return out
}

func winsize(cols, rows int) *pty.Winsize {
	if cols <= 0 || rows <= 0 {
		cols, rows = 80, 24
	}
	return &pty.Winsize{Cols: uint16(min(cols, 65535)), Rows: uint16(min(rows, 65535))}
}

func runTerminal(ctx context.Context, cancel func(), start proto.ExecStart, in io.Reader, resize <-chan proto.ExecSize, out *proto.FrameWriter) (int, error) {
	screen := out.Stream(proto.FrameData)
	cmd, code, err := commandFor(start)
	if err != nil {
		return code, err
	}
	if cmd == nil {
		notStarted(screen, start.Command[0], code)
		return code, nil
	}
	f, tty, err := pty.Open()
	if err != nil {
		return -1, err
	}
	defer f.Close()
	_ = pty.Setsize(f, winsize(start.Cols, start.Rows))
	// As after a login, the terminal belongs to its user.
	if c := cmd.SysProcAttr.Credential; c != nil {
		_ = tty.Chown(int(c.Uid), -1)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	cmd.SysProcAttr.Setctty = true
	err = cmd.Start()
	tty.Close()
	if err != nil {
		if code, err = startCode(err); err == nil {
			notStarted(screen, start.Command[0], code)
		}
		return code, err
	}
	exited, controlled := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(controlled)
		for {
			select {
			case <-exited:
				return
			case <-ctx.Done():
				// The shell leads its own process group.
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP)
				select {
				case <-exited:
				case <-time.After(killAfter):
					_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				}
				return
			case sz := <-resize:
				_ = pty.Setsize(f, winsize(sz.Cols, sz.Rows))
			}
		}
	}()
	go func() { _, _ = io.Copy(f, in) }()
	copied := make(chan struct{})
	go func() {
		defer close(copied)
		if _, err := io.Copy(screen, f); errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ECONNRESET) {
			cancel() // the caller left
		}
	}()
	_ = cmd.Wait()
	close(exited)
	<-controlled // no resize of a closed terminal
	// A program that the shell left running can keep the terminal open.
	select {
	case <-copied:
	case <-time.After(time.Second):
	}
	return exitStatus(cmd), nil
}
