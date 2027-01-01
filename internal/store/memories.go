package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/sugetek/cot/internal/proto"
)

// Memory tiers.
const (
	MemoryGlobal     = "global"
	MemoryUser       = "user"
	MemoryProject    = "project"
	MemoryAutomation = "automation"
)

// MemoryOf names a memory: a user's own, or that of one of their automations
// or projects.
type MemoryOf struct {
	OwnerID      string
	AutomationID string
	ProjectID    string
}

func (m MemoryOf) scope() string {
	if m.AutomationID != "" {
		return m.AutomationID
	}
	return m.ProjectID
}

func (m MemoryOf) tier() string {
	if m.AutomationID != "" {
		return MemoryAutomation
	}
	if m.ProjectID != "" {
		return MemoryProject
	}
	return MemoryUser
}

// GetMemory returns a memory and when it changed: "" and "" if there is none.
func (s *Store) GetMemory(ctx context.Context, m MemoryOf) (text, updatedAt string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT text, updated_at FROM memories WHERE tier=? AND owner_id=? AND scope_id=?`, m.tier(), m.OwnerID, m.scope()).Scan(&text, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	return text, updatedAt, err
}

// SwapMemory replaces a memory if it still is before, and reports whether it
// was.
func (s *Store) SwapMemory(ctx context.Context, m MemoryOf, before, after string) (bool, error) {
	q, args := `UPDATE memories SET text=?, updated_at=? WHERE tier=? AND owner_id=? AND scope_id=? AND text=?`, []any{after, now(), m.tier(), m.OwnerID, m.scope(), before}
	if before == "" {
		// There may be no row yet.
		q, args = `INSERT INTO memories (text, updated_at, tier, owner_id, scope_id) VALUES (?,?,?,?,?)
			ON CONFLICT (tier, owner_id, scope_id) DO UPDATE SET text=excluded.text, updated_at=excluded.updated_at WHERE memories.text=''`, args[:5]
	}
	r, err := s.db.ExecContext(ctx, q, args...)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n > 0, err
}

// DeleteMemoriesOf removes all that Cot remembers of a user, whatever the tier.
func (s *Store) DeleteMemoriesOf(ctx context.Context, userID string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM forgotten_memories WHERE owner_id=?`, userID); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM memories WHERE tier != 'global' AND owner_id=?`, userID)
	return err
}

// MemoryOff reports whether a user turned memory off.
func (s *Store) MemoryOff(ctx context.Context, userID string) (bool, error) {
	var off bool
	err := s.db.QueryRowContext(ctx, `SELECT memory_off FROM users WHERE id=?`, userID).Scan(&off)
	return off, mapErr(err)
}

// SetMemoryOff turns a user's memory off or on.
func (s *Store) SetMemoryOff(ctx context.Context, userID string, off bool) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE users SET memory_off=? WHERE id=?`, off, userID); err != nil {
		return err
	}
	return s.skipLearning(ctx, userID)
}

// MemoryDue reports whether a session's agent still has to get the memory.
func (s *Store) MemoryDue(ctx context.Context, sessionID string) (bool, error) {
	var due bool
	err := s.db.QueryRowContext(ctx, `SELECT memory_due FROM sessions WHERE id=?`, sessionID).Scan(&due)
	return due, mapErr(err)
}

// SetMemoryDue records whether a session's agent still has to get the memory.
func (s *Store) SetMemoryDue(ctx context.Context, sessionID string, due bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET memory_due=? WHERE id=?`, due, sessionID)
	return err
}

// MemoryReadOnly reports whether a session's agent may only read its user's
// memory.
func (s *Store) MemoryReadOnly(ctx context.Context, sessionID string) (bool, error) {
	var ro bool
	err := s.db.QueryRowContext(ctx, `SELECT memory_read_only FROM sessions WHERE id=?`, sessionID).Scan(&ro)
	return ro, mapErr(err)
}

// SetMemoryReadOnly keeps a session's agent from changing its user's memory,
// for good.
func (s *Store) SetMemoryReadOnly(ctx context.Context, sessionID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET memory_read_only=? WHERE id=?`, true, sessionID)
	return err
}

// forgottenFor is how long the text of something undone is kept.
const forgottenFor = 90 * 24 * time.Hour

func forgottenSince() string {
	return time.Now().UTC().Add(-forgottenFor).Format(time.RFC3339Nano)
}

// ForgetMemory keeps what Cot learned and the user undid, so that Cot does not
// learn it again.
func (s *Store) ForgetMemory(ctx context.Context, m MemoryOf, text string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM forgotten_memories WHERE deleted_at < ?`, forgottenSince()); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO forgotten_memories (owner_id, scope_id, text, deleted_at) VALUES (?,?,?,?)`, m.OwnerID, m.scope(), text, now())
	return err
}

// ListForgotten lists what Cot should not learn again, the latest first.
func (s *Store) ListForgotten(ctx context.Context, m MemoryOf, limit int) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT text FROM forgotten_memories WHERE owner_id=? AND scope_id=? AND deleted_at >= ? ORDER BY deleted_at DESC LIMIT ?`, m.OwnerID, m.scope(), forgottenSince(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// LearningOff reports whether Cot may not learn from any of a user's sessions.
func (s *Store) LearningOff(ctx context.Context, userID string) (bool, error) {
	var off bool
	err := s.db.QueryRowContext(ctx, `SELECT learning_off FROM users WHERE id=?`, userID).Scan(&off)
	return off, mapErr(err)
}

// SetLearningOff turns learning off or on for a user.
func (s *Store) SetLearningOff(ctx context.Context, userID string, off bool) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE users SET learning_off=? WHERE id=?`, off, userID); err != nil {
		return err
	}
	return s.skipLearning(ctx, userID)
}

// skipLearning counts all that was said in a user's sessions as read, so that
// what they said while it was off stays out when they turn it on again.
func (s *Store) skipLearning(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET learned_after=coalesce((SELECT max(v.id) FROM session_events v WHERE v.session_id = sessions.id), 0) WHERE owner_user_id=?`, userID)
	return err
}

// SetNoLearning excludes a session from learning or takes it back in. What
// was said until then is never learned from.
func (s *Store) SetNoLearning(ctx context.Context, sessionID string, no bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET no_learning=?,
		learned_after=coalesce((SELECT max(v.id) FROM session_events v WHERE v.session_id = sessions.id), 0) WHERE id=?`, no, sessionID)
	return err
}

// SetAutomationLearns says whether an automation's runs may add to its memory.
// What they said until then stays out.
func (s *Store) SetAutomationLearns(ctx context.Context, id string, on bool) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE automations SET learns=? WHERE id=?`, on, id); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET learned_after=coalesce((SELECT max(v.id) FROM session_events v WHERE v.session_id = sessions.id), 0) WHERE automation_id=?`, id)
	return err
}

// ListLearnable lists sessions with messages that Cot has not learned from
// and no activity since quiet. Their sandboxes run. Those of an automation's
// runs count only while that learns.
func (s *Store) ListLearnable(ctx context.Context, quiet time.Time) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT e.id FROM sessions e JOIN sandboxes x ON x.id = e.sandbox_id JOIN users u ON u.id = e.owner_user_id
		LEFT JOIN automations a ON a.id = e.automation_id
		WHERE e.status IN (?, ?) AND e.active_at < ? AND e.moved_json = '' AND NOT e.no_learning AND (NOT e.memory_read_only OR a.learns)
		AND NOT u.memory_off AND NOT u.learning_off AND x.status = ? AND x.folder = ''
		AND EXISTS (SELECT 1 FROM session_events v WHERE v.session_id = e.id AND v.id > e.learned_after AND v.kind = ?)
		ORDER BY e.active_at`, SessionIdle, SessionEnded, quiet.UTC().Format(time.RFC3339Nano), SandboxRunning, proto.KindUserMessage)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ClaimLearning returns the events of a session that Cot has not learned from,
// and counts them as read. Each is returned once, whatever becomes of it: a
// failing agent is not asked again and again.
func (s *Store) ClaimLearning(ctx context.Context, sessionID string) ([]*SessionEvent, error) {
	var after int64
	if err := s.db.QueryRowContext(ctx, `SELECT learned_after FROM sessions WHERE id=?`, sessionID).Scan(&after); err != nil {
		return nil, mapErr(err)
	}
	evs, err := s.ListSessionEvents(ctx, sessionID, after, 0)
	if err != nil || len(evs) == 0 {
		return nil, err
	}
	r, err := s.db.ExecContext(ctx, `UPDATE sessions SET learned_after=? WHERE id=? AND learned_after=?`, evs[len(evs)-1].ID, sessionID, after)
	if err != nil {
		return nil, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return nil, nil
	}
	return evs, nil
}
