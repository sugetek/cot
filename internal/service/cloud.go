package service

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/tuanna-hsp/cot/internal/authz"
	"github.com/tuanna-hsp/cot/internal/carry"
	"github.com/tuanna-hsp/cot/internal/cloud"
	"github.com/tuanna-hsp/cot/internal/ident"
	"github.com/tuanna-hsp/cot/internal/proto"
	"github.com/tuanna-hsp/cot/internal/runner"
	"github.com/tuanna-hsp/cot/internal/store"
)

// The server of a local cotd: where its sessions can continue. Everything here
// is refused on a server.

var commitRe = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

const cloudLabel = "cloud:cookie"

// cloudSignIn is a sign-in that waits for the user's browser.
type cloudSignIn struct {
	mu     sync.Mutex
	url    string
	signIn *cloud.SignIn
}

// CloudStatus is how a local cotd gets on with its server.
type CloudStatus struct {
	URL   string `json:"url,omitempty"`
	State string `json:"state"`          // CloudNone, CloudReady, CloudSignIn or CloudError
	User  string `json:"user,omitempty"` // there
	Error string `json:"error,omitempty"`
	// For a sign-in that is under way.
	Code      string `json:"code,omitempty"`
	SignInURL string `json:"sign_in_url,omitempty"`
	// Known are the servers of the desktop app, to choose from.
	Known []string `json:"known"`
}

const (
	CloudNone   = "none"
	CloudReady  = "ready"
	CloudSignIn = "signin"
	CloudError  = "error"
)

// ownCloud checks that the actor may use the server's sign-in, which is one of
// their credentials.
func (s *Service) ownCloud(actor *store.User) error {
	owner := ""
	if actor != nil {
		owner = actor.ID
	}
	if err := authz.Can(actor, authz.CredentialsManage, authz.Resource{Owner: owner}); err != nil {
		return err
	}
	if s.Folders == nil {
		return store.ErrNotFound
	}
	return nil
}

func (s *Service) known() []string {
	if s.KnownServers == nil {
		return []string{}
	}
	return s.KnownServers
}

// cloudClient returns a client for the server.
func (s *Service) cloudClient(ctx context.Context) (*cloud.Client, error) {
	l, err := s.Store.GetCloudLink(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return nil, invalid("connect your Cot server first, in Settings → Cloud")
	} else if err != nil {
		return nil, err
	}
	c := &cloud.Client{URL: l.URL}
	if l.Cookie != nil {
		// Unreadable without the key it was sealed with: sign in again.
		if c.Cookie, err = s.Secrets.Open(cloudLabel, l.Cookie); err != nil {
			s.Log.Warn("read the server's sign-in", "err", err)
		}
	}
	return c, nil
}

// cloudErr makes an answer of the server one of this cotd.
func cloudErr(err error) error {
	var ce *cloud.Error
	switch {
	case err == nil:
		return nil
	case errors.Is(err, cloud.ErrSignIn):
		return invalid("your sign-in to the server has ended; sign in again in Settings → Cloud")
	case errors.As(err, &ce) && ce.Status == http.StatusNotFound:
		return invalid("the server does not have that, or runs a Cot that is too old to continue sessions; update it")
	}
	return invalid("%v", err)
}

// GetCloud reports the server and whether it answers.
func (s *Service) GetCloud(ctx context.Context, actor *store.User) (*CloudStatus, error) {
	if err := s.ownCloud(actor); err != nil {
		return nil, err
	}
	st := &CloudStatus{State: CloudNone, Known: s.known()}
	c, err := s.cloudClient(ctx)
	if errors.Is(err, ErrInvalid) {
		return st, nil
	} else if err != nil {
		return nil, err
	}
	st.URL = c.URL
	s.askCloud(ctx, c, st)
	return st, nil
}

func (s *Service) askCloud(ctx context.Context, c *cloud.Client, st *CloudStatus) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var me struct {
		ID string `json:"id"`
	}
	err := c.Do(ctx, http.MethodGet, "/whoami", nil, &me)
	switch {
	case errors.Is(err, cloud.ErrSignIn):
		st.State = CloudSignIn
	case err != nil:
		st.State, st.Error = CloudError, err.Error()
	default:
		st.State, st.User = CloudReady, me.ID
	}
}

// ConnectCloud makes the server at address the one that sessions continue on.
// If it needs a sign-in, that is started: see PollCloud.
func (s *Service) ConnectCloud(ctx context.Context, actor *store.User, address string) (*CloudStatus, error) {
	if err := s.ownCloud(actor); err != nil {
		return nil, err
	}
	at, err := cloud.Find(ctx, address)
	if err != nil {
		return nil, invalid("%v", err)
	}
	c := &cloud.Client{URL: at}
	if l, err := s.Store.GetCloudLink(ctx); err == nil && l.URL == at {
		if c, err = s.cloudClient(ctx); err != nil {
			return nil, err
		}
	}
	st := &CloudStatus{URL: at, Known: s.known()}
	s.askCloud(ctx, c, st)
	switch st.State {
	case CloudError:
		return nil, invalid("%s", st.Error)
	case CloudReady:
		return st, s.linkCloud(ctx, actor, at, c.Cookie)
	}
	in, err := c.StartSignIn(ctx)
	if err != nil {
		return nil, cloudErr(err)
	}
	s.signIn.mu.Lock()
	s.signIn.url, s.signIn.signIn = at, &in
	s.signIn.mu.Unlock()
	st.Code, st.SignInURL = in.Code, in.URL
	return st, nil
}

func (s *Service) linkCloud(ctx context.Context, actor *store.User, at, cookie string) error {
	l := store.CloudLink{URL: at}
	if cookie != "" {
		var err error
		if l.Cookie, err = s.Secrets.Seal(cloudLabel, cookie); err != nil {
			return err
		}
	}
	if err := s.Store.SetCloudLink(ctx, l); err != nil {
		return err
	}
	s.Audit.Record(ctx, actor.ID, "cloud.connect", "server", at, nil)
	return nil
}

// PollCloud finishes a sign-in once the user has confirmed it in the browser.
func (s *Service) PollCloud(ctx context.Context, actor *store.User) (*CloudStatus, error) {
	if err := s.ownCloud(actor); err != nil {
		return nil, err
	}
	s.signIn.mu.Lock()
	defer s.signIn.mu.Unlock()
	in, at := s.signIn.signIn, s.signIn.url
	if in == nil {
		return s.GetCloud(ctx, actor)
	}
	cookie, err := (&cloud.Client{URL: at}).Poll(ctx, *in)
	if err != nil {
		s.signIn.signIn = nil
		return nil, cloudErr(err)
	}
	if cookie == "" {
		return &CloudStatus{URL: at, State: CloudSignIn, Code: in.Code, SignInURL: in.URL, Known: s.known()}, nil
	}
	s.signIn.signIn = nil
	if err := s.linkCloud(ctx, actor, at, cookie); err != nil {
		return nil, err
	}
	return s.GetCloud(ctx, actor)
}

// DisconnectCloud forgets the server and signs out of it. Sessions there stay.
func (s *Service) DisconnectCloud(ctx context.Context, actor *store.User) error {
	if err := s.ownCloud(actor); err != nil {
		return err
	}
	c, err := s.cloudClient(ctx)
	if errors.Is(err, ErrInvalid) {
		return nil
	} else if err != nil {
		return err
	}
	if c.Cookie != "" {
		sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		if err := c.SignOut(sctx); err != nil {
			s.Log.Warn("sign out of the server", "err", err)
		}
		cancel()
	}
	if err := s.Store.SetCloudLink(ctx, store.CloudLink{}); err != nil {
		return err
	}
	s.Audit.Record(ctx, actor.ID, "cloud.disconnect", "server", c.URL, nil)
	return nil
}

// CloudSession is one of the user's sessions on the server.
type CloudSession struct {
	ID       string       `json:"id"`
	URL      string       `json:"url"`
	Title    string       `json:"title"`
	Status   string       `json:"status"`
	Repos    []string     `json:"repos,omitempty"`
	Unread   bool         `json:"unread,omitempty"`
	ActiveAt string       `json:"active_at"`
	Moved    *store.Moved `json:"moved,omitempty"`
}

// CloudSessions lists the user's sessions on the server, if there is one.
func (s *Service) CloudSessions(ctx context.Context, actor *store.User) ([]CloudSession, error) {
	if err := s.ownCloud(actor); err != nil {
		return nil, err
	}
	c, err := s.cloudClient(ctx)
	if errors.Is(err, ErrInvalid) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var all []CloudSession
	if err := c.Do(ctx, http.MethodGet, "/sessions", nil, &all); err != nil {
		return nil, cloudErr(err)
	}
	var out []CloudSession
	for _, e := range all {
		if e.Moved == nil { // it went on here
			e.URL = c.URL + sessionPath(e.ID)
			out = append(out, e)
		}
	}
	return out, nil
}

func sessionPath(id string) string { return "/sessions/" + url.PathEscape(id) }

// CloudEnvironments names the environments that a session can continue in.
func (s *Service) CloudEnvironments(ctx context.Context, actor *store.User) ([]string, error) {
	if err := s.ownCloud(actor); err != nil {
		return nil, err
	}
	c, err := s.cloudClient(ctx)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var all []struct {
		Name string `json:"name"`
	}
	if err := c.Do(ctx, http.MethodGet, "/environments", nil, &all); err != nil {
		return nil, cloudErr(err)
	}
	var out []string
	for _, e := range all {
		out = append(out, e.Name)
	}
	return out, nil
}

// localRun runs the scripts of package carry on this computer, as the user and
// with their Git setup.
func (s *Service) localRun(folder string) carry.Run {
	return func(ctx context.Context, stdin, script string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		res, err := s.Folders.RunIn(ctx, folder, runner.ExecReq{Command: append([]string{"sh", "-c", script, "sh"}, args...), UID: 1000, Stdin: stdin,
			Env: map[string]string{"GIT_TERMINAL_PROMPT": "0"}})
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", invalid("git did not finish within 5 minutes")
		}
		if err != nil {
			return "", err
		}
		if res.Exit != 0 {
			return "", invalid("%s", tail(strings.TrimSpace(res.Stderr), 2000))
		}
		return res.Stdout, nil
	}
}

// localSession returns one of the actor's sessions in a folder.
func (s *Service) localSession(ctx context.Context, actor *store.User, id string) (*store.Session, *store.Sandbox, error) {
	e, x, err := s.ownSession(ctx, actor, id)
	if err == nil && (s.Folders == nil || x.Folder == "") {
		err = invalid("only a session on your own computer can do this")
	}
	return e, x, err
}

// Outgoing is what continuing a session on the server would send.
type Outgoing struct {
	Repo string `json:"repo"`
	*carry.Summary
}

func (s *Service) outgoing(ctx context.Context, x *store.Sandbox) (string, *carry.Summary, error) {
	run := s.localRun(x.Folder)
	if _, err := run(ctx, "", `git -C "$1" rev-parse --show-toplevel >/dev/null 2>&1`, x.Folder); err != nil {
		if errors.Is(err, ErrInvalid) {
			err = invalid("%s is not in a Git repository; only sessions in one can continue in the cloud", x.Folder)
		}
		return "", nil, err
	}
	sum, err := carry.Look(ctx, run, x.Folder)
	if err != nil {
		return "", nil, err
	}
	if sum.Remote == "" {
		return "", nil, invalid("this repository has no remote named origin; push it to GitHub or another https host first")
	}
	u, err := RepoPick{Repo: cleanRemote(sum.Remote)}.cloneURL()
	if err != nil {
		return "", nil, invalid("the server can only clone from GitHub or an https address, and origin is %s", cleanRemote(sum.Remote))
	}
	return u, sum, nil
}

// Outgoing says what continuing a session on the server would send.
func (s *Service) Outgoing(ctx context.Context, actor *store.User, id string) (*Outgoing, error) {
	_, x, err := s.localSession(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	u, sum, err := s.outgoing(ctx, x)
	if err != nil {
		return nil, err
	}
	return &Outgoing{Repo: repoLabel(store.SessionRepo{URL: u}), Summary: sum}, nil
}

func computerName() string {
	n, _ := os.Hostname()
	if n = strings.TrimSuffix(n, ".local"); n == "" {
		n = "your computer"
	}
	return n
}

// ContinueInCloud sends a local session to the server, which goes on with it.
// The folder stays as it is, and the session here is only for reading until it
// is brought back.
func (s *Service) ContinueInCloud(ctx context.Context, actor *store.User, id, environment string) (*store.Session, error) {
	_, x, err := s.localSession(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	c, err := s.cloudClient(ctx)
	if err != nil {
		return nil, err
	}
	defer s.lockWorkspace(x.ID)()
	e, err := s.Store.GetSession(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := movable(e); err != nil {
		return nil, err
	}
	repo, _, err := s.outgoing(ctx, x)
	if err != nil {
		return nil, err
	}
	work, err := carry.Pack(ctx, s.localRun(x.Folder), x.Folder, "")
	if err != nil {
		return nil, err
	}
	t := Transfer{From: computerName(), Environment: environment, Harness: e.HarnessID, Title: e.Title, ModeID: e.ModeID, Config: e.Picks,
		Repo: repo, Base: work.Base, Dir: filepath.ToSlash(work.Dir), Bundle: work.Bundle}
	if t.Events, t.Images, err = s.conversation(ctx, id, 0); err != nil {
		return nil, err
	}
	var res ImportResult
	if err := c.Do(ctx, http.MethodPost, "/sessions/import", t, &res); err != nil {
		return nil, cloudErr(err)
	}
	m := store.Moved{Name: strings.TrimPrefix(strings.TrimPrefix(c.URL, "https://"), "http://"), URL: c.URL + sessionPath(res.Session),
		Session: res.Session, Event: res.Event, Head: work.Head, Tree: work.Tree, Base: work.Base}
	if err := s.moved(ctx, actor, x, e, m); err != nil {
		return nil, err
	}
	return s.Store.GetSession(ctx, id)
}

// BringBack continues a session here that was sent to the server. If its
// folder is as it was, the work goes there. Otherwise it goes into a new
// working copy, and the folder stays as it is.
func (s *Service) BringBack(ctx context.Context, actor *store.User, id string) (*store.Session, error) {
	_, x, err := s.localSession(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	c, err := s.cloudClient(ctx)
	if err != nil {
		return nil, err
	}
	defer s.lockWorkspace(x.ID)()
	e, err := s.Store.GetSession(ctx, id)
	if err != nil {
		return nil, err
	}
	m := e.Moved
	if m == nil || m.Session == "" {
		return nil, invalid("this session is on this computer already")
	}
	if m.URL != c.URL+sessionPath(m.Session) {
		return nil, invalid("this session continued on %s; connect that server in Settings → Cloud first", m.Name)
	}
	if st, err := os.Stat(x.Folder); err != nil || !st.IsDir() {
		return nil, invalid("the folder %s is not there; put it back first", x.Folder)
	}
	var t Transfer
	err = c.Do(ctx, http.MethodPost, sessionPath(m.Session)+"/export", ExportReq{After: m.Event, Have: m.Head}, &t)
	var ce *cloud.Error
	if errors.As(err, &ce) && ce.Status == http.StatusNotFound {
		return nil, invalid("the session is not on %s any more. Use this copy again to go on without what happened there", m.Name)
	}
	if err != nil {
		return nil, cloudErr(err)
	}
	im, err := received(&t)
	if err != nil {
		return nil, err
	}
	branch := t.Branch
	if !strings.HasPrefix(branch, "cot/") || !validBranch(branch) {
		branch = e.Branch
	}
	dir, err := s.worktreeDir(x.Folder, branch)
	if err != nil {
		return nil, err
	}
	back, err := carry.Return(ctx, s.localRun(x.Folder), x.Folder, carry.Work{Head: m.Head, Tree: m.Tree, Base: m.Base}, branch, dir, t.Bundle)
	if err != nil {
		return nil, err
	}
	note := "Back from " + m.Name + ". The changes are in " + x.Folder + "."
	if back.Worktree != "" {
		old := x.Folder
		if err := s.changeFolder(ctx, actor, x, e, back.Worktree); err != nil {
			return nil, err
		}
		note = "Back from " + m.Name + ". The work could not go into " + old + " without changing something there, so it is in a new working copy: " + back.Worktree + ", on branch " + back.Branch + "."
	}
	if _, err := s.Store.ImportIntoSession(ctx, id, im); err != nil {
		return nil, err
	}
	for _, ev := range im.Events {
		s.publish(id, ev)
	}
	if err := s.Store.SetSessionMoved(ctx, id, nil); err != nil {
		return nil, err
	}
	s.Audit.Record(ctx, actor.ID, "session.bring_back", "session", id, map[string]any{"from": m.Name, "worktree": back.Worktree})
	s.record(ctx, id, proto.KindSystemNotice, proto.TextPayload{Text: note, Level: "note"})
	if err := c.Do(ctx, http.MethodPost, sessionPath(m.Session)+"/moved", map[string]string{"name": computerName()}, nil); err != nil {
		s.record(ctx, id, proto.KindSystemNotice, proto.TextPayload{Level: "warn",
			Text: "The copy on " + m.Name + " could not be closed (" + strings.TrimPrefix(cloudErr(err).Error(), ErrInvalid.Error()+": ") + "). Go on in only one of them."})
	}
	s.publishQueue(id)
	return s.Store.GetSession(ctx, id)
}

// changeFolder makes a local session work in the working copy at root. The
// caller holds the workspace lock.
func (s *Service) changeFolder(ctx context.Context, owner *store.User, x *store.Sandbox, e *store.Session, root string) error {
	old, err := s.Store.ListSessionRepos(ctx, e.ID)
	if err != nil {
		return err
	}
	folder := root
	var repo *store.SessionRepo
	for _, r := range old {
		rel, err := filepath.Rel(r.Path, x.Folder)
		if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
			continue
		}
		repo = &r
		if st, err := os.Stat(filepath.Join(root, rel)); err == nil && st.IsDir() {
			folder = filepath.Join(root, rel)
		}
		break
	}
	if cur, err := s.Store.GetSandboxByID(ctx, x.ID); err == nil && cur.Status == store.SandboxRunning {
		if err := s.pause(ctx, cur, "The session moves to another folder."); err != nil {
			return err
		}
	}
	if err := s.Store.MoveFolder(ctx, e.ID, x.ID, folder); err != nil {
		return err
	}
	x.Folder = folder
	if repo != nil {
		// Its changes still begin where they did.
		repo.Path, repo.Position = root, 0
		if err := s.Store.PutSessionRepo(ctx, e.ID, *repo); err != nil {
			return err
		}
	}
	return s.openFolder(ctx, owner, x)
}

// worktreeDir is where a new working copy of the repository around folder goes:
// outside the user's own folders, and without spaces, which break some builds.
func (s *Service) worktreeDir(folder, branch string) (string, error) {
	root := s.Worktrees
	if root == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		root = filepath.Join(h, ".cot", "worktrees")
	}
	return filepath.Join(root, strings.Trim(notPlain.ReplaceAllString(filepath.Base(folder), "-"), "-.")+"-"+strings.ReplaceAll(strings.TrimPrefix(branch, "cot/"), "/", "-")), nil
}

var notPlain = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// newWorktree makes a working copy for a new local session. drop removes it
// again if the session does not start.
func (s *Service) newWorktree(ctx context.Context, folder, title string) (string, func(), error) {
	branch := branchName(title, ident.Random(2))
	dir, err := s.worktreeDir(folder, branch)
	if err != nil {
		return "", nil, err
	}
	run := s.localRun(folder)
	w, err := carry.Worktree(ctx, run, folder, branch, dir)
	if err != nil {
		return "", nil, err
	}
	real, err := filepath.EvalSymlinks(w.Worktree)
	if err != nil {
		return "", nil, err
	}
	return real, func() {
		// Without --force: git keeps it if anything was changed.
		_, err := run(context.WithoutCancel(ctx), "", `cd "$1" && git worktree remove "$(git -C "$2" rev-parse --show-toplevel)" && git branch -q -d "$3"`, folder, real, w.Branch)
		if err != nil {
			s.Log.Warn("remove an unused working copy", "dir", real, "err", err)
		}
	}, nil
}
