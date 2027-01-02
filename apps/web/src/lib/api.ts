// Thin client for cotd's /api/v1. Identity comes from the connection
// (the browser's local uid); dev builds can impersonate users for testing.

import { answered, unanswered } from "./connection";

export type User = {
  id: string;
  unix_uid?: number;
  tailscale_login?: string;
  signin_email?: string;
  display_name?: string;
  git_name?: string;
  git_email?: string;
  role: "admin" | "member";
  status: string;
  max_running_sandboxes: number;
  created_at: string;
  signed_in?: boolean; // whoami only: through Google sign-in
};

export type Runner = {
  id: string;
  name: string;
  mode: "embedded" | "remote";
  os: string;
  arch: string;
  status: "online" | "offline";
  last_seen_at: string;
  addr?: string;
  users: string[] | null;
  error?: string;
  version?: string;
  outdated?: boolean; // behind Cot's release
  update?: "waiting" | "updating" | "failed"; // of a runner that updates itself
  update_command?: string; // set when you have to update it
};

// An invitation no machine has used yet.
export type PendingRunner = { name: string; users: string[] | null; created_by: string; expires_at: string };

export type RunnerInvite = { name: string; server?: string; token: string; expires_at: string; version?: string };

// The environment every new session uses unless another is picked.
export const defaultEnvironment = "default";

export type Environment = {
  id: string;
  name: string;
  setup_script: string; // runs as root in a new build
  setup_timeout: number; // seconds
  startup_script: string; // runs in each session
  startup_timeout: number; // seconds
  egress_mode: "open" | "allowlist";
  egress_allow: string[];
  maintainers: string[]; // none: only admins
  created_by: string;
  created_at: string;
  updated_by?: string;
  updated_at?: string;
};

export type Secret = {
  scope: "team" | "environment" | "personal";
  environment?: string;
  name: string;
  hosts?: string[]; // a network secret: sessions hold a stand-in, sent as the value to these hosts only
  updated_by: string;
  updated_at: string;
};

export type Skill = {
  scope: "global" | "personal";
  name: string;
  description: string;
  body: string;
  files: { path: string; size: number }[]; // beside SKILL.md, from an upload
  updated_by: string;
  updated_at: string;
};

export type NameValue = { name: string; value: string };

export type MemoryState = {
  on: boolean;
  learning?: "on" | "off"; // absent if this server never learns
  text: string;
  updated_at: string; // "" if it was never written
  max: number; // characters
};

export type MCPServer = {
  scope: "global" | "personal";
  name: string;
  type: "stdio" | "http";
  command?: string;
  args?: string[];
  env?: NameValue[];
  url?: string;
  headers?: NameValue[];
  updated_by: string;
  updated_at: string;
};

export type AutomationSpec = {
  environment: string;
  harness: string;
  repos?: RepoPick[];
  mode_id?: string;
  config?: Record<string, string>;
  prompt: string;
};

// What takes the storage of a machine that runs sessions.
export type MachineStorage = {
  id: string;
  name: string;
  error?: string;
  used: number;
  total: number; // 0 if not known
  state: "ok" | "high" | "full";
  clean_at: number; // parts of the total
  full_at: number;
  builds: { environment: string; size?: number; last_used_at: string }[];
  sessions: SessionStorage[];
  others: number;
  others_size: number;
};

export type SessionStorage = { id: string; title: string; size?: number; active_at: string; kept?: string };

export type StorageWarning = { state: "ok" | "high" | "full"; used: number };

export type AutomationRun = {
  id: number;
  automation_id: string;
  session_id?: string;
  session_status?: Session["status"]; // missing once the session is deleted
  session_title?: string;
  session_failure?: string; // why it did not start, or why its last turn failed
  unread?: boolean; // finished since the user last looked
  trigger: "schedule" | "manual" | "github" | "slack";
  detail?: string; // the event, such as "Pull request #12 opened by octocat"
  error?: string;
  started_at: string;
};

export type Trigger = "schedule" | "github" | "slack";

export type GitHubTrigger = {
  events: string[]; // "<event>.<action>", see githubEvents
  repo?: string;
  label?: string;
  branch?: string;
  phrase?: string;
};

export type SlackTrigger = {
  channels?: string[];
  users?: string[];
};

export type Automation = {
  id: string;
  name: string;
  trigger: Trigger;
  trigger_config: { github?: GitHubTrigger; slack?: SlackTrigger };
  // Where GitHub or Slack sends events; url is empty while Cot has no public
  // address.
  hook?: { url: string; has_secret: boolean; has_bot_token?: boolean; via_app?: boolean; app_account?: string };
  schedule: string; // cron; empty for event triggers
  timezone: string;
  enabled: boolean;
  spec: AutomationSpec;
  next_run_at?: string;
  runs: AutomationRun[]; // newest first
  waiting?: number; // runs that wait for storage
  created_at: string;
  updated_at: string;
};


export type GitHubRepo = { full_name: string; private: boolean; default_branch: string; pushed_at: string };

export type GitHubAppStatus = {
  configured: boolean;
  installed: boolean;
  app_id?: number;
  app_slug?: string;
  app_name?: string;
  bot_name?: string;
  html_url?: string;
  install_url?: string;
  configure_url?: string;
  account_login?: string;
  account_type?: string;
  installation_id?: number;
  webhook_enabled?: boolean;
  webhook_url?: string;
  public_url?: string;
  updated_by?: string;
  updated_at?: string;
};

export type GitHubInstallation = {
  id: number;
  account: { login: string; type: string };
  repository_selection: string;
  html_url?: string;
};
// Either repo (owner/name or an https URL) or path (a folder in the sandbox).
export type RepoPick = { repo?: string; path?: string; branch?: string };

type ConfigChoice = { value: string; name: string; description?: string };
export type ConfigOption = {
  id: string;
  name: string;
  category?: string;
  type: string;
  currentValue: string;
  options?: (ConfigChoice | { name: string; options: ConfigChoice[] })[];
};
export type HarnessOptions = Record<string, { config?: ConfigOption[]; modes?: { currentModeId: string; availableModes: Mode[] } }>;
export type Usage = { used: number; size: number };
export type Command = { name: string; description?: string };

export type PullRequest = {
  number: number;
  url: string;
  title: string;
  state: "open" | "draft" | "merged" | "closed";
  head?: string;
  checks: { passed: number; failed: number; pending: number };
};
export type RepoChanges = {
  path: string;
  name: string;
  github?: string;
  remote?: string;
  branch: string;
  base: string;
  on_base: boolean;
  head?: string;
  uncommitted: number;
  ahead: number;
  unpushed: number;
  pushed: boolean;
  files: number;
  additions: number;
  deletions: number;
  patch: string;
  truncated?: boolean;
  last_commit?: string;
  commits?: string;
  pr?: PullRequest;
  error?: string;
};
export type Changes = { repos: RepoChanges[]; files: number; additions: number; deletions: number };

// What deleting a session would lose.
export type Work = {
  shared?: boolean; // other (older) sessions use the same files, so they are kept
  known: boolean;
  repos: { path: string; branch?: string; uncommitted: number; unpushed: number; stashes: number }[];
};

export type Harness = {
  id: string;
  display_name: string;
  strategy: string;
  login_hint?: string;
  login_cmd?: string[]; // Cot can run its sign-in
  acp_command?: string[];
  optional?: boolean; // also works without the credential
  skills_dir?: string; // the agent loads skills
  egress?: string[]; // hosts it needs, which every allowlist includes
  inject?: boolean; // sessions hold a stand-in; Cot adds the token on the way to egress hosts
};

// Agents that an environment can have or lack. The echo agent is part of Cot.
export const installable = (h: Harness) => !!h.acp_command?.length && h.strategy !== "none";

export type AuthStatus = Harness & {
  connection?: { strategy?: string; status: string; account_label?: string; last_verified_at?: string; updated_at: string };
  checkable?: boolean; // Cot can ask the provider whether the key works
  quota?: { pools: QuotaPool[]; updated_at: string }; // the plan limits the agent last reported
};

// ACP quota: an account's limits, such as a plan's 5-hour and weekly windows.
export type QuotaMeter = { meterId: string; label?: string; usedPercent?: number; window?: string; resetsAt?: string; status?: string };
export type QuotaPool = { poolId: string; label?: string; description?: string; state?: string; meters: QuotaMeter[] };

export type Mode = { id: string; name: string; description?: string; off?: boolean }; // off: it cannot be chosen now

// Who checks requests in Auto mode; "" turns it off.
export type AutoMode = {
  provider: string; available: boolean; agents?: string[]; // those with their own auto mode
  editable?: boolean; set_by?: string; // the admin whose key it uses, if another
  providers: { id: string; name: string; credential: string; credential_name: string; connected: boolean }[];
};

export type QueuedMessage = { id: string; text: string; from?: string; by?: string; images?: string[]; files?: SentFile[]; steered?: boolean };
export type TextFile = { path: string; content: string; version: string }; // version of the content
export type ImageData = { mime_type: string; data: string }; // base64
export type FileData = { name: string; data: string }; // base64
export type SentFile = { id: string; name: string; size: number };

export type Session = {
  id: string;
  environment: string; // its name; empty once deleted
  folder?: string; // a local session: the folder on this computer it works in
  workspace_status: string;
  harness: string;
  title: string;
  cwd: string;
  repos?: string[]; // picked for this session, "owner/name"
  status: "starting" | "idle" | "running" | "waiting_permission" | "ended";
  provider_session_id?: string;
  modes?: { currentModeId: string; availableModes: Mode[] };
  mode_id?: string;
  config?: ConfigOption[];
  usage?: Usage;
  changes?: { files: number; additions: number; deletions: number; repo_count?: number; branch?: string; git?: RepoChanges[] }; // git: without patches and commits
  queue?: QueuedMessage[]; // not sent yet; missing in lists
  follows?: { repo: string; number: number }[]; // pull requests whose failed checks it is told about; missing in lists
  unread?: boolean; // finished since the user last looked
  step?: string; // what the agent does or asks for right now
  failure?: string; // why it did not start, or why its last turn failed, in a line
  created_at: string;
  active_at: string; // when something last happened in the conversation
  forked_from?: string; // the session this one was forked from; it may be deleted
  learning?: "on" | "off"; // whether Cot may learn from it by itself; absent if it never does
  automation_id?: string; // the automation whose run this is, while that exists
  project_id?: string; // the project it belongs to, while that exists
  project_role?: "thread" | "coordinator";
  needs?: string; // what a thread asks the user
  done_at?: string; // marked as done
  member?: boolean; // someone else's, in a project they share with the user
  moved?: { name: string; url?: string; session?: string }; // it went on elsewhere; this copy is only for reading
};

export type AgentPick = { harness: string; mode_id?: string; config?: Record<string, string> };
export type ProjectSpec = { environment: string; repos?: RepoPick[]; coordinator: AgentPick; threads: AgentPick };
export type ProjectReq = { name: string; goal: string; instructions: string; spec: ProjectSpec; ask_first: boolean; based_on?: string };

// How a thread stands, as cotd sees it.
export type ProjectThread = {
  id: string;
  title: string;
  status: Session["status"];
  group: "needs" | "review" | "working" | "done";
  why?: string;
  prs?: ({ repo: string } & PullRequest)[];
  repos?: string[];
  active_at: string;
};
// A thread that did not start yet: it waits for room, or for the user.
export type ProjectStart = { id: string; state: "suggested" | "waiting"; title: string; task: string; why?: string };
// What a thread's last turn came to, as its project's conversation hears it.
export type ProjectUpdate = { session_id?: string; title: string; kind: "finished" | "failed" | "asks" | "pr" | "start"; text: string; by_user?: boolean };
export type ProjectFile = { id: string; name: string; session_id?: string; size: number; created_at: string };

export type Project = Omit<ProjectReq, "based_on"> & {
  id: string;
  owner_id: string;
  mine: boolean;
  state: "active" | "paused" | "archived";
  session_id?: string; // its conversation
  members: string[];
  updated_at: string;
  needs: number;
  working: number;
  status: Session["status"] | "";
  unread?: boolean;
  // Only of one project, not in lists.
  threads?: ProjectThread[];
  starts?: ProjectStart[];
  files?: ProjectFile[];
};

export type SessionEvent = {
  id: number; // 0 for live-only events
  ts: string;
  kind: string;
  payload?: any;
};

export type AuditEvent = {
  id: number;
  ts: string;
  actor_user_id: string;
  action: string;
  resource_type: string;
  resource_id: string;
  details_json?: string;
};

export class ApiError extends Error {
  constructor(public status: number, public code: string, message: string, public findings?: any) {
    super(message);
  }
}

const DEV_KEY = "cot.devUser";
export const devUser = {
  get: () => localStorage.getItem(DEV_KEY) ?? "",
  set: (u: string) => (u ? localStorage.setItem(DEV_KEY, u) : localStorage.removeItem(DEV_KEY)),
};

function headers(extra?: Record<string, string>): Record<string, string> {
  const h: Record<string, string> = { "X-Cot-Request": "1", ...extra };
  const d = devUser.get();
  if (d) h["X-Cot-Dev-User"] = d;
  return h;
}

// Sessions on the server of a local Cot have this before their id, here only.
// Everything asked about such a session goes to the server, through the local
// Cot, and nothing mixes them up with the sessions of this computer. "/cloud"
// before any other path asks the server too.
const CLOUD = "cloud-";
export const cloudID = (id: string) => CLOUD + id;
export const isCloud = (id: string) => id.startsWith(CLOUD);
export const serverID = (id: string) => id.slice(CLOUD.length); // as the server knows it
export const plainID = (id: string) => (isCloud(id) ? serverID(id) : id);
// Another id from where `like` is, as the page knows it.
export const sameSide = (like: string, id: string) => (isCloud(like) ? cloudID(id) : id);

const addressOf = (path: string) =>
  "/api/v1" + (path.startsWith("/cloud/") ? "/local/cloud/api" + path.slice("/cloud".length) : path.replace(/^\/(sessions|projects)\/cloud-/, "/local/cloud/api/$1/"));

function mark(path: string, data: any): any {
  if (!/^\/cloud\/(sessions|projects)$|^\/(sessions|projects)\/cloud-/.test(path)) return data;
  const one = (s: any) => (!s || typeof s.id !== "string" ? s
    : "harness" in s ? { ...s, id: cloudID(s.id), ...(s.forked_from && { forked_from: cloudID(s.forked_from) }), ...(s.project_id && { project_id: cloudID(s.project_id) }) }
    : "ask_first" in s ? { ...s, id: cloudID(s.id), ...(s.session_id && { session_id: cloudID(s.session_id) }), ...(s.threads && { threads: s.threads.map((t: any) => ({ ...t, id: cloudID(t.id) })) }) } : s);
  return Array.isArray(data) ? data.map(one) : one(data);
}

export async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response;
  let data: any = null;
  try {
    res = await fetch(addressOf(path), {
      method,
      headers: headers(body !== undefined ? { "Content-Type": "application/json" } : undefined),
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
    const text = await res.text();
    data = text ? JSON.parse(text) : null;
  } catch {
    // No answer, or one of something in between, such as a proxy's error page.
    unanswered();
    throw new ApiError(0, "unreachable", "Cot is not reachable.");
  }
  answered();
  if (!res.ok) {
    throw new ApiError(res.status, data?.code ?? "error", data?.error ?? res.statusText, data?.findings);
  }
  return mark(path, data) as T;
}

export const get = <T,>(p: string) => api<T>("GET", p);
export const post = <T,>(p: string, b?: unknown) => api<T>("POST", p, b ?? {});
export const put = <T,>(p: string, b?: unknown) => api<T>("PUT", p, b ?? {});
export const del = <T,>(p: string) => api<T>("DELETE", p);

const SILENCE = 20_000;

// Reads a session's Server-Sent Events with fetch (so dev identities work),
// after stored id `after`, reconnecting from the last one it handed over.
// The stored backlog arrives as one batch, so a long session renders once
// instead of once per network chunk. Returns a stop function.
export function streamSession(
  id: string,
  after: number,
  onEvents: (e: SessionEvent[]) => void,
  onState: (s: "connecting" | "live" | "error") => void,
): () => void {
  let stopped = false;
  let last = after;
  let ctrl: AbortController | null = null;
  let delay = 500;
  let heard = Date.now(); // the server says something at least every 15 s
  let hurry: (() => void) | undefined; // ends the wait before the next try
  // A phone that slept, or changed networks, may have lost the connection
  // without being told. What arrived meanwhile is read first, so ask a moment
  // later whether anything did.
  const wake = () => {
    if (document.hidden) return;
    delay = 500;
    hurry?.();
    setTimeout(() => { if (!stopped && Date.now() - heard > SILENCE) ctrl?.abort(); }, 500);
  };
  document.addEventListener("visibilitychange", wake);
  window.addEventListener("online", wake);
  const run = async () => {
    while (!stopped) {
      ctrl = new AbortController();
      onState("connecting");
      heard = Date.now();
      try {
        const res = await fetch(addressOf(`/sessions/${id}/events?after=${last}`), {
          headers: headers({ Accept: "text/event-stream" }),
          signal: ctrl.signal,
        });
        if (res.status === 404) {
          onState("error");
          return;
        }
        if (!res.ok || !res.body) throw new Error(String(res.status));
        const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
        let buf = "";
        let ready = false;
        let batch: SessionEvent[] = [];
        const flush = () => {
          if (!batch.length) return;
          for (const e of batch) if (e.id) last = Math.max(last, e.id);
          onEvents(batch);
          batch = [];
        };
        for (;;) {
          const { value, done } = await reader.read();
          if (done) break;
          heard = Date.now();
          answered();
          buf += value;
          let i;
          while ((i = buf.indexOf("\n\n")) >= 0) {
            const block = buf.slice(0, i);
            buf = buf.slice(i + 2);
            let ev = "message";
            const data: string[] = [];
            for (const line of block.split("\n")) {
              if (line.startsWith("event:")) ev = line.slice(6).trim();
              else if (line.startsWith("data:")) data.push(line.slice(5).trimStart());
            }
            if (ev === "ready") {
              ready = true;
              flush();
              onState("live");
              delay = 500;
              continue;
            }
            if (!data.length) continue;
            batch.push(JSON.parse(data.join("\n")) as SessionEvent);
          }
          if (ready) flush();
        }
      } catch (err) {
        if (stopped) return;
      }
      if (stopped) return;
      onState("connecting");
      await new Promise<void>((r) => { hurry = r; setTimeout(r, delay); });
      delay = Math.min(delay * 2, 5000);
    }
  };
  run();
  return () => {
    stopped = true;
    document.removeEventListener("visibilitychange", wake);
    window.removeEventListener("online", wake);
    ctrl?.abort();
  };
}

export function imageURL(session: string, image: string) {
  const d = devUser.get(); // an <img> cannot send headers
  return addressOf(`/sessions/${session}/images/${image}`) + `${d ? `?dev_user=${encodeURIComponent(d)}` : ""}`;
}

// An image file in the session's sandbox, read each time it is shown.
export function sandboxImageURL(session: string, path: string) {
  const d = devUser.get();
  return addressOf(`/sessions/${session}/image`) + `?path=${encodeURIComponent(path)}${d ? `&dev_user=${encodeURIComponent(d)}` : ""}`;
}

export type TerminalKind = "sessions" | "login";

export function terminalURL(kind: TerminalKind, name: string, cols: number, rows: number, root = false, cloud = false) {
  const proto = location.protocol === "https:" ? "wss:" : "ws:";
  const q = new URLSearchParams({ w: String(cols), h: String(rows) });
  if (root) q.set("root", "true");
  const d = devUser.get();
  if (d) q.set("dev_user", d);
  const path = addressOf(kind === "login" ? `${cloud ? "/cloud" : ""}/auth/${encodeURIComponent(name)}/login` : `/${kind}/${encodeURIComponent(name)}/terminal`);
  return `${proto}//${location.host}${path}?${q}`;
}
