import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { get, put, type MemoryState } from "../lib/api";
import { Button, Card, cx, ErrorText, Page, Spinner, textareaCls, timeAgo, useToast } from "../components/ui";

const example = `- Show me a plan before larger changes.
- I prefer small commits.

## acme/app
- Deploys run on Mondays.`;

function Switch({ label, hint, on, disabled, onChange }: { label: string; hint: string; on: boolean; disabled: boolean; onChange: (on: boolean) => void }) {
  return (
    <label className="flex items-center justify-between gap-6 py-3.5 phone:min-h-11">
      <span>
        <span className="block text-label">{label}</span>
        <span className="mt-0.5 block text-caption text-ink-soft">{hint}</span>
      </span>
      <input type="checkbox" role="switch" checked={on} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />
    </label>
  );
}

function Editor({ memory }: { memory: MemoryState }) {
  const qc = useQueryClient();
  const toast = useToast();
  // What the user changed, and the version they began with.
  const [draft, setDraft] = useState<{ text: string; basedOn: string }>();
  const text = draft?.text ?? memory.text;
  const reload = () => qc.invalidateQueries({ queryKey: ["memory"] });
  const save = useMutation({
    mutationFn: async (d: { text: string; basedOn: string }) => {
      await put("/memory/text", { text: d.text, based_on: d.basedOn });
      await reload();
    },
    onSuccess: () => { setDraft(undefined); toast("Memory saved"); },
    onError: reload,
  });
  const size = [...text.trim()].length;
  const over = size > memory.max;
  return (
    <Card className="p-4">
      <form onSubmit={(e) => { e.preventDefault(); if (draft) save.mutate(draft); }}>
        <label htmlFor="memory-text" className="text-label">What Cot remembers</label>
        <p className="mt-0.5 text-caption text-ink-soft">
          One text about you and your projects. Edit it as you like. Keep secrets out: agents read it as it is.
        </p>
        <textarea id="memory-text" className={cx(textareaCls, "mt-3 min-h-80 [field-sizing:content]")} placeholder={example} readOnly={save.isPending}
          value={text} onChange={(e) => setDraft({ text: e.target.value, basedOn: draft?.basedOn ?? memory.updated_at })} />
        <div className="mt-2 flex flex-wrap items-center justify-end gap-2">
          <p className={cx("mr-auto text-caption", over ? "text-danger-text" : "text-ink-soft")}>
            {size.toLocaleString("en")} of {memory.max.toLocaleString("en")} characters{!draft && memory.updated_at && ` · changed ${timeAgo(memory.updated_at)}`}
          </p>
          {draft && <Button type="button" variant="ghost" disabled={save.isPending} onClick={() => { setDraft(undefined); save.reset(); }}>Discard changes</Button>}
          <Button type="submit" variant="primary" busy={save.isPending} disabled={!draft || draft.text === memory.text || over}>Save</Button>
        </div>
        <ErrorText error={save.error} />
      </form>
    </Card>
  );
}

export function MemoryPage() {
  const qc = useQueryClient();
  const toast = useToast();
  const q = useQuery({ queryKey: ["memory"], queryFn: () => get<MemoryState>("/memory") });
  const turn = useMutation({
    mutationFn: async (to: { on?: boolean; learning?: boolean }) => {
      await put("/memory", to);
      await qc.invalidateQueries({ queryKey: ["memory"] });
    },
    onError: (e) => toast((e as Error).message, "error"),
  });
  const to = turn.isPending ? turn.variables : {};
  const on = to.on ?? !!q.data?.on;
  const learning = to.learning ?? q.data?.learning === "on";
  return (
    <Page title="Memory" subtitle="A text that your new sessions start with, whichever agent they use. Only you can see it.">
      <div className="space-y-2.5">
        {q.isLoading && <Spinner />}
        <ErrorText error={q.data ? undefined : q.error} />
        {q.data && (
          <>
            <Card className="divide-y divide-line px-4">
              <Switch label="Use memory" on={on} disabled={turn.isPending} onChange={(on) => turn.mutate({ on })}
                hint={on ? "Agents get this text and can change it: say “remember that…” in a session. Automations only read it."
                  : "Off. The text stays here, but new sessions do not get it."} />
              {on && q.data.learning && (
                <Switch label="Learn from your sessions" on={learning} disabled={turn.isPending} onChange={(learning) => turn.mutate({ learning })}
                  hint={learning ? "When a session has been quiet for a while, its agent reads what you two said and adds what will matter later. This uses a little of your plan with that agent. You see each change in the session and can undo it."
                    : "Off. The text only changes when you tell an agent to remember something, or edit it here."} />
              )}
            </Card>
            <Editor memory={q.data} />
          </>
        )}
      </div>
    </Page>
  );
}
