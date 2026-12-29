package host

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tuanna-hsp/cot/internal/runner"
)

func newRunner(t *testing.T) (*Runner, string) {
	t.Helper()
	if os.Getuid() == 0 {
		t.Skip("local mode does not run as root")
	}
	folder := t.TempDir()
	r := &Runner{Dir: filepath.Join(t.TempDir(), "sessions"), Env: map[string]string{"PATH": os.Getenv("PATH"), "HOME": t.TempDir(), "FROM_USER": "yes"}}
	if err := r.OpenFolder(context.Background(), "dir-1", "alice", folder, "tok"); err != nil {
		t.Fatal(err)
	}
	return r, folder
}

func TestExec(t *testing.T) {
	r, folder := newRunner(t)
	ctx := context.Background()
	res, err := r.Exec(ctx, "dir-1", runner.ExecReq{UID: 1000, Stdin: "in", Env: map[string]string{"X": "1"},
		Command: []string{"sh", "-c", `pwd -P; cat; echo " $X $FROM_USER"; echo oops >&2; exit 7`}})
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(folder)
	if res.Stdout != real+"\nin 1 yes\n" || res.Stderr != "oops\n" || res.Exit != 7 {
		t.Errorf("%+v", res)
	}
	if _, err := r.Exec(ctx, "dir-1", runner.ExecReq{Command: []string{"id"}}); err == nil {
		t.Error("ran a command as root")
	}
	if _, err := r.Exec(ctx, "dir-2", runner.ExecReq{UID: 1000, Command: []string{"id"}}); !errors.Is(err, runner.ErrNotFound) {
		t.Errorf("unknown instance: %v", err)
	}
	// A timeout ends the children too.
	mark := filepath.Join(folder, "late")
	tctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if _, err := r.Exec(tctx, "dir-1", runner.ExecReq{UID: 1000, Command: []string{"sh", "-c", `(sleep 1; touch late) & wait`}}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("timeout: %v", err)
	}
	time.Sleep(1200 * time.Millisecond)
	if _, err := os.Stat(mark); err == nil {
		t.Error("a child outlived its command")
	}
}

func TestDeleteKeepsFolder(t *testing.T) {
	r, folder := newRunner(t)
	ctx := context.Background()
	file := filepath.Join(folder, "work.txt")
	if err := os.WriteFile(file, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Another cotd process finds the instance again, stopped.
	again := &Runner{Dir: r.Dir, Env: r.Env}
	is, err := again.ListInstances(ctx)
	if err != nil || len(is) != 1 || is[0].Status != "stopped" || is[0].Owner != "alice" {
		t.Fatalf("%+v %v", is, err)
	}
	if err := again.StartSandbox(ctx, "dir-1", "alice", nil); err != nil {
		t.Fatal(err)
	}
	if err := again.Delete(ctx, "dir-1"); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "mine" {
		t.Errorf("the user's file: %q %v", b, err)
	}
	if is, _ := again.ListInstances(ctx); len(is) != 0 {
		t.Errorf("still there: %+v", is)
	}
	for _, ref := range []string{"", "..", "../x", "a/b"} {
		if err := again.Delete(ctx, ref); err == nil {
			t.Errorf("deleted %q", ref)
		}
	}
	if err := again.OpenFolder(ctx, "dir-3", "alice", filepath.Join(folder, "gone"), "t"); err == nil {
		t.Error("opened a folder that is not there")
	}
}

func TestLookPathIgnoresRelative(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	if p := lookPath("claude", ".::bin"); p != "" {
		t.Errorf("found %s in a relative PATH entry", p)
	}
	if p := lookPath("claude", "."+":"+dir); p != filepath.Join(dir, "claude") {
		t.Errorf("got %q", p)
	}
}

type term struct {
	io.Reader
	mu  sync.Mutex
	out bytes.Buffer
}

func (t *term) Write(p []byte) (int, error) { t.mu.Lock(); defer t.mu.Unlock(); return t.out.Write(p) }
func (t *term) String() string              { t.mu.Lock(); defer t.mu.Unlock(); return t.out.String() }

func TestAttach(t *testing.T) {
	r, _ := newRunner(t)
	in, keys := io.Pipe()
	tt := &term{Reader: in}
	resize := make(chan runner.WindowSize, 1)
	type result struct {
		code int
		err  error
	}
	start := func(ctx context.Context, cmd ...string) chan result {
		done := make(chan result, 1)
		go func() {
			c, err := r.Attach(ctx, "dir-1", runner.AttachReq{UID: 1000, Command: cmd, Width: 100, Height: 30, Resize: resize}, tt)
			done <- result{c, err}
		}()
		return done
	}
	wait := func(want string) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); !strings.Contains(tt.String(), want); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("no %q in %q", want, tt.String())
			}
		}
	}
	done := start(context.Background(), "sh", "-c", `stty size; read a; stty size; exit 3`)
	wait("30 100")
	resize <- runner.WindowSize{Width: 120, Height: 40}
	time.Sleep(100 * time.Millisecond)
	_, _ = keys.Write([]byte("x\n"))
	wait("40 120")
	if res := <-done; res.code != 3 || res.err != nil {
		t.Errorf("%+v", res)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done = start(ctx, "sh", "-c", `echo ready; sleep 60`)
	wait("ready")
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("the terminal did not hang up")
	}
}
