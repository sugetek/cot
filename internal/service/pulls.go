package service

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sugetek/cot/internal/store"
)

// The organization GitHub App posts an event when a pull request or its checks
// change. Cot then asks GitHub at once, instead of at the next of its regular
// checks. Those go on, for events that are lost and repositories without the
// App. An event only says where to look: what a session gets to see comes from
// GitHub, read with its owner's token.

// pullSettle is how long Cot waits for more events of the same pull request:
// the jobs of a workflow report one by one.
const pullSettle = time.Second

// pullEvent is what a GitHub event says changed. Number is 0 if it names only
// a branch, and Branch is "" if that is in a fork.
type pullEvent struct {
	Repo   string
	Branch string
	Number int
	Opened bool // a session may not know this pull request yet
}

type pullEvents struct {
	mu sync.Mutex
	// due has the events that wait for pullSettle.
	due map[pullEvent]bool
}

// pullEventsOf reads which pull requests an event is about, if any.
func pullEventsOf(kind string, body []byte) []pullEvent {
	type checks struct {
		HeadBranch   string `json:"head_branch"`
		PullRequests []struct {
			Number int `json:"number"`
		} `json:"pull_requests"`
	}
	var p struct {
		Action      string `json:"action"`
		Repository  ghRepo `json:"repository"`
		PullRequest *struct {
			Number int `json:"number"`
			Head   struct {
				Ref  string  `json:"ref"`
				Repo *ghRepo `json:"repo"`
			} `json:"head"`
		} `json:"pull_request"`
		CheckRun *struct {
			CheckSuite checks `json:"check_suite"`
		} `json:"check_run"`
		WorkflowRun *struct {
			checks
			HeadRepository *ghRepo `json:"head_repository"`
		} `json:"workflow_run"`
	}
	if json.Unmarshal(body, &p) != nil || p.Repository.FullName == "" {
		return nil
	}
	repo := strings.ToLower(p.Repository.FullName)
	var c checks
	switch {
	case kind == "pull_request" && p.PullRequest != nil:
		switch p.Action {
		case "opened", "reopened", "closed", "synchronize", "edited", "converted_to_draft", "ready_for_review":
		default:
			return nil
		}
		ev := pullEvent{Repo: repo, Number: p.PullRequest.Number, Opened: p.Action == "opened" || p.Action == "reopened"}
		if r := p.PullRequest.Head.Repo; r != nil && strings.EqualFold(r.FullName, repo) {
			ev.Branch = p.PullRequest.Head.Ref
		}
		return []pullEvent{ev}
	case kind == "check_run" && p.CheckRun != nil:
		c = p.CheckRun.CheckSuite
	case kind == "workflow_run" && p.WorkflowRun != nil:
		c = p.WorkflowRun.checks
		if r := p.WorkflowRun.HeadRepository; r != nil && !strings.EqualFold(r.FullName, repo) {
			c.HeadBranch = "" // a fork's branch may have the same name
		}
	default:
		return nil
	}
	var out []pullEvent
	for _, pr := range c.PullRequests {
		out = append(out, pullEvent{Repo: repo, Branch: c.HeadBranch, Number: pr.Number})
	}
	if out == nil && c.HeadBranch != "" {
		out = append(out, pullEvent{Repo: repo, Branch: c.HeadBranch})
	}
	return out
}

// pullChanged looks at the sessions of a pull request soon, once for all
// events that arrive until then. It does not wait.
func (s *Service) pullChanged(ev pullEvent) {
	s.pullEvents.mu.Lock()
	defer s.pullEvents.mu.Unlock()
	if s.pullEvents.due[ev] {
		return
	}
	if s.pullEvents.due == nil {
		s.pullEvents.due = map[pullEvent]bool{}
	}
	s.pullEvents.due[ev] = true
	time.AfterFunc(pullSettle, func() {
		// Before the lookup: an event during it needs another one.
		s.pullEvents.mu.Lock()
		delete(s.pullEvents.due, ev)
		s.pullEvents.mu.Unlock()
		s.lookAtPull(context.Background(), ev)
	})
}

// lookAtPull updates the sessions that an event is about.
func (s *Service) lookAtPull(ctx context.Context, ev pullEvent) {
	es, err := s.Store.ListSessionsOfRepo(ctx, ev.Repo)
	if err != nil {
		s.Log.Warn("list the sessions of a pull request", "err", err)
		return
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for _, e := range es {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			s.lookAtPullOf(ctx, e, ev)
		}()
	}
	wg.Wait()
}

func (s *Service) lookAtPullOf(ctx context.Context, e *store.Session, ev pullEvent) {
	owner, err := s.Store.GetUser(ctx, e.OwnerUserID)
	if err != nil || owner.Status != store.UserActive || e.Moved != nil {
		return
	}
	var t Totals
	_ = json.Unmarshal(e.Changes, &t)
	numbers := map[int]bool{}
	if ev.Number != 0 {
		numbers[ev.Number] = true
	}
	var known []RepoChanges
	onBranch := ev.Branch != "" && e.Branch == ev.Branch &&
		slices.ContainsFunc(e.Repos, func(r string) bool { return strings.EqualFold(r, ev.Repo) })
	for _, r := range t.Git {
		if !strings.EqualFold(r.GitHub, ev.Repo) {
			continue
		}
		branch := ev.Branch != "" && r.Branch == ev.Branch && !r.OnBase
		if !branch && (r.PR == nil || !numbers[r.PR.Number]) {
			continue
		}
		onBranch = onBranch || branch
		if r.PR != nil {
			numbers[r.PR.Number] = true
		}
		if openPR(r) {
			known = append(known, r)
		}
	}
	switch {
	case len(known) > 0:
		s.updatePRs(e.ID, e.OwnerUserID, known)
	case ev.Opened && onBranch:
		// The agent pushed and opened it in a turn that still goes on.
		s.refreshTotals(e.ID)
	}
	// Read only now, as a thread follows a new pull request by itself.
	fs, err := s.Store.ListFollows(ctx, e.ID)
	if err != nil {
		s.Log.Warn("list followed pull requests", "session", e.ID, "err", err)
		return
	}
	for _, f := range fs {
		if strings.EqualFold(f.Repo, ev.Repo) && numbers[f.Number] {
			go s.checkFollow(ctx, f) // may take long, as it resumes the session
		}
	}
}
