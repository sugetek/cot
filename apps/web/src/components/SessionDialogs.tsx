import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { useNavigate } from "react-router";
import { del, get, post, type Session, type Work } from "../lib/api";
import { listPage, patchSessions, useOriginal } from "../lib/sessions";
import { Button, Caution, ErrorText, Field, inputCls, Modal, Spinner, useToast } from "./ui";

export function DeleteSessionModal({ s, onClose }: { s: Session; onClose: () => void }) {
  const qc = useQueryClient();
  const nav = useNavigate();
  const toast = useToast();
  const original = useOriginal(s.id);
  const work = useQuery({ queryKey: ["work", s.id], queryFn: () => get<Work>(`/sessions/${s.id}/work`), gcTime: 0, staleTime: 0, retry: false });
  const unsaved = !!work.data && (!work.data.known || work.data.repos.length > 0);
  const remove = useMutation({
    // Only override the server's check for what is shown here.
    mutationFn: async () => {
      await del(`/sessions/${s.id}${unsaved ? "?force=true" : ""}`);
      // Or the copy here would take its place in the list.
      if (original) await del(`/sessions/${original.id}`).catch((e) => toast((e as Error).message, "error"));
    },
    onSuccess: () => {
      patchSessions(qc, (l) => l.filter((x) => x.id !== s.id && x.id !== original?.id));
      qc.invalidateQueries({ queryKey: ["sessions"] });
      onClose();
      nav(listPage(s));
    },
    onError: () => work.refetch(),
  });
  return (
    <Modal title="Delete session?" onClose={onClose}>
      <div className="space-y-4">
        <p>
          {s.folder ? <>This permanently deletes the conversation. The folder <span className="font-mono text-code-small break-all">{s.folder}</span> and its files stay.</>
            : work.data?.shared
            ? "This permanently deletes the conversation. Its files are kept, because another session uses them too."
            : "This permanently deletes the conversation and every file in this session."}
          {original && <> Its folder on this computer, <span className="font-mono text-code-small break-all">{original.folder}</span>, stays, without the work done in the cloud.</>}
        </p>
        {work.isFetching ? (
          <p className="flex items-center gap-2 text-ink-soft"><Spinner className="size-3.5" /> Checking for unsaved work…</p>
        ) : work.data && !work.data.known ? (
          <Caution>Cot could not check for unsaved work. Anything not pushed will be lost.</Caution>
        ) : unsaved ? (
          <Caution data-testid="unsaved-work">
            <p className="font-medium">This work is not pushed anywhere and will be lost:</p>
            <ul className="mt-1 list-disc pl-5">
              {work.data!.repos.map((r) => (
                <li key={r.path}>
                  <span className="font-mono text-code-small">{r.path}</span>{r.branch && ` (${r.branch})`}:{" "}
                  {[
                    r.uncommitted && `${r.uncommitted} uncommitted file${r.uncommitted > 1 ? "s" : ""}`,
                    r.unpushed && `${r.unpushed} unpushed commit${r.unpushed > 1 ? "s" : ""}`,
                    r.stashes && `${r.stashes} stash${r.stashes > 1 ? "es" : ""}`,
                  ].filter(Boolean).join(", ")}
                </li>
              ))}
            </ul>
          </Caution>
        ) : work.data && !work.data.shared && !s.folder && !s.moved ? (
          <p className="text-ink-soft">No uncommitted or unpushed git work found.</p>
        ) : null}
        <ErrorText error={work.error ?? remove.error} />
        <div className="flex justify-end gap-2">
          <Button variant="ghost" data-autofocus onClick={onClose}>Cancel</Button>
          <Button variant="danger" busy={remove.isPending} disabled={work.isFetching || !work.data} onClick={() => remove.mutate()}>
            {unsaved ? "Delete anyway" : "Delete session"}
          </Button>
        </div>
      </div>
    </Modal>
  );
}

export function RenameModal({ s, onClose }: { s: Session; onClose: () => void }) {
  const qc = useQueryClient();
  const [title, setTitle] = useState(s.title);
  const rename = useMutation({
    mutationFn: () => post(`/sessions/${s.id}/title`, { title }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["session", s.id] });
      qc.invalidateQueries({ queryKey: ["sessions"] });
      onClose();
    },
  });
  return (
    <Modal title="Rename session" onClose={onClose}>
      <form className="space-y-4" onSubmit={(e: FormEvent) => { e.preventDefault(); rename.mutate(); }}>
        <Field label="Name">
          <input className={inputCls} value={title} maxLength={200} autoFocus onFocus={(e) => e.target.select()} onChange={(e) => setTitle(e.target.value)} />
        </Field>
        <ErrorText error={rename.error} />
        <div className="flex justify-end gap-2">
          <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" busy={rename.isPending} disabled={!title.trim()}>Rename</Button>
        </div>
      </form>
    </Modal>
  );
}
