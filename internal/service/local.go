package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/sugetek/cot/internal/authz"
	"github.com/sugetek/cot/internal/carry"
	"github.com/sugetek/cot/internal/harness"
	"github.com/sugetek/cot/internal/ident"
	"github.com/sugetek/cot/internal/runner"
	"github.com/sugetek/cot/internal/store"
)

// Local sessions (cotd --local) work in a folder of this machine, as the user
// who runs cotd and with that user's own logins and Git setup. There is no
// sandbox. The folder is the user's: Cot does not switch its branches, write
// skills to the user's home, or delete anything in it.

// Folders is the runner of local sessions (package driver/host). It is apart
// from runner.Runner so that no remote runner is ever given a path.
type Folders interface {
	OpenFolder(ctx context.Context, ref, owner, folder, token string) error
	// RunIn runs a command in a folder that need not be open.
	RunIn(ctx context.Context, folder string, req runner.ExecReq) (runner.ExecResult, error)
}

// checkFolder validates the folder of a new session and returns its real path.
func checkFolder(p string) (string, error) {
	if p == "" {
		return "", invalid("choose the folder to work in")
	}
	home, _ := os.UserHomeDir()
	if rest, ok := strings.CutPrefix(p, "~"); ok && home != "" && (rest == "" || rest[0] == '/') {
		p = home + rest
	}
	if !filepath.IsAbs(p) || strings.ContainsRune(p, 0) {
		return "", invalid("give the full path of the folder, such as ~/code/myapp")
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", invalid("cannot open the folder %s; check that it exists", p)
	}
	if st, err := os.Stat(real); err != nil || !st.IsDir() {
		return "", invalid("%s is not a folder", p)
	}
	if h, err := filepath.EvalSymlinks(home); real == "/" || (err == nil && real == h) {
		return "", invalid("choose a project folder, not your whole home folder or disk")
	}
	return real, nil
}

// checkPlace checks that a new session names a folder if, and only if, this
// is a local cotd.
func (s *Service) checkPlace(req *StartSessionReq) error {
	if s.Folders == nil {
		if req.Folder != "" || req.Worktree || req.Base != "" {
			return invalid("this Cot server cannot open folders of your computer; pick a repository instead")
		}
		return nil
	}
	if len(req.Repos) > 0 || req.Environment != "" || req.Cwd != "" {
		return invalid("a session on this computer works in a folder, without an environment or picked repositories")
	}
	if req.Base != "" && !req.Worktree {
		return invalid("Cot does not switch the branch of your folder; choose a worktree to start from another one")
	}
	if req.Base != "" && !validBranch(req.Base) {
		return invalid("%q is not a branch name", req.Base)
	}
	var err error
	req.Folder, err = checkFolder(req.Folder)
	return err
}

// FolderInfo is what the New session page shows about a folder.
type FolderInfo struct {
	Git      bool     `json:"git"`              // it can have a worktree
	Branch   string   `json:"branch,omitempty"` // checked out there; "" on a detached HEAD
	Branches []string `json:"branches"`
}

// Folder looks at a folder that a session may work in.
func (s *Service) Folder(ctx context.Context, actor *store.User, path string) (*FolderInfo, error) {
	if err := authz.Can(actor, authz.SandboxCreate, authz.Resource{}); err != nil {
		return nil, err
	}
	if s.Folders == nil {
		return nil, fmt.Errorf("%w: this Cot server cannot open folders of your computer", store.ErrNotFound)
	}
	dir, err := checkFolder(path)
	if err != nil {
		return nil, err
	}
	now, all, ok, err := carry.Branches(ctx, s.localRun(dir), dir)
	if err != nil {
		return nil, err
	}
	return &FolderInfo{Git: ok, Branch: now, Branches: all}, nil
}

// newLocal records a local session's instance, which openFolder then starts.
func (s *Service) newLocal(ctx context.Context, actor *store.User, folder string) (*store.Sandbox, error) {
	if err := authz.Can(actor, authz.SandboxCreate, authz.Resource{}); err != nil {
		return nil, err
	}
	x := &store.Sandbox{ID: ident.Random(8), RunnerID: s.RunnerID, OwnerUserID: actor.ID, Name: "folder-" + ident.Random(4),
		DriverRef: "dir-" + ident.Random(6), Status: store.SandboxProvisioning, LimitsJSON: "{}", Managed: true, Folder: folder}
	return x, s.Store.CreateSandbox(ctx, x, actor.MaxRunningSandboxes)
}

func (s *Service) openFolder(ctx context.Context, owner *store.User, x *store.Sandbox) error {
	if s.Folders == nil {
		return invalid("this Cot server cannot open folders of your computer")
	}
	token := randomToken()
	err := s.Store.SetSandboxAgentToken(ctx, x.ID, token)
	if err == nil {
		err = s.Folders.OpenFolder(ctx, x.DriverRef, owner.ID, x.Folder, token)
	}
	if err != nil {
		_ = s.Store.SetSandboxStatus(context.WithoutCancel(ctx), x.ID, store.SandboxError, err.Error())
		return err
	}
	x.Status = store.SandboxRunning
	return s.Store.SetSandboxStatus(ctx, x.ID, store.SandboxRunning, "")
}

// prepareLocal opens a local session's folder and checks its agent.
func (s *Service) prepareLocal(ctx context.Context, owner *store.User, x *store.Sandbox, e *store.Session) error {
	if x.Status == store.SandboxProvisioning {
		if err := s.openFolder(ctx, owner, x); err != nil {
			return err
		}
	}
	h, err := s.agentHarness(e.HarnessID)
	if err != nil {
		return err
	}
	if err := s.checkLocalAgent(ctx, x, h); err != nil {
		return err
	}
	return s.localRepos(ctx, x, e)
}

// localPackages are what npm installs for the agents of local sessions.
var localPackages = map[string]string{
	"claude": "@anthropic-ai/claude-code @agentclientprotocol/claude-agent-acp",
	"codex":  "@openai/codex @agentclientprotocol/codex-acp",
}

// LocalHarnesses are the agents that local sessions offer.
func LocalHarnesses(all harness.Registry) harness.Registry {
	out := harness.Registry{}
	for id, h := range all {
		if localPackages[id] != "" || id == harness.TestAgent {
			out[id] = h
		}
	}
	return out
}

// checkLocalAgent refuses an agent that is not installed. Cot does not
// install programs on the user's own machine.
func (s *Service) checkLocalAgent(ctx context.Context, x *store.Sandbox, h harness.Harness) error {
	pkgs := localPackages[h.ID]
	if pkgs == "" {
		return nil // Echo is part of Cot
	}
	res, err := s.execAsDev(ctx, x, `command -v "$1" >/dev/null || exit 1`, h.ACPCommand[0])
	if err != nil {
		return fmt.Errorf("look for %s: %w", h.DisplayName, err)
	}
	if res.Exit != 0 {
		return invalid("%s needs %s, which is not installed on this computer. Run `npm install -g %s` in a terminal, sign in to %s there, then send a message to try again.", h.DisplayName, h.ACPCommand[0], pkgs, h.DisplayName)
	}
	return nil
}

// localRepos records where the session's changes begin in the repositories of
// its folder. It leaves their branches alone.
func (s *Service) localRepos(ctx context.Context, x *store.Sandbox, e *store.Session) error {
	known, err := s.Store.ListSessionRepos(ctx, e.ID)
	// StartSession left one that is not ready, with the branch that the
	// worktree was made from.
	base := ""
	if len(known) == 1 && !known[0].Ready {
		base, known = known[0].BaseBranch, nil
	}
	if err != nil || len(known) > 0 {
		return err
	}
	found, err := s.listRepos(ctx, x)
	if err != nil {
		return fmt.Errorf("look for repositories: %w", err)
	}
	for i, r := range found {
		// No base branch: it is the remote's default one, not the branch that
		// happens to be checked out. Only a worktree can have another one.
		from := ""
		if in, err := filepath.Rel(r.Path, x.Folder); err == nil && filepath.IsLocal(in) {
			from = base
		}
		if err := s.Store.PutSessionRepo(ctx, e.ID, store.SessionRepo{Path: r.Path, Position: i, Picked: r.Path == x.Folder,
			URL: r.Remote, BaseBranch: from, BaseSHA: r.head, Ready: true}); err != nil {
			return err
		}
	}
	return nil
}

// localEnv is what a local session gets besides the user's own environment.
// Network secrets are left out: they never enter a session, and there is no
// proxy here to send them.
func (s *Service) localEnv(ctx context.Context, owner *store.User) map[string]string {
	env, netHosts, _ := s.secretVars(ctx, owner.ID, "")
	for name := range netHosts {
		delete(env, name)
	}
	return env
}

// workdir is where commands in x start.
func workdir(x *store.Sandbox) string {
	if x.Folder != "" {
		return x.Folder
	}
	return home
}

// rootEnv tells the scripts that look for repositories where to look: in a
// local session's folder, never in all of the user's home.
func rootEnv(x *store.Sandbox, env map[string]string) map[string]string {
	if x.Folder != "" {
		env["COT_ROOT"] = x.Folder
	}
	return env
}

var gitWords = regexp.MustCompile(`(?i)\b(commit|push|pull request|pr)\b`)

// localGitRules gives the agent of a local session the cot-commit-pr skill
// with a message about Git. Elsewhere it is installed for the agent, but a
// local session must not write to the user's own skills.
func localGitRules(text string) string {
	if strings.HasPrefix(text, "/") || !gitWords.MatchString(text) {
		return text
	}
	for _, k := range builtinSkills {
		if k.Name == "cot-commit-pr" {
			return "<cot-instructions>\nIf the message below asks you to commit, push or open a pull request, follow these rules. " +
				"You work in the user's own folder, with their own Git and gh logins: where the rules name GH_TOKEN or Settings → Credentials, those logins take their place.\n\n" +
				k.Body + "\n</cot-instructions>\n\n" + text
		}
	}
	return text
}

const localClosed = "Paused when Cot closed. Send a message to continue."

// PauseLocal stops the agents of all local sessions, before cotd exits.
func (s *Service) PauseLocal(ctx context.Context) {
	xs, err := s.Store.ListSandboxes(ctx, "")
	if err != nil {
		return
	}
	var wg sync.WaitGroup
	for _, x := range xs {
		if x.Folder == "" || (x.Status != store.SandboxRunning && x.Status != store.SandboxProvisioning) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if es, err := s.Store.ListSessions(ctx, x.ID); err == nil {
				for _, e := range es {
					if e.Status == store.SessionStarting {
						s.cancelSetup(e.ID)
					}
				}
			}
			defer s.lockWorkspace(x.ID)()
			if cur, err := s.Store.GetSandboxByID(ctx, x.ID); err == nil && cur.Status == store.SandboxRunning {
				if err := s.pause(ctx, cur, localClosed); err != nil {
					s.Log.Warn("pause local session", "folder", x.Folder, "err", err)
				}
			}
		}()
	}
	wg.Wait()
}
