import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { post, type MemoryState, type Session } from "../lib/api";
import { useShared } from "../lib/cloud";
import type { Item } from "../lib/conversation";
import { useToast } from "./ui";

type Change = Extract<Item, { t: "memory" }>;

function useMemory(enabled = true) {
  const shared = useShared();
  return useQuery({ queryKey: shared.key("memory"), queryFn: () => shared.get<MemoryState>("/memory"), staleTime: 30000, enabled });
}

// What the session menu offers about learning: nothing where Cot does not.
export function useLearning(s: Session) {
  const qc = useQueryClient();
  const toast = useToast();
  const q = useMemory(!!s.learning);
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

// Undo is there while the memory has what the change put in exactly once, or
// still lacks what it deleted.
const canUndo = (it: Change, text: string) => (it.new ? text.split(it.new).length === 2 : !text.includes(it.old));

const bare = (text: string) => text.trim().replace(/^[-*] /, "");

// A line in the thread for a change that the agent or Cot made to the memory.
export function MemoryLine({ item }: { item: Change }) {
  const shared = useShared();
  const qc = useQueryClient();
  const toast = useToast();
  const q = useMemory();
  const undo = useMutation({
    mutationFn: () => post(shared.cloud ? "/cloud/memory/undo" : "/memory/undo", { old: item.old, new: item.new, learned: item.learned }),
    onSettled: () => qc.invalidateQueries({ queryKey: shared.key("memory") }),
    onError: (e) => toast((e as Error).message, "error"),
  });
  // A line added under a heading comes with that heading as the old text.
  const added = item.new.startsWith(item.old) ? item.new.slice(item.old.length) : "";
  return (
    <p className="text-caption break-words text-ink-soft" data-testid="memory-line">
      {added ? (item.learned ? "Learned: " : "Remembered: ") : item.new ? "Changed in memory: " : "Forgot: "}
      {!added && item.new && <><s>{bare(item.old)}</s>{" "}</>}
      <span className="whitespace-pre-wrap text-ink-medium">{bare(added || item.new || item.old)}</span>
      {q.data && canUndo(item, q.data.text) && (
        <button type="button" disabled={undo.isPending} onClick={() => undo.mutate()}
          className="ml-2 underline underline-offset-2 hover:text-ink disabled:opacity-60 phone:min-h-11 phone:px-2">Undo</button>
      )}
    </p>
  );
}
