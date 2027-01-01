package service

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/sugetek/cot/internal/carry"
	"github.com/sugetek/cot/internal/ident"
	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/store"
)

// Handoff between a local cotd and a server. The local cotd is the client: it
// sends a session to the server (ImportSession) and fetches it again
// (ExportSession). The server never calls it. A Transfer carries the unpushed
// Git work and the conversation. The agent on the other side cannot read the
// first one's memory: like an agent that takes over, it gets a summary.

// Transfer is a session on its way.
type Transfer struct {
	From        string            `json:"from,omitempty"` // the computer, for people
	Environment string            `json:"environment,omitempty"`
	Harness     string            `json:"harness"`
	Title       string            `json:"title,omitempty"`
	ModeID      string            `json:"mode_id,omitempty"`
	Config      map[string]string `json:"config,omitempty"`

	Repo   string `json:"repo"` // clone URL
	Base   string `json:"base,omitempty"`
	Branch string `json:"branch,omitempty"` // the session's branch, on the way back
	Dir    string `json:"dir,omitempty"`    // where in the repository it works
	Bundle []byte `json:"bundle"`           // see package carry
	// Repos replace these five when a session of the server moves to a
	// computer (see arrive.go): it can have several.
	Repos []TransferRepo `json:"repos,omitempty"`

	Events []*store.SessionEvent `json:"events"`
	Images []TransferImage       `json:"images,omitempty"`
}

// TransferImage is an image of the conversation.
type TransferImage struct {
	ID       string `json:"id"`
	MimeType string `json:"mime_type"`
	Data     []byte `json:"data"`
}

// Limits of a conversation on its way: the newest part is kept.
const (
	maxCarriedEvents = 24 << 20
	maxCarriedImages = 20 << 20
	// MaxTransfer fits a Transfer as JSON, with its bundle and images in base64.
	MaxTransfer = (carry.MaxBundle+maxCarriedImages)*4/3 + 2*maxCarriedEvents + 1<<20
)

// carriedKinds are the events that move. Not permission requests: cotd acts on
// some of the stored ones (see environmentChange), and nobody can answer them
// on the other side. Nor what describes the agent that ran here.
var carriedKinds = []string{proto.KindUserMessage, proto.KindAgentMessage, proto.KindAgentThought, proto.KindAgentPlan,
	proto.KindToolStart, proto.KindToolUpdate, proto.KindTurnStarted, proto.KindTurnCompleted, proto.KindTurnFailed, proto.KindAgentSwitched}

// conversation collects a session's events after one, and their images.
func (s *Service) conversation(ctx context.Context, id string, after int64) ([]*store.SessionEvent, []TransferImage, error) {
	all, err := s.Store.ListSessionEvents(ctx, id, after, 0)
	if err != nil {
		return nil, nil, err
	}
	evs, images := []*store.SessionEvent{}, []TransferImage{}
	size, imageSize := 0, 0
	for _, ev := range slices.Backward(all) {
		if !slices.Contains(carriedKinds, ev.Kind) {
			continue
		}
		if size += len(ev.Payload) + 100; size > maxCarriedEvents {
			break
		}
		evs = append(evs, ev)
		var m userMessage
		if ev.Kind != proto.KindUserMessage || json.Unmarshal(ev.Payload, &m) != nil {
			continue
		}
		for _, iid := range m.Images {
			i, err := s.Store.GetImage(ctx, id, iid)
			if errors.Is(err, store.ErrNotFound) {
				continue
			} else if err != nil {
				return nil, nil, err
			}
			if imageSize += len(i.Data); imageSize <= maxCarriedImages {
				images = append(images, TransferImage{ID: iid, MimeType: i.MimeType, Data: i.Data})
			}
		}
	}
	slices.Reverse(evs)
	return evs, images, nil
}

// received checks a conversation from another cotd and gives its images new
// ids: the old ones may exist here already.
func received(t *Transfer) (store.Import, error) {
	im := store.Import{Dir: t.Dir}
	if t.Dir != "" && !filepath.IsLocal(t.Dir) {
		return im, invalid("invalid folder in the repository %q", t.Dir)
	}
	ids, size := map[string]string{}, 0
	for _, i := range t.Images {
		if size += len(i.Data); !imageTypes[i.MimeType] || size > maxCarriedImages {
			return im, invalid("the images of the conversation are too large or of an unknown type")
		}
		ids[i.ID] = "i" + ident.Random(8)
		im.Images = append(im.Images, store.Image{ID: ids[i.ID], MimeType: i.MimeType, Data: i.Data})
	}
	for _, ev := range t.Events {
		if ev == nil || !slices.Contains(carriedKinds, ev.Kind) {
			continue
		}
		if _, err := time.Parse(time.RFC3339Nano, ev.TS); err != nil {
			return im, invalid("the conversation has an event without a time")
		}
		e := &store.SessionEvent{TS: ev.TS, Kind: ev.Kind, Payload: ev.Payload}
		if len(e.Payload) == 0 {
			e.Payload = json.RawMessage(`{}`)
		}
		if ev.Kind == proto.KindUserMessage {
			var m userMessage
			if err := json.Unmarshal(ev.Payload, &m); err != nil {
				return im, invalid("the conversation has a message that cannot be read")
			}
			var known []string
			for _, id := range m.Images {
				if ids[id] != "" {
					known = append(known, ids[id])
				}
			}
			m.Images = known
			e.Payload, _ = json.Marshal(m)
		}
		im.Events = append(im.Events, e)
	}
	return im, nil
}

// shortName makes the name of a computer fit a line of text.
func shortName(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 100 {
		s = strings.ToValidUTF8(s[:100], "")
	}
	return s
}

// movable refuses to move a session that is in use.
func movable(e *store.Session) error {
	switch {
	case e.Moved != nil:
		return movedErr(e)
	case e.Status == store.SessionStarting:
		return invalid("the session is still starting; try again once it is ready")
	case working(e.Status):
		return invalid("the agent is still working; wait until it is done, or stop it")
	case len(e.Queue) > 0:
		return invalid("messages are waiting to be sent; send or remove them first")
	}
	return nil
}

func movedErr(e *store.Session) error {
	return invalid("this session continued on %s; go on there, or use this copy again", e.Moved.Name)
}

// ImportResult is a session that arrived. Event is the last one that both
// sides have.
type ImportResult struct {
	Session string `json:"session"`
	Event   int64  `json:"event"`
}

// ImportSession continues a session from the actor's computer in a sandbox:
// it clones the repository, adds the work and starts the agent.
func (s *Service) ImportSession(ctx context.Context, actor *store.User, t Transfer) (*ImportResult, error) {
	if s.Folders != nil {
		return nil, invalid("only a Cot server takes sessions over")
	}
	if len(t.Bundle) == 0 || len(t.Bundle) > carry.MaxBundle || t.Repo == "" {
		return nil, invalid("the session comes without its work, or with too much of it")
	}
	im, err := received(&t)
	if err != nil {
		return nil, err
	}
	im.Bundle = t.Bundle
	from := shortName(t.From)
	if from == "" {
		from = "another computer"
	}
	res := &ImportResult{}
	e, err := s.StartSession(ctx, actor, StartSessionReq{Environment: t.Environment, Harness: t.Harness, Title: t.Title, ModeID: t.ModeID, Config: t.Config,
		Repos: []RepoPick{{Repo: t.Repo, Branch: t.Base}},
		imported: func(id string) error {
			if res.Event, err = s.Store.ImportIntoSession(ctx, id, im); err != nil {
				return err
			}
			s.record(ctx, id, proto.KindSystemNotice, proto.TextPayload{Text: "Continued from " + from + ".", Level: "note"})
			s.Audit.Record(ctx, actor.ID, "session.import", "session", id, map[string]any{"from": from, "repo": cleanRemote(t.Repo), "bytes": len(t.Bundle)})
			return nil
		}})
	if err != nil {
		return nil, err
	}
	res.Session = e.ID
	return res, nil
}

// applyImport puts the work that came with a session into its new clone. The
// caller has set up the repositories and holds the workspace lock.
func (s *Service) applyImport(ctx context.Context, owner *store.User, x *store.Sandbox, e *store.Session) error {
	dir, bundle, err := s.Store.PendingImport(ctx, e.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	repos, err := s.Store.ListSessionRepos(ctx, e.ID)
	if err != nil {
		return err
	}
	if len(repos) == 0 {
		return invalid("the repository of this session is missing")
	}
	r := repos[0]
	from, err := carry.Unpack(ctx, s.gitRun(owner, x), r.Path, e.Branch, r.BaseBranch, bundle)
	if err != nil {
		return err
	}
	r.BaseSHA = from
	if err := s.Store.PutSessionRepo(ctx, e.ID, r); err != nil {
		return err
	}
	if dir != "" {
		e.Cwd = r.Path + "/" + filepath.ToSlash(dir)
		if err := s.Store.UpdateSession(ctx, e.ID, store.SessionUpdate{Cwd: &e.Cwd}); err != nil {
			return err
		}
	}
	return s.Store.ImportDone(ctx, e.ID)
}

// gitRun runs the scripts of package carry in a sandbox.
func (s *Service) gitRun(owner *store.User, x *store.Sandbox) carry.Run {
	return func(ctx context.Context, stdin, script string, args ...string) (string, error) {
		out, err := s.gitWith(ctx, owner, x, 5*time.Minute, stdin, script, args...)
		var ge *gitError
		if errors.As(err, &ge) {
			err = invalid("%s", ge.Msg)
		}
		return out, err
	}
}

// ExportReq asks for what happened in a session since it was imported.
type ExportReq struct {
	After int64  `json:"after"` // the last event the other side has
	Have  string `json:"have"`  // a commit it has
	// Repos asks for a session that the other side does not have yet: commits
	// that it has, by the path of each repository here.
	Repos map[string][]string `json:"repos,omitempty"`
}

// ExportSession packs a session for the actor's computer. The session stays:
// SetMoved ends it here once the other side has it.
func (s *Service) ExportSession(ctx context.Context, actor *store.User, id string, req ExportReq) (*Transfer, error) {
	e, x, err := s.ownSession(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if x.Folder != "" {
		return nil, invalid("this session is on this computer already")
	}
	if req.Repos == nil && !commitRe.MatchString(req.Have) {
		return nil, invalid("name a commit that your computer has")
	}
	defer s.lockWorkspace(x.ID)()
	if e, err = s.Store.GetSession(ctx, id); err != nil {
		return nil, err
	}
	if err := movable(e); err != nil {
		return nil, err
	}
	if _, _, err := s.Store.PendingImport(ctx, id); err == nil {
		return nil, invalid("the session has not started here yet: send a message to try again, or use the copy on your computer")
	}
	if req.Repos != nil {
		if err := s.ensureRunning(ctx, actor, x); err != nil {
			return nil, err
		}
		t := &Transfer{Harness: e.HarnessID, Title: e.Title, Config: portable(e)}
		if t.Repos, err = s.exportRepos(ctx, actor, x, e, req.Repos); err != nil {
			return nil, err
		}
		if t.Events, t.Images, err = s.conversation(ctx, id, 0); err != nil {
			return nil, err
		}
		s.Audit.Record(ctx, actor.ID, "session.export", "session", id, map[string]any{"repos": len(t.Repos)})
		return t, nil
	}
	repos, err := s.Store.ListSessionRepos(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(repos) == 0 || repos[0].Path == "" {
		return nil, invalid("this session has no repository")
	}
	if err := s.ensureRunning(ctx, actor, x); err != nil {
		return nil, err
	}
	run := s.gitRun(actor, x)
	sum, err := carry.Look(ctx, run, repos[0].Path)
	if err != nil {
		return nil, err
	}
	work, err := carry.Pack(ctx, run, repos[0].Path, req.Have)
	if err != nil {
		return nil, err
	}
	t := &Transfer{Harness: e.HarnessID, Title: e.Title, Repo: repos[0].URL, Base: repos[0].BaseBranch, Branch: sum.Branch, Bundle: work.Bundle}
	if t.Events, t.Images, err = s.conversation(ctx, id, req.After); err != nil {
		return nil, err
	}
	s.Audit.Record(ctx, actor.ID, "session.export", "session", id, map[string]any{"bytes": len(work.Bundle)})
	return t, nil
}

// portable are the choices that go along to a computer, such as the model. Not
// the permission mode: what an agent may do alone in a sandbox, it may not do
// without one.
func portable(e *store.Session) map[string]string {
	var opts []struct {
		ID       string `json:"id"`
		Category string `json:"category"`
	}
	_ = json.Unmarshal(e.Config, &opts)
	out := map[string]string{}
	for _, o := range opts {
		if v, ok := e.Picks[o.ID]; ok && o.ID != "mode" && o.Category != "mode" {
			out[o.ID] = v
		}
	}
	return out
}

// SetMoved ends a session here because it went on elsewhere, on a computer
// with this name. The conversation stays readable.
func (s *Service) SetMoved(ctx context.Context, actor *store.User, id, name string) error {
	_, x, err := s.ownSession(ctx, actor, id)
	if err != nil {
		return err
	}
	if name = shortName(name); name == "" {
		return invalid("say where the session went on")
	}
	defer s.lockWorkspace(x.ID)()
	e, err := s.Store.GetSession(ctx, id)
	if err != nil {
		return err
	}
	if err := movable(e); err != nil {
		return err
	}
	return s.moved(ctx, actor, x, e, store.Moved{Name: name})
}

// moved ends session e here. The caller holds the workspace lock.
func (s *Service) moved(ctx context.Context, actor *store.User, x *store.Sandbox, e *store.Session, m store.Moved) error {
	if err := s.Store.SetSessionMoved(ctx, e.ID, &m); err != nil {
		return err
	}
	s.Audit.Record(ctx, actor.ID, "session.move", "session", e.ID, map[string]any{"to": m.Name})
	x, err := s.Store.GetSandboxByID(ctx, x.ID)
	if err == nil && x.Managed && x.Status == store.SandboxRunning {
		err = s.pause(ctx, x, "Continued on "+m.Name+".")
	}
	if err != nil {
		s.Log.Warn("pause a session that moved", "session", e.ID, "err", err)
	}
	s.publishQueue(e.ID) // clients load the session again
	return nil
}

// ReopenSession goes on with this copy of a session that moved. The other copy
// stays as it is.
func (s *Service) ReopenSession(ctx context.Context, actor *store.User, id string) error {
	_, x, err := s.ownSession(ctx, actor, id)
	if err != nil {
		return err
	}
	defer s.lockWorkspace(x.ID)()
	if err := s.Store.SetSessionMoved(ctx, id, nil); err != nil {
		return err
	}
	s.Audit.Record(ctx, actor.ID, "session.reopen", "session", id, nil)
	s.publishQueue(id)
	return nil
}
