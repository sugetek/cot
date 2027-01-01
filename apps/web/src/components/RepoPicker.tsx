import { useQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import type { GitHubRepo, RepoPick } from "../lib/api";
import { useShared } from "../lib/cloud";
import { SharedLink } from "./SharedLink";
import { Button, CloseIcon, cx, floatCls, IconButton, inputCls, Spinner } from "./ui";
import { settingsLink } from "../pages/Settings";

const ghName = (url?: string) => url?.match(/github\.com[/:]([^/]+\/[^/]+?)(?:\.git)?\/?$/)?.[1];
export const pickKey = (p: RepoPick) => (p.repo ? `repo:${(ghName(p.repo) ?? p.repo).toLowerCase()}` : `path:${p.path}`);
const label = (p: RepoPick) => (p.repo ? ghName(p.repo) ?? p.repo.replace(/^https:\/\//, "").replace(/\.git$/, "") : p.path!.replace("/home/dev/", "~/"));

export function RepoChip({ pick, first, many, onChange, onRemove }: { pick: RepoPick; first: boolean; many: boolean; onChange: (p: RepoPick) => void; onRemove: () => void }) {
  const gh = pick.repo && (ghName(pick.repo) ?? (pick.repo.includes("://") ? undefined : pick.repo));
  const [editing, setEditing] = useState(false);
  const at = useShared();
  const branches = useQuery({
    queryKey: at.key("branches", gh), enabled: editing && !!gh, staleTime: 60_000, retry: false,
    queryFn: () => at.get<string[]>(`/github/branches?repo=${encodeURIComponent(gh!)}`),
  });
  const listId = `branches-${pickKey(pick)}`;
  return (
    <span className="inline-flex h-7 phone:h-11 max-w-full items-center gap-1 rounded-control pr-0.5 pl-3 shadow-hairline" data-testid="picked-repo">
      <span className="truncate text-label" title={first && many ? "The agent starts in this repository" : undefined}>{label(pick)}</span>
      {editing ? (
        <>
          <input
            aria-label={`Base branch of ${label(pick)}`} autoFocus list={listId} defaultValue={pick.branch ?? ""} placeholder="default branch"
            className="w-36 rounded-code bg-raised px-2 font-mono text-code-small shadow-hairline"
            onBlur={(e) => { onChange({ ...pick, branch: e.target.value.trim() || undefined }); setEditing(false); }}
            onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); e.currentTarget.blur(); } }}
          />
          <datalist id={listId}>{branches.data?.map((b) => <option key={b} value={b} />)}</datalist>
        </>
      ) : (
        <button type="button" className="truncate rounded-control px-1.5 font-mono text-code-small text-ink-soft hover:bg-fill hover:text-ink" title="Start from another branch" onClick={() => setEditing(true)}>
          {pick.branch ?? "default branch"} ▾
        </button>
      )}
      <IconButton label={`Remove ${label(pick)}`} className="size-6" onClick={onRemove}><CloseIcon /></IconButton>
    </span>
  );
}

// The list to pick from: the user's repositories on GitHub, or any https URL.
export function RepoList({ value, onChange, github, listClass }: { value: RepoPick[]; onChange: (v: RepoPick[]) => void; github: boolean; listClass?: string }) {
  const [q, setQ] = useState("");
  const at = useShared();
  const repos = useQuery({ queryKey: at.key("github-repos"), queryFn: () => at.get<GitHubRepo[]>("/github/repos"), enabled: github, staleTime: 60_000, retry: false });
  const picked = new Set(value.map(pickKey));
  const toggle = (p: RepoPick) => onChange(picked.has(pickKey(p)) ? value.filter((v) => pickKey(v) !== pickKey(p)) : [...value, p]);
  const needle = q.trim().toLowerCase();
  const hubRows = (repos.data ?? []).map((r) => ({ pick: { repo: r.full_name } as RepoPick, note: "" }));
  const match = (r: { pick: RepoPick; note: string }) => !needle || label(r.pick).toLowerCase().includes(needle) || r.note.toLowerCase().includes(needle);
  const typed = q.trim();
  const url = /^https:\/\/[^\s@]+\/[^\s@]+$/.test(typed) || /^[A-Za-z0-9][A-Za-z0-9-]*\/[A-Za-z0-9._-]+$/.test(typed) ? ({ repo: typed } as RepoPick) : null;
  const known = hubRows.some((r) => url && pickKey(r.pick) === pickKey(url));

  const row = (r: { pick: RepoPick; note: string }) => (
    <label key={pickKey(r.pick)} className="flex cursor-pointer items-center gap-2.5 rounded-code px-2.5 py-1.5 hover:bg-fill phone:min-h-11">
      <input type="checkbox" checked={picked.has(pickKey(r.pick))} onChange={() => toggle(r.pick)} />
      <span className="min-w-0 flex-1 truncate">{label(r.pick)}</span>
      {r.note && <span className="shrink-0 text-caption text-ink-soft">{r.note}</span>}
    </label>
  );
  const head = (t: string) => <div className="px-2.5 pt-2.5 pb-1 text-caption font-medium text-ink-soft">{t}</div>;

  return (
    <>
      <input
        aria-label="Search repositories" autoFocus className={inputCls} placeholder="Search, or paste an https URL" value={q} onChange={(e) => setQ(e.target.value)}
        onKeyDown={(e) => {
          if (e.key !== "Enter") return;
          e.preventDefault();
          const hit = hubRows.filter(match);
          const p = url && !known ? url : hit.length === 1 ? hit[0].pick : null;
          if (p) { if (!picked.has(pickKey(p))) toggle(p); setQ(""); }
        }}
      />
      <div className={cx("mt-1 overflow-y-auto", listClass ?? "max-h-[min(18rem,40vh)]")}>
        {url && !known && row({ pick: url, note: "clone" })}
        {github ? (
          <>
            {head("GitHub")}
            {repos.isLoading && <p className="flex items-center gap-2 px-2.5 py-2 text-ink-soft"><Spinner className="size-3" /> Loading your repositories…</p>}
            {repos.error && <p className="px-2.5 py-2 text-danger-text">{repos.error.message}</p>}
            {hubRows.filter(match).slice(0, 100).map(row)}
            {repos.data && !hubRows.some(match) && <p className="px-2.5 py-2 text-ink-soft">No match.</p>}
          </>
        ) : (
          <p className="px-2.5 py-2 text-ink-soft">
            <SharedLink className="link" to={settingsLink("credentials")}>Connect GitHub</SharedLink> to pick from your repositories.
          </p>
        )}
      </div>
    </>
  );
}

// Picks the repositories to work on: the user's on GitHub, or any https URL.
// inRow: on a phone the list opens at the start of the row the picker sits in
// (which must be positioned), so it stays on screen.
export function RepoPicker({ value, onChange, github, inRow }: { value: RepoPick[]; onChange: (v: RepoPick[]) => void; github: boolean; inRow?: boolean }) {
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const out = (e: MouseEvent) => !box.current?.contains(e.target as Node) && setOpen(false);
    document.addEventListener("mousedown", out);
    return () => document.removeEventListener("mousedown", out);
  }, [open]);

  const remove = (p: RepoPick) => onChange(value.filter((v) => v !== p));

  return (
    <div ref={box} className={inRow ? "sm:relative" : "relative"} onKeyDown={(e) => e.key === "Escape" && setOpen(false)}>
      <div className="flex flex-wrap items-center gap-2">
        {value.map((p, i) => (
          <RepoChip key={pickKey(p)} pick={p} first={i === 0} many={value.length > 1} onRemove={() => remove(p)} onChange={(n) => onChange(value.map((v) => (v === p ? n : v)))} />
        ))}
        <Button type="button" size="sm" aria-expanded={open} onClick={() => setOpen(!open)}>{value.length ? "+ Add" : "+ Add repositories"}</Button>
      </div>
      {open && (
        <div role="dialog" aria-label="Repositories" className={cx(floatCls, "absolute top-full left-0 z-30 mt-1.5 w-64 max-w-[calc(100vw-2rem)] p-2")}>
          <RepoList value={value} onChange={onChange} github={github} />
        </div>
      )}
    </div>
  );
}
