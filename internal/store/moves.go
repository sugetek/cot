package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Moved says where a session went on: on a server, or on its user's computer.
type Moved struct {
	Name string `json:"name"`          // for people
	URL  string `json:"url,omitempty"` // of the session there, if a browser can open it
	// What a local cotd needs when the session moves back.
	Session string `json:"session,omitempty"`
	Event   int64  `json:"event,omitempty"` // the last one that both have
	Head    string `json:"head,omitempty"`  // the folder as it was sent
	Tree    string `json:"tree,omitempty"`
}

// SetSessionMoved records where a session went on; nil: it goes on here.
func (s *Store) SetSessionMoved(ctx context.Context, id string, m *Moved) error {
	v := ""
	if m != nil {
		b, _ := json.Marshal(m)
		v = string(b)
	}
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET moved_json=?, updated_at=? WHERE id=?`, v, now(), id)
	return err
}

// Import is a part of a conversation from another cotd.
type Import struct {
	Events []*SessionEvent
	Images []Image
	Files  []Attachment
	Dir    string
	Bundle []byte // applied when the repository is ready; nil if it is already
}

// ImportIntoSession adds a conversation to a session. Its agent gets a summary
// of it with the next message. It returns the id of the last event.
func (s *Store) ImportIntoSession(ctx context.Context, id string, im Import) (int64, error) {
	var last int64
	err := s.Tx(ctx, func(tx *tx) error {
		if err := tx.lock(ctx, "sessions", id); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(id), 0) FROM session_events WHERE session_id=?`, id).Scan(&last); err != nil {
			return err
		}
		// An agent that already waits for a summary gets a longer one.
		if _, err := tx.ExecContext(ctx, `UPDATE sessions SET brief_after=coalesce(brief_after, ?), active_at=? WHERE id=?`, last, now(), id); err != nil {
			return err
		}
		for _, i := range im.Images {
			if _, err := tx.ExecContext(ctx, `INSERT INTO session_images (id, session_id, mime_type, data) VALUES (?,?,?,?)`, i.ID, id, i.MimeType, i.Data); err != nil {
				return mapErr(err)
			}
		}
		for _, f := range im.Files {
			if _, err := tx.ExecContext(ctx, putAttachment, f.ID, id, f.Name, f.Data); err != nil {
				return mapErr(err)
			}
		}
		for _, e := range im.Events {
			if err := tx.QueryRowContext(ctx, `INSERT INTO session_events (session_id, agent_ref, agent_seq, ts, kind, payload_json) VALUES (?,'',NULL,?,?,?) RETURNING id`,
				id, e.TS, e.Kind, string(e.Payload)).Scan(&last); err != nil {
				return err
			}
			e.ID = last
		}
		// Cot learned from it, or not, where it took place.
		if _, err := tx.ExecContext(ctx, `UPDATE sessions SET learned_after=? WHERE id=?`, last, id); err != nil {
			return err
		}
		if im.Bundle == nil {
			return nil
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO session_imports (session_id, dir, bundle) VALUES (?,?,?)`, id, im.Dir, im.Bundle)
		return mapErr(err)
	})
	return last, err
}

// PendingImport returns the work that a session's repository still waits for.
func (s *Store) PendingImport(ctx context.Context, id string) (dir string, bundle []byte, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT dir, bundle FROM session_imports WHERE session_id=?`, id).Scan(&dir, &bundle)
	return dir, bundle, mapErr(err)
}

// ImportDone forgets that work.
func (s *Store) ImportDone(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM session_imports WHERE session_id=?`, id)
	return err
}

// MoveFolder makes a local session work in another folder. Its repositories
// are looked for again.
func (s *Store) MoveFolder(ctx context.Context, sessionID, sandboxID, folder string) error {
	return s.Tx(ctx, func(tx *tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE sandboxes SET folder=? WHERE id=?`, folder, sandboxID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE sessions SET cwd=?, changes_json='' WHERE id=?`, folder, sessionID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM session_repos WHERE session_id=?`, sessionID)
		return err
	})
}

// CloudLink is the server that a local cotd sends sessions to.
type CloudLink struct {
	URL    string // without a slash at the end
	Cookie []byte // sealed; nil if there is none
}

// GetCloudLink returns the link, or ErrNotFound.
func (s *Store) GetCloudLink(ctx context.Context) (CloudLink, error) {
	var l CloudLink
	err := s.db.QueryRowContext(ctx, `SELECT url, cookie FROM cloud_link WHERE id=1`).Scan(&l.URL, &l.Cookie)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return l, err
}

// SetCloudLink replaces the link; one without a URL removes it.
func (s *Store) SetCloudLink(ctx context.Context, l CloudLink) error {
	if l.URL == "" {
		_, err := s.db.ExecContext(ctx, `DELETE FROM cloud_link`)
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO cloud_link (id, url, cookie) VALUES (1,?,?) ON CONFLICT (id) DO UPDATE SET url=excluded.url, cookie=excluded.cookie`, l.URL, l.Cookie)
	return err
}
