package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tuanna-hsp/cot/internal/proto"
	"github.com/tuanna-hsp/cot/internal/store"
)

func mac(secret, msg string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(msg))
	return hex.EncodeToString(m.Sum(nil))
}

// waitRun waits for an automation's run count to reach n and returns the
// newest.
func waitRun(t *testing.T, e *env, id string, n int) *store.AutomationRun {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if runs, _ := e.svc.Store.ListAutomationRuns(context.Background(), id, 50); len(runs) >= n {
			return runs[0]
		}
	}
	t.Fatalf("no run %d", n)
	return nil
}

// firstMessage returns the text of a session's first message, queued or
// sent.
func firstMessage(t *testing.T, e *env, sessionID string) string {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if s, err := e.svc.Store.GetSession(context.Background(), sessionID); err == nil && len(s.Queue) > 0 {
			return s.Queue[0].Text
		}
		all, _ := e.svc.Store.ListSessionEvents(context.Background(), sessionID, 0, 0)
		for _, ev := range all {
			if ev.Kind == proto.KindUserMessage {
				return string(ev.Payload)
			}
		}
	}
	t.Fatal("no first message")
	return ""
}

func TestGitHubTrigger(t *testing.T) {
	e, _ := workEnv(t)
	ctx := context.Background()
	e.svc.HooksURL = func() string { return "https://cot.example.ts.net:8443/" }
	req := AutomationReq{Name: "Answer", Trigger: TriggerGitHub, Enabled: true,
		GitHub: &GitHubTrigger{Events: []string{"issue_comment.created", "push"}, Phrase: "@cot", Branch: "main"},
		// A path in the environment, so that the run needs no GitHub login.
		Spec: AutomationSpec{Environment: "myapp", Harness: "echo", ModeID: "yolo", Prompt: "Answer the comment", Repos: []RepoPick{{Path: "/home/dev/app"}}}}
	for what, mod := range map[string]func(r *AutomationReq){
		"no events":   func(r *AutomationReq) { r.GitHub = &GitHubTrigger{} },
		"no such one": func(r *AutomationReq) { r.GitHub = &GitHubTrigger{Events: []string{"star.created"}} },
		"bad repo":    func(r *AutomationReq) { r.GitHub = &GitHubTrigger{Events: []string{"push"}, Repo: "a/b/c"} },
		"no trigger":  func(r *AutomationReq) { r.Trigger = "email" },
	} {
		r := req
		mod(&r)
		if _, err := e.svc.CreateAutomation(ctx, e.alice, r); err == nil {
			t.Errorf("%s: created", what)
		}
	}
	a, err := e.svc.CreateAutomation(ctx, e.alice, req)
	if err != nil {
		t.Fatal(err)
	}
	if a.Hook == nil || !a.Hook.HasSecret || a.NextRunAt != "" || a.Schedule != "" ||
		!strings.HasPrefix(a.Hook.URL, "https://cot.example.ts.net:8443/hooks/h") {
		t.Fatalf("%+v %+v", a.Automation, a.Hook)
	}
	if _, err := e.svc.GetHookSecret(ctx, e.bob, a.ID, false); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob read the secret: %v", err)
	}
	sec, err := e.svc.GetHookSecret(ctx, e.alice, a.ID, false)
	if err != nil || len(sec.Secret) < 20 {
		t.Fatalf("%+v %v", sec, err)
	}
	hookID := strings.TrimPrefix(a.Hook.URL, "https://cot.example.ts.net:8443/hooks/")
	// Saving again keeps the URL and the secret.
	if b, _ := e.svc.UpdateAutomation(ctx, e.alice, a.ID, req); b.Hook.URL != a.Hook.URL {
		t.Fatal("saving changed the URL")
	}
	if s2, _ := e.svc.GetHookSecret(ctx, e.alice, a.ID, false); s2.Secret != sec.Secret {
		t.Fatal("saving changed the secret")
	}

	n := 0
	send := func(secret, event, delivery string, payload any) HookReply {
		b, _ := json.Marshal(payload)
		h := http.Header{}
		h.Set("X-GitHub-Event", event)
		h.Set("X-GitHub-Delivery", delivery)
		h.Set("X-Hub-Signature-256", "sha256="+mac(secret, string(b)))
		return e.svc.Hook(ctx, hookID, h, b)
	}
	comment := func(assoc, body string) map[string]any {
		return map[string]any{"action": "created", "repository": map[string]any{"full_name": "alice/app"},
			"sender":  map[string]any{"login": "carol", "type": "User"},
			"issue":   map[string]any{"number": 7, "title": "Crash on start", "pull_request": map[string]any{}},
			"comment": map[string]any{"body": body, "html_url": "https://github.com/alice/app/pull/7#c1", "author_association": assoc, "user": map[string]any{"login": "carol"}}}
	}
	if r := e.svc.Hook(ctx, "hnope", http.Header{}, nil); r.Status != http.StatusNotFound {
		t.Fatalf("unknown hook: %+v", r)
	}
	if r := send("wrong", "issue_comment", "d0", comment("OWNER", "@cot why?")); r.Status != http.StatusUnauthorized {
		t.Fatalf("bad signature: %+v", r)
	}
	if r := send(sec.Secret, "ping", "d1", map[string]any{}); r.Status != http.StatusOK {
		t.Fatalf("ping: %+v", r)
	}
	for what, p := range map[string]map[string]any{
		"stranger":  comment("NONE", "@cot do it"),
		"no phrase": comment("MEMBER", "looks good"),
		"bot": func() map[string]any {
			c := comment("MEMBER", "@cot")
			c["sender"] = map[string]any{"type": "Bot"}
			return c
		}(),
		"other kind": {"action": "edited"},
	} {
		if r := send(sec.Secret, "issue_comment", "d-"+what, p); r.Status != http.StatusAccepted || !strings.Contains(r.Body.(map[string]string)["message"], "ignored") {
			t.Errorf("%s: %+v", what, r)
		}
	}
	if runs, _ := e.svc.Store.ListAutomationRuns(ctx, a.ID, 10); len(runs) != 0 {
		t.Fatalf("ignored events ran: %+v", runs)
	}

	if r := send(sec.Secret, "issue_comment", "d2", comment("COLLABORATOR", "@cot please fix this")); r.Status != http.StatusAccepted {
		t.Fatalf("comment: %+v", r)
	}
	n++
	run := waitRun(t, e, a.ID, n)
	if run.Trigger != TriggerGitHub || run.SessionID == "" || run.Detail != "Comment on #7 by carol" {
		t.Fatalf("run %+v", run)
	}
	msg := firstMessage(t, e, run.SessionID)
	for _, want := range []string{"Answer the comment", "Repository: alice/app", "@cot please fix this", "Comment on pull request: #7 Crash on start"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the first message lacks %q: %s", want, msg)
		}
	}
	// GitHub retries a delivery it thinks failed.
	if r := send(sec.Secret, "issue_comment", "d2", comment("COLLABORATOR", "@cot please fix this")); r.Status != http.StatusOK {
		t.Fatalf("retry: %+v", r)
	}
	time.Sleep(50 * time.Millisecond)
	if runs, _ := e.svc.Store.ListAutomationRuns(ctx, a.ID, 10); len(runs) != n {
		t.Fatalf("the retry ran again: %d runs", len(runs))
	}

	// A new secret: the old one no longer works.
	rot, err := e.svc.GetHookSecret(ctx, e.alice, a.ID, true)
	if err != nil || rot.Secret == sec.Secret {
		t.Fatal(err)
	}
	if r := send(sec.Secret, "ping", "d3", map[string]any{}); r.Status != http.StatusUnauthorized {
		t.Fatalf("old secret: %+v", r)
	}

	// Paused: nothing starts.
	req.Enabled = false
	if _, err := e.svc.UpdateAutomation(ctx, e.alice, a.ID, req); err != nil {
		t.Fatal(err)
	}
	if r := send(rot.Secret, "push", "d4", map[string]any{"ref": "refs/heads/main", "repository": map[string]any{"full_name": "alice/app"}, "sender": map[string]any{"login": "alice"}}); !strings.Contains(r.Body.(map[string]string)["message"], "paused") {
		t.Fatalf("paused: %+v", r)
	}

	// Back to a schedule: the hook is gone.
	req.Trigger, req.Schedule, req.Timezone = TriggerSchedule, "0 3 * * *", "UTC"
	if s, err := e.svc.UpdateAutomation(ctx, e.alice, a.ID, req); err != nil || s.Hook != nil {
		t.Fatalf("%+v %v", s, err)
	}
	if r := send(rot.Secret, "ping", "d5", map[string]any{}); r.Status != http.StatusNotFound {
		t.Fatalf("hook after schedule: %+v", r)
	}
}

func TestMatchGitHub(t *testing.T) {
	repo := map[string]any{"full_name": "alice/app"}
	user := map[string]any{"login": "carol", "type": "User"}
	pr := map[string]any{"number": 3, "title": "Fix", "body": "Please review", "author_association": "MEMBER", "user": user,
		"head": map[string]any{"ref": "fix-1", "repo": repo}, "base": map[string]any{"ref": "main"}}
	for _, c := range []struct {
		name, kind string
		trig       GitHubTrigger
		payload    map[string]any
		detail     string // empty: ignored
		branch     string
	}{
		{"pr opened", "pull_request", GitHubTrigger{Events: []string{"pull_request.opened"}},
			map[string]any{"action": "opened", "repository": repo, "sender": user, "pull_request": pr}, "Pull request #3 opened by carol", "fix-1"},
		{"pr from fork", "pull_request", GitHubTrigger{Events: []string{"pull_request.opened"}},
			map[string]any{"action": "opened", "repository": repo, "sender": user, "pull_request": func() map[string]any {
				x := map[string]any{}
				for k, v := range pr {
					x[k] = v
				}
				x["head"] = map[string]any{"ref": "main", "repo": map[string]any{"full_name": "mallory/app"}}
				return x
			}()}, "Pull request #3 opened by carol", ""},
		{"other repo", "pull_request", GitHubTrigger{Events: []string{"pull_request.opened"}, Repo: "alice/web"},
			map[string]any{"action": "opened", "repository": repo, "sender": user, "pull_request": pr}, "", ""},
		{"label", "issues", GitHubTrigger{Events: []string{"issues.labeled"}, Label: "cot"},
			map[string]any{"action": "labeled", "repository": repo, "sender": user, "label": map[string]any{"name": "Cot"}, "issue": map[string]any{"number": 9, "user": user}}, "Issue #9 labeled Cot by carol", ""},
		{"other label", "issues", GitHubTrigger{Events: []string{"issues.labeled"}, Label: "cot"},
			map[string]any{"action": "labeled", "repository": repo, "sender": user, "label": map[string]any{"name": "bug"}, "issue": map[string]any{"number": 9}}, "", ""},
		{"push", "push", GitHubTrigger{Events: []string{"push"}, Branch: "main"},
			map[string]any{"ref": "refs/heads/main", "repository": repo, "sender": user}, "Push to main by carol", "main"},
		{"push elsewhere", "push", GitHubTrigger{Events: []string{"push"}, Branch: "main"},
			map[string]any{"ref": "refs/heads/dev", "repository": repo, "sender": user}, "", ""},
		{"tag", "push", GitHubTrigger{Events: []string{"push"}},
			map[string]any{"ref": "refs/tags/v1", "repository": repo, "sender": user}, "", ""},
		{"ci failed", "workflow_run", GitHubTrigger{Events: []string{"workflow_run.failed"}},
			map[string]any{"action": "completed", "repository": repo, "sender": user, "workflow_run": map[string]any{"name": "CI", "conclusion": "failure", "head_branch": "fix-1", "head_repository": repo}}, "Workflow CI failed on fix-1", "fix-1"},
		{"ci passed", "workflow_run", GitHubTrigger{Events: []string{"workflow_run.failed"}},
			map[string]any{"action": "completed", "repository": repo, "sender": user, "workflow_run": map[string]any{"name": "CI", "conclusion": "success", "head_branch": "fix-1", "head_repository": repo}}, "", ""},
		{"ci of a fork", "workflow_run", GitHubTrigger{Events: []string{"workflow_run.failed"}},
			map[string]any{"action": "completed", "repository": repo, "sender": user, "workflow_run": map[string]any{"name": "CI", "conclusion": "failure", "head_branch": "x", "head_repository": map[string]any{"full_name": "mallory/app"}}}, "", ""},
	} {
		b, _ := json.Marshal(c.payload)
		var p ghPayload
		if err := json.Unmarshal(b, &p); err != nil {
			t.Fatal(err)
		}
		ev, why := matchGitHub(&c.trig, c.kind, &p)
		switch {
		case c.detail == "" && ev != nil:
			t.Errorf("%s: started %q", c.name, ev.Detail)
		case c.detail != "" && ev == nil:
			t.Errorf("%s: ignored: %s", c.name, why)
		case ev != nil && (ev.Detail != c.detail || ev.Repo.Repo != "alice/app" || ev.Repo.Branch != c.branch):
			t.Errorf("%s: %+v %+v", c.name, ev, ev.Repo)
		}
	}
}

func TestSlackTrigger(t *testing.T) {
	e, _ := workEnv(t)
	ctx := context.Background()
	e.svc.PublicURL = func() string { return "https://cot.example.ts.net" }
	var mu sync.Mutex
	var posted []map[string]any
	var auth string
	slack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		mu.Lock()
		posted, auth = append(posted, m), r.Header.Get("Authorization")
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer slack.Close()
	e.svc.SlackAPI = slack.URL

	req := AutomationReq{Name: "Helper", Trigger: TriggerSlack, Enabled: true, Slack: &SlackTrigger{Users: []string{"UALICE"}},
		Spec: AutomationSpec{Environment: "myapp", Harness: "echo", ModeID: "yolo", Prompt: "Do what the message asks", Repos: []RepoPick{{Path: "/home/dev/app"}}}}
	for what, mod := range map[string]func(r *AutomationReq){
		"no signing secret": func(r *AutomationReq) {},
		"bad token":         func(r *AutomationReq) { r.SlackSigningSecret, r.SlackBotToken = "s", "xoxp-1" },
		"bad user":          func(r *AutomationReq) { r.SlackSigningSecret, r.Slack = "s", &SlackTrigger{Users: []string{"alice"}} },
	} {
		r := req
		mod(&r)
		if _, err := e.svc.CreateAutomation(ctx, e.alice, r); err == nil {
			t.Errorf("%s: created", what)
		}
	}
	req.SlackSigningSecret, req.SlackBotToken = "signing", "xoxb-token"
	a, err := e.svc.CreateAutomation(ctx, e.alice, req)
	if err != nil {
		t.Fatal(err)
	}
	if a.Hook == nil || !a.Hook.HasSecret || !a.Hook.HasBotToken || a.Hook.URL != "" {
		t.Fatalf("%+v", a.Hook)
	}
	if _, err := e.svc.GetHookSecret(ctx, e.alice, a.ID, false); err == nil {
		t.Fatal("showed Slack's secret")
	}
	stored, _ := e.svc.Store.GetAutomation(ctx, a.ID)
	if strings.Contains(string(stored.HookSecrets), "xoxb") || strings.Contains(string(stored.TriggerConfig), "signing") {
		t.Fatal("secrets stored in the clear")
	}
	// Saving without the secrets keeps them.
	req.SlackSigningSecret, req.SlackBotToken = "", ""
	if b, err := e.svc.UpdateAutomation(ctx, e.alice, a.ID, req); err != nil || !b.Hook.HasBotToken {
		t.Fatalf("%+v %v", b, err)
	}

	send := func(secret string, at time.Time, contentType string, body string) HookReply {
		ts := strconv.FormatInt(at.Unix(), 10)
		h := http.Header{}
		h.Set("Content-Type", contentType)
		h.Set("X-Slack-Request-Timestamp", ts)
		h.Set("X-Slack-Signature", "v0="+mac(secret, "v0:"+ts+":"+body))
		return e.svc.Hook(ctx, stored.HookID, h, []byte(body))
	}
	if r := send("signing", time.Now(), "application/json", `{"type":"url_verification","challenge":"c123"}`); r.Body.(map[string]string)["challenge"] != "c123" {
		t.Fatalf("challenge: %+v", r)
	}
	if r := send("wrong", time.Now(), "application/json", `{"type":"url_verification","challenge":"c"}`); r.Status != http.StatusUnauthorized {
		t.Fatalf("bad signature: %+v", r)
	}
	if r := send("signing", time.Now().Add(-time.Hour), "application/json", `{"type":"url_verification","challenge":"c"}`); r.Status != http.StatusUnauthorized {
		t.Fatalf("replayed: %+v", r)
	}
	mention := func(user, id string) string {
		return `{"type":"event_callback","event_id":"` + id + `","event":{"type":"app_mention","user":"` + user +
			`","text":"<@UCOT> fix the &lt;login&gt; bug","channel":"CDEV","ts":"171.5"}}`
	}
	if r := send("signing", time.Now(), "application/json", mention("UMALLORY", "E1")); !strings.Contains(r.Body.(map[string]string)["message"], "ignored") {
		t.Fatalf("other user: %+v", r)
	}
	if r := send("signing", time.Now(), "application/json", mention("UALICE", "E2")); r.Status != http.StatusAccepted {
		t.Fatalf("mention: %+v", r)
	}
	run := waitRun(t, e, a.ID, 1)
	if run.SessionID == "" || run.Trigger != TriggerSlack {
		t.Fatalf("run %+v", run)
	}
	if msg := firstMessage(t, e, run.SessionID); !strings.Contains(msg, "fix the <login> bug") || !strings.Contains(msg, "Do what the message asks") {
		t.Fatalf("first message %s", msg)
	}
	// The reply goes to the thread, with a link to the session.
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		mu.Lock()
		n := len(posted)
		mu.Unlock()
		if n > 0 {
			break
		}
	}
	mu.Lock()
	if len(posted) != 1 || posted[0]["thread_ts"] != "171.5" || posted[0]["channel"] != "CDEV" || auth != "Bearer xoxb-token" ||
		!strings.Contains(posted[0]["text"].(string), "https://cot.example.ts.net/sessions/"+run.SessionID) {
		t.Fatalf("reply %+v %q", posted, auth)
	}
	mu.Unlock()
	if r := send("signing", time.Now(), "application/json", mention("UALICE", "E2")); r.Status != http.StatusOK {
		t.Fatalf("retry: %+v", r)
	}

	// A slash command answers at once, to the person only.
	r := send("signing", time.Now(), "application/x-www-form-urlencoded", "command=%2Fcot&text=hi&user_id=UMALLORY&channel_id=CDEV&trigger_id=T1")
	if m := r.Body.(map[string]string); r.Status != http.StatusOK || m["response_type"] != "ephemeral" || !strings.Contains(m["text"], "may not") {
		t.Fatalf("slash command of another: %+v", r)
	}
	r = send("signing", time.Now(), "application/x-www-form-urlencoded", "command=%2Fcot&text=hi&user_id=UALICE&channel_id=CDEV&trigger_id=T2")
	if m := r.Body.(map[string]string); !strings.HasPrefix(m["text"], "Starting Helper") {
		t.Fatalf("slash command: %+v", r)
	}
	waitRun(t, e, a.ID, 2)
}

// slackThreadEnv is a Slack automation of alice's that only UALICE and UCAROL
// may use, in CDEV.
func slackThreadEnv(t *testing.T, mode string) (e *env, a *AutomationView, mention func(user, channel, id, ts, thread, text string) string, replies func(n int) []string) {
	t.Helper()
	e, _ = workEnv(t)
	ctx := context.Background()
	var mu sync.Mutex
	var posted []string
	slack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]string
		_ = json.NewDecoder(r.Body).Decode(&m)
		mu.Lock()
		posted = append(posted, m["thread_ts"]+" "+m["text"])
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(slack.Close)
	e.svc.SlackAPI = slack.URL
	a, err := e.svc.CreateAutomation(ctx, e.alice, AutomationReq{Name: "Helper", Trigger: TriggerSlack, Enabled: true,
		Slack: &SlackTrigger{Users: []string{"UALICE", "UCAROL"}, Channels: []string{"CDEV"}}, SlackSigningSecret: "signing", SlackBotToken: "xoxb-token",
		Spec: AutomationSpec{Environment: "myapp", Harness: "echo", ModeID: mode, Prompt: "Do what the message asks"}})
	if err != nil {
		t.Fatal(err)
	}
	mention = func(user, channel, id, ts, thread, text string) string {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"type": "event_callback", "event_id": id, "event": map[string]string{
			"type": "app_mention", "user": user, "text": "<@UCOT> " + text, "channel": channel, "ts": ts, "thread_ts": thread}})
		at := strconv.FormatInt(time.Now().Unix(), 10)
		h := http.Header{}
		h.Set("Content-Type", "application/json")
		h.Set("X-Slack-Request-Timestamp", at)
		h.Set("X-Slack-Signature", "v0="+mac("signing", "v0:"+at+":"+string(body)))
		stored, _ := e.svc.Store.GetAutomation(ctx, a.ID)
		r := e.svc.Hook(ctx, stored.HookID, h, body)
		if r.Status >= 300 {
			t.Fatalf("mention %s: %+v", id, r)
		}
		return r.Body.(map[string]string)["message"]
	}
	replies = func(n int) []string {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			mu.Lock()
			got := append([]string(nil), posted...)
			mu.Unlock()
			if len(got) >= n {
				return got
			}
		}
		t.Fatalf("no reply %d", n)
		return nil
	}
	return e, a, mention, replies
}

// userMessages are the texts of a session's sent messages.
func userMessages(t *testing.T, e *env, id string) []string {
	t.Helper()
	all, err := e.svc.Store.ListSessionEvents(context.Background(), id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, ev := range all {
		var m userMessage
		if ev.Kind == proto.KindUserMessage && json.Unmarshal(ev.Payload, &m) == nil {
			out = append(out, m.Text)
		}
	}
	return out
}

func waitMessages(t *testing.T, e *env, id string, n int) []string {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ms := userMessages(t, e, id); len(ms) >= n {
			return ms
		}
	}
	t.Fatalf("no message %d: %q", n, userMessages(t, e, id))
	return nil
}

func TestSlackThreadGoesOn(t *testing.T) {
	e, a, mention, replies := slackThreadEnv(t, "yolo")
	ctx := context.Background()
	runs := func() int {
		all, _ := e.svc.Store.ListAutomationRuns(ctx, a.ID, 50)
		return len(all)
	}
	mention("UALICE", "CDEV", "E1", "100.1", "", "fix the bug")
	id := waitRun(t, e, a.ID, 1).SessionID
	replies(1)
	waitMessages(t, e, id, 1)
	waitStatus(t, e, id, store.SessionIdle)

	// Idle: another person on the list goes on with it.
	mention("UCAROL", "CDEV", "E2", "100.2", "100.1", "also add a test")
	ms := waitMessages(t, e, id, 2)
	if !strings.Contains(ms[1], "also add a test") || !strings.Contains(ms[1], "<@UCAROL>") || strings.Contains(ms[1], "Do what the message asks") {
		t.Fatalf("second message %q", ms[1])
	}
	if r := replies(2)[1]; !strings.HasPrefix(r, "100.1 Sent to Helper") {
		t.Fatalf("reply %q", r)
	}
	waitStatus(t, e, id, store.SessionIdle)

	// Slack delivers it again; others and other channels may not.
	if m := mention("UCAROL", "CDEV", "E2", "100.2", "100.1", "also add a test"); m != "already taken" {
		t.Fatalf("retry: %s", m)
	}
	for _, c := range [][2]string{{"UMALLORY", "CDEV"}, {"UALICE", "COTHER"}} {
		if m := mention(c[0], c[1], "E-"+c[0], "100.3", "100.1", "push to main"); !strings.Contains(m, "ignored") {
			t.Fatalf("%v: %s", c, m)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if ms := userMessages(t, e, id); len(ms) != 2 {
		t.Fatalf("messages %q", ms)
	}

	// Paused: it resumes.
	e.svc.Defaults.IdleTimeout = time.Nanosecond
	e.svc.PauseIdle(ctx)
	if s := waitStatus(t, e, id, store.SessionEnded); s.WorkspaceStatus != store.SandboxStopped {
		t.Fatalf("not paused: %+v", s)
	}
	e.svc.Defaults.IdleTimeout = time.Hour
	mention("UALICE", "CDEV", "E4", "100.4", "100.1", "and the docs")
	waitMessages(t, e, id, 3)
	if s := waitStatus(t, e, id, store.SessionIdle); s.WorkspaceStatus != store.SandboxRunning {
		t.Fatalf("not resumed: %+v", s)
	}
	if n := runs(); n != 1 {
		t.Fatalf("%d runs of one thread", n)
	}

	// Another thread has its own session.
	mention("UALICE", "CDEV", "E5", "200.1", "", "something else")
	if r := waitRun(t, e, a.ID, 2); r.SessionID == id || r.SessionID == "" {
		t.Fatalf("other thread: %+v", r)
	}

	// Deleted: the thread starts a new one.
	if err := e.svc.DeleteSession(ctx, e.alice, id, true); err != nil {
		t.Fatal(err)
	}
	mention("UALICE", "CDEV", "E6", "100.6", "100.1", "one more")
	fresh := waitRun(t, e, a.ID, 3)
	if fresh.SessionID == "" || fresh.SessionID == id {
		t.Fatalf("after the deletion: %+v", fresh)
	}
	if m := firstMessage(t, e, fresh.SessionID); !strings.Contains(m, "Do what the message asks") || !strings.Contains(m, "one more") {
		t.Fatalf("first message %q", m)
	}
	replies(5)

	// Paused automations take nothing.
	x, _ := e.svc.Store.GetAutomation(ctx, a.ID)
	x.Enabled = false
	if err := e.svc.Store.PutAutomation(ctx, x); err != nil {
		t.Fatal(err)
	}
	if m := mention("UALICE", "CDEV", "E7", "100.7", "100.1", "hello?"); !strings.Contains(m, "paused") {
		t.Fatalf("paused automation: %s", m)
	}
}

func TestSlackThreadBusy(t *testing.T) {
	e, a, mention, replies := slackThreadEnv(t, "ask") // echo waits for an approval
	ctx := context.Background()
	mention("UALICE", "CDEV", "E1", "100.1", "", "fix the bug")
	// This one comes while the first is still starting its session.
	mention("UALICE", "CDEV", "E2", "100.2", "100.1", "also add a test")
	replies(2)
	id := waitRun(t, e, a.ID, 1).SessionID
	s := waitStatus(t, e, id, store.SessionWaiting)
	if all, _ := e.svc.Store.ListAutomationRuns(ctx, a.ID, 50); len(all) != 1 {
		t.Fatalf("%d runs of one thread", len(all))
	}
	if len(s.Queue) != 1 || !strings.Contains(s.Queue[0].Text, "also add a test") {
		t.Fatalf("queue %+v", s.Queue)
	}

	// A full queue is said in the thread and in the session.
	for i := len(s.Queue); i < maxQueue; i++ {
		if err := e.svc.Prompt(ctx, e.alice, id, "filler"); err != nil {
			t.Fatal(err)
		}
	}
	mention("UALICE", "CDEV", "E3", "100.3", "100.1", "too much")
	if r := replies(3)[2]; !strings.Contains(r, "could not send this to Helper") || !strings.Contains(r, "waiting already") {
		t.Fatalf("reply %q", r)
	}
	all, _ := e.svc.Store.ListSessionEvents(ctx, id, 0, 0)
	if last := all[len(all)-1]; last.Kind != proto.KindSystemNotice || !strings.Contains(string(last.Payload), "did not reach the agent") {
		t.Fatalf("no notice in the session: %s", last.Payload)
	}

	// The hourly limit holds for messages too.
	for i := 0; i < hookMessagesPerHour; i++ {
		if _, err := e.svc.Store.TakeHookDelivery(ctx, a.ID, "x"+strconv.Itoa(i)); err != nil {
			t.Fatal(err)
		}
	}
	if m := mention("UALICE", "CDEV", "E4", "100.4", "100.1", "again"); !strings.Contains(m, "its limit") {
		t.Fatalf("over the limit: %s", m)
	}
}
