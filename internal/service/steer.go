package service

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/store"
)

// Steering gives a working agent the messages that wait, so that it reads them
// at its next step. A message stays in the queue until the agent's
// proto.KindMessageSteered event says where it goes in the thread: agents that
// cannot steer, and anything that goes wrong, leave it for the end of the turn.

// steerTimeout bounds how long a steer holds the workspace lock.
const steerTimeout = 45 * time.Second

// steerWaiting is steer for a caller that does not hold the workspace lock.
func (s *Service) steerWaiting(sessionID string) {
	ctx := context.Background()
	e, err := s.Store.GetSession(ctx, sessionID)
	if err != nil || len(e.Queue) == 0 {
		return
	}
	defer s.lockWorkspace(e.SandboxID)()
	s.steer(ctx, sessionID)
}

// steer gives the agent the queued messages it can take now, oldest first. The
// caller holds the workspace lock.
func (s *Service) steer(ctx context.Context, sessionID string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), steerTimeout)
	defer cancel()
	e, err := s.Store.GetSession(ctx, sessionID)
	// A summary or the memory that is still due goes with a new turn.
	if err != nil || e.Status != store.SessionRunning || e.Moved != nil || e.BriefAfter != nil || s.cannotSteer(sessionID) {
		return
	}
	if due, err := s.Store.MemoryDue(ctx, sessionID); err != nil || due {
		return
	}
	x, err := s.Store.GetSandboxByID(ctx, e.SandboxID)
	if err != nil {
		return
	}
	for _, m := range e.Queue {
		if s.isSteered(sessionID, m.ID) {
			continue
		}
		// A command starts a turn of its own, and what follows it waits too.
		if strings.HasPrefix(m.Text, "/") || !s.steerOne(ctx, x, e, m) {
			return
		}
	}
}

// steerOne reports whether the agent took the message.
func (s *Service) steerOne(ctx context.Context, x *store.Sandbox, e *store.Session, m store.QueuedMessage) bool {
	req, err := s.agentPrompt(ctx, x, e.ID, m)
	if err == nil {
		err = s.addFiles(ctx, x, e, &req, m, nil)
	}
	var res proto.SteerRes
	if err == nil {
		err = s.agentDo(ctx, x, "POST", "/v1/sessions/"+e.AgentRef+"/steer", proto.SteerReq{ID: m.ID, PromptReq: req}, &res)
		var ae *agentError
		if errors.As(err, &ae) && ae.Code == http.StatusNotFound {
			err, res.Outcome = nil, proto.SteerUnsupported // an older cot-agent
		}
	}
	if err == nil && res.Outcome == proto.SteerInjected {
		s.markSteered(e.ID, m.ID)
		s.publishQueue(e.ID)
		return true
	}
	s.forgetGiven(e.ID) // it did not hear of the project's files
	if err != nil {
		s.Log.Warn("steer queued message", "session", e.ID, "err", err)
	} else if res.Outcome == proto.SteerUnsupported {
		l := s.state()
		l.mu.Lock()
		l.noSteer[e.ID] = true
		l.mu.Unlock()
	}
	return false
}

// steered records a message that the agent took mid-turn.
func (s *Service) steered(ctx context.Context, sessionID, messageID string) {
	if messageID == "" {
		return // it would take the first one
	}
	m, err := s.Store.TakeQueued(ctx, sessionID, messageID)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			s.Log.Warn("take steered message", "session", sessionID, "err", err)
		}
		return
	}
	s.record(ctx, sessionID, proto.KindUserMessage, userMessage{Text: m.Text, From: m.From, By: m.By, Images: m.Images, Files: m.Files, Steered: true})
	if e, err := s.Store.GetSession(ctx, sessionID); err == nil {
		s.answered(ctx, e, m.From)
	}
	s.publishQueue(sessionID)
}

func (s *Service) markSteered(sessionID, messageID string) {
	l := s.state()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.steered[sessionID] == nil {
		l.steered[sessionID] = map[string]bool{}
	}
	l.steered[sessionID][messageID] = true
}

// isSteered reports whether the agent has a message that is still queued.
func (s *Service) isSteered(sessionID, messageID string) bool {
	l := s.state()
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.steered[sessionID][messageID]
}

// forgetSteered ends the wait for events of a turn that is over: what is still
// queued then is sent as usual.
func (s *Service) forgetSteered(sessionID string) {
	l := s.state()
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.steered, sessionID)
}

func (s *Service) cannotSteer(sessionID string) bool {
	l := s.state()
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.noSteer[sessionID]
}
