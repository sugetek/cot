import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Link } from "react-router";
import { get, post, type Session } from "../lib/api";
import { hostOf, openInCloud, useCloud, useLocal, type Outgoing } from "../lib/cloud";
import { settingsLink } from "../pages/Settings";
import { Button, Caution, ErrorText, Field, inputCls, Modal, Spinner, useToast } from "./ui";

// Moving a session between this computer and the server.

const MAX = 100; // the server names no more files of a kind

function Files({ one, many, names }: { one: string; many: string; names: string[] }) {
  if (!names.length) return null;
  return (
    <details>
      <summary className="cursor-pointer">{names.length >= MAX ? `${MAX} or more ${many}` : `${names.length} ${names.length === 1 ? one : many}`}</summary>
      <ul className="mt-1 max-h-40 overflow-y-auto pl-5 font-mono text-code-small text-ink-soft">
        {names.map((n) => <li key={n} className="break-all">{n}</li>)}
      </ul>
    </details>
  );
}

export function ContinueModal({ s, onClose }: { s: Session; onClose: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const cloud = useCloud();
  const ready = cloud.data?.state === "ready";
  const out = useQuery({ queryKey: ["outgoing", s.id, s.status], queryFn: () => get<Outgoing>(`/sessions/${s.id}/outgoing`), enabled: ready, gcTime: 0, staleTime: 0, retry: false });
  const envs = useQuery({ queryKey: ["cloud", "environments"], queryFn: () => get<string[]>("/local/cloud/environments"), enabled: ready });
  const [picked, setEnv] = useState("");
  const env = picked || (envs.data?.includes("default") ? "default" : envs.data?.[0]) || "";
  const busy = s.status === "running" || s.status === "waiting_permission" || s.status === "starting";
  const [armed, setArmed] = useState(false); // goes on when the turn ends
  const send = useMutation({
    mutationFn: () => post<Session>(`/sessions/${s.id}/continue`, { environment: env }),
    onSuccess: (n) => {
      qc.setQueryData(["session", s.id], n);
      qc.invalidateQueries({ queryKey: ["sessions"] });
      qc.invalidateQueries({ queryKey: ["cloud", "sessions"] });
      onClose();
      if (n.moved?.url) openInCloud(n.moved.url).catch((e) => toast(String(e), "error"));
    },
  });
  const { mutate } = send;
  useEffect(() => {
    if (!armed || busy) return;
    setArmed(false);
    mutate();
  }, [armed, busy, mutate]);

  const o = out.data;
  return (
    <Modal title="Continue in the cloud" onClose={onClose}>
      <div className="space-y-4">
        {cloud.isLoading ? <Spinner /> : !ready ? (
          <>
            <p>{cloud.data?.state === "error" ? cloud.data.error : cloud.data?.state === "signin" ? "Your sign-in to the server has ended." : "Connect your Cot server first. The session then goes on there, in a sandbox, also while this computer is off."}</p>
            <div className="flex justify-end"><Link className="link" to={settingsLink("cloud")} onClick={onClose}>Open the cloud settings</Link></div>
          </>
        ) : (
          <>
            <p>The session goes on at {hostOf(cloud.data!.url!)}, on a new branch. Nothing is pushed to GitHub, and your folder stays as it is.</p>
            {out.isLoading && <p className="flex items-center gap-2 text-ink-soft"><Spinner className="size-3.5" /> Looking at your work…</p>}
            {o && (
              <div className="space-y-1.5" data-testid="outgoing">
                <p className="font-medium">Cot sends the conversation and, from {o.repo}{o.branch && ` (${o.branch})`}:</p>
                <p>{o.commits} unpushed commit{o.commits === 1 ? "" : "s"}</p>
                <Files one="changed file" many="changed files" names={o.changed} />
                <Files one="new file" many="new files" names={o.untracked} />
                {!o.changed.length && !o.untracked.length && <p>No uncommitted files</p>}
              </div>
            )}
            {o && (o.ignored.length > 0 || o.nested.length > 0) && (
              <Caution>
                <p>These stay on this computer. Add what the project needs, such as secrets, on the server.</p>
                <div className="mt-1 space-y-1">
                  <Files one="ignored file or folder" many="ignored files and folders" names={o.ignored} />
                  <Files one="repository inside this one" many="repositories inside this one" names={o.nested} />
                </div>
              </Caution>
            )}
            {(envs.data?.length ?? 0) > 1 && (
              <Field label="Environment">
                <select className={inputCls} value={env} onChange={(e) => setEnv(e.target.value)}>{envs.data!.map((e) => <option key={e}>{e}</option>)}</select>
              </Field>
            )}
            {busy && <p className="text-ink-soft">{armed ? "Waiting for the agent to finish its turn…" : "The agent is working. The session moves when its turn ends."}</p>}
            <ErrorText error={send.error ?? out.error ?? envs.error} />
            <div className="flex justify-end gap-2">
              <Button variant="ghost" onClick={onClose}>Cancel</Button>
              <Button variant="primary" busy={send.isPending || armed} disabled={!o || !env} onClick={() => (busy ? setArmed(true) : send.mutate())}>
                {busy ? "Continue when done" : "Continue in the cloud"}
              </Button>
            </div>
          </>
        )}
      </div>
    </Modal>
  );
}

// In place of the message box of a session that went on elsewhere.
export function MovedBar({ s }: { s: Session }) {
  const qc = useQueryClient();
  const toast = useToast();
  const local = useLocal();
  const refresh = () => {
    for (const k of [["session", s.id], ["sessions"], ["changes", s.id], ["tree", s.id], ["file", s.id], ["cloud", "sessions"]]) qc.invalidateQueries({ queryKey: k });
  };
  const back = useMutation({ mutationFn: () => post<Session>(`/sessions/${s.id}/bring-back`), onSuccess: refresh });
  const reopen = useMutation({ mutationFn: () => post(`/sessions/${s.id}/reopen`), onSuccess: refresh });
  const busy = back.isPending || reopen.isPending;
  return (
    <div className="mx-auto w-full max-w-3xl space-y-2 px-5 pb-5" data-testid="moved">
      <ErrorText error={back.error ?? reopen.error} />
      <div className="glass flex flex-wrap items-center gap-2 p-3">
        <p className="min-w-0 flex-1 basis-60">
          This session continued on <span className="font-medium">{s.moved!.name}</span>.
          <span className="block text-caption text-ink-soft">{back.isPending ? "Fetching the work…" : local ? "Bring it back to go on here with what happened there." : "To go on here again, continue it in the cloud from there."}</span>
        </p>
        <Button size="sm" variant="ghost" busy={reopen.isPending} disabled={busy} data-tip="Go on from here, without what happened there" onClick={() => reopen.mutate()}>Use this copy again</Button>
        {local && s.moved!.url && <Button size="sm" disabled={busy} onClick={() => openInCloud(s.moved!.url!).catch((e) => toast(String(e), "error"))}>Open</Button>}
        {local && <Button size="sm" variant="primary" busy={back.isPending} disabled={busy} onClick={() => back.mutate()}>Bring back</Button>}
      </div>
    </div>
  );
}
