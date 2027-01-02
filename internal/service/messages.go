package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/sugetek/cot/internal/ident"
	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/store"
)

// Messages from the user. An idle agent gets them at once; while it works they
// wait in the session's queue. An agent that can steer takes them at its next
// step; the others get one each turn.

// KindQueue is an ephemeral hub event: a session's queue changed.
const KindQueue = "session.queue"

const (
	maxPrompt        = 1 << 20
	maxQueue         = 20
	maxAttached      = 8 // images and files
	maxImageBytes    = 5 << 20
	maxAttachedBytes = 20 << 20
)

// userMessage is the payload of proto.KindUserMessage.
type userMessage struct {
	Text   string             `json:"text"`
	From   string             `json:"from,omitempty"`   // what sent it: "" for a user
	By     string             `json:"by,omitempty"`     // which user, in a shared project
	Images []string           `json:"images,omitempty"` // image ids
	Files  []store.Attachment `json:"files,omitempty"`  // without their data
	// Updates are what it tells a project's conversation about its threads.
	Updates []store.ProjectUpdate `json:"updates,omitempty"`
	Steered bool                  `json:"steered,omitempty"` // taken mid-turn
}

// What sends messages to agents, other than users. Learning leaves these out.
const (
	FromCot         = "cot"         // about a pull request, or a project's threads
	FromCoordinator = "coordinator" // of the session's project
)

func titleFrom(text string) string {
	t := strings.Join(strings.Fields(text), " ")
	if r := []rune(t); len(r) > 60 {
		t = string(r[:60]) + "…"
	}
	return t
}

// agentTitle names a session as its agent suggests, unless it has a name that
// is not just the start of the prompt.
func (s *Service) agentTitle(ctx context.Context, sessionID, title string) {
	e, err := s.Store.GetSession(ctx, sessionID)
	if err != nil || e.TitleSource != store.TitlePrompt {
		return
	}
	evs, err := s.Store.ListSessionEvents(ctx, sessionID, 0, 0)
	if err != nil {
		return
	}
	for _, ev := range evs {
		var m userMessage
		if ev.Kind == proto.KindUserMessage && json.Unmarshal(ev.Payload, &m) == nil && repeatsPrompt(title, m.Text) {
			return // a better one may follow
		}
	}
	title = titleFrom(title)
	if ok, err := s.Store.SuggestSessionTitle(ctx, sessionID, title, store.TitleAgent); err != nil || !ok {
		return
	}
	b, _ := json.Marshal(proto.TitlePayload{Title: title})
	s.publish(sessionID, &store.SessionEvent{TS: time.Now().UTC().Format(time.RFC3339Nano), Kind: KindRenamed, Payload: b})
}

// repeatsPrompt reports whether a title is only the prompt, whole or cut off:
// agents send that when they could not make a title.
func repeatsPrompt(title, prompt string) bool {
	title, _, _ = strings.Cut(title, filesTag) // what attached files add
	title, prompt = strings.Join(strings.Fields(title), " "), strings.Join(strings.Fields(prompt), " ")
	if title == "" || title == prompt || strings.HasPrefix(title, handoverTag) || strings.HasPrefix(title, memoryTag) || strings.HasPrefix(title, projectTag) {
		return true
	}
	head := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(title, "…"), "..."))
	// A short title may well start like the prompt; a long one is a cut prompt.
	return (head != title || len([]rune(title)) >= 100) && strings.HasPrefix(prompt, head)
}

func checkMessage(m Message) (Message, error) {
	m.Text = strings.TrimSpace(m.Text)
	if len(m.Text) > maxPrompt {
		return m, invalid("prompt too long")
	}
	if len(m.Images)+len(m.Files) > maxAttached {
		return m, invalid("at most %d files fit in one message", maxAttached)
	}
	total := 0
	for _, i := range m.Images {
		switch i.MimeType {
		case "image/png", "image/jpeg", "image/gif", "image/webp":
		default:
			return m, invalid("only PNG, JPEG, GIF and WebP images can be attached")
		}
		// They are served again later: never store anything else as an image.
		if http.DetectContentType(i.Data) != i.MimeType {
			return m, invalid("an attached file is not a valid %s image", strings.TrimPrefix(i.MimeType, "image/"))
		}
		if total += len(i.Data); len(i.Data) > maxImageBytes || total > maxAttachedBytes {
			return m, invalid("images can be up to %d MB each and %d MB together", maxImageBytes>>20, maxAttachedBytes>>20)
		}
	}
	m.Files = slices.Clone(m.Files)
	for i, f := range m.Files {
		f.Name = fileName(f.Name)
		if err := checkFile(f.Name, f.Data); err != nil {
			return m, err
		}
		if total += len(f.Data); total > maxAttachedBytes {
			return m, invalid("files can be up to %d MB together", maxAttachedBytes>>20)
		}
		m.Files[i] = f
	}
	return m, nil
}

// newMessage stores the images and files of a checked message.
func (s *Service) newMessage(ctx context.Context, sessionID string, c Message) (store.QueuedMessage, error) {
	m := store.QueuedMessage{ID: "q" + ident.Random(8), Text: c.Text}
	for _, i := range c.Images {
		id := "i" + ident.Random(8)
		if err := s.Store.PutImage(ctx, sessionID, store.Image{ID: id, MimeType: i.MimeType, Data: i.Data}); err != nil {
			s.dropMessage(ctx, sessionID, m)
			return m, err
		}
		m.Images = append(m.Images, id)
	}
	for _, f := range c.Files {
		a := store.Attachment{ID: "f" + ident.Random(8), Name: f.Name, Size: len(f.Data), Data: f.Data}
		if err := s.Store.PutAttachment(ctx, sessionID, a); err != nil {
			s.dropMessage(ctx, sessionID, m)
			return m, err
		}
		a.Data = nil
		m.Files = append(m.Files, a)
	}
	return m, nil
}

// dropMessage forgets the images and files of a message that will not be sent.
func (s *Service) dropMessage(ctx context.Context, sessionID string, m store.QueuedMessage) {
	for _, id := range m.Images {
		_ = s.Store.DeleteImage(context.WithoutCancel(ctx), sessionID, id)
	}
	for _, f := range m.Files {
		_ = s.Store.DeleteAttachment(context.WithoutCancel(ctx), sessionID, f.ID)
	}
}

func (s *Service) publishQueue(sessionID string) {
	s.publish(sessionID, &store.SessionEvent{TS: time.Now().UTC().Format(time.RFC3339Nano), Kind: KindQueue, Payload: json.RawMessage(`{}`)})
}

func working(status string) bool {
	return status == store.SessionRunning || status == store.SessionWaiting
}

// Prompt sends a user message. If the agent is working, the message waits for
// its next step, or the end of the turn if it cannot take it mid-turn. A paused sandbox is resumed and an ended session is
// restarted first, resuming the conversation when the harness supports it.
func (s *Service) Prompt(ctx context.Context, actor *store.User, id, text string, images ...proto.Image) error {
	return s.SendMessage(ctx, actor, id, Message{Text: text, Images: images})
}

// SendMessage is Prompt for a message with files.
func (s *Service) SendMessage(ctx context.Context, actor *store.User, id string, c Message) error {
	_, err := s.prompt(ctx, actor, id, "", c, nil)
	return err
}

// prompt is Prompt. It also reports whether the session has the message now,
// in its thread or its queue, which may be so even after an error. from says
// what sends it: "" is a user. If still is
// set, nothing is sent once it returns false.
func (s *Service) prompt(ctx context.Context, actor *store.User, id, from string, c Message, still func() bool) (bool, error) {
	by := actor
	actor, err := s.inSession(ctx, actor, id)
	if err != nil {
		return false, err
	}
	_, x, err := s.ownSession(ctx, actor, id)
	if err != nil {
		return false, err
	}
	if c, err = checkMessage(c); err != nil {
		return false, err
	}
	if c.empty() {
		return false, invalid("empty prompt")
	}
	defer s.lockWorkspace(x.ID)()
	e, err := s.Store.GetSession(ctx, id)
	if err != nil {
		return false, err
	}
	if e.Moved != nil {
		return false, movedErr(e)
	}
	if still != nil && !still() {
		return false, nil
	}
	if len(e.Queue) >= maxQueue {
		return false, invalid("%d messages are waiting already; remove one or wait for the agent", maxQueue)
	}
	m, err := s.newMessage(ctx, id, c)
	if err != nil {
		return false, err
	}
	if m.From = from; from == "" && s.shared(ctx, e) {
		m.By = by.ID
	}
	if x, err = s.Store.GetSandboxByID(ctx, x.ID); err != nil {
		s.dropMessage(ctx, id, m)
		return false, err
	}
	// Making a sandbox can take minutes: the message waits in the queue.
	freed := x.Status == store.SandboxFreed
	if working(e.Status) || freed {
		if err := s.Store.Enqueue(ctx, id, m); err != nil {
			s.dropMessage(ctx, id, m)
			return false, err
		}
		if freed {
			if err := s.reopen(ctx, actor, x, e); err != nil {
				_, _ = s.Store.TakeQueued(context.WithoutCancel(ctx), id, m.ID)
				s.dropMessage(ctx, id, m)
				return false, err
			}
		} else {
			s.steer(ctx, id)
		}
		s.publishQueue(id)
		return true, nil
	}
	ready, err := s.sendNow(ctx, actor, x, e, m)
	if !ready {
		s.dropMessage(ctx, id, m) // the client still has it
	}
	return ready, err
}

// sendNow gets a session's agent ready and gives it a message. It reports
// whether the agent was ready. The caller holds the workspace lock.
func (s *Service) sendNow(ctx context.Context, owner *store.User, x *store.Sandbox, e *store.Session, m store.QueuedMessage) (bool, error) {
	e = s.avoidLimit(ctx, owner, x, e)
	if err := s.ensureRunning(ctx, owner, x); err != nil {
		return false, err
	}
	switch e.Status {
	case store.SessionEnded:
		s.setSessionStatus(ctx, e.ID, store.SessionStarting)
		if err := s.launch(ctx, owner, x, e); err != nil {
			return false, err
		}
	case store.SessionStarting:
		if err := s.waitStarted(ctx, e.ID, 90*time.Second); err != nil {
			return false, err
		}
	}
	return true, s.deliver(ctx, x, e, m)
}

// deliver sends a message to a ready agent. The caller holds the workspace
// lock.
func (s *Service) deliver(ctx context.Context, x *store.Sandbox, e *store.Session, m store.QueuedMessage) error {
	return s.send(ctx, x, e, m, true)
}

// send gives a ready agent a message. A message sent again after a failed
// turn is already in the thread: record is false then.
func (s *Service) send(ctx context.Context, x *store.Sandbox, e *store.Session, m store.QueuedMessage, record bool) error {
	req, err := s.agentPrompt(ctx, x, e.ID, m)
	if err != nil {
		return err
	}
	if record && e.Title == "" && !strings.HasPrefix(m.Text, "/") {
		title := m.Text
		if title == "" && len(m.Files) > 0 {
			title = m.Files[0].Name
		}
		_, _ = s.Store.SuggestSessionTitle(ctx, e.ID, titleFrom(title), store.TitlePrompt)
	}
	// The summary is made before the message is recorded, which the agent gets
	// anyway. A command goes as it is: the summary waits for a message.
	briefed := e.BriefAfter != nil && !strings.HasPrefix(m.Text, "/")
	if briefed {
		if b := s.brief(ctx, e); b != "" {
			req.Text = b + "\n\n" + req.Text
		}
	}
	// What the summary mentions may not be on this machine, or not any more.
	var earlier []store.Attachment
	if briefed {
		earlier = s.sentFiles(ctx, e)
	}
	// A conversation begins with its project and the memory, before all else.
	remind := false
	if !strings.HasPrefix(m.Text, "/") {
		if remind, _ = s.Store.MemoryDue(ctx, e.ID); remind {
			if b := s.memoryBlock(ctx, x, e); b != "" {
				req.Text = b + "\n\n" + req.Text
			}
			if b := s.projectBlock(ctx, e); b != "" {
				req.Text = b + "\n\n" + req.Text
			}
		}
	}
	if record {
		s.record(ctx, e.ID, proto.KindUserMessage, userMessage{Text: m.Text, From: m.From, By: m.By, Images: m.Images, Files: m.Files, Updates: m.Updates})
	}
	s.answered(ctx, e, m.From)
	// Before the agent says so: the next message has to wait already.
	s.setSessionStatus(ctx, e.ID, store.SessionRunning)
	err = s.addFiles(ctx, x, e, &req, m, earlier)
	if err == nil {
		err = s.agentDo(ctx, x, "POST", "/v1/sessions/"+e.AgentRef+"/prompt", req, nil)
	}
	if err == nil {
		if briefed {
			_ = s.Store.BriefSent(ctx, e.ID)
		}
		if remind {
			_ = s.Store.SetMemoryDue(ctx, e.ID, false)
		}
		return nil
	}
	ctx = context.WithoutCancel(ctx)
	s.forgetGiven(e.ID)
	status, msg := store.SessionIdle, err.Error()
	var ae *agentError
	if errors.As(err, &ae) {
		msg = ae.Msg
		switch {
		case ae.Code == http.StatusNotFound, ae.Code == http.StatusConflict && strings.Contains(ae.Msg, "ended"):
			status = store.SessionEnded
		case ae.Code == http.StatusConflict:
			status = store.SessionRunning
		}
		err = fmt.Errorf("%w: %s", store.ErrConflict, ae.Msg)
	}
	s.record(ctx, e.ID, proto.KindSystemNotice, proto.TextPayload{Text: "Message not sent: " + msg, Level: "warn"})
	s.setSessionStatus(ctx, e.ID, status)
	return err
}

// agentPrompt is a message as the agent gets it, without its files.
func (s *Service) agentPrompt(ctx context.Context, x *store.Sandbox, sessionID string, m store.QueuedMessage) (proto.PromptReq, error) {
	req := proto.PromptReq{Text: m.Text}
	if x.Folder != "" {
		req.Text = localGitRules(m.Text)
	}
	for _, id := range m.Images {
		i, err := s.Store.GetImage(ctx, sessionID, id)
		if err != nil {
			return req, err
		}
		req.Images = append(req.Images, proto.Image{MimeType: i.MimeType, Data: i.Data})
	}
	switch {
	case m.From == FromCoordinator:
		req.Text = "From the project's coordinator:\n" + req.Text
	case m.By != "" && !strings.HasPrefix(m.Text, "/"):
		req.Text = "From " + m.By + ":\n" + req.Text
	}
	return req, nil
}

// addFiles puts a message's files, and new ones of the project, on the
// session's machine and tells the agent in req.
func (s *Service) addFiles(ctx context.Context, x *store.Sandbox, e *store.Session, req *proto.PromptReq, m store.QueuedMessage, earlier []store.Attachment) error {
	note, err := s.giveFiles(ctx, x, e, m.Files, earlier)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(m.Text, "/") {
		if files := s.giveProjectFiles(ctx, x, e); files != "" {
			note = strings.TrimSpace(note + "\n\n" + files)
		}
	}
	req.Text = strings.TrimSpace(req.Text + "\n\n" + note)
	return nil
}

// turnEnded sends the next queued message. After a turn that was stopped or
// failed the queue waits for the user, except for a message they asked to
// send now. If nothing is sent, the session is marked as finished.
func (s *Service) turnEnded(sessionID string, stopped bool, failure *proto.TurnPayload) {
	failed := failure != nil
	ctx := context.Background()
	l := s.state()
	l.mu.Lock()
	next := l.sendNext[sessionID]
	delete(l.sendNext, sessionID)
	l.mu.Unlock()
	e, err := s.Store.GetSession(ctx, sessionID)
	if err != nil {
		return
	}
	defer s.lockWorkspace(e.SandboxID)()
	s.forgetSteered(sessionID)
	if e, err = s.Store.GetSession(ctx, sessionID); err != nil || e.Status != store.SessionIdle {
		return // a new message was faster, or it is paused
	}
	if failed && s.retryElsewhere(ctx, e, *failure) {
		return
	}
	if next != "" || !stopped && !failed {
		m, err := s.Store.TakeQueued(ctx, sessionID, next)
		if err == nil {
			s.publishQueue(sessionID)
			x, err := s.Store.GetSandboxByID(ctx, e.SandboxID)
			var owner *store.User
			if err == nil {
				owner, err = s.Store.GetUser(ctx, e.OwnerUserID)
			}
			if err == nil {
				_, err = s.sendNow(ctx, owner, x, e, m)
			}
			if err != nil {
				s.Log.Warn("send queued message", "session", sessionID, "err", err)
			}
			return
		}
		if !errors.Is(err, store.ErrNotFound) {
			s.Log.Warn("take queued message", "session", sessionID, "err", err)
		}
	}
	if !stopped {
		s.markUnread(ctx, sessionID)
	}
	s.projectTurnEnded(ctx, e, stopped, failed)
}

func (s *Service) markUnread(ctx context.Context, sessionID string) {
	_ = s.Store.SetSessionUnread(ctx, sessionID, true)
	s.publishQueue(sessionID) // clients load the session again
	s.alert(sessionID)
}

// SendQueued sends a waiting message now: it stops the current turn first.
func (s *Service) SendQueued(ctx context.Context, actor *store.User, id, messageID string) error {
	actor, err := s.inSession(ctx, actor, id)
	if err != nil {
		return err
	}
	_, x, err := s.ownSession(ctx, actor, id)
	if err != nil {
		return err
	}
	defer s.lockWorkspace(x.ID)()
	e, err := s.Store.GetSession(ctx, id)
	if err != nil {
		return err
	}
	if e.Moved != nil {
		return movedErr(e)
	}
	if working(e.Status) {
		found := false
		for _, m := range e.Queue {
			found = found || m.ID == messageID && !s.isSteered(id, m.ID)
		}
		if !found {
			return store.ErrNotFound
		}
		l := s.state()
		l.mu.Lock()
		l.sendNext[id] = messageID
		l.mu.Unlock()
		return s.agentDo(ctx, x, "POST", "/v1/sessions/"+e.AgentRef+"/cancel", nil, nil)
	}
	if x, err = s.Store.GetSandboxByID(ctx, x.ID); err != nil {
		return err
	}
	if x.Status == store.SandboxFreed { // it failed to open again before
		return s.reopen(ctx, actor, x, e)
	}
	m, err := s.Store.TakeQueued(ctx, id, messageID)
	if err != nil {
		return err
	}
	ready, err := s.sendNow(ctx, actor, x, e, m)
	if !ready {
		_ = s.Store.Enqueue(context.WithoutCancel(ctx), id, m) // back to its place
	}
	s.publishQueue(id)
	return err
}

// RemoveQueued removes a waiting message. It fails with ErrNotFound if the
// agent has the message already.
func (s *Service) RemoveQueued(ctx context.Context, actor *store.User, id, messageID string) error {
	if _, err := s.inSession(ctx, actor, id); err != nil {
		return err
	}
	if messageID == "" {
		return store.ErrNotFound
	}
	e, err := s.Store.GetSession(ctx, id)
	if err != nil {
		return err
	}
	// Not while it is being steered.
	defer s.lockWorkspace(e.SandboxID)()
	if s.isSteered(id, messageID) {
		return store.ErrNotFound
	}
	m, err := s.Store.TakeQueued(ctx, id, messageID)
	if err != nil {
		return err
	}
	s.dropMessage(ctx, id, m)
	s.publishQueue(id)
	// It may have been a command that held back the ones after it.
	s.steer(ctx, id)
	return nil
}

// SessionImage returns an image of one of the actor's sessions.
func (s *Service) SessionImage(ctx context.Context, actor *store.User, id, imageID string) (store.Image, error) {
	if _, err := s.inSession(ctx, actor, id); err != nil {
		return store.Image{}, err
	}
	return s.Store.GetImage(ctx, id, imageID)
}

// SessionAttachment returns a file of one of the actor's sessions.
func (s *Service) SessionAttachment(ctx context.Context, actor *store.User, id, fileID string) (*NewFile, error) {
	if _, err := s.inSession(ctx, actor, id); err != nil {
		return nil, err
	}
	a, err := s.Store.GetAttachment(ctx, id, fileID)
	if err != nil {
		return nil, err
	}
	return &NewFile{Name: a.Name, Data: a.Data}, nil
}

// RenameSession changes a session's title.
func (s *Service) RenameSession(ctx context.Context, actor *store.User, id, title string) error {
	if _, _, err := s.ownSession(ctx, actor, id); err != nil {
		return err
	}
	title = strings.Join(strings.Fields(title), " ")
	if title == "" || len([]rune(title)) > 200 {
		return invalid("a name needs 1 to 200 characters")
	}
	return s.Store.SetSessionTitle(ctx, id, title)
}

// SeeSession records that the user has seen how the session finished.
func (s *Service) SeeSession(ctx context.Context, actor *store.User, id string) error {
	owner, err := s.inSession(ctx, actor, id)
	if err != nil || owner.ID != actor.ID { // a member's look leaves the owner's mark
		return err
	}
	return s.Store.SetSessionUnread(ctx, id, false)
}
