package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/runner"
	"github.com/sugetek/cot/internal/store"
)

// Startup scripts (FR-1.3) prepare what a project needs, such as its packages.
// They run once, before the agent first does, and not when a paused session
// resumes: its files are still there, and the next message should not wait.

const maxStartupTimeout = 30 * time.Minute

// /dev/shm is emptied when the sandbox stops, so what is there tells how far the
// script got since the last boot. The log goes to disk: programs that the script
// leaves running keep writing to it.
const startupDir = "/dev/shm/cot-startup"
const startupLog = "/tmp/cot-startup.log"

// These succeed if there is nothing to run: for new files once the script is
// done, for others unless it was stopped halfway.
const startupDoneScript = `[ -e "$1/done" ]`
const startupNotHalfwayScript = `[ -e "$1/done" ] || [ ! -d "$1" ]`

// startupScript runs the script on stdin with time limit $2 in directory $3.
const startupScript = `dir=$1 limit=$2 log=$4
mkdir -p "$dir" || exit 1
# Left over from a start that was stopped halfway.
[ ! -s "$dir/pid" ] || kill -TERM -- "-$(cat "$dir/pid")" 2>/dev/null
cat >"$dir/script"
cd "$3" 2>/dev/null || cd
# Docker may still be starting.
if grep -q docker "$dir/script" && command -v docker >/dev/null && [ -d /run/systemd/system ]; then
  n=0; while [ $n -lt 30 ] && ! docker info >/dev/null 2>&1; do n=$((n+1)); sleep 1; done
fi
shell=sh; ! command -v bash >/dev/null || shell=bash
timeout -k 10 "$limit" "$shell" -l "$dir/script" >"$log" 2>&1 </dev/null &
echo $! >"$dir/pid"
wait $!; code=$?
rm -f "$dir/pid"; : >"$dir/done"
[ $code = 0 ] || tail -c 1500 "$log"
exit $code`

// runStartup runs the startup script of the sandbox's environment if the
// session's files are new, or if it was stopped halfway. A failing script is
// reported, but the session goes on: the agent may be able to fix it.
func (s *Service) runStartup(ctx context.Context, owner *store.User, x *store.Sandbox, e *store.Session, newFiles bool) error {
	if x.EnvironmentID == "" {
		return nil
	}
	t, err := s.Store.GetEnvironment(ctx, x.EnvironmentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil || t.StartupScript == "" {
		return err
	}
	sh := func(script string, args ...string) []string {
		return append([]string{"sh", "-c", script, "sh"}, args...)
	}
	check := startupNotHalfwayScript
	if newFiles {
		check = startupDoneScript
	}
	done, err := s.execIn(ctx, x, runner.ExecReq{Command: sh(check, startupDir), UID: 1000, Cwd: home})
	if err != nil {
		return err
	}
	if done.Exit == 0 {
		return nil
	}
	s.record(ctx, e.ID, proto.KindSystemNotice, proto.TextPayload{Text: "Running the startup script…", Level: "info"})
	env := s.sandboxEnv(ctx, owner, x)
	env["COT_FIRST_START"] = "0"
	if e.AgentRef == "" && e.ForkedFrom == "" { // a fork has what the first start made
		env["COT_FIRST_START"] = "1"
	}
	stop := s.followLog(ctx, func(ctx context.Context, req runner.ExecReq) (runner.ExecResult, error) { return s.execIn(ctx, x, req) }, 1000, startupLog, func(m string) { s.publishSetupOutput(e.ID, m) }, func(m string) string { return s.redact(env, m) })
	defer stop()
	// A little longer than the script's own limit, which ends it cleanly.
	rctx, cancel := context.WithTimeout(ctx, time.Duration(t.StartupTimeout)*time.Second+time.Minute)
	defer cancel()
	res, err := s.execIn(rctx, x, runner.ExecReq{
		Command: sh(startupScript, startupDir, strconv.Itoa(t.StartupTimeout), e.Cwd, startupLog), UID: 1000, Cwd: home, Env: env, Stdin: t.StartupScript + "\n"})
	if ctx.Err() != nil {
		return ctx.Err() // stopped by the user
	}
	why := ""
	switch {
	case err != nil:
		s.Log.Warn("startup script", "session", e.ID, "err", err)
		why = "could not be run"
	case res.Exit == 124 || res.Exit == 137:
		why = fmt.Sprintf("did not finish within %s and was stopped", time.Duration(t.StartupTimeout)*time.Second)
	case res.Exit != 0:
		why = fmt.Sprintf("failed with exit code %d", res.Exit)
	default:
		return nil
	}
	text := "The startup script " + why + ". The session continues without it. Full output: " + startupLog
	if out := strings.TrimSpace(strings.ToValidUTF8(res.Stdout, "")); out != "" {
		text += "\n\n" + s.redact(env, out)
	}
	s.record(ctx, e.ID, proto.KindSystemNotice, proto.TextPayload{Text: text, Level: "warn"})
	return nil
}
