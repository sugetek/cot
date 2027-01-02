import { useQuery } from "@tanstack/react-query";
import type { GitHubRepo, RepoPick } from "./api";
import { useCloud, useShared } from "./cloud";
import { useMe } from "./hooks";

// Repositories to pick from, and how they are named.

const ghName = (url?: string) => url?.match(/github\.com[/:]([^/]+\/[^/]+?)(?:\.git)?\/?$/)?.[1];

// "owner/name" of one on GitHub, which alone has a list of branches.
export const onGitHub = (p: RepoPick) => p.repo && (ghName(p.repo) ?? (p.repo.includes("://") ? undefined : p.repo));
export const pickKey = (p: RepoPick) => (p.repo ? `repo:${(onGitHub(p) ?? p.repo).toLowerCase()}` : `path:${p.path}`);
export const fullName = (p: RepoPick) => (p.repo ? onGitHub(p) ?? p.repo.replace(/^https:\/\//, "").replace(/\.git$/, "") : p.path!.replace("/home/dev/", "~/"));
export const shortName = (p: RepoPick) => fullName(p).replace(/\/+$/, "").split("/").pop()!;

// "pos-backend +2"
export const repoSummary = (v: RepoPick[]) => (v.length ? `${shortName(v[0])}${v.length > 1 ? ` +${v.length - 1}` : ""}` : "");

function stored<T>(key: string): T[] | undefined {
  try {
    const v = JSON.parse(localStorage.getItem(key) ?? "");
    return Array.isArray(v) ? v : undefined;
  } catch {
    return undefined;
  }
}

// The user's repositories on GitHub. The list of the last time shows at once
// and is asked for again behind it.
export function useGitHubRepos(github: boolean) {
  const at = useShared();
  const server = useCloud().data?.url;
  const me = useMe().data?.id;
  const key = `cot.github-repos.${at.cloud ? server : ""}.${me}`;
  return useQuery({
    queryKey: at.key("github-repos", me), enabled: github && !!me, staleTime: 60_000, retry: false,
    queryFn: async () => {
      const all = await at.get<GitHubRepo[]>("/github/repos");
      try {
        localStorage.setItem(key, JSON.stringify(all));
      } catch { /* full: the list only comes slower next time */ }
      return all;
    },
    initialData: () => stored<GitHubRepo>(key), initialDataUpdatedAt: 0,
  });
}

const RECENT = "cot.recent-repos";

// The repositories of the last sessions, in any environment, the last one first.
export function recentRepos(): RepoPick[] {
  const known = stored<unknown>(RECENT)
    // Before there was this list: what each environment was last used with.
    ?? Object.keys(localStorage).filter((k) => k.startsWith("cot.repos.")).flatMap((k) => (stored<RepoPick>(k) ?? []).map((p) => p?.repo));
  const names = known.filter((r): r is string => typeof r === "string" && !!r);
  return [...new Map(names.map((repo) => [pickKey({ repo }), { repo }])).values()];
}

export function rememberRecent(picks: RepoPick[]) {
  const used = picks.filter((p) => p.repo).map((p) => ({ repo: p.repo }));
  const keys = new Set(used.map(pickKey));
  localStorage.setItem(RECENT, JSON.stringify([...used, ...recentRepos().filter((p) => !keys.has(pickKey(p)))].slice(0, 12).map((p) => p.repo)));
}
