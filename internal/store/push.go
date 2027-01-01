package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// PushSubscription is a browser that shows a user's alerts while Cot is
// closed. The endpoint is a secret: it is in no answer, log or audit event.
type PushSubscription struct {
	Endpoint  string
	UserID    string
	P256DH    string
	Auth      string
	NeedsOnly bool   // only sessions that wait for the user
	SeenAt    string // when Cot was last opened there
}

// maxPushPerUser is how many browsers a user can have. The oldest goes first.
const maxPushPerUser = 20

// pushTTL ends the alerts of a browser in which Cot was not opened for as
// long as a sign-in lasts, such as the one of a lost phone.
const pushTTL = 30 * 24 * time.Hour

// PutPushSubscription adds or changes a browser, and reports whether it is
// new for this user.
func (s *Store) PutPushSubscription(ctx context.Context, p *PushSubscription) (bool, error) {
	isNew := false
	err := s.Tx(ctx, func(tx *tx) error {
		var owner string
		err := tx.QueryRowContext(ctx, `SELECT user_id FROM push_subscriptions WHERE endpoint=?`, p.Endpoint).Scan(&owner)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		isNew = owner != p.UserID
		p.SeenAt = now()
		// A browser that another user signs in to is that user's from then on.
		if _, err := tx.ExecContext(ctx, `INSERT INTO push_subscriptions (endpoint, user_id, p256dh, auth, needs_only, seen_at) VALUES (?,?,?,?,?,?)
			ON CONFLICT (endpoint) DO UPDATE SET user_id=excluded.user_id, p256dh=excluded.p256dh, auth=excluded.auth, needs_only=excluded.needs_only, seen_at=excluded.seen_at`,
			p.Endpoint, p.UserID, p.P256DH, p.Auth, p.NeedsOnly, p.SeenAt); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE user_id=? AND endpoint<>? AND endpoint NOT IN
			(SELECT endpoint FROM push_subscriptions WHERE user_id=? AND endpoint<>? ORDER BY seen_at DESC, endpoint LIMIT ?)`,
			p.UserID, p.Endpoint, p.UserID, p.Endpoint, maxPushPerUser-1)
		return err
	})
	return isNew, mapErr(err)
}

// ListPushSubscriptions lists a user's browsers that were in use lately.
func (s *Store) ListPushSubscriptions(ctx context.Context, userID string) ([]PushSubscription, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT endpoint, user_id, p256dh, auth, needs_only, seen_at FROM push_subscriptions WHERE user_id=? AND seen_at > ? ORDER BY seen_at, endpoint`,
		userID, time.Now().Add(-pushTTL).UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PushSubscription
	for rows.Next() {
		var p PushSubscription
		if err := rows.Scan(&p.Endpoint, &p.UserID, &p.P256DH, &p.Auth, &p.NeedsOnly, &p.SeenAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeletePushSubscription reports whether the user had this browser.
func (s *Store) DeletePushSubscription(ctx context.Context, userID, endpoint string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE user_id=? AND endpoint=?`, userID, endpoint)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// DeleteUserPushSubscriptions removes all browsers of a user.
func (s *Store) DeleteUserPushSubscriptions(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE user_id=?`, userID)
	return err
}

// PushKey returns the sealed key that alerts are signed with.
func (s *Store) PushKey(ctx context.Context) ([]byte, error) {
	var b []byte
	err := s.db.QueryRowContext(ctx, `SELECT sealed FROM push_key WHERE id=1`).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return b, err
}

// SetPushKey replaces the key. Browsers take alerts only from the key they
// know, so those of an older one are removed.
func (s *Store) SetPushKey(ctx context.Context, sealed []byte) error {
	return s.Tx(ctx, func(tx *tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM push_subscriptions`); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO push_key (id, sealed) VALUES (1, ?) ON CONFLICT (id) DO UPDATE SET sealed=excluded.sealed`, sealed)
		return err
	})
}
