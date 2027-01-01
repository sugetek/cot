package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sugetek/cot/internal/authz"
	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/runner"
	"github.com/sugetek/cot/internal/store"
	"github.com/sugetek/cot/internal/webpush"
)

// Storage. Every machine that runs sessions has a limited pool for them. When
// it is nearly full, Cot removes what it can make again: environment builds
// that nobody used for a while, then the files of finished sessions. Such a
// session keeps its conversation, and the next message clones its repositories
// into a new sandbox. Work that exists nowhere else is never removed.

const (
	// Cot cleans up when a pool is this full, and tells the admins a little
	// earlier. If the runner makes no instances at less than that, it cleans
	// up in time before.
	cleanAt     = 0.80
	alertMargin = 0.05
	// unusedFor is how long nobody has used what is removed by itself.
	unusedFor = 7 * 24 * time.Hour
	// roomWait is how long an automation's run waits for storage.
	roomWait = time.Hour
)

// storageMarks are the used fractions at which something happens.
type storageMarks struct {
	alert, clean, full float64
}

func marksOf(i runner.Info) storageMarks {
	m := storageMarks{clean: cleanAt, full: 0.95}
	if i.MinFree > 0 {
		m.full = 1 - i.MinFree
	}
	m.clean = min(m.clean, m.full-alertMargin)
	m.alert = m.clean - alertMargin
	return m
}

func usedPart(i runner.Info) float64 {
	if i.PoolTotal == 0 {
		return 0
	}
	return float64(i.PoolUsed) / float64(i.PoolTotal)
}

// storageState is what CheckStorage last found.
type storageState struct {
	check sync.Mutex // held by the check that runs

	mu      sync.Mutex
	full    map[string]bool // runner ID -> it makes no new sandboxes
	used    map[string]float64
	told    map[string]int // runner ID -> what the admins know: 1 nearly full, 2 full
	waiting map[string]int // automation ID -> runs that wait for room
}

func (s *Service) storageFull(runnerID string) bool {
	s.storage.mu.Lock()
	defer s.storage.mu.Unlock()
	return s.storage.full[runnerID]
}

// machine is a runner that holds sandboxes.
type machine struct {
	id, name string
	r        *store.Runner
	rn       runner.Runner
}

// machines lists the runners that hold sandboxes and are online.
func (s *Service) machines(ctx context.Context) ([]machine, error) {
	if s.Folders != nil {
		return nil, nil
	}
	rs, err := s.Store.ListRunners(ctx)
	if err != nil {
		return nil, err
	}
	var out []machine
	for _, r := range rs {
		switch {
		case r.Mode != store.RunnerRemote:
			if !s.NoSandboxes && r.ID == s.RunnerID {
				out = append(out, machine{r.ID, "This machine", r, s.Runner})
			}
		case r.Status == store.RunnerOnline && s.Pool != nil:
			if rn, err := s.Pool.Get(r.ID); err == nil {
				out = append(out, machine{r.ID, r.Name, r, rn})
			}
		}
	}
	return out, nil
}

func (m machine) info(ctx context.Context) (runner.Info, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return m.rn.Capabilities(ctx)
}

// CheckStorage looks at the storage of every machine, cleans up the nearly full
// ones and tells the admins. cotd calls it every minute; a call while another
// one still cleans up does nothing.
func (s *Service) CheckStorage(ctx context.Context) {
	if !s.storage.check.TryLock() {
		return
	}
	defer s.storage.check.Unlock()
	ms, err := s.machines(ctx)
	if err != nil {
		s.Log.Warn("check storage", "err", err)
		return
	}
	for _, m := range ms {
		i, err := m.info(ctx)
		if err != nil {
			s.Log.Warn("check storage", "runner", m.name, "err", err)
			continue
		}
		if i.PoolTotal == 0 {
			continue
		}
		if usedPart(i) >= marksOf(i).clean {
			i = s.cleanStorage(ctx, m, i)
		}
		marks, used := marksOf(i), usedPart(i)
		s.storage.mu.Lock()
		if s.storage.full == nil {
			s.storage.full, s.storage.used, s.storage.told = map[string]bool{}, map[string]float64{}, map[string]int{}
		}
		s.storage.full[m.id], s.storage.used[m.id] = used >= marks.full, used
		news := 0
		if used >= marks.full {
			news = 2
		} else if used >= marks.alert {
			news = 1
		}
		tell := news > s.storage.told[m.id]
		if tell || used < marks.alert-alertMargin {
			s.storage.told[m.id] = news
		}
		s.storage.mu.Unlock()
		if tell {
			s.Log.Warn("storage is nearly full", "runner", m.name, "used", percent(used))
			s.alertStorage(ctx, m, used)
		}
	}
}

func percent(part float64) string { return fmt.Sprintf("%.0f%%", part*100) }

// cleanStorage removes what nobody has used for a while, oldest first, until
// the machine has room again. It returns what it found last.
func (s *Service) cleanStorage(ctx context.Context, m machine, i runner.Info) runner.Info {
	before, builds, sessions := i, 0, 0
	old := time.Now().Add(-cmp.Or(s.UnusedFor, unusedFor))
	// measure reports whether to go on. Space only counts as free once the
	// file system has done its part, so without that Cot removes nothing more.
	measure := func() bool {
		rctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		if err := m.rn.Reclaim(rctx); err != nil {
			s.Log.Warn("reclaim storage", "runner", m.name, "err", err)
			return false
		}
		n, err := m.info(ctx)
		if err != nil {
			s.Log.Warn("check storage", "runner", m.name, "err", err)
			return false
		}
		i = n
		return usedPart(i) >= marksOf(i).alert
	}
	unused, finished := s.unusedBuilds(ctx, m.id, old), s.finishedSandboxes(ctx, m.id, old)
	if len(unused)+len(finished) == 0 {
		return i
	}
	// What someone deleted a moment ago may still count.
	more := measure()
	if more {
		for _, b := range unused {
			if !s.dropUnusedBuild(ctx, b, old) {
				continue
			}
			builds++
			if more = measure(); !more {
				break
			}
		}
	}
	if more {
		for _, x := range finished {
			freed, err := s.freeFiles(ctx, x.ID, old)
			if err != nil {
				s.Log.Warn("free a finished session", "sandbox", x.Name, "err", err)
			}
			if !freed {
				continue
			}
			sessions++
			if more = measure(); !more {
				break
			}
		}
	}
	if builds+sessions > 0 {
		s.Audit.Record(ctx, "system", "storage.clean", "runner", m.r.Name, map[string]any{"builds": builds, "sessions": sessions,
			"from": percent(usedPart(before)), "to": percent(usedPart(i))})
		s.Log.Info("cleaned up storage", "runner", m.name, "builds", builds, "sessions", sessions, "from", percent(usedPart(before)), "to", percent(usedPart(i)))
	}
	return i
}

// before reports whether RFC 3339 time at is known and before t.
func before(at string, t time.Time) bool {
	a, err := time.Parse(time.RFC3339Nano, at)
	return err == nil && a.Before(t)
}

// unusedBuilds lists a runner's builds that no session has used since old,
// oldest first.
func (s *Service) unusedBuilds(ctx context.Context, runnerID string, old time.Time) []*store.Build {
	bs, err := s.Store.ListBuilds(ctx, "", runnerID)
	if err != nil {
		s.Log.Warn("list builds", "err", err)
		return nil
	}
	bs = slices.DeleteFunc(bs, func(b *store.Build) bool { return b.Status != store.BuildReady || !before(b.LastUsedAt, old) })
	slices.SortFunc(bs, func(a, b *store.Build) int { return cmp.Compare(a.LastUsedAt, b.LastUsedAt) })
	return bs
}

// dropUnusedBuild deletes a build unless a session needs it after all. The
// next session in its environment builds it again.
func (s *Service) dropUnusedBuild(ctx context.Context, b *store.Build, old time.Time) bool {
	l := s.workspaceMutex("build/" + b.RunnerID + "/" + b.EnvironmentID)
	if !l.TryLock() {
		return false
	}
	defer l.Unlock()
	if !slices.ContainsFunc(s.unusedBuilds(ctx, b.RunnerID, old), func(n *store.Build) bool { return n.ID == b.ID }) {
		return false
	}
	s.deleteBuild(ctx, b)
	return true
}

// finishedSandboxes lists a runner's sandboxes that nobody has used since old
// and that can be made again, oldest first. freeFiles looks once more.
func (s *Service) finishedSandboxes(ctx context.Context, runnerID string, old time.Time) []*store.Sandbox {
	xs, err := s.Store.ListSandboxes(ctx, "")
	if err != nil {
		s.Log.Warn("list sandboxes", "err", err)
		return nil
	}
	es, err := s.Store.ListSessions(ctx, "")
	if err != nil {
		s.Log.Warn("list sessions", "err", err)
		return nil
	}
	used, of := map[string]string{}, map[string]*store.Session{}
	for _, e := range es {
		used[e.SandboxID], of[e.SandboxID] = max(used[e.SandboxID], e.UpdatedAt), e
	}
	xs = slices.DeleteFunc(xs, func(x *store.Sandbox) bool {
		return x.RunnerID != runnerID || x.Status != store.SandboxStopped || !before(used[x.ID], old) || s.whyKept(ctx, x, of[x.ID]) != ""
	})
	slices.SortFunc(xs, func(a, b *store.Sandbox) int { return cmp.Compare(used[a.ID], used[b.ID]) })
	return xs
}

// whyKept says why the files of a session may not be removed, or "" if its
// repositories can bring them back.
func (s *Service) whyKept(ctx context.Context, x *store.Sandbox, e *store.Session) string {
	switch {
	case x.Folder != "" || !x.Managed || s.sharedSandbox(ctx, x):
		return "Shares its files with other sessions"
	case e.Moved != nil:
		return "Went on elsewhere; you can delete it"
	case working(e.Status) || e.Status == store.SessionStarting:
		return "In use"
	case x.Status == store.SandboxRunning:
		return "Not paused yet"
	case x.Status != store.SandboxStopped:
		return "Broken; you can delete it"
	case e.AgentRef == "":
		return "Has not started yet"
	case len(e.Queue) > 0:
		return "Has messages waiting"
	case x.EnvironmentID == "":
		return "Its environment was deleted, so it could not open again"
	}
	if w := s.unsavedWork(ctx, x); !w.Known {
		return "Cot could not check it for unsaved work"
	} else if w.Unsaved() {
		return "Has work that is not pushed"
	}
	repos, err := s.Store.ListSessionRepos(ctx, e.ID)
	if err != nil || !slices.ContainsFunc(repos, func(r store.SessionRepo) bool { return r.URL != "" && r.Ready }) {
		return "Has no repository to get its files from again"
	}
	return ""
}

// freeFiles deletes the sandbox of a finished session and keeps the
// conversation. Unless old is zero, it does so only if nobody has used the
// session since then. It reports whether it did.
func (s *Service) freeFiles(ctx context.Context, sandboxID string, old time.Time) (bool, error) {
	l := s.workspaceMutex(sandboxID)
	if !l.TryLock() {
		return false, nil
	}
	defer l.Unlock()
	x, err := s.Store.GetSandboxByID(ctx, sandboxID)
	if err != nil {
		return false, err
	}
	es, err := s.Store.ListSessions(ctx, sandboxID)
	if err != nil || len(es) != 1 {
		return false, err
	}
	e, err := s.Store.GetSession(ctx, es[0].ID) // with its queue
	if err != nil {
		return false, err
	}
	auto := !old.IsZero()
	if auto && (!before(e.UpdatedAt, old) || len(e.Follows) > 0) {
		return false, nil
	}
	if why := s.whyKept(ctx, x, e); why != "" {
		if auto {
			return false, nil
		}
		return false, invalid("this session's files stay: %s", strings.ToLower(why[:1])+why[1:])
	}
	// First the status: if cotd stops in between, Reconcile finishes this.
	if err := s.Store.SetSandboxStatus(ctx, x.ID, store.SandboxFreed, ""); err != nil {
		return false, err
	}
	if err := s.Runner.Delete(ctx, x.DriverRef); err != nil && !errors.Is(err, runner.ErrNotFound) {
		_ = s.Store.SetSandboxStatus(context.WithoutCancel(ctx), x.ID, store.SandboxStopped, "")
		return false, fmt.Errorf("remove the session's files: %w", err)
	}
	s.forgetAgent(x.DriverRef)
	actor, why := "system", "the disk was nearly full and nobody had used the session for a week"
	if !auto {
		actor, why = e.OwnerUserID, "you asked for it"
	}
	s.record(ctx, e.ID, proto.KindFilesFreed, proto.TextPayload{Level: "note",
		Text: "Cot removed this session's files, because " + why + ". All its Git work is pushed. What Git ignores, such as .env files and local databases, is lost. Send a message to go on: Cot then clones the repositories again."})
	s.Audit.Record(ctx, actor, "session.free", "session", e.ID, map[string]any{"sandbox": x.Name})
	s.publishQueue(e.ID) // clients load the session again
	return true, nil
}

// FreeSession removes the files of one of the actor's finished sessions now.
func (s *Service) FreeSession(ctx context.Context, actor *store.User, id string) error {
	_, x, err := s.ownSession(ctx, actor, id)
	if err != nil {
		return err
	}
	done, err := s.freeFiles(ctx, x.ID, time.Time{})
	if err != nil {
		return err
	}
	if !done {
		return fmt.Errorf("%w: the session is in use", store.ErrConflict)
	}
	// The user waits for the space, not for the disk of the host.
	go func() {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
		defer cancel()
		ms, _ := s.machines(rctx)
		for _, m := range ms {
			if m.id == x.RunnerID {
				_ = m.rn.Reclaim(rctx)
			}
		}
	}()
	return nil
}

// ---------------------------------------------------------------------------
// Opening a session again

// errFreed is for what needs the files of a session but sends no message.
func errFreed() error {
	return invalid("Cot removed this session's files to free storage. Send a message to go on: Cot then clones its repositories again.")
}

// reopen gives a session whose files were removed a new sandbox, in the
// background, and then sends its first queued message. The caller holds the
// workspace lock.
func (s *Service) reopen(ctx context.Context, owner *store.User, x *store.Sandbox, e *store.Session) error {
	if x.EnvironmentID == "" {
		return invalid("this session cannot open again, because its environment was deleted. You can still read it; start a new session to go on")
	}
	t, err := s.Store.GetEnvironment(ctx, x.EnvironmentID)
	if err != nil {
		return err
	}
	e = s.avoidLimit(ctx, owner, x, e)
	// Nothing ties it to the machine it was on.
	on, err := s.placeSandbox(ctx, owner, t, e.HarnessID, "")
	if err != nil {
		return err
	}
	if err := s.freeSlot(ctx, owner, x.ID); err != nil {
		return err
	}
	if err := s.Store.ReopenSandbox(ctx, x.ID, e.ID); err != nil {
		return err
	}
	x.Status, x.RunnerID = store.SandboxProvisioning, on
	s.setSessionStatus(ctx, e.ID, store.SessionStarting)
	s.Audit.Record(ctx, owner.ID, "session.reopen", "session", e.ID, map[string]any{"sandbox": x.Name})
	go s.begin(context.WithoutCancel(ctx), owner, x, e.ID)
	return nil
}

// unopen undoes a reopening that failed or was interrupted before the
// repositories were ready. The next message tries again.
func (s *Service) unopen(ctx context.Context, x *store.Sandbox) {
	if err := s.Runner.Delete(ctx, x.DriverRef); err != nil && !errors.Is(err, runner.ErrNotFound) {
		s.Log.Warn("delete a sandbox that did not open again", "sandbox", x.Name, "err", err)
	}
	s.forgetAgent(x.DriverRef)
	x.Status = store.SandboxFreed
	_ = s.Store.SetSandboxStatus(ctx, x.ID, store.SandboxFreed, "")
}

// halfOpen reports whether a session's sandbox was being opened again when
// cotd stopped: its repositories are ready last.
func (s *Service) halfOpen(ctx context.Context, x *store.Sandbox) bool {
	if !x.Managed || x.Folder != "" || x.Status != store.SandboxProvisioning && x.Status != store.SandboxRunning {
		return false
	}
	es, err := s.Store.ListSessions(ctx, x.ID)
	if err != nil || len(es) != 1 || es[0].AgentRef == "" {
		return false
	}
	repos, err := s.Store.ListSessionRepos(ctx, es[0].ID)
	return err == nil && slices.ContainsFunc(repos, func(r store.SessionRepo) bool { return !r.Ready })
}

// reopenScript puts repository $1, fresh from its remote, on branch $2 as it
// was pushed, and prints where its changes since base branch $3 begin. It
// prints "gone" if the remote no longer has the branch.
const reopenScript = `set -e
cd "$1"
was=$2 base=$3
if [ -n "$was" ] && [ "$was" != "$base" ]; then
  git fetch -q origin "+refs/heads/$was:refs/remotes/origin/$was" 2>/dev/null || true
  if ! git rev-parse -q --verify "refs/remotes/origin/$was" >/dev/null; then echo gone; exit 0; fi
  git switch -q --no-track -C "$was" "refs/remotes/origin/$was"
fi
start=
for r in "refs/remotes/origin/$base" "refs/heads/$base"; do
  if [ -n "$base" ] && git rev-parse -q --verify "$r^{commit}" >/dev/null; then start=$(git merge-base "$r" HEAD) || start=; break; fi
done
[ -n "$start" ] || start=$(git rev-parse -q --verify HEAD) || true
printf 'ok\t%s\n' "$start"`

// branchesBefore are the branches that a session's repositories were on when
// it was paused, by path.
func branchesBefore(x *store.Sandbox, e *store.Session) map[string]string {
	var w Work
	if x.WorkJSON != "" && json.Unmarshal([]byte(x.WorkJSON), &w) == nil && len(w.Branches) > 0 {
		return w.Branches
	}
	// Paused by a Cot that did not note them.
	out := map[string]string{}
	var t Totals
	_ = json.Unmarshal(e.Changes, &t)
	for _, r := range t.Git {
		out[r.Path] = r.Branch
	}
	return out
}

// restoreBranches puts the repositories of a session that opens again on the
// branches they were on.
func (s *Service) restoreBranches(ctx context.Context, owner *store.User, x *store.Sandbox, e *store.Session) error {
	repos, err := s.Store.ListSessionRepos(ctx, e.ID)
	if err != nil {
		return err
	}
	here, err := s.listRepos(ctx, x)
	if err != nil {
		return fmt.Errorf("look for repositories: %w", err)
	}
	was := branchesBefore(x, e)
	for _, r := range repos {
		if slices.ContainsFunc(here, func(h EnvRepo) bool { return h.Path == r.Path }) {
			out, err := s.git(ctx, owner, x, cloneTimeout, reopenScript, r.Path, was[r.Path], r.BaseBranch)
			if err != nil {
				return fmt.Errorf("open %s again: %w", repoLabel(r), err)
			}
			if sha, ok := strings.CutPrefix(strings.TrimSpace(out), "ok\t"); ok {
				r.BaseSHA = sha
			} else if r.Picked {
				s.record(ctx, e.ID, proto.KindSystemNotice, proto.TextPayload{Level: "note",
					Text: fmt.Sprintf("The branch %s of %s is not on the remote any more, for example because it was merged. The session goes on from the newest %s.", was[r.Path], repoLabel(r), r.BaseBranch)})
			}
		}
		r.Ready = true
		if err := s.Store.PutSessionRepo(ctx, e.ID, r); err != nil {
			return err
		}
	}
	// The note is about the files that are gone.
	return s.Store.SetSandboxWork(ctx, x.ID, "")
}

// freedLast reports whether a session's files were removed after its last
// turn.
func freedLast(evs []*store.SessionEvent) bool {
	for _, ev := range slices.Backward(evs) {
		switch ev.Kind {
		case proto.KindFilesFreed:
			return true
		case proto.KindTurnStarted:
			return false
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Automations

// hasRoom reports whether a machine that u may use has storage for a new
// session.
func (s *Service) hasRoom(ctx context.Context, u *store.User) bool {
	ms, err := s.machines(ctx)
	if err != nil || len(ms) == 0 {
		return true // StartSession says what is wrong
	}
	return slices.ContainsFunc(ms, func(m machine) bool {
		return (m.r.Mode != store.RunnerRemote || m.r.Allows(u.ID)) && !s.storageFull(m.id)
	})
}

// waitForRoom holds back an automation's run while the storage is full, and
// says why if it has to be skipped. limit is how many of its runs may wait.
func (s *Service) waitForRoom(ctx context.Context, a *store.Automation, owner *store.User, mayWait bool, limit int) string {
	if s.hasRoom(ctx, owner) {
		return ""
	}
	const full = "Skipped: the storage for sessions is full. Delete sessions you no longer need, or ask an admin for more storage."
	if !mayWait {
		return full
	}
	st := &s.storage
	st.mu.Lock()
	if st.waiting[a.ID] >= limit {
		st.mu.Unlock()
		return "Skipped: an earlier run still waits, because the storage for sessions is full."
	}
	if st.waiting == nil {
		st.waiting = map[string]int{}
	}
	st.waiting[a.ID]++
	st.mu.Unlock()
	defer func() {
		st.mu.Lock()
		defer st.mu.Unlock()
		st.waiting[a.ID]--
	}()
	wait := cmp.Or(s.RoomWait, roomWait)
	every := min(15*time.Second, wait/10)
	for end := time.Now().Add(wait); time.Now().Before(end); {
		select {
		case <-ctx.Done():
			return full
		case <-time.After(every):
		}
		if s.hasRoom(ctx, owner) {
			return ""
		}
	}
	return full
}

func (s *Service) waitingRuns(automationID string) int {
	s.storage.mu.Lock()
	defer s.storage.mu.Unlock()
	return s.storage.waiting[automationID]
}

// alertStorage tells the admins' browsers that a machine is nearly full.
func (s *Service) alertStorage(ctx context.Context, m machine, used float64) {
	us, err := s.Store.ListUsers(ctx)
	if err != nil {
		s.Log.Warn("send alert", "err", err)
		return
	}
	on := ""
	if m.r.Mode == store.RunnerRemote {
		on = " on " + m.name
	}
	p := pushed{Title: "Cot's storage is " + percent(used) + " full", Body: "See what takes the space" + on, Tag: "storage-" + m.id, Path: "/settings/storage"}
	for _, u := range us {
		if !u.IsAdmin() {
			continue
		}
		if err := s.push(ctx, u.ID, p, webpush.Message{Topic: "storage", Urgent: true, TTL: 12 * time.Hour}); err != nil {
			s.Log.Warn("send alert", "user", u.ID, "err", err)
		}
	}
}

// ---------------------------------------------------------------------------
// The Storage page

// MachineStorage is the storage of one machine, as a user may see it.
type MachineStorage struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Error string `json:"error,omitempty"`
	Used  uint64 `json:"used"`
	Total uint64 `json:"total"` // 0 if not known
	// State is ok, high (Cot cleans up) or full (no new sessions). CleanAt
	// and FullAt are the fractions where that begins.
	State   string  `json:"state"`
	CleanAt float64 `json:"clean_at"`
	FullAt  float64 `json:"full_at"`

	Builds   []BuildStorage   `json:"builds"`
	Sessions []SessionStorage `json:"sessions"` // the user's own
	// Others are the sessions of other users: only how much they take.
	Others     int    `json:"others"`
	OthersSize uint64 `json:"others_size"`
}

// BuildStorage is an environment's build.
type BuildStorage struct {
	Environment string `json:"environment"`
	Size        uint64 `json:"size,omitempty"` // 0 if not known
	LastUsedAt  string `json:"last_used_at"`
}

// SessionStorage is a session with files.
type SessionStorage struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Size     uint64 `json:"size,omitempty"` // 0 if not known
	ActiveAt string `json:"active_at"`
	// Kept says why its files cannot be removed; "" if they can.
	Kept string `json:"kept,omitempty"`
}

// StorageWarning is the state of the fullest machine that a user should know
// about, and the used fraction of its storage.
type StorageWarning struct {
	State string  `json:"state"` // ok, high or full
	Used  float64 `json:"used"`
}

// GetStorageWarning reports what CheckStorage last found: that a machine is
// full to everyone who uses it, and that it is nearly full to the admins.
func (s *Service) GetStorageWarning(ctx context.Context, actor *store.User) (StorageWarning, error) {
	w := StorageWarning{State: "ok"}
	if err := authz.Can(actor, authz.ReadShared, authz.Resource{}); err != nil {
		return w, err
	}
	ms, err := s.machines(ctx)
	if err != nil {
		return w, err
	}
	s.storage.mu.Lock()
	defer s.storage.mu.Unlock()
	for _, m := range ms {
		used := s.storage.used[m.id]
		if !actor.IsAdmin() && m.r.Mode == store.RunnerRemote && !m.r.Allows(actor.ID) || used <= w.Used {
			continue
		}
		if s.storage.full[m.id] {
			w = StorageWarning{"full", used}
		} else if actor.IsAdmin() && s.storage.told[m.id] > 0 {
			w = StorageWarning{"high", used}
		}
	}
	return w, nil
}

// GetStorage reports what takes the storage of the machines that the actor may
// use: builds, their own sessions, and the sum of everyone else's.
func (s *Service) GetStorage(ctx context.Context, actor *store.User) ([]MachineStorage, error) {
	if err := authz.Can(actor, authz.ReadShared, authz.Resource{}); err != nil {
		return nil, err
	}
	ms, err := s.machines(ctx)
	if err != nil {
		return nil, err
	}
	xs, err := s.Store.ListSandboxes(ctx, "")
	if err != nil {
		return nil, err
	}
	mine, err := s.Store.ListSessionsOfOwner(ctx, actor.ID)
	if err != nil {
		return nil, err
	}
	envs, err := s.Store.ListEnvironments(ctx)
	if err != nil {
		return nil, err
	}
	envName := map[string]string{}
	for _, t := range envs {
		envName[t.ID] = t.Name
	}
	out := []MachineStorage{}
	for _, m := range ms {
		if m.r.Mode == store.RunnerRemote && !actor.IsAdmin() && !m.r.Allows(actor.ID) {
			continue
		}
		v := MachineStorage{ID: m.id, Name: m.name, State: "ok", Builds: []BuildStorage{}, Sessions: []SessionStorage{}}
		i, err := m.info(ctx)
		if err != nil {
			v.Error = userError(err)
			out = append(out, v)
			continue
		}
		marks, used := marksOf(i), usedPart(i)
		v.Used, v.Total, v.CleanAt, v.FullAt = i.PoolUsed, i.PoolTotal, marks.clean, marks.full
		if used >= marks.full {
			v.State = "full"
		} else if used >= marks.clean {
			v.State = "high"
		}
		uctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		size, err := m.rn.DiskUsage(uctx)
		cancel()
		if err != nil { // an older runner, for example
			s.Log.Warn("disk usage", "runner", m.name, "err", err)
		}
		builds, err := s.Store.ListBuilds(ctx, "", m.id)
		if err != nil {
			return nil, err
		}
		for _, b := range builds {
			v.Builds = append(v.Builds, BuildStorage{Environment: envName[b.EnvironmentID], Size: size[b.DriverRef], LastUsedAt: b.LastUsedAt})
		}
		for _, x := range xs {
			if x.RunnerID != m.id || x.Status == store.SandboxFreed {
				continue
			}
			if x.OwnerUserID != actor.ID {
				v.Others++
				v.OthersSize += size[x.DriverRef]
				continue
			}
			for _, e := range mine {
				if e.SandboxID != x.ID {
					continue
				}
				if e.Queue, err = s.Store.ListQueue(ctx, e.ID); err != nil {
					return nil, err
				}
				v.Sessions = append(v.Sessions, SessionStorage{ID: e.ID, Title: e.Title, Size: size[x.DriverRef], ActiveAt: e.ActiveAt, Kept: s.whyKept(ctx, x, e)})
			}
		}
		slices.SortStableFunc(v.Builds, func(a, b BuildStorage) int { return cmp.Compare(b.Size, a.Size) })
		slices.SortStableFunc(v.Sessions, func(a, b SessionStorage) int { return cmp.Compare(b.Size, a.Size) })
		out = append(out, v)
	}
	return out, nil
}
