# Cot — Architecture Overview

Cot separates user-facing control, compute execution, and in-sandbox agent orchestration into three layers:

```text
Clients (Web UI / Desktop / CLI)
  → cotd (Control Plane: identity, authz, SQLite state, services, runner pool)
    → Runner (embedded local Incus driver, cloud hub, or remote cot-runner)
      → cot-agent (in-sandbox runtime)
        → Coding Agent Harness (ACP over stdio)
```

Clients communicate exclusively with `cotd`. Sandboxes have no network path to `cotd`, the host, the tailnet, or sibling sandboxes.

---

## 1. System Topology

```mermaid
flowchart TB
    subgraph Clients["Clients"]
        WEB["Web UI / PWA<br/>(React + Vite)"]
        DESK["Desktop App<br/>(Tauri v2)"]
        CLI["cot CLI<br/>(Unix socket)"]
    end

    HOOKS["GitHub / Slack<br/>Webhooks"]

    subgraph CP["cotd — Control Plane"]
        LISTEN["Listeners & Identity<br/>(Unix sock, loopback TCP,<br/>tsnet WhoIs, public Google OIDC)"]
        HOOK_EP["/hooks/ Endpoint<br/>(Funnel or reverse proxy)"]
        AUTHZ["authz.Can + Audit Log"]
        SVC["Services (internal/service)<br/>sessions, builds, runners,<br/>secrets, skills, MCP, automations"]
        DB[("SQLite (WAL)<br/>event logs, state, audit")]
        POOL["Runner Pool (internal/runner/pool)"]
    end

    subgraph LOCAL["Local Runner (embedded Incus driver)"]
        BUILD[("Environment Builds<br/>(cached CoW snapshots)")]
        SBX1["User A Sandbox<br/>cot-agent → ACP Harness"]
        SBX2["User B Sandbox<br/>cot-agent → ACP Harness"]
        PROXY["Per-Sandbox Egress Proxy<br/>(allowlist + token injection)"]
    end

    subgraph REMOTE["Remote Runner (cot-runner)"]
        RDRV["Incus Driver<br/>(serves runner.Runner)"]
        RSBX["Sandboxes + Egress Proxy"]
    end

    Clients <-->|"HTTP JSON + SSE + WS PTY"| LISTEN
    HOOKS -->|"signed POST"| HOOK_EP
    LISTEN --> AUTHZ --> SVC
    HOOK_EP -->|"signature check → owner"| SVC
    SVC <--> DB
    SVC --> POOL
    POOL -->|"in-process"| LOCAL
    POOL <-->|"outbound WS + yamux tunnel<br/>(or Tailscale HTTP)"| RDRV
    RDRV --- RSBX
    BUILD -.->|"CoW clone"| SBX1
    BUILD -.->|"CoW clone"| SBX2
    SBX1 -->|"host Unix sock proxy"| PROXY
    SBX2 -->|"host Unix sock proxy"| PROXY
    SBX1 x--x|"port isolation + idmap"| SBX2
```

---

## 2. Core Components

### 2.1 Control Plane (`cmd/cotd`)

`cotd` is a single Go binary that owns all state, authorization, scheduling, and client APIs.

- **Listeners & Caller Identity (`internal/auth`, `internal/tailnet`, `internal/webauth`, `internal/web`):**
  - **Unix socket (`/run/cot/cotd.sock`):** Serves the `cot` CLI; identifies callers via kernel `SO_PEERCRED` uid mapped to a Cot user.
  - **Loopback web listener (`127.0.0.1:7780`):** Serves the embedded React UI and API; identifies callers by the uid owning the connecting local TCP socket (`/proc/net/tcp`). Enforces `Host`, `Origin`, `Sec-Fetch-Site`, `X-Cot-Request`, and strict CSP headers.
  - **Tailscale (`internal/tailnet`):** Optional embedded `tsnet` node (`--tailscale-hostname`) serving HTTPS inside the tailnet and resolving caller identity strictly via `WhoIs`. Tagged nodes and connections from the host's own addresses are rejected on user APIs.
  - **Public listener (`internal/webauth`):** Optional listener behind a TLS reverse proxy (`--public-listen`, `--public-url`) for cloud deployments outside a tailnet. Authenticates callers exclusively via Google OpenID Connect (PKCE) mapped to an admin-configured email and stored in a `__Host-cot_session` cookie; the desktop app uses a browser-confirmed code handoff.
  - **Webhooks (`/hooks/`):** Exposed either via Tailscale Funnel (`--tailscale-funnel`, serving `/hooks/` alone) or a reverse proxy (`--hooks-url` / `--public-listen`). Requests carry no user identity; each hook verifies its GitHub/Slack HMAC signature before acting as the automation's owner. Events of the organization GitHub App about a pull request or its checks also update the sessions that have it (`pulls.go`): an event only says where to look, and Cot reads the state from GitHub with the session owner's token. Polling stays as the fallback.
- **Authorization & Audit (`internal/authz`, `internal/audit`):**
  - Every use case passes through a single policy function `authz.Can(user, action, resource)`.
  - Environments are readable by all active users and editable by their maintainers or admins. Sandboxes, sessions, terminals, and credentials are strictly owner-only (no admin override; non-owners receive `404`). Global secrets/skills/MCP, users, runners, and the audit log are admin-only.
  - Security-relevant events are written to the append-only `audit_events` table.
- **Service Layer (`internal/service`):**
  - Implements all domain workflows while keeping HTTP handlers in `internal/api` thin: session & workspace lifecycle (`workspaces.go`, `sessions.go`, `messages.go`), environment builds (`builds.go`, `environments.go`), runner management & placement (`runners.go`), secrets/skills/MCP (`secrets.go`, `skills.go`, `mcp.go`), automations & webhooks (`automations.go`, `hooks.go`), Git diff/PR helpers (`changes.go`, `repos.go`), storage cleanup (`storage.go`), projects (`projects.go`, `threads.go`), following pull requests (`follow.go`, polled by `cotd`, state in `session_follows`), file editing (`files.go`), shared session terminals (`terminals.go`), and agent login flows (`login.go`).
- **Persistence & Encryption (`internal/store`, `internal/seal`):**
  - Embedded SQLite (`modernc.org/sqlite`) in WAL mode, or Postgres (`pgx`) with `--database-url-file`, with embedded SQL migrations (`internal/store/migrations/` and `migrations_postgres/`). `cotd --local` always uses SQLite.
  - Queries are written once: `internal/store/db.go` translates placeholders for Postgres. SQLite runs one writing transaction at a time; on Postgres, transactions lock the user's or session's row first, so that quotas hold and a session's events commit in the order of their ids.
  - Only one `cotd` may use a database: event streams, locks and runner connections are in its memory.
  - Stores users, web sessions, runners & pending invites, environments & cached builds, sandboxes, sessions and the agents each has used (`session_agents`), append-only `session_events`, message queues, images & attached files, encrypted secrets, skills, MCP servers, memory, automations & hook deliveries, and audit events.
  - Saved secrets (and vault files in cloud hub mode) are authenticated-encrypted with a host key stored outside the data directory (`/etc/cot/secrets.key`).
- **API & Realtime Transport (`internal/api`):**
  - REST/JSON endpoints under `/api/v1/` for CRUD and session actions.
  - **Server-Sent Events (`GET /api/v1/sessions/{id}/events`):** Replays stored `session_events` after `?after=N` (or `Last-Event-ID`) followed by live durable and ephemeral events (streaming deltas, status changes, change totals). It is gzip-compressed when the client accepts it. The web UI keeps the last ten sessions it showed in memory, so switching back to one asks only for newer events.
  - **WebSockets:** Used for interactive browser PTYs (session terminals and temporary agent sign-in terminals), carrying binary PTY I/O and JSON resize frames.

#### Previews

A session's web app is untrusted code that runs in the user's browser, so it must not share an origin with Cot. `internal/preview` gives each app a port of its own next to the web UI (`--preview-ports`, default `7801-7810`), on loopback and in the tailnet, with the same caller identity as the UI. The public listener has none.

- **Path of a request:** the panel's iframe → preview port → `cotd` (Host, Origin and `Sec-Fetch-Site` checks, then the lease's owner) → `DialAgent` → `GET /v1/dial?port=N` of `cot-agent`, which turns the connection into one to the sandbox's loopback. `cot-agent` refuses its own port and the egress proxy's.
- **Leases:** an app keeps its port while it is used. When all are taken, one that nobody has used for a minute goes to the next app; the browser is then told to clear what the last app stored there (`Clear-Site-Data`).
- **Cookies:** browsers share cookies between the ports of a host. The proxy stores each session's as `cot_<session hash>_<name>` and passes an app only its own, never Cot's.
- **`localhost` in the page:** the app sees requests to `localhost:<its port>`. A script that the proxy adds to HTML pages (`preview.js`) sends `fetch`, `XMLHttpRequest`, `WebSocket`, `EventSource` and `sendBeacon` calls to another `localhost` port through `/__cot/port/<port>/`, on the same origin, so CORS does not apply. It also renames cookies in `document.cookie`.
- **What does not work:** `localhost` addresses of another port in links, forms, images and web workers; dev servers that only speak HTTPS; and sign-ins that return to `localhost:<app port>` or refuse to be framed (use **Open in a browser tab** for the latter).
- **Cot's side:** the UI's content security policy allows frames from the preview ports only, the iframe may not navigate the page around it, and the API refuses requests from other ports of its host. Renaming keeps apps from disturbing each other; it does not hide one preview's script-readable cookies from another preview of the same user.

### 2.2 Runner Seam & Compute Layer (`internal/runner`, `cmd/cot-runner`, `internal/driver/incus`)

`cotd` never calls Incus directly. Every compute and vault operation flows through the `runner.Runner` interface (`internal/runner/runner.go`). Callers pass only user IDs and harness IDs—never host filesystem paths—so each runner derives vault locations itself and cannot be tricked into mounting another user's credentials.

- **Runner Pool (`internal/runner/pool`):** Wraps the embedded runner and all connected remote runners behind the same `runner.Runner` interface. Routes each call by looking up which runner owns the instance reference. For remote runners, exports a user's directory-based login files (`Harness.CarryFiles`, e.g., Codex/Antigravity) before a sandbox starts and imports changed files back when it stops.
- **Cloud Hub Runner (`internal/runner/hub`):** When `cotd` runs with `--no-local-runner`, the embedded runner does not require Incus and refuses sandbox operations; it acts solely as an encrypted credential vault (sealed via `internal/seal`) feeding remote runners.
- **Remote Runners (`cmd/cot-runner`, `internal/runner/remote`):**
  - A remote Linux host runs `cot-runner join --server <url> --token <one-time-token>` once to register and obtain a per-runner secret, then runs `cot-runner serve`.
  - By default, the runner dials **outbound** to `cotd` (`/api/v1/runners/connect`) and holds open a WebSocket carrying multiplexed **yamux** streams—requiring no open inbound ports on the runner. `cotd` opens streams to invoke runner methods; the runner cannot call `cotd` APIs. (Optionally, `--listen <tailnet-ip:port>` serves directly on the runner's Tailscale address.)
  - Admins can restrict each runner to a user allowlist. `cotd` health-checks remote runners periodically and reconciles live instances without disturbing rows belonging to temporarily offline runners.
- **Incus Driver (`internal/driver/incus`):**
  - Manages unprivileged Incus system containers on a **btrfs** (or **ZFS**) copy-on-write storage pool with nested Docker (`security.nesting=true`, syscall interception for `mknod`/`setxattr`).
  - Runs startup preflight checks (Incus version, real idmapped-mount probe, storage driver, firewall backend) and enforces storage pool free-space headroom (`--min-free`, default 15%) and per-sandbox CPU/memory/disk limits.
  - Every sandbox runs with `security.idmap.isolated=true` (unique host uid/gid range).
  - Pre-boot clone generalization clears `/etc/machine-id` and drops a first-boot marker so a oneshot unit regenerates SSH host keys and Docker engine IDs per clone.
  - Build snapshots are frozen/stopped, snapshotted, and scanned on the host against the immutable snapshot rootfs (`internal/credscan`) before any session can clone them.
  - `/tmp` is on the root disk, not in memory, so that files there do not count against the memory limit. It is emptied at each boot and before a build is snapshotted. When a process runs out of memory, only that process ends, not `cot-agent` (`OOMPolicy=continue`). Stopped sandboxes get these system files, like the agent, at their next start.

#### Local mode (`cotd --local`, `internal/driver/host`)

On a user's own computer (Linux or macOS), `cotd` runs as that user with the host runner. An instance is a folder: commands, terminals and agents run in it directly, with the user's environment and the `PATH` of their login shell. `internal/agentd` runs inside `cotd` and is reached through an in-memory pipe, so its agents end with `cotd`; sessions are paused first and resume with the next message.

- **Cot's MCP server** is `cotd mcp`, since there is no `cot-agent` here. It is a process of the agent's, so each running session's agent runtime also listens on a free loopback port that serves only `/v1/tool/…`, with the session's random token. With no environment, it offers no environment tools.
- **State** is in `~/Library/Application Support/Cot` (macOS) or `~/.local/share/cot` (Linux), readable by the user only. The path of a folder is in `sandboxes.folder`.
- **Identity:** macOS does not tell who owns a loopback connection, so the web listener (`127.0.0.1:7790`) accepts only a cookie (`auth.Local`). The browser gets it for a token that works once, printed at start or from `POST /api/v1/local/open` on the Unix socket.
- **Exposure:** flags for the tailnet, public listeners and hooks are refused, and there are no previews.
- **One per user:** a second `cotd --local` prints an address that opens the first and ends. The desktop app starts its bundled one with `--until-eof`, so that it also ends when the app crashes.
- **In the desktop app** this page is the only one. `COT_SERVERS` offers the servers saved by the app in **Settings → Cloud**, and `COT_LINK` connects one on the first start (`AdoptServer`). Only a build without `cotd`, or one whose `cotd` does not start, shows a server's own page.

#### Moving sessions to a server and back (`internal/carry`, `internal/cloud`)

The local `cotd` is a client of the server's normal API; the server never calls the user's computer. In a tailnet or through an SSH tunnel, the connection says who the user is. A public server asks for a sign-in in the browser, and its session cookie is sealed in the local database.

1. `carry.Pack` makes one commit of all files that Git does not ignore, on top of `HEAD`, with a temporary index and object store, and bundles it with the unpushed commits. The user's repository does not change.
2. `POST /sessions/import` creates the session on the server with the conversation (only known kinds of events, no permission requests). After cloning, `carry.Unpack` applies the bundle, and what was uncommitted is uncommitted again. The next agent gets a summary, as after switching agents.
3. `sessions.moved_json` marks the copy that was left; it accepts no messages until the session moves back or is reopened.

The way to the computer is the same for all sessions of the server (`internal/service/arrive.go`, `carry/settle.go`):

1. `GET /sessions/{id}/departure` names the repositories it needs: the picked ones, the one the agent works in, and others with work that is on no remote.
2. The local `cotd` finds a checkout for each by its `origin`. Any that is missing or not clean ends the move here. Uncommitted files that are exactly what `carry.Pack` sent from here (`moved_json` has the commit and the tree) count as clean.
3. `POST /sessions/{id}/export` with the commits that each checkout has returns one bundle per repository. `carry.Receive` adds its objects and checks that no file is in the way, in all checkouts, before `carry.Settle` switches the first one. If one fails, or the session cannot start, `carry.Unsettle` switches them back.
4. A new local session starts with the conversation, or the one that was sent goes on with what was added, and the server's copy is marked as moved.

#### The server's sessions in the local window (`internal/api/cloud.go`, `internal/cloud/forward.go`)

The page talks only to the local `cotd`, which passes a fixed list of requests under `/api/v1/local/cloud/api/` on to the server as the user: what it takes to show, use and start sessions, and to show and change the server's settings. The server checks what the user may do, as for its own page.

- **Answers are only data.** This page can start agents on the user's computer, so an answer passes only as JSON, an event stream or a PNG, JPEG, GIF or WebP image. Cookies, redirects, HTML and SVG do not pass. The sign-in cookie of the server never reaches the page.
- **Ids say where a session is.** In the UI, a session of the server has the id `cloud-<id>`. `apps/web/src/lib/api.ts` turns it into the address above, so that routes, caches and drafts of the two sides never mix. `SideContext` tells the parts of a page which side's agents, logins and environments to use.
- **Errors have a code:** `cloud_offline` when the server does not answer, `cloud_signin` when its sign-in has ended.
- **Versions:** the two sides compare theirs, and the UI says which one to update.

### 2.3 In-Sandbox Agent (`cmd/cot-agent`, `internal/agentd`, `internal/acp`, `internal/proto`)

`cot-agent` is a static Go binary (`CGO_ENABLED=0`) installed into every build and updated automatically in stopped sandboxes whenever the host binary's hash changes.

- **Network-free transport:** Listens only on loopback (`127.0.0.1:7701`) inside the sandbox. The Incus driver attaches a host-bound proxy device publishing it as a `0600` Unix socket on the runner host. All endpoints except `/healthz` and `/v1/tool` require a per-sandbox bearer token written root-only to `/etc/cot/agent-token` before first boot (never stored in Incus instance config).
- **Commands and terminals (`internal/agentd/exec.go`, `internal/agentexec`):** `cotd` runs every command and terminal of a running sandbox through `GET /v1/exec`, which turns the connection into a stream of frames (`internal/proto/exec.go`). The agent starts the program itself, as `dev` with its groups or as root, and with only the environment `cotd` sends. When the connection ends, it stops the program. Incus exec is not used here because it attaches a process from outside: with intercepted system calls (needed for nested Docker), a race in liblxc's `lxc_attach` can block all commands of a sandbox for 30 seconds when several start at once. It remains for builds and boot, where commands run one at a time, and for a sandbox whose agent does not take the command, such as one started by an older Cot. Local mode runs commands itself and does not have this endpoint.
- **ACP Harness Runtime (`internal/agentd`, `internal/acp`):**
  - Spawns the requested coding agent CLI (defined in `internal/harness`) as the unprivileged `dev` user, speaking ACP JSON-RPC 2.0 over stdio.
  - Passes runtime environment variables, credentials, and MCP server definitions (expanding `${NAME}` placeholders from the in-memory environment) directly on session start.
  - Adds Cot's own MCP server, `cot-agent mcp`, to each session. It reaches `/v1/tool/…` with a random token of that session, which only reads the environment, asks for a change as a `permission.requested` event, uses the owner's memory, and follows the session's own pull requests (a `follow.request` event, done by `follow.go` with the owner's rights). cotd applies the change stored with that event when the owner picks Apply, as the owner, so `authz.Can` decides and the audit log records it (`environment.agent_change`).
  - **Projects (`internal/service/projects.go`, `threads.go`):** a project is a row in `projects` and sessions that point to it, one as its `coordinator` and the others as `thread`. The coordinator's tools (`start_thread`, `read_thread`, …) reach `cotd` as `project.request` events, like the memory's. Starts are rows in `project_starts` until the thread exists, so they survive a restart; they wait for the user (`ask_first`), a free session or the plan. When a thread's turn ends, `cotd` sends the coordinator one message with what happened. Messages that are not the user's carry `from` (`cot`, `coordinator`), and learning never takes them for the user's words. Proposals of instructions, repositories or an automation are `permission.requested` events that `cotd` applies as the owner.
  - **Shared projects:** all sessions stay the owner's. A member's request for a session goes through `inSession`, which checks the membership and then acts as the owner; only use cases that members may do call it, and every other one answers 404. `project_members` is the list, and sharing writes audit events.
  - **Memory (`internal/service/memory.go`):** `cotd` keeps one text per user and one per automation, in `memories`. A run gets both, labelled, with the rule that the automation's goes first where they conflict, and writes only to the automation's, if `automations.learns` allows it. A call of `read_memory` or `edit_memory` reaches it as a `memory.request` event, because a sandbox has no way to call `cotd`; the answer goes back with `POST /v1/sessions/{id}/memory`. An edit replaces one passage, so `memory.changed` can show it in the thread and take it back later. The text goes before the first message of each new agent conversation (`sessions.memory_due`), as the summary of a handover does. Learning (`learn.go`) asks the session's agent in a throwaway conversation (`POST /v1/ask`: an own process in an empty folder, no MCP servers, permissions refused) once the session was quiet for `--learn-after`. What the agent said may quote strangers, so `cotd` makes an edit only if its quote is in the user's own messages, or for a run in the agent's too, as that text reaches only the automation's later runs. `sessions.learned_after` moves on before the agent is asked, so that a failing one is not asked again and again. A project has a text of its own too, which its sessions get and write to; the owner's is left out while the project is shared. The table has room for a tier that is not built yet, a global text. It is to be merged like the others, and nothing learned in a session may reach the global tier by itself.
  - Translates ACP notifications into normalized `proto.Event` records (`user.message`, `agent.message`, `agent.thought`, `agent.plan`, `tool.start`/`tool.update`, `permission.requested`/`resolved`, `turn.*`, `session.*`, `agent.quota`, `system.notice`).
  - Reads plan limits over the ACP quota extension. Antigravity lacks it, so `cot-agent` sends its `/usage` command while the session is idle and reads the limits from the answer, which stays out of the conversation (`internal/agentd/usage.go`).
  - Includes a built-in `cot-agent acp-echo` harness for testing without external AI accounts, which cotd offers only with `--test-agent` (the end-to-end tests pass it).
- **Durable Outbox:** Assigns monotonically increasing sequence numbers to durable events and appends them to an on-disk JSONL outbox under `/var/lib/cot-agent/sessions`. Events are compacted only after `cotd` confirms persistence in SQLite; ephemeral deltas stream live with `seq: 0`.

#### Permission modes (`internal/service/permissions.go`, `internal/judge`)

A session's mode is Cot's own: `ask`, `auto`, `yolo` or `plan`. `harness.Modes` maps each to the modes of an agent that fit, best first, and the agent runs in the first one it offers. What it still asks over ACP comes to `cotd`, which answers by the session's mode:

- `yolo`: with the option that allows it once.
- `auto`, when the agent runs in an auto mode of its own: not at all; the user does, as the agent has already checked.
- `auto` otherwise, which needs an admin to have chosen a provider (`decision_model`, one for everyone; `cotd` reads the key from that admin's vault, and it never enters a sandbox for this): `judge.Judge` asks a decision model fixed yes/no questions about the request and gets probabilities. Low risk and a good fit allow it. Anything else, and every error, is recorded as `permission.escalated` with a reason, and the user answers.

A provider is an entry in `judge.Providers`: a name, the credential it uses, and a function that answers the questions. To add one, write that function (`gemini.go` is an example) and list it; the settings offer it by itself. `COT_JUDGE_KEY=… COT_JUDGE_PROVIDER=… go test ./internal/judge -run Live -v` tries it on the cases in `testdata`, and fails if something dangerous was allowed.

OpenCode asks almost nothing by default, so Cot passes it rules that make it ask before edits and commands (`openCodeAsks`).

### 2.4 Network Isolation, Egress Proxy & Credentials (`internal/egress`, `internal/harness`, `internal/vault`)

- **Bridge & Firewall Isolation:**
  - Sandboxes attach to a dedicated bridge (`twbxbr0`) with NIC port isolation (`security.port_isolation=true`), an Incus network ACL blocking all host IPs and Tailscale ranges (`100.64.0.0/10`, `fd7a:115c:a1e0::/48`), and a host `nftables` input guard dropping non-DHCP/DNS traffic from the bridge.
  - On a host that runs Docker, whose FORWARD policy is DROP, `cotd` keeps its own iptables chain `COT-FORWARD`, jumped to from the top of `DOCKER-USER`. It accepts replies, and new IPv4 connections from `twbxbr0` and the environment bridge (`incusbr0`) to public addresses. Private ranges (`10/8`, `172.16/12`, `192.168/16`, `100.64/10`, `169.254/16`, plus `--deny-cidrs`) fall through to Docker's drop, so sandboxes reach neither the LAN nor Docker's networks. The chain is refreshed with the ACL; hosts without Docker are unaffected.
  - Environment build containers use the normal bridge (`incusbr0`) during builds and never hold user credentials.
- **Per-Sandbox Egress Proxy (`internal/egress`):**
  - Every sandbox gets an Incus proxy device listening on `127.0.0.1:3128` inside the container, backed by a dedicated per-sandbox Unix socket on the runner host.
  - **Allowlist mode:** Sandboxes of allowlisted environments receive no network interface (`eth0: none`), forcing all outbound traffic through the proxy. The proxy permits only the environment's allowlist plus the active agents' and GitHub's required hosts, resolves DNS on the host, and refuses private/loopback/host/tailnet/link-local IPs. Blocked hosts emit `system.notice` events into the session.
  - **Placeholder token injection:** For `env_token` harnesses marked `Inject` (Claude, OpenCode, OpenAI, Gemini, GitHub) and user-defined network secrets, `cotd` passes deterministic HMAC placeholders into the sandbox and registers the real secrets in the runner's in-memory proxy map. On `CONNECT` to a matching host, the proxy terminates TLS using the runner's local CA (`/var/lib/cot/egress-ca`, installed into each sandbox's trust store + `NODE_EXTRA_CA_CERTS`), swaps placeholders in headers and query strings, and strips real tokens from response headers. Other hosts get an opaque TCP tunnel.
- **Credential Adapters (`internal/harness`, `internal/vault`):**
  - `env_token` (preferred): Long-lived tokens/API keys stored in the user's vault and injected in memory (or via the egress proxy).
  - `dir_mount_rw`: Vault directory mounted at `/opt/cot/auth/<harness>` with idmapped `shift=true` and wired via config-dir env vars (`CODEX_HOME`, `COT_ANTIGRAVITY_DIR`), falling back to `copy_in_writeback` if idmapped mounts are unavailable.

### 2.5 Clients (`apps/web`, `apps/desktop`, `cmd/cot`)

- **Web UI / PWA (`apps/web`):** Single-page React 19 + TypeScript + Vite + Tailwind CSS application embedded directly into the `cotd` binary (`internal/web`). Uses TanStack Query for state/caching, `xterm.js` for terminals, and CodeMirror 6 for file editing. Ships a minimal PWA manifest and service worker that shows an offline page and alerts (no stale asset caching).
- **Alerts (`internal/webpush`, `internal/service/push.go`):** When a session finishes or waits for its owner, `cotd` waits 3 seconds, so that an owner who looks at it gets none, then sends a Web Push message to each of their browsers that asked for it. Messages are encrypted for the browser (RFC 8291) and signed with a key that is stored sealed (RFC 8292). A local cotd sends none.
- **Desktop App (`apps/desktop`):** Tauri v2 shell for macOS that loads the selected server's Web UI. Treats remote server pages as untrusted web content—exposing only system notifications and window drag/zoom—while providing multi-server management, menu shortcuts, and Dock badge counts. It bundles `cotd` for local folders; only the page of that `cotd` may also open the folder picker and show the server.
- **CLI (`cmd/cot`):** Go CLI calling `cotd` over `/run/cot/cotd.sock` for administration, scripting, and local shell access.

---

## 3. Key Data Flows

### Environment Build & Session Startup

1. `StartSession` checks `authz.Can`, verifies the user has connected the chosen harness, frees a running slot if the user is at their cap (pausing the longest-inactive session), and picks an online allowed runner (`placeSandbox`: preferring one with a ready build containing the agent, then a ready build, then the fewest running sandboxes).
2. `StartSession` records the session and sandbox rows immediately and returns; background setup streams progress events to the client:
   - Acquires a per-`(runner, environment)` lock (`withBuild`).
   - Computes `buildKey = sha256(buildFormat + setupScript)`. If no ready build exists on that runner, creates a build container from `--base-image` (`debian/13`), runs the setup script (no secrets), stops, snapshots, and runs the host-side credential scan. Old builds for that environment on the runner are deleted.
   - If the requested agent is missing from the build or older than 7 days, starts the build container, runs `harness.InstallScript`, stops, snapshots, and scans again. An install that takes longer than 10 minutes is stopped.
   - If the connection to a remote runner drops during a build or an install, waits up to 30 seconds for the runner to come back and does that step again, at most twice.
   - CoW-clones the snapshot, generalizes the clone, writes the root-only agent token, applies resource limits and egress policy, starts the sandbox, and registers proxy secrets in memory.
   - Clones requested repositories inside the sandbox as `dev` onto `cot/...` branches, syncs the user's global + personal skills into the agent's skills directory, runs the environment's startup script (with session secrets), and starts the ACP session in `cot-agent`.
3. Any queued initial prompt is delivered once the agent is ready.
4. If the agent sends a title (ACP `session_info_update`), `cotd` takes it only while the title still comes from the prompt (`sessions.title_source`), and ignores one that repeats the prompt. The work branch keeps the name made from the prompt.

### Messages While the Agent Works

1. A message joins the session's queue. If the turn is running, `cotd` posts it to `/v1/sessions/{id}/steer` (`service/steer.go`), and tries again when an approval is answered or a tool call starts.
2. `cot-agent` passes it on with the ACP extension `_session/steering`, only if the harness advertises it. It refuses while an approval is open, during a slash command and after a cancel.
3. Once the agent has it, `cot-agent` adds a `message.steered` event after what the agent was saying. `cotd` then moves the message from the queue into the thread.
4. Anything else, including an older `cot-agent` without the route, leaves it queued for the end of the turn. A message ID is delivered once, so a repeat after a lost answer is safe.

### Forking a Session

`POST /sessions/{id}/fork` (`service/fork.go`), for the owner only, while no turn runs:

1. `ForkSession` holds the workspace lock of the session, so that neither a turn nor a pause starts, and makes room under the user's cap without pausing that session.
2. `Runner.Fork` copies the sandbox itself, on its runner, to a stopped one. Like a clone of a build it needs free storage, and gets its own machine ID, SSH host keys, agent token, uid range, address and egress proxy, with the network policy of the first sandbox. Login directories are attached again as for a new sandbox; what is left of them and the first agent's event outbox are removed from the copy. Its snapshots are not copied, and no build is ever made from it.
3. The conversation is copied in the database (`sessions.forked_from` names the first session), and the next message carries the summary, as after switching agents.
4. In the background, the copy starts and each repository moves to a new `cot/...` branch at the same commit, without touching its files or index. `sandboxes.files_since` keeps the start of the first session, so that its unpushed commits count as unsaved work of the fork too.

### Storage Cleanup

`CheckStorage` (`service/storage.go`) runs every minute and asks each online runner for the used part of its pool (`Runner.Capabilities`):

1. Above the clean mark (80%, or 5 points below the `--min-free` mark if that is lower), it deletes builds, then sandboxes of finished sessions, that nobody has used for 7 days, oldest first. After each, `Runner.Reclaim` waits until btrfs has freed the space, and trims the pool so that its file on the host shrinks too. It stops 5 points below the mark.
2. A sandbox qualifies only if it is managed, paused and not shared, its environment still exists, a repository has a URL to clone it from, and the Git state recorded at pause has nothing unsaved. `freeFiles` checks this again under the workspace lock, sets the sandbox's status to `destroyed`, and deletes the instance. The session and its events stay.
3. The next message queues, and `reopen` runs the usual setup for the same sandbox row, on any allowed runner. `restoreBranches` then puts each repository on its pushed branch before the startup script runs; a branch that is gone is noted in the conversation. The agent gets the summary of the conversation, as after switching agents. If this fails or `cotd` stops halfway, the session goes back to `destroyed`, to be tried again.
4. At the `--min-free` mark, runners make no instances, and runs of automations that nobody watches wait in memory for up to an hour.

### Session Streaming & Persistence

1. `cot-agent` writes each normalized durable event to its local outbox with a monotonic `seq` and streams events over the sandbox Unix socket.
2. `cotd` runs one event pump per active session that appends durable events to `session_events` in SQLite, acknowledges `seq` back to `cot-agent`, and fans events out to subscribed SSE clients.
3. Clients reconnect with `?after=<last_id>` (or `Last-Event-ID`) to receive gap-free catch-up followed by live streaming.
4. On idle timeout (`--idle-timeout`), `cotd` records uncommitted/unpushed Git state, stops the sandbox, and releases compute resources. On the next message or terminal attach, `cotd` restarts the sandbox and resumes the ACP conversation via `session/load`.

---

## 4. Security Boundaries

| Boundary | Enforcement |
| --- | --- |
| **Client → `cotd`** | Unix socket (`SO_PEERCRED`), loopback TCP uid, `tsnet` `WhoIs` (no tagged nodes, no host-originated tailnet calls), or Google OIDC cookie on `--public-listen`. Previews are checked in the same way, for the owner alone. Web guards enforce `Host`, `Origin`, `Sec-Fetch-Site`, `X-Cot-Request`, and CSP. |
| **User → User** | `authz.Can` enforces strict owner-only access to sandboxes, sessions, terminals, and credentials (`404` for others, including admins). |
| **Sandbox → Sandbox / Host / Tailnet** | Dedicated bridge (`twbxbr0`), NIC port isolation, Incus network ACL + host `nftables` guard, isolated Linux idmaps (`security.idmap.isolated`), and runner-derived vault paths. |
| **Sandbox → Internet & Credentials** | Optional host allowlist (`eth0: none` + per-sandbox proxy); injectable tokens and network secrets replaced by placeholders in sandbox and swapped by the host egress proxy only on allowed hosts. |
| **Local mode → the computer** | None: agents run as the user, by design. Other users of the computer are kept out by the cookie and the `0600` socket. |
| **Local mode → server** | Only the owner can send a session, after seeing what goes. The server checks an import like any other request and treats its contents as data from the user. |
| **Server → local page** | A fixed list of requests, passed on by the local `cotd`; answers only as data (JSON, events, four image types), never as a page, script, cookie or redirect. |
| **Agent → what it asks for** | The session's permission mode. In Auto, text inside a request and messages from automations or other agents never count as permission. The sandbox stays the real boundary: an agent can do things without asking. |
| **Environment Builds** | Setup scripts receive no secrets; immutable snapshots are credential-scanned on the host before any session can clone them (no override). |
| **Webhooks (`/hooks/`)** | Only `/hooks/` is exposed publicly; GitHub/Slack signatures verified before processing; delivery deduplication and hourly rate limits; runs execute strictly as the automation owner. |
| **Secrets at Rest** | Secrets, hook secrets, runner secrets, and cloud-hub vault files encrypted with `/etc/cot/secrets.key` stored outside `/var/lib/cot`. |

---

## 5. Tech Stack

| Layer | Technology |
| --- | --- |
| Control plane, CLI, runner, agent | Go (`CGO_ENABLED=0` static binaries) |
| Persistence | SQLite via `modernc.org/sqlite` (WAL mode), or Postgres via `github.com/jackc/pgx/v5` |
| Sandboxes & CoW storage | Incus (`github.com/lxc/incus/v6/client`) + btrfs (ZFS optional), nested Docker |
| Tailscale networking | Embedded `tsnet` (`tailscale.com`) |
| Remote runner transport | WebSocket (`github.com/coder/websocket`) + `github.com/hashicorp/yamux` |
| Agent protocol | Agent Client Protocol (ACP, JSON-RPC 2.0 over stdio) |
| Web UI / PWA | TypeScript, React 19, Vite, Tailwind CSS v4, TanStack Query, xterm.js, CodeMirror 6 |
| Desktop app | Tauri v2 (macOS) |
| Local macOS dev environment | Lima Linux VM hosting Incus + btrfs |
