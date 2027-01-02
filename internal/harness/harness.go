// Package harness is the registry of agent CLIs Cot knows about and of
// their Credential Adapters: how a user's credentials reach a Sandbox.
//
// Claude Code and gh use long-lived tokens (env_token): they log in without
// shared refresh state. Codex mounts its config dir (dir_mount_rw) so ChatGPT
// logins and refreshes persist in the owner's vault.
package harness

import (
	_ "embed" // the install script
	"fmt"
	"slices"
	"sort"
)

// Strategy is how credentials are delivered into a Sandbox.
type Strategy string

const (
	// EnvToken injects a token from the vault into the harness environment,
	// in memory only.
	EnvToken Strategy = "env_token"
	// DirMountRW mounts the vault directory at AuthMountRoot/<harness>
	// (shift=true) and points the CLI at it with ConfigDirEnv.
	DirMountRW Strategy = "dir_mount_rw"
	// CopyInWriteback copies the vault directory in on start and back on stop.
	// Used automatically for DirMountRW when the host can't do idmapped mounts.
	CopyInWriteback Strategy = "copy_in_writeback"
	// None: the harness needs no credentials (the built-in echo agent).
	None Strategy = "none"
)

// AuthMountRoot is the neutral in-sandbox mount point for credentials. It must
// not be under /run or /tmp: both are emptied at boot.
const AuthMountRoot = "/opt/cot/auth"

// InstallScript installs or updates the agents whose IDs are its arguments. It is
// run as root with bash, and knows every Installable harness.
//
//go:embed install-agents.sh
var InstallScript string

// TokenFile is the vault file holding an env_token credential.
const TokenFile = "token"

// Harness describes one agent CLI and its Credential Adapter.
type Harness struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"display_name"`
	Strategy    Strategy `json:"strategy"`
	// TokenEnv is the variable set to the token for EnvToken.
	TokenEnv string `json:"token_env,omitempty"`
	// TokenPrefix is how every valid token starts, when the format is fixed.
	TokenPrefix string `json:"token_prefix,omitempty"`
	// Optional says that the harness also works without the credential.
	Optional bool `json:"optional,omitempty"`
	// KeyEnv and KeyMethod are for agents that take an API key from the variable
	// KeyEnv only after the ACP call authenticate with the method KeyMethod.
	KeyEnv    string `json:"-"`
	KeyMethod string `json:"-"`
	// ConfigDirEnv is the variable pointing the CLI at its config dir for
	// DirMountRW / CopyInWriteback.
	ConfigDirEnv string `json:"config_dir_env,omitempty"`
	// LoginFile is the file in ConfigDirEnv that exists while logged in.
	LoginFile string `json:"-"`
	// Inject puts a placeholder in TokenEnv and has the egress proxy send
	// the token to Egress hosts in its place, so that the token never
	// enters the sandbox. Only for CLIs that send it in a header or query.
	Inject bool `json:"inject,omitempty"`
	// CarryFiles are the files of ConfigDirEnv that a remote runner gets
	// with the login (default: LoginFile). The rest is the CLI's own state.
	CarryFiles []string `json:"-"`
	// LoginHint tells the user how to obtain the credential.
	LoginHint string `json:"login_hint,omitempty"`
	// LoginCmd is the CLI's own sign-in, run in a temporary sandbox. For
	// EnvToken it must print a token that starts with TokenPrefix.
	LoginCmd []string `json:"login_cmd,omitempty"`
	// StatusCmd verifies the credential inside a sandbox (Milestone 2).
	StatusCmd []string `json:"status_cmd,omitempty"`
	// ACPCommand starts the harness's Agent Client Protocol adapter inside a
	// sandbox. Harnesses without one are credentials only (e.g. gh).
	ACPCommand []string `json:"acp_command,omitempty"`
	// SkillsDir is where the agent looks for skills (<name>/SKILL.md) in a
	// sandbox; empty if it has no skills. Cot writes the user's skills there.
	SkillsDir string `json:"skills_dir,omitempty"`
	// Modes are the agent's own modes that fit each of Cot's, the best one
	// first. A mode that is missing runs like ModeAsk: then the agent asks, and
	// Cot answers for the user. ModeAuto is only there if the agent's own auto
	// mode can be relied on.
	Modes map[string][]string `json:"-"`
	// Env is set for the agent's sessions, unless the user's secrets do.
	Env map[string]string `json:"-"`
	// Egress lists the hosts the CLI needs, sign-in included. Sandboxes of
	// environments with an egress allowlist may always reach them.
	Egress []string `json:"egress,omitempty"`
}

// Cot's permission modes, the same for every agent.
const (
	ModeAsk  = "ask"  // the user answers every request
	ModeAuto = "auto" // the agent's own auto mode or Cot's judge, then the user
	ModeYolo = "yolo" // everything is allowed
	ModePlan = "plan" // for agents that have one: plans first, asks like ModeAsk
)

// Mode returns id if it is one of Cot's modes, and else ModeAsk.
func Mode(id string) string {
	switch id {
	case ModeAuto, ModeYolo, ModePlan:
		return id
	}
	return ModeAsk
}

// NativeModes are the agent's modes to run Cot's in.
func (h Harness) NativeModes(mode string) []string {
	if ids := h.Modes[mode]; len(ids) > 0 {
		return ids
	}
	return h.Modes[ModeAsk]
}

// HasAuto reports whether the agent has an auto mode of its own, so that it
// needs no judge.
func (h Harness) HasAuto() bool { return len(h.Modes[ModeAuto]) > 0 }

// OwnAuto reports whether the agent checks requests itself in its mode id:
// then it only asks what it wants a person to decide.
func (h Harness) OwnAuto(id string) bool {
	ids := h.Modes[ModeAuto]
	return len(ids) > 0 && ids[0] == id && !slices.Contains(h.Modes[ModeAsk], id)
}

// ModeOf is the mode of Cot that the agent's mode id, which it took by
// itself, stands for; cur is the session's so far.
func (h Harness) ModeOf(id, cur string) string {
	if ids := h.NativeModes(cur); len(ids) > 0 && ids[0] == id {
		return cur
	}
	for _, m := range []string{ModePlan, ModeAsk, ModeAuto, ModeYolo} {
		if slices.Contains(h.Modes[m], id) {
			return m
		}
	}
	if cur == ModePlan {
		return ModeAsk // such as Claude Code's "accept edits", once its plan is approved
	}
	return cur
}

// openCodeAsks has OpenCode ask before it changes or runs something. By
// default it asks almost nothing. The rules are for the agents it comes with:
// one for all would also undo what the plan agent must not do. Another agent,
// which brings rules of its own, needs a yes before it starts.
const openCodeAsks = `{"agents":{"build":` + openCodeRules + `,"general":` + openCodeRules +
	`,"plan":{"permissions":[{"action":"shell","resource":"*","effect":"ask"}]}` +
	`,"explore":{"permissions":[{"action":"shell","resource":"*","effect":"ask"}]}}}`

const openCodeRules = `{"permissions":[{"action":"*","resource":"*","effect":"ask"},` +
	`{"action":"read","resource":"*","effect":"allow"},{"action":"read","resource":"*.env","effect":"ask"},{"action":"read","resource":"*.env.*","effect":"ask"},` +
	`{"action":"grep","resource":"*","effect":"allow"},{"action":"glob","resource":"*","effect":"allow"},{"action":"skill","resource":"*","effect":"allow"},` +
	`{"action":"question","resource":"*","effect":"allow"},{"action":"websearch","resource":"*","effect":"allow"},` +
	`{"action":"subagent","resource":"general","effect":"allow"},{"action":"subagent","resource":"explore","effect":"allow"}]}`

// Agent reports whether the harness can run sessions.
func (h Harness) Agent() bool { return len(h.ACPCommand) > 0 }

// Installable reports whether the harness is an agent that environments can have
// or lack; the echo agent is part of Cot.
func (h Harness) Installable() bool { return h.Agent() && h.Strategy != None }

// Credentialed reports whether the harness stores user credentials.
func (h Harness) Credentialed() bool { return h.Strategy != None }

// LoginFiles are the files that make up a directory login.
func (h Harness) LoginFiles() []string {
	if len(h.CarryFiles) > 0 {
		return h.CarryFiles
	}
	if h.LoginFile != "" {
		return []string{h.LoginFile}
	}
	return nil
}

// MountPath is where a DirMountRW/CopyInWriteback harness's vault appears.
func (h Harness) MountPath() string { return AuthMountRoot + "/" + h.ID }

// UsesDir reports whether the harness's credentials live in a directory that
// is mounted or copied into the Sandbox.
func (h Harness) UsesDir() bool { return h.Strategy == DirMountRW || h.Strategy == CopyInWriteback }

var builtin = []Harness{
	{
		ID: "claude", DisplayName: "Claude Code", Strategy: EnvToken,
		TokenEnv:    "CLAUDE_CODE_OAUTH_TOKEN",
		TokenPrefix: "sk-ant-oat",
		Inject:      true,
		LoginHint:   "Sign in with your Claude account, or add a token from `claude setup-token`.",
		LoginCmd:    []string{"claude", "setup-token"},
		StatusCmd:   []string{"claude", "auth", "status"},
		ACPCommand:  []string{"claude-agent-acp"},
		Modes:       map[string][]string{ModeAsk: {"default"}, ModeAuto: {"auto", "default"}, ModeYolo: {"bypassPermissions", "default"}, ModePlan: {"plan"}},
		SkillsDir:   "/home/dev/.claude/skills",
		Egress:      []string{"anthropic.com", "*.anthropic.com", "claude.ai", "*.claude.ai", "claude.com", "*.claude.com"},
	},
	{
		ID: "codex", DisplayName: "Codex", Strategy: DirMountRW,
		ConfigDirEnv: "CODEX_HOME",
		LoginFile:    "auth.json",
		CarryFiles:   []string{"auth.json", "config.toml"},
		LoginHint:    "Sign in with your ChatGPT account.",
		LoginCmd:     []string{"codex", "login", "--device-auth"},
		StatusCmd:    []string{"codex", "login", "status"},
		ACPCommand:   []string{"codex-acp"},
		Modes:        map[string][]string{ModeAsk: {"read-only", "workspace-write"}, ModeAuto: {"agent", "read-only", "workspace-write"}, ModeYolo: {"agent-full-access", "workspace-write"}},
		SkillsDir:    AuthMountRoot + "/codex/skills", // in CODEX_HOME, the vault
		Egress:       []string{"openai.com", "*.openai.com", "chatgpt.com", "*.chatgpt.com"},
	},
	{
		// Cursor's makers renamed it Grok Build. The id stays, because sessions,
		// automations and saved keys hold it, and so do its program and its key.
		ID: "cursor", DisplayName: "Grok Build", Strategy: EnvToken,
		TokenEnv:   "CURSOR_API_KEY",
		LoginHint:  "Create a user API key at cursor.com/dashboard and add it here.",
		StatusCmd:  []string{"cursor-agent", "status"},
		ACPCommand: []string{"cursor-agent", "acp", "--trust"}, // the workspace is the session's own sandbox; without it session/new fails with "Workspace Trust Required"
		// Its modes say what the agent is for, not what it may do: its "ask"
		// answers questions and changes nothing.
		Modes:     map[string][]string{ModeAsk: {"agent"}, ModePlan: {"plan"}},
		SkillsDir: "/home/dev/.agents/skills", // the shared folder, which cursor-agent reads too
		Egress:    []string{"cursor.com", "*.cursor.com", "cursor.sh", "*.cursor.sh"},
	},
	{
		ID: "opencode", DisplayName: "OpenCode", Strategy: EnvToken, Optional: true,
		TokenEnv:   "OPENCODE_API_KEY",
		Inject:     true,
		LoginHint:  "Free models work without this. Add an API key from opencode.ai for the paid ones.",
		ACPCommand: []string{"opencode", "acp"},
		Modes:      map[string][]string{ModeAsk: {"build"}, ModePlan: {"plan"}},
		Env:        map[string]string{"OPENCODE_CONFIG_CONTENT": openCodeAsks},
		SkillsDir:  "/home/dev/.agents/skills", // the shared folder, which OpenCode reads too
		Egress:     []string{"opencode.ai", "*.opencode.ai", "models.dev"},
	},
	{
		// agy has no variable for its directory: the wrapper made by
		// install-agents.sh links it to this one.
		ID: "antigravity", DisplayName: "Antigravity", Strategy: DirMountRW,
		ConfigDirEnv: "COT_ANTIGRAVITY_DIR",
		LoginFile:    "antigravity-oauth-token-unified",
		KeyEnv:       "GEMINI_API_KEY",
		KeyMethod:    "gemini-api-key",
		LoginHint:    "Sign in with your Google account, or connect a Gemini API key instead.",
		LoginCmd:     []string{"agy", "login", "--no-browser"},
		StatusCmd:    []string{"agy", "login", "--status"},
		ACPCommand:   []string{"agy", "acp", "--process-per-session"},
		// Its own "auto" is left out: it does not work reliably.
		Modes:  map[string][]string{ModeAsk: {"default"}, ModePlan: {"plan"}},
		Egress: []string{"accounts.google.com", "*.googleapis.com", "antigravity.google", "*.antigravity.google"},
	},
	{
		ID: "gemini", DisplayName: "Gemini API key", Strategy: EnvToken,
		TokenEnv:  "GEMINI_API_KEY",
		Inject:    true,
		LoginHint: "Create an API key at aistudio.google.com and add it here.",
		Egress:    []string{"generativelanguage.googleapis.com"},
	},
	{
		ID: "openai", DisplayName: "OpenAI API key", Strategy: EnvToken,
		TokenEnv:  "OPENAI_API_KEY",
		Inject:    true,
		LoginHint: "Create an API key at platform.openai.com and add it here.",
		Egress:    []string{"api.openai.com"},
	},
	{
		ID: "gh", DisplayName: "GitHub", Strategy: EnvToken,
		TokenEnv:  "GH_TOKEN",
		Inject:    true,
		LoginHint: "Create a fine-grained token for your repositories. Give it read and write access to Contents and Pull requests, and read access to Actions.",
		StatusCmd: []string{"gh", "auth", "status"},
		Egress:    []string{"github.com", "*.github.com", "*.githubusercontent.com"},
	},
	{
		ID: "echo", DisplayName: "Echo (test agent, no AI)", Strategy: None,
		ACPCommand: []string{"/usr/local/bin/cot-agent", "acp-echo"},
		Modes:      map[string][]string{ModeAsk: {"ask"}, ModeYolo: {"yolo"}},
		SkillsDir:  "/home/dev/.agents/skills", // so tests can see what an agent gets
		LoginHint:  "Built in: needs no credentials.",
	},
}

// TestAgent is the ID of Echo, which answers without AI. cotd offers it
// only with --test-agent.
const TestAgent = "echo"

// Registry is a set of harnesses keyed by ID.
type Registry map[string]Harness

// Builtin returns the default registry.
func Builtin() Registry {
	r := Registry{}
	for _, h := range builtin {
		r[h.ID] = h
	}
	return r
}

// Get returns a harness or an error naming the known ones.
func (r Registry) Get(id string) (Harness, error) {
	h, ok := r[id]
	if !ok {
		return Harness{}, fmt.Errorf("unknown harness %q (known: %v)", id, r.IDs())
	}
	return h, nil
}

// IDs lists harness IDs in order.
func (r Registry) IDs() []string {
	ids := make([]string, 0, len(r))
	for id := range r {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// List returns all harnesses sorted by ID.
func (r Registry) List() []Harness {
	out := make([]Harness, 0, len(r))
	for _, id := range r.IDs() {
		out = append(out, r[id])
	}
	return out
}
