import { useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Link, useNavigate } from "react-router";
import { CommentText, FOLDED, LARGE, Repo, showFile, Totals, type FileView } from "../components/Changes";
import { Button, Chevron, cx, LoadError, quietPillCls, Spinner, textareaCls } from "../components/ui";
import type { Session } from "../lib/api";
import { useChanges } from "../lib/changes";
import { isOn, lineOf } from "../lib/comments";
import type { DiffLine } from "../lib/patch";
import { baseName } from "../lib/sessions";
import { Back, Bar, below, iconCls, MoreIcon } from "./Bar";
import { Row, SelectRow, Sheet } from "./Sheet";

export function ChangesScreen({ s }: { s: Session }) {
  const home = `/sessions/${s.id}`;
  const nav = useNavigate();
  const { q, repos, files, count, scope, setScope, reload, review, send, discard } = useChanges(s, () => nav(home, { replace: true }));
  const [more, setMore] = useState(false);
  const [names, setNames] = useState(false);
  const list = useRef<HTMLDivElement>(null);
  const n = review.comments.length;
  return (
    <div className="flex h-full flex-col" data-testid="changes">
      <Bar>
        <Back to={home} />
        <div className="min-w-0 flex-1">
          <h1 className="truncate text-title">Changes</h1>
          <p className="truncate text-caption text-ink-soft">{scope === "all" ? s.title || "New session" : "Uncommitted only"}</p>
        </div>
        {q.isFetching && <Spinner className="size-4 shrink-0 text-ink-soft" />}
        <button type="button" aria-label="More" aria-haspopup="dialog" className={iconCls} onClick={() => setMore(true)}><MoreIcon /></button>
      </Bar>
      <div ref={list} className="min-h-0 flex-1 space-y-4 overflow-y-auto px-3 pt-1 pb-6">
        {q.isLoading && <p className="flex items-center gap-2 py-3 text-ink-soft"><Spinner /> {s.workspace_status === "running" ? "Looking for changes…" : "Opening the environment…"}</p>}
        <LoadError what="The changes" error={q.error} retry={q.refetch} className="mt-2" />
        {count > 1 && <button type="button" aria-haspopup="dialog" className={cx(quietPillCls, "-mx-1 text-ink-soft")} onClick={() => setNames(true)}>{count} files<Chevron open={false} className="rotate-90" /></button>}
        {q.data && repos.length === 0 && <p className="py-3 text-ink-soft">This session has no Git repositories.</p>}
        {repos.map((r, i) => <Repo key={r.path} s={s} r={r} files={files[i]} folded={count > FOLDED} review={review} File={FileDiff} />)}
      </div>
      {n > 0 && (
        <div className="flex shrink-0 items-center gap-2 border-t border-line px-3 py-2" data-testid="review">
          <span className="flex-1 truncate text-ink-soft">{n} comment{n > 1 ? "s" : ""}</span>
          <Button variant="ghost" disabled={send.isPending} onClick={discard}>Discard</Button>
          <Button variant="primary" busy={send.isPending} disabled={s.status === "starting"} onClick={() => send.mutate()}>Send to the agent</Button>
        </div>
      )}
      {names && (
        <Sheet title={`${count} files`} heading onClose={() => setNames(false)}>
          {repos.map((r, i) => files[i].length > 0 && (
            <div key={r.path}>
              {repos.length > 1 && <p className="px-3 pt-2 text-caption font-medium text-ink-soft">{r.name}</p>}
              {files[i].map((f) => <Row key={f.path} label={baseName(f.path)} note={<Totals c={{ additions: f.adds, deletions: f.dels }} />}
                onClick={() => { flushSync(() => setNames(false)); showFile(list.current, r.path, f.path); }} />)}
            </div>
          ))}
        </Sheet>
      )}
      {more && (
        <Sheet title="Changes" onClose={() => setMore(false)}>
          <SelectRow label="Show" value={scope} options={[{ value: "all", name: "All changes" }, { value: "uncommitted", name: "Uncommitted" }]} onChange={(v) => { setScope(v); setMore(false); }} />
          <Row label="Refresh" disabled={q.isFetching} onClick={() => { reload(); setMore(false); }} />
        </Sheet>
      )}
    </div>
  );
}

// Long lines wrap, so that nothing scrolls sideways. One column of numbers:
// the new ones, and the old ones of removed lines. A tap on a line comments
// on it. The name stays in view while its lines scroll by.
function FileDiff({ f, repo, session, review, folded }: Parameters<FileView>[0]) {
  const comments = review.comments.filter((c) => c.repo === repo && c.file === f.path);
  const [open, setOpen] = useState((!folded && f.lines.length <= LARGE) || comments.length > 0);
  const [writing, setWriting] = useState<DiffLine | null>(null);
  const name = baseName(f.path);
  const dir = f.path.slice(0, -name.length - 1);
  return (
    <div className="on-machine -mx-3 bg-machine text-machine-ink" data-testid="file-diff">
      <div className="sticky -top-1 z-10 flex items-center border-y border-machine-line bg-machine">
        <button type="button" className="flex min-h-12 min-w-0 flex-1 items-center gap-2 py-1 pr-2 pl-3 text-left" aria-expanded={open} data-file-head={`${repo}/${f.path}`} onClick={() => setOpen(!open)}>
          <Chevron open={open} className="text-machine-ink-soft" />
          <span className="min-w-0 flex-1">
            <span className="block truncate font-mono text-code-small">{name}</span>
            {(dir || f.from) && <span className="block truncate text-caption text-machine-ink-soft">{f.from ? `from ${f.from}` : dir}</span>}
          </span>
          {f.status !== "modified" && <span className="text-caption text-machine-ink-soft">{f.status}</span>}
          <Totals machine c={{ additions: f.adds, deletions: f.dels }} />
        </button>
        {f.status !== "deleted" && !f.binary && (
          <Link to={`/sessions/${session}/files?file=${encodeURIComponent(`${repo}/${f.path}`)}&edit=1`} {...below(`/sessions/${session}/changes`)} aria-label={`Edit ${f.path}`}
            className="grid h-12 w-14 shrink-0 place-items-center text-caption text-machine-ink-soft active:bg-machine-raised">Edit</Link>
        )}
      </div>
      {open && (f.binary || !f.lines.length ? <p className="px-3 py-2 text-caption text-machine-ink-soft">{f.binary ? "Binary file" : "No text changes"}</p> : (
        <div className="font-mono text-code-small">
          {f.lines.map((l, i) => {
            if (l.t === "hunk" || l.t === "note") return <p key={i} className="truncate bg-machine-raised px-3 py-1 text-machine-ink-soft">{l.t === "hunk" ? "⋯ " : ""}{l.text}</p>;
            const mine = comments.filter((c) => isOn(c, l));
            return (
              <div key={i}>
                <button type="button" onClick={() => setWriting(l)} data-line={lineOf(l)}
                  className={cx("flex w-full text-left active:bg-machine-raised", l.t === "add" && "bg-diff-add-tint text-diff-add", l.t === "del" && "bg-diff-del-tint text-diff-del")}>
                  <span className="w-10 shrink-0 py-0.5 pr-2 text-right text-machine-ink-soft tabular-nums select-none" aria-hidden>{lineOf(l)}</span>
                  <span className="w-3.5 shrink-0 py-0.5 select-none">{l.t === "add" ? "+" : l.t === "del" ? "-" : " "}</span>
                  <span className="min-w-0 flex-1 py-0.5 pr-3 whitespace-pre-wrap [overflow-wrap:anywhere] [tab-size:2]">{l.text || " "}</span>
                </button>
                {mine.length > 0 && (
                  <div className="off-machine px-3 py-2 font-sans text-body">
                    <div className="space-y-2 rounded-code bg-raised py-2 pr-1 pl-3 text-ink">{mine.map((c) => <CommentText key={c.id} c={c} onRemove={() => review.remove(c.id)} />)}</div>
                  </div>
                )}
              </div>
            );
          })}
        </div>
      ))}
      {writing && <CommentSheet l={writing} name={name} onClose={() => setWriting(null)} onAdd={(text) => review.add({ repo, file: f.path, kind: writing.t, line: lineOf(writing), code: writing.text, text })} />}
    </div>
  );
}

function CommentSheet({ l, name, onAdd, onClose }: { l: DiffLine; name: string; onAdd: (text: string) => void; onClose: () => void }) {
  const [text, setText] = useState("");
  return (
    <Sheet title={`Comment on line ${lineOf(l)}`} onClose={onClose}>
      <form className="off-machine space-y-3 px-2 pt-1 font-sans text-body text-ink" onSubmit={(e) => { e.preventDefault(); if (text.trim()) { onAdd(text.trim()); onClose(); } }}>
        <div>
          <p className="text-caption text-ink-soft">{name}, line {lineOf(l)}</p>
          <p className={cx("line-clamp-2 font-mono text-code-small [overflow-wrap:anywhere]", l.t === "add" && "text-success-text", l.t === "del" && "text-danger-text")}>{l.text.trim() || "(empty line)"}</p>
        </div>
        <textarea data-autofocus aria-label="Comment" rows={3} className={textareaCls} placeholder="What should change here?" value={text} onChange={(e) => setText(e.target.value)} />
        <Button type="submit" variant="primary" className="w-full" disabled={!text.trim()}>Add comment</Button>
      </form>
    </Sheet>
  );
}
