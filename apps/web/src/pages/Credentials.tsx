import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useLocation, useNavigate } from "react-router";
import type { AuthStatus, HarnessOptions } from "../lib/api";
import { useShared } from "../lib/cloud";
import { BrandIcon } from "../components/BrandIcon";
import { PlanMeters, useResets } from "../components/PlanLimits";
import { Terminal } from "../components/Terminal";
import { modelChoices, useAgents } from "../components/Options";
import { Badge, barCls, Button, quietSelectCls, ConfirmModal, ErrorText, Inline, inputCls, Modal, Page, Spinner, timeAgo, useToast, LoadError, RowMenu, SectionTitle } from "../components/ui";

type Conn = NonNullable<AuthStatus["connection"]>;

const statusText: Record<string, string> = { ok: "Connected", unverified: "Not checked yet", expired: "Expired", error: "Rejected" };
const tone = { ok: "success", unverified: "neutral", expired: "warning", error: "danger" } as const;
const broken = (c: Conn) => c.status === "expired" || c.status === "error";

// One line: whose it is and whether it works.
function meta(h: AuthStatus, c: Conn) {
  if (c.strategy === "github_app") {
    return c.account_label ? `${c.account_label} · organization app` : "Organization app";
  }
  const fix = "Reconnect it";
  const parts = [c.account_label];
  if (c.status === "expired") parts.push(`${fix} to keep using it`);
  else if (c.status === "error") parts.push(`It was rejected the last time it was used. ${fix}`);
  else if (c.status === "ok" && c.last_verified_at) parts.push(`last used ${timeAgo(c.last_verified_at)}`);
  else {
    if (c.updated_at) parts.push(`added ${timeAgo(c.updated_at)}`);
    if (c.status === "unverified") parts.push(h.id === "gh" ? "checked when you next pick a repository" : h.checkable ? "" : h.acp_command ? "checked when the agent next uses it" : "checked when a tool next uses it");
  }
  const s = parts.filter(Boolean).join(" · ");
  return c.account_label ? s : s.charAt(0).toUpperCase() + s.slice(1); // an account keeps its own case
}

// How to connect: the provider's own instructions, its sign-in, and a token field.
export function ConnectModal({ h, replace, signIn, onClose }: { h: AuthStatus; replace?: boolean; signIn: () => void; onClose: () => void }) {
  const shared = useShared();
  const qc = useQueryClient();
  const toast = useToast();
  const [token, setToken] = useState("");
  const save = useMutation({
    mutationFn: () => shared.put(`/auth/${h.id}/token`, { token }),
    onSuccess: () => { qc.invalidateQueries({ queryKey: shared.key("auth") }); toast(`${h.display_name} connected`); onClose(); },
  });
  const tokenBased = h.strategy === "env_token";
  return (
    <Modal title={replace ? `Replace the ${h.display_name} token` : `Connect ${h.display_name}`} onClose={onClose}>
      <div className="space-y-4">
        <div className="flex gap-3">
          <BrandIcon id={h.id} name={h.display_name} size="lg" />
          <p className="min-w-0 text-ink-soft"><Inline text={h.login_hint ?? ""} /></p>
        </div>
        {h.login_cmd && !replace && <Button variant="primary" className="w-full" data-autofocus onClick={signIn}>Sign in</Button>}
        {tokenBased && (
          <form className="space-y-2" onSubmit={(e) => { e.preventDefault(); save.mutate(); }}>
            {h.login_cmd && !replace && <p className="text-caption text-ink-soft">Or paste a token</p>}
            <input type="password" autoComplete="off" aria-label="Token" className={inputCls} placeholder={h.login_cmd ? "Paste token" : "Paste API key"} value={token} onChange={(e) => setToken(e.target.value)} />
            {h.inject && <p className="text-caption text-ink-soft">Sessions get a stand-in and never see the real one.</p>}
            <ErrorText error={save.error} />
            <div className="flex justify-end gap-2">
              <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
              <Button type="submit" variant={h.login_cmd && !replace ? "secondary" : "primary"} busy={save.isPending} disabled={!token.trim()}>Save</Button>
            </div>
          </form>
        )}
      </div>
    </Modal>
  );
}

function Row({ h, c, signIn, replace }: { h: AuthStatus; c: Conn; signIn: () => void; replace: () => void }) {
  const shared = useShared();
  const qc = useQueryClient();
  const toast = useToast();
  const [removing, setRemoving] = useState(false);
  const tokenBased = h.strategy === "env_token";
  const check = useMutation({
    mutationFn: () => shared.post<{ status: string }>(`/auth/${h.id}/check`, {}),
    onSuccess: (c) => { qc.invalidateQueries({ queryKey: shared.key("auth") }); toast(c.status === "ok" ? `${h.display_name} works` : `${h.display_name} was rejected`, c.status === "ok" ? "info" : "error"); },
    onError: (e) => toast(e instanceof Error ? e.message : String(e), "error"),
  });
  return (
    <div className="flex items-center gap-3 px-3.5 py-2.75 not-first:shadow-[inset_0_1px_0_var(--color-line)]">
      <BrandIcon id={h.id} name={h.display_name} />
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="text-title">{h.display_name}</h2>
          <Badge status={c.status} tone={tone[c.status as keyof typeof tone]}>{statusText[c.status]}</Badge>
        </div>
        <p className="truncate text-caption text-ink-soft">{meta(h, c)}</p>
        <PlanMeters a={h} className="mt-1" />
      </div>
      {/* Only a broken one asks for it; otherwise it waits in the menu. */}
      {broken(c) && <Button size="sm" variant="primary" onClick={h.login_cmd ? signIn : replace}>Reconnect</Button>}
      <RowMenu label={`More for ${h.display_name}`} items={c.strategy === "github_app" ? [
        { label: "Use personal token…", run: replace },
      ] : [
        !broken(c) && { label: "Reconnect", run: h.login_cmd ? signIn : replace },
        h.checkable && { label: "Check again", disabled: check.isPending, run: () => check.mutate() },
        tokenBased && !!h.login_cmd && { label: "Replace token…", run: replace },
        { label: "Disconnect…", danger: true, run: () => setRemoving(true) },
      ]} />
      {removing && (
        <ConfirmModal title={`Disconnect ${h.display_name}?`} action="Disconnect" onClose={() => setRemoving(false)}
          run={() => shared.del(`/auth/${h.id}`).then(() => qc.invalidateQueries({ queryKey: shared.key("auth") }))}>
          This deletes the credential from your vault. Sessions can no longer use it.
        </ConfirmModal>
      )}
    </div>
  );
}

// The agent's own sign-in, on a temporary machine that Cot deletes after it.
function SignIn({ h, onClose }: { h: AuthStatus; onClose: () => void }) {
  const shared = useShared();
  const qc = useQueryClient();
  const toast = useToast();
  return (
    <div className="flex h-full flex-col">
      <div data-tauri-drag-region="deep" className={barCls}>
        <h1 className="text-title">Sign in to {h.display_name}</h1>
        <span className="text-ink-soft">Open the link, sign in, and paste any code back here.</span>
        <div className="ml-auto"><Button size="sm" variant="ghost" onClick={onClose}>Close</Button></div>
      </div>
      <div className="min-h-0 flex-1">
        <Terminal kind="login" name={h.id} onExit={(code) => {
          qc.invalidateQueries({ queryKey: shared.key("auth") });
          if (code === 0) { toast(`Signed in to ${h.display_name}`); onClose(); }
        }} />
      </div>
    </div>
  );
}

export function CredentialsPage() {
  const shared = useShared();
  const q = useQuery({ queryKey: shared.key("auth"), queryFn: () => shared.get<AuthStatus[]>("/auth") });
  useResets(q.data);
  const [signingIn, setSigningIn] = useState<AuthStatus | null>(null);
  const [connecting, setConnecting] = useState<{ h: AuthStatus; replace?: boolean } | null>(null);
  // The first page sends its "Sign in" here, and gets the user back after it.
  const nav = useNavigate();
  const wanted = (useLocation().state as { signIn?: string } | null)?.signIn;
  const first = wanted && q.data?.find((h) => h.id === wanted);
  if (first) return <SignIn h={first} onClose={() => nav(-1)} />;
  if (signingIn) return <SignIn h={signingIn} onClose={() => setSigningIn(null)} />;
  const all = q.data ?? [];
  // What needs fixing comes first.
  const connected = all.filter((h) => h.connection).sort((a, b) => Number(broken(b.connection!)) - Number(broken(a.connection!)));
  const rest = all.filter((h) => !h.connection);
  return (
    <Page title="Credentials" subtitle="Logins and keys that only your own sessions use.">
      {q.isLoading && <Spinner />}
      <LoadError what="The credentials" error={q.error} retry={q.refetch} />
      {connected.length > 0 && (
        <div className="rounded-tile bg-raised shadow-hairline">
          {connected.map((h) => (
            <Row key={h.id} h={h} c={h.connection!} signIn={() => setSigningIn(h)} replace={() => setConnecting({ h, replace: true })} />
          ))}
        </div>
      )}
      {rest.length > 0 && [
        { name: "Agents", title: connected.length ? "Add an agent" : "Connect an agent", list: rest.filter((h) => h.acp_command) },
        { name: "Keys and tools", title: connected.length ? "Add a key or tool" : "Connect a key or tool", list: rest.filter((h) => !h.acp_command) },
      ].map((g) => g.list.length > 0 && (
        <section key={g.name}>
          <SectionTitle className="mt-6">{g.title}</SectionTitle>
          <div className="flex flex-wrap gap-2">
            {g.list.map((h) => (
              <button key={h.id} type="button" onClick={() => setConnecting({ h })}
                className="inline-flex items-center gap-2.5 rounded-tile bg-raised py-1.5 pr-3 pl-1.5 text-label shadow-hairline transition-shadow duration-150 hover:shadow-float">
                <BrandIcon id={h.id} name={h.display_name} size="sm" />
                {h.display_name}
                {h.optional && <span className="text-caption font-normal text-ink-soft" title={`${h.display_name} also works with the keys above`}>not required</span>}
                <span aria-hidden className="text-ink-soft">+</span>
              </button>
            ))}
          </div>
        </section>
      ))}
      {!q.isLoading && <Fallback />}
      {connecting && (
        <ConnectModal h={connecting.h} replace={connecting.replace} onClose={() => setConnecting(null)}
          signIn={() => { setSigningIn(connecting.h); setConnecting(null); }} />
      )}
    </Page>
  );
}

type FallbackAgent = { id: string; config?: Record<string, string> };
// on: continue with agents; off: wait, keeping the list for later.
type FallbackSetting = { on: boolean; agents: FallbackAgent[] };

// Which agents continue a session when its agent's plan limit runs out, and
// on which model.
function Fallback() {
  const shared = useShared();
  const qc = useQueryClient();
  const toast = useToast();
  const { all, ready, limit, loading } = useAgents();
  const q = useQuery({ queryKey: shared.key("fallback"), queryFn: () => shared.get<FallbackSetting>("/fallback") });
  // The models of agents the user has run; others start on their own default.
  const known = useQuery({ queryKey: shared.key("harness-options"), queryFn: () => shared.get<HarnessOptions>("/harness-options") });
  const save = useMutation({
    mutationFn: (f: FallbackSetting) => shared.put<FallbackSetting>("/fallback", f),
    onSuccess: (f) => qc.setQueryData(shared.key("fallback"), f),
    onError: (e) => toast((e as Error).message, "error"),
  });
  if (q.isLoading || loading) return null;
  // With one agent there is nothing to continue with.
  if (!q.data?.on && ready.filter((h) => h.strategy !== "none").length < 2) return null;
  const cur = (save.isPending ? save.variables : q.data) ?? { on: false, agents: [] };
  const list = cur.agents;
  const continuing = cur.on;
  const saveList = (agents: FallbackAgent[]) => save.mutate({ on: true, agents });
  const name = (id: string) => all.find((h) => h.id === id)?.display_name ?? id;
  const addable = ready.filter((h) => !list.some((f) => f.id === h.id));
  const move = (i: number, by: number) => {
    const next = list.slice();
    [next[i], next[i + by]] = [next[i + by], next[i]];
    saveList(next);
  };
  const iconCls = "grid size-7 phone:size-11 place-items-center rounded-code text-ink-soft transition-colors duration-150 enabled:hover:bg-fill enabled:hover:text-ink disabled:opacity-30";
  return (
    <section className="mt-8" aria-labelledby="fallback-title">
      <SectionTitle id="fallback-title" hint="Switch agents when a plan limit is used up.">When a limit runs out</SectionTitle>
      <ErrorText error={q.error} />
      <div className="space-y-2">
        <label className="flex items-center gap-2">
          <input type="radio" name="fallback" checked={!continuing} disabled={save.isPending} onChange={() => save.mutate({ on: false, agents: list })} />
          Wait for the limit to reset
        </label>
        <label className="flex items-center gap-2">
          <input type="radio" name="fallback" checked={continuing} disabled={save.isPending} onChange={() => save.mutate({ on: true, agents: list })} />
          Continue with, in this order:
        </label>
      </div>
      {continuing && (
        <div className="mt-2 ml-6 max-w-lg">
          {list.length > 0 && (
            <ol className="mb-2 rounded-tile bg-raised shadow-hairline">
              {list.map((f, i) => {
                const id = f.id;
                const signedIn = ready.some((h) => h.id === id);
                const { out, note } = limit(id);
                const models = modelChoices(known.data?.[id]?.config);
                const model = models && f.config?.[models.id];
                const setModel = (v: string) => saveList(list.map((x) => x === f ? { id, config: v ? { [models!.id]: v } : undefined } : x));
                return (
                  <li key={id} className="flex items-center gap-2.5 border-b border-line py-1.5 pr-1.5 pl-3 last:border-b-0">
                    <span className="w-4 text-caption text-ink-soft tabular-nums">{i + 1}.</span>
                    <BrandIcon id={id} name={name(id)} size="sm" />
                    <span className="min-w-0 flex-1 truncate">{name(id)}</span>
                    {!signedIn ? <span className="text-caption text-warning-text">Not signed in</span>
                      : out && <span className="text-caption text-danger-text">{note}</span>}
                    {models && (
                      <select aria-label={`Model of ${name(id)}`} className={quietSelectCls} value={model ?? ""} disabled={save.isPending} onChange={(e) => setModel(e.target.value)}>
                        <option value="">Default model</option>
                        {models.choices.map((c) => <option key={c.value} value={c.value}>{c.name}</option>)}
                        {model && !models.choices.some((c) => c.value === model) && <option value={model}>{model}</option>}
                      </select>
                    )}
                    <button type="button" className={iconCls} aria-label={`Move ${name(id)} up`} disabled={i === 0 || save.isPending} onClick={() => move(i, -1)}>↑</button>
                    <button type="button" className={iconCls} aria-label={`Move ${name(id)} down`} disabled={i === list.length - 1 || save.isPending} onClick={() => move(i, 1)}>↓</button>
                    <button type="button" className={iconCls} aria-label={`Remove ${name(id)}`} disabled={save.isPending} onClick={() => saveList(list.filter((x) => x !== f))}>✕</button>
                  </li>
                );
              })}
            </ol>
          )}
          {addable.length > 0 ? (
            <select aria-label="Add an agent" className={inputCls.replace("w-full", "w-auto")} value="" disabled={save.isPending}
              onChange={(e) => e.target.value && saveList([...list, { id: e.target.value }])}>
              <option value="">+ Add an agent</option>
              {addable.map((h) => <option key={h.id} value={h.id}>{h.display_name}</option>)}
            </select>
          ) : list.length === 0 && <p className="text-caption text-ink-soft">Sign in to another agent above first.</p>}
        </div>
      )}
    </section>
  );
}
