import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import type { RepoPick } from "../lib/api";
import { useShared } from "../lib/cloud";
import { fullName, onGitHub, pickKey, recentRepos, repoSummary, shortName, useGitHubRepos } from "../lib/repos";
import { BranchButton, BranchList, WithBranches } from "./BranchList";
import { SharedLink } from "./SharedLink";
import { Chevron, cx, inputCls, placeCls, Popover, Spinner } from "./ui";
import { RepoIcon } from "./rows";
import { settingsLink } from "../pages/Settings";

const RECENT = 5; // shown

// The list to pick from: what is picked, what was used last, then the user's
// repositories on GitHub, or any https URL. Each picked one has its branch.
export function RepoList({ value, onChange, github, listClass }: { value: RepoPick[]; onChange: (v: RepoPick[]) => void; github: boolean; listClass?: string }) {
  const [q, setQ] = useState("");
  // Picks keep their place while the list is open, so that no row moves away
  // under the pointer.
  const [first] = useState(value);
  const [last] = useState(recentRepos);
  const [branchOf, setBranchOf] = useState<{ pick: RepoPick; row: HTMLElement }>();
  const repos = useGitHubRepos(github);
  const standard = new Map(repos.data?.map((r) => [pickKey({ repo: r.full_name }), r.default_branch]));
  const picked = new Map(value.map((p) => [pickKey(p), p]));
  const toggle = (p: RepoPick) => onChange(picked.has(pickKey(p)) ? value.filter((v) => pickKey(v) !== pickKey(p)) : [...value, p]);

  const seen = new Set<string>();
  const rest = (list: RepoPick[]) => list.filter((p) => !seen.has(pickKey(p)) && seen.add(pickKey(p)));
  const top = rest(first);
  const recent = rest(last).slice(0, RECENT);
  seen.clear();
  rest([...top, ...recent]);
  const hub = rest((repos.data ?? []).map((r) => ({ repo: r.full_name })));
  const typed = rest(value); // as a URL, just now
  const all = [...top, ...typed, ...recent, ...hub];

  const names = new Map<string, number>();
  for (const p of all) names.set(shortName(p).toLowerCase(), (names.get(shortName(p).toLowerCase()) ?? 0) + 1);
  const name = (p: RepoPick) => (names.get(shortName(p).toLowerCase())! > 1 ? fullName(p) : shortName(p));

  const needle = q.trim().toLowerCase();
  const match = (p: RepoPick) => !needle || fullName(p).toLowerCase().includes(needle);
  const text = q.trim();
  const url = /^https:\/\/[^\s@]+\/[^\s@]+$/.test(text) || /^[A-Za-z0-9][A-Za-z0-9-]*\/[A-Za-z0-9._-]+$/.test(text) ? ({ repo: text } as RepoPick) : null;
  const known = all.some((p) => url && pickKey(p) === pickKey(url));

  const row = (p: RepoPick, label = name(p)) => {
    const now = picked.get(pickKey(p));
    return (
      <div key={pickKey(p)} className="flex items-center rounded-code pr-1 hover:bg-fill" data-testid={now && "picked-repo"}>
        <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-2.5 px-2.5 py-1.5 phone:min-h-11" title={fullName(p)}>
          <input type="checkbox" aria-label={fullName(p)} checked={!!now} onChange={() => toggle(p)} />
          <span className="min-w-0 flex-1 truncate">{label}</span>
        </label>
        {now?.repo && <BranchButton name={fullName(p)} branch={now.branch ?? standard.get(pickKey(p)) ?? "default branch"} open={!!branchOf && pickKey(branchOf.pick) === pickKey(p)}
          onOpen={(row) => setBranchOf(branchOf?.row === row ? undefined : { pick: now, row })} />}
      </div>
    );
  };
  const part = (title: string, list: RepoPick[]) => {
    const hits = list.filter(match);
    return hits.length > 0 && <div role="group" aria-label={title}><Head>{title}</Head>{hits.slice(0, 100).map((p) => row(p))}</div>;
  };

  return (
    <WithBranches open={branchOf?.row} branches={branchOf && (
      <RepoBranches key={pickKey(branchOf.pick)} pick={picked.get(pickKey(branchOf.pick)) ?? branchOf.pick} standard={standard.get(pickKey(branchOf.pick))}
        onPick={(branch) => onChange(value.map((v) => (pickKey(v) === pickKey(branchOf.pick) ? { ...v, branch } : v)))}
        onClose={() => { const { row } = branchOf; setBranchOf(undefined); setTimeout(() => row.focus()); }} />
    )}>
      <input
        aria-label="Search repositories" data-autofocus className={inputCls} placeholder="Search, or paste an https URL" value={q} onChange={(e) => { setQ(e.target.value); setBranchOf(undefined); }}
        onKeyDown={(e) => {
          if (e.key !== "Enter") return;
          e.preventDefault();
          const hit = all.filter(match);
          const p = url && !known ? url : hit.length === 1 ? hit[0] : null;
          if (p) { if (!picked.has(pickKey(p))) toggle(p); setQ(""); }
        }}
      />
      <div className={cx("mt-1 overflow-y-auto", listClass ?? "max-h-[min(24rem,45vh)]")} onScroll={() => setBranchOf(undefined)}>
        {url && !known && row(url, `Clone ${fullName(url)}`)}
        {part("Selected", [...top, ...typed])}
        {part("Recent", recent)}
        {github ? (
          <>
            {part("GitHub", hub)}
            {repos.isLoading && <p className="flex items-center gap-2 px-2.5 py-2 text-ink-soft"><Spinner className="size-3" /> Loading your repositories…</p>}
            {repos.error && <p className="px-2.5 py-2 text-danger-text">{repos.error.message}</p>}
            {repos.data && !all.some(match) && !url && <p className="px-2.5 py-2 text-ink-soft">{needle ? "No match." : "No repositories."}</p>}
          </>
        ) : (
          <p className="px-2.5 py-2 text-ink-soft">
            <SharedLink className="link" to={settingsLink("credentials")}>Connect GitHub</SharedLink> to pick from your repositories.
          </p>
        )}
      </div>
    </WithBranches>
  );
}

export const Head = ({ children }: { children: string }) => <div className="px-2.5 pt-2 pb-0.5 text-caption text-ink-soft">{children}</div>;

function RepoBranches({ pick, standard, onPick, onClose }: { pick: RepoPick; standard?: string; onPick: (b?: string) => void; onClose: () => void }) {
  const at = useShared();
  const gh = onGitHub(pick);
  const q = useQuery({
    queryKey: at.key("branches", gh), enabled: !!gh, staleTime: 60_000, retry: false,
    queryFn: () => at.get<string[]>(`/github/branches?repo=${encodeURIComponent(gh!)}`),
  });
  const usual = standard ?? "default branch";
  return <BranchList name={fullName(pick)} value={pick.branch ?? usual} standard={usual} branches={q.data ?? []} loading={q.isLoading} error={q.error} other
    onPick={(b) => onPick(b === usual ? undefined : b)} onClose={onClose} />;
}

// One button for all picked repositories. inForm: it looks like a form's
// other fields.
export function RepoPicker({ value, onChange, github, inForm }: { value: RepoPick[]; onChange: (v: RepoPick[]) => void; github: boolean; inForm?: boolean }) {
  useGitHubRepos(github); // ready before the menu opens
  const text = repoSummary(value);
  return (
    <Popover label={text ? `Repositories: ${value.map(fullName).join(", ")}` : "Repositories"} tip={value.length > 1 ? value.map(fullName).join(", ") : undefined}
      buttonClass={placeCls(inForm)} panelClass="top-full left-0 mt-1.5 w-80 p-1.5"
      button={<><RepoIcon /><span className="truncate">{text || "Repositories"}</span><Chevron open={false} className="rotate-90" /></>}>
      {() => <div role="dialog" aria-label="Repositories"><RepoList value={value} onChange={onChange} github={github} /></div>}
    </Popover>
  );
}
