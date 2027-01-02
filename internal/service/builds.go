package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/sugetek/cot/internal/harness"
	"github.com/sugetek/cot/internal/ident"
	"github.com/sugetek/cot/internal/runner"
	"github.com/sugetek/cot/internal/store"
)

// Builds. Each runner builds an environment the first time a session needs it
// there: a container from the base image in which the setup script ran,
// stopped and snapshotted. Sessions clone that snapshot until the setup script
// changes. Agents are added to a build when a session first needs them, so
// that only that session waits for the install.

// DefaultBaseImage is what every build starts from.
const DefaultBaseImage = "debian/13"

// buildFormat changes when builds made by older code must not be used.
const buildFormat = "1"

// agentMaxAge is how long an agent installed in a build is used before it is
// installed again, to pick up new versions.
const agentMaxAge = 7 * 24 * time.Hour

// installTimeout ends an agent install that hangs. Every session that needs
// the build waits for it.
const installTimeout = 10 * time.Minute

// buildKey names what a build is made from.
func buildKey(t *store.Environment) string {
	sum := sha256.Sum256([]byte(buildFormat + "\n" + t.SetupScript))
	return hex.EncodeToString(sum[:])
}

func (s *Service) baseImage() string {
	if s.BaseImage != "" {
		return s.BaseImage
	}
	return DefaultBaseImage
}

// BuildError is a setup script or agent install that failed in a build.
type BuildError struct {
	Environment string
	What        string // what failed, as a sentence
	Output      string // the end of its output
}

func (e *BuildError) Error() string {
	msg := e.What
	if e.Output != "" {
		msg += "\n\n" + e.Output
	}
	return msg + "\n\nFix it in Settings → Environments → " + e.Environment + ", then start a new session."
}

// withBuild calls use with a ready build of environment t on runner runnerID
// with agent h in it (h.ID "" for none), making or updating it if needed. One
// build per runner and environment happens at a time, and use runs before the
// next, so that no build is replaced while it is cloned. Sessions that need a
// build wait for it and then use it. say reports progress.
func (s *Service) withBuild(ctx context.Context, t *store.Environment, runnerID string, h harness.Harness, say func(string), use func(*store.Build) error) error {
	defer s.lockWorkspace("build/" + runnerID + "/" + t.ID)()
	key := buildKey(t)
	builds, err := s.Store.ListBuilds(ctx, t.ID, runnerID)
	if err != nil {
		return err
	}
	var b *store.Build
	for _, x := range builds {
		if x.Key == key && x.Status == store.BuildReady {
			b = x
			break
		}
	}
	if b == nil {
		say("Setting up " + t.Name + " (the first session after a change to its setup script waits for this)…")
		if err = s.overDrops(ctx, runnerID, say, func() error {
			b, err = s.build(ctx, t, runnerID, key)
			return err
		}); err != nil {
			return err
		}
		s.dropOldBuilds(ctx, t.ID, runnerID, b.ID)
	}
	if h.ID != "" && h.Installable() && !agentFresh(b, h.ID) {
		say("Installing " + h.DisplayName + " in " + t.Name + "…")
		if err := s.overDrops(ctx, runnerID, say, func() error { return s.addAgent(ctx, t, b, h) }); err != nil {
			return err
		}
	}
	_ = s.Store.TouchBuild(ctx, b.ID)
	return use(b)
}

// The connection to a remote runner can drop for a moment, for example when a
// load balancer in front of cotd closes it. The runner connects again by
// itself, usually within seconds.
var (
	runnerBack      = 30 * time.Second // how long to wait for that
	runnerBackCheck = time.Second
)

// overDrops runs f, a step on a runner that can be repeated, again if the
// connection to the runner dropped during it.
func (s *Service) overDrops(ctx context.Context, runnerID string, say func(string), f func() error) error {
	for try := 1; ; try++ {
		err := f()
		if try == 3 || !errors.Is(err, runner.ErrUnreachable) || !s.awaitRunner(ctx, runnerID) {
			return err
		}
		s.Log.Warn("the connection to the runner dropped during a build; trying again", "runner", runnerID, "err", err)
		say("The connection to the machine dropped. Trying again…")
	}
}

// awaitRunner waits until a remote runner answers, and says whether it does.
func (s *Service) awaitRunner(ctx context.Context, id string) bool {
	if s.Pool == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, runnerBack)
	defer cancel()
	for {
		if r, err := s.Pool.Get(id); err == nil {
			if _, err := r.Capabilities(ctx); err == nil {
				return true
			}
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(runnerBackCheck):
		}
	}
}

func agentFresh(b *store.Build, id string) bool {
	at, err := time.Parse(time.RFC3339, b.Agents[id])
	return err == nil && time.Since(at) < agentMaxAge
}

const setupLog = "/var/tmp/cot-setup.log"

// setupRun runs the setup script from a file, so that commands that read
// stdin do not eat it, with time limit $1. It merges its output into log $2,
// which is followed while it runs, and prints it at the end.
const setupRun = `f=/var/tmp/cot-setup.sh
cat >"$f"
cd /root
timeout -k 10 "$1" bash -l "$f" </dev/null >"$2" 2>&1; code=$?
rm -f "$f"
cat "$2"; rm -f "$2"
exit $code`

// build makes a build of t on a runner. A failed build is deleted.
func (s *Service) build(ctx context.Context, t *store.Environment, runnerID, key string) (_ *store.Build, err error) {
	b := &store.Build{ID: ident.Random(8), EnvironmentID: t.ID, RunnerID: runnerID, Key: key, Status: store.BuildBuilding,
		DriverRef: "bld-" + ident.Random(6)}
	if err := s.Store.CreateBuild(ctx, b); err != nil {
		return nil, err
	}
	start := time.Now()
	defer func() {
		if err == nil {
			s.Audit.Record(ctx, "system", "environment.build", "environment", t.Name, map[string]any{"runner": runnerID, "seconds": int(time.Since(start).Seconds())})
			return
		}
		bg := context.WithoutCancel(ctx)
		if errors.Is(err, runner.ErrUnreachable) {
			s.awaitRunner(ctx, runnerID) // or the build stays there
		}
		if derr := s.Runner.Delete(bg, b.DriverRef); derr != nil && !errors.Is(derr, runner.ErrNotFound) {
			s.Log.Warn("delete failed build", "build", b.DriverRef, "err", derr)
		}
		_ = s.Store.DeleteBuild(bg, b.ID)
		s.Audit.Record(bg, "system", "environment.build_failed", "environment", t.Name, map[string]any{"runner": runnerID, "error": truncate(err.Error(), 500)})
	}()
	if err := s.Runner.CreateEnvironment(ctx, runner.CreateEnvironmentReq{Runner: runnerID, Ref: b.DriverRef, Image: s.baseImage()}); err != nil {
		return nil, fmt.Errorf("start a build of %s: %w", t.Name, err)
	}
	if strings.TrimSpace(t.SetupScript) != "" {
		var live func(string)
		if f, ok := ctx.Value(liveKey{}).(func(string)); ok {
			live = f
		}
		stop := s.followLog(ctx, func(ctx context.Context, req runner.ExecReq) (runner.ExecResult, error) {
			return s.Runner.Exec(ctx, b.DriverRef, req)
		}, 0, setupLog, live, func(m string) string { return m })
		res, err := s.Runner.Exec(ctx, b.DriverRef, runner.ExecReq{
			Command: []string{"sh", "-c", setupRun, "sh", strconv.Itoa(t.SetupTimeout), setupLog},
			Env:     map[string]string{"DEBIAN_FRONTEND": "noninteractive"},
			Stdin:   t.SetupScript + "\n",
		})
		stop()
		if err != nil {
			return nil, fmt.Errorf("run the setup script of %s: %w", t.Name, err)
		}
		if res.Exit != 0 {
			what := fmt.Sprintf("The setup script of %s failed with exit code %d.", t.Name, res.Exit)
			if res.Exit == 124 || res.Exit == 137 {
				what = fmt.Sprintf("The setup script of %s did not finish within %s and was stopped.", t.Name, time.Duration(t.SetupTimeout)*time.Second)
			}
			return nil, &BuildError{Environment: t.Name, What: what, Output: tail(res.Stdout+res.Stderr, 3000)}
		}
	}
	if err := s.snapshotBuild(ctx, t, b, "s1"); err != nil {
		return nil, err
	}
	return b, nil
}

// snapshotBuild stops a build, snapshots it as label, scans the snapshot and
// makes it the one that sessions clone.
func (s *Service) snapshotBuild(ctx context.Context, t *store.Environment, b *store.Build, label string) error {
	if err := s.Runner.Stop(ctx, b.DriverRef); err != nil {
		return fmt.Errorf("stop the build of %s: %w", t.Name, err)
	}
	if _, err := s.Runner.Snapshot(ctx, runner.SnapshotReq{EnvironmentRef: b.DriverRef, Label: label}); err != nil {
		var se *runner.ScanError
		if errors.As(err, &se) {
			var paths []string
			for _, f := range se.Findings {
				paths = append(paths, f.Path+" ("+f.Why+")")
			}
			return &BuildError{Environment: t.Name, What: "The setup script of " + t.Name + " left credentials behind, which no environment may hold:",
				Output: strings.Join(paths, "\n")}
		}
		return fmt.Errorf("snapshot the build of %s: %w", t.Name, err)
	}
	old := b.Snapshot
	b.Snapshot, b.Status = label, store.BuildReady
	if err := s.Store.SaveBuild(ctx, b); err != nil {
		return err
	}
	if old != "" && old != label {
		// Clones do not depend on the snapshot they came from.
		if err := s.Runner.DeleteSnapshot(ctx, b.DriverRef, old); err != nil {
			s.Log.Warn("delete old build snapshot", "build", b.DriverRef, "snapshot", old, "err", err)
		}
	}
	return nil
}

// addAgent installs an agent in a build and snapshots it again.
func (s *Service) addAgent(ctx context.Context, t *store.Environment, b *store.Build, h harness.Harness) error {
	// If the connection to the runner dropped during an install, the build
	// still runs, and so does that install. Two at once break each other.
	if err := s.Runner.Stop(ctx, b.DriverRef); err != nil {
		return fmt.Errorf("stop the build of %s: %w", t.Name, err)
	}
	if err := s.Runner.Start(ctx, b.DriverRef); err != nil {
		return fmt.Errorf("start the build of %s: %w", t.Name, err)
	}
	// The command has the limit itself, which ends it cleanly. The one here is
	// for a runner that never answers.
	ectx, cancel := context.WithTimeout(ctx, installTimeout+time.Minute)
	defer cancel()
	res, err := s.Runner.Exec(ectx, b.DriverRef, runner.ExecReq{
		Command: []string{"timeout", "-k", "10", strconv.Itoa(int(installTimeout.Seconds())), "bash", "-s", "--", h.ID},
		Stdin:   harness.InstallScript, Cwd: "/root"})
	if ectx.Err() != nil && ctx.Err() == nil {
		res, err = runner.ExecResult{Exit: 124}, nil
	}
	if err == nil && res.Exit != 0 {
		what := "Installing " + h.DisplayName + " in " + t.Name + " failed."
		if res.Exit == 124 || res.Exit == 137 {
			what = fmt.Sprintf("Installing %s in %s did not finish within %s and was stopped.", h.DisplayName, t.Name, installTimeout)
		}
		err = &BuildError{Environment: t.Name, What: what, Output: tail(res.Stdout+res.Stderr, 1500)}
	}
	if err != nil {
		_ = s.Runner.Stop(context.WithoutCancel(ctx), b.DriverRef)
		var be *BuildError
		if errors.As(err, &be) {
			return err
		}
		return fmt.Errorf("install %s: %w", h.DisplayName, err)
	}
	next := "s" + strconv.Itoa(snapshotNumber(b.Snapshot)+1)
	// An earlier try may have made it before its connection dropped.
	if err := s.Runner.DeleteSnapshot(ctx, b.DriverRef, next); err != nil {
		return fmt.Errorf("delete an unfinished snapshot of %s: %w", t.Name, err)
	}
	if b.Agents == nil {
		b.Agents = map[string]string{}
	}
	prev := b.Agents[h.ID]
	b.Agents[h.ID] = time.Now().UTC().Format(time.RFC3339)
	if err := s.snapshotBuild(ctx, t, b, next); err != nil {
		if prev == "" {
			delete(b.Agents, h.ID)
		} else {
			b.Agents[h.ID] = prev
		}
		return err
	}
	return nil
}

func snapshotNumber(label string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(label, "s"))
	return n
}

// dropOldBuilds deletes the builds of an environment on a runner but keep.
func (s *Service) dropOldBuilds(ctx context.Context, environmentID, runnerID, keep string) {
	builds, err := s.Store.ListBuilds(ctx, environmentID, runnerID)
	if err != nil {
		return
	}
	for _, b := range builds {
		if b.ID != keep {
			s.deleteBuild(ctx, b)
		}
	}
}

func (s *Service) deleteBuild(ctx context.Context, b *store.Build) {
	if err := s.Runner.Delete(ctx, b.DriverRef); err != nil && !errors.Is(err, runner.ErrNotFound) {
		// The runner may be offline: the row goes, and so does the instance
		// when Reconcile finds it.
		s.Log.Warn("delete build", "build", b.DriverRef, "err", err)
	}
	_ = s.Store.DeleteBuild(ctx, b.ID)
}

func tail(s string, n int) string {
	s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
	if len(s) > n {
		s = "…" + s[len(s)-n:]
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
