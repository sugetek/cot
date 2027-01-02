package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/sugetek/cot/internal/authz"
	"github.com/sugetek/cot/internal/ident"
	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/runner"
	"github.com/sugetek/cot/internal/store"
)

// Forks. A session can be copied to try another approach: the fork is a new
// session in a copy of the sandbox, with the files as they are now. The copy is
// for that session only and never becomes a build. Its agent cannot read the
// memory of the first one: like an agent that takes over, it gets a summary.

// ForkReq forks a session.
type ForkReq struct {
	Harness string `json:"harness,omitempty"` // default: the session's agent
}

// ForkSession copies one of the actor's sessions that is not working. The
// session itself does not change, and goes on.
func (s *Service) ForkSession(ctx context.Context, actor *store.User, id string, req ForkReq) (*store.Session, error) {
	e, x, err := s.ownSession(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := authz.Can(actor, authz.SandboxCreate, authz.Resource{}); err != nil {
		return nil, err
	}
	if req.Harness == "" {
		req.Harness = e.HarnessID
	}
	h, err := s.agentHarness(req.Harness)
	if err != nil {
		return nil, err
	}
	if err := s.checkConnected(ctx, actor, h); err != nil {
		return nil, err
	}

	// Neither a turn nor a pause starts while the files are copied.
	defer s.lockWorkspace(x.ID)()
	if e, err = s.Store.GetSession(ctx, id); err != nil {
		return nil, err
	}
	if x, err = s.Store.GetSandboxByID(ctx, x.ID); err != nil {
		return nil, err
	}
	if err := forkable(e, x); err != nil {
		return nil, err
	}
	if _, err := s.usableRunner(ctx, actor, x.RunnerID); err != nil {
		return nil, err
	}
	n, err := s.forkSandbox(ctx, actor, x)
	if err != nil {
		return nil, err
	}

	title := strings.TrimSuffix(e.Title, forkSuffix)
	f := &store.Session{ID: "s" + ident.Random(8), SandboxID: n.ID, OwnerUserID: actor.ID, HarnessID: h.ID, ForkedFrom: e.ID,
		Title: forkTitle(title), Cwd: e.Cwd, Status: store.SessionStarting, Branch: branchName(title, ident.Random(2))}
	if e.ProjectRole == store.RoleThread {
		f.ProjectID, f.ProjectRole = e.ProjectID, e.ProjectRole
	}
	f.ModeID = e.ModeID
	if h.ID == e.HarnessID {
		f.Picks = e.Picks
	}
	if err := s.fillFork(ctx, e, f); err != nil {
		bg := context.WithoutCancel(ctx)
		_ = s.Store.DeleteSession(bg, f.ID)
		s.discardSandbox(bg, n)
		return nil, err
	}
	s.record(ctx, f.ID, proto.KindSystemNotice, proto.TextPayload{Level: "note", Text: "Forked from " + quoted(e.Title) + ". With your first message, the agent gets a summary of the conversation so far."})
	s.Audit.Record(ctx, actor.ID, "session.fork", "session", f.ID, map[string]any{"from": e.ID, "sandbox": n.Name, "harness": h.ID})

	go s.relaunch(context.WithoutCancel(ctx), actor, n, f.ID)
	return s.Store.GetSession(ctx, f.ID)
}

// forkable refuses to copy a session that is in use or has no files of its own.
func forkable(e *store.Session, x *store.Sandbox) error {
	switch {
	case e.Moved != nil:
		return movedErr(e)
	case x.Folder != "":
		return invalid("sessions in a local folder cannot be forked. Start a new one with a separate copy of the folder")
	case !x.Managed:
		return invalid("this session shares its files with others and cannot be forked")
	case e.Status == store.SessionStarting:
		return invalid("the session is still starting; fork it once it is ready")
	case working(e.Status):
		return invalid("the agent is still working. Wait, or stop it first")
	case x.Status == store.SandboxFreed:
		return errFreed()
	case x.Status != store.SandboxRunning && x.Status != store.SandboxStopped:
		return invalid("this session's sandbox is not usable (%s) %s", x.Status, x.Error)
	case e.AgentRef == "":
		return invalid("this session has not started yet; send a message to try again, then fork it")
	}
	return nil
}

// forkSandbox copies sandbox x, on its runner, to a stopped one. The caller
// holds the workspace lock of x.
func (s *Service) forkSandbox(ctx context.Context, actor *store.User, x *store.Sandbox) (*store.Sandbox, error) {
	name := x.Environment
	if name == "" { // deleted
		name = "fork"
	}
	n := &store.Sandbox{ID: ident.Random(8), EnvironmentID: x.EnvironmentID, Environment: x.Environment, BuildID: x.BuildID, RunnerID: x.RunnerID,
		OwnerUserID: actor.ID, Name: name + "-" + nameSuffix(), DriverRef: "sbx-" + ident.Random(6), Status: store.SandboxProvisioning,
		LimitsJSON: x.LimitsJSON, Managed: true, FilesSince: x.Since()}
	for try := 0; ; try++ {
		err := s.freeSlot(ctx, actor, x.ID)
		if err == nil {
			err = s.Store.CreateSandbox(ctx, n, actor.MaxRunningSandboxes)
			if errors.Is(err, store.ErrQuota) && try < 3 {
				continue // another start took the slot
			}
			if errors.Is(err, store.ErrConflict) && try < 3 {
				n.Name = name + "-" + nameSuffix()
				continue
			}
		}
		if errors.Is(err, store.ErrQuota) {
			return nil, fmt.Errorf("%w: you have no room for another running session. Pause this one or another first", store.ErrQuota)
		}
		if err != nil {
			return nil, err
		}
		break
	}
	lim := s.Defaults.Limits
	_ = json.Unmarshal([]byte(x.LimitsJSON), &lim)
	pol, token := s.sandboxEgress(ctx, x), randomToken()
	err := s.Store.SetSandboxAgentToken(ctx, n.ID, token)
	if err == nil {
		err = s.recordEgress(ctx, n, pol)
	}
	if err == nil {
		if err = s.Runner.Fork(ctx, runner.CloneReq{Ref: n.DriverRef, SnapshotRef: x.DriverRef, Owner: actor.ID,
			Creds: s.dirHarnesses(), Limits: lim, Egress: pol, AgentToken: token}); err != nil {
			err = fmt.Errorf("copy the session's files: %w", err)
		}
	}
	if err == nil {
		n.Status = store.SandboxStopped
		err = s.Store.SetSandboxStatus(ctx, n.ID, store.SandboxStopped, "")
	}
	if err != nil {
		s.discardSandbox(context.WithoutCancel(ctx), n)
		return nil, err
	}
	return n, nil
}

// fillFork stores fork f with the repositories and the conversation of e.
func (s *Service) fillFork(ctx context.Context, e, f *store.Session) error {
	repos, err := s.Store.ListSessionRepos(ctx, e.ID)
	if err != nil {
		return err
	}
	var t Transfer
	if err = s.conversation(ctx, &t, e.ID, 0); err != nil {
		return err
	}
	im, err := received(&t)
	if err != nil {
		return err
	}
	if err := s.Store.CreateSession(ctx, f); err != nil {
		return err
	}
	if ro, err := s.Store.MemoryReadOnly(ctx, e.ID); err != nil {
		return err
	} else if ro {
		if err := s.Store.SetMemoryReadOnly(ctx, f.ID); err != nil {
			return err
		}
	}
	if e.Learning == "off" {
		if err := s.Store.SetNoLearning(ctx, f.ID, true); err != nil {
			return err
		}
	}
	for _, r := range repos {
		if err := s.Store.PutSessionRepo(ctx, f.ID, r); err != nil {
			return err
		}
	}
	_, err = s.Store.ImportIntoSession(ctx, f.ID, im)
	return err
}

// forkBranchScript puts repository $1 on new branch $3, at the same commit and
// without touching its files or index, also in the middle of a merge. With
// $4=0, the user did not pick it for the session: it changes only if it left
// base branch $2, so that tools installed as repositories stay as they are.
const forkBranchScript = `set -e
cd "$1"
base=$2 work=$3
cur=$(git symbolic-ref -q --short HEAD) || cur=
[ "$cur" != "$work" ] || exit 0
if [ -z "$cur" ]; then
  for d in rebase-merge rebase-apply; do
    [ ! -e "$(git rev-parse --git-path $d)" ] || { echo rebase; exit 0; }
  done
fi
if [ "$4" = 0 ]; then
  [ -n "$base" ] || base=$(git symbolic-ref -q --short refs/remotes/origin/HEAD | sed 's#^origin/##')
  [ -n "$cur" ] && [ "$cur" != "$base" ] || exit 0
fi
if git rev-parse -q --verify HEAD >/dev/null; then git update-ref "refs/heads/$work" HEAD; fi
git symbolic-ref -m "fork: moving from ${cur:-a detached HEAD} to $work" HEAD "refs/heads/$work"`

// forkBranches gives a fork branches of its own, so that it never pushes to
// those of the session it comes from. It is safe to repeat.
func (s *Service) forkBranches(ctx context.Context, owner *store.User, x *store.Sandbox, e *store.Session) error {
	repos, err := s.knownRepos(ctx, x, e.ID)
	if err != nil {
		return fmt.Errorf("look for repositories: %w", err)
	}
	for _, r := range repos {
		picked := "0"
		if r.Picked {
			picked = "1"
		}
		out, err := s.git(ctx, owner, x, time.Minute, forkBranchScript, r.Path, r.BaseBranch, e.Branch, picked)
		if err != nil {
			return fmt.Errorf("make a branch in %s: %w", r.Path, err)
		}
		if strings.TrimSpace(out) == "rebase" {
			s.record(ctx, e.ID, proto.KindSystemNotice, proto.TextPayload{Level: "warn",
				Text: path.Base(r.Path) + " is in the middle of a rebase, so Cot made no new branch there. Finish the rebase and create a branch before you push."})
		}
	}
	return nil
}

const forkSuffix = " (fork)"

func forkTitle(title string) string {
	if title == "" {
		return ""
	}
	if r := []rune(title); len(r)+len(forkSuffix) > 200 {
		title = string(r[:200-len(forkSuffix)])
	}
	return title + forkSuffix
}

func quoted(title string) string {
	if title == "" {
		return "another session"
	}
	return "“" + title + "”"
}
