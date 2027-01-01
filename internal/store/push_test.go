package store

import (
	"context"
	"testing"
	"time"
)

func TestPushSubscriptionsEnd(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	if err := s.CreateUser(ctx, &User{ID: "alice", Role: RoleMember}); err != nil {
		t.Fatal(err)
	}
	p := PushSubscription{Endpoint: "https://push.example/1", UserID: "alice", P256DH: "k", Auth: "a", NeedsOnly: true}
	for i, want := range []bool{true, false} {
		if isNew, err := s.PutPushSubscription(ctx, &p); err != nil || isNew != want {
			t.Fatalf("%d: new %v, %v", i, isNew, err)
		}
	}
	if l, err := s.ListPushSubscriptions(ctx, "alice"); err != nil || len(l) != 1 || !l[0].NeedsOnly {
		t.Fatalf("%+v %v", l, err)
	}
	// Cot was not opened there for longer than a sign-in lasts.
	if _, err := s.db.ExecContext(ctx, `UPDATE push_subscriptions SET seen_at=?`, time.Now().Add(-31*24*time.Hour).UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.ListPushSubscriptions(ctx, "alice"); len(l) != 0 {
		t.Fatalf("still tells %d", len(l))
	}
	if _, err := s.PutPushSubscription(ctx, &p); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.ListPushSubscriptions(ctx, "alice"); len(l) != 1 {
		t.Fatal("opening Cot again did not bring it back")
	}
}
