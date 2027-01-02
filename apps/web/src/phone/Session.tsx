import { useQuery } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { Link, Navigate, useLocation, useNavigate, useParams } from "react-router";
import { Approval } from "../components/Approval";
import { PRBadge, Totals } from "../components/Changes";
import { useCopyBranch } from "../components/Details";
import { ForkModal } from "../components/Fork";
import { ArriveModal, ContinueModal, MovedBar } from "../components/Handoff";
import { useLearning } from "../components/Memory";
import { Announcer, BrokenNotice, Messages } from "../components/Messages";
import { ContextMeter, optionList, useAgents } from "../components/Options";
import { Selectable } from "../components/Reply";
import { PlanMeter } from "../components/PlanLimits";
import { DeleteSessionModal, RenameModal } from "../components/SessionDialogs";
import { filesFreed, FreedPanel } from "../components/Storage";
import { PlanPanel } from "../components/Thread";
import { cx, Empty, FailedMark, Spinner, StateDot } from "../components/ui";
import { ApiError, cloudID, get, isCloud, serverID, type Session } from "../lib/api";
import { SideContext, useCloudSessions, useShared } from "../lib/cloud";
import { useConversation } from "../lib/conversation";
import { useFollow } from "../lib/follow";
import { gitLabel } from "../lib/git";
import { useCommands, useShortcut } from "../lib/keys";
import { baseName, canArrive, canFork, failureOf, listPage, place, repoNames, useRelated, useSeen } from "../lib/sessions";
import { useGit } from "../lib/useGit";
import { SessionFacts, SessionTerminal } from "../pages/Session";
import { settingsLink } from "../pages/Settings";
import { canJoin, JoinProject, useLeaveProject } from "../pages/Projects";
import { useHasProjects } from "../lib/projects";
import { Back, BackFromProject, Bar, DownIcon, iconCls, MoreIcon, Panel } from "./Bar";
import { ChangesScreen } from "./Changes";
import { Composer } from "./Composer";
import { FilesScreen } from "./Files";
import { ModeRow, OptionRows } from "./Options";
import { PreviewScreen } from "./Preview";
import { Divider, LinkRow, Row, SelectRow, Sheet } from "./Sheet";

export function SessionScreen() {
  const { id = "" } = useParams();
  return <SideContext.Provider value={isCloud(id) ? "cloud" : "here"}><Loaded key={id} id={id} /></SideContext.Provider>;
}

function Loaded({ id }: { id: string }) {
  const shared = useShared();
  const loc = useLocation();
  const there = useCloudSessions().data;
  const q = useQuery({ queryKey: ["session", id], queryFn: () => get<Session>(`/sessions/${id}`), refetchInterval: 5000 });
  if (!q.data) {
    const gone = q.error instanceof ApiError && q.error.status === 404;
    return (
      <>
        <Bar><Back to="/" label="Sessions" /></Bar>
        <div className="p-4">
          {q.isLoading ? <Spinner />
            : gone ? <Empty title="Session not found.">It may have been deleted.</Empty>
            : <Empty title="This session cannot be shown now." action={shared.cloud && <Link className="link" to={settingsLink("cloud")}>Open the cloud settings</Link>}>{q.error?.message}</Empty>}
        </div>
      </>
    );
  }
  const s = q.data;
  // It went on in the cloud: so does this screen.
  const now = s.moved?.session && !isCloud(id) && there?.find((x) => !x.moved && x.id === cloudID(s.moved!.session!));
  if (now) return <Navigate to={`/sessions/${now.id}${loc.pathname.slice(`/sessions/${id}`.length)}`} state={loc.state} replace />;
  return <View key={s.id} s={s} />;
}

type PanelName = "changes" | "files" | "terminal" | "preview" | "plan";

// What a project puts into the screen of its conversation.
export type ProjectParts = { home: string; title: string; note: string; button: ReactNode; notice: ReactNode; menu: (close: () => void) => ReactNode };

export function View({ s, project }: { s: Session; project?: ProjectParts }) {
  const id = s.id;
  const home = project?.home ?? `/sessions/${id}`;
  const nav = useNavigate();
  const path = useLocation().pathname.slice(home.length + 1);
  const panel = (project ? "" : path) as PanelName | "";
  const c = useConversation(id);
  const { status, running, pendingPerm } = c;
  useSeen(s, !panel);
  const broken = s.workspace_status === "error";
  const { scroller, away, onScroll, toEnd } = useFollow();
  const [sheet, setSheet] = useState<"menu" | "agent" | "usage" | "details" | "git" | null>(null);
  const [dialog, setDialog] = useState<"rename" | "delete" | "fork" | "continue" | "arrive" | "join" | null>(null);
  const related = useRelated(s);
  const close = () => setSheet(null);
  const closeDialog = () => setDialog(null);

  // A narrow window can have a keyboard, too.
  const flip = (p: PanelName) => (panel === p ? nav(home, { replace: true }) : nav(`${home}/${p}`, { state: { up: home }, replace: !!panel }));
  const hasRepos = !!s.changes?.repo_count || !!s.changes?.files;
  useShortcut("changes", () => flip("changes"), hasRepos && !project);
  useShortcut("files", () => flip("files"), !project);
  useShortcut("stop", () => c.cancel.mutate(), (running || status === "starting") && !c.lost);
  useShortcut("terminal", () => flip("terminal"), !project && !s.member);
  useCommands([
    ...(running ? [{ id: "stop", label: "Stop the agent", group: "Message", run: () => c.cancel.mutate() }] : []),
    ...(c.canCompact ? [{ id: "compact", label: "Compact the conversation", group: "Message", run: () => c.compact.mutate() }] : []),
  ]);

  const waiting = !!pendingPerm || status === "waiting_permission";
  const state = s.moved ? `On ${s.moved.name}` : waiting ? "Needs approval" : status === "starting" ? "Setting up" : running ? "Working" : "";
  const why = s.moved ? "" : failureOf(s);
  const title = project?.title ?? (s.title || "New session");
  const resting = !running && status !== "starting" && !s.moved;

  return (
    <>
      {/* The conversation stays where it was under the other screens. */}
      <div inert={!!panel} className="group/chat flex min-h-0 flex-1 flex-col" data-testid="chat">
        <Bar>
          {project ? <BackFromProject /> : <Back to={listPage(s)} />}
          <div className="min-w-0 flex-1">
            <h1 className="truncate text-title">{title}</h1>
            <p className={cx("flex items-center gap-1.5 text-caption", waiting ? "text-warning-text" : "text-ink-soft")} data-testid="state">
              {state && !s.moved ? <StateDot waiting={waiting} /> : why && <FailedMark label={why} />}
              <span className="truncate">{state || (project ? project.note : "") || (why && "Failed") || (project ? "Project" : repoNames(s).map(baseName).join(", ") || place(s))}</span>
            </p>
          </div>
          {project?.button}
          <button type="button" aria-label={project ? "Project menu" : "Session menu"} aria-haspopup="dialog" className={iconCls} onClick={() => setSheet("menu")}><MoreIcon /></button>
        </Bar>
          {project?.notice}
          <Announcer c={c} />
          <div className="relative min-h-0 flex-1">
            <div ref={scroller} onScroll={onScroll} className={cx("h-full overflow-y-auto overscroll-contain", !away && "[overflow-anchor:none]")}>
              <Selectable session={id} off={!!panel || broken || !!s.moved} sheet={Sheet} className={cx("flex flex-col gap-3 px-4 pt-4", resting ? "pb-20" : "pb-5")}>{broken && <BrokenNotice s={s} />}<Messages id={id} c={c} /></Selectable>
            </div>
            <div className="pointer-events-none absolute inset-x-0 bottom-0 flex items-center gap-2 px-3 pb-1.5 *:pointer-events-auto">
              {resting && !project && s.project_role !== "coordinator" && <NextActions s={s} onMore={() => setSheet("git")} />}
              {away && <button type="button" aria-label="Jump to latest" className={cx(chipCls, "ml-auto w-11 justify-center rounded-pill! px-0!")} onClick={toEnd}><DownIcon /></button>}
            </div>
          </div>
          {c.offline && !c.lost && (c.loaded || c.conn === "error") && (
            <p className="flex items-center gap-1.5 px-4 py-1 text-caption text-ink-soft">
              {c.conn === "error" ? "This session no longer exists." : <><Spinner className="size-3" /> Reconnecting…</>}
            </p>
          )}
          {pendingPerm && (
            <div className="min-h-0 overflow-y-auto px-3 pt-1">
              <Approval large id={id} project={s.project_id} member={s.member} item={pendingPerm} busy={c.answer.isPending || !!c.lost} onShowPlan={() => flip("plan")} onAnswer={(o) => c.answer.mutate({ request_id: pendingPerm.requestId, option_id: o })} />
            </div>
          )}
          {s.moved ? <MovedBar s={s} /> : (
            <Composer id={id} status={status} running={running} steering={c.st.steering} commands={c.st.commands} queue={c.queue} onStop={() => c.cancel.mutate()} stopping={c.cancel.isPending} lost={!!c.lost} broken={broken} placeholder={project && "Message the project"}>
              {!s.member && <><Divider /><AgentRows c={c} /><ModeRow {...c.options} /></>}
            </Composer>
          )}
      </div>
      {panel && (
        <div className="absolute inset-0 flex flex-col bg-canvas">
          {filesFreed(s) && panel !== "plan" ? <Panel up={home} title={panel[0].toUpperCase() + panel.slice(1)} sub={title}><FreedPanel title="" /></Panel>
            : panel === "changes" ? <ChangesScreen s={s} /> : panel === "files" ? <FilesScreen s={s} /> : panel === "preview" ? <PreviewScreen s={s} />
            : panel === "plan" ? <Panel up={home} title="Plan" sub={title}><PlanPanel session={s.id} plan={c.plan} /></Panel>
            : <Panel up={home} title="Terminal" sub={title}><SessionTerminal id={id} keys /></Panel>}
        </div>
      )}

      {sheet === "menu" && project && (
        <Sheet title="Project menu" onClose={close}>
          <div onClick={(e) => { if ((e.target as Element).closest("a")) close(); }}>{project.menu(close)}</div>
        </Sheet>
      )}
      {sheet === "menu" && !project && (
        <Menu s={s} c={c} home={home} onClose={close} onSheet={setSheet}
          onDialog={(d) => { close(); setDialog(d); }} />
      )}
      {sheet === "agent" && <Sheet title="Agent and model" heading onClose={close}><AgentRows c={c} /></Sheet>}
      {sheet === "usage" && (
        <Sheet title="Usage" heading onClose={close}>
          <div className="space-y-1 px-1">
            <PlanMeter harness={s.harness} inline />
            <ContextMeter inline usage={c.st.usage ?? s.usage} busy={!c.canCompact} onCompact={c.hasCompact ? () => c.compact.mutate() : undefined} />
          </div>
        </Sheet>
      )}
      {sheet === "details" && <Sheet title="Details" heading onClose={close}><SessionFacts s={s} related={related} onFollow={close} className="px-3" /></Sheet>}
      {sheet === "git" && <GitSheet s={s} onClose={close} />}
      {dialog === "delete" && <DeleteSessionModal s={s} onClose={closeDialog} />}
      {dialog === "fork" && <ForkModal s={s} onClose={closeDialog} />}
      {dialog === "continue" && <ContinueModal s={s} onClose={closeDialog} />}
      {dialog === "arrive" && <ArriveModal s={s} onClose={closeDialog} />}
      {dialog === "join" && <Sheet title="Add to project" heading onClose={closeDialog}><JoinProject s={s} onDone={closeDialog} /></Sheet>}
      {dialog === "rename" && <RenameModal s={s} onClose={closeDialog} />}
    </>
  );
}

const chipCls = "box box-float flex h-11 shrink-0 items-center gap-2 rounded-tile! px-3.5 text-label font-normal whitespace-nowrap active:bg-fill-hover disabled:opacity-60";

// What to do with the work now that the agent rests, out of the way while a
// message is written.
function NextActions({ s, onMore }: { s: Session; onMore: () => void }) {
  const { repos, ask, actions, prs } = useGit(s);
  const home = `/sessions/${s.id}`;
  if (!s.changes?.files && !actions.length && !prs.length) return null;
  return (
    <div className="-mx-3 flex min-w-0 flex-1 gap-2 overflow-x-auto px-3 py-1 [scrollbar-width:none] group-has-[textarea:focus]/chat:invisible" data-testid="git-actions">
      {!!s.changes?.files && <Link to={`${home}/changes`} state={{ up: home }} className={chipCls}>Review <Totals c={s.changes} /></Link>}
      {actions[0] && <button type="button" className={chipCls} disabled={ask.isPending} onClick={() => ask.mutate(actions[0])}>{gitLabel(actions[0], repos)}</button>}
      {actions.length > 1 && <button type="button" aria-label="More Git actions" aria-haspopup="dialog" className={cx(chipCls, "w-11 justify-center px-0!")} onClick={onMore}><MoreIcon /></button>}
      {prs.map((r) => <div key={r.path} className={cx(chipCls, "px-2!")}><PRBadge pr={r.pr!} /></div>)}
    </div>
  );
}

function GitSheet({ s, onClose }: { s: Session; onClose: () => void }) {
  const { repos, ask, actions } = useGit(s);
  return (
    <Sheet title="Git actions" onClose={onClose}>
      {actions.map((a) => <Row key={a} label={gitLabel(a, repos)} onClick={() => { ask.mutate(a); onClose(); }} />)}
      <p className="px-3 pt-1 text-caption text-ink-soft">The agent does it.</p>
    </Sheet>
  );
}

type Conversation = ReturnType<typeof useConversation>;

// Who answers the next message, and with which model.
function AgentRows({ c }: { c: Conversation }) {
  const { all, ready, limit } = useAgents();
  const now = all.find((h) => h.id === c.sess?.harness);
  const list = now && !ready.includes(now) ? [now, ...ready] : ready;
  return (
    <>
      {now && (
        <SelectRow label="Agent" value={now.id} disabled={c.running || c.status === "starting" || c.switchAgent.isPending} onChange={(h) => c.switchAgent.mutate(h)}
          options={list.map((h) => { const { out, note } = limit(h.id); return { value: h.id, short: h.display_name, name: `${h.display_name}${note ? ` · ${note}` : ""}`, disabled: out && h !== now }; })} />
      )}
      <OptionRows {...c.options} onMode={undefined} />
    </>
  );
}

function Menu({ s, c, home, onClose, onSheet, onDialog }: {
  s: Session; c: Conversation; home: string; onClose: () => void;
  onSheet: (s: "agent" | "usage" | "details") => void; onDialog: (d: "rename" | "delete" | "fork" | "continue" | "arrive" | "join") => void;
}) {
  const shared = useShared();
  const copy = useCopyBranch();
  const { all, limit } = useAgents();
  const learning = useLearning(s);
  const leave = useLeaveProject(s);
  const hasProjects = useHasProjects();
  const { model, summary } = optionList(c.options.config, c.options.values);
  const agent = all.find((h) => h.id === s.harness)?.display_name ?? s.harness;
  const usage = c.st.usage ?? s.usage;
  const used = [limit(s.harness).note, usage?.size ? `Context ${Math.round(Math.min(1, usage.used / usage.size) * 100)}%` : ""].filter(Boolean).join(" · ");
  const files = s.changes?.files ?? 0;
  const branch = s.changes?.branch;
  // The app itself cannot show the previews of a server yet.
  const outside = shared.page(`/sessions/${isCloud(s.id) ? serverID(s.id) : s.id}/preview`);
  const row = (path: string, label: string, note?: ReactNode) => <LinkRow to={`${home}/${path}`} up={home} label={label} note={note} />;
  return (
    <Sheet title="Session menu" onClose={onClose}>
      {/* Any of the links leaves for another screen. */}
      <div onClick={(e) => { if ((e.target as Element).closest("a")) onClose(); }}>
        {(!!s.changes?.repo_count || files > 0) && row("changes", "Changes", files ? `${files} ${files === 1 ? "file" : "files"}` : "None")}
        {row("files", "Files")}
        {!s.member && row("terminal", "Terminal")}
        {s.member ? null : outside ? <Row label="Preview" onClick={() => { window.open(outside, "_blank", "noopener"); onClose(); }} /> : !s.folder && row("preview", "Preview")}
        {c.plan && row("plan", "Plan")}
      </div>
      <Divider />
      {!s.moved && !s.member && <Row label="Agent and model" note={model ? `${agent} · ${summary}` : agent} more onClick={() => onSheet("agent")} />}
      {!s.moved && !s.member && <ModeRow {...c.options} />}
      {used && !s.member && <Row label="Usage" note={used} more onClick={() => onSheet("usage")} />}
      <Row label="Details" more onClick={() => onSheet("details")} />
      <Divider />
      {branch && <Row label="Copy branch name" note={<span className="font-mono text-code-small">{branch}</span>} onClick={() => { copy(branch); onClose(); }} />}
      {s.folder && !s.moved && <Row label="Continue in the cloud…" onClick={() => onDialog("continue")} />}
      {canArrive(s) && <Row label="Move to this computer…" onClick={() => onDialog("arrive")} />}
      {canJoin(s) && hasProjects && <Row label={s.project_id ? "Move to another project…" : "Add to project…"} onClick={() => onDialog("join")} />}
      {canJoin(s) && s.project_id && <Row label="Remove from the project" onClick={() => { leave.mutate(); onClose(); }} />}
      {canFork(s) && <Row label="Fork…" onClick={() => onDialog("fork")} />}
      {!s.member && <Row label="Rename…" onClick={() => onDialog("rename")} />}
      {learning && <Row label={learning.label} onClick={() => { learning.toggle(); onClose(); }} />}
      {!s.member && <Row label="Delete…" danger onClick={() => onDialog("delete")} />}
    </Sheet>
  );
}
