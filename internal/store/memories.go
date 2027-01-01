package store

import (
	"context"
	"time"

	"github.com/sugetek/cot/internal/proto"
)

// Memory tiers.
const (
	MemoryGlobal     = "global"
	MemoryUser       = "user"
	MemoryAutomation = "automation"
)

// Memory is a note that outlives sessions.
type Memory struct {
	ID           string `json:"id"`
	Tier         string `json:"tier"`
	OwnerID      string `json:"-"`
	AutomationID string `json:"automation_id,omitempty"`
	// Project is what the note is about; empty for the person.
	Project string `json:"project,omitempty"`
	Text    string `json:"text"`
	// SessionID is the session whose agent wrote it. It may be deleted.
	SessionID string `json:"session_id,omitempty"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// AddMemory adds a note.
func (s *Store) AddMemory(ctx context.Context, m *Memory) error {
	m.CreatedAt = now()
	m.UpdatedAt = m.CreatedAt
	_, err := s.db.ExecContext(ctx, `INSERT INTO memories (id, tier, owner_id, automation_id, project, text, session_id, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?)`,
		m.ID, m.Tier, m.OwnerID, m.AutomationID, m.Project, m.Text, m.SessionID, m.CreatedAt, m.UpdatedAt)
	return mapErr(err)
}

// UpdateUserMemory changes the text and project of one of a user's own notes.
func (s *Store) UpdateUserMemory(ctx context.Context, m *Memory) error {
	m.UpdatedAt = now()
	r, err := s.db.ExecContext(ctx, `UPDATE memories SET project=?, text=?, session_id=?, updated_at=? WHERE id=? AND tier='user' AND owner_id=?`,
		m.Project, m.Text, m.SessionID, m.UpdatedAt, m.ID, m.OwnerID)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteUserMemory removes one of a user's own notes.
func (s *Store) DeleteUserMemory(ctx context.Context, userID, id string) error {
	r, err := s.db.ExecContext(ctx, `DELETE FROM memories WHERE id=? AND tier='user' AND owner_id=?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteMemoriesOf removes all notes of a user, whatever their tier.
func (s *Store) DeleteMemoriesOf(ctx context.Context, userID string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM forgotten_memories WHERE owner_id=?`, userID); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM memories WHERE tier != 'global' AND owner_id=?`, userID)
	return err
}

// ListUserMemories lists a user's own notes, the latest changed first.
func (s *Store) ListUserMemories(ctx context.Context, userID string) ([]*Memory, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, tier, owner_id, automation_id, project, text, session_id, created_at, updated_at
		FROM memories WHERE tier='user' AND owner_id=? ORDER BY updated_at DESC, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Memory{}
	for rows.Next() {
		var m Memory
		if err := rows.Scan(&m.ID, &m.Tier, &m.OwnerID, &m.AutomationID, &m.Project, &m.Text, &m.SessionID, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, &m)
	}
	return out, rows.Err()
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

// MemoryDue reports whether a session's agent still has to get the notes.
func (s *Store) MemoryDue(ctx context.Context, sessionID string) (bool, error) {
	var due bool
	err := s.db.QueryRowContext(ctx, `SELECT memory_due FROM sessions WHERE id=?`, sessionID).Scan(&due)
	return due, mapErr(err)
}

// SetMemoryDue records whether a session's agent still has to get the notes.
func (s *Store) SetMemoryDue(ctx context.Context, sessionID string, due bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET memory_due=? WHERE id=?`, due, sessionID)
	return err
}

// MemoryReadOnly reports whether a session's agent may only read the notes.
func (s *Store) MemoryReadOnly(ctx context.Context, sessionID string) (bool, error) {
	var ro bool
	err := s.db.QueryRowContext(ctx, `SELECT memory_read_only FROM sessions WHERE id=?`, sessionID).Scan(&ro)
	return ro, mapErr(err)
}

// SetMemoryReadOnly keeps a session's agent from changing the notes, for good.
func (s *Store) SetMemoryReadOnly(ctx context.Context, sessionID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET memory_read_only=? WHERE id=?`, true, sessionID)
	return err
}

// forgottenFor is how long the text of a deleted note is kept.
const forgottenFor = 90 * 24 * time.Hour

func forgottenSince() string {
	return time.Now().UTC().Add(-forgottenFor).Format(time.RFC3339Nano)
}

// ForgetMemory keeps the text of a deleted note for a while, so that Cot does
// not learn it again.
func (s *Store) ForgetMemory(ctx context.Context, m *Memory) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM forgotten_memories WHERE deleted_at < ?`, forgottenSince()); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO forgotten_memories (owner_id, project, text, deleted_at) VALUES (?,?,?,?)`, m.OwnerID, m.Project, m.Text, now())
	return err
}

// ListForgotten lists the notes of a user that Cot should not learn again,
// the latest first, with only their project and text.
func (s *Store) ListForgotten(ctx context.Context, userID string, limit int) ([]*Memory, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT project, text FROM forgotten_memories WHERE owner_id=? AND deleted_at >= ? ORDER BY deleted_at DESC LIMIT ?`, userID, forgottenSince(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Memory
	for rows.Next() {
		m := Memory{OwnerID: userID, Tier: MemoryUser}
		if err := rows.Scan(&m.Project, &m.Text); err != nil {
			return nil, err
		}
		out = append(out, &m)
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

// ListLearnable lists sessions with messages that Cot has not learned from
// and no activity since quiet. Their sandboxes run, and no automation started
// them.
func (s *Store) ListLearnable(ctx context.Context, quiet time.Time) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT e.id FROM sessions e JOIN sandboxes x ON x.id = e.sandbox_id JOIN users u ON u.id = e.owner_user_id
		WHERE e.status IN (?, ?) AND e.active_at < ? AND e.moved_json = '' AND NOT e.no_learning AND NOT e.memory_read_only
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
