import { useQuery } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { Link, Navigate, useLocation, useNavigate, useParams } from "react-router";
import { Approval } from "../components/Approval";
import { ChangesPanel, PRBadge, Totals } from "../components/Changes";
import { useCopyBranch } from "../components/Details";
import { FilesPanel } from "../components/Files";
import { ForkModal } from "../components/Fork";
import { BringBackModal, ContinueModal, MovedBar } from "../components/Handoff";
import { Messages } from "../components/Messages";
import { ContextMeter, optionList, useAgents } from "../components/Options";
import { PlanMeter } from "../components/PlanLimits";
import { PreviewPanel } from "../components/Preview";
import { DeleteSessionModal, RenameModal } from "../components/SessionDialogs";
import { PanelSlot } from "../components/SidePanel";
import { PlanPanel } from "../components/Thread";
import { cx, Empty, ErrorText, Spinner } from "../components/ui";
import { ApiError, cloudID, get, isCloud, serverID, type Session } from "../lib/api";
import { SideContext, useCloudSessions, useShared } from "../lib/cloud";
import { useConversation } from "../lib/conversation";
import { useFollow } from "../lib/follow";
import { gitLabel } from "../lib/git";
import { useCommands, useShortcut } from "../lib/keys";
import { canFork, place, repoNames, useOriginal, useRelated, useSeen } from "../lib/sessions";
import { useGit } from "../lib/useGit";
import { SessionFacts, SessionTerminal } from "../pages/Session";
import { settingsLink } from "../pages/Settings";
import { Back, Bar, DownIcon, iconCls, MoreIcon } from "./Bar";
import { Composer } from "./Composer";
import { ModeRow, OptionRows } from "./Options";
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
  useSeen(q.data);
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
  return <View s={s} />;
}

const panels = { changes: "Changes", files: "Files", terminal: "Terminal", preview: "Preview", plan: "Plan" };

function View({ s }: { s: Session }) {
  const id = s.id;
  const home = `/sessions/${id}`;
  const nav = useNavigate();
  const panel = useLocation().pathname.slice(home.length + 1) as keyof typeof panels | "";
  const c = useConversation(id);
  const { status, running, pendingPerm } = c;
  const { scroller, away, onScroll, toEnd } = useFollow();
  const [sheet, setSheet] = useState<"menu" | "agent" | "usage" | "details" | "git" | null>(null);
  const [dialog, setDialog] = useState<"rename" | "delete" | "fork" | "continue" | "bring" | null>(null);
  const [slot, setSlot] = useState<HTMLElement | null>(null);
  const original = useOriginal(id);
  const related = useRelated(s);
  const close = () => setSheet(null);
  const closeDialog = () => setDialog(null);

  // A narrow window can have a keyboard, too.
  const flip = (p: keyof typeof panels) => (panel === p ? nav(home, { replace: true }) : nav(`${home}/${p}`, { state: { up: home }, replace: !!panel }));
  const hasRepos = !!s.changes?.repo_count || !!s.changes?.files;
  useShortcut("changes", () => flip("changes"), hasRepos);
  useShortcut("files", () => flip("files"));
  useShortcut("terminal", () => flip("terminal"));
  useCommands([
    ...(running ? [{ id: "stop", label: "Stop the agent", group: "Message", run: () => c.cancel.mutate() }] : []),
    ...(c.canCompact ? [{ id: "compact", label: "Compact the conversation", group: "Message", run: () => c.compact.mutate() }] : []),
  ]);

  const waiting = !!pendingPerm || status === "waiting_permission";
  const state = s.moved ? `On ${s.moved.name}` : waiting ? "Needs approval" : status === "starting" ? "Setting up" : running ? "Working" : "";
  const title = s.title || "New session";
  const resting = !running && status !== "starting" && !s.moved;

  return (
    <>
      {panel ? (
        <Bar>
          <Back to={home} />
          <div className="min-w-0 flex-1">
            <h1 className="truncate text-title">{panels[panel]}</h1>
            <p className="truncate text-caption text-ink-soft">{title}</p>
          </div>
          <div ref={setSlot} className="flex shrink-0 items-center gap-1 pl-2 whitespace-nowrap" />
        </Bar>
      ) : (
        <Bar>
          <Back to="/" />
          <div className="min-w-0 flex-1">
            <h1 className="truncate text-title">{title}</h1>
            <p className={cx("flex items-center gap-1.5 text-caption", waiting ? "text-warning-text" : "text-ink-soft")} data-testid="state">
              {state && !s.moved && <span aria-hidden className={cx("size-1.5 shrink-0 rounded-full", waiting ? "bg-current" : "animate-live bg-live")} />}
              <span className="truncate">{state || repoNames(s).join(", ") || place(s)}</span>
            </p>
          </div>
          <button type="button" aria-label="Session menu" aria-haspopup="dialog" className={iconCls} onClick={() => setSheet("menu")}><MoreIcon /></button>
        </Bar>
      )}
      {/* The conversation stays where it was under the other screens. */}
      <div className="relative flex min-h-0 flex-1 flex-col">
        <div inert={!!panel} className="group/chat flex min-h-0 flex-1 flex-col" data-testid="chat">
          {s.workspace_status === "error" && <div className="p-3"><ErrorText error="This session's copy of the environment is broken. You can still read the conversation." /></div>}
          <div className="relative min-h-0 flex-1">
            <div ref={scroller} onScroll={onScroll} className={cx("h-full overflow-y-auto overscroll-contain", !away && "[overflow-anchor:none]")}>
              <div className={cx("flex flex-col gap-3 px-4 pt-4", resting ? "pb-20" : "pb-5")}><Messages id={id} c={c} /></div>
            </div>
            <div className="pointer-events-none absolute inset-x-0 bottom-0 flex items-center gap-2 px-3 pb-1.5 *:pointer-events-auto">
              {resting && <NextActions s={s} onMore={() => setSheet("git")} />}
              {away && <button type="button" aria-label="Jump to latest" className={cx(chipCls, "ml-auto w-11 justify-center rounded-pill! px-0!")} onClick={toEnd}><DownIcon /></button>}
            </div>
          </div>
          {c.offline && (
            <p className="flex items-center gap-1.5 px-4 py-1 text-caption text-ink-soft">
              {c.conn === "error" ? "This session no longer exists." : <><Spinner className="size-3" /> {c.loaded ? "Reconnecting…" : "Loading the conversation…"}</>}
            </p>
          )}
          {pendingPerm && (
            <div className="shrink-0 px-3 pt-1">
              <Approval large item={pendingPerm} busy={c.answer.isPending} onShowPlan={() => flip("plan")} onAnswer={(o) => c.answer.mutate({ request_id: pendingPerm.requestId, option_id: o })} />
            </div>
          )}
          {s.moved ? <MovedBar s={s} /> : (
            <Composer id={id} status={status} running={running} commands={c.st.commands} queue={c.queue} onStop={() => c.cancel.mutate()} stopping={c.cancel.isPending}>
              <AgentRows c={c} />
              <ModeRow {...c.options} />
            </Composer>
          )}
        </div>
        {panel && (
          <div className="absolute inset-0 bg-canvas">
            <PanelSlot.Provider value={slot}>
              {panel === "changes" ? <ChangesPanel s={s} /> : panel === "files" ? <FilesPanel s={s} /> : panel === "preview" ? <PreviewPanel s={s} />
                : panel === "plan" ? <PlanPanel plan={c.plan} /> : <SessionTerminal id={id} />}
            </PanelSlot.Provider>
          </div>
        )}
      </div>

      {sheet === "menu" && (
        <Menu s={s} c={c} home={home} onClose={close} onSheet={setSheet}
          onDialog={(d) => { close(); setDialog(d); }} canBring={!!original && !s.moved} />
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
      {dialog === "bring" && original && <BringBackModal s={s} original={original} onClose={closeDialog} />}
      {dialog === "rename" && <RenameModal s={s} onClose={closeDialog} />}
    </>
  );
}

const chipCls = "glass glass-float flex h-11 shrink-0 items-center gap-2 rounded-tile! px-3.5 text-label font-normal whitespace-nowrap active:bg-fill-hover disabled:opacity-60";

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

function Menu({ s, c, home, onClose, onSheet, onDialog, canBring }: {
  s: Session; c: Conversation; home: string; canBring: boolean; onClose: () => void;
  onSheet: (s: "agent" | "usage" | "details") => void; onDialog: (d: "rename" | "delete" | "fork" | "continue" | "bring") => void;
}) {
  const shared = useShared();
  const copy = useCopyBranch();
  const { all, limit } = useAgents();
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
        {row("terminal", "Terminal")}
        {outside ? <Row label="Preview" onClick={() => { window.open(outside, "_blank", "noopener"); onClose(); }} /> : !s.folder && row("preview", "Preview")}
        {c.plan && row("plan", "Plan")}
      </div>
      <Divider />
      {!s.moved && <Row label="Agent and model" note={model ? `${agent} · ${summary}` : agent} more onClick={() => onSheet("agent")} />}
      {!s.moved && <ModeRow {...c.options} />}
      {used && <Row label="Usage" note={used} more onClick={() => onSheet("usage")} />}
      <Row label="Details" more onClick={() => onSheet("details")} />
      <Divider />
      {branch && <Row label="Copy branch name" note={<span className="font-mono text-code-small">{branch}</span>} onClick={() => { copy(branch); onClose(); }} />}
      {s.folder && !s.moved && <Row label="Continue in the cloud…" onClick={() => onDialog("continue")} />}
      {canBring && <Row label="Bring back to this computer…" onClick={() => onDialog("bring")} />}
      {canFork(s) && <Row label="Fork…" onClick={() => onDialog("fork")} />}
      <Row label="Rename…" onClick={() => onDialog("rename")} />
      <Row label="Delete…" danger onClick={() => onDialog("delete")} />
    </Sheet>
  );
}
