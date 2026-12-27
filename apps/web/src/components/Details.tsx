import type { Ref } from "react";
import { Link } from "react-router";
import type { Session } from "../lib/api";
import { tip } from "../lib/keys";
import { environmentLink } from "../pages/Environments";
import { Totals } from "./Changes";
import { BoxIcon, BranchIcon, DiffIcon, RepoIcon, rowCls } from "./rows";
import { cx, useToast } from "./ui";

export function useCopyBranch() {
  const toast = useToast();
  return (branch: string) => navigator.clipboard?.writeText(branch).then(() => toast("Branch name copied"), () => toast("Could not copy the branch name", "error"));
}

// A card beside the chat: where the agent works, what became of its work, and
// what it used. The thread knows the usage and fills usageRef with it.
export function Details({ s, usageRef }: { s: Session; usageRef: Ref<HTMLDivElement> }) {
  const copy = useCopyBranch();
  const branch = s.changes?.branch;
  const git = !!branch || !!s.changes?.repo_count || !!s.changes?.files;
  return (
    <aside aria-label="Details" className="h-fit max-h-full glass" data-testid="details">
      <div className="p-1.5" data-testid="where">
        {s.environment ? <Link to={environmentLink(s.environment)} className={rowCls} {...tip("Environment settings")}><BoxIcon /><span className="truncate">{s.environment}</span></Link>
          : <div className={cx(rowCls, "text-ink-soft")}><BoxIcon />Environment deleted</div>}
        {s.repos?.map((r) => <div key={r} className={rowCls} title={r}><RepoIcon /><span className="truncate">{r}</span></div>)}
      </div>
      {git && (
        <div className="border-t border-line p-1.5">
          {branch && (
            <button type="button" className={rowCls} {...tip("Copy the branch name")} onClick={() => copy(branch)}>
              <BranchIcon /><span className="truncate">{branch}</span>
            </button>
          )}
          <Link to={`/sessions/${s.id}/changes`} className={rowCls} aria-label="Show the changes" {...tip("Open Changes", "changes")}>
            <DiffIcon /><span className="flex-1">Changes</span>
            {s.changes?.files ? <Totals c={s.changes} /> : <span className="text-caption text-ink-soft">None</span>}
          </Link>
        </div>
      )}
      <div ref={usageRef} className="border-t border-line p-1.5 empty:hidden" />
    </aside>
  );
}
