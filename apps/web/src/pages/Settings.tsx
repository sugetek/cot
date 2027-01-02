import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState, type ReactNode } from "react";
import { Link, Navigate, NavLink, useParams } from "react-router";
import { notifications, syncPush, type NotifyChoice } from "../lib/alerts";
import { devUser, type AutoMode, type GitHubAppStatus } from "../lib/api";
import { hostOf, SideContext, thisComputer, useCloud, useCloudTrouble, useLinked, useLocal, useShared, useUser } from "../lib/cloud";
import { useUIConfig } from "../lib/hooks";
import { useAutoMode } from "../lib/modes";
import { setThemeChoice, themeChoice, type ThemeChoice } from "../lib/theme";
import { Button, Card, cx, ErrorText, inputCls, Kbd, Modal, Page, pillSelectCls, SectionTitle, Spinner, useToast, textLinkCls, upLinkCls } from "../components/ui";
import { runCommand, shortcuts } from "../lib/keys";
import { usePhone } from "../phone/layout";
import { AuditPage } from "./Audit";
import { CloudPage } from "./Cloud";
import { CredentialsPage } from "./Credentials";
import { EnvironmentsPage } from "./Environments";
import { GitHubAppPage } from "./GitHubApp";
import { SecretsPage } from "./Secrets";
import { McpServersPage } from "./McpServers";
import { MemoryPage } from "./Memory";
import { SkillsPage } from "./Skills";
import { RunnersPage } from "./Runners";
import { StoragePage } from "./Storage";
import { UsersPage } from "./Users";
import { signOut } from "./SignIn";

// Settings is a screen of its own: the sidebar lists its sections in place of
// the sessions, and Back returns to the page that was open before.
export const settingsLink = (section: string) => `/settings/${section}`;

const returnKey = "cot.settings.return";
// rememberPage keeps the last page outside Settings, for Back (also after a reload).
export function rememberPage(path: string) {
  sessionStorage.setItem(returnKey, path);
}

const icon = (d: ReactNode) => (
  <svg viewBox="0 0 16 16" className="size-4 flex-none" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" aria-hidden>{d}</svg>
);
const icons: Record<string, ReactNode> = {
  general: icon(<><path d="M2.5 4.5h6M11.5 4.5h2M2.5 11.5h2M7.5 11.5h6" /><circle cx="10" cy="4.5" r="1.5" /><circle cx="6" cy="11.5" r="1.5" /></>),
  cloud: icon(<path d="M4.5 12.5a2.8 2.8 0 0 1-.3-5.6 4 4 0 0 1 7.7.6 2.5 2.5 0 0 1 0 5z" />),
  local: icon(<><rect x="3" y="3.5" width="10" height="7" rx="1" /><path d="M1.5 12.8h13" /></>),
  credentials: icon(<><circle cx="5.5" cy="10.5" r="3" /><path d="M7.6 8.4 13.5 2.5M11.5 4.5l1.5 1.5M10 6l1.2 1.2" /></>),
  secrets: icon(<><rect x="3" y="7" width="10" height="7" rx="1.5" /><path d="M5.5 7V5a2.5 2.5 0 0 1 5 0v2" /></>),
  memory: icon(<path d="M4 2.5h8v11L8 10.8 4 13.5z" />),
  skills: icon(<path d="M8 4.2C6.6 3 4.6 2.6 2.5 2.8v9.5c2.1-.2 4.1.2 5.5 1.4 1.4-1.2 3.4-1.6 5.5-1.4V2.8c-2.1-.2-4.1.2-5.5 1.4zM8 4.2v9.5" />),
  mcp: icon(<><path d="M6 2.5v3M10 2.5v3M4.5 5.5h7v2.5a3.5 3.5 0 0 1-7 0z" /><path d="M8 11.5v2" /></>),
  environments: icon(<><path d="M8 1.8 13.5 4.8v6.4L8 14.2 2.5 11.2V4.8z" /><path d="M2.5 4.8 8 7.8l5.5-3M8 7.8v6.4" /></>),
  storage: icon(<><ellipse cx="8" cy="4" rx="5" ry="2" /><path d="M3 4v8c0 1.1 2.2 2 5 2s5-.9 5-2V4M3 8c0 1.1 2.2 2 5 2s5-.9 5-2" /></>),
  server: icon(<><circle cx="8" cy="8" r="5.8" /><path d="M2.2 8h11.6M8 2.2c3.4 3.4 3.4 8.2 0 11.6M8 2.2c-3.4 3.4-3.4 8.2 0 11.6" /></>),
  users: icon(<><circle cx="6" cy="5.5" r="2.5" /><path d="M1.8 13.5a4.2 4.2 0 0 1 8.4 0M10.5 3.2a2.5 2.5 0 0 1 0 4.6M12 9.6a4.2 4.2 0 0 1 2.2 3.9" /></>),
  runners: icon(<><rect x="2.5" y="3" width="11" height="4" rx="1" /><rect x="2.5" y="9" width="11" height="4" rx="1" /><path d="M5 5h.01M5 11h.01" strokeWidth="2" /></>),
  "github-app": icon(<><circle cx="5" cy="4" r="1.5" /><circle cx="11" cy="4" r="1.5" /><circle cx="5" cy="12" r="1.5" /><path d="M5 5.5v5M11 5.5c0 2.5-6 2-6 5" /></>),
  audit: icon(<><path d="M5.5 4h8M5.5 8h8M5.5 12h8" /><path d="M2.5 4h.01M2.5 8h.01M2.5 12h.01" strokeWidth="2" /></>),
};

type Section = { id: string; label: string; page: () => ReactNode };
type Group = { title?: string; items: Section[] };

// The settings of a server. What counts for everyone on it is under Team,
// which only admins get.
function serverSections(admin: boolean): Group[] {
  return [
    { items: [
      { id: "general", label: "General", page: () => <GeneralSettings /> },
      { id: "credentials", label: "Credentials", page: () => <CredentialsPage /> },
      { id: "secrets", label: "Secrets", page: () => <SecretsPage /> },
      { id: "memory", label: "Memory", page: () => <MemoryPage /> },
      { id: "skills", label: "Skills", page: () => <SkillsPage /> },
      { id: "mcp", label: "MCP servers", page: () => <McpServersPage /> },
    ] },
    { items: [
      { id: "environments", label: "Environments", page: () => <EnvironmentsPage /> },
      { id: "storage", label: "Storage", page: () => <StoragePage /> },
    ] },
    ...(admin ? [{ title: "Team", items: [
      { id: "server", label: "Server", page: () => <ServerSettings /> },
      { id: "users", label: "Users", page: () => <UsersPage /> },
      { id: "runners", label: "Runners", page: () => <RunnersPage /> },
      { id: "github-app", label: "GitHub App", page: () => <GitHubAppPage /> },
      { id: "audit", label: "Audit log", page: () => <AuditPage /> },
    ] }] : []),
  ];
}

// What only the user's own computer has. There are no sandboxes, and agents
// use the logins and skills they have there.
const computerSections: { items: Section[] } = { items: [
  { id: "cloud", label: "Cloud", page: () => <CloudPage up={<UpToGeneral />} /> },
  { id: "local", label: "Local sessions", page: () => <LocalSettings /> },
] };
const ofComputer = (id?: string) => computerSections.items.some((s) => s.id === id);

// On the user's own computer, the settings are those of the connected server.
// What only the computer has is then reached from General.
// loading is only until the first answer, or none: the open page asks again.
function useSections(): { groups: Group[]; hidden: Section[]; linked: boolean; loading: boolean } {
  const local = useLocal();
  const linked = useLinked();
  const cloud = useCloud();
  const user = useUser(linked ? "cloud" : "here");
  const server = serverSections(user.data?.role === "admin");
  const groups = !local || linked ? server : [{ items: [server[0].items[0], ...computerSections.items] }];
  return { groups, hidden: local && linked ? computerSections.items : [], linked, loading: local && (!cloud.isFetched || !user.isFetched) };
}

const named = (groups: Group[]) => groups.flatMap((g) => g.items.map(({ id, label }) => ({ id, label, group: g.title })));
// For the phone.
export const useSettingsSections = () => named(useSections().groups);
// For the command palette.
export function useAllSettings() {
  const { groups, hidden } = useSections();
  return named([...groups, { items: hidden }]);
}

// Where a text that names "Settings → …" leads: in a session of this computer,
// its secrets are not the server's.
export function useSettingsTo() {
  const { cloud } = useShared();
  const local = useLocal();
  return (name: string) => (name === "Local sessions" ? settingsLink("local") : local && !cloud && name === "Secrets" ? localLink("secrets") : settingsLink(name.toLowerCase()));
}

function BackIcon() {
  return icon(<path d="M13 8H3.5M7.5 3.5 3 8l4.5 4.5" />);
}

// The sidebar while Settings is open.
export function SettingsNav() {
  const { groups } = useSections();
  return (
    <div data-tauri-drag-region className="flex min-h-0 flex-1 flex-col">
      <Link to={sessionStorage.getItem(returnKey) ?? "/"}
        className="flex h-8 items-center gap-2.5 rounded-control px-2 text-ink-soft transition-colors duration-150 hover:bg-fill hover:text-ink">
        <BackIcon />Back
      </Link>
      <h1 className="mt-3 mb-1.5 px-2 text-caption font-medium text-ink-soft">Settings</h1>
      <nav aria-label="Settings sections" className="min-h-0 flex-1 overflow-y-auto">
        {groups.map((g, i) => (
          <div key={i} className={cx("flex flex-col gap-0.5", i > 0 && "mt-2 border-t border-line pt-2")}>
            {g.title && <h2 className="px-2 pt-1 pb-0.5 text-caption font-medium text-ink-soft">{g.title}</h2>}
            {g.items.map((s) => (
              <NavLink key={s.id} to={settingsLink(s.id)}
                className={({ isActive }) => cx("flex h-8 items-center gap-2.5 rounded-control px-2 transition-colors duration-150", isActive ? "bg-selected text-ink" : "text-ink-medium hover:bg-fill hover:text-ink")}>
                {icons[s.id]}{s.label}
              </NavLink>
            ))}
          </div>
        ))}
      </nav>
    </div>
  );
}

// The open section; a member asking for an admin one gets General.
export function SettingsPage() {
  const id = useParams().section;
  const { groups, hidden, linked, loading } = useSections();
  const ui = useUIConfig();
  if (ui.isLoading) return null;
  const s = [...groups.flatMap((g) => g.items), ...hidden].find((s) => s.id === id);
  // Until the server has answered, its sections may not all be known.
  if (loading && !ofComputer(id)) return <div className="p-7"><Spinner /></div>;
  if (!s) return <Navigate to={settingsLink("general")} replace />;
  return <SideContext.Provider key={s.id} value={linked && !ofComputer(id) ? "cloud" : "here"}>{s.page()}</SideContext.Provider>;
}

// One setting: what it is on the left, its control on the right.
function Row({ label, hint, children }: { label: string; hint?: ReactNode; children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3.5">
      <div className="min-w-0 flex-1 basis-60">
        <div className="text-label">{label}</div>
        {hint && <p className="mt-0.5 text-caption text-ink-soft">{hint}</p>}
      </div>
      <div className="min-w-0 max-w-full break-words">{children}</div>
    </div>
  );
}

// Who checks what agents without an auto mode of their own ask for in Auto
// mode, for everyone. Nobody does until an admin chooses, as the messages and
// commands go to that company, and the admin's key pays.
function AutoModeRow() {
  const qc = useQueryClient();
  const toast = useToast();
  const shared = useShared();
  const local = useLocal() && !shared.cloud;
  const auto = useAutoMode();
  const save = useMutation({
    mutationFn: (provider: string) => shared.put<AutoMode>("/auto-mode", { provider }),
    onSuccess: (m) => { qc.setQueryData(shared.key("auto-mode"), m); toast(m.provider ? "Decision model is on" : "Decision model is off"); },
    onError: (e) => toast((e as Error).message, "error"),
  });
  if (!auto?.editable) return null;
  const chosen = auto.providers.find((p) => p.id === auto.provider);
  // Of the agents that run on this computer, only some Claude models need it.
  const what = local ? "For Claude models that lack an Auto mode." : "Gives Grok Build, Antigravity and OpenCode Auto mode.";
  const lacking = auto.set_by ? undefined : auto.providers.find((p) => !p.connected && (p === chosen || !auto.providers.some((x) => x.connected)));
  const add = lacking && (local ? <Link className={textLinkCls} to={localLink("secrets")}>Save it as {lacking.key_name}</Link> : <Link className={textLinkCls} to={settingsLink("credentials")}>Add it</Link>);
  return (
    <Row label="Decision model" hint={lacking ? <>{what} Needs your {lacking.credential_name}. {add}</>
      : chosen && !auto.available ? `${auto.set_by}'s ${chosen.credential_name} no longer works for this. Turn it off, then on with yours.`
      : local ? `${what} Sees messages and commands.`
      : `For everyone, with ${chosen && auto.set_by ? `${auto.set_by}'s` : "your"} ${(chosen ?? auto.providers[0])?.credential_name}. Sees messages and commands.`}>
      <select aria-label="Decision model" className={pillSelectCls} disabled={save.isPending} value={save.isPending ? save.variables : auto.provider} onChange={(e) => save.mutate(e.target.value)}>
        <option value="">Off</option>
        {auto.providers.map((p) => <option key={p.id} value={p.id} disabled={!p.connected && p !== chosen}>{p.name}</option>)}
      </select>
    </Row>
  );
}

function ThemeSelect() {
  const [choice, setChoice] = useState(themeChoice);
  return (
    <select aria-label="Theme" className={pillSelectCls} value={choice}
      onChange={(e) => {
        setThemeChoice(e.target.value as ThemeChoice);
        setChoice(e.target.value as ThemeChoice);
      }}>
      <option value="system">System</option>
      <option value="light">Light</option>
      <option value="dark">Dark</option>
    </select>
  );
}

function NotifySelect() {
  const [choice, setChoice] = useState(notifications.choice);
  const [blocked, setBlocked] = useState(notifications.blocked);
  const [closed, setClosed] = useState(false); // also while Cot is closed
  useEffect(() => { if (choice !== "off") syncPush().then(setClosed); }, []); // eslint-disable-line
  const hint = notifications.needsInstall ? "Tap Share, then Add to Home Screen, and open Cot from there."
    : blocked ? "Your browser blocks them. Allow them in its settings."
    : choice !== "off" && closed ? "In this browser, also while Cot is closed."
    : choice !== "off" ? "In this browser, while Cot is open in it."
    : "In this browser, when a session finishes, fails or needs approval.";
  return (
    <Row label="Notifications" hint={hint}>
      <select aria-label="Notifications" className={pillSelectCls} value={choice} disabled={blocked}
        onChange={async (e) => {
          setChoice(await notifications.set(e.target.value as NotifyChoice));
          setBlocked(notifications.blocked);
          setClosed(await syncPush());
        }}>
        <option value="off">Off</option>
        <option value="all">All</option>
        <option value="needs">Only approvals</option>
      </select>
    </Row>
  );
}

// Dev builds only: act as another user, to try multi-user flows on one account.
export function DevSwitcher() {
  const qc = useQueryClient();
  const cfg = useUIConfig();
  if (!cfg.data?.dev) return null;
  return (
    <label className="block text-caption text-ink-soft">
      Dev build: act as
      <input
        defaultValue={devUser.get()}
        placeholder="(your unix user)"
        className={cx(inputCls, "mt-1")}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            devUser.set((e.target as HTMLInputElement).value.trim());
            qc.clear();
            location.assign("/");
          }
        }}
      />
    </label>
  );
}

type UpdateStatus = {
  version: string;
  latest?: string;
  url?: string;
  available: boolean;
  can_update: boolean;
  command?: string;
  updating?: string;
  error?: string;
};

// Admins: the version of Cot, and an update when a newer release is out.
function VersionRow() {
  const shared = useShared();
  const qc = useQueryClient();
  const toast = useToast();
  const [confirm, setConfirm] = useState(false);
  const [check, setCheck] = useState(false);
  const start = useMutation({
    mutationFn: () => shared.post<UpdateStatus>("/system/update"),
    onSuccess: (d) => { qc.setQueryData(shared.key("update", check), d); setConfirm(false); },
  });
  const q = useQuery({
    queryKey: shared.key("update", check),
    queryFn: () => shared.get<UpdateStatus>(`/system/update${check ? "?check=1" : ""}`),
    // While cotd restarts into the new version, ask until it answers with it.
    refetchInterval: (q) => (q.state.data?.updating ? 3000 : false),
    retry: () => !!start.data?.updating,
  });
  const st = q.data;
  const done = !!st && !st.updating && !!start.data?.updating && st.version === start.data.updating;
  useEffect(() => {
    if (done) { toast(`Updated to ${st!.version}`); setTimeout(() => location.reload(), 800); }
  }, [done]);
  if (!st) return null;
  const source = !/^v\d+\.\d+\.\d+$/.test(st.version);
  const hint = st.updating ? `Updating to ${st.updating}. Cot restarts in a minute or two.`
    : source ? "Built from source: update it with git."
    : st.error ? st.error
    : st.available ? <>{st.latest} is out{st.url && <>: <a className={textLinkCls} href={st.url} target="_blank" rel="noreferrer">what's new</a></>}.{!st.can_update && " On the machine that runs Cot, run:"}</>
    : "Up to date.";
  return (
    <>
      <Row label={`Version ${st.version}`} hint={hint}>
        {st.updating ? <Spinner />
          : st.available && st.can_update ? <Button size="sm" variant="primary" onClick={() => setConfirm(true)}>Update to {st.latest}</Button>
          : !source && <Button size="sm" busy={q.isFetching} onClick={() => (check ? q.refetch() : setCheck(true))}>Check again</Button>}
      </Row>
      {st.available && !st.can_update && st.command && (
        <div className="px-4 pb-3.5">
          <pre className="overflow-x-auto rounded-tile bg-machine px-3 py-2.5 text-code text-machine-ink shadow-machine">{st.command}</pre>
        </div>
      )}
      {confirm && (
        <Modal title={`Update Cot to ${st.latest}?`} onClose={() => setConfirm(false)}>
          <div className="space-y-4">
            <p>Cot restarts in a minute or two. Sessions keep running.</p>
            <ErrorText error={start.error} />
            <div className="flex justify-end gap-2">
              <Button variant="ghost" data-autofocus onClick={() => setConfirm(false)}>Cancel</Button>
              <Button variant="primary" busy={start.isPending} onClick={() => start.mutate()}>Update</Button>
            </div>
          </div>
        </Modal>
      )}
    </>
  );
}

function RunningRow() {
  const shared = useShared();
  const q = useQuery({ queryKey: shared.key("quota"), queryFn: () => shared.get<{ running: number; max_running: number }>("/quota") });
  if (!q.data) return null;
  const { running, max_running: max } = q.data;
  return (
    <Row label="Running sessions" hint={max ? "At the limit, Cot pauses your longest-idle session." : "No limit."}>
      <span className="text-ink-soft">{max ? `${running} of ${max}` : running}</span>
    </Row>
  );
}

function ServerSettings() {
  return (
    <Page title="Server">
      <Card className="divide-y divide-line">
        <AutoModeRow />
        <VersionRow />
      </Card>
    </Page>
  );
}

// With a server connected, General is the way to the computer's own pages.
function UpToGeneral() {
  return useLinked() ? <Link to={settingsLink("general")} className={upLinkCls}>General</Link> : null;
}

// Settings of the sessions that run on this computer.
const localPages: Record<string, { label: string; hint: string; page: (up: ReactNode) => ReactNode }> = {
  secrets: { label: "Secrets", hint: "Environment variables, such as API keys.", page: (up) => <SecretsPage up={up} /> },
  mcp: { label: "MCP servers", hint: "Tools for the agent from other services.", page: (up) => <McpServersPage up={up} /> },
  audit: { label: "Audit log", hint: "Security-relevant actions on this computer.", page: (up) => <AuditPage up={up} /> },
};
const localLink = (page: string) => `${settingsLink("local")}/${page}`;

function LocalSettings() {
  const page = localPages[useParams().item ?? ""];
  if (page) return <>{page.page(<Link to={settingsLink("local")} className={upLinkCls}>Local sessions</Link>)}</>;
  return (
    <Page title="Local sessions" up={<UpToGeneral />} subtitle="Sessions that work in folders of this computer.">
      <Card className="divide-y divide-line">
        <AutoModeRow />
        {Object.entries(localPages).map(([id, p]) => (
          <Row key={id} label={p.label} hint={p.hint}><Link className={cx(textLinkCls, "text-label")} aria-label={`Open ${p.label}`} to={localLink(id)}>Open</Link></Row>
        ))}
        <RunningRow />
      </Card>
    </Page>
  );
}

export function GeneralSettings() {
  const shared = useShared();
  const u = useUser().data;
  const trouble = useCloudTrouble();
  const local = useLocal();
  const phone = usePhone();
  const dev = useUIConfig().data?.dev;
  const ghApp = useQuery({ queryKey: shared.key("github-app"), queryFn: () => shared.get<GitHubAppStatus>("/github-app"), enabled: !local || shared.cloud }).data;
  const hasGit = !!(u?.git_name || u?.git_email);
  const botGit = !hasGit && ghApp?.installed ? ghApp.bot_name : undefined;
  return (
    <Page title="General">
      <div className="space-y-6">
        <Card className="divide-y divide-line">
          <Row label="Theme" hint="Only in this browser."><ThemeSelect /></Row>
          <NotifySelect />
          {local && <SideContext.Provider value="here"><VersionRow /></SideContext.Provider>}
          {!phone && <Row label="Keyboard shortcuts" hint={<>Hover over a button to see its key, or press <Kbd keys={shortcuts.palette.keys} />.</>}>
            <Button size="sm" onClick={() => runCommand("help")}>Show all</Button>
          </Row>}
        </Card>
        {shared.cloud && (
          <section>
            <SectionTitle>{thisComputer}</SectionTitle>
            <Card className="divide-y divide-line">
              <Row label="Cloud" hint={trouble ? <span className="text-warning-text">{trouble}</span> : "The server you are connected to."}><Link className={cx(textLinkCls, "text-label")} to={settingsLink("cloud")}>{hostOf(shared.page("") ?? "")}</Link></Row>
              <Row label="Local sessions" hint="Secrets and MCP servers for sessions on this computer."><Link className={cx(textLinkCls, "text-label")} aria-label="Open Local sessions" to={settingsLink("local")}>Open</Link></Row>
            </Card>
          </section>
        )}
        {u && (
          <section>
            <SectionTitle>Account</SectionTitle>
            <Card className="divide-y divide-line">
              <Row label="Signed in as" hint={u.role === "admin" ? "Admin: you manage users and see the audit log." : "Member."}>
                <span className="text-ink-soft">{u.display_name && u.display_name !== u.id ? `${u.display_name} (${u.id})` : u.id}</span>
              </Row>
              <Row label="Git identity" hint={hasGit ? "Commits in your sessions use it." : botGit ? "Uses the GitHub App bot." : "Connect GitHub to set the name on your commits."}>
                <span className="text-ink-soft">{hasGit ? `${u.git_name ?? ""} ${u.git_email ? `<${u.git_email}>` : ""}`.trim() : botGit ?? "Not set"}</span>
              </Row>
              {(!local || shared.cloud) && <RunningRow />}
              {u.signed_in && !shared.cloud && (
                <Row label="Sign out" hint="Only in this browser; your sessions keep running.">
                  <Button size="sm" onClick={() => signOut()}>Sign out</Button>
                </Row>
              )}
              {dev && !shared.cloud && <div className="px-4 py-3.5"><DevSwitcher /></div>}
            </Card>
          </section>
        )}
      </div>
    </Page>
  );
}
