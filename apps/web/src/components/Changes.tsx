import { useMutation, useQueryClient } from "@tanstack/react-query";
import { flushSync } from "react-dom";
import { Fragment, useRef, useState, type ReactNode } from "react";
import { tip, useShortcut } from "../lib/keys";
import { Link } from "react-router";
import { useChanges, type Review } from "../lib/changes";
import { isOn, lineOf, type Comment } from "../lib/comments";
import { PanelBar } from "./SidePanel";
import { post, type PullRequest, type RepoChanges, type Session } from "../lib/api";
import { type DiffFile, type DiffLine } from "../lib/patch";
import { Badge, Button, Caution, CheckBox, Chevron, CloseIcon, cx, ErrorText, IconButton, LoadError, menuItemCls, Popover, quietPillCls, textareaCls, pillSelectCls, Spinner, useCopy, useToast } from "./ui";

export function Totals({ c, machine }: { c: { additions: number; deletions: number }; machine?: boolean }) {
  return (
    <span className="font-mono text-code-small font-normal">
      <span className={machine ? "text-diff-add" : "text-success-text"}>+{c.additions}</span>{" "}
      <span className={machine ? "text-diff-del" : "text-danger-text"}>−{c.deletions}</span>
    </span>
  );
}

export const LARGE = 400; // lines; larger files start collapsed
export const FOLDED = 10; // files; with more, all of them do

// Brings a file into view and opens it, also in a repository that is closed.
export function showFile(list: HTMLElement | null, repo: string, path: string) {
  const press = (b?: HTMLElement | null) => { if (b?.getAttribute("aria-expanded") === "false") flushSync(() => b.click()); };
  const all = (q: string) => [...(list?.querySelectorAll<HTMLElement>(q) ?? [])];
  press(all("[data-repo]").find((e) => e.dataset.repo === repo)?.querySelector<HTMLElement>("button"));
  const head = all("[data-file-head]").find((e) => e.dataset.fileHead === `${repo}/${path}`);
  press(head);
  head?.focus({ preventScroll: true });
  head?.scrollIntoView({ block: "start" });
}

function CommentForm({ line, onAdd, onClose }: { line: number; onAdd: (text: string) => void; onClose: () => void }) {
  const [text, setText] = useState("");
  const add = () => { if (text.trim()) { onAdd(text.trim()); onClose(); } };
  return (
    <div className="space-y-2">
      <textarea aria-label={`Comment on line ${line}`} className={cx(textareaCls, "min-h-16")} placeholder="What should change here?" value={text} autoFocus onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.nativeEvent.isComposing) return;
          if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); add(); }
          if (e.key === "Escape") { e.preventDefault(); onClose(); }
        }} />
      <div className="flex gap-2">
        <Button size="sm" variant="primary" disabled={!text.trim()} onClick={add}>Add comment</Button>
        <Button size="sm" variant="ghost" onClick={onClose}>Cancel</Button>
      </div>
    </div>
  );
}

export function CommentText({ c, onRemove, where }: { c: Comment; onRemove: () => void; where?: boolean }) {
  return (
    <div className="flex items-start gap-2" data-testid="comment">
      <p className="min-w-0 flex-1 whitespace-pre-wrap [overflow-wrap:anywhere]">
        {where && <span className="block font-mono text-code-small text-ink-soft">{c.file}:{c.line}</span>}
        {c.text}
      </p>
      <IconButton label="Remove comment" className="-my-1" onClick={onRemove}><CloseIcon /></IconButton>
    </div>
  );
}

function FileDiff({ f, repo, session, review, folded }: Parameters<FileView>[0]) {
  const comments = review.comments.filter((c) => c.repo === repo && c.file === f.path);
  const [open, setOpen] = useState((!folded && f.lines.length <= LARGE) || comments.length > 0);
  const [writing, setWriting] = useState<DiffLine | null>(null);
  return (
    <div className="on-machine overflow-hidden rounded-tile bg-machine text-machine-ink shadow-machine" data-testid="file-diff">
      <div className="flex items-center">
      <button className="flex min-w-0 flex-1 items-center gap-2 px-3 py-2 text-left" onClick={() => setOpen(!open)} aria-expanded={open} data-file-head={`${repo}/${f.path}`}>
        <Chevron open={open} className="text-machine-ink-soft" />
        <span className="min-w-0 flex-1 truncate font-mono text-code-small" title={f.path}>{f.from && `${f.from} → `}{f.path}</span>
        {f.status !== "modified" && <span className="text-caption text-machine-ink-soft">{f.status}</span>}
        <Totals machine c={{ additions: f.adds, deletions: f.dels }} />
      </button>
      {f.status !== "deleted" && !f.binary && (
        <Link to={`/sessions/${session}/files?file=${encodeURIComponent(`${repo}/${f.path}`)}&edit=1`} aria-label={`Edit ${f.path}`}
          className="mr-1.5 shrink-0 rounded-control px-2 py-0.5 text-caption text-machine-ink-soft transition-colors duration-150 hover:bg-machine-raised hover:text-machine-ink">Edit</Link>
      )}
      </div>
      {open && (
        <div className="border-t border-machine-line py-1 font-mono text-code-small">
          {f.binary ? <p className="px-3 py-1 text-machine-ink-soft">Binary file</p> : f.lines.length === 0 ? <p className="px-3 py-1 text-machine-ink-soft">No text changes</p> : (
            <table className="w-full table-fixed border-collapse">
              <colgroup><col className="w-10" /><col className="w-10" /><col /></colgroup>
              <tbody>
                {f.lines.map((l, i) =>
                  l.t === "hunk" || l.t === "note" ? (
                    <tr key={i} className="bg-machine-raised text-machine-ink-soft"><td className="px-2 text-right select-none" colSpan={2}>{l.t === "hunk" ? "⋯" : ""}</td><td className="px-2 whitespace-pre-wrap [overflow-wrap:anywhere]">{l.text}</td></tr>
                  ) : (
                    <Fragment key={i}>
                    <tr className={cx("group/line", l.t === "add" && "bg-diff-add-tint text-diff-add", l.t === "del" && "bg-diff-del-tint text-diff-del")}>
                      <td className="relative px-1.5 text-right align-top text-machine-ink-soft tabular-nums select-none">
                        {l.old}
                        <button type="button" aria-label={`Comment on line ${lineOf(l)}`} {...tip("Comment on this line")} onClick={() => setWriting(l)}
                          className="absolute top-0 left-0.5 grid size-4.5 before:absolute before:-inset-0.75 place-items-center rounded-[5px] bg-machine-ink text-machine opacity-0 group-hover/line:opacity-100 focus-visible:opacity-100">
                          <svg className="size-2.5" viewBox="0 0 10 10" fill="none" aria-hidden><path d="M5 1.5v7M1.5 5h7" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" /></svg>
                        </button>
                      </td>
                      <td className="px-1.5 text-right align-top text-machine-ink-soft tabular-nums select-none">{l.new}</td>
                      <td className="relative pr-2 pl-[calc(0.5rem+1ch)] whitespace-pre-wrap [overflow-wrap:anywhere]"><span className="absolute left-2 select-none">{l.t === "add" ? "+" : l.t === "del" ? "-" : " "}</span>{l.text}</td>
                    </tr>
                    {(writing === l || comments.some((c) => isOn(c, l))) && (
                      <tr>
                        <td colSpan={3} className="p-0">
                          <div className="off-machine max-w-md p-2 font-sans text-body">
                            <div className="space-y-2 rounded-code bg-raised px-3 py-2 text-ink">
                              {comments.filter((c) => isOn(c, l)).map((c) => <CommentText key={c.id} c={c} onRemove={() => review.remove(c.id)} />)}
                              {writing === l && <CommentForm line={lineOf(l)} onClose={() => setWriting(null)} onAdd={(text) => review.add({ repo, file: f.path, kind: l.t, line: lineOf(l), code: l.text, text })} />}
                            </div>
                          </div>
                        </td>
                      </tr>
                    )}
                    </Fragment>
                  ),
                )}
              </tbody>
            </table>
          )}
        </div>
      )}
    </div>
  );
}

const prTone = { open: "success", draft: "neutral", merged: "merged", closed: "neutral" } as const;

// The shape tells merged from the rest, so the colour is not the only sign.
export function PRMark({ pr, className }: { pr: PullRequest; className?: string }) {
  const merged = pr.state === "merged";
  const label = `Pull request #${pr.number} ${pr.state}`;
  return (
    <span className={cx("inline-flex shrink-0", merged ? "text-merged-text" : pr.state === "open" ? "text-success-text" : "text-ink-soft")} title={label} aria-label={label} data-testid="pr-mark">
      <svg className={className ?? "size-3"} viewBox="0 0 12 12" fill="none" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
        <circle cx="3" cy="2.5" r="1.3" /><circle cx="3" cy="9.5" r="1.3" />
        {merged ? <><circle cx="9" cy="6.5" r="1.3" /><path d="M3 3.8v4.4M3 3.8C3 5.4 4.4 6.5 6 6.5h1.7" /></>
          : <><circle cx="9" cy="9.5" r="1.3" /><path d="M3 3.8v4.4M9 8.2V5.5a2 2 0 0 0-2-2H5.3m1.2-1.2L5.3 3.5l1.2 1.2" /></>}
      </svg>
    </span>
  );
}

export function PRBadge({ pr }: { pr: PullRequest }) {
  const c = pr.checks;
  return (
    <a href={pr.url} target="_blank" rel="noreferrer" className="inline-flex flex-wrap items-center gap-1.5 rounded-control hover:underline" title={pr.title} data-testid="pull-request">
      <Badge status={pr.state} tone={prTone[pr.state]}>#{pr.number} {pr.state}</Badge>
      {c.failed > 0 ? <Badge status="failed" tone="danger">{c.failed} failing</Badge> : c.pending > 0 ? <Badge status="pending" tone="busy">{c.pending} running</Badge> : c.passed > 0 ? <span className="text-caption text-ink-soft">checks passed</span> : null}
    </a>
  );
}

// What else to do with a pull request. While it is followed, Cot tells the
// session about failed checks.
export function PRMenu({ s, r, pr, panelClass, onShow }: { s: Session; r: RepoChanges; pr: PullRequest; panelClass: string; onShow?: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const copy = useCopy("Link");
  const follow = useMutation({
    mutationFn: async (on: boolean) => {
      await post(`/sessions/${s.id}/follow`, { repo: r.github, number: pr.number, on });
      await qc.invalidateQueries({ queryKey: ["session", s.id] });
    },
    onError: (e) => toast((e as Error).message, "error"),
  });
  const canFollow = !!r.github && !s.moved && (pr.state === "open" || pr.state === "draft");
  const on = follow.isPending ? follow.variables : !!s.follows?.some((f) => f.repo === r.github && f.number === pr.number);
  return (
    <Popover label={`More for pull request #${pr.number}`} panelClass={cx("w-48 p-1.5", panelClass)}
      buttonClass="grid size-6 phone:size-11 place-items-center rounded-code text-ink-soft transition-colors duration-150 hover:bg-fill-hover hover:text-ink"
      button={<svg className="size-4" viewBox="0 0 16 16" fill="currentColor" aria-hidden><circle cx="3.5" cy="8" r="1.2" /><circle cx="8" cy="8" r="1.2" /><circle cx="12.5" cy="8" r="1.2" /></svg>}>
      {(close) => (
        <>
          {onShow && <button type="button" className={menuItemCls} onClick={() => { close(); onShow(); }}>Show the changes</button>}
          <button type="button" className={menuItemCls} onClick={() => { close(); copy(pr.url); }}>Copy link</button>
          {canFollow && (
            <>
              <hr className="mx-2.5 my-1.5 border-line" />
              {/* Stays open, to show the new state. */}
              <button type="button" role="checkbox" aria-checked={on} className={menuItemCls} disabled={follow.isPending} title="Asks the agent to fix failed checks, up to 5 times" onClick={() => follow.mutate(!on)}>
                <CheckBox on={on} />Follow
              </button>
            </>
          )}
        </>
      )}
    </Popover>
  );
}

export type FileView = (p: { f: DiffFile; repo: string; session: string; review: Review; folded: boolean }) => ReactNode;

// A repository's changes. Each layout has its own view of a file.
export function Repo({ s, r, files, folded, review, File }: { s: Session; r: RepoChanges; files: DiffFile[]; folded: boolean; review: Review; File: FileView }) {
  // The agent may have changed the line since.
  const lost = review.comments.filter((c) => c.repo === r.path && !files.some((f) => f.path === c.file && f.lines.some((l) => isOn(c, l))));
  const idle = !r.error && files.length === 0 && !r.uncommitted && !r.ahead;
  const [open, setOpen] = useState<boolean | null>(null);
  const show = open ?? !idle;
  return (
    <section className="space-y-2" data-testid="repo-changes" data-repo={r.path}>
      <button className="flex w-full items-center gap-2 text-left phone:min-h-11" onClick={() => setOpen(!show)} aria-expanded={show}>
        <Chevron open={show} className="text-ink-soft" />
        <span className="truncate text-title">{r.name}</span>
        <span className="min-w-0 flex-1 truncate font-mono text-code-small text-ink-soft" title={r.path}>{r.branch || "detached"}{r.base && !r.on_base && ` → ${r.base}`}</span>
        <span className="shrink-0">{idle ? <span className="text-caption text-ink-soft">No changes</span> : <Totals c={r} />}</span>
      </button>
      {show && (
        <>
          {r.pr && <div className="flex items-center gap-1.5"><PRBadge pr={r.pr} /><PRMenu s={s} r={r} pr={r.pr} panelClass="top-full left-0 mt-1" /></div>}
          {r.error && <ErrorText error={r.error} />}
          {lost.length > 0 && (
            <div className="space-y-2 rounded-tile px-3 py-2 shadow-hairline">
              <p className="text-caption text-ink-soft">These lines have changed since you commented:</p>
              {lost.map((c) => <CommentText key={c.id} c={c} where onRemove={() => review.remove(c.id)} />)}
            </div>
          )}
          {files.map((f) => <File key={`${f.path}:${f.adds}:${f.dels}`} f={f} repo={r.path} session={s.id} review={review} folded={folded} />)}
          {r.truncated && <Caution>The diff is too large to show in full. See the rest in the terminal.</Caution>}
        </>
      )}
    </section>
  );
}

export function ChangesPanel({ s }: { s: Session }) {
  const { q, repos, files, count, scope, setScope, reload, review, send, discard } = useChanges(s);
  const { comments } = review;
  // ] and [ move between the files, from the one with the focus.
  const list = useRef<HTMLDivElement>(null);
  const jump = (by: number) => {
    const heads = [...(list.current?.querySelectorAll<HTMLElement>("[data-file-head]") ?? [])];
    if (!heads.length) return;
    const at = heads.findIndex((h) => h.closest("[data-testid=file-diff]")?.contains(document.activeElement));
    const next = heads[at < 0 ? (by > 0 ? 0 : heads.length - 1) : Math.min(heads.length - 1, Math.max(0, at + by))];
    next.focus();
    next.scrollIntoView({ block: "start" });
  };
  useShortcut("nextFile", () => jump(1));
  useShortcut("prevFile", () => jump(-1));
  return (
    <div className="flex h-full flex-col" data-testid="changes">
      <PanelBar title="Changes">
        {count > 1 && (
          <Popover label={`${count} files`} buttonClass={cx(quietPillCls, "text-ink-soft")} panelClass="top-full left-0 mt-1 max-h-[min(30rem,60vh)] w-96 max-w-[calc(100vw-3rem)] overflow-y-auto p-1.5"
            button={<>{count} files<Chevron open={false} className="rotate-90" /></>}>
            {(close) => repos.map((r, i) => files[i].length > 0 && (
              <Fragment key={r.path}>
                {repos.length > 1 && <p className="px-2.5 pt-2 pb-1 text-caption font-medium text-ink-soft">{r.name}</p>}
                {files[i].map((f) => (
                  <button key={f.path} type="button" title={f.path} className={menuItemCls} onClick={() => { close(); showFile(list.current, r.path, f.path); }}>
                    {/* The end of the path names the file. */}
                    <span className="min-w-0 flex-1 truncate text-left font-mono text-code-small [direction:rtl]"><bdi>{f.path}</bdi></span>
                    <Totals c={{ additions: f.adds, deletions: f.dels }} />
                  </button>
                ))}
              </Fragment>
            ))}
          </Popover>
        )}
        <div className="ml-auto flex shrink-0 items-center gap-1">
          <select aria-label="Compare" className={pillSelectCls} value={scope} onChange={(e) => setScope(e.target.value)}>
            <option value="all">All changes</option>
            <option value="uncommitted">Uncommitted</option>
          </select>
          <IconButton label="Refresh changes" disabled={q.isFetching} onClick={reload}>
            {q.isFetching ? <Spinner className="size-3.5" /> : (
              <svg className="size-3.5" viewBox="0 0 14 14" fill="none" aria-hidden><path d="M11.8 7A4.8 4.8 0 1 1 10.2 3.4L11.8 5M11.8 2v3h-3" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" /></svg>
            )}
          </IconButton>
        </div>
      </PanelBar>
      <div ref={list} className="min-h-0 flex-1 space-y-6 overflow-y-auto px-4 pt-1 pb-4">
        {q.isLoading && <p className="flex items-center gap-2 text-ink-soft"><Spinner /> {s.workspace_status === "running" ? "Looking for changes…" : "Opening the environment…"}</p>}
        <LoadError what="The changes" error={q.error} retry={q.refetch} />
        {q.data && repos.length === 0 && <p className="py-2 text-ink-soft">This session has no Git repositories.</p>}
        {repos.map((r, i) => <Repo key={r.path} s={s} r={r} files={files[i]} folded={count > FOLDED} review={review} File={FileDiff} />)}
      </div>
      {comments.length > 0 && (
        <div className="flex flex-wrap items-center gap-2 border-t border-line px-4 py-2.5" data-testid="review">
          <span className="flex-1 text-ink-soft">{comments.length} comment{comments.length > 1 ? "s" : ""}</span>
          <Button size="sm" variant="ghost" disabled={send.isPending} onClick={discard}>Discard</Button>
          <Button size="sm" variant="primary" busy={send.isPending} disabled={s.status === "starting"} onClick={() => send.mutate()}>Send to the agent</Button>
        </div>
      )}
    </div>
  );
}
