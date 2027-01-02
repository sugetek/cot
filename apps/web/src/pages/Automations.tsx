import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { Link, useLocation, useNavigate, useParams } from "react-router";
import { defaultEnvironment, del, get, installable, post, put, type AuthStatus, type Automation, type AutomationRun, type AutomationSpec, type GitHubTrigger, type Harness, type HarnessOptions, type RepoPick, type SlackTrigger, type Environment, type Trigger } from "../lib/api";
import { days, defaultPick, describe, fromCron, localZone, runTime, startedAt, toCron, type Every, type Pick } from "../lib/schedule";
import { choosable, OptionSelects } from "../components/Options";
import { RepoPicker } from "../components/RepoPicker";
import { Badge, Button, Card, Caution, ConfirmModal, CopyButton, cx, DoneMark, Empty, errorMessage, ErrorText, Field, inputCls, textareaCls, Page, Spinner, switchCls, useToast, FailedMark, LoadError, SectionTitle, textLinkCls, upLinkCls } from "../components/ui";
import { plainSetup } from "../lib/sessions";
import { useDraft } from "../lib/draft";
import { settingsLink } from "./Settings";
import { modeChoices } from "../lib/newSession";
import { below } from "../phone/Bar";
import { BoxIcon, RepoIcon, SlidersIcon } from "../components/rows";
import { MemoryEditor, MemorySwitch, useMemory } from "../components/Memory";
import { BrandMark } from "../components/BrandIcon";

type Req = {
  name: string; trigger: Trigger; schedule: string; timezone: string; enabled: boolean; spec: AutomationSpec;
  github?: GitHubTrigger; slack?: SlackTrigger;
  // Empty keeps the saved ones.
  slack_signing_secret?: string; slack_bot_token?: string;
};
// For controls that are as wide as their content.
const boxCls = inputCls.replace("w-full", "w-auto");

const reqOf = (a: Automation, enabled = a.enabled): Req => ({
  name: a.name, trigger: a.trigger, schedule: a.schedule, timezone: a.timezone, enabled, spec: a.spec,
  github: a.trigger_config.github, slack: a.trigger_config.slack,
});

// The GitHub events a trigger can start on, in the order shown.
const githubEvents: [string, string][] = [
  ["pull_request.opened", "Pull request opened"],
  ["pull_request.labeled", "Pull request labeled"],
  ["pull_request_review.submitted", "Pull request review submitted"],
  ["issues.opened", "Issue opened"],
  ["issues.labeled", "Issue labeled"],
  ["issue_comment.created", "Comment on an issue or pull request"],
  ["push", "Push to a branch"],
  ["workflow_run.failed", "Workflow run failed"],
];
// What GitHub's webhook form calls them.
const githubNames: Record<string, string> = {
  pull_request: "Pull requests", pull_request_review: "Pull request reviews", issues: "Issues",
  issue_comment: "Issue comments", push: "Pushes", workflow_run: "Workflow runs",
};

function triggerText(a: Automation) {
  if (a.trigger === "github") {
    const g = a.trigger_config.github;
    const names = (g?.events ?? []).map((e) => githubEvents.find(([k]) => k === e)?.[1] ?? e);
    return `On GitHub: ${names.join(", ").toLowerCase()}${g?.repo ? ` in ${g.repo}` : ""}`;
  }
  if (a.trigger === "slack") return "When someone mentions the Slack app or uses its command";
  return describe(a.schedule);
}

const ids = (text: string) => text.split(/[\s,]+/).filter(Boolean);

// What a run is at, when it is more than done.
function RunState({ run }: { run: AutomationRun }) {
  const status = run.session_status;
  if (status === "waiting_permission") return <Badge status={status}>Needs approval</Badge>;
  if (status === "running" || status === "starting") return <Badge status={status}>{status === "starting" ? "Setting up" : "Working"}</Badge>;
  return run.session_failure ? <FailedMark /> : null;
}

// Why nothing came of a run. One that was skipped is no failure.
function RunError({ run, className }: { run: AutomationRun; className?: string }) {
  const why = run.error || plainSetup(run.session_failure ?? "");
  return why ? <span className={cx("text-caption [overflow-wrap:anywhere]", /^skipped/i.test(why) ? "text-ink-soft" : "text-danger-text", className)}>{why}</span> : null;
}

function RunLine({ run }: { run: AutomationRun }) {
  const when = startedAt(run.started_at);
  return (
    <li className="flex flex-wrap items-center gap-x-2">
      {run.session_status ? <Link className={textLinkCls} to={`/sessions/${run.session_id}`} {...below(`/automations/${run.automation_id}`)}>{when}</Link> : <span className="inline-flex min-h-6 items-center text-ink-soft">{when}</span>}
      {(run.trigger === "manual" || run.detail) && <span className="text-ink-soft">{[run.trigger === "manual" && "by hand", run.detail].filter(Boolean).join(" · ")}</span>}
      <RunState run={run} />
      <RunError run={run} />
      {run.session_id && !run.session_status && <span className="text-ink-soft">session deleted</span>}
    </li>
  );
}

const pageSize = 20;

// Every run, as their sessions are listed nowhere else.
function History({ a }: { a: Automation }) {
  const q = useInfiniteQuery({
    queryKey: ["automations", a.id, "runs"],
    queryFn: ({ pageParam }) => get<AutomationRun[]>(`/automations/${a.id}/runs?before=${pageParam}&limit=${pageSize}`),
    initialPageParam: 0,
    getNextPageParam: (last) => (last.length === pageSize ? last[last.length - 1].id : undefined),
    refetchInterval: 15000,
  });
  const runs = q.data?.pages.flat();
  return (
    <section aria-labelledby="history" className="min-w-0">
      <SectionTitle id="history" className="mb-1!">History</SectionTitle>
      <LoadError what="The runs" error={q.error} retry={q.refetch} />
      {q.isLoading && <Spinner />}
      {runs?.length === 0 && <p className="py-2 text-ink-soft">No runs yet.</p>}
      {!!runs?.length && <ul className="divide-y divide-line">{runs.map((r) => <li key={r.id}><HistoryRow run={r} name={a.name} /></li>)}</ul>}
      {q.hasNextPage && <Button size="sm" variant="ghost" className="mt-2" busy={q.isFetchingNextPage} onClick={() => q.fetchNextPage()}>Show older runs</Button>}
    </section>
  );
}

function HistoryRow({ run, name }: { run: AutomationRun; name: string }) {
  const status = run.session_status;
  // The name of the automation is the title of the page already.
  const title = run.detail || (run.session_title !== name && run.session_title);
  const when = startedAt(run.started_at);
  const note = [title && when, run.trigger === "manual" && "by hand", run.session_id && !status && "session deleted"].filter(Boolean).join(" · ");
  const text = (
    <span className="min-w-0 flex-1">
      <span className={cx("block truncate", run.unread && "font-medium")}>{title || when}</span>
      {note && <span className="block text-caption text-ink-soft first-letter:uppercase">{note}</span>}
      <RunError run={run} className="block" />
    </span>
  );
  const cls = "flex min-h-14 items-center gap-3 py-2.5";
  if (!status) return <div className={cx(cls, "text-ink-soft")}>{text}</div>;
  const busy = status === "waiting_permission" || status === "running" || status === "starting";
  return (
    <Link to={`/sessions/${run.session_id}`} {...below(`/automations/${run.automation_id}`)} className={cx(cls, "-mx-2 rounded-control px-2 transition-colors duration-150 hover:bg-fill")}>
      {text}
      {busy || run.session_failure ? <RunState run={run} /> : run.unread && <DoneMark />}
    </Link>
  );
}

// Pausing, resuming and running by hand.
function useActions(a?: Automation) {
  const qc = useQueryClient();
  const nav = useNavigate();
  const toast = useToast();
  const refresh = () => qc.invalidateQueries({ queryKey: ["automations"] });
  const toggle = useMutation({ mutationFn: () => put(`/automations/${a!.id}`, reqOf(a!, !a!.enabled)), onSuccess: refresh });
  const run = useMutation({
    mutationFn: () => post<AutomationRun>(`/automations/${a!.id}/run`),
    onSuccess: (r) => {
      refresh();
      qc.invalidateQueries({ queryKey: ["sessions"] });
      if (r.session_id) nav(`/sessions/${r.session_id}`, below(`/automations/${a!.id}`));
      else toast(r.error ?? "The run did not start");
    },
  });
  return { toggle, run };
}

function WaitingNote({ n, className }: { n?: number; className?: string }) {
  if (!n) return null;
  return <p className={cx("text-caption text-warning-text", className)}>{n === 1 ? "A run waits" : `${n} runs wait`} because storage is full. <Link className={textLinkCls} to={settingsLink("storage")}>See Storage</Link></p>;
}

const nextText = (a: Automation) => (!a.enabled ? "Paused" : a.next_run_at ? `Next run ${runTime(a.next_run_at, a.timezone)}${a.timezone !== localZone() ? ` (${a.timezone})` : ""}` : "");

function Fact({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="border-t border-line py-4 first:border-0 first:pt-0">
      <h2 className="mb-2 text-title">{title}</h2>
      {children}
    </section>
  );
}

const FactRow = ({ icon, children }: { icon: ReactNode; children: ReactNode }) => (
  <li className="flex min-h-7 items-center gap-2.5">{icon}<span className="min-w-0 break-words">{children}</span></li>
);

// What its runs know besides the user's memory.
function MemoryFact({ a }: { a: Automation }) {
  const qc = useQueryClient();
  const toast = useToast();
  const q = useMemory(true, a.id);
  const learn = useMutation({
    mutationFn: async (learning: boolean) => {
      await put(`/automations/${a.id}/memory`, { learning });
      await qc.invalidateQueries({ queryKey: ["memory", a.id] });
    },
    onError: (e) => toast((e as Error).message, "error"),
  });
  return (
    <Fact title="Memory">
      {q.isLoading && <Spinner />}
      <LoadError what="Its memory" error={q.data ? undefined : q.error} retry={q.refetch} />
      {q.data && !q.data.on && <p className="text-ink-soft">Off for all sessions. <Link className={textLinkCls} to={settingsLink("memory")}>Turn on memory</Link></p>}
      {q.data?.on && (
        <>
          <div className="-mt-2 mb-2">
            <MemorySwitch label="Learn from its runs" on={learn.isPending ? learn.variables : q.data.learning === "on"} disabled={learn.isPending} onChange={(on) => learn.mutate(on)}
              hint={a.trigger === "schedule" ? undefined : "What others write to it could then steer later runs."} />
          </div>
          <MemoryEditor key={a.id} memory={q.data} automation={a.id} />
        </>
      )}
    </Fact>
  );
}

function Facts({ a }: { a: Automation }) {
  const harnesses = useQuery({ queryKey: ["harnesses"], queryFn: () => get<Harness[]>("/harnesses") });
  const known = useQuery({ queryKey: ["harness-options"], queryFn: () => get<HarnessOptions>("/harness-options") });
  const [all, setAll] = useState(false);
  const { spec } = a;
  const options = known.data?.[spec.harness];
  const names = choosable(options?.config).flatMap((o) => {
    const v = spec.config?.[o.id];
    return v === undefined ? [] : [o.options?.flatMap((c) => ("options" in c ? c.options : [c])).find((c) => c.value === v)?.name ?? v];
  });
  const mode = spec.mode_id && (options?.modes?.availableModes.find((m) => m.id === spec.mode_id)?.name ?? spec.mode_id);
  const long = spec.prompt.length > 160 || spec.prompt.split("\n").length > 3;
  return (
    <div className="min-w-0">
      <Fact title="Task">
        <p className={cx("text-ink-soft break-words whitespace-pre-wrap", long && !all && "line-clamp-3")}>{spec.prompt}</p>
        {long && <button type="button" aria-expanded={all} className={cx(textLinkCls, "text-caption")} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all"}</button>}
      </Fact>
      <Fact title={a.trigger === "schedule" ? "Repeats" : "Starts"}>
        <p>{triggerText(a)}{a.trigger === "schedule" && <span className="text-ink-soft"> ({a.timezone})</span>}</p>
      </Fact>
      <Fact title="Runs with">
        <ul className="space-y-1">
          {spec.repos?.map((r) => <FactRow key={`${r.repo ?? r.path}`} icon={<RepoIcon />}>{r.repo ?? r.path}{r.branch && <span className="text-ink-soft"> · {r.branch}</span>}</FactRow>)}
          <FactRow icon={<BoxIcon />}>{spec.environment}<span className="text-ink-soft"> · environment</span></FactRow>
          <FactRow icon={<BrandMark id={spec.harness} className="size-4 shrink-0 text-ink-soft" fallback={<SlidersIcon />} />}>{harnesses.data?.find((h) => h.id === spec.harness)?.display_name ?? spec.harness}</FactRow>
          <FactRow icon={<SlidersIcon />}>{[...(names.length ? names : ["Default model"]), mode].filter(Boolean).join(" · ")}</FactRow>
        </ul>
      </Fact>
      <MemoryFact a={a} />
      <Fact title="Details">
        <p className="text-ink-soft">Created {new Date(a.created_at).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" })}</p>
      </Fact>
    </div>
  );
}

const useAutomation = (id?: string) => {
  const list = useQuery({ queryKey: ["automations"], queryFn: () => get<Automation[]>("/automations"), enabled: !!id, refetchInterval: 15000 });
  return { list, a: list.data?.find((x) => x.id === id) };
};

const Missing = () => <p>This automation does not exist. <Link className={textLinkCls} to="/automations">See all automations</Link></p>;

// What an automation does and what came of it. Its settings are changed on a
// page of their own.
export function AutomationPage() {
  const { id } = useParams();
  const { list, a } = useAutomation(id);
  const { toggle, run } = useActions(a);
  if (!a) return <Page title="Automation"><LoadError what="The automation" error={list.error} retry={list.refetch} />{list.data ? <Missing /> : !list.error && <Spinner />}</Page>;
  const on = toggle.isPending ? !a.enabled : a.enabled;
  const edit = <Link to={`/automations/${a.id}/edit`} {...below(`/automations/${a.id}`)} className="inline-flex h-8 items-center rounded-control bg-raised px-3 text-label font-medium shadow-edge transition-colors duration-150 hover:bg-fill phone:h-11 phone:px-4">Edit</Link>;
  const controls = (
    <>
      <Button variant="primary" busy={run.isPending} onClick={() => run.mutate()}>Run now</Button>
      <label className="flex items-center gap-2 text-ink-soft phone:min-h-11">Active
        <input type="checkbox" role="switch" className={switchCls} checked={on} disabled={toggle.isPending} onChange={() => toggle.mutate()} />
      </label>
    </>
  );
  return (
    <Page title={a.name} up={<Link className={upLinkCls} to="/automations">Automations</Link>} subtitle={nextText(a)}
      actions={<div className="flex items-center gap-3">{edit}<span className="contents phone:hidden">{controls}</span></div>}>
      <div className="mb-5 hidden items-center justify-between phone:flex">{controls}</div>
      <ErrorText error={toggle.error ?? run.error} />
      <WaitingNote n={a.waiting} className="mb-4" />
      {a.hook && (
        <details className="group mb-6" open={a.runs.length === 0}>
          <summary className="cursor-pointer text-label phone:min-h-11">How {a.trigger === "github" ? "GitHub" : "Slack"} connects</summary>
          <div className="mt-2 max-w-2xl"><HookSetup a={a} /></div>
        </details>
      )}
      <div className="grid gap-x-12 gap-y-8 border-t border-line pt-6 md:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <History a={a} />
        <Facts a={a} />
      </div>
    </Page>
  );
}

function AutomationCard({ a, agents }: { a: Automation; agents: Harness[] }) {
  const { toggle, run } = useActions(a);
  const agent = agents.find((h) => h.id === a.spec.harness)?.display_name ?? a.spec.harness;
  return (
    <Card className="p-4">
      <div className="flex flex-wrap items-start gap-x-3 gap-y-2">
        <div className="min-w-0 flex-1 basis-64">
          <Link to={`/automations/${a.id}`} {...below("/automations")} className="inline-flex min-h-6 items-center text-title hover:underline hover:underline-offset-2 phone:-my-3 phone:min-h-11">{a.name}</Link>
          <p className="text-ink-soft">
            {triggerText(a)}
            {a.enabled ? a.next_run_at && <> · next {runTime(a.next_run_at, a.timezone)}{a.timezone !== localZone() && ` (${a.timezone})`}</> : " · paused"}
          </p>
          <p className="text-caption text-ink-soft">{agent} in {a.spec.environment}{a.spec.repos?.length ? ` · ${a.spec.repos.map((r) => r.repo ?? r.path).join(", ")}` : ""}</p>
        </div>
        <span className="flex items-center gap-3">
          <Button size="sm" busy={run.isPending} onClick={() => run.mutate()} aria-label={`Run ${a.name} now`}>Run now</Button>
          <label className="grid place-items-center phone:size-11"><input type="checkbox" role="switch" aria-label={`Active: ${a.name}`} className={switchCls} checked={toggle.isPending ? !a.enabled : a.enabled} disabled={toggle.isPending} onChange={() => toggle.mutate()} /></label>
        </span>
      </div>
      <ErrorText error={toggle.error ?? run.error} />
      <WaitingNote n={a.waiting} className="mt-3 border-t border-line pt-3" />
      {a.runs.length > 0 && (
        <ul className="mt-3 space-y-1 border-t border-line pt-3 text-caption">
          {a.runs.map((r) => <RunLine key={r.id} run={r} />)}
        </ul>
      )}
    </Card>
  );
}

export function AutomationsPage() {
  const q = useQuery({ queryKey: ["automations"], queryFn: () => get<Automation[]>("/automations"), refetchInterval: 15000 });
  const harnesses = useQuery({ queryKey: ["harnesses"], queryFn: () => get<Harness[]>("/harnesses") });
  return (
    <Page title="Automations" subtitle="Sessions that start on a schedule, or from GitHub or Slack."
      actions={<Link to="/automations/new" {...below("/automations")} className="inline-flex h-8 phone:h-11 items-center gloss rounded-control bg-action px-3 text-label text-on-action transition-opacity duration-150 hover:opacity-90">New automation</Link>}>
      {q.isLoading && <Spinner />}
      <LoadError what="The automations" error={q.error} retry={q.refetch} />
      {q.data?.length === 0 && <Empty title="No automations yet.">Add one to update dependencies every night, for example.</Empty>}
      <div className="space-y-2.5">
        {q.data?.map((a) => <AutomationCard key={a.id} a={a} agents={harnesses.data ?? []} />)}
      </div>
    </Page>
  );
}

const usePreview = (cron: string, zone: string) => useQuery({
  queryKey: ["schedule-preview", cron, zone],
  queryFn: () => post<{ next: string[] }>("/schedule-preview", { schedule: cron, timezone: zone }),
  enabled: cron !== "",
  retry: false,
});

function ScheduleFields({ pick, onChange, zone }: { pick: Pick; onChange: (p: Pick) => void; zone: string }) {
  const cron = toCron(pick);
  const preview = usePreview(cron, zone);
  const set = (p: Partial<Pick>) => onChange({ ...pick, ...p });
  return (
    <Field label="Schedule" hint={<>Times are in {zone}.</>}>
      <div className="flex flex-wrap items-center gap-2">
        <select aria-label="Runs" className={boxCls} value={pick.every}
          onChange={(e) => set({ every: e.target.value as Every, cron: e.target.value === "custom" ? cron : pick.cron })}>
          <option value="hour">Every hour</option>
          <option value="day">Every day</option>
          <option value="weekdays">Weekdays</option>
          <option value="week">Every week</option>
          <option value="custom">Custom (cron)</option>
        </select>
        {pick.every === "week" && (
          <select aria-label="Day" className={boxCls} value={pick.day} onChange={(e) => set({ day: +e.target.value })}>
            {days.map((d, i) => <option key={d} value={i}>on {d}</option>)}
          </select>
        )}
        {(pick.every === "day" || pick.every === "weekdays" || pick.every === "week") && (
          <input aria-label="Time" type="time" className={boxCls} value={pick.time} onChange={(e) => set({ time: e.target.value })} />
        )}
        {pick.every === "hour" && (
          <label className="flex items-center gap-2 text-ink-soft">at minute
            <input aria-label="Minute" type="number" min={0} max={59} className={cx(boxCls, "w-20")} value={pick.minute}
              onChange={(e) => set({ minute: Math.max(0, Math.min(59, Math.floor(+e.target.value || 0))) })} />
          </label>
        )}
        {pick.every === "custom" && (
          <input aria-label="Cron expression" className={cx(boxCls, "w-56 font-mono text-code")} spellCheck={false} placeholder="0 9 * * 1-5"
            value={pick.cron} onChange={(e) => set({ cron: e.target.value })} />
        )}
      </div>
      {pick.every === "custom" && <p className="mt-1 text-caption text-ink-soft">Minute, hour, day, month and weekday, such as <code className="font-mono">30 8 * * mon-fri</code>.</p>}
      {preview.error ? <p className="mt-1 text-caption text-danger-text">{errorMessage(preview.error)}</p>
        : preview.data && <p className="mt-1 text-caption text-ink-soft" data-testid="next-runs">Next: {preview.data.next.map((n) => runTime(n, zone)).join(" · ")}</p>}
    </Field>
  );
}

const missed = (what: string) => <p role="alert" className="mt-1 text-caption text-danger-text">{what}</p>;

const codeCls = "font-mono text-code-small";

function GitHubFields({ value, onChange }: { value: GitHubTrigger; onChange: (g: GitHubTrigger) => void }) {
  const set = (p: Partial<GitHubTrigger>) => onChange({ ...value, ...p });
  const has = (...keys: string[]) => keys.some((k) => value.events.includes(k));
  return (
    <>
      <fieldset>
        <legend className="mb-1.5 text-label">Events</legend>
        <div className="grid gap-x-4 gap-y-1.5 sm:grid-cols-2">
          {githubEvents.map(([k, label]) => (
            <label key={k} className="flex items-center gap-2">
              <input type="checkbox" checked={value.events.includes(k)}
                onChange={(e) => set({ events: e.target.checked ? [...value.events, k] : value.events.filter((x) => x !== k) })} />
              {label}
            </label>
          ))}
        </div>
        <p className="mt-1.5 text-caption text-ink-soft">Only the repository's owners, members and collaborators can start runs.</p>
      </fieldset>
      <div className="flex flex-wrap gap-4">
        <Field label="Repository" hint="Empty: any repository that sends events to this hook.">
          <input className={cx(boxCls, "w-56")} spellCheck={false} placeholder="owner/name" value={value.repo ?? ""} onChange={(e) => set({ repo: e.target.value })} />
        </Field>
        {has("pull_request.labeled", "issues.labeled") && (
          <Field label="Label" hint="Empty: any label.">
            <input className={cx(boxCls, "w-40")} placeholder="cot" value={value.label ?? ""} onChange={(e) => set({ label: e.target.value })} />
          </Field>
        )}
        {has("push", "workflow_run.failed") && (
          <Field label="Branch" hint="Empty: any branch.">
            <input className={cx(boxCls, "w-40")} spellCheck={false} placeholder="main" value={value.branch ?? ""} onChange={(e) => set({ branch: e.target.value })} />
          </Field>
        )}
        {has("issue_comment.created", "pull_request_review.submitted") && (
          <Field label="Phrase" hint="Comments and reviews must contain it.">
            <input className={cx(boxCls, "w-40")} placeholder="@cot" value={value.phrase ?? ""} onChange={(e) => set({ phrase: e.target.value })} />
          </Field>
        )}
      </div>
    </>
  );
}

function SlackFields({ channels, users, onChannels, onUsers, signing, onSigning, token, onToken, hook, missing }: {
  missing?: string | false;
  channels: string; users: string; onChannels: (v: string) => void; onUsers: (v: string) => void;
  signing: string; onSigning: (v: string) => void; token: string; onToken: (v: string) => void; hook?: Automation["hook"];
}) {
  return (
    <>
      <div className="flex flex-wrap gap-4">
        <Field label="Signing secret" error={missing} hint="Basic Information → App Credentials in your Slack app.">
          <input type="password" autoComplete="off" aria-invalid={!!missing} className={cx(boxCls, "w-64")} placeholder={hook?.has_secret ? "Saved; paste to replace" : ""}
            value={signing} onChange={(e) => onSigning(e.target.value)} />
        </Field>
        <Field label="Bot token" hint="OAuth & Permissions in your Slack app.">
          <input type="password" autoComplete="off" className={cx(boxCls, "w-64")} placeholder={hook?.has_bot_token ? "Saved; paste to replace" : "xoxb-…"}
            value={token} onChange={(e) => onToken(e.target.value)} />
        </Field>
      </div>
      <div className="flex flex-wrap gap-4">
        <Field label="People" hint="Slack member IDs, such as U0123ABCD, or empty for anyone.">
          <input className={cx(boxCls, "w-64 font-mono text-code")} spellCheck={false} value={users} onChange={(e) => onUsers(e.target.value)} />
        </Field>
        <Field label="Channels" hint="Channel IDs, such as C0123ABCD, or empty for any.">
          <input className={cx(boxCls, "w-64 font-mono text-code")} spellCheck={false} value={channels} onChange={(e) => onChannels(e.target.value)} />
        </Field>
      </div>
      {!users.trim() && <Caution>Anyone in the Slack workspace can start runs with your agent and GitHub logins. List the people who may.</Caution>}
    </>
  );
}

function Copyable({ text, label }: { text: string; label: string }) {
  return (
    <span className="flex items-start gap-2 rounded-tile bg-fill px-3 py-2">
      <code className={cx(codeCls, "min-w-0 flex-1 break-all")} aria-label={label}>{text}</code>
      <CopyButton text={() => text} label={`Copy ${label.toLowerCase()}`} />
    </span>
  );
}

// How to point GitHub or Slack at the automation's hook.
function HookSetup({ a }: { a: Automation }) {
  const [secret, setSecret] = useState<string>();
  const [rotating, setRotating] = useState(false);
  const show = useMutation({ mutationFn: () => get<{ secret: string }>(`/automations/${a.id}/hook-secret`), onSuccess: (r) => setSecret(r.secret) });
  const hook = a.hook!;
  const service = a.trigger === "github" ? "GitHub" : "Slack";
  return (
    <section className="space-y-3 rounded-card bg-ground p-4" aria-label={`Set up ${service}`}>
      <h2 className="text-title">Set up {service}</h2>
      {!hook.url ? (
        <Caution>
          {service} cannot reach Cot yet. Start cotd with <code className={codeCls}>--tailscale-funnel</code> or, behind a proxy, <code className={codeCls}>--hooks-url</code>.
        </Caution>
      ) : a.trigger === "github" ? (
        <>
          {hook.via_app && (
            <p className="text-ink-soft">
              Events from {hook.app_account || "your organization"} arrive through the GitHub App. No repository webhook is needed.
            </p>
          )}
          {hook.via_app ? (
            <details>
              <summary className="cursor-pointer text-caption text-ink-soft phone:min-h-11">Connect another repository manually</summary>
              <ol className="mt-3 list-decimal space-y-2.5 pl-5">
                <li>In the repository or organization on GitHub, open Settings → Webhooks → Add webhook.</li>
                <li className="space-y-1">Payload URL: <Copyable text={hook.url} label="Payload URL" /></li>
                <li>Content type: <code className={codeCls}>application/json</code></li>
                <li className="space-y-1">
                  Secret:{" "}
                  {secret ? <Copyable text={secret} label="Secret" />
                    : <Button type="button" size="sm" busy={show.isPending} onClick={() => show.mutate()}>Show secret</Button>}
                  <ErrorText error={show.error} />
                </li>
                <li>Events: choose <i>Let me select individual events</i> and tick {[...new Set((a.trigger_config.github?.events ?? []).map((e) => githubNames[e.split(".")[0]]))].join(", ")}.</li>
              </ol>
            </details>
          ) : (
            <ol className="list-decimal space-y-2.5 pl-5">
              <li>In the repository or organization on GitHub, open Settings → Webhooks → Add webhook.</li>
              <li className="space-y-1">Payload URL: <Copyable text={hook.url} label="Payload URL" /></li>
              <li>Content type: <code className={codeCls}>application/json</code></li>
              <li className="space-y-1">
                Secret:{" "}
                {secret ? <Copyable text={secret} label="Secret" />
                  : <Button type="button" size="sm" busy={show.isPending} onClick={() => show.mutate()}>Show secret</Button>}
                <ErrorText error={show.error} />
              </li>
              <li>Events: choose <i>Let me select individual events</i> and tick {[...new Set((a.trigger_config.github?.events ?? []).map((e) => githubNames[e.split(".")[0]]))].join(", ")}.</li>
            </ol>
          )}
        </>
      ) : (
        <ol className="list-decimal space-y-2.5 pl-5">
          <li className="space-y-1">In your Slack app, turn on Event Subscriptions for the bot event <code className={codeCls}>app_mention</code>, with this Request URL:
            <Copyable text={hook.url} label="Request URL" />
          </li>
          <li>Under OAuth & Permissions, add the bot scopes <code className={codeCls}>app_mentions:read</code> and <code className={codeCls}>chat:write</code>, install the app, and invite it to the channels.</li>
          <li>For a slash command, add one with the same URL and the scope <code className={codeCls}>commands</code>.</li>
          <li>Mention the app in a channel to start a session. Mention it again in the thread to continue.</li>
        </ol>
      )}
      {a.trigger === "github" && hook.url && (
        <p className="text-caption text-ink-soft">
          A new secret stops deliveries until GitHub has it too.{" "}
          <button type="button" className={textLinkCls} onClick={() => setRotating(true)}>Make a new secret</button>
        </p>
      )}
      {rotating && (
        <ConfirmModal title="Make a new secret?" action="Make a new secret" onClose={() => setRotating(false)}
          run={() => post<{ secret: string }>(`/automations/${a.id}/hook-secret`).then((r) => setSecret(r.secret))}>
          GitHub's deliveries fail until you paste the new secret into the webhook.
        </ConfirmModal>
      )}
    </section>
  );
}

type Draft = {
  name: string; prompt: string; env: string; agent: string; repos: RepoPick[]; mode: string; config: Record<string, string>;
  trigger: Trigger; gh: GitHubTrigger; channels: string; users: string; pick: Pick;
};

export function AutomationEditor() {
  const { id } = useParams();
  const isNew = !id;
  const from = (useLocation().state as { up?: string } | null)?.up;
  // Back to where the form was opened, without leaving the form in the history.
  const close = () => {
    const to = isNew ? "/automations" : `/automations/${id}`;
    if (from === to) nav(-1);
    else nav(to, { replace: true });
  };
  const qc = useQueryClient();
  const nav = useNavigate();
  const toast = useToast();
  const { list, a } = useAutomation(isNew ? undefined : id);
  const environments = useQuery({ queryKey: ["environments"], queryFn: () => get<Environment[]>("/environments") });
  const harnesses = useQuery({ queryKey: ["harnesses"], queryFn: () => get<Harness[]>("/harnesses") });
  const auth = useQuery({ queryKey: ["auth"], queryFn: () => get<AuthStatus[]>("/auth") });
  const known = useQuery({ queryKey: ["harness-options"], queryFn: () => get<HarnessOptions>("/harness-options") });

  // A new one is kept while the page is left, but for the secrets.
  const [draft, setDraft] = useDraft<Draft | null>("automation", null);
  const kept = isNew ? draft : null;
  const [name, setName] = useState(kept?.name ?? "");
  const [prompt, setPrompt] = useState(kept?.prompt ?? "");
  const [envPick, setEnv] = useState(kept?.env ?? "");
  const [agentPick, setAgent] = useState(kept?.agent ?? "");
  const [repos, setRepos] = useState<RepoPick[]>(kept?.repos ?? []);
  const [mode, setMode] = useState(kept?.mode ?? "");
  const [config, setConfig] = useState<Record<string, string>>(kept?.config ?? {});
  const [trigger, setTrigger] = useState<Trigger>(kept?.trigger ?? "schedule");
  const [gh, setGh] = useState<GitHubTrigger>(kept?.gh ?? { events: ["issue_comment.created"], phrase: "@cot" });
  const [channels, setChannels] = useState(kept?.channels ?? "");
  const [users, setUsers] = useState(kept?.users ?? "");
  const [signing, setSigning] = useState("");
  const [botToken, setBotToken] = useState("");
  const [pick, setPick] = useState<Pick>(kept?.pick ?? defaultPick);
  useEffect(() => {
    if (isNew) setDraft(name || prompt ? { name, prompt, env: envPick, agent: agentPick, repos, mode, config, trigger, gh, channels, users, pick } : null);
  }, [isNew, name, prompt, envPick, agentPick, repos, mode, config, trigger, gh, channels, users, pick]); // eslint-disable-line react-hooks/exhaustive-deps
  const [zone, setZone] = useState(localZone());
  const [enabled, setEnabled] = useState(true);
  const [removing, setRemoving] = useState(false);
  const [loaded, setLoaded] = useState(isNew);
  useEffect(() => {
    if (!a || loaded) return;
    setName(a.name); setPrompt(a.spec.prompt); setEnv(a.spec.environment); setAgent(a.spec.harness); setRepos(a.spec.repos ?? []);
    setMode(a.spec.mode_id ?? ""); setConfig(a.spec.config ?? {}); setZone(a.timezone); setEnabled(a.enabled);
    setTrigger(a.trigger);
    if (a.trigger === "schedule") setPick(fromCron(a.schedule));
    if (a.trigger_config.github) setGh(a.trigger_config.github);
    setChannels(a.trigger_config.slack?.channels?.join(", ") ?? ""); setUsers(a.trigger_config.slack?.users?.join(", ") ?? "");
    setLoaded(true);
  }, [a, loaded]);

  const envs = (environments.data ?? []).map((t) => t.name);
  const env = envs.includes(envPick) ? envPick : envs.includes(defaultEnvironment) ? defaultEnvironment : envs[0];
  const agents = (harnesses.data ?? []).filter((h) => h.acp_command?.length);
  const connected = (h: Harness) => h.strategy !== "env_token" || h.optional || !!auth.data?.find((x) => x.id === h.id)?.connection;
  const agent = agents.find((h) => h.id === agentPick) ?? agents.find((h) => h.id === "claude") ?? agents.find(installable) ?? agents[0];
  const options = agent && known.data?.[agent.id];
  // Mode names that say the agent goes ahead without asking.
  const modeName = mode ? options?.modes?.availableModes.find((m) => m.id === mode) : options?.modes?.availableModes.find((m) => m.id === options.modes!.currentModeId);
  const mayAsk = !!options?.modes && !/bypass|yolo|full.?access|never ask|don.?t ask/i.test(`${modeName?.id ?? ""} ${modeName?.name ?? ""}`);

  const ready = !agent || connected(agent); // else it waits, paused, until the agent is connected
  const cron = toCron(pick);
  const badSchedule = !!usePreview(trigger === "schedule" ? cron : "", zone).error;
  const [tried, setTried] = useState(false);
  const missing = {
    name: !name.trim() && "Give it a name.",
    prompt: !prompt.trim() && "Say what each run should do.",
    cron: trigger === "schedule" && !cron && "Write a cron expression.",
    events: trigger === "github" && !gh.events.length && "Tick at least one event.",
    signing: trigger === "slack" && !signing && !(a?.trigger === "slack" && a.hook?.has_secret) && "Paste the signing secret of your Slack app.",
  };
  const form = useRef<HTMLFormElement>(null);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!Object.values(missing).some(Boolean)) return save.mutate();
    setTried(true);
    requestAnimationFrame(() => {
      const first = form.current?.querySelector<HTMLElement>("[data-missing] :is(input, textarea)");
      first?.focus();
      first?.scrollIntoView({ block: "center" });
    });
  };

  const save = useMutation({
    mutationFn: () => {
      const body: Req = {
        name: name.trim(), trigger, schedule: trigger === "schedule" ? toCron(pick) : "", timezone: zone, enabled: enabled && ready,
        github: trigger === "github" ? gh : undefined,
        slack: trigger === "slack" ? { channels: ids(channels), users: ids(users) } : undefined,
        slack_signing_secret: trigger === "slack" && signing ? signing : undefined,
        slack_bot_token: trigger === "slack" && botToken ? botToken : undefined,
        spec: { environment: env!, harness: agent!.id, repos, prompt, mode_id: mode || undefined,
          config: Object.fromEntries(choosable(options?.config).filter((o) => config[o.id] !== undefined).map((o) => [o.id, config[o.id]])) },
      };
      return isNew ? post<Automation>("/automations", body) : put<Automation>(`/automations/${id}`, body);
    },
    onSuccess: (x) => {
      qc.setQueryData<Automation[]>(["automations"], (l) => [...(l ?? []).filter((y) => y.id !== x.id), x]);
      qc.invalidateQueries({ queryKey: ["automations"] });
      toast(ready ? `${x.name} saved` : `${x.name} saved, and paused until ${agent!.display_name} is connected`);
      if (isNew) setDraft(null);
      setSigning(""); setBotToken("");
      if (isNew) nav(`/automations/${x.id}`, { replace: true, ...below("/automations") });
      else close();
    },
  });

  if (!loaded || (!isNew && !a) || !environments.data || !harnesses.data) {
    return <Page title="Automation"><LoadError what="The form" error={list.error ?? environments.error ?? harnesses.error} retry={() => Promise.all([list, environments, harnesses].map((q) => q.error && q.refetch()))} />{list.data && !a ? <Missing /> : !list.error && !environments.error && !harnesses.error && <Spinner />}</Page>;
  }
  return (
    <Page title={isNew ? "New automation" : "Edit automation"}
      up={<><Link className={upLinkCls} to="/automations">Automations</Link>{a && <> / <Link className={upLinkCls} to={`/automations/${a.id}`}>{a.name}</Link></>}</>}
      actions={!isNew && <Button variant="ghost" className="text-danger-text!" onClick={() => setRemoving(true)}>Delete…</Button>}>
      <form ref={form} className="max-w-2xl space-y-4" onSubmit={submit}>
        <div data-missing={missing.name || undefined}><Field label="Name" error={tried && missing.name}>
          <input data-autofocus aria-invalid={tried && !!missing.name} className={inputCls} autoComplete="off" placeholder="Nightly dependency update" value={name} onChange={(e) => setName(e.target.value.replace(/[\r\n]/g, " "))} />
        </Field></div>
        <div data-missing={missing.prompt || undefined}><Field label="Task" error={tried && missing.prompt} hint="Say what done looks like, such as opening a pull request.">
          <textarea aria-label="Task" aria-invalid={tried && !!missing.prompt} className={cx(textareaCls, "min-h-32")} placeholder="Update the dependencies, run the tests, and open a pull request if they pass."
            value={prompt} onChange={(e) => setPrompt(e.target.value)} />
        </Field></div>
        <div className="flex flex-wrap items-start gap-4">
          <Field label="Environment">
            <select className={boxCls} value={env ?? ""} onChange={(e) => setEnv(e.target.value)}>
              {envs.map((t) => <option key={t}>{t}</option>)}
            </select>
          </Field>
          <Field label="Repositories">
            <RepoPicker value={repos} onChange={setRepos} github={!!auth.data?.find((x) => x.id === "gh")?.connection} />
          </Field>
        </div>
        <div className="flex flex-wrap gap-4">
          <Field label="Agent">
            <select className={boxCls} value={agent?.id ?? ""} onChange={(e) => { setAgent(e.target.value); setMode(""); setConfig({}); }}>
              {agents.map((h) => (
                <option key={h.id} value={h.id}>
                  {h.display_name}{connected(h) ? "" : " (not connected)"}
                </option>
              ))}
            </select>
          </Field>
          {options && (
            <Field label="Model and mode">
              <div className="flex flex-wrap gap-2">
                <OptionSelects boxed config={options.config} values={config} modes={options.modes && modeChoices(options.modes)} mode={mode}
                  onConfig={(oid, v) => setConfig((c) => ({ ...c, [oid]: v }))} onMode={setMode} />
              </div>
            </Field>
          )}
        </div>
        {agent && !connected(agent) && (
          <p className="text-warning-text">{agent.display_name} is not connected. <Link className={textLinkCls} to={settingsLink("credentials")}>Connect it</Link> first, or the automation is saved paused.</p>
        )}
        {mayAsk && <Caution>Runs may wait for your approval in this mode. Choose one that does not ask.</Caution>}
        <Field label="Starts">
          <select className={boxCls} value={trigger} onChange={(e) => setTrigger(e.target.value as Trigger)}>
            <option value="schedule">On a schedule</option>
            <option value="github">On GitHub events</option>
            <option value="slack">From Slack</option>
          </select>
        </Field>
        {trigger === "schedule" && <div data-missing={missing.cron || undefined}><ScheduleFields pick={pick} onChange={setPick} zone={zone} />{tried && missing.cron && missed(missing.cron)}</div>}
        {trigger === "github" && <div className="space-y-4" data-missing={missing.events || undefined}><GitHubFields value={gh} onChange={setGh} />{tried && missing.events && missed(missing.events)}</div>}
        {trigger === "slack" && (
          <div className="space-y-4" data-missing={missing.signing || undefined}><SlackFields missing={tried && missing.signing} channels={channels} users={users} onChannels={setChannels} onUsers={setUsers}
            signing={signing} onSigning={setSigning} token={botToken} onToken={setBotToken} hook={a?.trigger === "slack" ? a.hook : undefined} /></div>
        )}
        {trigger !== "schedule" && (!a || a.trigger !== trigger) && <p className="text-ink-soft">Once it is saved, the automation's page shows how to connect {trigger === "github" ? "GitHub" : "Slack"}.</p>}
        <ErrorText error={save.error} />
        <div className="flex gap-2">
          <Button type="submit" variant="primary" busy={save.isPending} disabled={badSchedule || !env || !agent}>
            {isNew ? "Create automation" : "Save"}
          </Button>
          <Button type="button" variant="ghost" onClick={() => { if (isNew) setDraft(null); close(); }}>Cancel</Button>
        </div>
      </form>
      {removing && a && (
        <ConfirmModal title={`Delete ${a.name}?`} action="Delete" onClose={() => setRemoving(false)}
          run={() => del(`/automations/${a.id}`).then(() => { qc.invalidateQueries({ queryKey: ["automations"] }); nav("/automations", { replace: true }); })}>
          It stops running. The sessions of past runs move to your session list.
        </ConfirmModal>
      )}
    </Page>
  );
}
