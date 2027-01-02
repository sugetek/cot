import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useReducer, useRef, useState } from "react";
import { useToast } from "../components/ui";
import { get, isCloud, post, streamSession, type Command, type ProjectUpdate, type SentFile, type Session, type SessionEvent, type Usage } from "./api";
import { useShared } from "./cloud";
import { useLost } from "./connection";
import { askMode, rememberMode, useModes } from "./modes";
import { attached, loadAttached } from "./attachments";

// A session's conversation, whatever shows it: its events as a list of items,
// what the agent waits for, and the actions on it.

// ---------------------------------------------------------------------------
// Event projection

export type ToolContent = { type: string; text?: string; path?: string; old_text?: string | null; new_text?: string };
export type Tool = {
  tool_call_id: string;
  title?: string;
  kind?: string;
  status?: string;
  content?: ToolContent[];
  raw_input?: unknown;
};
export type PermOption = { option_id: string; name: string; kind: string };
// A change to the session's environment that the agent asks for through Cot's own tool.
export type EnvChange = { environment: string; setup_script?: string; startup_script?: string; egress_mode?: "open" | "allowlist"; egress_allow?: string[]; reason?: string };
// A project shows two conversations: a key that is pressed in one is not for
// the other. The element around each says whose it is.
export const inOtherChat = (e: Event, session: string) => {
  const chat = (e.target as Element | null)?.closest?.<HTMLElement>("[data-thread]");
  return !!chat && chat.dataset.thread !== session;
};

// What an agent in a project asks its owner for.
export type ProjectChange = { instructions?: string; repos?: string[]; reason?: string };
export type NewAutomation = { name: string; task: string; schedule: string; timezone: string; repos?: string[]; reason?: string };
export type PlanEntry = { content: string; status: string; priority?: string };

export type Item =
  | { t: "user"; key: string; text: string; from?: string; by?: string; updates?: ProjectUpdate[]; images?: string[]; files?: SentFile[]; steered?: boolean }
  | { t: "agent"; key: string; text: string }
  | { t: "thought"; key: string; text: string }
  | { t: "plan"; key: string; entries: PlanEntry[] }
  | { t: "tool"; key: string; tool: Tool }
  | { t: "permission"; key: string; requestId: string; tool: Tool; options: PermOption[]; env?: EnvChange; project?: ProjectChange; automation?: NewAutomation; reviewing?: boolean; why?: string; resolved?: { option_id?: string; outcome: string } }
  | { t: "notice"; key: string; text: string; level?: string }
  | { t: "memory"; key: string; old: string; new: string; learned?: boolean; automation?: string; project?: string }
  | { t: "start"; key: string; start: string; title: string; thread?: string; dismissed?: boolean }
  | { t: "turn"; key: string; stop?: string; error?: string }
  | { t: "switched"; key: string; from: string; to: string; reason?: string; limit?: string; resent?: boolean };

type State = {
  items: Item[];
  live: { agent: string; thought: string };
  lastId: number;
  status?: string;
  setupOutput?: string; // the last lines of a running setup or startup script; not stored
  planKey?: string;
  usage?: Usage;
  commands: Command[];
  steering?: boolean; // the agent takes messages mid-turn
  perms: Map<string, number[]>; // where in items the permission cards of each tool call are
};

const initial: State = { commands: [], items: [], perms: new Map(), live: { agent: "", thought: "" }, lastId: 0 };

function mergeTool(a: Tool, b: Tool): Tool {
  return {
    ...a,
    title: b.title || a.title,
    kind: b.kind || a.kind,
    status: b.status || a.status,
    content: b.content?.length ? b.content : a.content,
    raw_input: b.raw_input ?? a.raw_input,
  };
}

// Copies the items once per batch, not once per event: a long session replays
// thousands of them.
function reduceAll(s: State, events: SessionEvent[]): State {
  let next: State = { ...s, items: s.items.slice(), perms: new Map(s.perms) };
  for (const e of events) next = reduce(next, e);
  return next;
}

export function lastIndex(items: Item[], ok: (it: Item) => boolean) {
  for (let i = items.length - 1; i >= 0; i--) if (ok(items[i])) return i;
  return -1;
}

// The sessions viewed lately, so that switching back shows them at once and
// only asks for newer events.
const viewed = new Map<string, State>();
const VIEWED = 10;

function remember(id: string, s: State) {
  viewed.delete(id);
  viewed.set(id, s);
  if (viewed.size > VIEWED) viewed.delete(viewed.keys().next().value!);
}

function recall(id: string): State {
  const s = viewed.get(id);
  // Status and streamed text are not stored, so they may be out of date.
  return s ? { ...s, status: undefined, setupOutput: undefined, live: { agent: "", thought: "" } } : initial;
}

// Changes s.items and s.perms in place: reduceAll owns those copies.
function reduce(s: State, e: SessionEvent): State {
  if (e.id && e.id <= s.lastId) return s;
  const p = e.payload ?? {};
  const key = e.id ? `e${e.id}` : `x${Math.random()}`;
  const next: State = { ...s, lastId: Math.max(s.lastId, e.id || 0) };
  const items = s.items;
  const push = (it: Item) => items.push(it);
  switch (e.kind) {
    case "session.status":
      next.status = p.status;
      return next;
    case "session.setup_output":
      next.setupOutput = p.text;
      return next;
    case "session.usage":
      next.usage = { used: p.used, size: p.size };
      return next;
    case "session.started":
      next.steering = !!p.steering;
      return next;
    case "session.commands":
      next.commands = p.commands ?? [];
      return next;
    case "agent.delta":
      next.live = { ...s.live, agent: s.live.agent + (p.text ?? "") };
      return next;
    case "thought.delta":
      next.live = { ...s.live, thought: s.live.thought + (p.text ?? "") };
      return next;
    case "user.message":
      push({ t: "user", key, text: p.text, from: p.from, by: p.by, updates: p.updates, images: p.images, files: p.files, steered: p.steered });
      if (!p.steered) next.planKey = undefined; // the same turn keeps its plan
      return next;
    case "agent.message":
      push({ t: "agent", key, text: p.text });
      next.live = { ...s.live, agent: "" };
      return next;
    case "agent.thought":
      push({ t: "thought", key, text: p.text });
      next.live = { ...s.live, thought: "" };
      return next;
    case "agent.plan": {
      const entries = (p.entries ?? []) as PlanEntry[];
      if (s.planKey) {
        const i = lastIndex(items, (it) => it.key === s.planKey);
        if (i >= 0) items[i] = { ...items[i], entries } as Item;
      } else {
        push({ t: "plan", key, entries });
        next.planKey = key;
      }
      return next;
    }
    case "tool.start":
    case "tool.update": {
      const tool = p as Tool;
      // Updates are for recent calls: look from the end.
      const idx = lastIndex(items, (it) => it.t === "tool" && it.tool.tool_call_id === tool.tool_call_id);
      if (idx >= 0) {
        const it = items[idx] as Extract<Item, { t: "tool" }>;
        items[idx] = { ...it, tool: mergeTool(it.tool, tool) };
      } else {
        push({ t: "tool", key, tool });
      }
      // Keep permission cards in sync with their tool call.
      for (const i of s.perms.get(tool.tool_call_id) ?? []) {
        const it = items[i] as Permission;
        items[i] = { ...it, tool: mergeTool(it.tool, tool) };
      }
      return next;
    }
    case "permission.requested": {
      const call = (p.tool as Tool | undefined)?.tool_call_id ?? "";
      s.perms.set(call, [...(s.perms.get(call) ?? []), items.length]);
      push({ t: "permission", key, requestId: p.request_id, tool: p.tool ?? {}, options: p.options ?? [], env: p.environment, project: p.project, automation: p.automation, reviewing: !!p.review });
      return next;
    }
    case "permission.escalated": // Cot leaves it to the user
      for (const at of s.perms.values()) {
        for (const i of at) {
          const it = items[i] as Permission;
          if (it.requestId === p.request_id) items[i] = { ...it, reviewing: false, why: p.why };
        }
      }
      return next;
    case "permission.resolved":
      for (const at of s.perms.values()) {
        for (const i of at) {
          const it = items[i] as Permission;
          if (it.requestId === p.request_id) items[i] = { ...it, resolved: { option_id: p.option_id, outcome: p.outcome } };
        }
      }
      return next;
    case "session.agent":
      next.live = { agent: "", thought: "" };
      next.usage = undefined; // the new agent has its own context
      next.steering = false;
      push({ t: "switched", key, from: p.from, to: p.to, reason: p.reason, limit: p.limit, resent: p.resent });
      return next;
    case "memory.changed":
      push({ t: "memory", key, old: p.old ?? "", new: p.new ?? "", learned: p.learned, automation: p.automation_id, project: p.project_id });
      return next;
    case "project.thread": {
      const i = lastIndex(items, (it) => it.t === "start" && it.start === p.start);
      const it: Item = { t: "start", key: i < 0 ? key : items[i].key, start: p.start, title: p.title, thread: p.thread || undefined, dismissed: p.dismissed };
      if (i < 0) push(it);
      else items[i] = it;
      return next;
    }
    case "system.notice":
    case "session.files_freed":
      push({ t: "notice", key, text: p.text, level: p.level });
      return next;
    case "turn.completed":
    case "turn.failed":
      next.live = { agent: "", thought: "" };
      next.planKey = undefined;
      if (e.kind === "turn.failed" || (p.stop_reason && p.stop_reason !== "end_turn")) {
        push({ t: "turn", key, stop: p.stop_reason, error: p.error });
      }
      return next;
    case "session.ended":
      next.live = { agent: "", thought: "" };
      if (p.error || p.stderr) push({ t: "notice", key, text: [p.error, p.stderr].filter(Boolean).join("\n"), level: "error" });
      return next;
  }
  return next;
}

// The calls that the user did not allow.
export function deniedCalls(items: Item[]) {
  const ids = new Set<string>();
  for (const it of items) if (it.t === "permission" && it.options.find((o) => o.option_id === it.resolved?.option_id)?.kind.startsWith("reject")) ids.add(it.tool.tool_call_id);
  return ids;
}

// What to say about an error that an agent passes on from its provider: the
// message in it instead of its JSON, or known trouble in plain words.
export function plainError(raw: string, agent: string) {
  let type = "", message = "";
  const from = raw.indexOf("{"), to = raw.lastIndexOf("}");
  if (from >= 0 && to > from) {
    try {
      const v = JSON.parse(raw.slice(from, to + 1));
      type = String(v.error?.type ?? v.type ?? v.error?.code ?? "");
      message = String(v.error?.message ?? v.message ?? (typeof v.error === "string" ? v.error : ""));
    } catch { /* not JSON after all */ }
  }
  if (/overloaded/i.test(type || raw) || /\b529\b/.test(raw)) return `${agent} is overloaded right now. Try again in a moment.`;
  if (/^rate_limit/i.test(type)) return `${agent} got too many requests. Try again in a moment.`;
  if (/^(api_error|internal_server_error|server_error)$/i.test(type) && !message) return `${agent} had a problem of its own. Try again in a moment.`;
  if (message) return message;
  return raw.trim().split("\n", 1)[0];
}

export type Permission = Extract<Item, { t: "permission" }>;

// Deny first, the plain "allow" last.
export const rank = (o: PermOption) => (o.kind.startsWith("reject") ? 0 : o.kind === "allow_once" ? 2 : 1);
export const shortName: Record<string, string> = { reject_once: "Deny", reject_always: "Always deny", allow_always: "Always allow", allow_once: "Allow" };

// How to offer the answers to a request. Agents write long names. Ours are
// short, unless they would hide what the options of this request mean.
export function answersOf(item: Permission) {
  const options = [...item.options].sort((a, b) => rank(a) - rank(b));
  const short = !planOf(item.tool) && new Set(options.map((o) => o.kind)).size === options.length && options.every((o) => shortName[o.kind]);
  return {
    options,
    short,
    // What "Always" covers needs the agent's own words.
    lasting: short ? options.filter((o) => o.kind.endsWith("_always") && o.name.toLowerCase() !== shortName[o.kind].toLowerCase()) : [],
    allow: short ? options.find((o) => o.kind === "allow_once")?.option_id : undefined,
    deny: short ? options.find((o) => o.kind === "reject_once")?.option_id : undefined,
  };
}

// The plan an agent asks to carry out, such as Claude Code's when it leaves plan mode.
export const planOf = (t: Tool) => {
  const p = (t.raw_input as { plan?: unknown } | undefined)?.plan;
  return typeof p === "string" && p.trim() ? p : undefined;
};

// The newest plan of the session.
export type PlanDoc = { text: string; requestId: string; pending: boolean };

// ---------------------------------------------------------------------------

export type Conversation = ReturnType<typeof useConversation>;

export function useConversation(id: string) {
  const qc = useQueryClient();
  const toast = useToast();
  const shared = useShared();
  const [st, dispatch] = useReducer(reduceAll, id, recall);
  const [conn, setConn] = useState<"connecting" | "live" | "error">("connecting");
  const [loaded, setLoaded] = useState(() => viewed.has(id));
  useEffect(() => remember(id, st), [id, st]);
  useEffect(() => { if (conn === "live") setLoaded(true); }, [conn]);
  const from = useRef(st.lastId);
  const sess = useQuery({ queryKey: ["session", id], queryFn: () => get<Session>(`/sessions/${id}`) });

  useEffect(() => {
    return streamSession(
      id,
      from.current,
      (events) => {
        dispatch(events);
        const kinds = new Set(events.map((e) => e.kind));
        if (kinds.has("agent.quota")) qc.invalidateQueries({ queryKey: isCloud(id) ? ["cloud", "auth"] : ["auth"] });
        if (kinds.has("memory.changed")) qc.invalidateQueries({ queryKey: isCloud(id) ? ["cloud", "memory"] : ["memory"] });
        if (kinds.has("session.changes")) for (const k of ["changes", "tree", "file"]) qc.invalidateQueries({ queryKey: [k, id] });
        if (["session.status", "project.thread", "permission.resolved", "session.changes"].some((k) => kinds.has(k))) qc.invalidateQueries({ queryKey: ["projects"] });
        if (["session.status", "session.started", "session.mode_changed", "session.config", "session.changes", "session.queue", "session.renamed"].some((k) => kinds.has(k))) {
          qc.invalidateQueries({ queryKey: ["session", id] });
          qc.invalidateQueries({ queryKey: ["sessions"] });
        }
      },
      setConn,
    );
  }, [id, qc]);

  // Opening a session connects in an instant: only mention it if it takes longer.
  const lost = useLost();
  const [offline, setOffline] = useState(false);
  useEffect(() => {
    if (conn === "live") return setOffline(false);
    const t = setTimeout(() => setOffline(true), conn === "error" ? 0 : 800);
    return () => clearTimeout(t);
  }, [conn]);

  const status = st.status ?? sess.data?.status;
  const queue = sess.data?.queue ?? [];
  // Shown until the agent is ready to receive it.
  const unsent = status === "starting" ? queue[0] : undefined;
  // What the setup is doing, such as cloning.
  const newest = st.items[st.items.length - 1];
  const progress = newest?.t === "notice" && newest.level === "info" ? newest.text : undefined;
  const running = status === "running" || status === "waiting_permission";
  // Only a working agent can take an answer.
  const pendingPerm = running ? st.items.find((it): it is Permission => it.t === "permission" && !it.resolved && !it.reviewing) : undefined;

  const plan = useMemo<PlanDoc | undefined>(() => {
    for (let i = st.items.length - 1; i >= 0; i--) {
      const it = st.items[i];
      const text = it.t === "permission" ? planOf(it.tool) : undefined;
      if (it.t === "permission" && text) return { text, requestId: it.requestId, pending: it === pendingPerm };
    }
  }, [st.items, pendingPerm]);
  const answer = useMutation({
    mutationFn: (v: { request_id: string; option_id: string }) => post(`/sessions/${id}/permission`, v),
    // An approved change to the environment changed it, as one to the project did.
    onSettled: () => { qc.invalidateQueries({ queryKey: ["projects"] }); qc.invalidateQueries({ queryKey: shared.key("environments") }); qc.invalidateQueries({ queryKey: shared.key("environment") }); },
    onError: (e) => toast((e as Error).message, "error"),
  });
  const cancel = useMutation({
    mutationFn: () => post(`/sessions/${id}/${status === "starting" ? "stop" : "cancel"}`),
    onError: (e) => toast((e as Error).message, "error"),
  });
  const switchAgent = useMutation({
    mutationFn: (harness: string) => post(`/sessions/${id}/agent`, { harness }),
    onSettled: () => qc.invalidateQueries({ queryKey: ["session", id] }),
    onError: (e) => toast((e as Error).message, "error"),
  });
  const setMode = useMutation({
    mutationFn: (mode_id: string) => post(`/sessions/${id}/mode`, { mode_id }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["session", id] }),
    onError: (e) => toast((e as Error).message, "error"),
  });

  const setConfig = useMutation({
    mutationFn: (v: { id: string; value: string }) => post(`/sessions/${id}/config`, v),
    onSettled: () => qc.invalidateQueries({ queryKey: ["session", id] }),
    onError: (e) => toast((e as Error).message, "error"),
  });
  const compact = useMutation({
    mutationFn: () => post(`/sessions/${id}/prompt`, { text: "/compact" }),
    onError: (e) => toast((e as Error).message, "error"),
  });

  // The message that did not get an answer: one that still waits, or else the last.
  const last = useMemo(() => [...st.items].reverse().find((it) => it.t === "user" && !it.from), [st.items]);
  const retry = useMutation({
    mutationFn: async () => {
      if (queue[0] && !st.items.some((it) => it.t === "turn")) return post(`/sessions/${id}/queue/${queue[0].id}/send`);
      if (last?.t === "user") await post(`/sessions/${id}/prompt`, { text: last.text, ...attached(await loadAttached(id, last)) });
    },
    onSettled: () => { qc.invalidateQueries({ queryKey: ["session", id] }); qc.invalidateQueries({ queryKey: ["sessions"] }); },
    onError: (e) => toast((e as Error).message, "error"),
  });
  const canRetry = !running && status !== "starting" && !sess.data?.moved && sess.data?.workspace_status !== "error" && (!!queue[0] || !!last);

  const hasCompact = !sess.data?.moved && st.commands.some((c) => c.name === "compact");
  const canCompact = hasCompact && !running && status !== "starting";

  const modes = useModes(sess.data?.harness, sess.data?.modes?.availableModes, isCloud(id) ? "cloud" : "here");
  const options = {
    config: sess.data?.config,
    values: setConfig.isPending ? { [setConfig.variables.id]: setConfig.variables.value } : undefined,
    modes,
    mode: setMode.isPending ? setMode.variables : sess.data?.mode_id || askMode,
    disabled: status === "starting" || setConfig.isPending || setMode.isPending,
    onConfig: (id: string, value: string) => setConfig.mutate({ id, value }),
    onMode: (m: string) => { rememberMode(m, isCloud(id) ? "cloud" : "here"); setMode.mutate(m); },
  };

  return { st, sess: sess.data, conn, loaded, offline, lost, retry, canRetry, status, queue, unsent, progress, running, pendingPerm, plan, answer, cancel, switchAgent, compact, hasCompact, canCompact, options };
}
