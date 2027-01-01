import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useToast } from "../components/ui";
import { post, type Session } from "./api";
import { gitActions, gitRequest, hasOpenPR, type GitAction } from "./git";

// What can be done with a session's work now, furthest step first, and asking
// the agent for it.
export function useGit(s: Session) {
  const toast = useToast();
  const qc = useQueryClient();
  const repos = s.changes?.git ?? [];
  const ask = useMutation({
    mutationFn: (a: GitAction) => post(`/sessions/${s.id}/prompt`, { text: gitRequest(a, repos) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["session", s.id] }),
    onError: (e) => toast((e as Error).message, "error"),
  });
  return { repos, ask, actions: gitActions(repos), prs: repos.filter(hasOpenPR) };
}
