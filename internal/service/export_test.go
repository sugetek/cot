package service

import (
	"path/filepath"
	"testing"

	"github.com/tuanna-hsp/cot/internal/driver/host"
	"github.com/tuanna-hsp/cot/internal/store"
)

// For the tests in package service_test, which can use package api.

// GitServer is a server whose sandboxes run git for real.
type GitServer struct{ g *gitEnvironment }

func NewGitServer(t *testing.T) GitServer                  { return GitServer{newGitEnv(t)} }
func (s GitServer) Svc() *Service                          { return s.g.svc }
func (s GitServer) Alice() *store.User                     { return s.g.alice }
func (s GitServer) Bob() *store.User                       { return s.g.bob }
func (s GitServer) Hub() string                            { return s.g.hub }
func (s GitServer) Sh(script string, dir ...string) string { return s.g.sh(script, dir...) }
func (s GitServer) Wait(id, status string) *store.Session {
	return waitStatus(s.g.t, s.g.env, id, status)
}

// LocalCot is a cotd --local.
type LocalCot struct {
	e *env
	H *host.Runner
}

func NewLocalCot(t *testing.T) LocalCot {
	e, h, _ := localSetup(t)
	root, _ := filepath.EvalSymlinks(t.TempDir()) // a symlink on macOS
	e.svc.Worktrees = filepath.Join(root, "worktrees")
	t.Cleanup(e.svc.Shutdown)
	return LocalCot{e, h}
}
func (l LocalCot) Svc() *Service      { return l.e.svc }
func (l LocalCot) Alice() *store.User { return l.e.alice }
func (l LocalCot) Bob() *store.User   { return l.e.bob }

var WaitEvent = waitEvent
