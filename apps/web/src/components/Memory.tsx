import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { del, post, put, type Memory, type MemoryState, type Session } from "../lib/api";
import { useShared } from "../lib/cloud";
import type { Item } from "../lib/conversation";
import { useToast } from "./ui";

type Change = Extract<Item, { t: "memory" }>;

const verbs = { saved: "Remembered", changed: "Changed a note", forgotten: "Forgot" };

// What the session menu offers about learning: nothing where Cot does not.
export function useLearning(s: Session) {
  const shared = useShared();
  const qc = useQueryClient();
  const toast = useToast();
  const q = useQuery({ queryKey: shared.key("memory"), queryFn: () => shared.get<MemoryState>("/memory"), staleTime: 30000, enabled: !!s.learning });
  const set = useMutation({
    mutationFn: (on: boolean) => post(`/sessions/${s.id}/learning`, { on }),
    onSuccess: (_, on) => {
      qc.invalidateQueries({ queryKey: ["session", s.id] });
      qc.invalidateQueries({ queryKey: ["sessions"] });
      toast(on ? "Cot learns from what is said here from now on" : "Cot does not learn from this session");
    },
    onError: (e) => toast((e as Error).message, "error"),
  });
  if (!s.learning || !q.data?.on || q.data.learning !== "on") return undefined;
  return { label: s.learning === "on" ? "Don’t learn from this session" : "Learn from this session", toggle: () => set.mutate(s.learning !== "on") };
}

// What undoing a change takes, as the notes are now: nothing if it was undone
// or the note changed since.
function undoOf(it: Change, notes: Memory[]) {
  const now = notes.find((n) => n.id === it.id);
  const body = { project: it.project ?? "" };
  if (it.action === "forgotten") {
    return notes.some((n) => n.text === it.text && (n.project ?? "") === body.project) ? undefined
      : (base: string) => post(`${base}/notes`, { ...body, text: it.text });
  }
  if (now?.text !== it.text) return undefined;
  if (it.action === "saved") return (base: string) => del(`${base}/notes/${it.id}`);
  return it.before ? (base: string) => put(`${base}/notes/${it.id}`, { project: now.project ?? "", text: it.before }) : undefined;
}

// A line in the thread for a note that the agent saved, changed or deleted.
export function MemoryLine({ item }: { item: Change }) {
  const shared = useShared();
  const qc = useQueryClient();
  const toast = useToast();
  const q = useQuery({ queryKey: shared.key("memory"), queryFn: () => shared.get<MemoryState>("/memory"), staleTime: 30000 });
  const run = q.data && undoOf(item, q.data.notes);
  const undo = useMutation({
    mutationFn: async () => run?.(shared.cloud ? "/cloud/memory" : "/memory"),
    onSettled: () => qc.invalidateQueries({ queryKey: shared.key("memory") }),
    onError: (e) => toast((e as Error).message, "error"),
  });
  return (
    <p className="text-caption break-words text-ink-soft" data-testid="memory-line">
      {item.learned && item.action === "saved" ? "Learned" : verbs[item.action]}{item.project && ` about ${item.project}`}: <span className="text-ink-medium">{item.text}</span>
      {run && (
        <button type="button" disabled={undo.isPending} onClick={() => undo.mutate()}
          className="ml-2 underline underline-offset-2 hover:text-ink disabled:opacity-60 phone:min-h-11 phone:px-2">Undo</button>
      )}
    </p>
  );
}
