import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import type { Secret, Environment } from "../lib/api";
import { useShared, useUser } from "../lib/cloud";
import { Button, Card, ConfirmModal, cx, ErrorText, Field, inputCls, textareaCls, Modal, Page, Spinner, timeAgo, useToast, LoadError, RowMenu, SectionTitle } from "../components/ui";

type Where = { scope: Secret["scope"]; environment?: string };

const query = (s: Where & { name: string }) => new URLSearchParams({ scope: s.scope, environment: s.environment ?? "", name: s.name }).toString();

function SecretModal({ at, replace, onClose }: { at: Where; replace?: Secret; onClose: () => void }) {
  const shared = useShared();
  const qc = useQueryClient();
  const toast = useToast();
  const [name, setName] = useState(replace?.name ?? "");
  const [value, setValue] = useState("");
  const [network, setNetwork] = useState(!!replace?.hosts?.length);
  const [hosts, setHosts] = useState((replace?.hosts ?? []).join("\n"));
  const hostList = hosts.split(/[\s,]+/).filter(Boolean);
  const save = useMutation({
    mutationFn: () => shared.put("/secrets", { ...at, name: name.trim(), value, hosts: network ? hostList : [] }),
    onSuccess: () => { qc.invalidateQueries({ queryKey: shared.key("secrets") }); toast(`${name.trim()} saved`); onClose(); },
  });
  return (
    <Modal title={replace ? `Replace ${replace.name}` : "Add secret"} onClose={onClose}>
      <form className="space-y-4" onSubmit={(e: FormEvent) => { e.preventDefault(); save.mutate(); }}>
        {!replace && <Field label="Name"><input className={cx(inputCls, "font-mono text-code")} autoComplete="off" spellCheck={false} placeholder="DATABASE_URL" value={name} onChange={(e) => setName(e.target.value)} /></Field>}
        <Field label="Value" hint={network ? "Cot never shows it again, and sessions never see it." : "Cot never shows it again. Agents and terminals in these sessions can read it."}>
          <textarea data-autofocus={replace ? "" : undefined} className={cx(textareaCls, "min-h-20 font-mono text-code")} autoComplete="off" spellCheck={false} value={value} onChange={(e) => setValue(e.target.value)} />
        </Field>
        <fieldset className="space-y-2">
          <legend className="mb-1.5 text-label">Sessions get</legend>
          <label className="flex items-start gap-2"><input type="radio" className="mt-1" checked={!network} onChange={() => setNetwork(false)} />
            <span>The value<span className="block text-caption text-ink-soft">For anything, such as a database password.</span></span></label>
          <label className="flex items-start gap-2"><input type="radio" className="mt-1" checked={network} onChange={() => setNetwork(true)} />
            <span>A stand-in, for an API key<span className="block text-caption text-ink-soft">Cot puts in the value only for requests to these hosts.</span></span></label>
        </fieldset>
        {network && (
          <Field label="Hosts" hint="One per line, such as api.stripe.com or *.example.com.">
            <textarea className={cx(textareaCls, "min-h-16 font-mono text-code")} autoCapitalize="off" spellCheck={false} placeholder="api.stripe.com" value={hosts} onChange={(e) => setHosts(e.target.value)} />
          </Field>
        )}
        <p className="text-caption text-ink-soft">Running sessions get the change when their agent next starts.</p>
        <ErrorText error={save.error} />
        <div className="flex justify-end gap-2">
          <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" busy={save.isPending} disabled={!name.trim() || !value || (network && hostList.length === 0)}>Save</Button>
        </div>
      </form>
    </Modal>
  );
}

function Group({ title, hint, at, secrets, editable, id, bare }: { title: string; hint?: string; at: Where; secrets: Secret[]; editable: boolean; id?: string; bare?: boolean }) {
  const shared = useShared();
  const qc = useQueryClient();
  const [editing, setEditing] = useState<{ replace?: Secret } | null>(null);
  const [removing, setRemoving] = useState<string | null>(null);
  const add = editable && <Button size="sm" aria-label={`Add secret: ${title}`} onClick={() => setEditing({})}>Add secret</Button>;
  const list = secrets.length === 0 ? <p className={cx("text-caption text-ink-soft", !bare && "px-4 py-3")}>None yet.</p> : (
    <ul className={cx("divide-y divide-line", bare && "mt-1")}>
      {secrets.map((s) => (
        <li key={s.name} className={cx("flex items-center gap-3 py-1.5", !bare && "pr-2 pl-4")}>
          <span className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-3">
            <span className="min-w-0 font-mono text-code [overflow-wrap:anywhere]">{s.name}</span>
            {!!s.hosts?.length && <span className="text-caption text-ink-medium">only to {s.hosts.join(", ")}</span>}
            <span className="text-caption text-ink-soft">{s.scope === "personal" ? timeAgo(s.updated_at) : `${s.updated_by} · ${timeAgo(s.updated_at)}`}</span>
          </span>
          {editable && <RowMenu label={`More for ${s.name}`} items={[{ label: "Replace…", run: () => setEditing({ replace: s }) }, { label: "Delete…", danger: true, run: () => setRemoving(s.name) }]} />}
        </li>
      ))}
    </ul>
  );
  return (
    <section id={id} className={cx("scroll-mt-4", bare && "px-4 py-2.5")}>
      {bare ? <><div className="flex items-center justify-between gap-2"><h3 className="font-mono text-code">{title}</h3>{add}</div>{list}</>
        : <><SectionTitle hint={hint} action={add}>{title}</SectionTitle><Card>{list}</Card></>}
      {editing && <SecretModal at={at} replace={editing.replace} onClose={() => setEditing(null)} />}
      {removing && (
        <ConfirmModal title={`Delete ${removing}?`} action="Delete" onClose={() => setRemoving(null)}
          run={() => shared.del(`/secrets?${query({ ...at, name: removing })}`).then(() => qc.invalidateQueries({ queryKey: shared.key("secrets") }))}>
          Sessions lose it when they next start. Cot cannot bring it back.
        </ConfirmModal>
      )}
    </section>
  );
}

export function SecretsPage({ up }: { up?: ReactNode }) {
  const shared = useShared();
  const me = useUser();
  const q = useQuery({ queryKey: shared.key("secrets"), queryFn: () => shared.get<Secret[]>("/secrets") });
  const envs = useQuery({ queryKey: shared.key("environments"), queryFn: () => shared.get<Environment[]>("/environments") });
  const admin = me.data?.role === "admin";
  const maintains = (t: Environment) => admin || (!!me.data && t.maintainers.includes(me.data.id));
  // Environments → Secrets links here.
  const hash = typeof location !== "undefined" ? location.hash.slice(1) : "";
  useEffect(() => {
    if (q.data && hash) document.getElementById(hash)?.scrollIntoView();
  }, [q.data, hash]);
  const of = (scope: Secret["scope"], environment = "") => q.data!.filter((s) => s.scope === scope && (s.environment ?? "") === environment);
  return (
    <Page title="Secrets" up={up} subtitle="Environment variables for sessions, such as API keys and database passwords.">
      <div className="space-y-6">
        {q.isLoading && <Spinner />}
        <LoadError what="The secrets" error={q.error ?? envs.error} retry={() => Promise.all([q.refetch(), envs.refetch()])} />
        {q.data && (
          <>
            <Group title="Yours" hint="Only in your sessions, ahead of shared ones with the same name." at={{ scope: "personal" }} secrets={of("personal")} editable />
            {(admin || of("team").length > 0) && <Group title="Everyone" hint="In every session of every user." at={{ scope: "team" }} secrets={of("team")} editable={admin} />}
            {!!envs.data?.some((t) => maintains(t) || of("environment", t.name).length > 0) && (
              <section>
                <SectionTitle hint="In every session that starts from the environment.">Environments</SectionTitle>
                <Card className="divide-y divide-line">
                  {envs.data.filter((t) => maintains(t) || of("environment", t.name).length > 0).map((t) => (
                    <Group key={t.id} bare id={`environment-${t.name}`} title={t.name} at={{ scope: "environment", environment: t.name }} secrets={of("environment", t.name)} editable={maintains(t)} />
                  ))}
                </Card>
              </section>
            )}
            {!admin && <p className="px-1 text-caption text-ink-soft">Admins manage the secrets for everyone, and maintainers those of their environments.</p>}
          </>
        )}
      </div>
    </Page>
  );
}
