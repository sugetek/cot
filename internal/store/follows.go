package store

import "context"

// Follow is a pull request that a session follows.
type Follow struct {
	SessionID string `json:"-"`
	Repo      string `json:"repo"` // owner/name on GitHub
	Number    int    `json:"number"`
	// ToldSHA is the last commit whose failed checks the session was told
	// about, and Attempts how many there were since the checks last passed.
	ToldSHA  string `json:"-"`
	Attempts int    `json:"-"`
	// Misses counts lookups or messages in a row that did not work.
	Misses int `json:"-"`
}

// AddFollow makes a session follow a pull request. It changes nothing if the
// session does already.
func (s *Store) AddFollow(ctx context.Context, f Follow) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO session_follows (session_id, repo, number) VALUES (?,?,?) ON CONFLICT DO NOTHING`, f.SessionID, f.Repo, f.Number)
	return err
}

// DeleteFollow reports whether the session followed the pull request.
func (s *Store) DeleteFollow(ctx context.Context, f Follow) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM session_follows WHERE session_id=? AND repo=? AND number=?`, f.SessionID, f.Repo, f.Number)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ListFollows lists what a session follows, or all sessions if it is "".
func (s *Store) ListFollows(ctx context.Context, sessionID string) ([]Follow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT session_id, repo, number, told_sha, attempts, misses FROM session_follows
		WHERE ?1='' OR session_id=?1 ORDER BY session_id, repo, number`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Follow
	for rows.Next() {
		var f Follow
		if err := rows.Scan(&f.SessionID, &f.Repo, &f.Number, &f.ToldSHA, &f.Attempts, &f.Misses); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// UpdateFollow stores the progress of f, if the session still follows it.
func (s *Store) UpdateFollow(ctx context.Context, f Follow) error {
	_, err := s.db.ExecContext(ctx, `UPDATE session_follows SET told_sha=?, attempts=?, misses=? WHERE session_id=? AND repo=? AND number=?`,
		f.ToldSHA, f.Attempts, f.Misses, f.SessionID, f.Repo, f.Number)
	return err
}
