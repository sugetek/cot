import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { useToast } from "../components/ui";
import { defaultEnvironment, del, get, installable, plainID, post, put, type AgentPick, type Environment, type FileData, type Harness, type Project, type ProjectFile, type ProjectReq, type ProjectStart, type ProjectThread } from "./api";
import { readFile } from "./attachments";
import { useCloud, useCloudSessions, useLocal, useShared } from "./cloud";

// Projects: several sessions that work on one goal. What both layouts need to
// show and change them.

// On this computer there are only those of the connected server.
export function useHasProjects() {
  const local = useLocal();
  const cloud = useCloud().data;
  const reached = !useCloudSessions().error;
  return !local || (!!cloud?.url && cloud.state !== "none" && reached);
}

export function useProjects() {
  const local = useLocal();
  const on = useHasProjects();
  return useQuery({ queryKey: ["projects"], queryFn: () => get<Project[]>(local ? "/cloud/projects" : "/projects"), enabled: on, refetchInterval: 5000, retry: false });
}

export function useProject(id?: string) {
  return useQuery({ queryKey: ["projects", id], queryFn: () => get<Project>(`/projects/${id}`), enabled: !!id, refetchInterval: 4000, retry: 1 });
}

// The mark of a project in lists, in words.
export const projectNote = (p: Project) =>
  p.state !== "active" ? (p.state === "paused" ? "Paused" : "Archived")
    : p.status === "waiting_permission" ? "Needs approval"
    : p.needs ? `${p.needs} ${p.needs === 1 ? "needs" : "need"} you`
    : p.working ? `${p.working} working`
    : p.status === "running" || p.status === "starting" ? "Working"
    : p.unread ? "Answered" : "";
export const projectNeeds = (p: Project) => p.state === "active" && (p.status === "waiting_permission" || p.needs > 0);
export const projectBusy = (p: Project) => p.state === "active" && (p.working > 0 || p.status === "running" || p.status === "starting");

export const threadGroups: { id: ProjectThread["group"]; name: string }[] = [
  { id: "needs", name: "Needs you" },
  { id: "review", name: "Ready for review" },
  { id: "working", name: "Working" },
  { id: "done", name: "Done" },
];

// What can be done in a project. Errors show as a toast.
export function useProjectActions(id: string) {
  const qc = useQueryClient();
  const toast = useToast();
  const opts = { onSettled: () => { qc.invalidateQueries({ queryKey: ["projects"] }); qc.invalidateQueries({ queryKey: ["sessions"] }); }, onError: (e: Error) => toast(e.message, "error") };
  const at = `/projects/${id}`;
  return {
    start: useMutation({ ...opts, mutationFn: (s: ProjectStart) => post(`${at}/starts/${s.id}`) }),
    dismiss: useMutation({ ...opts, mutationFn: (s: ProjectStart) => del(`${at}/starts/${s.id}`) }),
    done: useMutation({ ...opts, mutationFn: (v: { thread: string; done: boolean }) => put(`${at}/threads/${plainID(v.thread)}/done`, { done: v.done }) }),
    state: useMutation({ ...opts, mutationFn: (state: Project["state"]) => put(`${at}/state`, { state }) }),
    restart: useMutation({ ...opts, mutationFn: () => post(`${at}/restart`) }),
    share: useMutation({ ...opts, mutationFn: (v: { user: string; on: boolean }) => (v.on ? put : del)(`${at}/members/${encodeURIComponent(v.user)}`) }),
    upload: useMutation({
      ...opts,
      mutationFn: async (files: File[]) => { for (const f of files) await post<ProjectFile>(`${at}/files`, await readFile(f)); },
    }),
    removeFile: useMutation({ ...opts, mutationFn: (f: ProjectFile) => del(`${at}/files/${f.id}`) }),
    download: useMutation({
      ...opts,
      mutationFn: async (f: ProjectFile) => {
        const d = await get<FileData>(`${at}/files/${f.id}`);
        const url = URL.createObjectURL(new Blob([Uint8Array.from(atob(d.data), (c) => c.charCodeAt(0))]));
        const a = document.createElement("a");
        a.href = url;
        a.download = d.name;
        a.click();
        setTimeout(() => URL.revokeObjectURL(url), 10_000);
      },
    }),
  };
}

// The settings of a project, or those a new one starts with.
export function useProjectForm(p?: Project) {
  const at = useShared();
  const environments = useQuery({ queryKey: at.key("environments"), queryFn: () => at.get<Environment[]>("/environments") });
  const harnesses = useQuery({ queryKey: at.key("harnesses"), queryFn: () => at.get<Harness[]>("/harnesses") });
  const of = (p: Project): ProjectReq => ({ name: p.name, goal: p.goal, instructions: p.instructions, spec: p.spec, ask_first: p.ask_first, based_on: p.updated_at });
  const [draft, setDraft] = useState<ProjectReq>(() => (p ? of(p)
    : { name: "", goal: "", instructions: "", ask_first: false, spec: { environment: "", repos: [], coordinator: { harness: "" }, threads: { harness: "" } } }));
  const [changed, setChanged] = useState(false);
  const set = (c: Partial<ProjectReq>) => { setDraft((d) => ({ ...d, ...c })); setChanged(true); };
  const reset = (p: Project) => { setDraft(of(p)); setChanged(false); };
  // An agent or another window changed it meanwhile.
  useEffect(() => { if (p && !changed) setDraft(of(p)); }, [p?.updated_at]); // eslint-disable-line react-hooks/exhaustive-deps
  const envs = (environments.data ?? []).map((e) => e.name);
  const env = envs.includes(draft.spec.environment) ? draft.spec.environment : envs.includes(defaultEnvironment) ? defaultEnvironment : envs[0] ?? "";
  const agents = (harnesses.data ?? []).filter((h) => h.acp_command?.length);
  const last = localStorage.getItem("cot.agent");
  const usual = (agents.find((h) => h.id === last) ?? agents.find((h) => h.id === "claude") ?? agents.find(installable) ?? agents[0])?.id ?? "";
  const pick = (a: AgentPick): AgentPick => (a.harness ? a : { harness: usual });
  const req: ProjectReq = { ...draft, spec: { ...draft.spec, environment: env, coordinator: pick(draft.spec.coordinator), threads: pick(draft.spec.threads) } };
  return { req, set, setSpec: (c: Partial<ProjectReq["spec"]>) => set({ spec: { ...draft.spec, ...c } }), reset, changed, envs, agents, loading: environments.isLoading || harnesses.isLoading, error: environments.error ?? harnesses.error };
}
