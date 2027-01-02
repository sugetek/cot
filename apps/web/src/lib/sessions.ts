import { useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect, useMemo } from "react";
import { useVisible } from "./alerts";
import { cloudID, get, isCloud, post, serverID, type Session } from "./api";
import { useCloudSessions } from "./cloud";

const useOwnSessions = () => useQuery({ queryKey: ["sessions"], queryFn: () => get<Session[]>("/sessions"), refetchInterval: 5000, refetchIntervalInBackground: true });

// All sessions, also those of automations: in a local Cot, also those on the server. One that moved is
// there twice, and only the copy that goes on is listed.
export function useSessions() {
  const here = useOwnSessions();
  const there = useCloudSessions().data;
  const data = useMemo(() => {
    if (!here.data || !there) return here.data;
    const live = there.filter((s) => !s.moved);
    const ids = new Set(live.map((s) => s.id));
    return [...here.data.filter((s) => !(s.moved?.session && ids.has(cloudID(s.moved.session)))), ...live]
      .sort((a, b) => Date.parse(b.active_at) - Date.parse(a.active_at));
  }, [here.data, there]);
  return { data, error: here.error };
}

// The copy here of a session that this computer sent to the server.
export const useOriginal = (id: string) => useOwnSessions().data?.find((s) => isCloud(id) && s.moved?.session === serverID(id));

// The session this one was forked from, and its own forks.
export function useRelated(s?: Session) {
  const all = useSessions().data;
  return useMemo(() => ({
    origin: s?.forked_from ? all?.find((x) => x.id === s.forked_from) : undefined,
    forks: s ? (all ?? []).filter((x) => x.forked_from === s.id) : [],
  }), [all, s?.id, s?.forked_from]); // eslint-disable-line react-hooks/exhaustive-deps
}

export function patchSessions(qc: QueryClient, f: (l: Session[]) => Session[]) {
  for (const k of [["sessions"], ["sessions", "cloud"]]) qc.setQueryData<Session[]>(k, (l) => l && f(l));
}

// Looking at a finished session makes it read. shown: its conversation is on
// the screen, not only its files.
export function useSeen(s: Session | undefined, shown: boolean) {
  const qc = useQueryClient();
  const visible = useVisible();
  const id = s?.id ?? "";
  const unread = !!s?.unread && visible && shown;
  useEffect(() => {
    if (!unread) return;
    const seen = (s: Session) => (s.id === id ? { ...s, unread: false } : s);
    post(`/sessions/${id}/seen`).then(() => {
      qc.setQueryData<Session>(["session", id], (s) => s && seen(s));
      patchSessions(qc, (l) => l.map(seen));
    }, () => {});
  }, [unread, id, qc]);
}

export const baseName = (path: string) => path.slice(path.lastIndexOf("/") + 1);
// The repositories picked for a session, or else those found in its sandbox.
export const repoNames = (s: Session) => (s.repos?.length ? s.repos : (s.changes?.git ?? []).map((r) => r.name));
// The repository or the folder the agent works in.
export const place = (s: Session) => (repoNames(s).length ? baseName(repoNames(s)[0]) : s.cwd && s.cwd !== "/home/dev" ? baseName(s.cwd) : "No repository");

// A session in a folder of this computer has no sandbox to copy.
export const canFork = (s: Session) => !s.member && s.project_role !== "coordinator" && !s.folder && !s.moved && !["error", "destroyed"].includes(s.workspace_status);

// A session of the server that can go on on this computer.
export const canArrive = (s: Session) => isCloud(s.id) && !s.member && !s.project_id && !s.moved && !["error", "destroyed"].includes(s.workspace_status);

// Sessions that work on this computer have a folder; one that moved is in the
// cloud.
export const inCloud = (s: Session) => !s.folder || !!s.moved;

// The runs of automations are in their run history and the sessions of a
// project in that, not in the list.
export const listed = (l: Session[]) => l.filter((s) => !s.automation_id && !s.project_id);
// The page that lists a session. A local Cot has none for the server's
// automations.
export const listPage = (s: Session) => (s.project_id ? `/projects/${s.project_id}` : s.automation_id && !isCloud(s.id) ? `/automations/${s.automation_id}` : "/");

// A run has no row in the list: the way to the automations tells instead.
export const useRunWaits = () => !!useSessions().data?.some((s) => s.automation_id && !isCloud(s.id) && s.status === "waiting_permission");

// A repository that could not be fetched, in place of what Git prints.
export function plainSetup(raw: string) {
  const m = /^set up (\S+): ([\s\S]*)$/.exec(raw);
  if (!m) return raw;
  if (/not found|does not appear to be a git repository|could not read (from remote repository|username)|access denied|\b40[34]\b/i.test(m[2])) return `${m[1]} could not be cloned. Check its name and your GitHub access.`;
  return `${m[1]} could not be set up: ${m[2].split("\n", 1)[0].replace(/^fatal: /, "")}`;
}

// Why it needs a look, in a line: it did not start, its last turn failed, or
// its environment broke. "" if nothing is wrong.
export const failureOf = (s: Session) => (s.workspace_status === "error" ? "Its environment is broken" : s.failure ? `Failed: ${plainSetup(s.failure)}` : "");

// Its row for a screen reader: the marks have no words.
export function rowLabel(s: Session, age: string) {
  const state = s.status === "waiting_permission" ? `needs approval${s.step ? `: ${s.step}` : ""}` : s.status === "running" ? "working" : s.status === "starting" ? "setting up"
    : failureOf(s) ? "failed" : s.unread ? "finished" : "";
  return [s.title || "New session", s.moved ? `on ${s.moved.name}` : repoNames(s).join(", ") || "no repository", state, age].filter(Boolean).join(", ");
}

export const groups: { name: string; has: (s: Session) => boolean }[] = [
  { name: "Needs approval", has: (s) => s.status === "waiting_permission" },
  { name: "Working", has: (s) => s.status === "running" || s.status === "starting" },
  { name: "Recent", has: (s) => s.status === "idle" || s.status === "ended" },
];

// In the order of the rail.
export const ordered = (l: Session[]) => groups.flatMap((g) => l.filter(g.has));
