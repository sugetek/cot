import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { Link } from "react-router";
import { del, get, post, put, type Memory, type MemoryState } from "../lib/api";
import { useSessions } from "../lib/sessions";
import { Button, Card, ConfirmModal, cx, Empty, ErrorText, Field, inputCls, Modal, Page, Spinner, textareaCls, timeAgo, useToast } from "../components/ui";

const maxText = 300; // the server's limit

function NoteModal({ note, projects, onClose }: { note?: Memory; projects: string[]; onClose: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const [text, setText] = useState(note?.text ?? "");
  const [about, setAbout] = useState(note?.project ?? "");
  const save = useMutation({
    mutationFn: () => {
      const body = { text, project: about.trim() };
      return note ? put(`/memory/notes/${note.id}`, body) : post("/memory/notes", body);
    },
    onSuccess: () => { qc.invalidateQueries({ queryKey: ["memory"] }); toast("Note saved"); onClose(); },
  });
  const over = [...text.trim()].length - maxText;
  return (
    <Modal title={note ? "Edit the note" : "Add a note"} onClose={onClose}>
      <form className="space-y-4" onSubmit={(e: FormEvent) => { e.preventDefault(); save.mutate(); }}>
        <Field label="Note" hint={over > 0 ? `${over} characters too long.` : "One fact, in a sentence or two. Keep secrets out: agents and you read it as it is."}>
          <textarea data-autofocus="" className={cx(textareaCls, "min-h-24")} placeholder="Show me a plan before larger changes."
            value={text} onChange={(e) => setText(e.target.value)} />
        </Field>
        <Field label="Project" hint="Only sessions with this repository start with the note. Leave it empty for all sessions.">
          <input className={cx(inputCls, "font-mono text-code")} list="memory-projects" autoComplete="off" autoCapitalize="off" spellCheck={false} placeholder="owner/name"
            value={about} onChange={(e) => setAbout(e.target.value)} />
          <datalist id="memory-projects">{projects.map((p) => <option key={p} value={p} />)}</datalist>
        </Field>
        <ErrorText error={save.error} />
        <div className="flex justify-end gap-2">
          <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" busy={save.isPending} disabled={!text.trim() || over > 0}>Save</Button>
        </div>
      </form>
    </Modal>
  );
}

function Notes({ title, hint, notes, onEdit, onDelete }: {
  title: string; hint?: string; notes: Memory[]; onEdit: (n: Memory) => void; onDelete: (n: Memory) => void;
}) {
  const sessions = useSessions().data;
  return (
    <Card className="p-4">
      <h2 className="text-title [overflow-wrap:anywhere]">{title}</h2>
      {hint && <p className="mt-1 text-ink-soft">{hint}</p>}
      <ul className="mt-3 divide-y divide-line">
        {notes.map((n) => {
          const from = sessions?.find((s) => s.id === n.session_id);
          return (
            <li key={n.id} data-testid="memory-note" className="flex flex-wrap items-start gap-x-3 gap-y-1 py-2 first:pt-0 last:pb-0">
              <div className="min-w-0 flex-1 basis-64">
                <p className="[overflow-wrap:anywhere]">{n.text}</p>
                <p className="text-caption text-ink-soft">
                  {timeAgo(n.updated_at)}
                  {from && <> · from <Link className="underline underline-offset-2 hover:text-ink" to={`/sessions/${from.id}`}>{from.title || "a session"}</Link></>}
                </p>
              </div>
              <span className="flex gap-1">
                <Button size="sm" variant="ghost" aria-label={`Edit: ${n.text}`} onClick={() => onEdit(n)}>Edit</Button>
                <Button size="sm" variant="ghost" aria-label={`Delete: ${n.text}`} onClick={() => onDelete(n)}>Delete</Button>
              </span>
            </li>
          );
        })}
      </ul>
    </Card>
  );
}

export function MemoryPage() {
  const qc = useQueryClient();
  const toast = useToast();
  const q = useQuery({ queryKey: ["memory"], queryFn: () => get<MemoryState>("/memory") });
  const sessions = useSessions().data;
  const [editing, setEditing] = useState<{ note?: Memory } | null>(null);
  const [removing, setRemoving] = useState<Memory | null>(null);
  const turn = useMutation({
    mutationFn: async (on: boolean) => {
      await put("/memory", { on });
      await qc.invalidateQueries({ queryKey: ["memory"] });
    },
    onError: (e) => toast((e as Error).message, "error"),
  });
  const notes = q.data?.notes ?? [];
  const on = turn.isPending ? turn.variables : !!q.data?.on;
  const projects = [...new Set(notes.flatMap((n) => n.project || []))].sort((a, b) => a.localeCompare(b));
  const known = [...new Set([...projects, ...(sessions ?? []).flatMap((s) => s.repos ?? [])])];
  const you = notes.filter((n) => !n.project);
  const show = { onEdit: (note: Memory) => setEditing({ note }), onDelete: setRemoving };
  return (
    <Page title="Memory" subtitle="Short notes that your new sessions start with, whichever agent they use. Only you can see them."
      actions={<Button size="sm" onClick={() => setEditing({})}>Add a note</Button>}>
      <div className="space-y-2.5">
        {q.isLoading && <Spinner />}
        <ErrorText error={q.error} />
        {q.data && (
          <>
            <Card className="px-4 py-3.5">
              <label className="flex items-center justify-between gap-6 phone:min-h-11">
                <span>
                  <span className="block text-label">Use memory</span>
                  <span className="mt-0.5 block text-caption text-ink-soft">
                    {on ? "Agents get these notes and can add to them: say “remember that…” in a session. Automations only read them."
                      : "Off. Your notes stay here, but new sessions do not get them."}
                  </span>
                </span>
                <input type="checkbox" role="switch" checked={on} disabled={turn.isPending} onChange={(e) => turn.mutate(e.target.checked)} />
              </label>
            </Card>
            {notes.length === 0 && (
              <Empty title="No notes yet.">Tell an agent to remember something, or add a note yourself.</Empty>
            )}
            {you.length > 0 && <Notes title="About you" hint="For all your sessions." notes={you} {...show} />}
            {projects.map((p) => <Notes key={p} title={p} notes={notes.filter((n) => n.project === p)} {...show} />)}
          </>
        )}
      </div>
      {editing && <NoteModal note={editing.note} projects={known} onClose={() => setEditing(null)} />}
      {removing && (
        <ConfirmModal title="Delete this note?" action="Delete" onClose={() => setRemoving(null)}
          run={() => del(`/memory/notes/${removing.id}`).then(() => qc.invalidateQueries({ queryKey: ["memory"] }))}>
          “{removing.text}” Sessions that already got it still know it.
        </ConfirmModal>
      )}
    </Page>
  );
}
