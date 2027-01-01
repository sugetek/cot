package store

import (
	"context"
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
	_, err := s.db.ExecContext(ctx, `UPDATE users SET memory_off=? WHERE id=?`, off, userID)
	return err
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
