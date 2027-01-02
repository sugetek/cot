package service

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sugetek/cot/internal/harness"
	"github.com/sugetek/cot/internal/runner/fake"
	"github.com/sugetek/cot/internal/runner/pool"
	"github.com/sugetek/cot/internal/runner/remote"
	"github.com/sugetek/cot/internal/store"
)

func TestRunnerUpdatesItself(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.svc.Pool = &pool.Pool{Local: e.fr, Locate: e.svc.LocateRef}
	e.svc.Runner = e.svc.Pool
	e.svc.Version = "v1.3.0"

	var asked []string
	var refuse error
	srv := &remote.Server{R: fake.New(), Harnesses: harness.Builtin(), Version: "v1.2.0",
		Update: func(_ context.Context, v string) error { asked = append(asked, v); return refuse }}
	hs := httptest.NewServer(srv.Handler())
	defer hs.Close()
	inv, err := e.svc.AddRunner(ctx, e.admin, AddRunnerReq{Name: "gpu"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.svc.JoinRunner(ctx, JoinReq{Token: inv.Token, Addr: strings.TrimPrefix(hs.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	srv.Secret = res.Secret
	defer e.svc.disconnectRunner(res.ID) // its event stream keeps hs open

	gpu := func() *store.Runner {
		t.Helper()
		rs, err := e.svc.ListRunners(ctx, e.admin)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rs {
			if r.ID == res.ID {
				return r
			}
		}
		t.Fatal("no runner")
		return nil
	}
	expect := func(state string, tries int) {
		t.Helper()
		r := gpu()
		manual := state == "" || state == updateFailed
		if r.Update != state || len(asked) != tries || (r.UpdateCommand != "") != manual {
			t.Fatalf("want %q after %d tries: %q, %v, command %q", state, tries, r.Update, asked, r.UpdateCommand)
		}
	}
	// ago moves the last try into the past.
	ago := func(d time.Duration) {
		cs := e.svc.conns()
		cs.mu.Lock()
		defer cs.mu.Unlock()
		cs.updates[res.ID].at = time.Now().Add(-d)
	}

	// Not while a terminal is open there.
	e.environment(t, e.alice, "train")
	srv.Version = "v1.3.0"
	e.svc.CheckRunners(ctx)
	x, err := e.svc.CreateSandbox(ctx, e.alice, CloneReq{Environment: "train", Name: "w", Runner: "gpu"})
	if err != nil {
		t.Fatal(err)
	}
	srv.Version = "v1.2.0"
	closeTerminal := e.svc.trackAttach(x.ID)
	e.svc.CheckRunners(ctx)
	expect(updateWaiting, 0)
	closeTerminal()

	// Asked once, then left alone.
	e.svc.CheckRunners(ctx)
	e.svc.CheckRunners(ctx)
	expect(updateRunning, 1)
	if asked[0] != "v1.3.0" {
		t.Fatalf("asked for %s", asked[0])
	}
	// It did not come back newer: failed, and tried again an hour later,
	// three times in all.
	ago(updateTimeout)
	e.svc.CheckRunners(ctx)
	expect(updateFailed, 1)
	ago(updateRetry)
	refuse = errors.New("no systemd-run")
	e.svc.CheckRunners(ctx)
	expect(updateFailed, 2)
	for range 3 {
		ago(updateRetry)
		e.svc.CheckRunners(ctx)
	}
	expect(updateFailed, updateAttempts)

	// A newer release of cotd is a new thing to try.
	refuse = nil
	e.svc.Version = "v1.4.0"
	e.svc.CheckRunners(ctx)
	expect(updateRunning, updateAttempts+1)

	// Updated.
	srv.Version = "v1.4.0"
	e.svc.CheckRunners(ctx)
	if r := gpu(); r.Outdated || r.Update != "" || r.UpdateCommand != "" {
		t.Fatalf("after the update: %+v", r)
	}

	// One that cannot update itself is left to the admin.
	srv.Version, srv.Update = "v1.2.0", nil
	e.svc.CheckRunners(ctx)
	expect("", updateAttempts+1)
}

func TestCheckUpgrade(t *testing.T) {
	for to, ok := range map[string]bool{"v1.2.1": true, "v1.10.0": true, "v1.2.0": false, "v1.1.9": false, "latest": false, "v1.3.0; reboot": false} {
		if err := checkUpgrade("v1.2.0", to); (err == nil) != ok {
			t.Errorf("%q: %v", to, err)
		}
	}
}
