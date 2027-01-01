package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/seal"
	"github.com/sugetek/cot/internal/store"
)

type pushServer struct {
	mu   sync.Mutex
	got  []string // the last part of the address
	code int
}

func (p *pushServer) RoundTrip(r *http.Request) (*http.Response, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.got = append(p.got, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]+" "+r.Header.Get("Urgency"))
	return &http.Response{StatusCode: p.code, Body: io.NopCloser(strings.NewReader(""))}, nil
}

func (p *pushServer) take() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := strings.Join(p.got, ",")
	p.got = nil
	return s
}

func browser(name string, needsOnly bool) PushReq {
	return PushReq{Endpoint: "https://fcm.googleapis.com/fcm/send/" + name, NeedsOnly: needsOnly,
		P256DH: "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4", Auth: "BTBZMqHH6r4Tts7J_aSIgg"}
}

func TestAlerts(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	web := &pushServer{code: 201}
	e.svc.Push.Transport = web
	e.svc.AlertDelay = 20 * time.Millisecond
	e.echoHarness(t)
	e.environment(t, e.alice, "myapp")
	if _, err := e.svc.CreateSandbox(ctx, e.alice, CloneReq{Environment: "myapp", Name: "work"}); err != nil {
		t.Fatal(err)
	}
	defer e.svc.Shutdown()
	sess, err := e.svc.CreateSession(ctx, e.alice, "work", CreateSessionReq{Harness: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	id := sess.ID

	if _, err := e.svc.GetPush(ctx, e.alice); err != nil { // as a browser does first
		t.Fatal(err)
	}
	for _, b := range []PushReq{browser("all", false), browser("needs", true)} {
		if err := e.svc.SetPush(ctx, e.alice, b); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.svc.SetPush(ctx, e.bob, browser("bob", false)); err != nil {
		t.Fatal(err)
	}
	arrives := func(want string) {
		t.Helper()
		got := ""
		for i := 0; i < 500 && len(got) < len(want); i++ {
			time.Sleep(10 * time.Millisecond)
			if more := web.take(); more != "" {
				got = strings.TrimPrefix(got+","+more, ",")
			}
		}
		if got != want {
			s, _ := e.svc.Store.GetSession(ctx, id)
			t.Fatalf("got %q, want %q; session %s, unread %v", got, want, s.Status, s.Unread)
		}
	}
	if err := e.svc.Prompt(ctx, e.alice, id, "hello"); err != nil {
		t.Fatal(err)
	}
	ev, _ := waitEvent(t, e.svc, e.alice, id, 0, proto.KindPermissionReq)
	arrives("all high,needs high")
	var perm proto.PermissionRequestedPayload
	_ = json.Unmarshal(ev.Payload, &perm)
	if err := e.svc.ResolvePermission(ctx, e.alice, id, proto.PermissionReq{RequestID: perm.RequestID, OptionID: perm.Options[0].OptionID}); err != nil {
		t.Fatal(err)
	}
	arrives("all ")

	send := func(status string, unread bool) string {
		t.Helper()
		if err := e.svc.Store.UpdateSession(ctx, id, store.SessionUpdate{Status: &status}); err != nil {
			t.Fatal(err)
		}
		if err := e.svc.Store.SetSessionUnread(ctx, id, unread); err != nil {
			t.Fatal(err)
		}
		if err := e.svc.sendAlert(ctx, id); err != nil {
			t.Fatal(err)
		}
		return web.take()
	}
	if got := send(store.SessionWaiting, false); got != "all high,needs high" {
		t.Fatalf("waiting: %q", got)
	}
	if got := send(store.SessionIdle, true); got != "all " {
		t.Fatalf("finished: %q", got)
	}
	if got := send(store.SessionIdle, false); got != "" { // seen meanwhile
		t.Fatalf("seen: %q", got)
	}
	if got := send(store.SessionRunning, true); got != "" {
		t.Fatalf("working again: %q", got)
	}

	// Another's browser cannot be turned off.
	if err := e.svc.StopPush(ctx, e.bob, browser("all", false).Endpoint); err != nil {
		t.Fatal(err)
	}
	if got := send(store.SessionIdle, true); got != "all " {
		t.Fatalf("bob turned off alice's: %q", got)
	}
	// One that is gone is forgotten.
	web.code = 410
	send(store.SessionWaiting, false)
	if to, _ := e.svc.Store.ListPushSubscriptions(ctx, "alice"); len(to) != 0 {
		t.Fatalf("kept %d", len(to))
	}
	events, err := e.svc.Store.ListAudit(ctx, 50)
	if err != nil {
		t.Fatal(err)
	}
	on := 0
	for _, ev := range events {
		if strings.Contains(ev.DetailsJSON, "fcm/send") {
			t.Fatalf("the audit log shows an endpoint: %s", ev.DetailsJSON)
		}
		if ev.Action == "alerts.on" {
			on++
		}
	}
	if on != 3 {
		t.Fatalf("%d alerts.on", on)
	}
}

func TestPushSubscriptions(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	bad := browser("x", false)
	bad.Endpoint = "https://169.254.169.254/latest"
	if err := e.svc.SetPush(ctx, e.alice, bad); !errors.Is(err, ErrInvalid) {
		t.Fatalf("took any address: %v", err)
	}
	k1, err := e.svc.GetPush(ctx, e.alice)
	if err != nil || k1.Key == "" {
		t.Fatalf("%+v %v", k1, err)
	}
	if k, _ := e.svc.GetPush(ctx, e.bob); k.Key != k1.Key {
		t.Fatal("the key changed")
	}
	for i := 0; i < 25; i++ {
		if err := e.svc.SetPush(ctx, e.alice, browser(string(rune('a'+i)), false)); err != nil {
			t.Fatal(err)
		}
	}
	to, _ := e.svc.Store.ListPushSubscriptions(ctx, "alice")
	if len(to) != 20 {
		t.Fatalf("%d browsers", len(to))
	}
	// Who signs in to a browser gets its alerts; the one before does not.
	if err := e.svc.SetPush(ctx, e.bob, browser("y", true)); err != nil {
		t.Fatal(err)
	}
	if to, _ := e.svc.Store.ListPushSubscriptions(ctx, "alice"); len(to) != 19 {
		t.Fatalf("%d browsers", len(to))
	}
	if _, err := e.svc.RemoveUser(ctx, e.admin, "bob"); err != nil {
		t.Fatal(err)
	}
	if to, _ := e.svc.Store.ListPushSubscriptions(ctx, "bob"); len(to) != 0 {
		t.Fatal("offboarding left a browser")
	}
	// Without the key it was sealed with there is a new one, and browsers
	// have to subscribe again.
	e.svc.Secrets, _ = seal.New([]byte(strings.Repeat("k", 32)))
	if k, err := e.svc.GetPush(ctx, e.alice); err != nil || k.Key == k1.Key {
		t.Fatalf("%v", err)
	}
	if to, _ := e.svc.Store.ListPushSubscriptions(ctx, "alice"); len(to) != 0 {
		t.Fatal("kept browsers of the old key")
	}
}
