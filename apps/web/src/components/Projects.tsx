import { useQuery } from "@tanstack/react-query";
import { useRef, type ReactNode, type Ref } from "react";
import { Link } from "react-router";
import { plainID, sameSide, type Harness, type HarnessOptions, type Project, type ProjectFile, type ProjectStart, type ProjectThread, type ProjectUpdate, type AgentPick } from "../lib/api";
import { sizeText } from "../lib/attachments";
import { useShared } from "../lib/cloud";
import type { Item, NewAutomation, ProjectChange } from "../lib/conversation";
import { useMe } from "../lib/hooks";
import { askMode, useModes } from "../lib/modes";
import { projectBusy, projectNeeds, threadGroups, useProject, useProjectActions } from "../lib/projects";
import { describe } from "../lib/schedule";
import { usePhone } from "../phone/layout";
import { below } from "../phone/Bar";
import { FileIcon } from "./Attachments";
import { PRMark } from "./Changes";
import { Diff } from "./Messages";
import { OptionSelects } from "./Options";
import { Button, Chevron, cx, DoneMark, IconButton, pillSelectCls, RowMenu, StateDot } from "./ui";

// The parts that show a project: its threads, its files, and what its
// conversation says about them. Both layouts use them.

export function ProjectIcon({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 16 16" className={className ?? "size-4 shrink-0 text-ink-soft"} fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinejoin="round" aria-hidden>
      <rect x="2" y="2.5" width="5" height="5" rx="1.3" /><rect x="9" y="2.5" width="5" height="5" rx="1.3" /><rect x="2" y="9" width="5" height="5" rx="1.3" /><rect x="9" y="9" width="5" height="5" rx="1.3" />
    </svg>
  );
}

// The page of a thread: small beside its project, or a screen on a phone.
const threadLink = (phone: boolean, project: string, thread: string) =>
  phone ? { to: `/sessions/${thread}`, ...below(`/projects/${project}`) } : { to: `/projects/${project}/threads/${thread}` };

function PendingMark() {
  return <svg className="size-3 shrink-0 text-ink-soft" viewBox="0 0 12 12" fill="none" role="img" aria-label="Waiting to start"><circle cx="6" cy="6" r="4.3" stroke="currentColor" strokeWidth="1.3" strokeDasharray="2 2" /></svg>;
}

// The most telling of a thread's pull requests: an open one, else the last.
const mainPR = (t: ProjectThread) => t.prs?.find((p) => p.state === "open" || p.state === "draft") ?? t.prs?.[t.prs.length - 1];

function ThreadMark({ t }: { t?: ProjectThread }) {
  const pr = t && mainPR(t);
  return (
    <span className="grid size-3.5 shrink-0 place-items-center">
      {!t ? <PendingMark /> : t.group === "needs" ? <StateDot waiting /> : t.group === "working" ? <StateDot /> : pr ? <PRMark pr={pr} /> : <DoneMark />}
    </span>
  );
}

export function ProjectMark({ p }: { p: Project }) {
  return projectNeeds(p) ? <StateDot waiting /> : projectBusy(p) ? <StateDot /> : p.unread ? <DoneMark /> : null;
}

const shortRepo = (r: string) => r.slice(r.lastIndexOf("/") + 1);
const rowLabel = (t: ProjectThread) => [t.title || "New thread", threadGroups.find((g) => g.id === t.group)?.name, t.why].filter(Boolean).join(", ");

// A thread in the overview.
function ThreadRow({ p, t, open }: { p: Project; t: ProjectThread; open?: boolean }) {
  const phone = usePhone();
  const pr = mainPR(t);
  const note = t.why || (pr ? `${shortRepo(pr.repo)} #${pr.number}` : t.repos?.map(shortRepo).join(", "));
  return (
    <Link {...threadLink(phone, p.id, t.id)} aria-label={rowLabel(t)} title={[t.title, note].filter(Boolean).join("\n")} data-testid="thread-row"
      className={cx("flex items-start gap-2.5 rounded-control px-2 py-1.5 transition-colors duration-150 hover:bg-fill phone:min-h-16 phone:items-center phone:gap-3 phone:rounded-none phone:px-4", open && "bg-selected")}>
      <span className="min-w-0 flex-1">
        <span className="block truncate text-body phone:text-title phone:font-normal!">{t.title || "New thread"}</span>
        {note && <span className={cx("block truncate text-caption", t.group === "needs" ? "text-warning-text" : "text-ink-soft")}>{note}</span>}
      </span>
      <span className="mt-0.75 phone:mt-0"><ThreadMark t={t} /></span>
    </Link>
  );
}

function StartRow({ p, s }: { p: Project; s: ProjectStart }) {
  const act = useProjectActions(p.id);
  const busy = act.start.isPending || act.dismiss.isPending;
  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1 px-2 py-1.5 phone:min-h-14 phone:px-4" data-testid="start-row">
      <span className="min-w-0 flex-1 basis-32" title={s.task}>
        <span className="block truncate text-body">{s.title}</span>
        {s.state === "waiting" && <span className="block truncate text-caption text-ink-soft" title={s.why}>{s.why || "Waits for room"}</span>}
      </span>
      {s.state === "waiting" && <PendingMark />}
      <span className="flex gap-1">
        <Button size="sm" variant="ghost" disabled={busy} onClick={() => act.dismiss.mutate(s)}>{s.state === "waiting" ? "Cancel" : "Dismiss"}</Button>
        {s.state === "suggested" && <Button size="sm" disabled={busy || p.state !== "active"} busy={act.start.isPending} onClick={() => act.start.mutate(s)}>Start</Button>}
      </span>
    </div>
  );
}

function FileRow({ p, f }: { p: Project; f: ProjectFile }) {
  const act = useProjectActions(p.id);
  return (
    <div className="flex items-center rounded-control transition-colors duration-150 hover:bg-fill phone:px-2">
      <button type="button" className="flex min-h-8 min-w-0 flex-1 items-center gap-2 px-2 text-left phone:min-h-12" title={`Download ${f.name}`} onClick={() => act.download.mutate(f)}>
        <FileIcon /><span className="min-w-0 truncate">{f.name}</span><span className="ml-auto shrink-0 text-caption text-ink-soft">{sizeText(f.size)}</span>
      </button>
      <RowMenu label={`More for ${f.name}`} items={[
        { label: "Download", run: () => act.download.mutate(f) },
        { label: "Delete", danger: true, run: () => act.removeFile.mutate(f) },
      ]} />
    </div>
  );
}

const headCls = "flex min-h-7 items-center justify-between px-2 text-caption font-medium text-ink-soft phone:min-h-11 phone:px-4";

// How every thread stands, by what it needs, and the files they share. Beside
// the chat, its thread fills usageRef with what the conversation used.
export function Overview({ p, open, usageRef }: { p: Project; open?: string; usageRef?: Ref<HTMLDivElement> }) {
  const act = useProjectActions(p.id);
  const input = useRef<HTMLInputElement>(null);
  const threads = p.threads ?? [], starts = p.starts ?? [], files = p.files ?? [];
  const suggested = starts.filter((s) => s.state === "suggested"), waiting = starts.filter((s) => s.state === "waiting");
  const group = (name: string, n: number, body: ReactNode) => n > 0 && (
    <section key={name} className="border-b border-line p-1.5 phone:p-0 phone:pb-1.5" aria-label={name}>
      <h2 className={headCls}>{name}<span className="tabular-nums" aria-hidden>{n}</span></h2>
      {body}
    </section>
  );
  return (
    <div data-testid="overview">
      {!threads.length && !starts.length && <p className="border-b border-line px-3.5 py-3 text-ink-soft phone:px-4">Threads show here once the project starts them.</p>}
      {group("Suggested", suggested.length, suggested.map((s) => <StartRow key={s.id} p={p} s={s} />))}
      {threadGroups.map((g) => {
        const list = threads.filter((t) => t.group === g.id);
        return [
          g.id === "done" && group("Waiting to start", waiting.length, waiting.map((s) => <StartRow key={s.id} p={p} s={s} />)),
          group(g.name, list.length, list.map((t) => <ThreadRow key={t.id} p={p} t={t} open={t.id === open} />)),
        ];
      })}
      <section className="p-1.5 phone:p-0" aria-label="Files">
        <h2 className={headCls}>Files
          <IconButton label="Add files" className="-mr-1" disabled={act.upload.isPending} onClick={() => input.current?.click()}>
            <svg className="size-4" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" aria-hidden><path d="M8 3.5v9M3.5 8h9" /></svg>
          </IconButton>
        </h2>
        {files.map((f) => <FileRow key={f.id} p={p} f={f} />)}
        {!files.length && <p className="px-2 pb-1.5 text-caption text-ink-soft phone:px-4">Every thread gets the files you add.</p>}
        <input ref={input} type="file" hidden multiple data-testid="project-files" onChange={(e) => { const l = [...(e.target.files ?? [])]; e.target.value = ""; if (l.length) act.upload.mutate(l); }} />
      </section>
      {usageRef && <div ref={usageRef} className="border-t border-line p-1.5 empty:hidden" />}
    </div>
  );
}

// ---------------------------------------------------------------------------
// In the conversation

// The threads that the coordinator started there, as they stand now.
export function StartedThreads({ project, items }: { project?: string; items: Extract<Item, { t: "start" }>[] }) {
  const phone = usePhone();
  const p = useProject(project).data;
  const act = useProjectActions(project ?? "");
  const row = "flex min-h-9 w-full items-center gap-2.5 rounded-control px-2.5 text-body phone:min-h-12";
  return (
    <div className="rounded-tile p-1 shadow-hairline" data-testid="started-threads">
      {items.map((it) => {
        const id = it.thread && project && sameSide(project, it.thread);
        const t = id ? p?.threads?.find((t) => t.id === id) : undefined;
        const s = p?.starts?.find((s) => s.id === it.start);
        if (id && project) {
          return (
            <Link key={it.key} {...threadLink(phone, project, id)} aria-label={t ? rowLabel(t) : it.title} className={cx(row, "transition-colors duration-150 hover:bg-fill")}>
              <ThreadMark t={t ?? { id, title: it.title, status: "idle", group: "done", active_at: "" }} />
              <span className="min-w-0 flex-1 truncate">{t?.title || it.title}</span>
              {!phone && !!t?.repos?.length && <span className="max-w-40 shrink-0 truncate text-caption text-ink-soft">{t.repos.map(shortRepo).join(", ")}</span>}
              <Chevron open={false} className="text-ink-soft" />
            </Link>
          );
        }
        return (
          <div key={it.key} className={cx(row, !s && "text-ink-soft")}>
            {s ? <PendingMark /> : <span className="size-3" />}
            <span className="min-w-0 flex-1 truncate" title={s?.task}>{it.title}</span>
            {s?.state === "suggested" ? <Button size="sm" busy={act.start.isPending && act.start.variables?.id === s.id} disabled={act.start.isPending || p?.state !== "active"} onClick={() => act.start.mutate(s)}>Start</Button>
              : <span className="max-w-[50%] shrink-0 truncate text-caption text-ink-soft" title={s?.why}>{s ? "Waiting to start" : "Not started"}</span>}
          </div>
        );
      })}
    </div>
  );
}

const said: Record<ProjectUpdate["kind"], string> = { finished: "is done", failed: "failed", asks: "asks you", pr: "has news of its pull request", start: "did not start" };

// What the conversation was told of its threads, a line each.
export function Reports({ project, updates }: { project?: string; updates: ProjectUpdate[] }) {
  const phone = usePhone();
  const cls = "-mx-2 flex w-[calc(100%+1rem)] items-center gap-2.5 rounded-code px-2 py-1 text-left text-body text-ink-soft phone:min-h-11";
  return (
    <div data-testid="reports">
      {updates.map((u, i) => {
        const body = (
          <>
            <svg className="size-3.5 shrink-0" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" aria-hidden><path d="M6 4 2.5 7.5 6 11M2.5 7.5H10a3.5 3.5 0 0 1 3.5 3.5v1" /></svg>
            <span className="min-w-0 truncate"><span className="text-ink">{u.title || "A thread"}</span> {said[u.kind] ?? "has news"}</span>
          </>
        );
        return u.session_id && project
          ? <Link key={i} {...threadLink(phone, project, sameSide(project, u.session_id))} className={cx(cls, "transition-colors duration-150 hover:bg-fill hover:text-ink")} title={u.text}>{body}<Chevron open={false} /></Link>
          : <p key={i} className={cls} title={u.text}>{body}</p>;
      })}
    </div>
  );
}

// What a coordinator asked a thread to do.
export function Task({ text }: { text: string }) {
  return (
    <div className="rounded-tile px-3.5 py-2.5 shadow-hairline" data-testid="task">
      <p className="mb-1 flex items-center gap-1.5 text-caption text-ink-soft"><ProjectIcon className="size-3.5 shrink-0" />From the project</p>
      <p className="text-prose whitespace-pre-wrap [overflow-wrap:anywhere]">{text}</p>
    </div>
  );
}

// Who wrote a message in a project that several people share.
export function Author({ id }: { id: string }) {
  const me = useMe().data;
  const { cloud } = useShared();
  return <p className="mb-0.5 self-end px-1 text-caption text-ink-soft">{!cloud && me?.id === id ? "You" : id}</p>;
}

// ---------------------------------------------------------------------------
// What an agent proposes

export function ProjectChangeBody({ project, change }: { project?: string; change: ProjectChange }) {
  const p = useProject(project).data;
  const names = (l: string[]) => l.join("\n");
  return (
    <>
      {change.instructions !== undefined && <Diff c={{ type: "diff", path: "Instructions", old_text: p?.instructions ?? "", new_text: change.instructions }} />}
      {change.repos && <Diff c={{ type: "diff", path: "Repositories", old_text: names((p?.spec.repos ?? []).map((r) => r.repo ?? r.path ?? "")), new_text: names(change.repos) }} />}
    </>
  );
}

export function AutomationBody({ a }: { a: NewAutomation }) {
  return (
    <>
      <p className="text-caption text-machine-ink-soft">{describe(a.schedule)} · {a.timezone}{a.repos?.length ? ` · ${a.repos.join(", ")}` : ""}</p>
      <p className="whitespace-pre-wrap [overflow-wrap:anywhere]">{a.task}</p>
    </>
  );
}

// ---------------------------------------------------------------------------
// Settings

// An agent with its model and mode, as the fields of a form.
export function AgentFields({ label, value, agents, onChange }: { label: string; value: AgentPick; agents: Harness[]; onChange: (a: AgentPick) => void }) {
  const at = useShared();
  const known = useQuery({ queryKey: at.key("harness-options"), queryFn: () => at.get<HarnessOptions>("/harness-options") }).data;
  const options = known?.[value.harness];
  const modes = useModes(value.harness, options?.modes?.availableModes);
  return (
    <div>
      <p className="mb-1.5 text-label">{label}</p>
      <div className="flex flex-wrap items-center gap-2">
        <select aria-label={label} className={cx(pillSelectCls, "h-8")} value={value.harness} onChange={(e) => onChange({ harness: e.target.value })}>
          {agents.map((h) => <option key={h.id} value={h.id}>{h.display_name}</option>)}
        </select>
        {options && <OptionSelects boxed config={options.config} values={value.config} part="options"
          onConfig={(id, v) => onChange({ ...value, config: { ...value.config, [id]: v } })} onMode={() => {}} />}
        <OptionSelects boxed part="mode" modes={modes} mode={value.mode_id || askMode} onConfig={() => {}} onMode={(m) => onChange({ ...value, mode_id: m })} />
      </div>
    </div>
  );
}

export const projectOf = (id: string) => ({ project: plainID(id) });
