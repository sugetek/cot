import type { RepoChanges } from "./api";

// What is left to do with a session's work, and how to ask the agent for it.

export type GitAction = "pr" | "push" | "commit";

export const hasOpenPR = (r: RepoChanges) => r.pr?.state === "open" || r.pr?.state === "draft";

// Until the sandbox fetches the base branch, merged commits still count as ahead.
const merged = (r: RepoChanges) => r.pr?.state === "merged" && !!r.head && r.pr.head === r.head && r.uncommitted === 0;

const possible: Record<GitAction, (r: RepoChanges) => boolean> = {
  pr: (r) => !!r.github && !!r.base && !hasOpenPR(r) && !merged(r) && (r.uncommitted > 0 || r.ahead > 0),
  push: (r) => !!r.remote && (r.uncommitted > 0 || r.unpushed > 0),
  commit: (r) => r.uncommitted > 0,
};
const order: GitAction[] = ["pr", "push", "commit"];

// The furthest step first.
export const gitActions = (repos: RepoChanges[]) => order.filter((a) => repos.some(possible[a]));

export function gitLabel(a: GitAction, repos: RepoChanges[]) {
  if (a === "commit") return "Commit";
  const then = a === "pr" ? "create PR" : "push";
  return repos.some(possible.commit) ? `Commit & ${then}` : then[0].toUpperCase() + then.slice(1);
}

// How to do it, and what never to do, is in the built-in cot-commit-pr skill.
export const gitRequest = (a: GitAction, repos: RepoChanges[]) =>
  gitLabel(a, repos).replace("Commit", "Commit all changes").replace("&", "and").replace("PR", "a pull request");
