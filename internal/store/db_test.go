package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/store/pgtest"
)

func TestRebind(t *testing.T) {
	for q, want := range map[string]string{
		`a=? AND b='?' AND c=?`:    `a=$1 AND b='?' AND c=$2`,
		`(?1, ?2, ?1) || 'it''s?'`: `($1, $2, $1) || 'it''s?'`,
	} {
		if got := rebind(q); got != want {
			t.Errorf("%s: %s", q, got)
		}
	}
}

func TestBadDatabaseURL(t *testing.T) {
	_, err := OpenPostgres(context.Background(), "postgres://cot:hun%ter2@db:5432/cot")
	if err == nil || strings.Contains(err.Error(), "ter2") {
		t.Fatalf("%v", err)
	}
}

// seedSession adds a session "s" of alice's, who may run any number.
func seedSession(t *testing.T, s *Store) {
	t.Helper()
	seed(t, s)
	ctx := context.Background()
	if err := s.CreateSandbox(ctx, &Sandbox{ID: "x", EnvironmentID: "t1", RunnerID: "local", OwnerUserID: "alice", Name: "x", DriverRef: "sbx-x", Status: SandboxStopped, LimitsJSON: "{}", Managed: true}, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateSession(ctx, &Session{ID: "s", SandboxID: "x", OwnerUserID: "alice", HarnessID: "echo", Status: SessionIdle}); err != nil {
		t.Fatal(err)
	}
}

func TestSessionEvents(t *testing.T) {
	s := open(t)
	seedSession(t, s)
	ctx := context.Background()
	add := func(ref string, seq int64, kind, payload string) int64 {
		t.Helper()
		ev := &SessionEvent{ID: 99, AgentRef: ref, AgentSeq: seq, Kind: kind, Payload: json.RawMessage(payload)}
		if err := s.AppendSessionEvent(ctx, "s", ev); err != nil {
			t.Fatal(err)
		}
		return ev.ID
	}
	ref := "a"
	if err := s.UpdateSession(ctx, "s", SessionUpdate{AgentRef: &ref}); err != nil {
		t.Fatal(err)
	}
	first := add("a", 2, proto.KindPermissionReq, `{"request_id":"r1","text":"a\u0000b"}`)
	if again := add("a", 2, proto.KindPermissionReq, `{}`); again != 0 {
		t.Fatalf("a duplicate got id %d", again)
	}
	add("a", 1, proto.KindPermissionReq, `{"request_id":"r2"}`)
	add("", 0, proto.KindSystemNotice, "")
	if last := add("", 0, proto.KindSystemNotice, ""); last <= first {
		t.Fatalf("ids do not grow: %d after %d", last, first)
	}
	if evs, err := s.ListSessionEvents(ctx, "s", first, 0); err != nil || len(evs) != 3 {
		t.Fatalf("%+v %v", evs, err)
	}
	if e, err := s.GetSession(ctx, "s"); err != nil || e.AgentAckedSeq != 2 {
		t.Fatalf("acked %+v %v", e, err)
	}
	if p, err := s.PermissionEvent(ctx, "s", proto.KindPermissionReq, "r1"); err != nil || !strings.Contains(string(p), "r1") {
		t.Fatalf("%s %v", p, err)
	}
	if _, err := s.PermissionEvent(ctx, "s", proto.KindPermissionReq, "r3"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("%v", err)
	}
}

func TestSessionRepos(t *testing.T) {
	s := open(t)
	seedSession(t, s)
	ctx := context.Background()
	for i, r := range []SessionRepo{
		{Position: 2, Picked: true, URL: "https://github.com/o/two.git", Path: "/w/two"},
		{Position: 1, Picked: true, Path: "/w/one", Ready: true},
		{Position: 3, Path: "/w/three"},
	} {
		if err := s.PutSessionRepo(ctx, "s", r); err != nil {
			t.Fatal(i, err)
		}
	}
	e, err := s.GetSession(ctx, "s")
	if err != nil || !slices.Equal(e.Repos, []string{"one", "o/two"}) {
		t.Fatalf("%+v %v", e, err)
	}
	if l, err := s.ListSessionsOfOwner(ctx, "alice"); err != nil || len(l) != 1 || len(l[0].Repos) != 2 {
		t.Fatalf("%+v %v", l, err)
	}
}

func TestMoveAndSwitch(t *testing.T) {
	s := open(t)
	seedSession(t, s)
	ctx := context.Background()
	last, err := s.ImportIntoSession(ctx, "s", Import{
		Events: []*SessionEvent{{TS: now(), Kind: proto.KindUserMessage, Payload: json.RawMessage(`{}`)}},
		Images: []Image{{ID: "i", MimeType: "image/png", Data: []byte{0, 255}}}, Files: []Attachment{{ID: "f", Name: "a.pdf", Data: []byte{0, 255}}}, Dir: "d", Bundle: []byte{0, 1},
	})
	if err != nil || last == 0 {
		t.Fatal(last, err)
	}
	if dir, b, err := s.PendingImport(ctx, "s"); err != nil || dir != "d" || len(b) != 2 {
		t.Fatal(dir, b, err)
	}
	if i, err := s.GetImage(ctx, "s", "i"); err != nil || string(i.Data) != "\x00\xff" {
		t.Fatal(i, err)
	}
	if f, err := s.GetAttachment(ctx, "s", "f"); err != nil || f.Name != "a.pdf" || f.Size != 2 || string(f.Data) != "\x00\xff" {
		t.Fatal(f, err)
	}
	if err := s.SwitchSessionAgent(ctx, "s", "claude"); err != nil {
		t.Fatal(err)
	}
	if e, err := s.GetSession(ctx, "s"); err != nil || e.HarnessID != "claude" || e.BriefAfter == nil {
		t.Fatalf("%+v %v", e, err)
	}
	if err := s.DeleteSandbox(ctx, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetSession(ctx, "s"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the session outlives its sandbox: %v", err)
	}
}

func TestFollowsAndSlackThreads(t *testing.T) {
	s := open(t)
	seedSession(t, s)
	ctx := context.Background()
	f := Follow{SessionID: "s", Repo: "o/r", Number: 7}
	for range 2 {
		if err := s.AddFollow(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	f.ToldSHA, f.Attempts = "abc", 2
	if err := s.UpdateFollow(ctx, f); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", "s"} {
		if l, err := s.ListFollows(ctx, id); err != nil || len(l) != 1 || l[0] != f {
			t.Fatalf("%q: %+v %v", id, l, err)
		}
	}
	if err := s.PutAutomation(ctx, &Automation{ID: "a", OwnerID: "alice", Name: "a", Enabled: true, Spec: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSlackThread(ctx, "a", "C", "1.2", "s"); err != nil {
		t.Fatal(err)
	}
	if id, err := s.SlackThreadSession(ctx, "a", "C", "1.2"); err != nil || id != "s" {
		t.Fatal(id, err)
	}
	if err := s.DeleteSession(ctx, "s"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SlackThreadSession(ctx, "a", "C", "1.2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the thread outlives its session: %v", err)
	}
}

func TestListSessionsOfRepo(t *testing.T) {
	s := open(t)
	seedSession(t, s)
	ctx := context.Background()
	has := func(repo string, want int) {
		t.Helper()
		if es, err := s.ListSessionsOfRepo(ctx, repo); err != nil || len(es) != want {
			t.Fatalf("%s: %d sessions, %v", repo, len(es), err)
		}
	}
	has("acme/app", 0)
	if err := s.SetSessionChanges(ctx, "s", []byte(`{"git":[{"github":"Acme/App"}]}`)); err != nil {
		t.Fatal(err)
	}
	has("acme/APP", 1)
	has("acme/ap", 0)
	if err := s.AddFollow(ctx, Follow{SessionID: "s", Repo: "Acme/Lib", Number: 1}); err != nil {
		t.Fatal(err)
	}
	has("acme/lib", 1)
}

// Text that Postgres refuses is stored without what it refuses.
func TestOddText(t *testing.T) {
	s := open(t)
	seedSession(t, s)
	ctx := context.Background()
	if err := s.Enqueue(ctx, "s", QueuedMessage{ID: "m", Text: "a\x00b\xffc", Files: []Attachment{{ID: "f", Name: "a.md", Size: 3}}}); err != nil {
		t.Fatal(err)
	}
	m, err := s.TakeQueued(ctx, "s", "")
	if err != nil || !strings.HasPrefix(m.Text, "a") || !strings.HasSuffix(m.Text, "c") || len(m.Files) != 1 || m.Files[0].Name != "a.md" || m.Files[0].Size != 3 {
		t.Fatalf("%q %v", m.Text, err)
	}
}

// Names sort by bytes, whatever the database's locale is.
func TestSortsByBytes(t *testing.T) {
	s := open(t)
	seed(t, s)
	ctx := context.Background()
	for _, n := range []string{"a-b", "ab", "B"} {
		if err := s.CreateEnvironment(ctx, &Environment{ID: n, Name: n}); err != nil {
			t.Fatal(err)
		}
	}
	envs, err := s.ListEnvironments(ctx)
	var names []string
	for _, e := range envs {
		names = append(names, e.Name)
	}
	if err != nil || !slices.Equal(names, []string{"B", "a-b", "ab", "myapp"}) {
		t.Fatal(names, err)
	}
}

func TestDeletedEnvironmentSecrets(t *testing.T) {
	s := open(t)
	seed(t, s)
	ctx := context.Background()
	for _, x := range []*Secret{{Scope: SecretEnvironment, ScopeID: "t1", Name: "A", Sealed: []byte{1}}, {Scope: SecretTeam, Name: "B", Sealed: []byte{0, 1}}} {
		if err := s.PutSecret(ctx, x); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteEnvironment(ctx, "t1"); err != nil {
		t.Fatal(err)
	}
	if l, err := s.ListSecrets(ctx, "alice"); err != nil || len(l) != 1 || l[0].Name != "B" || len(l[0].Sealed) != 2 {
		t.Fatalf("%+v %v", l, err)
	}
}

func parallel(n int, f func(i int)) {
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() { defer wg.Done(); f(i) }()
	}
	wg.Wait()
}

func TestConcurrentQuota(t *testing.T) {
	s := open(t)
	seed(t, s)
	ctx := context.Background()
	errs := make([]error, 20)
	parallel(len(errs), func(i int) {
		n := fmt.Sprint(i)
		errs[i] = s.CreateSandbox(ctx, &Sandbox{ID: n, RunnerID: "local", OwnerUserID: "alice", Name: n, DriverRef: n, Status: SandboxProvisioning, LimitsJSON: "{}"}, 3)
	})
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if !errors.Is(err, ErrQuota) {
			t.Error(err)
		}
	}
	if ok != 3 {
		t.Fatalf("%d sandboxes with a cap of 3", ok)
	}
}

// Each queued message has its own place, and one caller gets it.
func TestConcurrentQueue(t *testing.T) {
	s := open(t)
	seedSession(t, s)
	ctx := context.Background()
	const n = 20
	parallel(n, func(i int) {
		if err := s.Enqueue(ctx, "s", QueuedMessage{ID: fmt.Sprint(i), Text: "x"}); err != nil {
			t.Error(err)
		}
	})
	q, err := s.ListQueue(ctx, "s")
	if err != nil || len(q) != n {
		t.Fatal(len(q), err)
	}
	for i, m := range q {
		if m.Position != int64(i+1) {
			t.Fatalf("place %d is %d", i+1, m.Position)
		}
	}
	var mu sync.Mutex
	got := map[string]bool{}
	parallel(n, func(int) {
		m, err := s.TakeQueued(ctx, "s", "")
		mu.Lock()
		defer mu.Unlock()
		if err != nil || got[m.ID] {
			t.Errorf("%+v %v", m, err)
		}
		got[m.ID] = true
	})
}

// A client that follows a session by the last id it saw misses nothing.
func TestConcurrentEventsKeepOrder(t *testing.T) {
	s := open(t)
	seedSession(t, s)
	ctx := context.Background()
	const writers, each = 8, 25
	written, done := make(chan struct{}), make(chan struct{})
	seen := 0
	go func() {
		defer close(done)
		var after int64
		for last := false; ; {
			select {
			case <-written:
				last = true // read what is left, once
			default:
			}
			evs, err := s.ListSessionEvents(ctx, "s", after, 0)
			if err != nil {
				t.Error(err)
				return
			}
			for _, e := range evs {
				seen, after = seen+1, e.ID
			}
			if last {
				return
			}
		}
	}()
	parallel(writers, func(int) {
		for range each {
			if err := s.AppendSessionEvent(ctx, "s", &SessionEvent{Kind: proto.KindUserMessage}); err != nil {
				t.Error(err)
			}
		}
	})
	close(written)
	<-done
	if seen != writers*each {
		t.Fatalf("saw %d of %d events", seen, writers*each)
	}
}

func needPostgres(t *testing.T) string {
	t.Helper()
	url := pgtest.URL(t)
	if url == "" {
		t.Skip("needs " + pgtest.Env)
	}
	return url
}

// Two servers that start at once do not migrate at once.
func TestPostgresMigratesOnce(t *testing.T) {
	url := needPostgres(t)
	parallel(4, func(int) {
		s, err := OpenPostgres(context.Background(), url)
		if err != nil {
			t.Error(err)
			return
		}
		s.Close()
	})
}

// The two schemas have the same tables, columns, keys and indexes.
func TestSchemasMatch(t *testing.T) {
	ctx := context.Background()
	pg, err := OpenPostgres(ctx, needPostgres(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()
	lite, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer lite.Close()
	list := func(s *Store, q string) []string {
		t.Helper()
		rows, err := s.db.QueryContext(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				t.Fatal(err)
			}
			out = append(out, v)
		}
		slices.Sort(out)
		return out
	}
	for what, q := range map[string][2]string{
		"columns": {
			`SELECT m.name || '.' || c.name || ' ' || CASE c.type WHEN 'BLOB' THEN 'bytes' WHEN 'INTEGER' THEN 'number' ELSE lower(c.type) END ||
				CASE WHEN c."notnull" OR c.pk > 0 THEN ' not null' ELSE '' END || ' ' || coalesce(c.dflt_value, '')
				FROM sqlite_master m, pragma_table_info(m.name) c WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%'`,
			`SELECT table_name || '.' || column_name || ' ' || CASE data_type WHEN 'bytea' THEN 'bytes' WHEN 'bigint' THEN 'number' WHEN 'boolean' THEN 'number' ELSE data_type END ||
				CASE is_nullable WHEN 'NO' THEN ' not null' ELSE '' END || ' ' ||
				coalesce(CASE column_default WHEN 'true' THEN '1' WHEN 'false' THEN '0' ELSE replace(column_default, '::text', '') END, '')
				FROM information_schema.columns WHERE table_schema = current_schema()`,
		},
		"foreign keys": {
			`SELECT m.name || '.' || f."from" || ' ' || f."table" || ' ' || f.on_delete FROM sqlite_master m, pragma_foreign_key_list(m.name) f WHERE m.type = 'table'`,
			`SELECT c.conrelid::regclass || '.' || a.attname || ' ' || c.confrelid::regclass || ' ' ||
				CASE c.confdeltype WHEN 'c' THEN 'CASCADE' WHEN 'n' THEN 'SET NULL' ELSE 'NO ACTION' END
				FROM pg_constraint c JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
				WHERE c.contype = 'f' AND c.connamespace = current_schema()::regnamespace`,
		},
		"primary and unique keys": {
			`SELECT m.name || ' ' || (SELECT group_concat(name, ',') FROM (SELECT name FROM pragma_index_info(i.name) ORDER BY seqno))
				FROM sqlite_master m, pragma_index_list(m.name) i WHERE m.type = 'table' AND i.origin IN ('pk', 'u')
				UNION ALL SELECT m.name || ' ' || c.name FROM sqlite_master m, pragma_table_info(m.name) c
				WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%' AND c.pk = 1 AND c.type = 'INTEGER'`,
			`SELECT c.conrelid::regclass || ' ' || (SELECT string_agg(a.attname, ',' ORDER BY k.n) FROM unnest(c.conkey) WITH ORDINALITY k(num, n)
				JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.num)
				FROM pg_constraint c WHERE c.contype IN ('p', 'u') AND c.connamespace = current_schema()::regnamespace`,
		},
		"indexes": {
			`SELECT name FROM sqlite_master WHERE type = 'index' AND sql IS NOT NULL`,
			`SELECT i.indexrelid::regclass::text FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
				WHERE c.relnamespace = current_schema()::regnamespace AND NOT EXISTS (SELECT 1 FROM pg_constraint k WHERE k.conindid = i.indexrelid)`,
		},
	} {
		a, b := list(lite, q[0]), list(pg, q[1])
		for _, v := range a {
			if !slices.Contains(b, v) {
				t.Errorf("%s: only in SQLite: %s", what, v)
			}
		}
		for _, v := range b {
			if !slices.Contains(a, v) {
				t.Errorf("%s: only in Postgres: %s", what, v)
			}
		}
	}
	if l := list(pg, `SELECT table_name || '.' || column_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND data_type = 'text' AND collation_name IS DISTINCT FROM 'C' AND table_name <> 'schema_migrations'`); len(l) > 0 {
		t.Errorf(`these need COLLATE "C": %v`, l)
	}
}
