import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useLayoutEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { Link, NavLink, useLocation, useMatch, useNavigate, useParams } from "react-router";
import { Diff } from "../components/Messages";
import { MemoryEditor, useMemory } from "../components/Memory";
import { AgentFields, Overview, ProjectIcon, ProjectMark, projectOf } from "../components/Projects";
import { RepoPicker } from "../components/RepoPicker";
import { ResizeHandle, useThreadWidth } from "../components/SidePanel";
import { Thread } from "../components/Thread";
import { barCls, Button, Card, ConfirmModal, cx, Empty, ErrorText, Field, IconButton, inputCls, LoadError, menuItemCls, NewLink, Page, pillSelectCls, Popover, Spinner, switchCls, textareaCls, textLinkCls, upLinkCls, useToast, CloseIcon } from "../components/ui";
import { ApiError, del, get, isCloud, plainID, post, put, type AuthStatus, type Project, type Session } from "../lib/api";
import { SideContext, useLocal, useShared } from "../lib/cloud";
import { useMe } from "../lib/hooks";
import { tip, useCommands } from "../lib/keys";
import { projectNote, useHasProjects, useProject, useProjectActions, useProjectForm, useProjects } from "../lib/projects";
import { useSeen, useSessions } from "../lib/sessions";
import { below } from "../phone/Bar";

// ---------------------------------------------------------------------------
// In the sidebar

export function ProjectList() {
  const q = useProjects();
  const has = useHasProjects();
  const open = useMatch("/sessions/:id/*")?.params.id;
  const within = useSessions().data?.find((s) => s.id === open)?.project_id;
  if (!has) return null;
  const list = (q.data ?? []).filter((p) => p.state !== "archived");
  return (
    <section className="mb-2" data-testid="project-list" aria-label="Projects">
      <h2 className="flex items-center justify-between pl-2 text-caption font-medium text-ink-soft">
        <Link to="/projects" className="inline-flex min-h-6 items-center transition-colors duration-150 hover:text-ink" title="All projects">Projects</Link>
        <Link to="/projects/new" aria-label="New project" {...tip("New project")} className="grid size-6 place-items-center rounded-code transition-colors duration-150 hover:bg-fill hover:text-ink">
          <svg className="size-4" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" aria-hidden><path d="M8 3.5v9M3.5 8h9" /></svg>
        </Link>
      </h2>
      <div className="space-y-0.5">
        {list.map((p) => (
          <ProjectRow key={p.id} p={p} within={p.id === within} />
        ))}
      </div>
    </section>
  );
}

function ProjectRow({ p, within }: { p: Project; within: boolean }) {
  const note = projectNote(p);
  return (
    <NavLink to={`/projects/${p.id}`} aria-label={[p.name, note].filter(Boolean).join(", ")} title={[p.name, note].filter(Boolean).join("\n")}
      className={({ isActive }) => cx("flex h-8 items-center gap-2 rounded-control px-2 transition-colors duration-150", isActive || within ? "bg-selected" : "hover:bg-fill", p.state === "paused" && "text-ink-soft")}>
      <ProjectIcon />
      <span className={cx("min-w-0 flex-1 truncate", p.unread && "font-medium")}>{p.name}</span>
      {p.state === "paused" ? <span className="text-caption text-ink-soft">Paused</span> : <ProjectMark p={p} />}
    </NavLink>
  );
}

// ---------------------------------------------------------------------------
// All of them

export function ProjectsPage() {
  const q = useProjects();
  const has = useHasProjects();
  const all = q.data ?? [];
  const old = all.filter((p) => p.state === "archived");
  const row = (p: Project) => {
    const about = [projectNote(p), !p.mine && `Shared by ${p.owner_id}`, p.mine && p.members.length > 0 && `Shared with ${p.members.length}`].filter(Boolean).join(" · ") || p.goal;
    return (
      <Link key={p.id} to={`/projects/${p.id}`} {...below("/projects")} className="flex min-h-14 items-center gap-3 px-4 py-2 transition-colors duration-150 hover:bg-fill">
        <ProjectIcon />
        <span className="min-w-0 flex-1">
          <span className="block truncate text-title">{p.name}</span>
          {about && <span className="block truncate text-caption text-ink-soft">{about}</span>}
        </span>
        <ProjectMark p={p} />
      </Link>
    );
  };
  return (
    <Page title="Projects" subtitle="One conversation that plans the work and runs its threads."
      actions={has && <NewLink to="/projects/new" {...below("/projects")} label="New project" />}>
      {q.isLoading && has && <Spinner />}
      <LoadError what="The projects" error={q.data ? undefined : q.error} retry={q.refetch} />
      {!has && <Empty title="No projects here.">Projects are on your Cot server. Connect it in the settings.</Empty>}
      {q.data && !all.length && <Empty title="No projects yet.">Make one for work that takes more than one session.</Empty>}
      {all.length > old.length && <Card className="divide-y divide-line overflow-hidden">{all.filter((p) => p.state !== "archived").map(row)}</Card>}
      {old.length > 0 && <><h2 className="mt-6 mb-2 text-title">Archived</h2><Card className="divide-y divide-line overflow-hidden">{old.map(row)}</Card></>}
    </Page>
  );
}

// ---------------------------------------------------------------------------
// One project

const OVERVIEW = "cot.overview";
const ROOMY = 860; // px: the overview or a thread, and a comfortable chat

const svg = { className: "size-4", viewBox: "0 0 16 16", fill: "none", stroke: "currentColor", strokeWidth: 1.3, strokeLinecap: "round", strokeLinejoin: "round", "aria-hidden": true } as const;
export const OverviewIcon = ({ className }: { className?: string }) => <svg {...svg} className={className ?? svg.className}><rect x="2.5" y="2.5" width="11" height="11" rx="2" /><path d="M5 6h6M5 8h6M5 10h4" /></svg>;
const SettingsIcon = () => <svg {...svg}><path d="M2 5h7M12.5 5H14M2 11h1.500M7 11h7" /><circle cx="10.7" cy="5" r="1.7" /><circle cx="5.2" cy="11" r="1.7" /></svg>;
const ExpandIcon = () => <svg {...svg}><path d="M9.5 2.500h4v4M13.5 2.5 9.5 6.500M6.5 13.500h-4v-4M2.5 13.500l4-4" /></svg>;
const CheckIcon = () => <svg {...svg}><path d="m3.5 8.5 3 3 6-7" /></svg>;
const toolCls = (on?: boolean) => cx("grid size-8 shrink-0 place-items-center rounded-control transition-colors duration-150", on ? "bg-selected text-ink" : "text-ink-soft hover:bg-fill hover:text-ink");

// Loads the project of the address and says so if it is not there.
export function WithProject({ children }: { children: (p: Project) => ReactNode }) {
  const { id = "" } = useParams();
  const q = useProject(id);
  return (
    <SideContext.Provider value={isCloud(id) ? "cloud" : "here"}>
      {q.data ? children(q.data) : (
        <div className="h-full p-7 railless:pt-14 phone:p-4">
          {q.isLoading ? <Spinner />
            : q.error instanceof ApiError && q.error.status === 404 ? <Empty title="Project not found." action={<Link className="link" to="/projects">See all projects</Link>}>It may have been deleted.</Empty>
            : <Empty title="This project cannot be shown now.">{q.error?.message}</Empty>}
        </div>
      )}
    </SideContext.Provider>
  );
}

// What the conversation shows when the project does not run as usual.
export function ProjectNotice({ p, className }: { p: Project; className?: string }) {
  const act = useProjectActions(p.id);
  const line = (text: string, label: string, run: () => void, busy: boolean) => (
    <div className={cx("flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-line bg-fill px-5 py-2 phone:px-4", className)} role="status" data-testid="project-notice">
      <span className="min-w-0 flex-1">{text}</span>
      {p.mine && <Button size="sm" busy={busy} onClick={run}>{label}</Button>}
    </div>
  );
  if (p.state !== "active") return line(p.state === "paused" ? "Paused. No thread starts or reports." : "Archived.", p.state === "paused" ? "Resume" : "Restore", () => act.state.mutate("active"), act.state.isPending);
  if (!p.session_id) return line("The conversation of this project was deleted.", "Start a new one", () => act.restart.mutate(), act.restart.isPending);
  return null;
}

export function ProjectPage() {
  return <WithProject>{(p) => <ProjectView key={p.id} p={p} />}</WithProject>;
}

const useSession = (id?: string) => useQuery({ queryKey: ["session", id], queryFn: () => get<Session>(`/sessions/${id}`), enabled: !!id, refetchInterval: 5000 }).data;

function ProjectView({ p }: { p: Project }) {
  const { thread } = useParams();
  const nav = useNavigate();
  const act = useProjectActions(p.id);
  const grid = useRef<HTMLDivElement>(null);
  const side = useThreadWidth();
  const [roomy, setRoomy] = useState(() => innerWidth >= ROOMY + 272); // the sidebar
  const [want, setWant] = useState(() => localStorage.getItem(OVERVIEW) !== "hidden");
  const [over, setOver] = useState(false); // over the chat, where there is no room beside it
  useLayoutEffect(() => {
    const o = new ResizeObserver(() => setRoomy(grid.current!.offsetWidth >= ROOMY));
    o.observe(grid.current!);
    return () => o.disconnect();
  }, []);
  useEffect(() => { setOver(false); }, [thread, roomy]);
  const shown = !thread && (roomy ? want : over);
  // Beside the chat, the overview has the usage, as the details of a session do.
  const details = shown && roomy;
  const [usageSlot, setUsageSlot] = useState<HTMLDivElement | null>(null);
  const toggle = () => {
    if (thread) { nav(`/projects/${p.id}`); setWant(true); localStorage.setItem(OVERVIEW, "shown"); return; }
    if (!roomy) return setOver(!over);
    setWant(!want);
    localStorage.setItem(OVERVIEW, want ? "hidden" : "shown");
  };
  const s = useSession(p.session_id);
  useSeen(s, roomy || !thread);
  const settings = `/projects/${p.id}/settings`;
  useCommands([
    { id: "overview", label: shown ? "Hide the overview" : "Show the overview", group: "Session", run: toggle },
    { id: "project-settings", label: "Project settings", group: "Session", run: () => nav(settings) },
  ]);
  const chat = thread && p.threads?.find((t) => t.id === thread);
  const alone = !!thread && !roomy; // the thread takes the chat's place
  return (
    <div ref={grid} className={cx("relative grid h-full grid-cols-[minmax(0,1fr)] grid-rows-[auto_minmax(0,1fr)]", roomy && shown && "grid-cols-[minmax(0,1fr)_19rem]!")}
      style={roomy && thread ? { gridTemplateColumns: `minmax(0,1fr) ${side.column}` } : undefined}>
      {!alone && (
        <header data-tauri-drag-region="deep" className={cx(barCls.replace("flex-wrap", "flex-nowrap"), "col-start-1 row-start-1", shown && roomy && "col-span-2")}>
          <div className="flex min-w-0 flex-1 items-center gap-2">
            <ProjectIcon />
            <h1 className="min-w-0 truncate text-title" title={p.goal || p.name}>{p.name}</h1>
            <Popover label="Project menu" panelClass="top-full left-0 mt-1 w-60 p-1.5"
              buttonClass="grid size-6 shrink-0 place-items-center rounded-code text-ink-soft transition-colors duration-150 hover:bg-fill hover:text-ink"
              button={<svg className="size-3" viewBox="0 0 12 12" fill="none" stroke="currentColor" strokeWidth="1.4" aria-hidden><path d="M3 4.5l3 3 3-3" strokeLinecap="round" strokeLinejoin="round" /></svg>}>
              {(close) => (
                <>
                  <Link className={menuItemCls} to={settings} onClick={close}>Project settings</Link>
                  {p.session_id && <Link className={menuItemCls} to={`/sessions/${p.session_id}`} onClick={close}>Open as session</Link>}
                  {p.mine && p.state !== "archived" && <button type="button" className={menuItemCls} onClick={() => { close(); act.state.mutate(p.state === "paused" ? "active" : "paused"); }}>{p.state === "paused" ? "Resume" : "Pause"}</button>}
                  {p.mine && <button type="button" className={menuItemCls} onClick={() => { close(); act.state.mutate(p.state === "archived" ? "active" : "archived"); }}>{p.state === "archived" ? "Restore" : "Archive"}</button>}
                </>
              )}
            </Popover>
            {!p.mine && <span className="truncate text-caption text-ink-soft">Shared by {p.owner_id}</span>}
          </div>
          <button type="button" aria-label="Overview" aria-expanded={shown} {...tip(shown ? "Hide the overview" : "Show the overview")} className={toolCls(shown)} onClick={toggle}><OverviewIcon /></button>
          <Link to={settings} aria-label="Project settings" {...tip("Project settings")} className={cx(toolCls(), "-ml-2")}><SettingsIcon /></Link>
        </header>
      )}
      {!alone && (
        <div className="col-start-1 row-start-2 flex min-h-0 flex-col">
          <ProjectNotice p={p} />
          <div className="min-h-0 flex-1">{p.session_id && <Thread key={p.session_id} id={p.session_id} placeholder="Message the project" details={details} usageSlot={usageSlot} />}</div>
        </div>
      )}
      {shown && (
        <div className={cx("min-h-0 overflow-y-auto pt-1 pr-3 pb-6 pl-2", roomy ? "col-start-2 row-start-2" : "absolute top-13 right-0 bottom-0 z-20 w-80 max-w-full")}>
          <aside aria-label="Overview" className={cx("h-fit", roomy ? "rounded-box bg-raised shadow-hairline" : "box box-float")}><Overview p={p} usageRef={details ? setUsageSlot : undefined} /></aside>
        </div>
      )}
      {thread && (
        <section aria-label={chat ? chat.title : "Thread"} className={cx("relative row-span-2 row-start-1 flex min-h-0 min-w-0 flex-col", alone ? "col-start-1" : "col-start-2 border-l border-line")}>
          {!alone && <ResizeHandle label="Resize thread" {...side} />}
          <SmallThread key={thread} p={p} id={thread} alone={alone} />
        </section>
      )}
    </div>
  );
}

// A thread beside its project: its chat and nothing else.
function SmallThread({ p, id, alone }: { p: Project; id: string; alone: boolean }) {
  const s = useSession(id);
  const t = p.threads?.find((t) => t.id === id);
  const act = useProjectActions(p.id);
  useSeen(s, true);
  const title = t?.title || s?.title || "New thread";
  const done = !!s?.done_at;
  return (
    <>
      <header data-tauri-drag-region="deep" className={cx("flex h-13 shrink-0 items-center gap-0.5 pr-3 pl-4", alone && "railless:pl-[84px] edge:pl-[158px]")}>
        <h2 className="min-w-0 flex-1 truncate text-title" title={title}>{title}</h2>
        {s && !["running", "starting", "waiting_permission"].includes(s.status) && (
          <button type="button" aria-label={done ? "Reopen" : "Mark as done"} {...tip(done ? "Reopen" : "Mark as done")} aria-pressed={done} disabled={act.done.isPending} className={cx(toolCls(done))}
            onClick={() => act.done.mutate({ thread: id, done: !done })}><CheckIcon /></button>
        )}
        <Link to={`/sessions/${id}`} aria-label="Open the full session" {...tip("Open the full session")} className={toolCls()}><ExpandIcon /></Link>
        <Link to={`/projects/${p.id}`} aria-label="Close the thread" {...tip("Close")} className={toolCls()}><CloseIcon /></Link>
      </header>
      <div className="min-h-0 flex-1"><Thread id={id} mini placeholder="Reply in the thread" /></div>
    </>
  );
}

// ---------------------------------------------------------------------------
// Settings

function ProjectFields({ f }: { f: ReturnType<typeof useProjectForm> }) {
  const at = useShared();
  const github = !!useQuery({ queryKey: at.key("auth"), queryFn: () => at.get<AuthStatus[]>("/auth") }).data?.find((a) => a.id === "gh")?.connection;
  const { req, set, setSpec, envs, agents } = f;
  return (
    <>
      <Field label="Name"><input className={inputCls} value={req.name} maxLength={100} required onChange={(e) => set({ name: e.target.value })} /></Field>
      <Field label="Goal" hint="Optional. Every thread sees it."><textarea className={textareaCls} rows={2} value={req.goal} onChange={(e) => set({ goal: e.target.value })} /></Field>
      <div className="flex flex-wrap gap-x-4 gap-y-5">
        <label className="block"><span className="mb-1.5 block text-label">Environment</span>
          <select className={cx(pillSelectCls, "h-8")} value={req.spec.environment} onChange={(e) => setSpec({ environment: e.target.value })}>{envs.map((e) => <option key={e}>{e}</option>)}</select>
        </label>
        <div className="min-w-0"><p className="mb-1.5 text-label">Repositories</p><div className="flex min-h-8 items-center"><RepoPicker inForm value={req.spec.repos ?? []} onChange={(repos) => setSpec({ repos })} github={github} /></div></div>
      </div>
      <div className="flex flex-wrap gap-x-4 gap-y-5">
        <AgentFields label="Project agent" value={req.spec.coordinator} agents={agents} onChange={(coordinator) => setSpec({ coordinator })} />
        <AgentFields label="Thread agent" value={req.spec.threads} agents={agents} onChange={(threads) => setSpec({ threads })} />
      </div>
      <Field label="Instructions" hint="Every thread follows them."><textarea className={cx(textareaCls, "max-h-96 min-h-24 [field-sizing:content]")} value={req.instructions} placeholder="Open a pull request for each thread. Keep them small." onChange={(e) => set({ instructions: e.target.value })} /></Field>
      <label className="flex items-center justify-between gap-4 phone:min-h-11">
        <span><span className="block text-label">Ask before starting threads</span><span className="text-caption text-ink-soft">The project suggests them, and you start each one.</span></span>
        <input type="checkbox" role="switch" className={switchCls} checked={req.ask_first} onChange={(e) => set({ ask_first: e.target.checked })} />
      </label>
    </>
  );
}

export function NewProjectPage() {
  const local = useLocal();
  return <SideContext.Provider value={local ? "cloud" : "here"}><NewProject /></SideContext.Provider>;
}

function NewProject() {
  const at = useShared();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  // A session to begin with, from its menu.
  const from = (useLocation().state as { session?: { id: string; title: string } } | null)?.session;
  const f = useProjectForm();
  const create = useMutation({
    mutationFn: async () => {
      const p = await post<Project>(`${at.cloud ? "/cloud" : ""}/projects`, f.req);
      if (from) await post(`/sessions/${from.id}/project`, { project: plainID(p.id) }).catch((e) => toast((e as Error).message, "error"));
      return p;
    },
    onSuccess: (p) => {
      qc.invalidateQueries({ queryKey: ["projects"] });
      qc.invalidateQueries({ queryKey: ["sessions"] });
      nav(`/projects/${p.id}`, { replace: true, ...below("/projects") });
    },
  });
  return (
    <Page title="New project" up={<Link className={upLinkCls} to="/projects">Projects</Link>}>
      {f.loading ? <Spinner /> : (
        <form className="max-w-2xl space-y-5" onSubmit={(e: FormEvent) => { e.preventDefault(); create.mutate(); }}>
          <ErrorText error={f.error} />
          {from && <p className="text-ink-soft">“{from.title || "New session"}” becomes its first thread.</p>}
          <ProjectFields f={f} />
          <ErrorText error={create.error} />
          <div className="flex gap-2">
            <Button type="submit" variant="primary" busy={create.isPending} disabled={!f.req.name.trim() || !f.req.spec.environment}>Create project</Button>
            <Button type="button" variant="ghost" onClick={() => nav(-1)}>Cancel</Button>
          </div>
        </form>
      )}
    </Page>
  );
}

export function ProjectSettingsPage() {
  return <WithProject>{(p) => <ProjectSettings key={p.id} p={p} />}</WithProject>;
}

const Part = ({ title, hint, children }: { title: string; hint?: string; children: ReactNode }) => (
  <section className="max-w-2xl border-t border-line pt-6"><h2 className="text-title">{title}</h2>{hint && <p className="mt-0.5 text-caption text-ink-soft">{hint}</p>}<div className="mt-3">{children}</div></section>
);

function ProjectSettings({ p }: { p: Project }) {
  const nav = useNavigate();
  const qc = useQueryClient();
  const act = useProjectActions(p.id);
  const [dialog, setDialog] = useState<"delete" | "leave" | null>(null);
  const me = useMe().data;
  const memory = useMemory(true, projectOf(p.id));
  const gone = () => { qc.invalidateQueries({ queryKey: ["projects"] }); qc.invalidateQueries({ queryKey: ["sessions"] }); nav("/projects", { replace: true }); };
  return (
    <Page title="Project settings" up={<Link className={upLinkCls} to={`/projects/${p.id}`}>{p.name}</Link>}>
      <div className="space-y-8">
        {p.mine ? <SettingsForm p={p} /> : (
          <div className="max-w-2xl space-y-4">
            <p className="text-ink-soft">Shared by {p.owner_id}, who can change these settings.</p>
            {p.goal && <div><h2 className="mb-1 text-label">Goal</h2><p className="whitespace-pre-wrap">{p.goal}</p></div>}
            {p.instructions && <div><h2 className="mb-1 text-label">Instructions</h2><p className="whitespace-pre-wrap [overflow-wrap:anywhere]">{p.instructions}</p></div>}
            {!p.goal && !p.instructions && <p>No goal or instructions yet.</p>}
          </div>
        )}
        <Part title="Memory">
          {memory.isLoading && <Spinner />}
          <LoadError what="Its memory" error={memory.data ? undefined : memory.error} retry={memory.refetch} />
          {memory.data && !memory.data.on && <p className="text-ink-soft">Memory is off for all sessions of {p.mine ? "yours" : p.owner_id}.</p>}
          {memory.data?.on && <MemoryEditor memory={memory.data} of={projectOf(p.id)} />}
        </Part>
        {p.mine && <People p={p} />}
        <Part title={p.mine ? "This project" : "Leave"}>
          <div className="flex flex-wrap gap-2">
            {p.mine ? (
              <>
                {p.state !== "archived" && <Button busy={act.state.isPending} onClick={() => act.state.mutate(p.state === "paused" ? "active" : "paused")}>{p.state === "paused" ? "Resume" : "Pause"}</Button>}
                <Button disabled={act.state.isPending} onClick={() => act.state.mutate(p.state === "archived" ? "active" : "archived")}>{p.state === "archived" ? "Restore" : "Archive"}</Button>
                <Button variant="ghost" className="text-danger-text!" onClick={() => setDialog("delete")}>Delete…</Button>
              </>
            ) : <Button onClick={() => setDialog("leave")}>Leave project…</Button>}
          </div>
        </Part>
      </div>
      {dialog === "delete" && (
        <ConfirmModal title="Delete project?" action="Delete project" onClose={() => setDialog(null)} run={() => del(`/projects/${p.id}`).then(gone)}>
          This permanently deletes its files and memory. Its threads stay as sessions{p.members.length > 0 && ", and the people you share it with lose them"}.
        </ConfirmModal>
      )}
      {dialog === "leave" && (
        <ConfirmModal title="Leave project?" action="Leave project" onClose={() => setDialog(null)} run={() => del(`/projects/${p.id}/members/${encodeURIComponent(me?.id ?? "")}`).then(gone)}>
          You lose access to its threads. {p.owner_id} can add you again.
        </ConfirmModal>
      )}
    </Page>
  );
}

function SettingsForm({ p }: { p: Project }) {
  const qc = useQueryClient();
  const toast = useToast();
  const f = useProjectForm(p);
  const save = useMutation({
    mutationFn: () => put<Project>(`/projects/${p.id}`, f.req),
    onSuccess: (now) => { f.reset(now); qc.invalidateQueries({ queryKey: ["projects"] }); toast("Saved"); },
  });
  const stale = save.error instanceof ApiError && save.error.status === 409;
  if (f.loading) return <Spinner />;
  return (
    <form className="max-w-2xl space-y-5" onSubmit={(e: FormEvent) => { e.preventDefault(); save.mutate(); }}>
      <ErrorText error={f.error} />
      <ProjectFields f={f} />
      <ErrorText error={save.error} />
      {stale && p.instructions !== f.req.instructions && <div className="on-machine rounded-code bg-machine p-3 text-machine-ink shadow-machine"><Diff c={{ type: "diff", path: "Instructions", old_text: p.instructions, new_text: f.req.instructions }} /></div>}
      <div className="flex gap-2">
        <Button type="submit" variant="primary" busy={save.isPending} disabled={!f.changed || !f.req.name.trim()}>Save</Button>
        {f.changed && <Button type="button" variant="ghost" onClick={() => { save.reset(); f.reset(p); }}>Discard</Button>}
      </div>
    </form>
  );
}

// Whom the owner shares it with.
function People({ p }: { p: Project }) {
  const act = useProjectActions(p.id);
  const [user, setUser] = useState("");
  return (
    <Part title="People" hint="Threads use your plan, logins and secrets, whoever writes.">
      {p.members.length > 0 && (
        <Card className="mb-3 divide-y divide-line">
          {p.members.map((m) => (
            <div key={m} className="flex min-h-11 items-center gap-3 pr-2 pl-4"><span className="min-w-0 flex-1 truncate">{m}</span>
              <IconButton label={`Remove ${m}`} disabled={act.share.isPending} onClick={() => act.share.mutate({ user: m, on: false })}><CloseIcon /></IconButton></div>
          ))}
        </Card>
      )}
      <form className="flex max-w-sm gap-2" onSubmit={(e: FormEvent) => { e.preventDefault(); act.share.mutate({ user: user.trim(), on: true }, { onSuccess: () => setUser("") }); }}>
        <input aria-label="User name" className={inputCls} placeholder="User name on this Cot" value={user} autoCapitalize="off" autoCorrect="off" spellCheck={false} onChange={(e) => setUser(e.target.value)} />
        <Button type="submit" className="shrink-0" busy={act.share.isPending} disabled={!user.trim()}>Share</Button>
      </form>
    </Part>
  );
}

// ---------------------------------------------------------------------------
// From a session

// Whether a session can become a thread, or stop being one.
export const canJoin = (s: Session) => !s.folder && !s.moved && !s.member && !s.automation_id && s.project_role !== "coordinator";

export function useLeaveProject(s: Session) {
  const qc = useQueryClient();
  const toast = useToast();
  return useMutation({
    mutationFn: () => post(`/sessions/${s.id}/project`, { project: "" }),
    onSettled: () => ["projects", "sessions", "session"].forEach((k) => qc.invalidateQueries({ queryKey: [k] })),
    onError: (e) => toast((e as Error).message, "error"),
  });
}

// The projects that a session can go to.
export function JoinProject({ s, onDone }: { s: Session; onDone: () => void }) {
  const qc = useQueryClient();
  const nav = useNavigate();
  const q = useProjects();
  const list = (q.data ?? []).filter((p) => p.mine && p.state !== "archived" && p.id !== s.project_id && isCloud(p.id) === isCloud(s.id));
  const join = useMutation({
    mutationFn: (p: Project) => post(`/sessions/${s.id}/project`, { project: plainID(p.id) }),
    onSuccess: () => { ["projects", "sessions", "session"].forEach((k) => qc.invalidateQueries({ queryKey: [k] })); onDone(); },
  });
  return (
    <div>
      {q.isLoading && <Spinner />}
      {list.map((p) => <button key={p.id} type="button" className={menuItemCls} disabled={join.isPending} onClick={() => join.mutate(p)}><ProjectIcon /><span className="truncate">{p.name}</span></button>)}
      {q.data && !list.length && <p className="px-2.5 py-1.5 text-ink-soft">No other project yet.</p>}
      <ErrorText error={join.error} />
      <button type="button" className={cx(textLinkCls, "mt-2 px-2.5")} onClick={() => { onDone(); nav("/projects/new", { state: { session: { id: s.id, title: s.title } } }); }}>Make a new project from it</button>
    </div>
  );
}
