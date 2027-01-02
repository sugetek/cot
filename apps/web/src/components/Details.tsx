import type { Ref } from "react";
import { Link, useNavigate } from "react-router";
import type { PullRequest, RepoChanges, Session } from "../lib/api";
import { tip } from "../lib/keys";
import { useShared } from "../lib/cloud";
import { environmentLink } from "../pages/Environments";
import { FollowSwitch, PRMark, Totals } from "./Changes";
import { BoxIcon, BranchIcon, CloudIcon, DiffIcon, ForkIcon, LaptopIcon, RepoIcon, rowCls } from "./rows";
import { SharedLink } from "./SharedLink";
import { cx, menuItemCls, Popover, useToast } from "./ui";

function useCopy(what: string) {
  const toast = useToast();
  return (text: string) => navigator.clipboard?.writeText(text).then(() => toast(`${what} copied`), () => toast(`Could not copy the ${what.toLowerCase()}`, "error"));
}

export const useCopyBranch = () => useCopy("Branch name");

const baseName = (name: string) => name.slice(name.lastIndexOf("/") + 1);

function Checks({ pr }: { pr: PullRequest }) {
  const { failed, pending, passed } = pr.checks;
  if (pr.state === "merged" || pr.state === "closed") return null;
  if (failed) return <span className="shrink-0 text-danger-text">{failed} failing</span>;
  if (pending) return <span className="shrink-0">{pending} running</span>;
  return passed ? <span role="img" aria-label="Checks passed" title="Checks passed" className="mr-2 size-1.5 shrink-0 rounded-full bg-live" /> : null;
}

// A pull request: opens on GitHub, except for its diff size, which opens the
// changes. Links cannot nest, so the title's link is stretched over the row.
function PRRow({ s, r, pr }: { s: Session; r: RepoChanges; pr: PullRequest }) {
  const session = s.id;
  const nav = useNavigate();
  const copy = useCopy("Link");
  return (
    <div className="relative" data-testid="pr-row">
      <div className="flex gap-2.5 rounded-control px-2 py-1.5 transition-colors duration-150 hover:bg-fill">
        <span className="mt-0.5 flex shrink-0"><PRMark pr={pr} className="size-4" /></span>
        <span className="min-w-0 flex-1">
          <a href={pr.url} target="_blank" rel="noreferrer" title={pr.title} className="block after:absolute after:inset-0 after:rounded-control">
            <span className="block truncate pr-7 text-body">{pr.title}</span>
          </a>
          <span className="flex items-center gap-1.5 text-caption text-ink-soft">
            <span className="truncate">{baseName(r.name)}</span>
            <span className="shrink-0">#{pr.number}</span>
            {r.files > 0 && (
              <Link to={`/sessions/${session}/changes`} aria-label={`Show the changes of pull request #${pr.number}`} {...tip("Open Changes", "changes")}
                className="relative shrink-0 rounded-code underline-offset-2 hover:underline"><Totals c={r} /></Link>
            )}
            <span className="ml-auto" />
            <Checks pr={pr} />
          </span>
          <FollowSwitch s={s} r={r} className="relative mt-1" />
        </span>
      </div>
      <div className="absolute top-1 right-1">
        <Popover label={`More for pull request #${pr.number}`} panelClass="top-full right-0 mt-1 w-44 p-1.5"
          buttonClass="grid size-6 place-items-center rounded-code text-ink-soft transition-colors duration-150 hover:bg-fill-hover hover:text-ink"
          button={<svg className="size-4" viewBox="0 0 16 16" fill="currentColor" aria-hidden><circle cx="3.5" cy="8" r="1.2" /><circle cx="8" cy="8" r="1.2" /><circle cx="12.5" cy="8" r="1.2" /></svg>}>
          {(close) => (
            <>
              <button type="button" className={menuItemCls} onClick={() => { close(); nav(`/sessions/${session}/changes`); }}>Show the changes</button>
              <button type="button" className={menuItemCls} onClick={() => { close(); copy(pr.url); }}>Copy link</button>
            </>
          )}
        </Popover>
      </div>
    </div>
  );
}

// The session that this one was forked from, and its forks, as far as they
// still exist.
export type Related = { origin?: Session; forks: Session[] };

function ForkRow({ s, label }: { s: Session; label: string }) {
  const title = s.title || "New session";
  return (
    <Link to={`/sessions/${s.id}`} className={rowCls} title={`${label}: ${title}`}>
      <ForkIcon /><span className="shrink-0 text-ink-soft">{label}</span><span className="truncate">{title}</span>
    </Link>
  );
}

// A card beside the chat: where the agent works, what it used, and what
// became of its work. The thread knows the usage and fills usageRef with it.
export function Details({ s, related, usageRef, onContinue, onArrive }: { s: Session; related: Related; usageRef: Ref<HTMLDivElement>; onContinue?: () => void; onArrive?: () => void }) {
  const { cloud } = useShared();
  const copy = useCopyBranch();
  const branch = s.changes?.branch;
  const changes = `/sessions/${s.id}/changes`;
  const git = !!s.changes?.repo_count || !!s.changes?.files;
  const repos = s.changes?.git ?? [];
  const prs = repos.filter((r) => r.pr);
  return (
    <aside aria-label="Details" className="h-fit max-h-full rounded-box bg-raised shadow-hairline" data-testid="details">
      <div className="p-1.5" data-testid="where">
        {s.folder ? <div className={rowCls} title={s.folder}><RepoIcon /><span className="truncate">{baseName(s.folder)}</span><span className="ml-auto shrink-0 text-caption text-ink-soft">This computer</span></div>
          : s.environment ? <SharedLink to={environmentLink(s.environment)} className={rowCls} {...tip("Environment settings")}><BoxIcon /><span className="truncate">{s.environment} <span className="text-ink-soft">environment</span></span>{cloud && <span className="ml-auto shrink-0 text-caption text-ink-soft">Cloud</span>}</SharedLink>
          : <div className={cx(rowCls, "text-ink-soft")}><BoxIcon />Environment deleted</div>}
        {(!s.folder || (s.repos?.length ?? 0) > 1) && s.repos?.map((r) => <div key={r} className={rowCls} title={r}><RepoIcon /><span className="truncate">{r}</span></div>)}
        {branch && (
          <button type="button" className={rowCls} {...tip("Copy the branch name")} onClick={() => copy(branch)}>
            <BranchIcon /><span className="truncate">{branch}</span>
          </button>
        )}
      </div>
      {(related.origin || related.forks.length > 0) && (
        <div className="border-t border-line p-1.5" data-testid="forks">
          {related.origin && <ForkRow s={related.origin} label="Forked from" />}
          {related.forks.map((f) => <ForkRow key={f.id} s={f} label="Fork" />)}
        </div>
      )}
      {onContinue && (
        <div className="border-t border-line p-1.5">
          <button type="button" className={rowCls} onClick={onContinue}><CloudIcon />Continue in the cloud…</button>
        </div>
      )}
      {onArrive && (
        <div className="border-t border-line p-1.5">
          <button type="button" className={rowCls} onClick={onArrive}><LaptopIcon />Move to this computer…</button>
        </div>
      )}
      <div ref={usageRef} className="border-t border-line p-1.5 empty:hidden" />
      {git && (
        <div className="border-t border-line p-1.5">
          {prs.length > 0 ? (
            <>
              <h2 className="px-2 pt-1 pb-0.5 text-caption font-medium text-ink-soft">Changes</h2>
              {prs.map((r) => <PRRow key={r.path} s={s} r={r} pr={r.pr!} />)}
              {repos.filter((r) => !r.pr && r.files > 0).map((r) => (
                <Link key={r.path} to={changes} className={rowCls} {...tip("Open Changes", "changes")}>
                  <DiffIcon /><span className="min-w-0 flex-1 truncate">{baseName(r.name)}</span><Totals c={r} />
                </Link>
              ))}
            </>
          ) : (
            <Link to={changes} className={rowCls} aria-label="Show the changes" {...tip("Open Changes", "changes")}>
              <DiffIcon /><span className="flex-1">Changes</span>
              {s.changes?.files ? <Totals c={s.changes} /> : <span className="text-caption text-ink-soft">None</span>}
            </Link>
          )}
        </div>
      )}
    </aside>
  );
}
