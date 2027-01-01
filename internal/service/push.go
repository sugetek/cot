package service

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/sugetek/cot/internal/authz"
	"github.com/sugetek/cot/internal/store"
	"github.com/sugetek/cot/internal/webpush"
)

// Alerts reach a browser in which Cot is not open, such as the one of a phone
// in a pocket, through its maker's push service. One session has one alert:
// a newer one takes the place of the last.

// alertDelay lets a user who looks at the session see it there first: then
// there is no alert.
const alertDelay = 3 * time.Second

const pushLabel = "push-key"

// PushStatus is what a browser needs to take alerts.
type PushStatus struct {
	// Key is Cot's public key, or "" if this cotd sends no alerts.
	Key string `json:"key"`
}

// PushReq is a browser's subscription.
type PushReq struct {
	Endpoint  string `json:"endpoint"`
	P256DH    string `json:"p256dh"`
	Auth      string `json:"auth"`
	NeedsOnly bool   `json:"needs_only"` // only sessions that wait for the user
}

// GetPush returns the key that a browser takes alerts from. A local cotd
// sends none: its page runs as long as it does.
func (s *Service) GetPush(ctx context.Context, actor *store.User) (*PushStatus, error) {
	if err := authz.Can(actor, authz.AlertsManage, authz.Resource{Owner: actor.ID}); err != nil {
		return nil, err
	}
	if s.Folders != nil {
		return &PushStatus{}, nil
	}
	k, err := s.pushKey(ctx)
	if err != nil {
		return nil, err
	}
	pub, err := k.Public()
	return &PushStatus{Key: pub}, err
}

// SetPush sends the actor's alerts to a browser.
func (s *Service) SetPush(ctx context.Context, actor *store.User, req PushReq) error {
	if err := authz.Can(actor, authz.AlertsManage, authz.Resource{Owner: actor.ID}); err != nil {
		return err
	}
	if s.Folders != nil {
		return invalid("Cot on this computer shows its alerts itself")
	}
	to := webpush.Subscription{Endpoint: req.Endpoint, P256DH: req.P256DH, Auth: req.Auth}
	if err := to.Check(); err != nil {
		return invalid("%v", err)
	}
	isNew, err := s.Store.PutPushSubscription(ctx, &store.PushSubscription{Endpoint: req.Endpoint, UserID: actor.ID, P256DH: req.P256DH, Auth: req.Auth, NeedsOnly: req.NeedsOnly})
	if err == nil && isNew {
		s.Audit.Record(ctx, actor.ID, "alerts.on", "user", actor.ID, map[string]any{"service": to.Service()})
	}
	return err
}

// StopPush ends the alerts of one of the actor's browsers.
func (s *Service) StopPush(ctx context.Context, actor *store.User, endpoint string) error {
	if err := authz.Can(actor, authz.AlertsManage, authz.Resource{Owner: actor.ID}); err != nil {
		return err
	}
	was, err := s.Store.DeletePushSubscription(ctx, actor.ID, endpoint)
	if err == nil && was {
		s.Audit.Record(ctx, actor.ID, "alerts.off", "user", actor.ID, map[string]any{"service": webpush.Subscription{Endpoint: endpoint}.Service()})
	}
	return err
}

// pushKey returns the key that alerts are signed with, and makes one the
// first time.
func (s *Service) pushKey(ctx context.Context) (webpush.Key, error) {
	s.pushKeyMu.Lock()
	defer s.pushKeyMu.Unlock()
	sealed, err := s.Store.PushKey(ctx)
	if err == nil {
		v, err := s.Secrets.Open(pushLabel, sealed)
		if err == nil {
			return webpush.ParseKey(v)
		}
		// Sealed with a key that is lost: browsers subscribe again when Cot
		// is opened in them.
		s.Log.Warn("the key for alerts cannot be read; making a new one", "err", err)
	} else if !errors.Is(err, store.ErrNotFound) {
		return webpush.Key{}, err
	}
	k, err := webpush.NewKey()
	if err != nil {
		return webpush.Key{}, err
	}
	v, err := k.Private()
	if err != nil {
		return webpush.Key{}, err
	}
	if sealed, err = s.Secrets.Seal(pushLabel, v); err != nil {
		return webpush.Key{}, err
	}
	return k, s.Store.SetPushKey(ctx, sealed)
}

// pushed is what the page's service worker gets (apps/web/public/sw.js).
type pushed struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Tag   string `json:"tag"` // one alert per session
	Path  string `json:"path"`
	// Always: the browser wants to see something for every message.
	Always bool `json:"always,omitempty"`
}

// alert tells the owner's browsers that a session finished or waits for them,
// if that is still so in a moment.
func (s *Service) alert(sessionID string) {
	if s.Folders != nil {
		return
	}
	d := s.AlertDelay
	if d == 0 {
		d = alertDelay
	}
	time.AfterFunc(d, func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := s.sendAlert(ctx, sessionID); err != nil {
			s.Log.Warn("send alert", "session", sessionID, "err", err)
		}
	})
}

func (s *Service) sendAlert(ctx context.Context, sessionID string) error {
	e, err := s.Store.GetSession(ctx, sessionID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	needs := e.Status == store.SessionWaiting || e.Needs != ""
	if e.ProjectRole == store.RoleThread && !needs && e.Failure == "" {
		return nil // the project's conversation tells the user
	}
	if !needs && (!e.Unread || working(e.Status)) {
		return nil
	}
	u, err := s.Store.GetUser(ctx, e.OwnerUserID)
	if err != nil || u.Status != store.UserActive {
		return err
	}
	p := pushed{Title: e.Title, Body: "Finished", Tag: e.ID, Path: "/sessions/" + e.ID}
	if p.Title == "" {
		p.Title = "New session"
	}
	if e.Failure != "" {
		p.Body = "Failed"
	}
	if e.ProjectRole == store.RoleCoordinator {
		p.Path = "/projects/" + e.ProjectID
	}
	if e.Needs != "" {
		p.Body = "Asks: " + e.Needs
	} else if needs {
		p.Body = "Needs approval"
		if e.Step != "" {
			p.Body += ": " + e.Step
		}
	}
	m := webpush.Message{Topic: e.ID, Urgent: needs, TTL: 12 * time.Hour}
	// In a shared project, whoever wrote last wants to know too.
	if by := s.lastAuthor(ctx, e); by != "" && by != u.ID {
		if err := s.push(ctx, by, p, m); err != nil {
			return err
		}
	}
	return s.push(ctx, u.ID, p, m)
}

// push sends p to a user's browsers; those that want only what needs the user
// get it if it is urgent.
func (s *Service) push(ctx context.Context, userID string, p pushed, m webpush.Message) error {
	to, err := s.Store.ListPushSubscriptions(ctx, userID)
	if err != nil || len(to) == 0 {
		return err
	}
	k, err := s.pushKey(ctx)
	if err != nil {
		return err
	}
	for _, b := range to {
		if b.NeedsOnly && !m.Urgent {
			continue
		}
		sub := webpush.Subscription{Endpoint: b.Endpoint, P256DH: b.P256DH, Auth: b.Auth}
		p.Always = sub.Apple()
		if m.Body, err = json.Marshal(p); err != nil {
			return err
		}
		err = s.Push.Send(ctx, k, sub, m)
		if errors.Is(err, webpush.ErrGone) {
			_, _ = s.Store.DeletePushSubscription(ctx, userID, b.Endpoint)
		} else if err != nil {
			s.Log.Warn("send alert", "about", p.Tag, "service", sub.Service(), "err", err)
		}
	}
	return nil
}
