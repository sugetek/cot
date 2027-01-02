package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/sugetek/cot/internal/proto"
)

// Session states.
const (
	SessionStarting = "starting"
	SessionIdle     = "idle"
	SessionRunning  = "running"
	SessionWaiting  = "waiting_permission"
	SessionEnded    = "ended"
)

// What a session is in its project.
const (
	RoleThread      = proto.RoleThread
	RoleCoordinator = proto.RoleCoordinator
)

// Where a session's title comes from.
const (
	TitlePrompt = "prompt" // the start of the first message, until there is a better one
	TitleAgent  = "agent"
	TitleUser   = "user" // or the name of the automation
)

// Session is a conversation with one harness in one sandbox.
type Session struct {
	ID                string          `json:"id"`
	SandboxID         string          `json:"sandbox_id"`
	Sandbox           string          `json:"sandbox"`          // sandbox name
	Environment       string          `json:"environment"`      // its name; "" if deleted
	Folder            string          `json:"folder,omitempty"` // a local session's folder on this machine
	WorkspaceStatus   string          `json:"workspace_status"` // the sandbox's status
	OwnerUserID       string          `json:"owner_user_id"`
	HarnessID         string          `json:"harness"`
	Title             string          `json:"title"`
	TitleSource       string          `json:"-"` // TitlePrompt, TitleAgent or TitleUser
	Cwd               string          `json:"cwd"`
	Repos             []string        `json:"repos,omitempty"` // the picked repositories by name, in pick order
	Status            string          `json:"status"`
	AgentRef          string          `json:"-"`
	AgentAckedSeq     int64           `json:"-"`
	ProviderSessionID string          `json:"provider_session_id,omitempty"`
	Modes             json.RawMessage `json:"modes,omitempty"`
	ModeID            string          `json:"mode_id,omitempty"`
	// Config is the harness's ACP config options (model, effort, ...).
	Config json.RawMessage `json:"config,omitempty"`
	// Picks are the config values the user chose, kept across restarts.
	Picks map[string]string `json:"-"`
	// Usage is the last reported context usage ({used, size} in tokens).
	Usage json.RawMessage `json:"usage,omitempty"`
	// Changes are the last known totals ({files, additions, deletions}).
	Changes json.RawMessage `json:"changes,omitempty"`
	// Queue are messages that wait to be sent. Lists of sessions omit it.
	Queue []QueuedMessage `json:"queue,omitempty"`
	// Follows are the pull requests it follows. Lists of sessions omit them.
	Follows []Follow `json:"follows,omitempty"`
	// Unread is set when the agent finished since the user last looked.
	Unread bool `json:"unread,omitempty"`
	// Branch is the name for branches Cot creates for this session.
	Branch    string `json:"-"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	// ActiveAt is when something last happened in the conversation.
	ActiveAt string `json:"active_at"`
	// Step is what the agent does or asks for right now.
	Step string `json:"step,omitempty"`
	// Failure is why it did not start, or why its last turn failed, in a line.
	// It is empty again once the agent works.
	Failure string `json:"failure,omitempty"`
	// BriefAfter is set when the agent has not seen the events after this
	// one, because it took over from another agent.
	BriefAfter *int64 `json:"-"`
	// Moved is set when the session went on elsewhere. This copy is then only
	// for reading.
	Moved *Moved `json:"moved,omitempty"`
	// ForkedFrom is the session this one was forked from. It may be deleted.
	ForkedFrom string `json:"forked_from,omitempty"`
	// AutomationID is the automation whose run this is, while that exists. The
	// UI lists such a session under the automation only.
	AutomationID string `json:"automation_id,omitempty"`
	// ProjectID is the project it belongs to, while that exists, and
	// ProjectRole what it is there. The UI lists it in the project only.
	ProjectID   string `json:"project_id,omitempty"`
	ProjectRole string `json:"project_role,omitempty"`
	// Needs is what a thread asks the user, in a line.
	Needs string `json:"needs,omitempty"`
	// Member is set for who works in its project without owning it.
	Member bool `json:"member,omitempty"`
	// DoneAt is when a thread's work was finished for good.
	DoneAt string `json:"done_at,omitempty"`
	// Learning says whether Cot may learn from it by itself: "on" or "off" as
	// the user chose, "" if it never does.
	Learning string `json:"learning,omitempty"`
}

const sessCols = `e.id, e.sandbox_id, x.name, coalesce(t.name, ''), x.folder, x.status, e.owner_user_id, e.harness_id, e.title, e.title_source, e.cwd, e.status, e.agent_ref, e.agent_acked_seq, e.provider_session_id, e.modes_json, e.mode_id, e.config_json, e.picks_json, e.usage_json, e.changes_json, e.unread, e.branch, e.created_at, e.updated_at, e.active_at, e.step, e.brief_after, e.moved_json, e.forked_from, coalesce(a.id, ''), e.no_learning, e.memory_read_only AND NOT coalesce(a.learns, FALSE), e.failure,
	coalesce(p.id, ''), CASE WHEN p.id IS NULL THEN '' ELSE e.project_role END, e.needs, e.done_at, `
const sessFrom = ` FROM sessions e JOIN sandboxes x ON x.id = e.sandbox_id
	LEFT JOIN environments t ON t.id = x.environment_id
	LEFT JOIN automations a ON a.id = e.automation_id
	LEFT JOIN projects p ON p.id = e.project_id`

// selectSessions begins a query for scanSessions. Its last column is the
// picked repositories, as a JSON list of [url, path].
func (s *Store) selectSessions() string {
	list := `json_group_array(json_array(r.url, r.path) ORDER BY r.position)`
	if s.db.pg {
		list = `json_agg(json_build_array(r.url, r.path) ORDER BY r.position)::text`
	}
	return `SELECT ` + sessCols + `(SELECT coalesce(` + list + `, '[]') FROM session_repos r WHERE r.session_id = e.id AND r.picked)` + sessFrom
}

func scanSessions(rows *sql.Rows) ([]*Session, error) {
	defer rows.Close()
	var out []*Session
	for rows.Next() {
		var e Session
		var modes, config, picks, usage, changes, repos, moved string
		var noLearning, never bool
		if err := rows.Scan(&e.ID, &e.SandboxID, &e.Sandbox, &e.Environment, &e.Folder, &e.WorkspaceStatus, &e.OwnerUserID, &e.HarnessID, &e.Title, &e.TitleSource, &e.Cwd, &e.Status, &e.AgentRef, &e.AgentAckedSeq,
			&e.ProviderSessionID, &modes, &e.ModeID, &config, &picks, &usage, &changes, &e.Unread, &e.Branch, &e.CreatedAt, &e.UpdatedAt, &e.ActiveAt, &e.Step, &e.BriefAfter, &moved, &e.ForkedFrom, &e.AutomationID, &noLearning, &never, &e.Failure, &e.ProjectID, &e.ProjectRole, &e.Needs, &e.DoneAt, &repos); err != nil {
			return nil, err
		}
		if modes != "" {
			e.Modes = json.RawMessage(modes)
		}
		if moved != "" {
			e.Moved = &Moved{}
			if err := json.Unmarshal([]byte(moved), e.Moved); err != nil {
				return nil, err
			}
		}
		if !never && e.Folder == "" && e.Moved == nil {
			if e.Learning = "on"; noLearning {
				e.Learning = "off"
			}
		}
		raw := func(s string) json.RawMessage {
			if s == "" {
				return nil
			}
			return json.RawMessage(s)
		}
		e.Config, e.Usage, e.Changes = raw(config), raw(usage), raw(changes)
		if picks != "" {
			_ = json.Unmarshal([]byte(picks), &e.Picks)
		}
		var picked [][2]string
		_ = json.Unmarshal([]byte(repos), &picked)
		for _, r := range picked {
			e.Repos = append(e.Repos, repoName(r[0], r[1]))
		}
		out = append(out, &e)
	}
	return out, rows.Err()
}

// repoName is how people call a repository: "owner/name", or its folder. The
// rest of the URL stays out, as it may hold a login.
func repoName(remote, dir string) string {
	if u, err := url.Parse(remote); err == nil && u.Host != "" {
		if n := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git"); n != "" {
			return n
		}
	}
	return path.Base(dir)
}

// CreateSession inserts a session.
func (s *Store) CreateSession(ctx context.Context, e *Session) error {
	e.CreatedAt = now()
	e.UpdatedAt, e.ActiveAt = e.CreatedAt, e.CreatedAt
	if e.TitleSource == "" {
		e.TitleSource = TitlePrompt
	}
	picks := ""
	if len(e.Picks) > 0 {
		b, _ := json.Marshal(e.Picks)
		picks = string(b)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (id, sandbox_id, owner_user_id, harness_id, title, title_source, cwd, status, agent_ref, created_at, updated_at, active_at, mode_id, picks_json, branch, forked_from, automation_id, project_id, project_role)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, e.ID, e.SandboxID, e.OwnerUserID, e.HarnessID, e.Title, e.TitleSource, e.Cwd, e.Status, e.AgentRef, e.CreatedAt, e.UpdatedAt, e.ActiveAt, e.ModeID, picks, e.Branch, e.ForkedFrom, e.AutomationID, e.ProjectID, e.ProjectRole)
	return mapErr(err)
}

// GetSession loads a session by id.
func (s *Store) GetSession(ctx context.Context, id string) (*Session, error) {
	rows, err := s.db.QueryContext(ctx, s.selectSessions()+` WHERE e.id=?`, id)
	if err != nil {
		return nil, err
	}
	out, err := scanSessions(rows)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	if out[0].Queue, err = s.ListQueue(ctx, id); err != nil {
		return out[0], err
	}
	out[0].Follows, err = s.ListFollows(ctx, id)
	return out[0], err
}

// ListSessions lists the sessions of a sandbox ("" = all), newest first.
func (s *Store) ListSessions(ctx context.Context, sandboxID string) ([]*Session, error) {
	q := s.selectSessions()
	var args []any
	if sandboxID != "" {
		q += ` WHERE e.sandbox_id=?`
		args = append(args, sandboxID)
	}
	rows, err := s.db.QueryContext(ctx, q+` ORDER BY e.updated_at DESC`, args...)
	if err != nil {
		return nil, err
	}
	return scanSessions(rows)
}

// ListSessionsOfOwner lists a user's sessions in all sandboxes, the last active
// first.
func (s *Store) ListSessionsOfOwner(ctx context.Context, owner string) ([]*Session, error) {
	rows, err := s.db.QueryContext(ctx, s.selectSessions()+` WHERE e.owner_user_id=? ORDER BY e.active_at DESC`, owner)
	if err != nil {
		return nil, err
	}
	return scanSessions(rows)
}

// ListSessionsOfRepo lists the sessions that may have to do with a GitHub
// repository (owner/name, in any case): they picked it, changed it or follow a
// pull request of it. The caller has to look closer, as it may find too many.
func (s *Store) ListSessionsOfRepo(ctx context.Context, repo string) ([]*Session, error) {
	repo = strings.ToLower(repo)
	rows, err := s.db.QueryContext(ctx, s.selectSessions()+` WHERE lower(e.changes_json) LIKE ?
		OR EXISTS (SELECT 1 FROM session_follows f WHERE f.session_id = e.id AND lower(f.repo) = ?)
		OR EXISTS (SELECT 1 FROM session_repos g WHERE g.session_id = e.id AND lower(g.url) LIKE ?)`,
		`%"`+repo+`"%`, repo, `%github.com/`+repo+`%`)
	if err != nil {
		return nil, err
	}
	return scanSessions(rows)
}

// SessionUpdate changes selected session columns; nil fields are kept.
type SessionUpdate struct {
	Status            *string
	AgentRef          *string
	ProviderSessionID *string
	Modes             json.RawMessage
	ModeID            *string
	Cwd               *string
	Config            json.RawMessage
	Picks             map[string]string
	Usage             json.RawMessage
	Step              *string
	Failure           *string
}

// UpdateSession applies u. Setting AgentRef resets the acked seq.
func (s *Store) UpdateSession(ctx context.Context, id string, u SessionUpdate) error {
	q := `UPDATE sessions SET updated_at=?`
	args := []any{now()}
	set := func(col string, v any) {
		q += `, ` + col + `=?`
		args = append(args, v)
	}
	if u.Status != nil {
		set("status", *u.Status)
	}
	if u.AgentRef != nil {
		set("agent_ref", *u.AgentRef)
		set("agent_acked_seq", 0)
	}
	if u.ProviderSessionID != nil {
		set("provider_session_id", *u.ProviderSessionID)
	}
	if u.Modes != nil {
		set("modes_json", string(u.Modes))
	}
	if u.ModeID != nil {
		set("mode_id", *u.ModeID)
	}
	if u.Cwd != nil {
		set("cwd", *u.Cwd)
	}
	if u.Config != nil {
		set("config_json", string(u.Config))
	}
	if u.Picks != nil {
		b, _ := json.Marshal(u.Picks)
		set("picks_json", string(b))
	}
	if u.Usage != nil {
		set("usage_json", string(u.Usage))
	}
	if u.Step != nil {
		set("step", *u.Step)
	}
	if u.Failure != nil {
		set("failure", *u.Failure)
	}
	_, err := s.db.ExecContext(ctx, q+` WHERE id=?`, append(args, id)...)
	return err
}

// SwitchSessionAgent makes harness to the agent of an ended session. It keeps
// what the agent so far had for when the session switches back, and restores
// what to had, if it was here before.
func (s *Store) SwitchSessionAgent(ctx context.Context, id, to string) error {
	return s.Tx(ctx, func(tx *tx) error {
		if err := tx.lock(ctx, "sessions", id); err != nil {
			return err
		}
		var from, provider, picks string
		var brief sql.NullInt64
		var last int64
		err := tx.QueryRowContext(ctx, `SELECT harness_id, provider_session_id, picks_json, brief_after,
			(SELECT coalesce(max(id), 0) FROM session_events WHERE session_id = sessions.id) FROM sessions WHERE id=?`, id).
			Scan(&from, &provider, &picks, &brief, &last)
		if err != nil {
			return mapErr(err)
		}
		seen := last
		if brief.Valid {
			seen = brief.Int64 // it never got the summary
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO session_agents (session_id, harness_id, provider_session_id, picks_json, seen_event) VALUES (?,?,?,?,?)
			ON CONFLICT (session_id, harness_id) DO UPDATE SET provider_session_id=excluded.provider_session_id,
			picks_json=excluded.picks_json, seen_event=excluded.seen_event`, id, from, provider, picks, seen); err != nil {
			return err
		}
		provider, picks, seen = "", "", 0
		err = tx.QueryRowContext(ctx, `SELECT provider_session_id, picks_json, seen_event FROM session_agents WHERE session_id=? AND harness_id=?`, id, to).
			Scan(&provider, &picks, &seen)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE sessions SET harness_id=?, provider_session_id=?, picks_json=?, modes_json='', config_json='', usage_json='',
			brief_after=?, status='ended', updated_at=? WHERE id=?`, to, provider, picks, seen, now(), id)
		return err
	})
}

// BriefFromStart makes a pending summary cover the whole session: the agent
// came back but could not resume its conversation.
func (s *Store) BriefFromStart(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET brief_after=0 WHERE id=? AND brief_after > 0`, id)
	return err
}

// BriefSent records that the agent is up to date.
func (s *Store) BriefSent(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET brief_after=NULL WHERE id=?`, id)
	return err
}

// EndSessionsOfSandbox marks a sandbox's live sessions ended and returns
// their ids.
func (s *Store) EndSessionsOfSandbox(ctx context.Context, sandboxID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM sessions WHERE sandbox_id=? AND status != 'ended'`, sandboxID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	_, err = s.db.ExecContext(ctx, `UPDATE sessions SET status='ended', updated_at=? WHERE sandbox_id=? AND status != 'ended'`, now(), sandboxID)
	return ids, err
}

// DeleteSession deletes a session and its events.
func (s *Store) DeleteSession(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id=?`, id)
	return err
}

// SessionEvent is a stored session event.
type SessionEvent struct {
	ID       int64           `json:"id"`
	AgentRef string          `json:"-"`
	AgentSeq int64           `json:"-"`
	TS       string          `json:"ts"`
	Kind     string          `json:"kind"`
	Payload  json.RawMessage `json:"payload,omitempty"`
}

// activeKinds are the events that move a session up in the user's list. Not
// every step of the agent: the list would never hold still.
var activeKinds = []string{proto.KindUserMessage, proto.KindPermissionReq, proto.KindTurnCompleted, proto.KindTurnFailed}

// AppendSessionEvent stores an event. Agent events (agentSeq > 0) are
// deduplicated by (agent_ref, agent_seq) and advance the session's acked seq
// in the same transaction; a duplicate returns id 0 and no error.
func (s *Store) AppendSessionEvent(ctx context.Context, sessionID string, ev *SessionEvent) error {
	return s.Tx(ctx, func(tx *tx) error {
		// Events must commit in the order of their ids: a client that has seen
		// one asks only for later ones.
		if err := tx.lock(ctx, "sessions", sessionID); err != nil {
			return err
		}
		var seq any
		if ev.AgentSeq > 0 {
			seq = ev.AgentSeq
		}
		if ev.TS == "" {
			ev.TS = now()
		}
		ev.ID = 0
		err := tx.QueryRowContext(ctx, `INSERT INTO session_events (session_id, agent_ref, agent_seq, ts, kind, payload_json) VALUES (?,?,?,?,?,?)
			ON CONFLICT (session_id, agent_ref, agent_seq) DO NOTHING RETURNING id`, sessionID, ev.AgentRef, seq, ev.TS, ev.Kind, string(ev.Payload)).Scan(&ev.ID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if ev.ID != 0 && slices.Contains(activeKinds, ev.Kind) {
			if _, err := tx.ExecContext(ctx, `UPDATE sessions SET active_at=? WHERE id=?`, now(), sessionID); err != nil {
				return err
			}
		}
		if ev.AgentSeq > 0 {
			_, err = tx.ExecContext(ctx, `UPDATE sessions SET agent_acked_seq=CASE WHEN agent_acked_seq < ? THEN ? ELSE agent_acked_seq END, updated_at=? WHERE id=? AND agent_ref=?`, ev.AgentSeq, ev.AgentSeq, now(), sessionID, ev.AgentRef)
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE sessions SET updated_at=? WHERE id=?`, now(), sessionID)
		return err
	})
}

// ListSessionEvents returns events with id > after, oldest first.
func (s *Store) ListSessionEvents(ctx context.Context, sessionID string, after int64, limit int) ([]*SessionEvent, error) {
	if limit <= 0 {
		limit = 100000
	}
	return s.sessionEvents(ctx, `session_id=? AND id>? ORDER BY id LIMIT ?`, sessionID, after, limit)
}

// TurnPermissionEvents returns the events about permissions since the
// session's last turn began, oldest first.
func (s *Store) TurnPermissionEvents(ctx context.Context, sessionID string) ([]*SessionEvent, error) {
	return s.sessionEvents(ctx, `session_id=? AND kind IN (?,?,?) AND id > (SELECT coalesce(max(id), 0) FROM session_events WHERE session_id=? AND kind=?) ORDER BY id`,
		sessionID, proto.KindPermissionReq, proto.KindPermissionAsk, proto.KindPermissionRes, sessionID, proto.KindTurnStarted)
}

// LastSessionEvents returns the last n events of a kind, oldest first.
func (s *Store) LastSessionEvents(ctx context.Context, sessionID, kind string, n int) ([]*SessionEvent, error) {
	out, err := s.sessionEvents(ctx, `session_id=? AND kind=? ORDER BY id DESC LIMIT ?`, sessionID, kind, n)
	slices.Reverse(out)
	return out, err
}

func (s *Store) sessionEvents(ctx context.Context, where string, args ...any) ([]*SessionEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, agent_ref, coalesce(agent_seq, 0), ts, kind, payload_json FROM session_events WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*SessionEvent
	for rows.Next() {
		var e SessionEvent
		var p string
		if err := rows.Scan(&e.ID, &e.AgentRef, &e.AgentSeq, &e.TS, &e.Kind, &p); err != nil {
			return nil, err
		}
		if p != "" {
			e.Payload = json.RawMessage(p)
		}
		out = append(out, &e)
	}
	return out, rows.Err()
}

// SetSandboxAgentToken stores a sandbox's agent token.
func (s *Store) SetSandboxAgentToken(ctx context.Context, id, token string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sandboxes SET agent_token=? WHERE id=?`, token, id)
	return err
}

// SandboxAgentToken returns a sandbox's agent token.
func (s *Store) SandboxAgentToken(ctx context.Context, id string) (string, error) {
	var tok string
	err := s.db.QueryRowContext(ctx, `SELECT agent_token FROM sandboxes WHERE id=?`, id).Scan(&tok)
	return tok, mapErr(err)
}

// GetSandboxByID loads a sandbox by id.
func (s *Store) GetSandboxByID(ctx context.Context, id string) (*Sandbox, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+sbxCols+sbxFrom+` WHERE x.id=?`, id)
	if err != nil {
		return nil, err
	}
	out, err := scanSandboxes(rows)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return out[0], nil
}

// PermissionEvent returns the payload of a session's permission.requested or
// permission.resolved event for a request.
func (s *Store) PermissionEvent(ctx context.Context, sessionID, kind, requestID string) (json.RawMessage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT payload_json FROM session_events WHERE session_id=? AND kind=? ORDER BY id DESC`, sessionID, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		// Not in SQL: Postgres cannot read JSON that has a \u0000 in it.
		var v struct {
			RequestID string `json:"request_id"`
		}
		if json.Unmarshal([]byte(p), &v) == nil && v.RequestID == requestID {
			return json.RawMessage(p), nil
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return nil, ErrNotFound
}
