import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { post, put, type MemoryState, type Session } from "../lib/api";
import { useShared } from "../lib/cloud";
import type { Item } from "../lib/conversation";
import { Button, cx, ErrorText, switchCls, textareaCls, timeAgo, useToast } from "./ui";

type Change = Extract<Item, { t: "memory" }>;

const memoryPath = (automation?: string) => (automation ? `/automations/${automation}/memory` : "/memory");

// The user's memory, or that of one of their automations.
export function useMemory(enabled = true, automation?: string) {
  const shared = useShared();
  return useQuery({ queryKey: shared.key("memory", ...(automation ? [automation] : [])), queryFn: () => shared.get<MemoryState>(memoryPath(automation)), staleTime: 30000, enabled });
}

export function MemorySwitch({ label, hint, on, disabled, onChange }: { label: string; hint?: string; on: boolean; disabled: boolean; onChange: (on: boolean) => void }) {
  return (
    <label className="flex items-center justify-between gap-6 py-3.5 phone:min-h-11">
      <span>
        <span className="block text-label">{label}</span>
        {hint && <span className="mt-0.5 block text-caption text-ink-soft">{hint}</span>}
      </span>
      <input type="checkbox" role="switch" className={switchCls} checked={on} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />
    </label>
  );
}

// What to write, before anything is there.
const examples = {
  user: `- Show me a plan before larger changes.
- I prefer small commits.

## acme/app
- Deploys run on Mondays.`,
  automation: "- Skip the flaky login test.",
};

// The text itself: the user's, or that of one of their automations.
export function MemoryEditor({ memory, automation }: { memory: MemoryState; automation?: string }) {
  const qc = useQueryClient();
  const toast = useToast();
  // What the user changed, and the version they began with.
  const [draft, setDraft] = useState<{ text: string; basedOn: string }>();
  const text = draft?.text ?? memory.text;
  const reload = () => qc.invalidateQueries({ queryKey: ["memory"] });
  const save = useMutation({
    mutationFn: async (d: { text: string; basedOn: string }) => {
      await put(`${memoryPath(automation)}/text`, { text: d.text, based_on: d.basedOn });
      await reload();
    },
    onSuccess: () => { setDraft(undefined); toast("Memory saved"); },
    onError: reload,
  });
  const size = [...text.trim()].length;
  const over = size > memory.max;
  return (
    <form onSubmit={(e) => { e.preventDefault(); if (draft) save.mutate(draft); }}>
      <label htmlFor="memory-text" className="text-label">{automation ? "What its runs remember" : "What Cot remembers"}</label>
      <p className="mt-0.5 text-caption text-ink-soft">{automation ? "Goes before your own memory where the two conflict." : "Keep secrets out."}</p>
      <textarea id="memory-text" className={cx(textareaCls, "mt-3 [field-sizing:content]", automation ? "max-h-80 min-h-24" : "min-h-80")} placeholder={examples[automation ? "automation" : "user"]} readOnly={save.isPending}
        value={text} onChange={(e) => setDraft({ text: e.target.value, basedOn: draft?.basedOn ?? memory.updated_at })} />
      <div className="mt-2 flex flex-wrap items-center justify-end gap-2">
        <p className={cx("mr-auto text-caption", over ? "text-danger-text" : "text-ink-soft")}>
          {size.toLocaleString("en")} of {memory.max.toLocaleString("en")} characters{!draft && memory.updated_at && ` · changed ${timeAgo(memory.updated_at)}`}
        </p>
        {draft && <Button type="button" variant="ghost" disabled={save.isPending} onClick={() => { setDraft(undefined); save.reset(); }}>Discard changes</Button>}
        {(draft || !automation) && <Button type="submit" variant="primary" busy={save.isPending} disabled={!draft || draft.text === memory.text || over}>Save</Button>}
      </div>
      <ErrorText error={save.error} />
    </form>
  );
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
      toast(on ? "Learning is on for this session" : "Learning is off for this session");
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
  // The pages of the server's automations are not in this Cot.
  const q = useMemory(!(shared.cloud && item.automation), item.automation);
  const undo = useMutation({
    mutationFn: () => post(shared.cloud ? "/cloud/memory/undo" : "/memory/undo", { old: item.old, new: item.new, learned: item.learned, automation_id: item.automation }),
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
