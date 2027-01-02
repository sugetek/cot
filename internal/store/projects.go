package store

import (
	"context"
	"encoding/json"
)

// Project states.
const (
	ProjectActive   = "active"
	ProjectPaused   = "paused"
	ProjectArchived = "archived"
)

// Project is a goal that several sessions of its owner work on.
type Project struct {
	ID           string          `json:"id"`
	OwnerID      string          `json:"owner_id"`
	Name         string          `json:"name"`
	Goal         string          `json:"goal"`
	Instructions string          `json:"instructions"`
	Spec         json.RawMessage `json:"spec"`
	AskFirst     bool            `json:"ask_first"`
	State        string          `json:"state"`
	// SessionID is its conversation; "" if that was deleted.
	SessionID string `json:"session_id,omitempty"`
	// Members are who else works in it.
	Members   []string `json:"members"`
	CreatedAt string   `json:"created_at"`
	UpdatedAt string   `json:"updated_at"`
}

// Shared reports whether others work in the project too.
func (p *Project) Shared() bool { return len(p.Members) > 0 }

const projectCols = `SELECT p.id, p.owner_id, p.name, p.goal, p.instructions, p.spec, p.ask_first, p.state, coalesce(e.id, ''), p.created_at, p.updated_at
	FROM projects p LEFT JOIN sessions e ON e.id = p.session_id AND e.project_id = p.id`

func (s *Store) listProjects(ctx context.Context, where string, args ...any) ([]*Project, error) {
	rows, err := s.db.QueryContext(ctx, projectCols+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Project{}
	for rows.Next() {
		var p Project
		var spec string
		if err := rows.Scan(&p.ID, &p.OwnerID, &p.Name, &p.Goal, &p.Instructions, &spec, &p.AskFirst, &p.State, &p.SessionID, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		p.Spec = json.RawMessage(spec)
		out = append(out, &p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for _, p := range out {
		if p.Members, err = s.projectMembers(ctx, p.ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) projectMembers(ctx context.Context, id string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT user_id FROM project_members WHERE project_id=? ORDER BY user_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// SetProjectMember lets a user work in a project, or no longer.
func (s *Store) SetProjectMember(ctx context.Context, id, userID string, in bool) error {
	if !in {
		_, err := s.db.ExecContext(ctx, `DELETE FROM project_members WHERE project_id=? AND user_id=?`, id, userID)
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO project_members (project_id, user_id, added_at) VALUES (?,?,?) ON CONFLICT DO NOTHING`, id, userID, now())
	return mapErr(err)
}

// LeaveProjects takes a user out of all projects of others.
func (s *Store) LeaveProjects(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM project_members WHERE user_id=?`, userID)
	return err
}

// ListProjects lists the projects that a user has or is a member of, by name.
func (s *Store) ListProjects(ctx context.Context, userID string) ([]*Project, error) {
	return s.listProjects(ctx, `p.owner_id=?1 OR EXISTS (SELECT 1 FROM project_members m WHERE m.project_id = p.id AND m.user_id=?1) ORDER BY p.name, p.id`, userID)
}

// BusyProjects lists the active projects, of all users, that have threads to
// start or something to tell their conversation.
func (s *Store) BusyProjects(ctx context.Context) ([]*Project, error) {
	return s.listProjects(ctx, `p.state='active' AND (EXISTS (SELECT 1 FROM project_starts t WHERE t.project_id = p.id AND t.state='waiting')
		OR EXISTS (SELECT 1 FROM project_updates u WHERE u.project_id = p.id)) ORDER BY p.id`)
}

// GetProject returns a project.
func (s *Store) GetProject(ctx context.Context, id string) (*Project, error) {
	ps, err := s.listProjects(ctx, `p.id=?`, id)
	if err != nil {
		return nil, err
	}
	if len(ps) == 0 {
		return nil, ErrNotFound
	}
	return ps[0], nil
}

// CreateProject adds a project.
func (s *Store) CreateProject(ctx context.Context, p *Project) error {
	p.CreatedAt = now()
	p.UpdatedAt = p.CreatedAt
	_, err := s.db.ExecContext(ctx, `INSERT INTO projects (id, owner_id, name, goal, instructions, spec, ask_first, state, session_id, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		p.ID, p.OwnerID, p.Name, p.Goal, p.Instructions, string(p.Spec), p.AskFirst, p.State, p.SessionID, p.CreatedAt, p.UpdatedAt)
	return mapErr(err)
}

// UpdateProject stores a project unless it changed since basedOn, and reports
// whether it did. It leaves its state and its conversation.
func (s *Store) UpdateProject(ctx context.Context, p *Project, basedOn string) (bool, error) {
	p.UpdatedAt = now()
	r, err := s.db.ExecContext(ctx, `UPDATE projects SET name=?, goal=?, instructions=?, spec=?, ask_first=?, updated_at=? WHERE id=? AND updated_at=?`,
		p.Name, p.Goal, p.Instructions, string(p.Spec), p.AskFirst, p.UpdatedAt, p.ID, basedOn)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n > 0, err
}

// SetProjectState pauses or archives a project, or makes it active.
func (s *Store) SetProjectState(ctx context.Context, id, state string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE projects SET state=? WHERE id=?`, state, id)
	return err
}

// SetProjectSession makes a session the conversation of a project.
func (s *Store) SetProjectSession(ctx context.Context, id, sessionID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE projects SET session_id=? WHERE id=?`, sessionID, id)
	return err
}

// DeleteProject removes a project with its memory and files. Its sessions stay.
func (s *Store) DeleteProject(ctx context.Context, id string) error {
	return s.Tx(ctx, func(tx *tx) error {
		for _, q := range []string{
			`UPDATE sessions SET project_id='', project_role='', needs='', done_at='' WHERE project_id=?`,
			`DELETE FROM forgotten_memories WHERE scope_id=?`,
			`DELETE FROM memories WHERE scope_id=?`,
			`DELETE FROM projects WHERE id=?`,
		} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteUserProjects removes all of a user's projects.
func (s *Store) DeleteUserProjects(ctx context.Context, ownerID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM projects WHERE owner_id=?`, ownerID)
	return err
}

// ListProjectSessions lists a project's sessions, the last active first.
func (s *Store) ListProjectSessions(ctx context.Context, projectID string) ([]*Session, error) {
	rows, err := s.db.QueryContext(ctx, s.selectSessions()+` WHERE e.project_id=? ORDER BY e.active_at DESC`, projectID)
	if err != nil {
		return nil, err
	}
	return scanSessions(rows)
}

// SetSessionProject puts a session in a project, or takes it out with "".
func (s *Store) SetSessionProject(ctx context.Context, sessionID, projectID, role string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET project_id=?, project_role=?, needs='', done_at='' WHERE id=?`, projectID, role, sessionID)
	return err
}

// SetSessionNeeds records what a thread asks the user; "" for nothing more.
func (s *Store) SetSessionNeeds(ctx context.Context, sessionID, needs string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET needs=? WHERE id=?`, needs, sessionID)
	return err
}

// SetSessionDone records whether a thread's work is finished for good.
func (s *Store) SetSessionDone(ctx context.Context, sessionID string, done bool) error {
	at := ""
	if done {
		at = now()
	}
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET done_at=? WHERE id=?`, at, sessionID)
	return err
}

// States of a thread that did not start yet.
const (
	StartSuggested = "suggested"
	StartWaiting   = "waiting"
)

// ProjectStart is a thread that did not start yet.
type ProjectStart struct {
	ID        string          `json:"id"`
	ProjectID string          `json:"-"`
	State     string          `json:"state"`
	Title     string          `json:"title"`
	Task      string          `json:"task"`
	Spec      json.RawMessage `json:"spec"`
	Why       string          `json:"why,omitempty"`
	CreatedAt string          `json:"created_at"`
}

const startCols = `id, project_id, state, title, task, spec, why, created_at`

func scanStart(r interface{ Scan(...any) error }) (*ProjectStart, error) {
	var t ProjectStart
	var spec string
	err := r.Scan(&t.ID, &t.ProjectID, &t.State, &t.Title, &t.Task, &spec, &t.Why, &t.CreatedAt)
	t.Spec = json.RawMessage(spec)
	return &t, mapErr(err)
}

// PutProjectStart adds a thread that waits, or changes what it waits for.
func (s *Store) PutProjectStart(ctx context.Context, t *ProjectStart) error {
	if t.CreatedAt == "" {
		t.CreatedAt = now()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO project_starts (`+startCols+`) VALUES (?,?,?,?,?,?,?,?)
		ON CONFLICT (id) DO UPDATE SET state=excluded.state, why=excluded.why`,
		t.ID, t.ProjectID, t.State, t.Title, t.Task, string(t.Spec), t.Why, t.CreatedAt)
	return mapErr(err)
}

// ListProjectStarts lists the threads of a project that did not start yet, the
// oldest first.
func (s *Store) ListProjectStarts(ctx context.Context, projectID string) ([]*ProjectStart, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+startCols+` FROM project_starts WHERE project_id=? ORDER BY created_at, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*ProjectStart{}
	for rows.Next() {
		t, err := scanStart(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TakeProjectStart removes and returns a thread that did not start yet. Only
// one caller gets it.
func (s *Store) TakeProjectStart(ctx context.Context, projectID, id string) (*ProjectStart, error) {
	return scanStart(s.db.QueryRowContext(ctx, `DELETE FROM project_starts WHERE project_id=? AND id=? RETURNING `+startCols, projectID, id))
}

// ProjectUpdate is something that a project's conversation is to be told.
type ProjectUpdate struct {
	ID        int64  `json:"-"`
	ProjectID string `json:"-"`
	SessionID string `json:"session_id,omitempty"`
	Title     string `json:"title"`
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	ByUser    bool   `json:"by_user,omitempty"`
}

// AddProjectUpdate adds an update. A newer one of the same thread and kind
// takes the place of the last.
func (s *Store) AddProjectUpdate(ctx context.Context, u *ProjectUpdate) error {
	return s.Tx(ctx, func(tx *tx) error {
		if u.SessionID != "" {
			if _, err := tx.ExecContext(ctx, `DELETE FROM project_updates WHERE project_id=? AND session_id=? AND kind=?`, u.ProjectID, u.SessionID, u.Kind); err != nil {
				return err
			}
		}
		return tx.QueryRowContext(ctx, `INSERT INTO project_updates (project_id, session_id, title, kind, text, by_user, created_at) VALUES (?,?,?,?,?,?,?) RETURNING id`,
			u.ProjectID, u.SessionID, u.Title, u.Kind, u.Text, u.ByUser, now()).Scan(&u.ID)
	})
}

// ListProjectUpdates lists the updates that a project's conversation has not
// been told, the oldest first.
func (s *Store) ListProjectUpdates(ctx context.Context, projectID string) ([]*ProjectUpdate, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, project_id, session_id, title, kind, text, by_user FROM project_updates WHERE project_id=? ORDER BY id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*ProjectUpdate
	for rows.Next() {
		var u ProjectUpdate
		if err := rows.Scan(&u.ID, &u.ProjectID, &u.SessionID, &u.Title, &u.Kind, &u.Text, &u.ByUser); err != nil {
			return nil, err
		}
		out = append(out, &u)
	}
	return out, rows.Err()
}

// DropProjectUpdate forgets an update that was told.
func (s *Store) DropProjectUpdate(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM project_updates WHERE id=?`, id)
	return err
}

// ProjectFile is a file that all threads of a project get.
type ProjectFile struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Size      int    `json:"size"`
	SessionID string `json:"session_id,omitempty"` // the thread it came from
	UpdatedAt string `json:"updated_at"`
	Data      []byte `json:"-"`
}

// PutProjectFile adds a file to a project, in place of one of the same name.
func (s *Store) PutProjectFile(ctx context.Context, projectID string, f *ProjectFile) error {
	f.UpdatedAt = now()
	return s.db.QueryRowContext(ctx, `INSERT INTO project_files (id, project_id, name, session_id, data, updated_at) VALUES (?,?,?,?,?,?)
		ON CONFLICT (project_id, name) DO UPDATE SET id=excluded.id, session_id=excluded.session_id, data=excluded.data, updated_at=excluded.updated_at RETURNING id`,
		f.ID, projectID, f.Name, f.SessionID, f.Data, f.UpdatedAt).Scan(&f.ID)
}

// ListProjectFiles lists a project's files by name, without their data.
func (s *Store) ListProjectFiles(ctx context.Context, projectID string) ([]*ProjectFile, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, length(data), session_id, updated_at FROM project_files WHERE project_id=? ORDER BY name`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*ProjectFile{}
	for rows.Next() {
		var f ProjectFile
		if err := rows.Scan(&f.ID, &f.Name, &f.Size, &f.SessionID, &f.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, &f)
	}
	return out, rows.Err()
}

// GetProjectFile loads a file of a project.
func (s *Store) GetProjectFile(ctx context.Context, projectID, id string) (*ProjectFile, error) {
	f := &ProjectFile{ID: id}
	err := s.db.QueryRowContext(ctx, `SELECT name, data, session_id, updated_at FROM project_files WHERE project_id=? AND id=?`, projectID, id).Scan(&f.Name, &f.Data, &f.SessionID, &f.UpdatedAt)
	f.Size = len(f.Data)
	return f, mapErr(err)
}

// DeleteProjectFile removes a file from a project.
func (s *Store) DeleteProjectFile(ctx context.Context, projectID, id string) error {
	r, err := s.db.ExecContext(ctx, `DELETE FROM project_files WHERE project_id=? AND id=?`, projectID, id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
