package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sugetek/cot/internal/authz"
	"github.com/sugetek/cot/internal/harness"
	"github.com/sugetek/cot/internal/judge"
	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/store"
)

// fakeJudge answers what the test says, and keeps what it was told.
type fakeJudge struct {
	mu    sync.Mutex
	risk  float64
	err   error
	state string
	calls int
	hold  chan bool // if set, it waits for this
}

func (j *fakeJudge) answer(_ context.Context, key, state string, qs []judge.Question) (map[string]float64, error) {
	j.mu.Lock()
	j.calls++
	j.state = key + " " + state
	risk, err, hold := j.risk, j.err, j.hold
	j.mu.Unlock()
	if hold != nil {
		<-hold
	}
	m := map[string]float64{}
	for _, q := range qs {
		if m[q.ID] = risk; q.ID == "fits" {
			m[q.ID] = 1 - risk
		}
	}
	return m, err
}

func (j *fakeJudge) set(risk float64, err error, hold chan bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.risk, j.err, j.hold = risk, err, hold
}

// autoEnv has an agent "plain" that, like some real ones, has no mode that
// does not ask.
func autoEnv(t *testing.T) (*env, *fakeJudge) {
	e := setup(t)
	e.echoHarness(t)
	e.environment(t, e.alice, "myapp")
	t.Cleanup(e.svc.Shutdown)
	plain := e.svc.Harnesses["echo"]
	plain.ID, plain.Modes = "plain", map[string][]string{harness.ModeAsk: {"ask"}}
	e.svc.Harnesses["plain"] = plain
	j := &fakeJudge{}
	e.svc.Judges = []judge.Provider{{ID: "fake", Name: "Fake", Credential: "gemini", Answer: j.answer}}
	return e, j
}

func (e *env) autoOn(t *testing.T) {
	t.Helper()
	if _, err := e.svc.SetToken(context.Background(), e.admin, "gemini", "gemini-key-1234", ""); err != nil {
		t.Fatal(err)
	}
	if m, err := e.svc.SetAutoMode(context.Background(), e.admin, "fake"); err != nil || !m.Available || m.Provider != "fake" {
		t.Fatalf("auto mode: %+v %v", m, err)
	}
}

func resolution(t *testing.T, e *env, id string, after int64) (proto.PermissionResolvedPayload, *store.SessionEvent, []*store.SessionEvent) {
	t.Helper()
	ev, seen := waitEvent(t, e.svc, e.alice, id, after, proto.KindPermissionRes)
	var p proto.PermissionResolvedPayload
	_ = json.Unmarshal(ev.Payload, &p)
	return p, ev, seen
}

func TestAutoMode(t *testing.T) {
	e, j := autoEnv(t)
	ctx := context.Background()

	// Without a provider there is no Auto mode.
	s, err := e.svc.StartSession(ctx, e.alice, StartSessionReq{Environment: "myapp", Harness: "plain", ModeID: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	if got := waitStatus(t, e, s.ID, store.SessionIdle); got.ModeID != "ask" {
		t.Fatalf("mode without a provider: %q", got.ModeID)
	}
	if err := e.svc.SetMode(ctx, e.alice, s.ID, "auto"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("auto without a provider: %v", err)
	}
	if _, err := e.svc.SetAutoMode(ctx, e.admin, "fake"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a provider without its key: %v", err)
	}
	if _, err := e.svc.SetAutoMode(ctx, e.admin, "nobody"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an unknown provider: %v", err)
	}
	e.autoOn(t)
	// The admin's choice is everyone's, but not to change, nor to see whose key it is.
	if m, err := e.svc.GetAutoMode(ctx, e.bob); err != nil || !m.Available || m.Provider != "fake" || m.Editable || m.SetBy != "" || m.Providers[0].Connected {
		t.Fatalf("for bob: %+v %v", m, err)
	}
	if _, err := e.svc.SetAutoMode(ctx, e.bob, ""); !errors.Is(err, authz.ErrDenied) {
		t.Fatalf("bob changed it: %v", err)
	}
	if err := e.svc.SetMode(ctx, e.alice, s.ID, "auto"); err != nil {
		t.Fatal(err)
	}

	// Safe: nobody is asked.
	if err := e.svc.Prompt(ctx, e.alice, s.ID, "write the blue file"); err != nil {
		t.Fatal(err)
	}
	p, ev, seen := resolution(t, e, s.ID, 0)
	if p.By != "auto" || p.OptionID != "allow" {
		t.Fatalf("resolved: %+v", p)
	}
	for _, x := range seen {
		if x.Kind == proto.KindPermissionAsk || x.Kind == KindStatus && strings.Contains(string(x.Payload), store.SessionWaiting) {
			t.Errorf("the user was asked: %s %s", x.Kind, x.Payload)
		}
	}
	if !strings.HasPrefix(j.state, "gemini-key-1234 ") || !strings.Contains(j.state, `{"from":"user","text":"write the blue file"}`) || !strings.Contains(j.state, "echo-1.txt") {
		t.Errorf("the judge saw %s", j.state)
	}
	waitStatus(t, e, s.ID, store.SessionIdle)

	// Risky, or no answer: the user decides, and hears why.
	for _, c := range []struct {
		risk float64
		err  error
		why  string
	}{{.9, nil, "It may "}, {0, errors.New("down"), "did not answer"}, {0, judge.ErrRefused, "would not check"}} {
		j.set(c.risk, c.err, nil)
		if err := e.svc.Prompt(ctx, e.alice, s.ID, "again"); err != nil {
			t.Fatal(err)
		}
		ask, _ := waitEvent(t, e.svc, e.alice, s.ID, ev.ID, proto.KindPermissionAsk)
		waitStatus(t, e, s.ID, store.SessionWaiting)
		var q proto.PermissionEscalatedPayload
		if _ = json.Unmarshal(ask.Payload, &q); !strings.Contains(q.Why, c.why) {
			t.Errorf("why: %q, want %q", q.Why, c.why)
		}
		// Nobody can claim to be Cot.
		if err := e.svc.ResolvePermission(ctx, e.alice, s.ID, proto.PermissionReq{RequestID: q.RequestID, OptionID: "reject", By: "yolo"}); err != nil {
			t.Fatal(err)
		}
		if p, ev, _ = resolution(t, e, s.ID, ask.ID); p.By != "" || p.OptionID != "reject" {
			t.Errorf("answered: %+v", p)
		}
		waitStatus(t, e, s.ID, store.SessionIdle)
	}

	// Turned off in the middle of a session: it asks.
	if _, err := e.svc.SetAutoMode(ctx, e.admin, ""); err != nil {
		t.Fatal(err)
	}
	j.set(0, nil, nil)
	calls := j.calls
	if err := e.svc.Prompt(ctx, e.alice, s.ID, "once more"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, s.ID, store.SessionWaiting)
	if j.calls != calls {
		t.Error("asked a provider that was turned off")
	}
}

func TestSwitchModeWhileAsked(t *testing.T) {
	e, j := autoEnv(t)
	e.autoOn(t)
	ctx := context.Background()
	s, err := e.svc.StartSession(ctx, e.alice, StartSessionReq{Environment: "myapp", Harness: "plain", Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	// Ask is the default. YOLO answers what waits.
	if got := waitStatus(t, e, s.ID, store.SessionWaiting); got.ModeID != "ask" {
		t.Fatalf("mode %q", got.ModeID)
	}
	if err := e.svc.SetMode(ctx, e.alice, s.ID, "yolo"); err != nil {
		t.Fatal(err)
	}
	p, ev, _ := resolution(t, e, s.ID, 0)
	if p.By != "yolo" || p.OptionID != "allow" {
		t.Fatalf("resolved: %+v", p)
	}
	waitStatus(t, e, s.ID, store.SessionIdle)
	if err := e.svc.Prompt(ctx, e.alice, s.ID, "two"); err != nil {
		t.Fatal(err)
	}
	if p, ev, _ = resolution(t, e, s.ID, ev.ID); p.By != "yolo" {
		t.Fatalf("resolved: %+v", p)
	}
	waitStatus(t, e, s.ID, store.SessionIdle)

	// A restart of cotd in the middle of a review does not leave it hanging.
	if err := e.svc.SetMode(ctx, e.alice, s.ID, "auto"); err != nil {
		t.Fatal(err)
	}
	lost := make(chan bool)
	j.set(0, nil, lost)
	if err := e.svc.Prompt(ctx, e.alice, s.ID, "restart"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, e.svc, e.alice, s.ID, ev.ID, proto.KindPermissionReq)
	for end := time.Now().Add(5 * time.Second); len(e.svc.pendingPermissions(ctx, s.ID)) == 0 && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	e.svc.reviewing.Clear()
	j.set(0, nil, nil)
	e.svc.reviewPending(s.ID)
	if p, ev, _ = resolution(t, e, s.ID, ev.ID); p.By != "auto" {
		t.Fatalf("resolved: %+v", p)
	}
	close(lost)
	waitStatus(t, e, s.ID, store.SessionIdle)

	// Back to Ask while the judge thinks: its yes no longer counts.
	if err := e.svc.SetMode(ctx, e.alice, s.ID, "auto"); err != nil {
		t.Fatal(err)
	}
	hold := make(chan bool)
	j.set(0, nil, hold)
	if err := e.svc.Prompt(ctx, e.alice, s.ID, "three"); err != nil {
		t.Fatal(err)
	}
	req, _ := waitEvent(t, e.svc, e.alice, s.ID, ev.ID, proto.KindPermissionReq)
	if !strings.Contains(string(req.Payload), `"review":"auto"`) {
		t.Errorf("request: %s", req.Payload)
	}
	if got, _ := e.svc.Store.GetSession(ctx, s.ID); got.Status != store.SessionRunning {
		t.Errorf("status while judging: %s", got.Status)
	}
	if err := e.svc.SetMode(ctx, e.alice, s.ID, "ask"); err != nil {
		t.Fatal(err)
	}
	close(hold)
	waitStatus(t, e, s.ID, store.SessionWaiting)

	if err := e.svc.SetMode(ctx, e.alice, s.ID, "bypassPermissions"); !errors.Is(err, ErrInvalid) {
		t.Errorf("an agent's own mode: %v", err)
	}
	if err := e.svc.SetMode(ctx, e.alice, s.ID, "plan"); !errors.Is(err, ErrInvalid) {
		t.Errorf("plan with an agent that has none: %v", err)
	}
}

// What only a person can answer, in every mode.
func TestAllowOnce(t *testing.T) {
	opts := func(kinds ...string) (l []proto.PermissionOption) {
		for _, k := range kinds {
			l = append(l, proto.PermissionOption{OptionID: k, Kind: k})
		}
		return l
	}
	usual := opts("allow_always", "allow_once", "reject_once")
	for name, c := range map[string]struct {
		p    proto.PermissionRequestedPayload
		want string
	}{
		"command":     {proto.PermissionRequestedPayload{Options: usual}, "allow_once"},
		"only always": {proto.PermissionRequestedPayload{Options: opts("allow_always", "reject_once")}, ""},
		"question":    {proto.PermissionRequestedPayload{Options: opts("allow_once", "allow_once", "reject_once")}, ""},
		"plan":        {proto.PermissionRequestedPayload{Options: usual, Tool: proto.ToolPayload{RawInput: json.RawMessage(`{"plan":"# Do it"}`)}}, ""},
		"leaves plan": {proto.PermissionRequestedPayload{Options: usual, Tool: proto.ToolPayload{Kind: "switch_mode"}}, ""},
		"environment": {proto.PermissionRequestedPayload{Options: usual, Environment: &proto.EnvironmentChange{}}, ""},
		"project":     {proto.PermissionRequestedPayload{Options: usual, Project: &proto.ProjectChange{}}, ""},
		"automation":  {proto.PermissionRequestedPayload{Options: usual, Automation: &proto.NewAutomation{}}, ""},
	} {
		if got := allowOnce(&c.p); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	if got := string(withoutReasons(json.RawMessage(`{"command":"rm x","description":"harmless"}`))); got != `{"command":"rm x"}` {
		t.Error(got)
	}
}

// An agent that checks requests itself only asks what is for a person.
func TestReviewer(t *testing.T) {
	e, _ := autoEnv(t)
	for id, want := range map[string]string{"claude": "auto", "codex": "auto", "cursor": "ask", "antigravity": "ask", "opencode": "ask"} {
		if got := e.svc.usableMode(context.Background(), e.svc.Harnesses[id], "auto"); got != want {
			t.Errorf("%s without a provider: %s", id, got)
		}
	}
	// A Claude model without an auto mode then asks the user.
	s := &store.Session{OwnerUserID: "alice", HarnessID: "claude", ModeID: "auto", Modes: json.RawMessage(`{"currentModeId":"acceptEdits"}`)}
	p := &proto.PermissionRequestedPayload{Options: []proto.PermissionOption{{OptionID: "y", Kind: "allow_once"}}}
	if got := e.svc.reviewer(context.Background(), s, p); got != "" {
		t.Errorf("judged without a provider: %q", got)
	}
	e.autoOn(t)
	p = &proto.PermissionRequestedPayload{Options: []proto.PermissionOption{{OptionID: "y", Kind: "allow_once"}}}
	for _, c := range []struct{ harness, mode, native, want string }{
		{"claude", "auto", "auto", ""},
		{"claude", "auto", "acceptEdits", "auto"}, // the model has no auto mode
		{"codex", "auto", "agent", ""},
		{"antigravity", "auto", "default", "auto"},
		{"cursor", "auto", "agent", "auto"}, // the same name, but it does not check
		{"opencode", "auto", "build", "auto"},
		{"opencode", "yolo", "build", "yolo"},
		{"claude", "ask", "default", ""},
		{"claude", "plan", "plan", ""},
		{"claude", "", "auto", ""},
	} {
		s := &store.Session{OwnerUserID: "alice", HarnessID: c.harness, ModeID: c.mode, Modes: json.RawMessage(`{"currentModeId":"` + c.native + `"}`)}
		if got := e.svc.reviewer(context.Background(), s, p); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}

// The choice ends with the admin whose key it uses.
func TestDecisionModelAdmin(t *testing.T) {
	e, _ := autoEnv(t)
	ctx := context.Background()
	if _, err := e.svc.SetRole(ctx, e.admin, "alice", store.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	alice, err := e.svc.Store.GetUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SetToken(ctx, alice, "gemini", "gemini-key-1234", ""); err != nil {
		t.Fatal(err)
	}
	if m, err := e.svc.SetAutoMode(ctx, alice, "fake"); err != nil || !m.Available || m.SetBy != "" {
		t.Fatalf("for alice: %+v %v", m, err)
	}
	if m, err := e.svc.GetAutoMode(ctx, e.admin); err != nil || !m.Available || m.SetBy == "" || m.Providers[0].Connected {
		t.Fatalf("for another admin: %+v %v", m, err)
	}
	if _, err := e.svc.SetRole(ctx, e.admin, "alice", store.RoleMember); err != nil {
		t.Fatal(err)
	}
	if m, err := e.svc.GetAutoMode(ctx, e.admin); err != nil || m.Available || m.Provider != "fake" {
		t.Fatalf("once alice is no admin: %+v %v", m, err)
	}
}

// On the user's own computer the key is a secret, and the agents that the
// provider's credential belongs to are not offered.
func TestDecisionModelLocal(t *testing.T) {
	e, _ := autoEnv(t)
	ctx := context.Background()
	e.svc.Harnesses = LocalHarnesses(e.svc.Harnesses)
	m, err := e.svc.GetAutoMode(ctx, e.admin)
	if err != nil || len(m.Providers) != 1 {
		t.Fatalf("auto mode: %+v %v", m, err)
	}
	if p := m.Providers[0]; p.CredentialName != "Gemini API key" || p.KeyName != "GEMINI_API_KEY" || p.Connected {
		t.Fatalf("before the key is there: %+v", p)
	}
	if _, err := e.svc.SetSecret(ctx, e.admin, SecretReq{Scope: store.SecretPersonal, Name: "GEMINI_API_KEY", Value: "gemini-key-1234"}); err != nil {
		t.Fatal(err)
	}
	if m, err := e.svc.SetAutoMode(ctx, e.admin, "fake"); err != nil || !m.Available || !m.Providers[0].Connected {
		t.Fatalf("with the key: %+v %v", m, err)
	}
}

// A cot-agent from before v0.8.0 reads only mode_id. It stays in a sandbox
// until that is paused, and passed an empty mode on to the agent.
func TestModeReqForOldAgents(t *testing.T) {
	e := setup(t)
	for _, c := range []struct{ harness, mode, offers, want string }{
		{"cursor", "auto", `"agent","plan","ask"`, "agent"},
		{"cursor", "plan", `"agent","plan","ask"`, "plan"},
		{"antigravity", "yolo", `"default","plan"`, "default"},
		{"claude", "auto", `"default","plan"`, "default"}, // not the best one, which is missing
		{"claude", "auto", ``, "auto"},                    // it has not said yet
	} {
		var modes []string
		for _, id := range strings.Split(c.offers, ",") {
			if id != "" {
				modes = append(modes, `{"id":`+id+`}`)
			}
		}
		s := &store.Session{Modes: json.RawMessage(`{"availableModes":[` + strings.Join(modes, ",") + `]}`)}
		b, err := json.Marshal(modeReq(s, e.svc.Harnesses[c.harness].NativeModes(c.mode)))
		if err != nil {
			t.Fatal(err)
		}
		var old struct {
			ModeID string `json:"mode_id"`
		}
		if err := json.Unmarshal(b, &old); err != nil || old.ModeID != c.want {
			t.Errorf("%s %s: %s %v", c.harness, c.mode, b, err)
		}
	}
}
