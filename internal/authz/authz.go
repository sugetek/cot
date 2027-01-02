// Package authz is the single authorization policy of cotd (FR-4.4).
//
// Every API handler calls Can before it touches the store or a runner. The
// policy is deliberately small and table-tested (authz_test.go enumerates
// every role × relationship × action cell):
//
//   - Shared with all active users: runners, environments (list, read, use),
//     the harness catalog.
//   - Environment maintainers and admins: edit scripts and egress, delete,
//     manage maintainers.
//   - Strictly the owner: sandboxes (read, shell, start/stop, delete) and
//     their own credentials, alerts and memory. No admin break-glass: an admin entering someone
//     else's sandbox would gain that user's live credentials.
//   - A project's owner and the members they share it with: work in it. Its
//     sessions run as the owner, so members can have agents use the owner's
//     credentials; terminals and settings stay the owner's. No admin override.
//   - Admins only: shared secrets and skills, users, the audit log.
package authz

import (
	"errors"
	"fmt"
	"slices"

	"github.com/sugetek/cot/internal/store"
)

// Action is something a user attempts.
type Action string

const (
	// Shared reads.
	ReadShared Action = "shared.read" // runners, environments, harness catalog

	EnvironmentCreate Action = "environment.create"
	EnvironmentEdit   Action = "environment.edit" // scripts, allowlist, delete, maintainers

	SandboxCreate  Action = "sandbox.create"
	SandboxControl Action = "sandbox.control" // read, shell, start/stop, delete

	CredentialsManage Action = "credentials.manage" // own auth vault, connections, secrets and skills

	AlertsManage Action = "alerts.manage" // which of one's own browsers get alerts

	MemoryManage Action = "memory.manage" // one's own, which agents get

	ProjectManage Action = "project.manage" // settings, sharing, pause, delete
	ProjectUse    Action = "project.use"    // work in it: talk, answer its agents, read its sessions

	SecretsShared Action = "secrets.shared" // set and delete secrets that others get
	SkillsShared  Action = "skills.shared"  // set and delete skills that everyone gets
	MCPShared     Action = "mcp.shared"     // set and delete MCP servers that everyone gets

	DecisionModel Action = "decision_model.manage" // who judges requests in everyone's Auto mode

	UserManage      Action = "user.manage"
	RunnerManage    Action = "runner.manage" // invite, remove and open remote runners
	GitHubAppManage Action = "github_app.manage"
	AuditRead       Action = "audit.read"
	SystemUpdate    Action = "system.update" // see and install new releases of Cot
	SelfRead        Action = "self.read"
)

// Resource is what an action targets.
type Resource struct {
	// Owner is the owning user of a sandbox, or the subject of a credentials
	// action.
	Owner string
	// Maintainers of an environment.
	Maintainers []string
	// Members are the users that a project's owner shares it with.
	Members []string
}

// ErrDenied wraps all denials.
var ErrDenied = errors.New("permission denied")

func deny(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrDenied, fmt.Sprintf(format, a...))
}

// Can returns nil if u may perform a on r.
func Can(u *store.User, a Action, r Resource) error {
	if u == nil {
		return deny("not authenticated")
	}
	if u.Status != store.UserActive {
		return deny("user %s is not active", u.ID)
	}
	admin := u.Role == store.RoleAdmin
	switch a {
	case ReadShared, SelfRead, EnvironmentCreate, SandboxCreate:
		return nil
	case EnvironmentEdit:
		if admin || slices.Contains(r.Maintainers, u.ID) {
			return nil
		}
		return deny("only the environment's maintainers or an admin may do this")
	case SandboxControl, CredentialsManage, AlertsManage, MemoryManage, ProjectManage:
		// No admin override.
		if r.Owner != "" && r.Owner == u.ID {
			return nil
		}
		return deny("only the owner may do this")
	case ProjectUse: // no admin override either
		if r.Owner != "" && r.Owner == u.ID || slices.Contains(r.Members, u.ID) {
			return nil
		}
		return deny("only the project's owner and members may do this")
	case SecretsShared, SkillsShared, MCPShared, DecisionModel, UserManage, RunnerManage, GitHubAppManage, AuditRead, SystemUpdate:
		if admin {
			return nil
		}
		return deny("admin only")
	}
	return deny("unknown action %q", a)
}
