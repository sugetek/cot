import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { useToast } from "../components/ui";
import { get, post, type Changes, type Session } from "./api";
import { commentsMessage, type Comment } from "./comments";
import { useDraft } from "./draft";
import { parsePatch } from "./patch";

// Reading what a session changed, and commenting on it. Layouts only draw it.

export type Review = { comments: Comment[]; add: (c: Omit<Comment, "id">) => void; remove: (id: string) => void };

export function useChanges(s: Session, onSent?: () => void) {
  const qc = useQueryClient();
  const [scope, setScope] = useState("all");
  const q = useQuery({
    queryKey: ["changes", s.id, scope],
    queryFn: async () => {
      const c = await get<Changes>(`/sessions/${s.id}/changes?scope=${scope}`);
      qc.invalidateQueries({ queryKey: ["session", s.id] }); // totals, and it may have been resumed
      return c;
    },
    // Loading resumes a paused session, so only do it when asked to.
    staleTime: Infinity, gcTime: 0, refetchOnWindowFocus: false, refetchOnReconnect: false, retry: false,
  });
  const reload = () => qc.invalidateQueries({ queryKey: ["changes", s.id] });
  const busy = s.status === "running" || s.status === "waiting_permission" || s.status === "starting";
  const repos = q.data?.repos ?? [];
  const files = useMemo(() => (q.data?.repos ?? []).map((r) => parsePatch(r.patch)), [q.data]); // of each repository
  const count = files.reduce((n, l) => n + l.length, 0);
  const toast = useToast();
  const [comments, setComments] = useDraft<Comment[]>(`review.${s.id}`, []);
  const review: Review = {
    comments,
    add: (c) => setComments((l) => [...l, { ...c, id: `${Date.now()}-${l.length}` }]),
    remove: (id) => setComments((l) => l.filter((c) => c.id !== id)),
  };
  const send = useMutation({
    mutationFn: () => post(`/sessions/${s.id}/prompt`, { text: commentsMessage(comments) }),
    onSuccess: () => {
      setComments([]);
      toast(busy ? "Your comments are sent when the agent is done" : "Comments sent");
      qc.invalidateQueries({ queryKey: ["session", s.id] });
      onSent?.();
    },
    onError: (e) => toast((e as Error).message, "error"),
  });
  return { q, repos, files, count, scope, setScope, reload, review, send, discard: () => setComments([]) };
}
