import { useQuery } from "@tanstack/react-query";
import { createContext, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Link, useLocation, useNavigate } from "react-router";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { sizeText } from "../lib/attachments";
import { FileIcon } from "./Attachments";
import { imageURL, sandboxImageURL, type Environment, type SentFile, type Session } from "../lib/api";
import { useShared } from "../lib/cloud";
import { deniedCalls, lastIndex, plainError, type Conversation, type EnvChange, type Item, type PlanEntry, type Tool, type ToolContent } from "../lib/conversation";
import { changedLines, diffTotals } from "../lib/diff";
import { fileAddress, fileRef, keepFileLinks } from "../lib/fileLinks";
import { Totals } from "./Changes";
import { MemoryLine } from "./Memory";
import { Author, Reports, StartedThreads, Task } from "./Projects";
import { useAgentName } from "./Options";
import { againOf } from "../lib/newSession";
import { quoteParts } from "../lib/quotes";
import { failureOf, plainSetup } from "../lib/sessions";
import { settingsLink } from "../pages/Settings";
import { Badge, Button, Caution, Chevron, CopyButton, cx, ErrorText, Spinner, textLinkCls } from "./ui";

// How the conversation looks: messages, the agent's steps and notices. Both
// layouts show it the same way.

const kindIcons: Record<string, ReactNode> = {
  read: <><path d="M1.5 8S4 3.5 8 3.5 14.5 8 14.5 8 12 12.5 8 12.5 1.5 8 1.5 8z" /><circle cx="8" cy="8" r="2" /></>,
  search: <><circle cx="7" cy="7" r="4.5" /><path d="M10.5 10.5 14 14" /></>,
  execute: <><rect x="2" y="3" width="12" height="10" rx="2" /><path d="M5 6.5 7 8 5 9.5M8.5 10H11" /></>,
  fetch: <><circle cx="8" cy="8" r="6" /><path d="M2 8h12M8 2c4 4 4 8 0 12M8 2c-4 4-4 8 0 12" /></>,
  edit: <path d="M11 2.8a1.4 1.4 0 0 1 2 2L5.5 12.5l-3 .8.8-3z" />,
  other: <path d="M10 2.5a3.5 3.5 0 0 0-3.300 4.700L2.5 11.4l2.100 2.100 4.2-4.2A3.5 3.5 0 0 0 13.300 5l-2 2-1.900-.4L9 4.700l2-2a3.5 3.5 0 0 0-1-.2z" />,
};

// What kind of step it is. Its color follows the status, which the row also
// says in words.
function StepIcon({ kind, status }: { kind?: string; status?: string }) {
  return (
    <svg viewBox="0 0 16 16" className={cx("size-3.5 shrink-0", status === "failed" ? "text-danger-text" : status === "in_progress" && "animate-live text-live")}
      fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
      {kindIcons[kind ?? "other"] ?? kindIcons.other}
    </svg>
  );
}

const statusWord: Record<string, string> = { pending: "Waiting", in_progress: "Running", failed: "Failed" };

export function Diff({ c }: { c: ToolContent }) {
  const [full, setFull] = useState(false);
  const lines = useMemo(() => changedLines(c.old_text ?? "", c.new_text ?? "", full), [c.old_text, c.new_text, full]);
  return (
    <div>
      <div className="mb-1 truncate font-mono text-code-small text-machine-ink-soft" title={c.path}>{c.path}{c.old_text == null && " (new file)"}</div>
      <pre className="max-h-96 overflow-auto text-code-small whitespace-pre-wrap [overflow-wrap:anywhere]">
        <div>
          {lines.map((l, i) => l.t === "gap" ? (
            <button key={i} type="button" className="block w-full bg-machine-raised px-1.5 text-left text-machine-ink-soft hover:text-machine-ink" onClick={() => setFull(true)}>
              ⋯ {l.hidden} unchanged lines
            </button>
          ) : (
            <div key={i} className={cx("pr-1.5 pl-[calc(0.375rem+2ch)] -indent-[2ch]", l.t === "add" ? "bg-diff-add-tint text-diff-add" : l.t === "del" ? "bg-diff-del-tint text-diff-del" : "text-machine-ink-soft")}>
              {l.t === "add" ? "+ " : l.t === "del" ? "- " : "  "}
              {l.text}
            </div>
          ))}
        </div>
      </pre>
    </div>
  );
}

// The command a tool runs, if that is what it does.
export function commandOf(input: unknown) {
  const c = (input as { command?: unknown } | null | undefined)?.command;
  return Array.isArray(c) ? c.join(" ") : typeof c === "string" ? c : undefined;
}

export function Command({ text }: { text: string }) {
  return <pre className="overflow-auto text-code-small whitespace-pre-wrap"><span className="text-machine-ink-soft select-none">$ </span>{text}</pre>;
}

// What a tool was asked to do: a command, an edit or else its fields.
function ToolInput({ input }: { input: unknown }) {
  if (typeof input !== "object" || !input) return <pre className="overflow-auto text-code-small whitespace-pre-wrap">{String(input)}</pre>;
  const v = input as Record<string, unknown>;
  const text = (k: string) => (typeof v[k] === "string" ? (v[k] as string) : undefined);
  const path = text("file_path") ?? text("path");
  const command = commandOf(v);
  if (command !== undefined) {
    return (
      <>
        {text("description") && <p className="text-caption text-machine-ink-soft">{text("description")}</p>}
        <Command text={command} />
      </>
    );
  }
  if (path && text("new_string") !== undefined) return <Diff c={{ type: "diff", path, old_text: text("old_string") ?? "", new_text: text("new_string") }} />;
  if (path && text("content") !== undefined) return <Diff c={{ type: "diff", path, new_text: text("content") }} />;
  return (
    <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 font-mono text-code-small">
      {Object.entries(v).map(([k, x]) => (
        <div key={k} className="contents">
          <dt className="text-machine-ink-soft">{k}</dt>
          <dd className="whitespace-pre-wrap [overflow-wrap:anywhere]">{typeof x === "string" ? x : JSON.stringify(x, null, 2)}</dd>
        </div>
      ))}
    </dl>
  );
}

const isCommand = (t: Tool) => t.kind === "execute" || commandOf(t.raw_input) !== undefined;

// The command in full, as the row cuts it off, and what it printed.
function CommandBody({ tool }: { tool: Tool }) {
  const output = tool.content?.filter((c) => c.type === "text") ?? [];
  return (
    <div className="space-y-3">
      {commandOf(tool.raw_input) !== undefined ? <ToolInput input={tool.raw_input} /> : <Command text={toolTitle(tool)} />}
      {output.map((c, i) => <pre key={i} className="text-code-small whitespace-pre-wrap [overflow-wrap:anywhere]">{c.text}</pre>)}
    </div>
  );
}

export function ToolBody({ tool }: { tool: Tool }) {
  return (
    <div className="space-y-3">
      {tool.content?.map((c, i) =>
        c.type === "diff" ? (
          <Diff key={i} c={c} />
        ) : c.type === "text" ? (
          <pre key={i} className="max-h-72 overflow-auto text-code-small whitespace-pre-wrap">{c.text}</pre>
        ) : null,
      )}
      {!tool.content?.length && tool.raw_input != null && (
        <ToolInput input={tool.raw_input} />
      )}
    </div>
  );
}

function DiffTotals({ diffs }: { diffs: ToolContent[] }) {
  const c = useMemo(() => diffs.map((d) => diffTotals(d.old_text ?? "", d.new_text ?? ""))
    .reduce((a, b) => ({ additions: a.additions + b.additions, deletions: a.deletions + b.deletions }), { additions: 0, deletions: 0 }), [diffs]);
  return <Totals c={c} />;
}

const stepCls =
  "-mx-2 flex w-[calc(100%+1rem)] items-center gap-2.5 rounded-code px-2 py-1 phone:min-h-9 text-left text-ink-soft transition-colors duration-150 enabled:hover:bg-fill enabled:hover:text-ink disabled:cursor-default";

// Some agents title a step only by its kind ("read"): name the file too.
function toolTitle(t: Tool) {
  const title = t.title || t.kind || "Tool call";
  const v = (typeof t.raw_input === "object" && t.raw_input ? t.raw_input : {}) as Record<string, unknown>;
  const path = [v.file_path, v.filePath, v.path].find((x): x is string => typeof x === "string" && x !== "");
  const bare = /^[a-z_]+$/i.test(title);
  const word = bare ? title.charAt(0).toUpperCase() + title.slice(1).replace(/_/g, " ") : title;
  return bare && path ? `${word} ${path}` : word;
}

// A quiet line while closed; its output is a machine panel. A command stays
// closed even if it fails, and its panel has one height, so that the thread
// does not move while commands run.
// One the user did not allow is no failure: it says so, and nothing more.
function ToolCard({ tool, denied, open, onOpen }: { tool: Tool; denied?: boolean; open: boolean | null; onOpen: (open: boolean) => void }) {
  const diffs = useMemo(() => tool.content?.filter((c) => c.type === "diff") ?? [], [tool.content]);
  const empty = !tool.content?.length && tool.raw_input == null;
  const command = isCommand(tool) && !diffs.length;
  const isOpen = !empty && (open ?? (!denied && (diffs.length > 0 || (tool.status === "failed" && !command))));
  return (
    <div data-testid={denied ? "denied" : "tool-call"}>
      <button
        className={stepCls}
        aria-expanded={isOpen} disabled={empty} onClick={() => onOpen(!isOpen)}
      >
        <StepIcon kind={diffs.length ? "edit" : tool.kind} status={denied ? undefined : tool.status} />
        <span className="min-w-0 truncate">{toolTitle(tool)}</span>
        {!empty && <Chevron open={isOpen} />}
        <span className="ml-auto shrink-0 pl-2 text-caption">
          {denied ? "Denied" : <>{tool.status && statusWord[tool.status]} {diffs.length > 0 && <DiffTotals diffs={diffs} />}</>}
        </span>
      </button>
      {isOpen && (
        <div className={cx("on-machine mt-1.5 rounded-tile bg-machine px-3 py-2.5 text-machine-ink shadow-machine", command && "h-60 overflow-y-auto")}
          tabIndex={command ? 0 : undefined} role={command ? "region" : undefined} aria-label={command ? "Command and output" : undefined}>
          {command ? <CommandBody tool={tool} /> : <ToolBody tool={tool} />}
        </div>
      )}
    </div>
  );
}

function Step({ tool }: { tool: Tool }) {
  const [open, setOpen] = useState<boolean | null>(null);
  return <ToolCard tool={tool} open={open} onOpen={setOpen} />;
}

// Steps that only look around. A run of them is one line from the start, so that
// answers, edits and problems stand out and the thread keeps its height.
const routine: Record<string, (n: number) => string> = {
  read: (n) => `read ${n} file${n > 1 ? "s" : ""}`,
  search: (n) => `searched ${n === 1 ? "once" : `${n} times`}`,
  execute: (n) => `ran ${n} command${n > 1 ? "s" : ""}`,
  fetch: (n) => `fetched ${n} page${n > 1 ? "s" : ""}`,
  other: (n) => `${n} other step${n > 1 ? "s" : ""}`,
};
const routineKind = (t: Tool) => (!t.kind || t.kind === "think" ? "other" : t.kind);
const looksAround = (it: Item): it is ToolItem => it.t === "tool" && it.tool.status !== "failed" && routineKind(it.tool) in routine && !it.tool.content?.some((c) => c.type === "diff");
// Shown as nothing.
const isHidden = (it: Item) => (it.t === "notice" && it.level === "info") || it.t === "permission";

type ThoughtItem = Extract<Item, { t: "thought" }>;
type ToolItem = Extract<Item, { t: "tool" }>;
type StartItem = Extract<Item, { t: "start" }>;
type Row = { at: number; item: Item } | { at: number; steps: Item[] } | { at: number; starts: StartItem[] };

// The rows of a working agent only ever get more: one that showed and went away
// again would make the thread jump. So a run of steps takes in the thoughts
// between and after them at once.
function toRows(items: Item[], denied: Set<string>): Row[] {
  const isRoutine = (it: Item): it is ToolItem => looksAround(it) && !denied.has(it.tool.tool_call_id);
  const rows: Row[] = [];
  for (let i = 0; i < items.length; i++) {
    let end = i;
    for (let j = i; isRoutine(items[i]) && j < items.length && (isRoutine(items[j]) || items[j].t === "thought" || isHidden(items[j])); j++) {
      if (!isHidden(items[j])) end = j;
    }
    const last = rows[rows.length - 1];
    const it = items[i];
    // The thread in the list below says the same.
    if (it.t === "tool" && it.tool.status !== "failed" && /(^|_)start_thread$/.test(it.tool.title ?? "")) continue;
    if (it.t === "start") {
      // Threads that were started one after another are one list, before the
      // steps that the agent took for it.
      let j = rows.length - 1;
      while (j >= 0 && "steps" in rows[j]) j--;
      const list = rows[j];
      if (list && "starts" in list) list.starts.push(it);
      else rows.push({ at: i, starts: [it] });
    } else if (isRoutine(items[i])) rows.push({ at: i, steps: items.slice(i, end + 1) });
    // One thought after another reads as one.
    else if (items[i].t === "thought" && last && "item" in last && last.item.t === "thought")
      last.item = { ...last.item, text: `${last.item.text}\n\n${(items[i] as ThoughtItem).text}` };
    else rows.push({ at: i, item: items[i] });
    i = end;
  }
  return rows;
}

function Steps({ items, denied }: { items: Item[]; denied?: boolean }) {
  const [open, setOpen] = useState(false);
  // Kept here: a step that was opened stays open when others join it.
  const [first, setFirst] = useState<boolean | null>(null);
  const tools = items.filter((it): it is ToolItem => it.t === "tool");
  const thoughts = items.some((it) => it.t === "thought");
  if (tools.length === 1 && !thoughts) return <ToolCard tool={tools[0].tool} denied={denied} open={first} onOpen={(o) => { setFirst(o); setOpen(o); }} />;
  const counts = new Map<string, number>();
  for (const { tool } of tools) counts.set(routineKind(tool), (counts.get(routineKind(tool)) ?? 0) + 1);
  const text = tools.length === 1 ? toolTitle(tools[0].tool) : [...counts].map(([k, n]) => routine[k](n)).join(", ");
  const now = tools.filter((it) => it.tool.status && it.tool.status in statusWord).pop()?.tool;
  return (
    <div data-testid="steps">
      <button className={stepCls} aria-expanded={open} onClick={() => { setOpen(!open); if (tools.length === 1) setFirst(!open); }}>
        <StepIcon kind={now ? now.kind : [...counts.keys()][0]} status={now?.status} />
        <span className="min-w-0 truncate">{now ? toolTitle(now) : text.charAt(0).toUpperCase() + text.slice(1)}</span>
        <Chevron open={open} />
        {now && <span className="ml-auto shrink-0 pl-2 text-caption">{tools.length > 1 && `${tools.length} steps · `}{statusWord[now.status!]}</span>}
      </button>
      {open && (
        <div className="mt-1 ml-0.75 flex flex-col gap-1 border-l border-line pl-4">
          {items.map((it) => it.t === "thought" ? <Thought key={it.key} text={it.text} />
            : it.t !== "tool" ? null
            : it === tools[0] ? <ToolCard key={it.key} tool={it.tool} open={first} onOpen={setFirst} /> : <Step key={it.key} tool={it.tool} />)}
        </div>
      )}
    </div>
  );
}

const network = (mode: string, allow: string[]) => (mode === "allowlist" ? ["Only these hosts:", ...allow].join("\n") : "Any host");

// What a change to the environment does, against the environment as it is now.
export function EnvChangeBody({ change }: { change: EnvChange }) {
  const at = useShared();
  const cur = useQuery({ queryKey: at.key("environment", change.environment), queryFn: () => at.get<Environment>(`/environments/${encodeURIComponent(change.environment)}`) });
  if (cur.isPending) return <p className="flex items-center gap-2 text-machine-ink-soft"><Spinner className="size-3.5" /> Reading the environment…</p>;
  if (cur.isError) return <p className="text-machine-ink-soft">Could not read the environment {change.environment}: {(cur.error as Error).message}</p>;
  const t = cur.data;
  const net = change.egress_mode !== undefined || change.egress_allow !== undefined;
  return (
    <>
      {change.setup_script !== undefined && <Diff c={{ type: "diff", path: "Setup script", old_text: t.setup_script, new_text: change.setup_script }} />}
      {change.startup_script !== undefined && <Diff c={{ type: "diff", path: "Startup script", old_text: t.startup_script, new_text: change.startup_script }} />}
      {net && (
        <Diff c={{ type: "diff", path: "Network access", old_text: network(t.egress_mode, t.egress_allow),
          new_text: network(change.egress_mode ?? t.egress_mode, change.egress_allow ?? t.egress_allow) }} />
      )}
    </>
  );
}

// Closed also while it is being written: the line at the end says "Thinking…".
function Thought({ text }: { text: string }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="text-ink-soft">
      <button className="flex items-center gap-1.5 rounded-code hover:text-ink" aria-expanded={open} onClick={() => setOpen(!open)}>
        Thought
        <Chevron open={open} />
      </button>
      {open && <div className="mt-1.5 border-l-2 border-line pl-3 whitespace-pre-wrap">{text}</div>}
    </div>
  );
}

// now: of the turn that runs. What an earlier one left undone stays undone.
function Plan({ entries, now }: { entries: PlanEntry[]; now: boolean }) {
  return (
    <div className="rounded-tile bg-raised px-3 py-2.5 shadow-hairline" data-testid="plan">
      <div className="mb-1.5 text-label">Plan</div>
      <ul className="space-y-1">
        {entries.map((e, i) => (
          <li key={i} className={cx("flex items-baseline gap-2.5", e.status === "completed" && "text-ink-soft")}>
            <span className="w-3 shrink-0 text-center text-caption" title={e.status === "completed" ? "Done" : e.status === "in_progress" && now ? "In progress" : "Not done"}>
              {e.status === "completed" ? "✓" : <span className={cx("inline-block size-1.5 rounded-full align-middle", e.status === "in_progress" && now ? "animate-live bg-live" : "shadow-[inset_0_0_0_1px_var(--color-ink-soft)]")} />}
            </span>
            {e.content}
          </li>
        ))}
      </ul>
    </div>
  );
}

export function CodeBlock({ children }: { children?: ReactNode }) {
  const pre = useRef<HTMLPreElement>(null);
  return (
    <div className="group/code on-machine relative">
      <pre ref={pre}>{children}</pre>
      <CopyButton label="Copy code" text={() => pre.current?.innerText ?? ""}
        className="absolute top-2 right-2 phone:top-1 phone:right-1 bg-machine-raised text-machine-ink opacity-0 [@media(hover:none)]:opacity-100 group-hover/code:opacity-100 focus-visible:opacity-100" />
    </div>
  );
}

// An image inside a link leads where the link does.
const InLink = createContext(false);

// A link of an agent or a document. One to a file opens it in Cot, and Back
// returns to where the link was.
function TextLink({ session, resolve, href = "", id, children }: { session: string; resolve: (path: string) => string; href?: string; id?: string; children?: ReactNode }) {
  const here = useLocation();
  const file = fileRef(href);
  const inner = <InLink.Provider value>{children}</InLink.Provider>;
  if (file) return <Link id={id} to={fileAddress(session, resolve(file.path), file.line)} state={{ up: here.pathname + here.search }}>{inner}</Link>;
  return href ? <a id={id} href={href} target="_blank" rel="noreferrer">{inner}</a> : <a id={id}>{children}</a>;
}

// The agent shows an image by pointing to its file. The page reads the file
// when the message is shown, so it may be gone by then.
function SandboxImage({ session, resolve, src = "", alt, width, height }: { session: string; resolve: (path: string) => string; src?: string; alt?: string; width?: string | number; height?: string | number }) {
  const linked = useContext(InLink);
  const file = fileRef(src);
  const [failed, setFailed] = useState(false);
  if (!file) {
    // The content security policy blocks images of other sites.
    if (linked) return <>{alt || src}</>;
    return src ? <a href={src} target="_blank" rel="noreferrer">{alt || src}</a> : null;
  }
  const path = resolve(file.path);
  if (failed) {
    return (
      <span className="my-1 block rounded-tile px-3 py-2 text-caption text-ink-soft shadow-hairline" data-testid="image-missing">
        Could not show <code>{path}</code>. It may be gone, over 10 MB, or not a PNG, JPEG, GIF or WebP.
      </span>
    );
  }
  const url = sandboxImageURL(session, path);
  const img = <img src={url} alt={alt || path} width={width} height={height} loading="lazy" onError={() => setFailed(true)} className="max-h-[28rem] max-w-full rounded-code bg-fill shadow-hairline" />;
  if (linked) return img;
  return <a href={url} target="_blank" rel="noreferrer" className="my-1 block w-fit" title={path}>{img}</a>;
}

const asIs = (path: string) => path; // the files panel starts at the working directory

// How Markdown of a session shows. resolve says where its paths start.
export const sessionMarkdown = (session: string, resolve: (path: string) => string = asIs) => ({
  pre: ({ children }: { children?: ReactNode }) => <CodeBlock>{children}</CodeBlock>,
  // As wide as the text; a wider table scrolls by itself.
  table: ({ children }: { children?: ReactNode }) => <div className="overflow-x-auto"><table>{children}</table></div>,
  a: ({ href, id, children }: { href?: string; id?: string; children?: ReactNode }) => <TextLink session={session} resolve={resolve} href={href} id={id}>{children}</TextLink>,
  img: ({ src, alt, width, height }: { src?: string | Blob; alt?: string; width?: string | number; height?: string | number }) =>
    <SandboxImage session={session} resolve={resolve} src={typeof src === "string" ? src : undefined} alt={alt} width={width} height={height} />,
});

// What an agent wrote: a message or a plan.
export function AgentMarkdown({ session, text }: { session: string; text: string }) {
  const parts = useMemo(() => sessionMarkdown(session), [session]);
  return <Markdown remarkPlugins={[remarkGfm]} urlTransform={keepFileLinks} components={parts}>{text}</Markdown>;
}

// The last text of a turn is the answer: it can be copied.
function AgentText({ session, text, streaming, answer }: { session: string; text: string; streaming?: boolean; answer?: boolean }) {
  return (
    <div className="group/answer">
      <div className="markdown text-prose" data-testid={streaming ? "agent-streaming" : "agent-message"}>
        <AgentMarkdown session={session} text={text} />
      </div>
      {answer && <CopyButton label="Copy answer" text={() => text} className="mt-1 -ml-2 text-ink-soft opacity-0 [@media(hover:none)]:opacity-100 group-hover/answer:opacity-100 hover:bg-fill hover:text-ink focus-visible:opacity-100" />}
    </div>
  );
}

function UserText({ session, text, images, files, unsent }: { session: string; text: string; images?: string[]; files?: SentFile[]; unsent?: boolean }) {
  const parts = useMemo(() => quoteParts(text), [text]);
  return (
    <div className={cx("max-w-[80%] self-end rounded-card bg-message px-3.5 py-2 text-prose whitespace-pre-wrap [overflow-wrap:anywhere]", unsent && "text-ink-soft")} data-testid={unsent ? undefined : "user-message"}>
      {images && (
        <div className={cx("flex flex-wrap gap-2", text ? "mt-1 mb-2" : "my-1")}>
          {images.map((i, n) => (
            <a key={i} href={imageURL(session, i)} target="_blank" rel="noreferrer">
              <img src={imageURL(session, i)} alt={`Attached image ${n + 1}`} className="max-h-48 max-w-full rounded-code" />
            </a>
          ))}
        </div>
      )}
      {files && (
        <ul className={cx("flex flex-wrap gap-1.5", text ? "mt-1 mb-2" : "my-1")} aria-label="Attached files">
          {files.map((f) => (
            <li key={f.id} className="flex h-7 max-w-full min-w-0 items-center gap-1.5 rounded-control bg-fill px-2" title={f.name}>
              <FileIcon />
              <span className="truncate text-label">{f.name}</span>
              <span className="shrink-0 text-caption text-ink-soft">{sizeText(f.size)}</span>
            </li>
          ))}
        </ul>
      )}
      {parts.map((p, i) => p.quote
        ? <blockquote key={i} className="my-1.5 border-l-2 border-field pl-3 text-ink-soft first:mt-0.5 last:mb-0.5">{p.text}</blockquote>
        : <div key={i}>{p.text}</div>)}
    </div>
  );
}

// ---------------------------------------------------------------------------

// A session without one of these takes the next message, paused or not.
const statusText: Record<string, string> = { running: "Working", waiting_permission: "Needs approval", starting: "Setting up" };

export function SessionBadge({ s }: { s: Session }) {
  const text = statusText[s.status];
  if (text) return <Badge status={s.status} tone={s.status === "running" ? "busy" : undefined}>{text}</Badge>;
  const why = failureOf(s);
  return why && !s.moved && <span title={why}><Badge status="error">Failed</Badge></span>;
}

// Opens the page of a new session with what this one has, to start over.
export function useStartAgain(s: Session) {
  const nav = useNavigate();
  return (prompt?: string) => nav("/", { state: { again: againOf(s, prompt) } });
}

// The environment of the session is gone for good; its conversation is not.
export function BrokenNotice({ s, className }: { s: Session; className?: string }) {
  const again = useStartAgain(s);
  return (
    <div className={className} data-testid="broken">
      <ErrorText error="This session's copy of the environment is broken. You can still read the conversation.">
        <div className="mt-2"><Button size="sm" onClick={() => again()}>{s.repos?.length ? "Start a new session with the same repositories" : "Start a new session"}</Button></div>
      </ErrorText>
    </div>
  );
}

// Names a page of the settings as a link.
function WithLinks({ text }: { text: string }) {
  return <>{text.split(/(Settings → [A-Z][a-z]+)/).map((t, i) => (i % 2 ? <Link key={i} className={textLinkCls} to={settingsLink(t.slice("Settings → ".length).toLowerCase())}>{t}</Link> : t))}</>;
}

// A warning is read once. Later it is a line that opens.
function Warning({ text, old }: { text: string; old: boolean }) {
  const [open, setOpen] = useState(false);
  if (!old) return <Caution><WithLinks text={text} /></Caution>;
  return (
    <div className="text-caption text-ink-soft">
      <button type="button" className={cx(stepCls, "text-caption")} aria-expanded={open} onClick={() => setOpen(!open)}>
        <span className="min-w-0 truncate">{text}</span><Chevron open={open} />
      </button>
      {open && <div className="mt-1.5 text-body"><Caution><WithLinks text={text} /></Caution></div>}
    </div>
  );
}

// A message that Cot sent the agent by itself, such as about failed checks.
function FromCot({ text }: { text: string }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="text-ink-soft" data-testid="from-cot">
      <button type="button" className={stepCls} aria-expanded={open} onClick={() => setOpen(!open)}><span className="min-w-0 truncate">Cot: {text.split("\n", 1)[0]}</span><Chevron open={open} /></button>
      {open && <div className="mt-1.5 border-l-2 border-line pl-3 whitespace-pre-wrap [overflow-wrap:anywhere]">{text}</div>}
    </div>
  );
}

// Why the work stopped, in plain words, and a way on if it is the last thing
// that happened.
function Failure({ c, text, turn, last }: { c: Conversation; text: string; turn?: boolean; last: boolean }) {
  const agentName = useAgentName();
  const s = c.sess;
  const said = turn && s ? plainError(text, agentName(s.harness)) : plainSetup(text);
  // Nothing was done yet, so another start can have other repositories.
  const unstarted = !!s?.failure && !turn && !s.folder && !s.moved && !c.st.items.some((i) => i.t === "user");
  return (
    <ErrorText error={turn ? `The turn failed. ${said}` : said}>
      {said !== text && (
        <details className="mt-1.5 text-caption">
          <summary className="w-fit cursor-pointer phone:min-h-9 phone:py-2">Details</summary>
          <p className="mt-1 font-mono text-code-small">{text}</p>
        </details>
      )}
      {last && (c.canRetry || unstarted) && (
        <div className="mt-2 flex flex-wrap gap-2">
          {c.canRetry && <Button size="sm" busy={c.retry.isPending} disabled={!!c.lost} onClick={() => c.retry.mutate()}>Try again</Button>}
          {unstarted && <StartOver s={s} prompt={c.queue[0]?.text} />}
        </div>
      )}
    </ErrorText>
  );
}

function StartOver({ s, prompt }: { s: Session; prompt?: string }) {
  const again = useStartAgain(s);
  return <Button size="sm" onClick={() => again(prompt)}>Start again with other repositories</Button>;
}

// Said to screen readers only: what changed while the user was elsewhere.
export function Announcer({ c }: { c: Conversation }) {
  const { status, pendingPerm, sess, loaded } = c;
  const before = useRef(status);
  const [text, setText] = useState("");
  const asks = pendingPerm && `Needs approval: ${pendingPerm.tool.title || "a tool call"}`;
  useEffect(() => {
    const was = before.current;
    before.current = status;
    if (!loaded) return;
    if (asks) setText(asks);
    else if (status === "running" && was !== "running") setText("Working");
    else if ((status === "idle" || status === "ended") && (was === "running" || was === "starting" || was === "waiting_permission")) setText(sess?.failure ? "Failed" : "Finished");
  }, [status, asks, loaded, sess?.failure]);
  return <p role="status" aria-live="polite" className="sr-only" data-testid="announcer">{text}</p>;
}

// Before the first messages arrive.
function Loading() {
  const [slow, setSlow] = useState(false);
  useEffect(() => { const t = setTimeout(() => setSlow(true), 5000); return () => clearTimeout(t); }, []);
  return <p className="flex items-center gap-2 py-4 text-ink-soft"><Spinner className="size-3.5" /> {slow ? "Still loading. Cot may be busy, or the connection slow." : "Loading the conversation…"}</p>;
}

// Everything said and done so far, and what happens right now.
export function Messages({ id, c }: { id: string; c: Conversation }) {
  const { st, conn, queue, status, running, unsent, progress, pendingPerm } = c;
  const denied = useMemo(() => deniedCalls(st.items), [st.items]);
  // A thought has its row from its first word. Thoughts are keyed by their
  // number, so that one stays open when it is done.
  const items = useMemo(() => {
    let n = 0;
    const list: Item[] = st.items.map((it) => (it.t === "thought" ? { ...it, key: `thought-${n++}` } : it));
    if (st.live.thought) list.push({ t: "thought", key: `thought-${n}`, text: st.live.thought });
    return list;
  }, [st.items, st.live.thought]);
  const rows = useMemo(() => toRows(items, denied), [items, denied]);
  const agentName = useAgentName();
  const broken = c.sess?.workspace_status === "error";
  const end = lastIndex(st.items, (it) => !(it.t === "notice" && it.level === "info") && it.t !== "switched");
  return (
    <>
    {!c.loaded && st.items.length === 0 && conn !== "error" && <Loading />}
    {!broken && queue.length === 0 && st.items.every((it) => it.t === "notice" && it.level === "info") && conn === "live" && status !== "starting" && (
      <p className="py-4 text-lead">This session is ready. <span className="text-ink-soft">Send a message to start.</span></p>
    )}
    {rows.map((row) => {
      if ("starts" in row) return <StartedThreads key={row.starts[0].key} project={c.sess?.project_id} items={row.starts} />;
      if ("steps" in row) return <Steps key={row.steps[0].key} items={row.steps} />;
      const it = row.item;
      switch (it.t) {
        case "user":
          if (it.updates?.length) return <Reports key={it.key} project={c.sess?.project_id} updates={it.updates} />;
          if (it.from === "coordinator") return <Task key={it.key} text={it.text} />;
          if (it.from) return <FromCot key={it.key} text={it.text} />;
          return it.by ? <div key={it.key} className="flex flex-col"><Author id={it.by} /><UserText session={id} text={it.text} images={it.images} files={it.files} /></div>
            : <UserText key={it.key} session={id} text={it.text} images={it.images} files={it.files} />;
        case "agent": {
          // A message steered into the turn does not end what came before it.
          const after = items.slice(row.at + 1).find((x) => !(x.t === "user" && x.steered));
          return <AgentText key={it.key} session={id} text={it.text} answer={after ? after.t === "user" : !running} />;
        }
        case "thought":
          return <Thought key={it.key} text={it.text} />;
        case "plan":
          return <Plan key={it.key} entries={it.entries} now={running && it.key === st.planKey} />;
        case "tool":
          return <Steps key={it.key} items={[it]} denied={denied.has(it.tool.tool_call_id)} />; // also here, to stay open when it fails
        case "permission":
          // What was allowed or denied says so itself, if the agent lists it as a step.
          return it !== pendingPerm && denied.has(it.tool.tool_call_id) && !st.items.some((x) => x.t === "tool" && x.tool.tool_call_id === it.tool.tool_call_id)
            && <Steps key={it.key} items={[{ t: "tool", key: it.key, tool: it.tool }]} denied />;
        case "notice":
          return it.level === "error" ? <Failure key={it.key} c={c} text={it.text} last={row.at === end} />
            : it.level === "warn" ? <Warning key={it.key} text={it.text} old={st.items.filter((x, i) => i > row.at && x.t === "user").length > (running ? 1 : 0)} />
            : it.level === "note" ? <p key={it.key} className="text-caption break-words text-ink-soft" data-testid="note">{it.text}</p>
            : null; // progress: see below
        case "memory":
          return <MemoryLine key={it.key} item={it} />;
        case "switched":
          if (it.reason === "limit") {
            const what = it.limit ? it.limit.replace(/^[A-Z](?=[a-z])/, (c) => c.toLowerCase()) : "plan limit";
            return (
              <div key={it.key} className="rounded-tile px-3.5 py-2.5 shadow-hairline" data-testid="fallback">
                <p className="text-label">⇄ Continued with {agentName(it.to)}</p>
                <p className="mt-0.5 text-ink-soft">
                  {agentName(it.from)}'s {what} ran out. {agentName(it.to)} picked up from here{it.resent ? " and got your last message again." : "."}
                </p>
              </div>
            );
          }
          return (
            <div key={it.key} className="flex items-center gap-3 text-caption text-ink-soft" role="separator" aria-label={`Switched from ${agentName(it.from)} to ${agentName(it.to)}`}>
              <span className="h-px flex-1 bg-line" />
              Switched from {agentName(it.from)} to {agentName(it.to)}
              <span className="h-px flex-1 bg-line" />
            </div>
          );
        case "turn":
          return it.error ? <Failure key={it.key} c={c} text={it.error} turn last={row.at === end} />
            : <p key={it.key} className="text-caption text-ink-soft">{it.stop === "cancelled" ? "Stopped" : `The turn ended early: ${it.stop}`}</p>;
      }
    })}
    {st.live.agent && <AgentText session={id} text={st.live.agent} streaming />}
    {unsent && <UserText session={id} text={unsent.text} images={unsent.images} files={unsent.files} unsent />}
    {status === "starting" && (
      <div className="flex flex-col gap-2" data-testid="setting-up">
        <div className="flex items-center gap-2 text-ink-soft">
          <Spinner className="size-3.5" /> {progress ?? "Setting up the session…"}
        </div>
        {st.setupOutput && (
          <pre className="on-machine max-h-32 overflow-auto whitespace-pre-wrap break-all rounded-tile bg-machine px-3 py-2.5 text-code text-machine-ink-soft" aria-label="Output of the script">{st.setupOutput}</pre>
        )}
      </div>
    )}
    {/* There for the whole turn, or the thread would jump with every step. */}
    {running && !pendingPerm && !c.lost && (
      <div className="flex items-center gap-2 text-ink-soft">
        <Spinner className="size-3.5" /> {st.live.thought && !st.live.agent ? "Thinking…" : "Working…"}
      </div>
    )}
    </>
  );
}
