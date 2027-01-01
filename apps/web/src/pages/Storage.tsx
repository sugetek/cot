import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router";
import { Button, Card, ConfirmModal, cx, ErrorText, Page, Spinner, timeAgo, useToast, LoadError, SectionTitle } from "../components/ui";
import { post, type MachineStorage, type SessionStorage } from "../lib/api";
import { useMe } from "../lib/hooks";
import { bytes, useStorage } from "../lib/storage";

const percent = (part: number) => `${Math.round(part * 100)}%`;

function Meter({ m }: { m: MachineStorage }) {
  const part = m.total ? m.used / m.total : 0;
  return (
    <div className="px-4 py-3.5">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4">
        <span className="text-label">{m.total ? `${percent(part)} full` : "Size not known"}</span>
        {m.total > 0 && <span className="text-caption text-ink-soft tabular-nums">{bytes(m.used)} of {bytes(m.total)}</span>}
      </div>
      {m.total > 0 && (
        <div role="meter" aria-label={`Storage of ${m.name}`} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(part * 100)}
          className="mt-2 h-1.5 overflow-hidden rounded-pill bg-fill-hover">
          <div className={cx("h-full rounded-pill", m.state === "full" ? "bg-danger-text" : m.state === "high" ? "bg-waiting" : "bg-ink-medium")} style={{ width: percent(Math.min(1, part)) }} />
        </div>
      )}
      {m.state === "full" ? (
        <p className="mt-2 text-caption text-danger-text">New sessions cannot start here, and automations wait while no machine has room. Free up sessions below, open one to delete it, or ask an admin for a larger disk.</p>
      ) : m.total > 0 && (
        <p className="mt-2 text-caption text-ink-soft">
          From {percent(m.clean_at)}, Cot removes environment builds and then the files of finished sessions that nobody used for a week. At {percent(m.full_at)}, no new sessions start.
        </p>
      )}
    </div>
  );
}

// A thing that takes storage: what it is, its size, and what can be done. On a
// phone the size goes first in the note, to leave room for the name.
function Line({ name, note, size, children }: { name: React.ReactNode; note: string; size?: number; children?: React.ReactNode }) {
  return (
    <div className="flex items-center gap-x-4 px-4 py-2.5">
      <div className="min-w-0 flex-1">
        <div className="truncate text-label">{name}</div>
        <p className="text-caption text-ink-soft">{!!size && <span className="hidden phone:inline">{bytes(size)} · </span>}{note}</p>
      </div>
      <span className="text-caption text-ink-soft tabular-nums phone:hidden">{size ? bytes(size) : "–"}</span>
      <span className="w-20 shrink-0 text-right empty:phone:hidden phone:w-auto">{children}</span>
    </div>
  );
}

function Machine({ m, named, onFree }: { m: MachineStorage; named: boolean; onFree: (s: SessionStorage) => void }) {
  return (
    <section>
      {named && <h2 className="mb-2 text-heading">{m.name}</h2>}
      {m.error ? <ErrorText error={`Cot could not ask this machine: ${m.error}`} /> : (
        <div className="space-y-6">
          <Card><Meter m={m} /></Card>
          <section>
            <SectionTitle>Your sessions</SectionTitle>
            <Card className="divide-y divide-line">
              {m.sessions.length === 0 && <p className="px-4 py-3 text-ink-soft">None with files here.</p>}
              {m.sessions.map((s) => (
                <Line key={s.id} size={s.size} note={[`used ${timeAgo(s.active_at)}`, s.kept].filter(Boolean).join(" · ")}
                  name={<Link className="inline-flex max-w-full min-h-6 items-center hover:underline hover:underline-offset-2 phone:-my-2.5 phone:min-h-11" to={`/sessions/${s.id}`}><span className="truncate">{s.title || "New session"}</span></Link>}>
                  {!s.kept && <Button size="sm" onClick={() => onFree(s)} aria-label={`Free up ${s.title || "New session"}`}>Free up</Button>}
                </Line>
              ))}
              {m.others > 0 && <Line name="Sessions of other people" note={`${m.others} ${m.others === 1 ? "session" : "sessions"}`} size={m.others_size} />}
            </Card>
          </section>
          {m.builds.length > 0 && (
            <section>
              <SectionTitle>Environment builds</SectionTitle>
              <Card className="divide-y divide-line">{m.builds.map((b, i) => <Line key={i} name={b.environment} note={`used ${timeAgo(b.last_used_at)}`} size={b.size} />)}</Card>
            </section>
          )}
        </div>
      )}
    </section>
  );
}

// What takes the storage of the machines that run sessions.
export function StoragePage() {
  const qc = useQueryClient();
  const toast = useToast();
  const admin = useMe().data?.role === "admin";
  const q = useStorage();
  const [free, setFree] = useState<SessionStorage | null>(null);
  return (
    <Page title="Storage" subtitle="What takes the space where your sessions run.">
      {q.isLoading && <Spinner />}
      <LoadError what="The storage" error={q.error} retry={q.refetch} />
      {q.data?.length === 0 && <p className="text-ink-soft">{admin ? "No machine that runs sessions is online. See Runners." : "No machine that runs sessions is online. Ask an admin."}</p>}
      <div className="space-y-10">
        {q.data?.map((m) => <Machine key={m.id} m={m} named={q.data.length > 1} onFree={setFree} />)}
      </div>
      {!!q.data?.length && <p className="mt-3 text-caption text-ink-soft">A session's size is only what it added to its environment build. Cot shares the rest between them.</p>}
      {free && (
        <ConfirmModal title={`Free up “${free.title || "New session"}”?`} action="Free up" onClose={() => setFree(null)}
          run={() => post(`/sessions/${free.id}/free`).then(() => {
            for (const k of ["storage", "storage-warning", "sessions"]) qc.invalidateQueries({ queryKey: [k] });
            toast("Files removed");
          })}>
          Cot removes its files and keeps the conversation. All its Git work is pushed, and your next message clones the repositories again.
          What Git ignores, such as .env files and local databases, is lost.
        </ConfirmModal>
      )}
    </Page>
  );
}
