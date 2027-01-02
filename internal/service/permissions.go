package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/sugetek/cot/internal/authz"
	"github.com/sugetek/cot/internal/harness"
	"github.com/sugetek/cot/internal/judge"
	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/store"
)

// Permission modes. Every session is in one of Cot's own modes, whatever its
// agent offers. The agent runs in the mode of its own that fits best
// (harness.Modes), and Cot answers for the user what it still asks:
//
//   - ask: nothing; the user answers.
//   - auto: an agent with an auto mode of its own checks its requests itself,
//     and what it still asks is for the user. For the others, a decision model
//     judges each request (package judge), and without one they have no auto
//     mode. Cot only ever allows: what the model is not sure about, and every
//     error, goes to the user.
//   - yolo: everything is allowed.
//
// Plans, and changes that outlive the session, always go to the user.

// AutoMode is who judges the requests of agents without an auto mode of their
// own. It is one choice for everyone, which admins make.
type AutoMode struct {
	Provider string `json:"provider"` // "" for nobody
	// Available says whether the provider can judge now: one is chosen, and its
	// key is there.
	Available bool `json:"available"`
	// Editable says whether the actor may change it. SetBy is the admin whose
	// key it uses, if that is another one.
	Editable bool   `json:"editable"`
	SetBy    string `json:"set_by,omitempty"`
	// Agents have their own auto mode, and need no provider.
	Agents    []string       `json:"agents"`
	Providers []AutoProvider `json:"providers"`
}

// AutoProvider is one to choose from.
type AutoProvider struct {
	judge.Provider
	CredentialName string `json:"credential_name"`
	KeyName        string `json:"key_name"`  // the secret that can hold its key instead
	Connected      bool   `json:"connected"` // the actor has its key
}

func (s *Service) judges() []judge.Provider {
	if s.Judges != nil {
		return s.Judges
	}
	return judge.Providers()
}

// judgeCredential is the harness whose API key p takes. It comes from all of
// them: a local cotd offers only the agents that run there.
func judgeCredential(p judge.Provider) harness.Harness { return harness.Builtin()[p.Credential] }

// judgeKey is the user's API key for p: the connected one, or else the secret
// named after its variable, which is where a local cotd has keys.
func (s *Service) judgeKey(ctx context.Context, userID string, p judge.Provider) string {
	if b, err := s.Runner.ReadVaultFile(ctx, userID, p.Credential, harness.TokenFile); err == nil {
		if key := strings.TrimSpace(string(b)); key != "" {
			return key
		}
	}
	env, _, _ := s.secretVars(ctx, userID, "")
	return strings.TrimSpace(env[judgeCredential(p).TokenEnv])
}

// autoJudge returns who judges requests, and the key for it: that of the admin
// who chose it, for everyone.
func (s *Service) autoJudge(ctx context.Context) (judge.Provider, string, bool) {
	id, by, err := s.Store.DecisionModel(ctx)
	if err != nil || id == "" {
		return judge.Provider{}, "", false
	}
	u, err := s.Store.GetUser(ctx, by)
	if err != nil || authz.Can(u, authz.DecisionModel, authz.Resource{}) != nil {
		return judge.Provider{}, "", false // no longer an admin
	}
	for _, p := range s.judges() {
		if p.ID == id {
			key := s.judgeKey(ctx, by, p)
			return p, key, key != ""
		}
	}
	return judge.Provider{}, "", false
}

// GetAutoMode returns who judges requests, and for admins what there is to
// choose from.
func (s *Service) GetAutoMode(ctx context.Context, actor *store.User) (*AutoMode, error) {
	if err := authz.Can(actor, authz.ReadShared, authz.Resource{}); err != nil {
		return nil, err
	}
	id, by, err := s.Store.DecisionModel(ctx)
	if err != nil {
		return nil, err
	}
	_, _, ok := s.autoJudge(ctx)
	m := &AutoMode{Provider: id, Available: ok, Agents: []string{}, Providers: []AutoProvider{}, Editable: authz.Can(actor, authz.DecisionModel, authz.Resource{}) == nil}
	for _, h := range s.Harnesses.List() {
		if h.HasAuto() {
			m.Agents = append(m.Agents, h.ID)
		}
	}
	for _, p := range s.judges() {
		h := judgeCredential(p)
		a := AutoProvider{Provider: p, CredentialName: h.DisplayName, KeyName: h.TokenEnv}
		if m.Editable {
			a.Connected = s.judgeKey(ctx, actor.ID, p) != ""
		}
		m.Providers = append(m.Providers, a)
	}
	if m.Editable && by != "" && by != actor.ID {
		m.SetBy = by
		if u, err := s.Store.GetUser(ctx, by); err == nil && u.DisplayName != "" {
			m.SetBy = u.DisplayName
		}
	}
	return m, nil
}

// SetAutoMode chooses who judges requests for everyone, with the actor's key;
// "" is nobody. Sessions that need one in Auto mode ask from then on.
func (s *Service) SetAutoMode(ctx context.Context, actor *store.User, provider string) (*AutoMode, error) {
	if err := authz.Can(actor, authz.DecisionModel, authz.Resource{}); err != nil {
		return nil, err
	}
	m, err := s.GetAutoMode(ctx, actor)
	if err != nil {
		return nil, err
	}
	known := provider == ""
	for _, p := range m.Providers {
		if p.ID == provider {
			if known = true; !p.Connected {
				return nil, invalid("%s needs a key. Add your %s first", p.Name, p.CredentialName)
			}
		}
	}
	if !known {
		return nil, invalid("there is no provider %q", provider)
	}
	if err := s.Store.SetDecisionModel(ctx, provider, actor.ID); err != nil {
		return nil, err
	}
	s.Audit.Record(ctx, actor.ID, "decision_model.set", "decision_model", provider, map[string]any{"provider": provider})
	return s.GetAutoMode(ctx, actor)
}

func (s *Service) autoOff(h harness.Harness) string {
	if s.Folders != nil { // the user's own computer
		return h.DisplayName + " needs a decision model for Auto mode. Choose one under Settings → Local sessions"
	}
	return h.DisplayName + " needs a decision model for Auto mode. An admin can choose one under Settings → Server"
}

// usableMode is the mode a session with agent h runs in when it
// should be in mode: ask takes the place of one that is not available.
func (s *Service) usableMode(ctx context.Context, h harness.Harness, mode string) string {
	mode = harness.Mode(mode)
	if mode == harness.ModePlan && len(h.Modes[mode]) == 0 {
		return harness.ModeAsk
	}
	if mode == harness.ModeAuto && !h.HasAuto() {
		if _, _, ok := s.autoJudge(ctx); !ok {
			return harness.ModeAsk
		}
	}
	return mode
}

// startMode settles the mode of a session whose agent is about to start and
// returns the agent's modes for it.
func (s *Service) startMode(ctx context.Context, e *store.Session, h harness.Harness) []string {
	mode := s.usableMode(ctx, h, e.ModeID)
	if mode != e.ModeID {
		if harness.Mode(e.ModeID) == harness.ModeAuto {
			s.record(ctx, e.ID, proto.KindSystemNotice, proto.TextPayload{Text: s.autoOff(h) + ". This session asks you instead.", Level: "warn"})
		}
		_ = s.Store.UpdateSession(ctx, e.ID, store.SessionUpdate{ModeID: &mode})
		e.ModeID = mode
	}
	return h.NativeModes(mode)
}

// modeReq asks for the first of ids that the agent of session e offers.
func modeReq(e *store.Session, ids []string) proto.ModeReq {
	var m struct {
		Available []struct {
			ID string `json:"id"`
		} `json:"availableModes"`
	}
	_ = json.Unmarshal(e.Modes, &m)
	req := proto.ModeReq{ModeIDs: ids}
	for _, id := range ids {
		for _, a := range m.Available {
			if a.ID == id {
				req.ModeID = id
				return req
			}
		}
	}
	if len(ids) > 0 {
		req.ModeID = ids[0]
	}
	return req
}

// SetMode switches the session's permission mode. For a paused session it
// applies when the agent restarts.
func (s *Service) SetMode(ctx context.Context, actor *store.User, id, mode string) error {
	e, x, err := s.ownSession(ctx, actor, id)
	if err != nil {
		return err
	}
	h, err := s.Harnesses.Get(e.HarnessID)
	if err != nil {
		return err
	}
	if harness.Mode(mode) != mode {
		return invalid("there is no mode %q", mode)
	}
	if s.usableMode(ctx, h, mode) != mode {
		if mode == harness.ModeAuto {
			return invalid("%s", s.autoOff(h))
		}
		return invalid("%s has no such mode", h.DisplayName)
	}
	if err := s.Store.UpdateSession(ctx, id, store.SessionUpdate{ModeID: &mode}); err != nil {
		return err
	}
	if e.Status == store.SessionEnded {
		return nil
	}
	if err := s.agentDo(ctx, x, "POST", "/v1/sessions/"+e.AgentRef+"/mode", modeReq(e, h.NativeModes(mode)), nil); err != nil {
		_ = s.Store.UpdateSession(context.WithoutCancel(ctx), id, store.SessionUpdate{ModeID: &e.ModeID})
		return choiceErr(err)
	}
	go s.reviewPending(id) // the new mode may answer what waits
	return nil
}

// agentMode handles that the agent changed its mode.
func (s *Service) agentMode(ctx context.Context, sessionID string, p proto.ModePayload) {
	e, err := s.Store.GetSession(ctx, sessionID)
	if err != nil || p.ModeID == "" {
		return
	}
	var m map[string]any
	if json.Unmarshal(e.Modes, &m) == nil && m != nil {
		m["currentModeId"] = p.ModeID
		b, _ := json.Marshal(m)
		_ = s.Store.UpdateSession(ctx, sessionID, store.SessionUpdate{Modes: b})
	}
	h, err := s.Harnesses.Get(e.HarnessID)
	if err != nil || p.Asked {
		return
	}
	// It did so itself, such as when the user approved its plan.
	mode := h.ModeOf(p.ModeID, harness.Mode(e.ModeID))
	if mode == e.ModeID {
		return
	}
	usable := s.usableMode(ctx, h, mode)
	_ = s.Store.UpdateSession(ctx, sessionID, store.SessionUpdate{ModeID: &usable})
	if usable == mode {
		return
	}
	s.record(ctx, sessionID, proto.KindSystemNotice, proto.TextPayload{Text: s.autoOff(h) + ". This session asks you instead.", Level: "warn"})
	if x, err := s.Store.GetSandboxByID(ctx, e.SandboxID); err == nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
			defer cancel()
			if err := s.agentDo(ctx, x, "POST", "/v1/sessions/"+e.AgentRef+"/mode", modeReq(e, h.NativeModes(usable)), nil); err != nil {
				s.Log.Warn("switch the agent's mode", "session", sessionID, "err", err)
			}
		}()
	}
}

// allowOnce is the answer that allows a request this one time, or "" if only
// a person can answer it: a plan, a question with several answers, or a change
// that outlives the session.
func allowOnce(p *proto.PermissionRequestedPayload) string {
	if p.Environment != nil || p.Project != nil || p.Automation != nil || p.Tool.Kind == "switch_mode" {
		return ""
	}
	var in struct {
		Plan any `json:"plan"`
	}
	if _ = json.Unmarshal(p.Tool.RawInput, &in); in.Plan != nil {
		return ""
	}
	id := ""
	for _, o := range p.Options {
		if o.Kind == "allow_once" {
			if id != "" {
				return ""
			}
			id = o.OptionID
		}
	}
	return id
}

// reviewer is the mode in which Cot answers a request of session e, or "" if
// the user does.
func (s *Service) reviewer(ctx context.Context, e *store.Session, p *proto.PermissionRequestedPayload) string {
	mode := harness.Mode(e.ModeID)
	if mode != harness.ModeAuto && mode != harness.ModeYolo || allowOnce(p) == "" {
		return ""
	}
	if mode == harness.ModeAuto {
		var m struct {
			Current string `json:"currentModeId"`
		}
		_ = json.Unmarshal(e.Modes, &m)
		if s.Harnesses[e.HarnessID].OwnAuto(m.Current) {
			return "" // it has checked, and wants a person
		}
		if _, _, ok := s.autoJudge(ctx); !ok {
			return ""
		}
	}
	return mode
}

// markReview says in a request of the agent whether Cot answers it, before
// anyone sees it.
func (s *Service) markReview(ctx context.Context, sessionID string, payload json.RawMessage) json.RawMessage {
	var p proto.PermissionRequestedPayload
	if json.Unmarshal(payload, &p) != nil {
		return payload
	}
	p.Review = ""
	if e, err := s.Store.GetSession(ctx, sessionID); err == nil {
		p.Review = s.reviewer(ctx, e, &p)
	}
	b, err := json.Marshal(p)
	if err != nil {
		return payload
	}
	return b
}

// pendingPermission is a request without an answer.
type pendingPermission struct {
	proto.PermissionRequestedPayload
	asked bool // the user sees it
}

// pendingPermissions lists those of the session's turn.
func (s *Service) pendingPermissions(ctx context.Context, sessionID string) []*pendingPermission {
	evs, err := s.Store.TurnPermissionEvents(ctx, sessionID)
	if err != nil {
		s.Log.Warn("list permission requests", "session", sessionID, "err", err)
		return nil
	}
	var out []*pendingPermission
	for _, ev := range evs {
		p := &pendingPermission{}
		if json.Unmarshal(ev.Payload, p) != nil {
			continue
		}
		switch ev.Kind {
		case proto.KindPermissionReq:
			p.asked = p.Review == ""
			out = append(out, p)
		default:
			for i, o := range out {
				if o.RequestID != p.RequestID {
					continue
				}
				if o.asked = true; ev.Kind == proto.KindPermissionRes {
					out = append(out[:i], out[i+1:]...)
				}
				break
			}
		}
	}
	return out
}

// reviewPending answers what waits, as far as the session's mode does: after
// the user switched it, and after a restart of cotd in the middle of a review.
func (s *Service) reviewPending(sessionID string) {
	ctx := context.Background()
	for _, p := range s.pendingPermissions(ctx, sessionID) {
		e, err := s.Store.GetSession(ctx, sessionID)
		if err != nil || !working(e.Status) {
			return
		}
		if mode := s.reviewer(ctx, e, &p.PermissionRequestedPayload); mode != "" {
			s.review(sessionID, p.PermissionRequestedPayload, mode)
		} else if !p.asked {
			s.askUser(ctx, sessionID, p.RequestID, "")
		}
	}
}

// review answers a request in mode, or leaves it to the user.
func (s *Service) review(sessionID string, p proto.PermissionRequestedPayload, mode string) {
	key := sessionID + "/" + p.RequestID
	if _, busy := s.reviewing.LoadOrStore(key, true); busy {
		return
	}
	defer s.reviewing.Delete(key)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	why := ""
	if mode == harness.ModeAuto {
		v := s.judge(ctx, sessionID, &p)
		if why = v.Why; !v.Allow {
			mode = ""
		}
	}
	e, err := s.Store.GetSession(ctx, sessionID)
	if err != nil {
		return
	}
	// The user may have switched to another mode meanwhile.
	switch now := harness.Mode(e.ModeID); {
	case now == harness.ModeYolo:
		mode = now
	case now != mode:
		mode = ""
	}
	if mode == "" {
		s.askUser(ctx, sessionID, p.RequestID, why)
		return
	}
	x, err := s.Store.GetSandboxByID(ctx, e.SandboxID)
	if err != nil {
		return
	}
	for try := time.Duration(0); try < 3; try++ {
		time.Sleep(try * time.Second)
		err = s.agentDo(ctx, x, "POST", "/v1/sessions/"+e.AgentRef+"/permission", proto.PermissionReq{RequestID: p.RequestID, OptionID: allowOnce(&p), By: mode}, nil)
		var ae *agentError
		if err == nil || errors.As(err, &ae) && ae.Code < http.StatusInternalServerError {
			return // answered, or no longer asked
		}
	}
	s.Log.Warn("answer a permission request", "session", sessionID, "err", err)
	s.askUser(context.WithoutCancel(ctx), sessionID, p.RequestID, "")
}

// askUser leaves a request to the user, if it still waits.
func (s *Service) askUser(ctx context.Context, sessionID, requestID, why string) {
	for _, p := range s.pendingPermissions(ctx, sessionID) {
		if p.RequestID == requestID {
			s.record(ctx, sessionID, proto.KindPermissionAsk, proto.PermissionEscalatedPayload{RequestID: requestID, Why: why})
			if !p.asked {
				s.setSessionStatus(ctx, sessionID, store.SessionWaiting)
				s.alert(sessionID)
			}
			return
		}
	}
}

const (
	judgeMessages = 20
	judgeMessage  = 4000 // characters of each
)

// judge asks the user's provider about a request.
func (s *Service) judge(ctx context.Context, sessionID string, p *proto.PermissionRequestedPayload) judge.Verdict {
	const noAnswer = "The automatic check did not answer."
	e, err := s.Store.GetSession(ctx, sessionID)
	if err != nil {
		return judge.Verdict{Why: noAnswer}
	}
	by, key, ok := s.autoJudge(ctx)
	if !ok {
		return judge.Verdict{}
	}
	r := judge.Request{Computer: e.Folder != "", Folder: e.Cwd, Messages: s.told(ctx, e), Kind: p.Tool.Kind, Title: p.Tool.Title, Input: withoutReasons(p.Tool.RawInput)}
	for _, c := range p.Tool.Content {
		switch {
		case c.Type == "diff":
			d := judge.Change{Path: c.Path, New: c.NewText}
			if c.OldText != nil {
				d.Old = *c.OldText
			}
			r.Changes = append(r.Changes, d)
		case c.Text != "":
			r.Text = append(r.Text, c.Text)
		}
	}
	for _, l := range p.Tool.Locations {
		var at struct {
			Path string `json:"path"`
		}
		if json.Unmarshal(l, &at) == nil && at.Path != "" {
			r.Paths = append(r.Paths, at.Path)
		}
	}
	if len(r.Input)+len(r.Changes)+len(r.Text) == 0 {
		return judge.Verdict{Why: "The agent does not say what it will do."}
	}
	environment := ""
	if x, err := s.Store.GetSandboxByID(ctx, e.SandboxID); err == nil {
		environment = x.EnvironmentID
	}
	env, _, _ := s.secretVars(ctx, e.OwnerUserID, environment)
	env["judge key"] = key
	v, err := judge.Judge(ctx, by, key, r, func(t string) string { return s.redact(env, t) })
	if err != nil {
		s.Log.Warn("judge a permission request", "session", sessionID, "provider", by.ID, "err", err)
		if errors.Is(err, judge.ErrRefused) {
			return judge.Verdict{Why: by.Name + " would not check this."}
		}
		return judge.Verdict{Why: noAnswer}
	}
	return v
}

// told is what the session was told lately, for the judge.
func (s *Service) told(ctx context.Context, e *store.Session) []judge.Message {
	evs, err := s.Store.LastSessionEvents(ctx, e.ID, proto.KindUserMessage, judgeMessages)
	if err != nil {
		return nil
	}
	var out []judge.Message
	for _, ev := range evs {
		var m userMessage
		if json.Unmarshal(ev.Payload, &m) != nil || strings.TrimSpace(m.Text) == "" {
			continue
		}
		from := judge.FromUser
		// Runs can quote strangers, such as a comment on GitHub.
		if m.From != "" || e.AutomationID != "" || strings.HasSuffix(m.Text, followNote) {
			from = judge.FromTask
		}
		out = append(out, judge.Message{From: from, Text: clip(m.Text, judgeMessage)})
	}
	return out
}

// withoutReasons leaves out of a tool's input what the agent says about it in
// its own words, which should not talk the judge into anything.
func withoutReasons(raw json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		if string(raw) == "null" {
			return nil
		}
		return raw
	}
	for _, k := range []string{"description", "reason", "justification"} {
		delete(m, k)
	}
	if len(m) == 0 {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return b
}
