import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { Link, Navigate, NavLink, useLocation, useNavigate, useParams } from "react-router";
import { ApiError, cloudID, del, get, isCloud, post, serverID, type Session, type Work } from "../lib/api";
import { useVisible } from "../lib/alerts";
import { Badge, barCls, Button, Caution, cx, DoneMark, Empty, ErrorText, Field, inputCls, menuItemCls, Modal, Popover, Spinner, timeAgo, useToast } from "../components/ui";
import { ChangesPanel, PRMark } from "../components/Changes";
import { PlanPanel, SessionBadge, Thread, type PlanDoc } from "../components/Thread";
import { FilesPanel } from "../components/Files";
import { PreviewPanel } from "../components/Preview";
import { PanelBar, SidePanel, useSidePanelWidth } from "../components/SidePanel";
import { tip, useCommands, useShortcut, type ShortcutId } from "../lib/keys";
import { Terminal } from "../components/Terminal";
import { Details, useCopyBranch, type Related } from "../components/Details";
import { ForkModal } from "../components/Fork";
import { BringBackModal, ContinueModal } from "../components/Handoff";
import { PlaceIcon } from "../components/rows";
import { SharedLink } from "../components/SharedLink";
import { hostOf, SideContext, useCloud, useCloudSessions, useCloudTrouble, useShared } from "../lib/cloud";
import { useAgentName } from "../components/Options";
import { environmentLink } from "./Environments";
import { settingsLink } from "./Settings";

const useOwnSessions = () => useQuery({ queryKey: ["sessions"], queryFn: () => get<Session[]>("/sessions"), refetchInterval: 5000, refetchIntervalInBackground: true });

// All sessions: in a local Cot, also those on the server. One that moved is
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
const useOriginal = (id: string) => useOwnSessions().data?.find((s) => isCloud(id) && s.moved?.session === serverID(id));

// The session this one was forked from, and its own forks.
function useRelated(s?: Session): Related {
  const all = useSessions().data;
  return useMemo(() => ({
    origin: s?.forked_from ? all?.find((x) => x.id === s.forked_from) : undefined,
    forks: s ? (all ?? []).filter((x) => x.forked_from === s.id) : [],
  }), [all, s?.id, s?.forked_from]); // eslint-disable-line react-hooks/exhaustive-deps
}

function patchSessions(qc: QueryClient, f: (l: Session[]) => Session[]) {
  for (const k of [["sessions"], ["sessions", "cloud"]]) qc.setQueryData<Session[]>(k, (l) => l && f(l));
}

function DeleteSessionModal({ s, onClose }: { s: Session; onClose: () => void }) {
  const qc = useQueryClient();
  const nav = useNavigate();
  const toast = useToast();
  const original = useOriginal(s.id);
  const work = useQuery({ queryKey: ["work", s.id], queryFn: () => get<Work>(`/sessions/${s.id}/work`), gcTime: 0, staleTime: 0, retry: false });
  const unsaved = !!work.data && (!work.data.known || work.data.repos.length > 0);
  const remove = useMutation({
    // Only override the server's check for what is shown here.
    mutationFn: async () => {
      await del(`/sessions/${s.id}${unsaved ? "?force=true" : ""}`);
      // Or the copy here would take its place in the list.
      if (original) await del(`/sessions/${original.id}`).catch((e) => toast((e as Error).message, "error"));
    },
    onSuccess: () => {
      patchSessions(qc, (l) => l.filter((x) => x.id !== s.id && x.id !== original?.id));
      qc.invalidateQueries({ queryKey: ["sessions"] });
      onClose();
      nav("/");
    },
    onError: () => work.refetch(),
  });
  return (
    <Modal title="Delete session?" onClose={onClose}>
      <div className="space-y-4">
        <p>
          {s.folder ? <>This permanently deletes the conversation. The folder <span className="font-mono text-code-small break-all">{s.folder}</span> and its files stay.</>
            : work.data?.shared
            ? "This permanently deletes the conversation. Its files are kept, because another session uses them too."
            : "This permanently deletes the conversation and every file in this session."}
          {original && <> Its folder on this computer, <span className="font-mono text-code-small break-all">{original.folder}</span>, stays, without the work done in the cloud.</>}
        </p>
        {work.isFetching ? (
          <p className="flex items-center gap-2 text-ink-soft"><Spinner className="size-3.5" /> Checking for unsaved work…</p>
        ) : work.data && !work.data.known ? (
          <Caution>Cot could not check for unsaved work. Anything not pushed will be lost.</Caution>
        ) : unsaved ? (
          <Caution data-testid="unsaved-work">
            <p className="font-medium">This work is not pushed anywhere and will be lost:</p>
            <ul className="mt-1 list-disc pl-5">
              {work.data!.repos.map((r) => (
                <li key={r.path}>
                  <span className="font-mono text-code-small">{r.path}</span>{r.branch && ` (${r.branch})`}:{" "}
                  {[
                    r.uncommitted && `${r.uncommitted} uncommitted file${r.uncommitted > 1 ? "s" : ""}`,
                    r.unpushed && `${r.unpushed} unpushed commit${r.unpushed > 1 ? "s" : ""}`,
                    r.stashes && `${r.stashes} stash${r.stashes > 1 ? "es" : ""}`,
                  ].filter(Boolean).join(", ")}
                </li>
              ))}
            </ul>
          </Caution>
        ) : work.data && !work.data.shared && !s.folder && !s.moved ? (
          <p className="text-ink-soft">No uncommitted or unpushed git work found.</p>
        ) : null}
        <ErrorText error={work.error ?? remove.error} />
        <div className="flex justify-end gap-2">
          <Button variant="ghost" data-autofocus onClick={onClose}>Cancel</Button>
          <Button variant="danger" busy={remove.isPending} disabled={work.isFetching || !work.data} onClick={() => remove.mutate()}>
            {unsaved ? "Delete anyway" : "Delete session"}
          </Button>
        </div>
      </div>
    </Modal>
  );
}

function RenameModal({ s, onClose }: { s: Session; onClose: () => void }) {
  const qc = useQueryClient();
  const [title, setTitle] = useState(s.title);
  const rename = useMutation({
    mutationFn: () => post(`/sessions/${s.id}/title`, { title }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["session", s.id] });
      qc.invalidateQueries({ queryKey: ["sessions"] });
      onClose();
    },
  });
  return (
    <Modal title="Rename session" onClose={onClose}>
      <form className="space-y-4" onSubmit={(e: FormEvent) => { e.preventDefault(); rename.mutate(); }}>
        <Field label="Name">
          <input className={inputCls} value={title} maxLength={200} autoFocus onFocus={(e) => e.target.select()} onChange={(e) => setTitle(e.target.value)} />
        </Field>
        <ErrorText error={rename.error} />
        <div className="flex justify-end gap-2">
          <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" busy={rename.isPending} disabled={!title.trim()}>Rename</Button>
        </div>
      </form>
    </Modal>
  );
}

// The environment may be paused: resume it before connecting.
function SessionTerminal({ id }: { id: string }) {
  const qc = useQueryClient();
  const resume = useMutation({
    mutationFn: () => post<Session>(`/sessions/${id}/resume`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["sessions"] }),
  });
  const { mutate } = resume;
  useEffect(() => mutate(), [mutate, id]);
  if (resume.isSuccess) return <Terminal kind="sessions" name={id} title="Terminal" />;
  return (
    <div className="flex h-full flex-col">
    <PanelBar title="Terminal" />
    <div className="flex min-h-0 flex-1 flex-col items-center justify-center gap-3 p-6 text-ink-soft">
      {resume.error ? (
        <>
          <ErrorText error={resume.error} />
          <Button onClick={() => mutate()}>Try again</Button>
        </>
      ) : (
        <span className="flex items-center gap-2"><Spinner /> Opening the environment…</span>
      )}
    </div>
    </div>
  );
}

const icon = { className: "size-4", viewBox: "0 0 16 16", fill: "none", stroke: "currentColor", strokeWidth: 1.3, strokeLinecap: "round", strokeLinejoin: "round", "aria-hidden": true } as const;

function ChangesIcon() {
  return <svg {...icon}><path d="M4.5 2.5h5l3 3v8h-8z" /><path d="M9.5 2.5v3h3M6.5 8.5h3M8 7v3M6.5 12h3" /></svg>;
}

function FilesIcon() {
  return <svg {...icon}><path d="M2 4.5a1 1 0 0 1 1-1h3l1.5 1.5H13a1 1 0 0 1 1 1V12a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1z" /></svg>;
}

function PreviewIcon() {
  return <svg {...icon}><rect x="2" y="3" width="12" height="10" rx="2" /><path d="M2 6.2h12M4.3 4.6h.01M6.3 4.6h.01" /></svg>;
}

function PlanIcon() {
  return <svg {...icon}><rect x="3" y="2.5" width="10" height="11" rx="1.5" /><path d="M5.5 5.5h5M5.5 8h5M5.5 10.5h3" /></svg>;
}

function TerminalIcon() {
  return <svg {...icon}><rect x="2" y="3" width="12" height="10" rx="2" /><path d="M5 6.5 7 8 5 9.5M8.5 10H11" /></svg>;
}

function DetailsIcon() {
  return <svg {...icon}><rect x="2" y="2.5" width="12" height="11" rx="2" /><path d="M5 6h6M5 8h6M5 10h4" /></svg>;
}

const toggleCls = (open: boolean) => cx(
  "inline-flex h-8 min-w-8 items-center justify-center gap-1.5 rounded-control px-2 transition-colors duration-150",
  open ? "bg-selected text-ink" : "text-ink-soft hover:bg-fill hover:text-ink",
);

// Under the title while the details are not shown: where the agent works, and
// the branch to copy. The environment links to its settings, where its scripts
// can be changed.
function Where({ s }: { s: Session }) {
  const copy = useCopyBranch();
  const repo = s.repos?.[0];
  const branch = s.changes?.branch;
  if (!s.environment && !repo && !branch) return null;
  return (
    <p className="flex min-w-0 items-center gap-1.5 text-caption text-ink-soft" data-testid="where">
      {s.environment && (
        <SharedLink to={environmentLink(s.environment)} className="flex shrink-0 items-center gap-1 transition-colors duration-150 hover:text-ink" {...tip("Environment settings")}>
          <svg className="size-3" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinejoin="round" aria-hidden><path d="M8 1.8 13.5 4.8v6.4L8 14.2 2.5 11.2V4.8z" /><path d="M2.5 4.8 8 7.8l5.5-3M8 7.8v6.4" /></svg>
          {s.environment}
        </SharedLink>
      )}
      {s.environment && (repo || branch) && <span aria-hidden className={cx(!branch && "sm:hidden")}>·</span>}
      {/* Wide enough, the title has it. */}
      {repo && <span className="truncate sm:hidden" title={s.repos!.join("\n")}>{repo}{s.repos!.length > 1 && ` +${s.repos!.length - 1}`}</span>}
      {repo && branch && <span aria-hidden className="sm:hidden">·</span>}
      {branch && (
        <button type="button" className="min-w-0 truncate font-mono text-code-small transition-colors duration-150 hover:text-ink" {...tip("Copy the branch name")}
          onClick={() => copy(branch)}>
          {branch}
        </button>
      )}
    </p>
  );
}

const DETAILS = "cot.details";
const ROOMY = 1000; // px: the details and a comfortable chat

export function SessionPage() {
  const { id = "" } = useParams();
  return <SideContext.Provider value={isCloud(id) ? "cloud" : "here"}><SessionView id={id} /></SideContext.Provider>;
}

function SessionView({ id }: { id: string }) {
  const agentName = useAgentName();
  const shared = useShared();
  const original = useOriginal(id);
  const there = useCloudSessions().data;
  const loc = useLocation();
  const terminal = loc.pathname.endsWith("/terminal");
  const changes = loc.pathname.endsWith("/changes");
  const files = loc.pathname.endsWith("/files");
  const preview = loc.pathname.endsWith("/preview");
  const planOpen = loc.pathname.endsWith("/plan");
  const q = useQuery({ queryKey: ["session", id], queryFn: () => get<Session>(`/sessions/${id}`), refetchInterval: 5000 });
  const [dialog, setDialog] = useState<"rename" | "delete" | "fork" | "continue" | "bring" | null>(null);
  const nav = useNavigate();
  const related = useRelated(q.data);

  // Looking at a finished session makes it read.
  const qc = useQueryClient();
  const visible = useVisible();
  const unread = !!q.data?.unread && visible;
  useEffect(() => {
    if (!unread) return;
    const seen = (s: Session) => (s.id === id ? { ...s, unread: false } : s);
    post(`/sessions/${id}/seen`).then(() => {
      qc.setQueryData<Session>(["session", id], (s) => s && seen(s));
      patchSessions(qc, (l) => l.map(seen));
    }, () => {});
  }, [unread, id, qc]);

  const side = useSidePanelWidth();
  // Panel bars leave room for the buttons that sit over them.
  const navRef = useRef<HTMLElement>(null);
  const gridRef = useRef<HTMLDivElement>(null);
  // The details need room beside the chat, and give way to a side panel.
  const [roomy, setRoomy] = useState(() => innerWidth >= ROOMY + 272); // the sidebar
  const [wantDetails, setWantDetails] = useState(() => localStorage.getItem(DETAILS) !== "hidden");
  useEffect(() => localStorage.setItem(DETAILS, wantDetails ? "shown" : "hidden"), [wantDetails]);
  const panelOpen = changes || files || terminal || preview || planOpen;
  const canDetail = roomy && !panelOpen;
  const details = canDetail && wantDetails;
  const [usageSlot, setUsageSlot] = useState<HTMLDivElement | null>(null);
  useLayoutEffect(() => {
    const nav = navRef.current, grid = gridRef.current;
    if (!nav || !grid) return;
    const ro = new ResizeObserver(() => {
      grid.style.setProperty("--panel-buttons", `${nav.offsetWidth}px`);
      setRoomy(grid.offsetWidth >= ROOMY);
    });
    ro.observe(nav);
    ro.observe(grid);
    return () => ro.disconnect();
  });
  // Side panels: the same key opens and closes one.
  const hasRepos = !!q.data?.changes?.repo_count || !!q.data?.changes?.files || changes;
  const panels = [
    { key: "changes", path: "/changes", label: "Changes", open: changes, there: hasRepos },
    { key: "files", path: "/files", label: "Files", open: files, there: true },
    { key: "terminal", path: "/terminal", label: "Terminal", open: terminal, there: true },
  ] as const;
  // Closing the panel the focus is in returns it to the message box, once the
  // panel is gone: navigation can render after the next frame, and focus would
  // fall to the page when the panel unmounts.
  const refocus = useRef(false);
  const flip = (p: { open: boolean; path: string }) => {
    refocus.current = p.open && !!document.activeElement?.closest("[data-side-panel]");
    nav(`/sessions/${id}${p.open ? "" : p.path}`);
  };
  useEffect(() => {
    if (!refocus.current || changes || files || terminal || preview || planOpen) return;
    refocus.current = false;
    document.querySelector<HTMLElement>("textarea[aria-label=Message]")?.focus();
  }, [changes, files, terminal, preview, planOpen]);
  useShortcut("changes", () => flip(panels[0]), !!q.data && hasRepos);
  useShortcut("files", () => flip(panels[1]), !!q.data);
  useShortcut("terminal", () => flip(panels[2]), !!q.data);
  // The newest plan, which the thread finds. A plan that waits for approval
  // opens beside the chat once, where there is room and no other panel is open.
  const [plan, setPlan] = useState<PlanDoc>();
  // The app itself cannot show the previews of a server yet.
  const previewPage = shared.page(`/sessions/${isCloud(id) ? serverID(id) : id}/preview`);
  const planPanel = { path: "/plan", open: planOpen, there: !!plan || planOpen };
  const previewPanel = { path: "/preview", open: preview };
  const offered = useRef(new Set<string>());
  useEffect(() => {
    if (!plan?.pending || offered.current.has(plan.requestId)) return;
    offered.current.add(plan.requestId);
    if (!changes && !files && !terminal && !preview && !planOpen && matchMedia("(min-width: 80rem)").matches) nav(`/sessions/${id}/plan`);
  }, [plan?.pending, plan?.requestId]); // eslint-disable-line react-hooks/exhaustive-deps
  useCommands(q.data ? [
    ...panels.filter((p) => p.there).map((p) => ({ id: p.key, label: `${p.open ? "Close" : "Open"} ${p.label}`, group: "Session", keys: p.key as ShortcutId, run: () => flip(p) })),
    ...(q.data.folder ? [] : [{ id: "preview", label: `${preview ? "Close" : "Open"} Preview`, group: "Session", run: () => (previewPage ? void window.open(previewPage, "_blank", "noopener") : flip(previewPanel)) }]),
    ...(planPanel.there ? [{ id: "plan", label: `${planOpen ? "Close" : "Open"} Plan`, group: "Session", run: () => flip(planPanel) }] : []),
    ...(canDetail ? [{ id: "details", label: `${details ? "Hide" : "Show"} the details`, group: "Session", run: () => setWantDetails(!details) }] : []),
    ...(q.data.folder && !q.data.moved ? [{ id: "continue", label: "Continue in the cloud…", group: "Session", run: () => setDialog("continue") }] : []),
    ...(original && !q.data.moved ? [{ id: "bring", label: "Bring back to this computer…", group: "Session", run: () => setDialog("bring") }] : []),
    ...(canFork(q.data) ? [{ id: "fork", label: "Fork session…", group: "Session", run: () => setDialog("fork") }] : []),
    { id: "rename", label: "Rename session…", group: "Session", run: () => setDialog("rename") },
    { id: "delete", label: "Delete session…", group: "Session", run: () => setDialog("delete") },
  ] : []);

  if (q.isLoading) return <div className="h-full p-7 text-ink-soft md:railless:pt-14"><Spinner /></div>;
  if (!q.data && !(q.error instanceof ApiError && q.error.status === 404))
    return (
      <div className="h-full p-7 md:railless:pt-14">
        <Empty title="This session cannot be shown now." action={shared.cloud && <Link className="link" to={settingsLink("cloud")}>Open the cloud settings</Link>}>{q.error?.message}</Empty>
      </div>
    );
  if (!q.data)
    return (
      <div className="h-full p-7 md:railless:pt-14">
        <Empty title="Session not found." action={<Link className="link" to="/">Start a new session</Link>}>It may have been deleted.</Empty>
      </div>
    );
  const s = q.data;
  // It went on in the cloud: so does this page.
  const now = s.moved?.session && !isCloud(id) && there?.find((x) => !x.moved && x.id === cloudID(s.moved!.session!));
  if (now) return <Navigate to={`/sessions/${now.id}${loc.pathname.slice(`/sessions/${id}`.length)}`} replace />;
  // Opens its side panel, or closes it.
  const toggle = (path: string, open: boolean, key: ShortcutId | undefined, label: string) => ({
    to: `/sessions/${id}${open ? "" : path}`,
    "aria-expanded": open,
    ...tip(open ? `Close ${label}` : `Open ${label}`, key),
    "aria-label": label,
    className: toggleCls(open),
  });
  // A grid, so that the side panel can take the full height beside the header
  // and the thread, or cover the thread under the header where there is no room.
  return (
    <div ref={gridRef} className={cx("relative grid h-full grid-cols-[minmax(0,1fr)] grid-rows-[auto_minmax(0,1fr)]", panelOpen && "xl:grid-cols-[minmax(0,1fr)_var(--side)]", details && "grid-cols-[minmax(0,1fr)_18.5rem]!")}
      style={{ "--side": side.column } as React.CSSProperties}>
      {/* Part of the page, not a panel: in the Mac app it is the title bar. */}
      <header data-tauri-drag-region="deep" className={cx(barCls.replace("flex-wrap", "flex-nowrap"), "col-start-1 row-start-1", details && "col-span-2")}>
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 items-center gap-1.5">
            <span className="hidden min-w-0 shrink items-center gap-2 text-ink-soft sm:flex" title={repoNames(s).join("\n")}>
              <PlaceIcon cloud={inCloud(s)} /><span className="truncate">{place(s)}</span>
              {repoNames(s).length > 1 && <span className="shrink-0 text-caption">+{repoNames(s).length - 1}</span>}
              <span aria-hidden className="mx-0.5">/</span>
            </span>
            <h1 className="min-w-12 shrink-[0.5] truncate text-title" title={s.title}>{s.title || "New session"}</h1>
            <Popover label="Session menu" tip="Fork, rename, delete and details" panelClass="top-full left-0 mt-1 w-72 p-1.5"
              buttonClass="grid size-6 shrink-0 place-items-center rounded-code text-ink-soft transition-colors duration-150 hover:bg-fill hover:text-ink"
              button={<svg className="size-3" viewBox="0 0 12 12" fill="none" stroke="currentColor" strokeWidth="1.4" aria-hidden><path d="M3 4.5l3 3 3-3" strokeLinecap="round" strokeLinejoin="round" /></svg>}>
              {(close) => (
                <>
                  {s.folder && !s.moved && <button type="button" className={menuItemCls} onClick={() => { close(); setDialog("continue"); }}>Continue in the cloud…</button>}
                  {original && !s.moved && <button type="button" className={menuItemCls} onClick={() => { close(); setDialog("bring"); }}>Bring back to this computer…</button>}
                  {canFork(s) && <button type="button" className={menuItemCls} onClick={() => { close(); setDialog("fork"); }}>Fork…</button>}
                  <button type="button" className={menuItemCls} onClick={() => { close(); setDialog("rename"); }}>Rename…</button>
                  <button type="button" className={cx(menuItemCls, "text-danger-text")} onClick={() => { close(); setDialog("delete"); }}>Delete…</button>
                  <dl className="mt-1.5 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 border-t border-line px-2.5 pt-2 pb-1 text-caption">
                    <dt className="text-ink-soft">Agent</dt><dd>{agentName(s.harness)}</dd>
                    <dt className="text-ink-soft">{s.folder ? "Folder" : "Environment"}</dt><dd className="break-all">{s.folder || s.environment || "Deleted"}</dd>
                    {!!s.repos?.length && <><dt className="text-ink-soft">{s.repos.length > 1 ? "Repositories" : "Repository"}</dt><dd className="break-all">{s.repos.join(", ")}</dd></>}
                    {s.changes?.branch && <><dt className="text-ink-soft">Branch</dt><dd className="font-mono break-all">{s.changes.branch}</dd></>}
                    <dt className="text-ink-soft">Folder</dt><dd className="font-mono break-all">{s.cwd}</dd>
                    {related.origin && <><dt className="text-ink-soft">Forked from</dt><dd><Link className="link" to={`/sessions/${related.origin.id}`} onClick={close}>{related.origin.title || "New session"}</Link></dd></>}
                    {related.forks.length > 0 && <><dt className="text-ink-soft">{related.forks.length > 1 ? "Forks" : "Fork"}</dt><dd>{related.forks.map((f) => <Link key={f.id} className="link block w-fit" to={`/sessions/${f.id}`} onClick={close}>{f.title || "New session"}</Link>)}</dd></>}
                  </dl>
                </>
              )}
            </Popover>
            <span className="ml-1 hidden shrink-0 sm:block"><SessionBadge s={s.status} /></span>
          </div>
          {/* On a phone the status has no room beside the title. */}
          <div className="flex items-center gap-1.5">
            <span className="contents sm:hidden"><SessionBadge s={s.status} /></span>
            {!details && <div className={cx("min-w-0", s.status !== "idle" && s.status !== "ended" && "hidden sm:block")}><Where s={s} /></div>}
          </div>
        </div>
        {/* Beside a wide side panel the buttons stay in the top-right corner,
            where they are when it is closed. */}
        <nav ref={navRef} aria-label="Side panel" className={cx("flex shrink-0 gap-0.5", panelOpen && "xl:absolute xl:top-2.5 xl:right-3 xl:z-10")}>
          {canDetail && (
            <button type="button" aria-label="Details" aria-expanded={details} {...tip(details ? "Hide the details" : "Show the details")}
              className={toggleCls(details)} onClick={() => setWantDetails(!details)}><DetailsIcon /></button>
          )}
          {hasRepos && (
            <Link {...toggle("/changes", changes, "changes", "Changes")}>
              <ChangesIcon />
            </Link>
          )}
          <Link {...toggle("/files", files, "files", "Files")}><FilesIcon /></Link>
          <Link {...toggle("/terminal", terminal, "terminal", "Terminal")}><TerminalIcon /></Link>
          {previewPage ? <a href={previewPage} target="_blank" rel="noreferrer" aria-label="Preview" {...tip("Open Preview in your browser")} className={toggleCls(false)}><PreviewIcon /></a>
            : !s.folder && <Link {...toggle("/preview", preview, undefined, "Preview")}><PreviewIcon /></Link>}
          {planPanel.there && <Link {...toggle("/plan", planOpen, undefined, "Plan")}><PlanIcon /></Link>}
        </nav>
      </header>
      <div className={cx("col-start-1 row-start-2 flex min-h-0 flex-col", panelOpen && "hidden xl:flex")}>
        {s.workspace_status === "error" && (
          <div className="px-4"><ErrorText error="This session's copy of the environment is broken. You can still read the conversation." /></div>
        )}
        <div className="min-h-0 flex-1"><Thread key={id} id={id} onPlan={setPlan} details={details} usageSlot={usageSlot} panelOpen={panelOpen} planShown={planOpen} onShowPlan={() => nav(`/sessions/${id}/plan`)} /></div>
      </div>
      {details && <div className="col-start-2 row-start-2 min-h-0 overflow-y-auto pt-1 pr-3 pb-3"><Details s={s} related={related} usageRef={setUsageSlot} onContinue={s.folder && !s.moved ? () => setDialog("continue") : undefined} onBring={original && !s.moved ? () => setDialog("bring") : undefined} /></div>}
      {panelOpen && (
        <SidePanel width={side.width} change={side.change} className="col-start-1 row-start-2 xl:col-start-2 xl:row-span-2 xl:row-start-1">
          {changes ? <ChangesPanel key={id} s={s} /> : files ? <FilesPanel key={id} s={s} /> : preview ? <PreviewPanel key={id} s={s} /> : planOpen ? <PlanPanel plan={plan} /> : <SessionTerminal key={id} id={id} />}
        </SidePanel>
      )}
      {dialog === "delete" && <DeleteSessionModal s={s} onClose={() => setDialog(null)} />}
      {dialog === "fork" && <ForkModal s={s} onClose={() => setDialog(null)} />}
      {dialog === "continue" && <ContinueModal s={s} onClose={() => setDialog(null)} />}
      {dialog === "bring" && original && <BringBackModal s={s} original={original} onClose={() => setDialog(null)} />}
      {dialog === "rename" && <RenameModal s={s} onClose={() => setDialog(null)} />}
    </div>
  );
}

const baseName = (path: string) => path.slice(path.lastIndexOf("/") + 1);
// The repositories picked for a session, or else those found in its sandbox.
const repoNames = (s: Session) => (s.repos?.length ? s.repos : (s.changes?.git ?? []).map((r) => r.name));
// The repository the agent works in, or else the environment.
const place = (s: Session) => (repoNames(s).length ? baseName(repoNames(s)[0]) : s.cwd && s.cwd !== "/home/dev" ? baseName(s.cwd) : s.environment);

// A session in a folder of this computer has no sandbox to copy.
const canFork = (s: Session) => !s.folder && !s.moved && s.workspace_status !== "error";

// Sessions that work on this computer have a folder; one that moved is in the
// cloud.
const inCloud = (s: Session) => !s.folder || !!s.moved;

function SessionRow({ s }: { s: Session }) {
  const waiting = s.status === "waiting_permission";
  const busy = s.status === "running" || s.status === "starting";
  const title = s.title || "New session";
  const repos = repoNames(s);
  const pr = s.changes?.git?.find((r) => r.pr)?.pr;
  const step = (waiting || busy) && s.step;
  return (
    <NavLink
      to={`/sessions/${s.id}`} title={[title, ...(step ? [step] : []), ...repos, ...(s.folder && !s.moved ? [s.folder] : [])].join("\n")}
      className={({ isActive }) => cx("block rounded-control px-2 py-2 transition-colors duration-150", isActive ? "rim bg-selected" : "hover:bg-fill")}
    >
      {({ isActive }) => {
        const done = s.unread && !isActive;
        return (
          <>
            <div className="flex items-center gap-2 text-caption text-ink-soft">
              <PlaceIcon cloud={inCloud(s)} />
              <span className="min-w-0 flex-1 truncate" data-testid="repos">{s.moved ? `On ${s.moved.name}` : repos.join(", ") || "No repository"}</span>
              <span className="shrink-0 tabular-nums">{timeAgo(s.active_at).replace(" ago", "")}</span>
              {/* Only a mark: the group's heading says it in words. */}
              {waiting || busy ? <span aria-hidden className={cx("size-1.5 shrink-0 rounded-full", waiting ? "bg-warning-text" : "animate-live bg-live")} /> : done && <DoneMark />}
            </div>
            <div className="mt-0.5 flex items-center gap-2">
              <span className={cx("min-w-0 flex-1 truncate text-body", isActive || done || waiting ? "font-medium" : "text-ink-medium")}>{title}</span>
              {pr && <PRMark pr={pr} />}
            </div>
            {s.workspace_status === "error" && <div className="mt-1"><Badge status="error">Broken</Badge></div>}
          </>
        );
      }}
    </NavLink>
  );
}

const groups: { name: string; has: (s: Session) => boolean }[] = [
  { name: "Waiting on you", has: (s) => s.status === "waiting_permission" },
  { name: "Working", has: (s) => s.status === "running" || s.status === "starting" },
  { name: "Recent", has: (s) => s.status === "idle" || s.status === "ended" },
];

// In the order of the rail.
export const ordered = (l: Session[]) => groups.flatMap((g) => l.filter(g.has));

// Why the list may lack the sessions of the server.
function CloudNote() {
  const cloud = useCloud().data;
  const trouble = useCloudTrouble();
  if (!cloud?.url) return null;
  const text = trouble ? trouble
    : cloud.outdated === "server" ? `${hostOf(cloud.url)} runs an older Cot. Update it.`
    : cloud.outdated === "here" ? "This computer runs an older Cot than the server. Update the app." : "";
  if (!text) return null;
  return <Link to={settingsLink("cloud")} className="block rounded-control px-2 py-1.5 text-caption text-warning-text transition-colors duration-150 hover:bg-fill" data-testid="cloud-note">{text}</Link>;
}

export function SessionList() {
  const q = useSessions();
  const found = q.data ?? [];
  return (
    <>
      <div className="-mx-1 min-h-0 flex-1 overflow-y-auto px-1 py-1" data-testid="session-list">
        <ErrorText error={q.error} />
        <CloudNote />
        {q.data?.length === 0 && <p className="px-2 py-2 text-ink-soft">No sessions yet.</p>}
        {groups.map((g) => {
          const list = found.filter(g.has);
          return list.length > 0 && (
            <section key={g.name} className="mb-2">
              <h2 className="flex justify-between px-2 pt-1 pb-1 text-caption font-medium text-ink-soft">{g.name}<span className="tabular-nums" aria-hidden>{list.length}</span></h2>
              <div className="space-y-0.5">{list.map((s) => <SessionRow key={s.id} s={s} />)}</div>
            </section>
          );
        })}
      </div>
    </>
  );
}
