import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router";
import { post, type Session } from "../lib/api";
import { useAgents } from "./Options";
import { Button, ErrorText, Field, inputCls, Modal } from "./ui";

// Copies a session, to try something else without disturbing it.
export function ForkModal({ s, onClose }: { s: Session; onClose: () => void }) {
  const qc = useQueryClient();
  const nav = useNavigate();
  const { all, ready, limit } = useAgents();
  const agents = all.filter((h) => h.id === s.harness || ready.some((r) => r.id === h.id));
  const [harness, setHarness] = useState(s.harness);
  const busy = s.status === "running" || s.status === "waiting_permission" || s.status === "starting";
  const fork = useMutation({
    mutationFn: () => post<Session>(`/sessions/${s.id}/fork`, { harness }),
    onSuccess: (n) => {
      qc.setQueryData(["session", n.id], n);
      qc.invalidateQueries({ queryKey: ["sessions"] });
      onClose();
      nav(`/sessions/${n.id}`);
    },
  });
  return (
    <Modal title="Fork session" onClose={onClose}>
      <form className="space-y-4" onSubmit={(e) => { e.preventDefault(); fork.mutate(); }}>
        <p>Try something else in a copy of this session. The copy has all files as they are now, also uncommitted ones, and the conversation. Its repositories are on new branches.</p>
        <p className="text-ink-soft">This session stays as it is. Programs that run here, such as a dev server, do not run in the fork.</p>
        {agents.length > 1 && (
          <Field label="Agent">
            <select className={inputCls} value={harness} onChange={(e) => setHarness(e.target.value)}>
              {agents.map((h) => <option key={h.id} value={h.id} disabled={limit(h.id).out && h.id !== s.harness}>{h.display_name}{limit(h.id).out ? " (limit reached)" : ""}</option>)}
            </select>
          </Field>
        )}
        {busy && <p className="text-ink-soft">The agent is working. Wait until it is done, or stop it.</p>}
        <ErrorText error={fork.error} />
        <div className="flex justify-end gap-2">
          <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" data-autofocus busy={fork.isPending} disabled={busy}>Fork</Button>
        </div>
      </form>
    </Modal>
  );
}
