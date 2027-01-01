package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sugetek/cot/internal/carry"
	"github.com/sugetek/cot/internal/cloud"
	"github.com/sugetek/cot/internal/github"
	"github.com/sugetek/cot/internal/harness"
	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/store"
)

// Moving a session that began on the server to this computer. Unlike one that
// comes back (BringBack), it has no folder here yet: it goes into the checkouts
// that the user already has of its repositories. If one is missing, or has
// changes that are not committed, nothing moves and nothing changes.

// ---------------------------------------------------------------------------
// On the server

// Departure is what would leave the server with a session.
type Departure struct {
	Harness string          `json:"harness"`
	Repos   []DepartingRepo `json:"repos"` // the one that the agent works in first
	// Left are repositories that stay behind, because they have no remote that
	// a checkout could be recognized by.
	Left []string `json:"left"`
}

// DepartingRepo is a repository that the session needs on the other side.
type DepartingRepo struct {
	Path    string   `json:"path"` // on the server
	URL     string   `json:"url"`
	Name    string   `json:"name"`
	Ignored []string `json:"ignored"` // files that stay behind
	branch  string
	base    store.SessionRepo
}

// departing lists the repositories that session e needs elsewhere: those that
// were picked, the one it works in, and any other with work that is on no
// remote. The sandbox runs.
func (s *Service) departing(ctx context.Context, owner *store.User, x *store.Sandbox, e *store.Session) (*Departure, error) {
	known, err := s.knownRepos(ctx, x, e.ID)
	if err != nil {
		return nil, err
	}
	d := &Departure{Harness: e.HarnessID, Repos: []DepartingRepo{}, Left: []string{}}
	for _, r := range known {
		here := within(r.Path, e.Cwd)
		sum, err := carry.Look(ctx, s.gitRun(owner, x), r.Path)
		if err != nil {
			if !r.Picked && !here {
				d.Left = append(d.Left, r.Path)
				continue
			}
			return nil, err
		}
		if !r.Picked && !here && sum.Commits+len(sum.Changed)+len(sum.Untracked) == 0 {
			continue
		}
		if sum.Remote == "" {
			if r.Picked || here {
				return nil, invalid("%s has no remote named origin, so Cot cannot tell which checkout on your computer it belongs to; push it somewhere first", r.Path)
			}
			d.Left = append(d.Left, r.Path)
			continue
		}
		u := cleanRemote(sum.Remote)
		m := DepartingRepo{Path: r.Path, URL: u, Name: repoLabel(store.SessionRepo{URL: u}), Ignored: sum.Ignored, branch: sum.Branch, base: r}
		if here {
			d.Repos = slices.Insert(d.Repos, 0, m)
		} else {
			d.Repos = append(d.Repos, m)
		}
	}
	if len(d.Repos) == 0 {
		return nil, invalid("this session has no repository that could go on in a checkout on your computer")
	}
	return d, nil
}

// within reports whether p is dir or in it.
func within(dir, p string) bool {
	return p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/")
}

// SessionDeparture says what moving a session to the actor's computer takes.
func (s *Service) SessionDeparture(ctx context.Context, actor *store.User, id string) (*Departure, error) {
	e, x, err := s.ownSession(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if x.Folder != "" {
		return nil, invalid("this session is on this computer already")
	}
	if e.Moved != nil {
		return nil, movedErr(e)
	}
	if e.Status == store.SessionStarting {
		return nil, movable(e)
	}
	if e, x, err = s.resumed(ctx, actor, id); err != nil {
		return nil, err
	}
	defer s.trackAttach(x.ID)() // not paused meanwhile
	return s.departing(ctx, actor, x, e)
}

// TransferRepo is one repository of a session that leaves a server.
type TransferRepo struct {
	Path    string `json:"path"` // there
	URL     string `json:"url"`
	Base    string `json:"base,omitempty"`
	BaseSHA string `json:"base_sha,omitempty"` // where the session's changes begin
	Branch  string `json:"branch"`
	Dir     string `json:"dir,omitempty"` // where in it the agent works
	Bundle  []byte `json:"bundle"`
}

// exportRepos packs all repositories of a session. have names, for each by its
// path, commits that the other side has.
func (s *Service) exportRepos(ctx context.Context, owner *store.User, x *store.Sandbox, e *store.Session, have map[string][]string) ([]TransferRepo, error) {
	d, err := s.departing(ctx, owner, x, e)
	if err != nil {
		return nil, err
	}
	var out []TransferRepo
	size := 0
	for _, r := range d.Repos {
		if len(have[r.Path]) == 0 {
			return nil, invalid("the session now works in %s too; look for its checkout on your computer again", r.Name)
		}
		for _, h := range have[r.Path] {
			if !commitRe.MatchString(h) {
				return nil, invalid("name commits that your computer has")
			}
		}
		work, err := carry.Pack(ctx, s.gitRun(owner, x), r.Path, strings.Join(have[r.Path], "\n"))
		if err != nil {
			return nil, err
		}
		if size += len(work.Bundle); size > carry.MaxBundle {
			return nil, invalid("the session has more than %d MB of work; push its commits and run git fetch on your computer, then try again", carry.MaxBundle>>20)
		}
		t := TransferRepo{Path: r.Path, URL: r.URL, Base: r.base.BaseBranch, BaseSHA: r.base.BaseSHA, Branch: r.branch, Bundle: work.Bundle}
		// Never the user's own main: a session's commits have their own branch.
		if t.Branch == "" || t.Branch == t.Base || t.Branch == "main" || t.Branch == "master" {
			t.Branch = e.Branch
		}
		if within(r.Path, e.Cwd) {
			t.Dir = strings.TrimPrefix(strings.TrimPrefix(e.Cwd, r.Path), "/")
		}
		out = append(out, t)
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// On the computer

// ArriveReq names the checkouts to use, by the path that the repository has on
// the server. Cot looks for those that are not named.
type ArriveReq struct {
	Folders map[string]string `json:"folders"`
}

// Landing is where a session of the server would go on here.
type Landing struct {
	Ready bool          `json:"ready"`
	Repos []LandingRepo `json:"repos"`
	Left  []string      `json:"left"` // repositories that stay on the server
}

// LandingRepo is a repository of the session and its checkout here.
type LandingRepo struct {
	Path    string   `json:"path"` // on the server
	Name    string   `json:"name"`
	Ignored []string `json:"ignored"`          // stay on the server
	Folder  string   `json:"folder,omitempty"` // "" if there is no checkout
	Branch  string   `json:"branch,omitempty"` // checked out now
	Changed []string `json:"changed"`          // files that are not committed
	Problem string   `json:"problem,omitempty"`

	url string
	at  *carry.Checkout
}

// remoteKey makes remotes comparable: one repository has an https and an ssh
// address.
func remoteKey(remote string) string {
	r := strings.TrimSpace(remote)
	if n := github.RepoOf(r); n != "" {
		r = "https://github.com/" + n
	}
	if u, err := url.Parse(r); err == nil && u.Host != "" {
		r = u.Hostname() + "/" + strings.Trim(u.Path, "/")
	} else if host, p, ok := strings.Cut(r, ":"); ok { // git@host:path
		r = host[strings.LastIndex(host, "@")+1:] + "/" + strings.Trim(p, "/")
	}
	return strings.ToLower(strings.TrimSuffix(r, ".git"))
}

// maxSiblings bounds how many folders beside a known one are looked at.
const maxSiblings = 500

// checkouts looks for checkouts on this computer, by remoteKey: the folders of
// earlier sessions, the last one first, then those beside them. It does not
// search the user's whole home, where macOS asks about each private folder.
func (s *Service) checkouts(ctx context.Context, actor *store.User) (map[string]string, error) {
	es, err := s.Store.ListSessionsOfOwner(ctx, actor.ID)
	if err != nil {
		return nil, err
	}
	own, err := s.worktreeRoot()
	if err != nil {
		return nil, err
	}
	var dirs, parents []string
	add := func(l *[]string, d string) {
		if !slices.Contains(*l, d) {
			*l = append(*l, d)
		}
	}
	for _, e := range es {
		if e.Folder == "" || within(own, e.Folder) {
			continue
		}
		if st, err := os.Stat(e.Folder); err == nil && st.IsDir() {
			add(&dirs, e.Folder)
		}
	}
	out := map[string]string{}
	if len(dirs) == 0 {
		return out, nil
	}
	look := func(dirs []string) ([]carry.Origin, error) {
		if len(dirs) == 0 {
			return nil, nil
		}
		found, err := carry.Origins(ctx, s.localRun(dirs[0]), dirs)
		for _, o := range found {
			if k := remoteKey(o.Remote); o.Remote != "" && out[k] == "" {
				out[k] = o.Top
			}
		}
		return found, err
	}
	known, err := look(dirs)
	if err != nil {
		return nil, err
	}
	home, _ := os.UserHomeDir()
	for _, o := range known {
		if p := filepath.Dir(o.Top); p != "/" && p != home {
			add(&parents, p)
		}
	}
	var beside []string
	for _, p := range parents {
		in, _ := os.ReadDir(p)
		for _, f := range in {
			d := filepath.Join(p, f.Name())
			if _, err := os.Stat(filepath.Join(d, ".git")); err == nil && len(beside) < maxSiblings {
				add(&beside, d)
			}
		}
	}
	_, err = look(beside)
	return out, err
}

// landing finds the checkouts for d and says what is in the way.
func (s *Service) landing(ctx context.Context, actor *store.User, d *Departure, req ArriveReq) (*Landing, error) {
	known, err := s.checkouts(ctx, actor)
	if err != nil {
		return nil, err
	}
	l := &Landing{Ready: true, Repos: []LandingRepo{}, Left: d.Left}
	used := map[string]bool{}
	for _, r := range d.Repos {
		n := LandingRepo{Path: r.Path, Name: r.Name, Ignored: r.Ignored, Folder: strings.TrimSpace(req.Folders[r.Path]), Changed: []string{}, url: r.URL}
		if n.Folder == "" {
			n.Folder = known[remoteKey(r.URL)]
		}
		if err := s.checkLanding(ctx, actor, &n); err != nil {
			if !errors.Is(err, ErrInvalid) {
				return nil, err
			}
			n.Problem = strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": ")
		} else if used[n.Folder] {
			n.Problem = "this checkout is already used for another repository of the session"
		}
		used[n.Folder] = true
		l.Ready = l.Ready && n.Problem == ""
		l.Repos = append(l.Repos, n)
	}
	return l, nil
}

// checkLanding fills in what the checkout at n.Folder is like. What is in the
// way is an ErrInvalid.
func (s *Service) checkLanding(ctx context.Context, actor *store.User, n *LandingRepo) error {
	if n.Folder == "" {
		return invalid("no checkout of %s was found on this computer. Clone it first, or choose its folder", n.Name)
	}
	dir, err := checkFolder(n.Folder)
	if err != nil {
		return err
	}
	at, err := carry.Origins(ctx, s.localRun(dir), []string{dir})
	if err != nil {
		return err
	}
	if len(at) == 0 {
		return invalid("%s is not a Git checkout. Clone %s there first, or choose another folder", n.Folder, n.Name)
	}
	if remoteKey(at[0].Remote) != remoteKey(n.url) {
		of := "a repository without a remote named origin"
		if at[0].Remote != "" {
			of = repoLabel(store.SessionRepo{URL: cleanRemote(at[0].Remote)})
		}
		return invalid("%s is a checkout of %s, not of %s", n.Folder, of, n.Name)
	}
	c, err := carry.Inspect(ctx, s.localRun(dir), dir)
	if err != nil {
		return err
	}
	n.at, n.Folder, n.Branch, n.Changed = c, c.Top, c.Branch, c.Changed
	switch {
	case len(c.Changed) > 0:
		return invalid("this checkout has local changes. Commit or stash them first")
	case c.Busy != "":
		return invalid("git is in the middle of %s in this checkout. Finish or abort it first", c.Busy)
	case c.Loose:
		return invalid("this checkout has commits that are on no branch. Make a branch for them first")
	}
	es, err := s.Store.ListSessionsOfOwner(ctx, actor.ID)
	if err != nil {
		return err
	}
	for _, e := range es {
		if e.Folder != "" && e.Moved == nil && (within(c.Top, e.Folder) || within(e.Folder, c.Top)) && (working(e.Status) || e.Status == store.SessionStarting) {
			return invalid("the agent of another session, %s, is working in this checkout. Wait until it is done, or stop it", quoted(e.Title))
		}
	}
	return nil
}

// departure asks the server what session id needs here. The session must not
// have come from this computer.
func (s *Service) departure(ctx context.Context, actor *store.User, id string) (*cloud.Client, *Departure, error) {
	c, err := s.CloudClient(ctx, actor)
	if err != nil {
		return nil, nil, err
	}
	es, err := s.Store.ListSessionsOfOwner(ctx, actor.ID)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range es {
		if e.Moved != nil && e.Moved.Session == id && e.Moved.URL == c.URL+sessionPath(id) {
			return nil, nil, invalid("this session came from this computer; bring it back instead")
		}
	}
	var d Departure
	if err := c.Do(ctx, http.MethodGet, sessionPath(id)+"/departure", nil, &d); err != nil {
		return nil, nil, cloudErr(err)
	}
	if h, err := s.Harnesses.Get(d.Harness); err != nil || !h.Agent() {
		return nil, nil, invalid("sessions on this computer work with %s. Switch the session to one of them first", agentNames(s.Harnesses))
	}
	return c, &d, nil
}

func agentNames(all harness.Registry) string {
	var names []string
	for id, h := range all {
		if h.Agent() && id != harness.TestAgent {
			names = append(names, h.DisplayName)
		}
	}
	slices.Sort(names)
	return strings.Join(names, " or ")
}

// CheckArrival says where a session of the server would go on here, and what
// is in the way. It changes nothing.
func (s *Service) CheckArrival(ctx context.Context, actor *store.User, id string, req ArriveReq) (*Landing, error) {
	_, d, err := s.departure(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	return s.landing(ctx, actor, d, req)
}

// Arrive continues a session of the server here, in the checkouts of its
// repositories, each on the session's branch. It changes all of them or none.
func (s *Service) Arrive(ctx context.Context, actor *store.User, id string, req ArriveReq) (*store.Session, error) {
	c, d, err := s.departure(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	s.arriving.Lock()
	defer s.arriving.Unlock()
	l, err := s.landing(ctx, actor, d, req)
	if err != nil {
		return nil, err
	}
	have := map[string][]string{}
	for _, r := range l.Repos {
		if r.Problem != "" {
			return nil, invalid("%s: %s", r.Name, r.Problem)
		}
		have[r.Path] = r.at.Have
	}
	var t Transfer
	if err := c.Do(ctx, http.MethodPost, sessionPath(id)+"/export", ExportReq{Repos: have}, &t); err != nil {
		return nil, cloudErr(err)
	}
	im, err := received(&t)
	if err != nil {
		return nil, err
	}
	if len(t.Repos) != len(l.Repos) {
		return nil, invalid("the session's repositories changed meanwhile; try again")
	}

	var work []*carry.Arrival
	var repos []store.SessionRepo
	folder := ""
	for i, r := range t.Repos {
		at := l.Repos[i]
		if r.Path != at.Path || r.Branch == "" || !validBranch(r.Branch) || !validBranch(r.Base) || (r.BaseSHA != "" && !commitRe.MatchString(r.BaseSHA)) || (r.Dir != "" && !filepath.IsLocal(r.Dir)) {
			return nil, invalid("the server sent something unexpected about %s; try again", at.Name)
		}
		a, err := carry.Receive(ctx, s.localRun(at.Folder), at.at, r.Branch, r.Bundle)
		if err != nil {
			return nil, in(at.Name, err)
		}
		work = append(work, a)
		repos = append(repos, store.SessionRepo{Path: at.Folder, Position: i, Picked: true, URL: at.url, BaseBranch: r.Base, BaseSHA: r.BaseSHA, Ready: true})
		if i == 0 {
			folder = filepath.Join(at.Folder, filepath.FromSlash(r.Dir))
		}
	}

	// From here on, checkouts change: undo that if the session cannot start.
	var done []*carry.Arrival
	undo := func() {
		bg := context.WithoutCancel(ctx)
		for _, a := range slices.Backward(done) {
			if err := carry.Unsettle(bg, s.localRun(a.Top), a); err != nil {
				s.Log.Warn("switch a checkout back", "folder", a.Top, "err", err)
			}
		}
	}
	for i, a := range work {
		if err := carry.Settle(ctx, s.localRun(a.Top), a); err != nil {
			undo()
			return nil, in(l.Repos[i].Name, err)
		}
		done = append(done, a)
	}
	if st, err := os.Stat(folder); err != nil || !st.IsDir() { // never committed, as it is empty
		folder = l.Repos[0].Folder
	}
	name := strings.TrimPrefix(strings.TrimPrefix(c.URL, "https://"), "http://")
	e, err := s.StartSession(ctx, actor, StartSessionReq{Harness: t.Harness, Title: t.Title, Config: t.Config, Folder: folder,
		imported: func(id string) error {
			for _, r := range repos {
				if err := s.Store.PutSessionRepo(ctx, id, r); err != nil {
					return err
				}
			}
			if _, err := s.Store.ImportIntoSession(ctx, id, im); err != nil {
				return err
			}
			s.record(ctx, id, proto.KindSystemNotice, proto.TextPayload{Text: arrivedNote(name, work), Level: "note"})
			return nil
		}})
	if err != nil {
		undo()
		return nil, err
	}
	s.Audit.Record(ctx, actor.ID, "session.arrive", "session", e.ID, map[string]any{"from": name, "session": id, "repos": len(repos)})
	s.closeThere(ctx, c, id, e.ID, name)
	return e, nil
}

func in(repo string, err error) error {
	if errors.Is(err, ErrInvalid) {
		return invalid("%s: %s", repo, strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": "))
	}
	return fmt.Errorf("%s: %w", repo, err)
}

// arrivedNote says what happened to the user's checkouts.
func arrivedNote(from string, work []*carry.Arrival) string {
	var b strings.Builder
	b.WriteString("Moved here from " + from + ".")
	for _, a := range work {
		fmt.Fprintf(&b, " %s is now on branch %s", a.Top, a.Branch)
		switch {
		case a.On == "":
			fmt.Fprintf(&b, "; before, %s was checked out.", a.Head[:10])
		case a.On != a.Branch:
			fmt.Fprintf(&b, "; before, it was on %s.", a.On)
		default:
			b.WriteString(", as before.")
		}
	}
	return b.String()
}

// closeThere ends the server's copy of a session that goes on here as id.
func (s *Service) closeThere(ctx context.Context, c *cloud.Client, there, id, name string) {
	if err := c.Do(ctx, http.MethodPost, sessionPath(there)+"/moved", map[string]string{"name": computerName()}, nil); err != nil {
		s.record(ctx, id, proto.KindSystemNotice, proto.TextPayload{Level: "warn",
			Text: "The copy on " + name + " could not be closed (" + strings.TrimPrefix(cloudErr(err).Error(), ErrInvalid.Error()+": ") + "). Go on in only one of them."})
	}
}

// furtherDirs are the checkouts of a local session outside its folder, which
// its agent works in too.
func (s *Service) furtherDirs(ctx context.Context, x *store.Sandbox, e *store.Session) ([]string, error) {
	repos, err := s.Store.ListSessionRepos(ctx, e.ID)
	if err != nil {
		return nil, err
	}
	var dirs []string
	for _, r := range repos {
		if outside(x, r) {
			dirs = append(dirs, r.Path)
		}
	}
	return dirs, nil
}

// outside reports whether r is a checkout of a local session that is not
// around or in its folder, where Cot would find it by looking.
func outside(x *store.Sandbox, r store.SessionRepo) bool {
	return x.Folder != "" && r.Picked && !within(r.Path, x.Folder) && !within(x.Folder, path.Clean(r.Path))
}
