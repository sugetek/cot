import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import type { User } from "../lib/api";
import { useShared, useUser } from "../lib/cloud";
import { Badge, Button, Card, ConfirmModal, cx, ErrorText, Field, inputCls, LoadError, Modal, Page, RowMenu, Spinner, useToast } from "../components/ui";

function AddUserModal({ onClose }: { onClose: () => void }) {
  const shared = useShared();
  const qc = useQueryClient();
  const [f, setF] = useState({ id: "", unix_uid: "", tailscale_login: "", signin_email: "", display_name: "", git_name: "", git_email: "", role: "member" });
  const [missing, setMissing] = useState(false);
  const signsIn = !!(f.unix_uid || f.tailscale_login || f.signin_email);
  const add = useMutation({
    mutationFn: () => shared.post("/users", { ...f, unix_uid: f.unix_uid ? Number(f.unix_uid) : undefined }),
    onSuccess: () => { qc.invalidateQueries({ queryKey: shared.key("users") }); onClose(); },
  });
  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setF({ ...f, [k]: e.target.value });
  return (
    <Modal title="Add user" onClose={onClose}>
      <form className="space-y-4" onSubmit={(e) => { e.preventDefault(); if (signsIn) add.mutate(); else setMissing(true); }}>
        <Field label="User id" hint="Short and lasting, such as alice."><input className={inputCls} required value={f.id} onChange={set("id")} placeholder="alice" autoCapitalize="off" spellCheck={false} autoFocus /></Field>
        <fieldset className="space-y-3 rounded-tile p-3 shadow-hairline">
          <legend className="sr-only">Signs in with</legend>
          <div aria-hidden className="text-label">Signs in with</div>
          <p className={cx("text-caption", missing && !signsIn ? "text-danger-text" : "text-ink-soft")} role={missing && !signsIn ? "alert" : undefined}>Fill in at least one.</p>
          <Field label="Tailscale login" hint="For access from their own devices."><input className={inputCls} value={f.tailscale_login} onChange={set("tailscale_login")} placeholder="alice@example.com" autoCapitalize="off" spellCheck={false} /></Field>
          <Field label="Google account" hint="Where Cot is open outside the tailnet."><input className={inputCls} type="email" value={f.signin_email} onChange={set("signin_email")} placeholder="alice@example.com" autoCapitalize="off" spellCheck={false} /></Field>
          <Field label="Unix uid" hint="Their account on the server, as id -u prints it."><input className={inputCls} value={f.unix_uid} onChange={set("unix_uid")} placeholder="1001" inputMode="numeric" /></Field>
        </fieldset>
        <Field label="Role">
          <select className={inputCls} value={f.role} onChange={set("role")}><option value="member">Member</option><option value="admin">Admin: manages users and runners</option></select>
        </Field>
        <details>
          <summary className="cursor-pointer text-label phone:min-h-11">Name and Git identity <span className="font-normal text-ink-soft">(optional)</span></summary>
          <div className="mt-2 space-y-3">
            <Field label="Display name"><input className={inputCls} value={f.display_name} onChange={set("display_name")} /></Field>
            <div className="grid grid-cols-2 gap-3">
              <Field label="Git name"><input className={inputCls} value={f.git_name} onChange={set("git_name")} /></Field>
              <Field label="Git email"><input className={inputCls} value={f.git_email} onChange={set("git_email")} /></Field>
            </div>
          </div>
        </details>
        <ErrorText error={add.error} />
        <div className="flex justify-end gap-2">
          <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" busy={add.isPending}>Add user</Button>
        </div>
      </form>
    </Modal>
  );
}

const identities = {
  tailscale: { title: "Tailscale login", path: "tailscale", key: "login", field: "tailscale_login", saved: "Tailscale login saved",
    hint: (id: string) => `Opens Cot as ${id} over Tailscale; leave empty to remove it.` },
  google: { title: "Google account", path: "signin-email", key: "email", field: "signin_email", saved: "Google account saved",
    hint: (id: string) => `Opens Cot as ${id} outside the tailnet; leave empty to remove it. A change signs them out.` },
} as const;

function IdentityModal({ user, kind, onClose }: { user: User; kind: keyof typeof identities; onClose: () => void }) {
  const shared = useShared();
  const qc = useQueryClient();
  const toast = useToast();
  const k = identities[kind];
  const [value, setValue] = useState(user[k.field] ?? "");
  const save = useMutation({
    mutationFn: () => shared.put(`/users/${user.id}/${k.path}`, { [k.key]: value }),
    onSuccess: () => { qc.invalidateQueries({ queryKey: shared.key("users") }); toast(k.saved); onClose(); },
  });
  return (
    <Modal title={`${k.title} of ${user.id}`} onClose={onClose}>
      <form className="space-y-4" onSubmit={(e) => { e.preventDefault(); save.mutate(); }}>
        <Field label={kind === "google" ? "Email" : "Login"} hint={k.hint(user.id)}>
          <input className={inputCls} value={value} onChange={(e) => setValue(e.target.value)} placeholder="alice@example.com" autoCapitalize="off" spellCheck={false} autoFocus />
        </Field>
        <ErrorText error={save.error} />
        <div className="flex justify-end gap-2">
          <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" busy={save.isPending}>Save</Button>
        </div>
      </form>
    </Modal>
  );
}

function CapModal({ user, onClose }: { user: User; onClose: () => void }) {
  const shared = useShared();
  const qc = useQueryClient();
  const toast = useToast();
  const [n, setN] = useState(String(user.max_running_sandboxes || ""));
  const save = useMutation({
    mutationFn: () => shared.put(`/users/${user.id}/max-running`, { max_running_sandboxes: Number(n) }),
    onSuccess: () => { qc.invalidateQueries({ queryKey: shared.key("users") }); qc.invalidateQueries({ queryKey: shared.key("quota") }); toast("Limit saved"); onClose(); },
  });
  return (
    <Modal title={`Running sessions of ${user.id}`} onClose={onClose}>
      <form className="space-y-4" onSubmit={(e) => { e.preventDefault(); save.mutate(); }}>
        <Field label="At most" hint="At the limit, Cot pauses their longest-idle session.">
          <input className={inputCls} type="number" min={1} max={64} value={n} onChange={(e) => setN(e.target.value)} />
        </Field>
        <ErrorText error={save.error} />
        <div className="flex justify-end gap-2">
          <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" busy={save.isPending} disabled={!(Number(n) >= 1)}>Save</Button>
        </div>
      </form>
    </Modal>
  );
}

export function UsersPage() {
  const shared = useShared();
  const qc = useQueryClient();
  const toast = useToast();
  const me = useUser();
  const q = useQuery({ queryKey: shared.key("users"), queryFn: () => shared.get<User[]>("/users") });
  const [open, setOpen] = useState(false);
  const role = useMutation({
    mutationFn: (v: { id: string; role: string }) => shared.put(`/users/${v.id}/role`, { role: v.role }),
    onSuccess: () => qc.invalidateQueries({ queryKey: shared.key("users") }),
    onError: (e) => toast((e as Error).message, "error"),
  });
  const [identity, setIdentity] = useState<{ user: User; kind: keyof typeof identities } | null>(null);
  const [cap, setCap] = useState<User | null>(null);
  const [leaving, setLeaving] = useState<string | null>(null);
  const offboard = (id: string) => shared.del<{ sandboxes_destroyed: string[]; errors?: string[] }>(`/users/${id}`)
    .then((r) => { qc.invalidateQueries({ queryKey: shared.key("users") }); toast(`Offboarded. Sessions destroyed: ${r.sandboxes_destroyed.length}`); });
  return (
    <Page title="Users" subtitle="People who can use this Cot." actions={<Button variant="primary" onClick={() => setOpen(true)}>Add user</Button>}>
        {q.isLoading && <Spinner />}
        <LoadError what="The users" error={q.error} retry={q.refetch} />
        {/* Rows in place of columns where the page is narrow. No clipping: the menus reach out of it. */}
        {q.data && <Card className="@container">
          <table className="w-full @max-3xl:block">
            <thead className="text-left text-caption text-ink-soft @max-3xl:hidden">
              <tr className="border-b border-line">
                <th className="px-4 py-2 font-medium">User</th><th className="px-4 py-2 font-medium">Role</th><th className="px-4 py-2 font-medium">Signs in with</th><th className="px-4 py-2 font-medium whitespace-nowrap">Sessions at once</th><th />
              </tr>
            </thead>
            <tbody className="@max-3xl:block">
              {q.data?.map((u) => (
                <tr key={u.id} className="border-b border-line last:border-0 @max-3xl:relative @max-3xl:block @max-3xl:py-2 @max-3xl:pr-12">
                  <td className="px-4 py-2 @max-3xl:block @max-3xl:py-1 @max-3xl:[overflow-wrap:anywhere]">
                    <div className="flex items-center gap-2">{u.display_name || u.id}{u.status !== "active" && <Badge status={u.status} tone="neutral">{u.status.charAt(0).toUpperCase() + u.status.slice(1)}</Badge>}</div>
                    <div className="text-caption text-ink-soft">{[u.id, u.unix_uid != null && `uid ${u.unix_uid}`, u.git_email].filter(Boolean).join(" · ")}</div>
                  </td>
                  <td className="px-4 py-2 @max-3xl:block @max-3xl:py-1"><Badge status={u.role} /></td>
                  <td className="px-4 py-2 @max-3xl:block @max-3xl:py-1 @max-3xl:[overflow-wrap:anywhere]">
                    {u.tailscale_login || u.signin_email ? <>
                      {u.tailscale_login && <div>{u.tailscale_login} <span className="text-caption text-ink-soft">Tailscale</span></div>}
                      {u.signin_email && <div>{u.signin_email} <span className="text-caption text-ink-soft">Google</span></div>}
                    </> : <span className="text-ink-soft">{u.unix_uid != null ? (shared.cloud ? "The server only" : "This machine only") : "Nothing"}</span>}
                  </td>
                  <td className="px-4 py-2 tabular-nums @max-3xl:block @max-3xl:py-1"><span className="hidden text-ink-soft @max-3xl:inline">Sessions at once: </span>{u.max_running_sandboxes || <span className="text-ink-soft">No limit</span>}</td>
                  <td className="px-2 py-2 text-right @max-3xl:absolute @max-3xl:top-1 @max-3xl:right-0 @max-3xl:p-1">
                    {u.status === "active" && (
                      <RowMenu label={`More for ${u.id}`} items={[
                        { label: "Set Tailscale login…", run: () => setIdentity({ user: u, kind: "tailscale" }) },
                        { label: "Set Google account…", run: () => setIdentity({ user: u, kind: "google" }) },
                        { label: "Set session limit…", run: () => setCap(u) },
                        u.id !== me.data?.id && { label: `Make ${u.role === "admin" ? "member" : "admin"}`, run: () => role.mutate({ id: u.id, role: u.role === "admin" ? "member" : "admin" }) },
                        u.id !== me.data?.id && { label: "Offboard…", danger: true, run: () => setLeaving(u.id) },
                      ]} />
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>}
      {cap && <CapModal user={cap} onClose={() => setCap(null)} />}
      {leaving && (
        <ConfirmModal title={`Offboard ${leaving}?`} action="Offboard" onClose={() => setLeaving(null)} run={() => offboard(leaving)}>
          This permanently deletes their sessions and credentials.
        </ConfirmModal>
      )}
      {identity && <IdentityModal user={identity.user} kind={identity.kind} onClose={() => setIdentity(null)} />}
      {open && <AddUserModal onClose={() => setOpen(false)} />}
    </Page>
  );
}
