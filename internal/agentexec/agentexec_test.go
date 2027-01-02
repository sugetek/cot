package agentexec

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sugetek/cot/internal/agentd"
	"github.com/sugetek/cot/internal/runner"
)

func serve(t *testing.T, h http.Handler, token string) Agent {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	addr := srv.Listener.Addr().String()
	return Agent{Token: token, Dial: func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", addr)
	}}
}

func agent(t *testing.T) Agent {
	if runtime.GOOS != "linux" {
		t.Skip("the agent runs on Linux")
	}
	return serve(t, (&agentd.Server{Token: "secret", Commands: true}).Handler(), "secret")
}

func req(t *testing.T, script string) runner.ExecReq {
	return runner.ExecReq{Command: []string{"sh", "-c", script}, UID: uint32(os.Getuid()), Cwd: t.TempDir()}
}

func TestExec(t *testing.T) {
	a, ctx := agent(t), context.Background()
	t.Setenv("AGENT_OWN", "x")
	r := req(t, `cat; echo err >&2; echo "$A|$AGENT_OWN|$PWD"; exit 7`)
	r.Env = map[string]string{"A": "b c"}
	r.Stdin = "in\xff\n"
	res, err := a.Exec(ctx, r)
	if err != nil || res.Exit != 7 || res.Stderr != "err\n" || res.Stdout != "in\xff\nb c||"+r.Cwd+"\n" {
		t.Fatalf("%+v %v", res, err)
	}

	// More than fits in pipes and frames, both ways.
	big := strings.Repeat("0123456789abcde\n", 600<<10)
	r = req(t, "cat")
	r.Stdin = big
	if res, err = a.Exec(ctx, r); err != nil || res.Stdout != big {
		t.Fatalf("%d bytes %v", len(res.Stdout), err)
	}
	// A command that reads none of it.
	r.Command = []string{"true"}
	if res, err = a.Exec(ctx, r); err != nil || res.Exit != 0 {
		t.Fatalf("%+v %v", res, err)
	}

	r = req(t, "kill -9 $$")
	if res, err = a.Exec(ctx, r); err != nil || res.Exit != 137 {
		t.Fatalf("killed: %+v %v", res, err)
	}
	r.Command = []string{"no-such-program"}
	if res, err = a.Exec(ctx, r); err != nil || res.Exit != 127 {
		t.Fatalf("missing program: %+v %v", res, err)
	}
	r.Cwd += "/gone"
	if _, err = a.Exec(ctx, r); err == nil || errors.Is(err, ErrUnavailable) {
		t.Fatalf("missing folder: %v", err)
	}

	// What it leaves running does not hold up the answer, and lives on.
	r = req(t, "sleep 1.5 && touch done & echo started")
	start := time.Now()
	if res, err = a.Exec(ctx, r); err != nil || res.Stdout != "started\n" || time.Since(start) > 1400*time.Millisecond {
		t.Fatalf("background: %+v %v after %s", res, err, time.Since(start))
	}
	eventually(t, "the background program ended", func() bool { return exists(filepath.Join(r.Cwd, "done")) })
}

func TestExecAtOnce(t *testing.T) {
	a := agent(t)
	var wg sync.WaitGroup
	for i := range 32 {
		r := req(t, fmt.Sprintf("echo %d", i))
		wg.Go(func() {
			res, err := a.Exec(context.Background(), r)
			if err != nil || res.Stdout != fmt.Sprintln(i) {
				t.Errorf("%d: %+v %v", i, res, err)
			}
		})
	}
	wg.Wait()
}

func TestExecCancel(t *testing.T) {
	a := agent(t)
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	// timeout(1) leaves the process group; the rest gets time to clean up.
	r := req(t, `trap 'touch cleaned; exit' TERM; timeout 60 sh -c 'echo $$ > pid; exec sleep 60' & wait`)
	start := time.Now()
	if _, err := a.Exec(ctx, r); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 2*time.Second {
		t.Fatalf("%v after %s", err, time.Since(start))
	}
	pid, err := os.ReadFile(filepath.Join(r.Cwd, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the command was stopped", func() bool {
		b, err := os.ReadFile("/proc/" + strings.TrimSpace(string(pid)) + "/stat")
		return (err != nil || strings.Contains(string(b), ") Z ")) && exists(filepath.Join(r.Cwd, "cleaned"))
	})
}

func TestUnavailable(t *testing.T) {
	ctx := context.Background()
	r := req(t, "true")
	old := serve(t, (&agentd.Server{Token: "secret"}).Handler(), "secret")
	wrong := agent(t)
	wrong.Token = "other"
	down := Agent{Dial: func(context.Context) (net.Conn, error) { return nil, errors.New("down") }}
	for name, a := range map[string]Agent{"old": old, "wrong token": wrong, "down": down} {
		if _, err := a.Exec(ctx, r); !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

type screen struct {
	io.Reader
	mu  sync.Mutex
	out strings.Builder
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.out.Write(p)
}

func (s *screen) has(x string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Contains(s.out.String(), x)
}

func TestAttach(t *testing.T) {
	a := agent(t)
	pr, pw := io.Pipe()
	scr := &screen{Reader: pr}
	resize := make(chan runner.WindowSize, 1)
	r := runner.AttachReq{Command: []string{"sh"}, UID: uint32(os.Getuid()), Cwd: t.TempDir(),
		Env: map[string]string{"PS1": "> "}, Width: 91, Height: 17, Resize: resize}
	type end struct {
		code int
		err  error
	}
	ended := make(chan end, 1)
	go func() {
		code, err := a.Attach(context.Background(), r, scr)
		ended <- end{code, err}
	}()
	io.WriteString(pw, "stty size; echo $TERM; tty\n")
	eventually(t, "a terminal of the right size", func() bool {
		return scr.has("17 91") && scr.has("xterm-256color") && scr.has("/dev/pts/")
	})
	resize <- runner.WindowSize{Width: 120, Height: 40}
	eventually(t, "the new size", func() bool {
		io.WriteString(pw, "stty size\n")
		return scr.has("40 120")
	})
	io.WriteString(pw, "exit 5\n")
	if e := <-ended; e.code != 5 || e.err != nil {
		t.Fatalf("%+v", e)
	}

	// Hanging up: the shell gets SIGHUP and its time to save.
	ctx, cancel := context.WithCancel(context.Background())
	scr = &screen{Reader: pr}
	r.Resize = nil
	r.Command = []string{"sh", "-c", `trap 'sleep 0.3; touch saved; exit' HUP; echo ready; while :; do sleep 0.05; done`}
	go func() {
		code, err := a.Attach(ctx, r, scr)
		ended <- end{code, err}
	}()
	eventually(t, "the program", func() bool { return scr.has("ready") })
	cancel()
	if e := <-ended; !errors.Is(e.err, context.Canceled) || !exists(filepath.Join(r.Cwd, "saved")) {
		t.Fatalf("%+v", e)
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(6 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("not seen: %s", what)
}
