import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { Link, Navigate, NavLink, useLocation, useNavigate, useParams } from "react-router";
import { ApiError, cloudID, get, isCloud, post, serverID, type Automation, type Session } from "../lib/api";
import { barCls, Button, cx, DoneMark, Empty, ErrorText, FailedMark, LoadError, menuItemCls, Modal, Popover, Spinner, StateDot, timeAgo, upLinkCls } from "../components/ui";
import { ChangesPanel, PRMark } from "../components/Changes";
import { BrokenNotice, SessionBadge } from "../components/Messages";
import { PlanPanel, Thread } from "../components/Thread";
import type { PlanDoc } from "../lib/conversation";
import { canArrive, canFork, failureOf, groups, inCloud, listed, place, repoNames, rowLabel, useRelated, useSeen, useSessions } from "../lib/sessions";
import { DeleteSessionModal, RenameModal } from "../components/SessionDialogs";
import { FilesPanel } from "../components/Files";
import { PreviewPanel } from "../components/Preview";
import { PanelBar, PanelView, SidePanel, useSidePanelWidth } from "../components/SidePanel";
import { tip, useCommands, useShortcut, type ShortcutId } from "../lib/keys";
import { Terminal } from "../components/Terminal";
import { Details, useCopyBranch } from "../components/Details";
import { useLearning } from "../components/Memory";
import { ForkModal } from "../components/Fork";
import { ArriveModal, ContinueModal } from "../components/Handoff";
import { PlaceIcon } from "../components/rows";
import { filesFreed, FreedPanel, StorageNote } from "../components/Storage";
import { SharedLink } from "../components/SharedLink";
import { hostOf, SideContext, useCloud, useCloudSessions, useCloudTrouble, useShared } from "../lib/cloud";
import { useAgentName } from "../components/Options";
import { canJoin, JoinProject, ProjectList, useLeaveProject } from "./Projects";
import { useHasProjects, useProject } from "../lib/projects";
import { environmentLink } from "./Environments";
import { settingsLink } from "./Settings";

// The environment may be paused: resume it before connecting.
export function SessionTerminal({ id, keys }: { id: string; keys?: boolean }) {
  const qc = useQueryClient();
  const resume = useMutation({
    mutationFn: () => post<Session>(`/sessions/${id}/resume`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["sessions"] }),
  });
  const { mutate } = resume;
  useEffect(() => mutate(), [mutate, id]);
  if (resume.isSuccess) return <Terminal kind="sessions" name={id} title="Terminal" keys={keys} />;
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
  const branch = s.changes?.branch;
  if (!s.environment && !branch) return null;
  return (
    <p className="flex min-w-0 items-center gap-1.5 text-caption text-ink-soft" data-testid="where">
      {s.environment && (
        <SharedLink to={environmentLink(s.environment)} className="flex shrink-0 items-center gap-1 transition-colors duration-150 hover:text-ink" {...tip("Environment settings")}>
          <svg className="size-3" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinejoin="round" aria-hidden><path d="M8 1.8 13.5 4.8v6.4L8 14.2 2.5 11.2V4.8z" /><path d="M2.5 4.8 8 7.8l5.5-3M8 7.8v6.4" /></svg>
          {s.environment} environment
        </SharedLink>
      )}
      {s.environment && branch && <span aria-hidden>·</span>}
      {branch && (
        <button type="button" className="min-w-0 truncate font-mono text-code-small transition-colors duration-150 hover:text-ink" {...tip("Copy the branch name")}
          onClick={() => copy(branch)}>
          {branch}
        </button>
      )}
    </p>
  );
}

function LearningItem({ s, onDone }: { s: Session; onDone: () => void }) {
  const learning = useLearning(s);
  return learning && <button type="button" className={menuItemCls} onClick={() => { learning.toggle(); onDone(); }}>{learning.label}</button>;
}

// Takes the session into a project or out of it.
function ProjectItems({ s, onJoin, onDone }: { s: Session; onJoin: () => void; onDone: () => void }) {
  const leave = useLeaveProject(s);
  if (!canJoin(s)) return null;
  return (
    <>
      <button type="button" className={menuItemCls} onClick={() => { onDone(); onJoin(); }}>{s.project_id ? "Move to another project…" : "Add to project…"}</button>
      {s.project_id && <button type="button" className={menuItemCls} onClick={() => { onDone(); leave.mutate(); }}>Remove from the project</button>}
    </>
  );
}

// Where a session works, and the sessions it is related to.
export function SessionFacts({ s, related, onFollow, className }: { s: Session; related: ReturnType<typeof useRelated>; onFollow?: () => void; className?: string }) {
  const agentName = useAgentName();
  return (
    <dl className={cx("grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1", className)}>
      <dt className="text-ink-soft">Agent</dt><dd>{agentName(s.harness)}</dd>
      <dt className="text-ink-soft">{s.folder ? "Folder" : "Environment"}</dt><dd className="break-all">{s.folder || s.environment || "Deleted"}</dd>
      {!!s.repos?.length && <><dt className="text-ink-soft">{s.repos.length > 1 ? "Repositories" : "Repository"}</dt><dd className="break-all">{s.repos.join(", ")}</dd></>}
      {s.changes?.branch && <><dt className="text-ink-soft">Branch</dt><dd className="font-mono break-all">{s.changes.branch}</dd></>}
      <dt className="text-ink-soft">Folder</dt><dd className="font-mono break-all">{s.cwd}</dd>
      {related.origin && <><dt className="text-ink-soft">Forked from</dt><dd><Link className="link" to={`/sessions/${related.origin.id}`} onClick={onFollow}>{related.origin.title || "New session"}</Link></dd></>}
      {related.forks.length > 0 && <><dt className="text-ink-soft">{related.forks.length > 1 ? "Forks" : "Fork"}</dt><dd>{related.forks.map((f) => <Link key={f.id} className="link block w-fit" to={`/sessions/${f.id}`} onClick={onFollow}>{f.title || "New session"}</Link>)}</dd></>}
    </dl>
  );
}

const DETAILS = "cot.details";
const ROOMY = 1000; // px: the details and a comfortable chat

// Room for the chat and a side panel next to each other.
const wideWindow = matchMedia("(min-width: 80rem)");
const useWide = () => useSyncExternalStore((f) => { wideWindow.addEventListener("change", f); return () => wideWindow.removeEventListener("change", f); }, () => wideWindow.matches);

// A side panel in the chat's space too, until it is closed. A reload keeps it.
const FULL = "cot.full-view";

export function SessionPage() {
  const { id = "" } = useParams();
  return <SideContext.Provider value={isCloud(id) ? "cloud" : "here"}><SessionView id={id} /></SideContext.Provider>;
}

function SessionView({ id }: { id: string }) {
  const shared = useShared();
  const there = useCloudSessions().data;
  const loc = useLocation();
  const terminal = loc.pathname.endsWith("/terminal");
  const changes = loc.pathname.endsWith("/changes");
  const files = loc.pathname.endsWith("/files");
  const preview = loc.pathname.endsWith("/preview");
  const planOpen = loc.pathname.endsWith("/plan");
  // What the list knows shows at once.
  const known = useSessions().data?.find((s) => s.id === id);
  const q = useQuery({ queryKey: ["session", id], queryFn: () => get<Session>(`/sessions/${id}`), refetchInterval: 5000, placeholderData: known });
  const automation = useQuery({ queryKey: ["automations"], queryFn: () => get<Automation[]>("/automations"), enabled: !!q.data?.automation_id && !isCloud(id) }).data?.find((a) => a.id === q.data?.automation_id);
  const [dialog, setDialog] = useState<"rename" | "delete" | "fork" | "continue" | "arrive" | "join" | null>(null);
  const hasProjects = useHasProjects();
  const project = useProject(q.data?.project_id).data;
  const nav = useNavigate();
  const related = useRelated(q.data);

  const side = useSidePanelWidth();
  // Panel bars leave room for the buttons that sit over them.
  const navRef = useRef<HTMLElement>(null);
  const gridRef = useRef<HTMLDivElement>(null);
  // The details need room beside the chat, and give way to a side panel.
  const [roomy, setRoomy] = useState(() => innerWidth >= ROOMY + 272); // the sidebar
  const [wantDetails, setWantDetails] = useState(() => localStorage.getItem(DETAILS) !== "hidden");
  useEffect(() => localStorage.setItem(DETAILS, wantDetails ? "shown" : "hidden"), [wantDetails]);
  const panelOpen = changes || files || terminal || preview || planOpen;
  const wide = useWide();
  const [wantFull, setWantFull] = useState(() => sessionStorage.getItem(FULL) === "on");
  useEffect(() => { if (!panelOpen) setWantFull(false); }, [panelOpen]);
  useEffect(() => { if (wantFull) sessionStorage.setItem(FULL, "on"); else sessionStorage.removeItem(FULL); }, [wantFull]);
  const full = panelOpen && (wantFull || !wide);
  const view = useMemo(() => ({ full, toggle: wide ? () => setWantFull((w) => !w) : undefined }), [full, wide]);
  useShortcut("full", () => view.toggle?.(), panelOpen && wide);
  const [chat, setChat] = useState<"line" | "card">("line");
  useEffect(() => { if (!full) setChat("line"); }, [full]);
  useSeen(q.data, !full || chat === "card");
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
  // The panel ends above the line of the floating chat, whatever that holds,
  // such as an approval.
  const floatRef = useRef<HTMLDivElement>(null);
  const ready = !!q.data;
  useLayoutEffect(() => {
    const grid = gridRef.current, chatBox = floatRef.current?.querySelector<HTMLElement>("[data-chat=line]");
    if (!full || chat !== "line" || !grid || !chatBox) return;
    const o = new ResizeObserver(() => grid.style.setProperty("--chat-space", `${Math.max(64, Math.min(chatBox.offsetHeight, grid.offsetHeight * 0.65))}px`));
    o.observe(chatBox);
    return () => { o.disconnect(); grid.style.removeProperty("--chat-space"); };
  }, [full, chat, ready]);
  // Side panels: the same key opens and closes one.
  const hasRepos = !!q.data?.changes?.repo_count || !!q.data?.changes?.files || changes;
  const panels = [
    { key: "changes", path: "/changes", label: "Changes", open: changes, there: hasRepos },
    { key: "files", path: "/files", label: "Files", open: files, there: true },
    { key: "terminal", path: "/terminal", label: "Terminal", open: terminal, there: !q.data?.member },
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
  useShortcut("terminal", () => flip(panels[2]), !!q.data && !q.data.member);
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
    if (!changes && !files && !terminal && !preview && !planOpen && wideWindow.matches) nav(`/sessions/${id}/plan`);
  }, [plan?.pending, plan?.requestId]); // eslint-disable-line react-hooks/exhaustive-deps
  useCommands(q.data ? [
    ...panels.filter((p) => p.there).map((p) => ({ id: p.key, label: `${p.open ? "Close" : "Open"} ${p.label}`, group: "Session", keys: p.key as ShortcutId, run: () => flip(p) })),
    ...(q.data.folder || q.data.member ? [] : [{ id: "preview", label: `${preview ? "Close" : "Open"} Preview`, group: "Session", run: () => (previewPage ? void window.open(previewPage, "_blank", "noopener") : flip(previewPanel)) }]),
    ...(planPanel.there ? [{ id: "plan", label: `${planOpen ? "Close" : "Open"} Plan`, group: "Session", run: () => flip(planPanel) }] : []),
    ...(panelOpen && wide ? [{ id: "full", label: full ? "Show the chat beside the panel" : "Full view of the panel", group: "Session", keys: "full" as const, run: () => view.toggle?.() }] : []),
    ...(canDetail ? [{ id: "details", label: `${details ? "Hide" : "Show"} the details`, group: "Session", run: () => setWantDetails(!details) }] : []),
    ...(q.data.folder && !q.data.moved ? [{ id: "continue", label: "Continue in the cloud…", group: "Session", run: () => setDialog("continue") }] : []),
    ...(canArrive(q.data) ? [{ id: "arrive", label: "Move to this computer…", group: "Session", run: () => setDialog("arrive") }] : []),
    ...(canFork(q.data) ? [{ id: "fork", label: "Fork session…", group: "Session", run: () => setDialog("fork") }] : []),
    ...(canJoin(q.data) && hasProjects ? [{ id: "join", label: q.data.project_id ? "Move to another project…" : "Add to project…", group: "Session", run: () => setDialog("join") }] : []),
    ...(q.data.member ? [] : [
      { id: "rename", label: "Rename session…", group: "Session", run: () => setDialog("rename") },
      { id: "delete", label: "Delete session…", group: "Session", run: () => setDialog("delete") },
    ]),
  ] : []);

  if (q.isLoading) return <div className="h-full p-7 text-ink-soft railless:pt-14"><Spinner /></div>;
  if (!q.data && !(q.error instanceof ApiError && q.error.status === 404))
    return (
      <div className="h-full p-7 railless:pt-14">
        <Empty title="This session cannot be shown now." action={shared.cloud && <Link className="link" to={settingsLink("cloud")}>Open the cloud settings</Link>}>{q.error?.message}</Empty>
      </div>
    );
  if (!q.data)
    return (
      <div className="h-full p-7 railless:pt-14">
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
  // and the thread, or the thread's place under the header, where the thread
  // floats over it. Both stay mounted in between: the shell goes on.
  return (
    <div ref={gridRef} className={cx("relative grid h-full grid-cols-[minmax(0,1fr)] grid-rows-[auto_minmax(0,1fr)]", panelOpen && !full && "grid-cols-[minmax(0,1fr)_var(--side)]!", details && "grid-cols-[minmax(0,1fr)_19rem]!")}
      style={{ "--side": side.column } as React.CSSProperties}>
      {/* Part of the page, not a panel: in the Mac app it is the title bar. */}
      <header data-tauri-drag-region="deep" className={cx(barCls.replace("flex-wrap", "flex-nowrap"), "col-start-1 row-start-1", details && "col-span-2")}>
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 items-center gap-1.5">
            {/* A run belongs to its automation; where it works is in the details. */}
            {s.project_id ? (
              <span className="flex min-w-0 shrink items-center gap-1.5 text-ink-soft" data-testid="of-project">
                <Link to={`/projects/${s.project_id}`} className={cx(upLinkCls, "min-w-0")} {...tip("Open the project")}><span className="truncate">{project?.name ?? "Project"}</span></Link>
                <span aria-hidden>/</span>
              </span>
            ) : s.automation_id && !isCloud(id) ? (
              <span className="flex min-w-0 shrink items-center gap-1.5 text-ink-soft" data-testid="of-automation">
                <Link to={`/automations/${s.automation_id}`} className={cx(upLinkCls, "min-w-0")} {...tip("Open the automation")}><span className="truncate">{automation?.name ?? "Automation"}</span></Link>
                <span aria-hidden>/</span>
              </span>
            ) : (
              <span className="flex min-w-0 shrink items-center gap-2 text-ink-soft" title={repoNames(s).join("\n")}>
                <PlaceIcon cloud={inCloud(s)} /><span className="truncate">{place(s)}</span>
                {repoNames(s).length > 1 && <span className="shrink-0 text-caption">+{repoNames(s).length - 1}</span>}
                <span aria-hidden className="mx-0.5">/</span>
              </span>
            )}
            <h1 className="min-w-12 shrink-[0.5] truncate text-title" title={s.title}>{s.title || "New session"}</h1>
            <Popover label="Session menu" tip="Fork, rename, delete and details" panelClass="top-full left-0 mt-1 w-72 p-1.5"
              buttonClass="grid size-6 shrink-0 place-items-center rounded-code text-ink-soft transition-colors duration-150 hover:bg-fill hover:text-ink"
              button={<svg className="size-3" viewBox="0 0 12 12" fill="none" stroke="currentColor" strokeWidth="1.4" aria-hidden><path d="M3 4.5l3 3 3-3" strokeLinecap="round" strokeLinejoin="round" /></svg>}>
              {(close) => (
                <>
                  {s.folder && !s.moved && <button type="button" className={menuItemCls} onClick={() => { close(); setDialog("continue"); }}>Continue in the cloud…</button>}
                  {canArrive(s) && <button type="button" className={menuItemCls} onClick={() => { close(); setDialog("arrive"); }}>Move to this computer…</button>}
                  <ProjectItems s={s} onJoin={() => setDialog("join")} onDone={close} />
                  {canFork(s) && <button type="button" className={menuItemCls} onClick={() => { close(); setDialog("fork"); }}>Fork…</button>}
                  {!s.member && (
                    <>
                      <button type="button" className={menuItemCls} onClick={() => { close(); setDialog("rename"); }}>Rename…</button>
                      <LearningItem s={s} onDone={close} />
                      <button type="button" className={cx(menuItemCls, "text-danger-text")} onClick={() => { close(); setDialog("delete"); }}>Delete…</button>
                    </>
                  )}
                  <SessionFacts s={s} related={related} onFollow={close} className="mt-1.5 border-t border-line px-2.5 pt-2 pb-1 text-caption" />
                </>
              )}
            </Popover>
            <span className="ml-1 shrink-0"><SessionBadge s={s} /></span>
          </div>
          {!details && <Where s={s} />}
        </div>
        {/* Beside a wide side panel the buttons stay in the top-right corner,
            where they are when it is closed. */}
        <nav ref={navRef} aria-label="Side panel" className={cx("flex shrink-0 gap-0.5", panelOpen && !full && "absolute top-2.5 right-3 z-10")}>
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
          {!s.member && <Link {...toggle("/terminal", terminal, "terminal", "Terminal")}><TerminalIcon /></Link>}
          {s.member ? null : previewPage ? <a href={previewPage} target="_blank" rel="noreferrer" aria-label="Preview" {...tip("Open Preview in your browser")} className={toggleCls(false)}><PreviewIcon /></a>
            : !s.folder && <Link {...toggle("/preview", preview, undefined, "Preview")}><PreviewIcon /></Link>}
          {planPanel.there && <Link {...toggle("/plan", planOpen, undefined, "Plan")}><PlanIcon /></Link>}
        </nav>
      </header>
      <div ref={floatRef} className={cx("col-start-1 row-start-2 min-h-0", full ? "pointer-events-none @container/float z-20 flex items-end justify-center" : "flex flex-col")}>
        <div className={full ? "contents" : "min-h-0 flex-1"}><Thread key={id} id={id} onPlan={setPlan} details={details} usageSlot={usageSlot} panelOpen={panelOpen} planShown={planOpen} float={full ? chat : undefined} onFloat={setChat} onShowPlan={() => nav(`/sessions/${id}/plan`)} /></div>
      </div>
      {details && <div className="col-start-2 row-start-2 min-h-0 overflow-y-auto pt-1 pr-3 pb-6 pl-2"><Details s={s} related={related} usageRef={setUsageSlot} onContinue={s.folder && !s.moved ? () => setDialog("continue") : undefined} onArrive={canArrive(s) ? () => setDialog("arrive") : undefined} /></div>}
      {panelOpen && (
        <PanelView.Provider value={view}>
        <SidePanel width={side.width} change={side.change} full={full} className={full ? "col-start-1 row-start-2" : "col-start-2 row-span-2 row-start-1"}>
          {/* With the chat as a line, its notice is not on the screen. */}
          {full && s.workspace_status === "error" && <BrokenNotice s={s} className="p-3" />}
          {filesFreed(s) && !planOpen ? <FreedPanel title={changes ? "Changes" : files ? "Files" : preview ? "Preview" : "Terminal"} /> : changes ? <ChangesPanel key={id} s={s} /> : files ? <FilesPanel key={id} s={s} /> : preview ? <PreviewPanel key={id} s={s} /> : planOpen ? <PlanPanel session={id} plan={plan} /> : <SessionTerminal key={id} id={id} />}
        </SidePanel>
        </PanelView.Provider>
      )}
      {dialog === "delete" && <DeleteSessionModal s={s} onClose={() => setDialog(null)} />}
      {dialog === "fork" && <ForkModal s={s} onClose={() => setDialog(null)} />}
      {dialog === "continue" && <ContinueModal s={s} onClose={() => setDialog(null)} />}
      {dialog === "arrive" && <ArriveModal s={s} onClose={() => setDialog(null)} />}
      {dialog === "join" && <Modal title="Add to project" onClose={() => setDialog(null)}><JoinProject s={s} onDone={() => setDialog(null)} /></Modal>}
      {dialog === "rename" && <RenameModal s={s} onClose={() => setDialog(null)} />}
    </div>
  );
}

function SessionRow({ s }: { s: Session }) {
  const waiting = s.status === "waiting_permission";
  const busy = s.status === "running" || s.status === "starting";
  const title = s.title || "New session";
  const repos = repoNames(s);
  const pr = s.changes?.git?.find((r) => r.pr)?.pr;
  const step = (waiting || busy) && s.step;
  const why = waiting || busy || s.moved ? "" : failureOf(s);
  const age = timeAgo(s.active_at);
  return (
    <NavLink
      to={`/sessions/${s.id}`} aria-label={rowLabel(s, age)} title={[title, ...(step ? [step] : []), ...(why ? [why] : []), ...repos, ...(s.folder && !s.moved ? [s.folder] : [])].join("\n")}
      className={({ isActive }) => cx("block rounded-control px-2 py-2 transition-colors duration-150", isActive ? "bg-selected" : "hover:bg-fill")}
    >
      {({ isActive }) => {
        const done = s.unread && !isActive;
        return (
          <>
            <div className="flex items-center gap-2 text-caption text-ink-soft">
              <PlaceIcon cloud={inCloud(s)} />
              <span className="min-w-0 flex-1 truncate" data-testid="repos">{s.moved ? `On ${s.moved.name}` : repos.join(", ") || "No repository"}</span>
              <span className="shrink-0 tabular-nums">{age.replace(" ago", "")}</span>
              {/* Only a mark: the group's heading says it in words. */}
              {waiting || busy ? <StateDot waiting={waiting} /> : why ? <FailedMark label={why} /> : done && <DoneMark />}
            </div>
            <div className="mt-0.5 flex items-center gap-2">
              <span className={cx("min-w-0 flex-1 truncate text-body", isActive || done || waiting ? "font-medium" : "text-ink-medium")}>{title}</span>
              {pr && <PRMark pr={pr} />}
            </div>
          </>
        );
      }}
    </NavLink>
  );
}

// Why the list may lack the sessions of the server.
export function CloudNote() {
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
  const found = listed(q.data ?? []);
  return (
    <>
      <div className="-mx-1 min-h-0 flex-1 overflow-y-auto px-1 py-1">
        {!q.data && <LoadError what="The sessions" error={q.error} />}
        <CloudNote />
        <StorageNote />
        <ProjectList />
        <div data-testid="session-list">
        {q.data && found.length === 0 && <p className="px-2 py-2 text-ink-soft">No sessions yet.</p>}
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
      </div>
    </>
  );
}
