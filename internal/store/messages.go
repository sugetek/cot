package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

// QueuedMessage is a user message that has not been sent to the agent.
type QueuedMessage struct {
	ID       string          `json:"id"`
	Position int64           `json:"-"`
	Text     string          `json:"text"`
	From     string          `json:"from,omitempty"`    // what sent it: "" for a user
	By       string          `json:"by,omitempty"`      // which user, in a shared project
	Updates  []ProjectUpdate `json:"-"`                 // what it tells a project's conversation; never queued
	Steered  bool            `json:"steered,omitempty"` // the working agent has it; not stored
	Images   []string        `json:"images,omitempty"`  // image ids

	Files []Attachment `json:"files,omitempty"` // without their data
}

// Attachment is a file attached to a message that is not an image.
type Attachment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int    `json:"size"`
	Data []byte `json:"-"`
}

// Enqueue adds a message at m.Position, or last if that is 0.
func (s *Store) Enqueue(ctx context.Context, sessionID string, m QueuedMessage) error {
	images := ""
	if len(m.Images) > 0 {
		b, _ := json.Marshal(m.Images)
		images = string(b)
	}
	files := ""
	if len(m.Files) > 0 {
		b, _ := json.Marshal(m.Files)
		files = string(b)
	}
	return s.Tx(ctx, func(tx *tx) error {
		if err := tx.lock(ctx, "sessions", sessionID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO session_queue (id, session_id, position, text, images_json, files_json, sender, author)
		VALUES (?1, ?2, CASE WHEN ?3 > 0 THEN ?3 ELSE (SELECT coalesce(max(position), 0) + 1 FROM session_queue WHERE session_id=?2) END, ?4, ?5, ?6, ?7, ?8)`,
			m.ID, sessionID, m.Position, m.Text, images, files, m.From, m.By)
		return mapErr(err)
	})
}

func scanQueue(rows *sql.Rows) ([]QueuedMessage, error) {
	defer rows.Close()
	var out []QueuedMessage
	for rows.Next() {
		var m QueuedMessage
		var images, files string
		if err := rows.Scan(&m.ID, &m.Position, &m.Text, &images, &files, &m.From, &m.By); err != nil {
			return nil, err
		}
		if images != "" {
			_ = json.Unmarshal([]byte(images), &m.Images)
		}
		if files != "" {
			_ = json.Unmarshal([]byte(files), &m.Files)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ListQueue lists a session's unsent messages in order.
func (s *Store) ListQueue(ctx context.Context, sessionID string) ([]QueuedMessage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, position, text, images_json, files_json, sender, author FROM session_queue WHERE session_id=? ORDER BY position`, sessionID)
	if err != nil {
		return nil, err
	}
	return scanQueue(rows)
}

// TakeQueued removes and returns an unsent message: the one with the given
// id, or the first if id is "". Only one caller gets it.
func (s *Store) TakeQueued(ctx context.Context, sessionID, id string) (QueuedMessage, error) {
	var ms []QueuedMessage
	err := s.Tx(ctx, func(tx *tx) error {
		if err := tx.lock(ctx, "sessions", sessionID); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `DELETE FROM session_queue WHERE id=(
			SELECT id FROM session_queue WHERE session_id=?1 AND (?2='' OR id=?2) ORDER BY position LIMIT 1)
			RETURNING id, position, text, images_json, files_json, sender, author`, sessionID, id)
		if err != nil {
			return err
		}
		ms, err = scanQueue(rows)
		return err
	})
	if err == nil && len(ms) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return QueuedMessage{}, err
	}
	return ms[0], nil
}

// Image is a picture attached to a message.
type Image struct {
	ID       string
	MimeType string
	Data     []byte
}

// PutImage stores an image of a session.
func (s *Store) PutImage(ctx context.Context, sessionID string, i Image) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO session_images (id, session_id, mime_type, data) VALUES (?,?,?,?)`, i.ID, sessionID, i.MimeType, i.Data)
	return mapErr(err)
}

// GetImage loads an image of a session.
func (s *Store) GetImage(ctx context.Context, sessionID, id string) (Image, error) {
	i := Image{ID: id}
	err := s.db.QueryRowContext(ctx, `SELECT mime_type, data FROM session_images WHERE session_id=? AND id=?`, sessionID, id).Scan(&i.MimeType, &i.Data)
	return i, mapErr(err)
}

// DeleteImage removes an image of a session.
func (s *Store) DeleteImage(ctx context.Context, sessionID, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM session_images WHERE session_id=? AND id=?`, sessionID, id)
	return err
}

const putAttachment = `INSERT INTO session_attachments (id, session_id, name, data) VALUES (?,?,?,?)`

// PutAttachment stores a file of a session.
func (s *Store) PutAttachment(ctx context.Context, sessionID string, a Attachment) error {
	_, err := s.db.ExecContext(ctx, putAttachment, a.ID, sessionID, a.Name, a.Data)
	return mapErr(err)
}

// GetAttachment loads a file of a session.
func (s *Store) GetAttachment(ctx context.Context, sessionID, id string) (Attachment, error) {
	a := Attachment{ID: id}
	err := s.db.QueryRowContext(ctx, `SELECT name, data FROM session_attachments WHERE session_id=? AND id=?`, sessionID, id).Scan(&a.Name, &a.Data)
	a.Size = len(a.Data)
	return a, mapErr(err)
}

// DeleteAttachment removes a file of a session.
func (s *Store) DeleteAttachment(ctx context.Context, sessionID, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM session_attachments WHERE session_id=? AND id=?`, sessionID, id)
	return err
}

// SetSessionTitle renames a session for its user. It does not count as
// activity.
func (s *Store) SetSessionTitle(ctx context.Context, id, title string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET title=?, title_source=? WHERE id=?`, title, TitleUser, id)
	return err
}

// SuggestSessionTitle sets a title from source unless the user or the agent
// has named the session already. It reports whether it did.
func (s *Store) SuggestSessionTitle(ctx context.Context, id, title, source string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE sessions SET title=?, title_source=? WHERE id=? AND title_source=?`, title, source, id, TitlePrompt)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// SetSessionUnread marks a session as finished since the user last looked, or
// as seen. It does not count as activity.
func (s *Store) SetSessionUnread(ctx context.Context, id string, unread bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET unread=? WHERE id=?`, unread, id)
	return err
}
