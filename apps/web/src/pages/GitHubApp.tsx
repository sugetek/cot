import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import type { GitHubAppStatus, GitHubInstallation } from "../lib/api";
import { useShared } from "../lib/cloud";
import { BrandIcon } from "../components/BrandIcon";
import { Badge, Button, Card, Caution, ConfirmModal, CopyButton, cx, ErrorText, Field, inputCls, LoadError, Page, RowMenu, SectionTitle, Spinner, textareaCls, textLinkCls, useToast } from "../components/ui";

function Row({ label, hint, children }: { label: string; hint?: ReactNode; children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3.5">
      <div className="min-w-0">
        <div className="text-label">{label}</div>
        {hint && <div className="text-caption text-ink-soft">{hint}</div>}
      </div>
      <div className="flex items-center gap-2">{children}</div>
    </div>
  );
}

function ManualConnect({ onSaved }: { onSaved: () => void }) {
  const shared = useShared();
  const [appID, setAppID] = useState("");
  const [pem, setPem] = useState("");
  const [webhookSecret, setWebhookSecret] = useState("");
  const save = useMutation({
    mutationFn: () => shared.put<GitHubAppStatus>("/github-app", {
      app_id: Number(appID),
      private_key: pem,
      webhook_secret: webhookSecret.trim() || undefined,
    }),
    onSuccess: () => { setAppID(""); setPem(""); setWebhookSecret(""); onSaved(); },
  });
  return (
    <details className="rounded-tile bg-raised px-4 py-3 shadow-hairline">
      <summary className="cursor-pointer text-label phone:min-h-11">Connect an existing app</summary>
      <form className="mt-4 space-y-4" onSubmit={(e) => { e.preventDefault(); save.mutate(); }}>
        <Field label="App ID">
          <input className={cx(inputCls, "font-mono")} inputMode="numeric" value={appID} onChange={(e) => setAppID(e.target.value)} placeholder="123456" />
        </Field>
        <Field label="Private key" hint="Paste the PEM file or pick it from disk.">
          <div className="space-y-2">
            <textarea className={cx(textareaCls, "min-h-28 font-mono text-code-small")} spellCheck={false}
              placeholder="-----BEGIN RSA PRIVATE KEY-----" value={pem} onChange={(e) => setPem(e.target.value)} />
            <input type="file" accept=".pem,text/plain" aria-label="Choose PEM file" className="block text-caption text-ink-soft"
              onChange={(e) => {
                const f = e.target.files?.[0];
                if (f) void f.text().then(setPem);
              }} />
          </div>
        </Field>
        <Field label="Webhook secret" hint="Enables shared organization webhooks for automations.">
          <input type="password" autoComplete="off" className={inputCls} value={webhookSecret} onChange={(e) => setWebhookSecret(e.target.value)} />
        </Field>
        <ErrorText error={save.error} />
        <div className="flex justify-end">
          <Button type="submit" variant="secondary" busy={save.isPending} disabled={!Number(appID) || !pem.trim()}>Connect app</Button>
        </div>
      </form>
    </details>
  );
}

function InstallationPicker({ currentID, onPick }: { currentID?: number; onPick: (id: number) => void }) {
  const shared = useShared();
  const q = useQuery({ queryKey: shared.key("github-app-installations"), queryFn: () => shared.get<GitHubInstallation[]>("/github-app/installations") });
  if (!q.data || q.data.length <= 1) return null;
  return (
    <section>
      <SectionTitle>Installations</SectionTitle>
      <Card className="divide-y divide-line">
        {q.data.map((inst) => (
          <div key={inst.id} className="flex items-center justify-between gap-3 px-4 py-3">
            <div className="min-w-0">
              <div className="text-label">{inst.account.login}</div>
              <div className="text-caption text-ink-soft">{inst.account.type} · {inst.repository_selection === "all" ? "All repositories" : "Selected repositories"}</div>
            </div>
            {inst.id === currentID ? <Badge status="ok" tone="success">Active</Badge> : (
              <Button size="sm" onClick={() => onPick(inst.id)}>Use this</Button>
            )}
          </div>
        ))}
      </Card>
    </section>
  );
}

export function GitHubAppPage() {
  const shared = useShared();
  const qc = useQueryClient();
  const toast = useToast();
  const q = useQuery({ queryKey: shared.key("github-app"), queryFn: () => shared.get<GitHubAppStatus>("/github-app") });
  const [org, setOrg] = useState("");
  const [removing, setRemoving] = useState(false);

  const refresh = () => {
    qc.invalidateQueries({ queryKey: shared.key("github-app") });
    qc.invalidateQueries({ queryKey: shared.key("github-app-installations") });
    qc.invalidateQueries({ queryKey: shared.key("auth") });
  };

  const manifest = useMutation({
    mutationFn: () => shared.post<{ start_url: string }>("/github-app/manifest", { org }),
    onSuccess: (res) => {
      // Only the server itself has the page that goes on to GitHub.
      const there = shared.page(res.start_url);
      if (there) window.open(there, "_blank", "noopener");
      else window.location.assign(res.start_url);
    },
  });

  const sync = useMutation({
    mutationFn: (installation_id: number) => shared.post<GitHubAppStatus>("/github-app/sync", { installation_id }),
    onSuccess: (st) => {
      refresh();
      toast(st.installed ? `Connected to ${st.account_login}` : "Not installed on GitHub yet");
    },
  });

  const st = q.data;

  return (
    <Page title="GitHub App" subtitle="One organization install gives every user GitHub access.">
      {q.isLoading && <Spinner />}
      <LoadError what="The GitHub App" error={q.error} retry={q.refetch} />
      {st && !st.configured && (
        <div className="space-y-6">
          <Card className="space-y-4 p-4">
            <div className="flex items-start gap-3">
              <BrandIcon id="gh" name="GitHub" size="lg" />
              <div className="min-w-0">
                <h2 className="text-title">Create a GitHub App</h2>
                <p className="text-ink-soft">Sets permissions, webhook and credentials automatically.</p>
              </div>
            </div>
            {!st.webhook_url && (
              <Caution>Start cotd with <code className="rounded-code bg-fill px-1.5 py-0.5 font-mono text-code-small">--public-url</code> or <code className="rounded-code bg-fill px-1.5 py-0.5 font-mono text-code-small">--hooks-url</code> to enable webhooks.</Caution>
            )}
            <form className="space-y-4" onSubmit={(e) => { e.preventDefault(); manifest.mutate(); }}>
              <Field label="Organization" hint="Leave blank for your personal account.">
                <input className={inputCls} value={org} onChange={(e) => setOrg(e.target.value)} placeholder="acme" autoCapitalize="off" spellCheck={false} />
              </Field>
              <ErrorText error={manifest.error} />
              <div className="flex justify-end">
                <Button type="submit" variant="primary" busy={manifest.isPending}>Create GitHub App</Button>
              </div>
            </form>
          </Card>
          <ManualConnect onSaved={() => { refresh(); toast("GitHub App connected"); }} />
        </div>
      )}

      {st && st.configured && !st.installed && (
        <div className="space-y-6">
          <Card className="space-y-4 p-4">
            <div className="flex items-center gap-3">
              <BrandIcon id="gh" name="GitHub" />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <h2 className="text-title">{st.app_name || "GitHub App"}</h2>
                  <Badge status="expired" tone="warning">Not installed</Badge>
                </div>
                <p className="text-caption text-ink-soft">App ID {st.app_id}</p>
              </div>
              <RowMenu label="More for GitHub App" items={[{ label: "Disconnect…", danger: true, run: () => setRemoving(true) }]} />
            </div>
            <p className="text-ink-soft">Install the app on your organization to grant repository access.</p>
            <ErrorText error={sync.error} />
            <div className="flex flex-wrap items-center gap-2">
              {st.install_url && (
                <a href={st.install_url} {...(shared.cloud && { target: "_blank", rel: "noreferrer" })} className="inline-flex h-8 phone:h-11 items-center rounded-control bg-action px-3.5 text-label text-on-action transition hover:opacity-90">
                  Install on GitHub
                </a>
              )}
              <Button busy={sync.isPending} onClick={() => sync.mutate(0)}>Check installation</Button>
            </div>
          </Card>
          <InstallationPicker currentID={st.installation_id} onPick={(id) => sync.mutate(id)} />
        </div>
      )}

      {st && st.configured && st.installed && (
        <div className="space-y-6">
          <Card className="divide-y divide-line">
            <div className="flex items-center gap-3 px-4 py-3.5">
              <BrandIcon id="gh" name="GitHub" />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <h2 className="text-title">{st.app_name || "GitHub App"}</h2>
                  <Badge status="ok" tone="success">Connected</Badge>
                </div>
                <p className="truncate text-caption text-ink-soft">{st.account_login} · App ID {st.app_id}</p>
              </div>
              <RowMenu label="More for GitHub App" items={[
                { label: "Check again", disabled: sync.isPending, run: () => sync.mutate(st.installation_id || 0) },
                { label: "Disconnect…", danger: true, run: () => setRemoving(true) },
              ]} />
            </div>
            <Row label="Organization" hint="Users without a personal token access its repositories.">
              <span className="text-ink-soft">{st.account_login}</span>
              {st.configure_url && (
                <a href={st.configure_url} target="_blank" rel="noreferrer" className={textLinkCls}>Manage repositories</a>
              )}
            </Row>
            {st.bot_name && (
              <Row label="Bot identity" hint="Used for commits when a user has no personal token.">
                <code className="font-mono text-code-small text-ink-soft">{st.bot_name}</code>
              </Row>
            )}
            <Row label="Webhook" hint="Delivers organization events to matching GitHub automations.">
              {st.webhook_enabled ? <Badge status="ok" tone="success">Active</Badge> : <Badge status="unverified" tone="neutral">Off</Badge>}
            </Row>
            {st.webhook_url && (
              <div className="flex items-center gap-2 px-4 py-3">
                <code className="min-w-0 flex-1 truncate font-mono text-code-small text-ink-soft">{st.webhook_url}</code>
                <CopyButton text={() => st.webhook_url!} label="Copy URL" />
              </div>
            )}
          </Card>
          <ErrorText error={sync.error} />
          <InstallationPicker currentID={st.installation_id} onPick={(id) => sync.mutate(id)} />
        </div>
      )}

      {removing && (
        <ConfirmModal title="Disconnect GitHub App?" action="Disconnect" onClose={() => setRemoving(false)}
          run={() => shared.del("/github-app").then(() => { refresh(); toast("GitHub App disconnected"); })}>
          Users without a personal token lose GitHub access. Running sessions stop reaching GitHub.
        </ConfirmModal>
      )}
    </Page>
  );
}
