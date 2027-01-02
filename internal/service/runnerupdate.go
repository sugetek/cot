package service

import (
	"context"
	"time"

	"github.com/sugetek/cot/internal/runner"
	"github.com/sugetek/cot/internal/store"
)

// A remote runner that is behind cotd's release is asked to install it. This
// happens from the regular check of the runners, once nothing there would be
// cut off by cot-runner restarting. Sandboxes keep running through it.

// The states of store.Runner.Update.
const (
	updateWaiting  = "waiting"  // until the runner is idle
	updateRunning  = "updating" // asked to
	updateFailed   = "failed"
	updateRetry    = time.Hour
	updateTimeout  = 10 * time.Minute
	updateAttempts = 3 // per release, until cotd restarts
)

type runnerUpdate struct {
	target string // cotd's release
	tries  int
	at     time.Time // of the last try
	failed bool      // the runner refused the last one
}

// updateRunner asks an online runner that can to update, if it is behind and
// idle. It gives up after a few tries.
func (s *Service) updateRunner(ctx context.Context, r *store.Runner, c runner.Runner, can bool) {
	x, ok := c.(interface {
		Update(context.Context, string) error
	})
	behind := ReleaseVersion.MatchString(s.Version) && ReleaseVersion.MatchString(r.Version) && newer(s.Version, r.Version)
	cs := s.conns()
	if !ok || !can || !behind {
		cs.mu.Lock()
		delete(cs.updates, r.ID)
		cs.mu.Unlock()
		return
	}
	cs.mu.Lock()
	u := cs.updates[r.ID]
	if u == nil || u.target != s.Version {
		u = &runnerUpdate{target: s.Version}
		cs.updates[r.ID] = u
	}
	due := u.tries < updateAttempts && time.Since(u.at) >= updateRetry
	cs.mu.Unlock()
	if !due || !s.runnerIdle(ctx, r.ID) {
		return
	}
	// Claim the try: checks may run side by side.
	cs.mu.Lock()
	if time.Since(u.at) < updateRetry {
		cs.mu.Unlock()
		return
	}
	u.tries, u.at, u.failed = u.tries+1, time.Now(), false
	cs.mu.Unlock()
	s.Audit.Record(ctx, "system", "runner.update", "runner", r.Name, map[string]any{"from": r.Version, "to": s.Version})
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := x.Update(cctx, s.Version); err != nil {
		s.Log.Warn("update runner", "runner", r.Name, "to", s.Version, "err", err)
		cs.mu.Lock()
		u.failed = true
		cs.mu.Unlock()
	}
}

// updateState is how far the update of a runner that is behind is; empty if
// it does not update itself.
func (s *Service) updateState(id string) string {
	cs := s.conns()
	cs.mu.Lock()
	defer cs.mu.Unlock()
	u := cs.updates[id]
	switch {
	case u == nil:
		return ""
	case u.tries == 0:
		return updateWaiting
	case u.failed || time.Since(u.at) >= updateTimeout:
		return updateFailed
	}
	return updateRunning
}

// runnerIdle reports whether restarting cot-runner on runner id would cut
// nothing off: no build, no session being set up or at work, no terminal.
// A session that waits for an answer keeps waiting in its sandbox.
func (s *Service) runnerIdle(ctx context.Context, id string) bool {
	builds, err := s.Store.ListBuilds(ctx, "", id)
	if err != nil {
		return false
	}
	for _, b := range builds {
		if b.Status == store.BuildBuilding {
			return false
		}
	}
	sbxs, err := s.Store.ListSandboxes(ctx, "")
	if err != nil {
		return false
	}
	for _, x := range sbxs {
		if x.RunnerID != id {
			continue
		}
		if x.Status == store.SandboxProvisioning || s.hasTerminal(x.ID) {
			return false
		}
		es, err := s.Store.ListSessions(ctx, x.ID)
		if err != nil {
			return false
		}
		for _, e := range es {
			if e.Status == store.SessionStarting || e.Status == store.SessionRunning {
				return false
			}
		}
	}
	return true
}
