import { NewProjectPage, ProjectPage, ProjectSettingsPage, ProjectsPage } from "./pages/Projects";
import { AutomationEditor, AutomationPage, AutomationsPage } from "./pages/Automations";
import { useEffect, useRef, useState } from "react";
import { Link, Navigate, Route, Routes, useLocation, useMatch } from "react-router";
import { notifications, syncPush, useAlerts, useCredentialAlerts, useNotificationTaps } from "./lib/alerts";
import { runCommand, tip, useCommands, useShortcut } from "./lib/keys";
import { useLocal } from "./lib/cloud";
import { useMe } from "./lib/hooks";
import { usePhone } from "./phone/layout";
import { PhoneApp } from "./phone/App";
import { Button, cx, errorMessage, floatCls, Panel, Spinner, StateDot, Tooltips } from "./components/ui";
import { Keyboard } from "./components/Keyboard";
import { Lost } from "./components/Lost";
import { NewSessionPage } from "./pages/NewSession";
import { useProjects } from "./lib/projects";
import { useRunWaits, useSessions } from "./lib/sessions";
import { SessionList, SessionPage } from "./pages/Session";
import { SignInPage } from "./pages/SignIn";
import { DevSwitcher, rememberPage, SettingsNav, SettingsPage, settingsLink } from "./pages/Settings";

function GearIcon() {
  return (
    <svg viewBox="0 0 16 16" className="size-4" fill="none" stroke="currentColor" strokeWidth="1.3" aria-hidden>
      <path d="M12.76 6.82 L14.23 7.06 L14.23 8.94 L12.76 9.18 L12.20 10.53 L13.07 11.74 L11.74 13.07 L10.53 12.20 L9.18 12.76 L8.94 14.23 L7.06 14.23 L6.82 12.76 L5.47 12.20 L4.26 13.07 L2.93 11.74 L3.80 10.53 L3.24 9.18 L1.77 8.94 L1.77 7.06 L3.24 6.82 L3.80 5.47 L2.93 4.26 L4.26 2.93 L5.47 3.80 L6.82 3.24 L7.06 1.77 L8.94 1.77 L9.18 3.24 L10.53 3.80 L11.74 2.93 L13.07 4.26 L12.20 5.47Z" strokeLinejoin="round" />
      <circle cx="8" cy="8" r="2" />
    </svg>
  );
}

function SidebarIcon() {
  return (
    <svg viewBox="0 0 16 16" className="size-4" fill="none" stroke="currentColor" strokeWidth="1.3" aria-hidden>
      <rect x="2" y="2.5" width="12" height="11" rx="2" />
      <path d="M6 2.5v11" />
    </svg>
  );
}

function SearchIcon() {
  return (
    <svg viewBox="0 0 16 16" className="size-4" fill="none" stroke="currentColor" strokeWidth="1.3" aria-hidden>
      <circle cx="7" cy="7" r="4.5" />
      <path d="M10.5 10.5 14 14" strokeLinecap="round" />
    </svg>
  );
}

function ClockIcon() {
  return (
    <svg viewBox="0 0 16 16" className="size-4" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" aria-hidden>
      <circle cx="8" cy="8" r="5.5" />
      <path d="M8 5v3l2 1.5" />
    </svg>
  );
}

function ComposeIcon() {
  return (
    <svg viewBox="0 0 16 16" className="size-4" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
      <path d="M8 3H4a1.5 1.5 0 0 0-1.5 1.5V12A1.5 1.5 0 0 0 4 13.5h7.5A1.5 1.5 0 0 0 13 12V8" />
      <path d="M12.2 2.3a1.1 1.1 0 0 1 1.55 1.55L8.3 9.3l-2.1.55.55-2.1z" />
    </svg>
  );
}

const iconButtonCls = "grid size-8 shrink-0 place-items-center rounded-control text-ink-soft transition-colors duration-150 hover:bg-fill hover:text-ink";

export function Logo() {
  return (
    <div className="flex items-center gap-2">
      <img src="/favicon.svg" alt="" className="size-6" />
      <span className="text-title">Cot</span>
    </div>
  );
}

// The pages that moved into Settings keep their old addresses, query included.
function Moved({ section }: { section: string }) {
  return <Navigate to={settingsLink(section) + useLocation().search} replace />;
}

// Signed in: follow all sessions, whatever page is open.
function Alerts() {
  const open = useMatch("/sessions/:id/*")?.params.id;
  const project = useMatch("/projects/:id/*")?.params.id;
  const beside = useMatch("/projects/:id/threads/:thread")?.params.thread;
  const talk = useProjects().data?.find((p) => p.id === project)?.session_id;
  useAlerts(useSessions().data, open ?? talk, beside);
  useCredentialAlerts();
  useNotificationTaps();
  useEffect(() => { if (notifications.choice !== "off") syncPush(); }, []);
  return null;
}

const RAIL = "cot.sidebar";

export function App() {
  const me = useMe();
  const phone = usePhone();
  const loc = useLocation();
  const inSettings = loc.pathname.startsWith("/settings");
  useEffect(() => { if (!inSettings) rememberPage(loc.pathname + loc.search); }, [inSettings, loc.pathname, loc.search]);
  // Each new try starts out as loading: stay on the page that says what is wrong.
  const unreachable = useRef(false);
  if (me.error || me.data) unreachable.current = !me.data && me.error?.status !== 401 && me.error?.status !== 403;
  if (me.isLoading && !unreachable.current) {
    return (
      <div data-tauri-drag-region className="flex h-full items-center justify-center text-ink-soft">
        <Spinner />
      </div>
    );
  }
  if (me.error?.code === "signin") return <SignInPage logo={<Logo />} />;
  if (unreachable.current) {
    return (
      <div data-tauri-drag-region className="flex h-full items-center justify-center p-4">
        <Panel className="max-w-lg p-7">
          <Logo />
          <h1 className="mt-6 text-display">Cot is not reachable</h1>
          <p className="mt-4">It may be starting again, or the connection is down. <span className="text-ink-soft">This page keeps trying.</span></p>
          {me.error && me.error.code !== "unreachable" && <p className="mt-2 text-ink-soft">{errorMessage(me.error)}</p>}
          <Button variant="primary" className="mt-5" busy={me.isFetching} onClick={() => me.refetch()}>Try again</Button>
        </Panel>
      </div>
    );
  }
  if (me.error?.status === 401 || me.error?.status === 403) {
    return (
      <div data-tauri-drag-region className="flex h-full items-center justify-center p-4">
        <Panel className="max-w-lg p-7">
          <Logo />
          <h1 className="mt-6 text-display">You are not signed in to this Cot</h1>
          <p className="mt-4">{me.error.message}</p>
          {location.hostname !== "localhost" && location.hostname !== "127.0.0.1" ? (
            <p className="mt-3 text-ink-soft">Over Tailscale, Cot recognizes the account of your device.</p>
          ) : <>
          <p className="mt-3 text-ink-soft">
            Open Cot as your user on this machine, or tunnel to it:
          </p>
          <pre className="mt-3 overflow-x-auto rounded-tile bg-machine px-3 py-2.5 text-code text-machine-ink shadow-machine">ssh -L 7780:127.0.0.1:7780 you@host</pre>
          </>}
          <DevSwitcher />
        </Panel>
      </div>
    );
  }
  return (
    <>
      <Alerts />
      <Lost />
      <Keyboard />
      <Tooltips />
      {phone ? <PhoneApp /> : <DesktopApp />}
    </>
  );
}

// Wide windows: the sidebar beside the page. Phones have a layout of their
// own, in src/phone.
function DesktopApp() {
  const u = useMe().data!;
  const local = useLocal();
  const loc = useLocation();
  const inSettings = loc.pathname.startsWith("/settings");
  const runWaits = useRunWaits();
  const open = useMatch("/sessions/:id/*")?.params.id;
  const inRun = !!useSessions().data?.find((s) => s.id === open)?.automation_id;
  const [hidden, setHidden] = useState(() => localStorage.getItem(RAIL) === "hidden");
  useEffect(() => localStorage.setItem(RAIL, hidden ? "hidden" : "shown"), [hidden]);
  const sidebar = () => setHidden(!hidden);
  useShortcut("sidebar", sidebar);
  useCommands([{ id: "sidebar", label: hidden ? "Show the sidebar" : "Hide the sidebar", group: "Appearance", keys: "sidebar", run: sidebar }]);

  return (
    // Empty space moves the window in the Mac app.
    <div data-tauri-drag-region data-rail={hidden ? "hidden" : "shown"} className="flex h-full">
      {open && (
        <button type="button" className={cx(floatCls, "sr-only focus-visible:not-sr-only focus-visible:fixed focus-visible:top-2 focus-visible:left-2 focus-visible:z-50 focus-visible:px-3 focus-visible:py-1.5")}
          onClick={() => document.querySelector<HTMLElement>("textarea[aria-label=Message]")?.focus()}>Skip to message</button>
      )}
      {/* Stays in the corner whether the sidebar is shown or not; in the Mac
          app, beside the window buttons. */}
      <div data-tauri-drag-region className="fixed top-2.5 left-2.5 z-20 flex titlebar:left-[84px]">
        <button type="button" className={iconButtonCls} aria-label={hidden ? "Show the sidebar" : "Hide the sidebar"} aria-expanded={!hidden}
          {...tip(hidden ? "Show the sidebar" : "Hide the sidebar", "sidebar")} onClick={() => setHidden(!hidden)}>
          <SidebarIcon />
        </button>
        {hidden && (
          <button type="button" className={iconButtonCls} aria-label="Search" {...tip("Search and commands", "palette")}
            onClick={() => runCommand("palette")}>
            <SearchIcon />
          </button>
        )}
      </div>
      {/* A column of its own; its top row leaves room for the corner's button. */}
      <aside data-tauri-drag-region className={cx("min-h-0 w-68 shrink-0 flex-col border-r border-line bg-ground px-2 pb-2", hidden ? "hidden" : "flex")}>
        <div data-tauri-drag-region="deep" className="flex h-13 shrink-0 items-center pl-10 titlebar:pl-[116px]">
          <span className="text-title">Cot</span>
        </div>
        {inSettings ? <SettingsNav /> : (
          <>
            <div className="mb-1 flex items-center">
              <button type="button" {...tip("Search and commands", "palette")} onClick={() => runCommand("palette")}
                className="flex h-8 min-w-0 flex-1 items-center gap-2.5 rounded-control px-2 text-left text-ink-soft transition-colors duration-150 hover:bg-fill hover:text-ink">
                <SearchIcon />Search
              </button>
              <Link to="/" aria-label="New session" {...tip("New session", "newSession")} className={cx(iconButtonCls, loc.pathname === "/" && "bg-fill text-ink")}>
                <ComposeIcon />
              </Link>
            </div>
            <SessionList />
          </>
        )}
        <nav aria-label="Pages" className="flex shrink-0 items-center gap-1 pt-1.5">
          <Link to={settingsLink("general")} data-testid="me" title={u.display_name || u.id} aria-label="Settings" {...tip("Settings", "settings")}
            className={cx(iconButtonCls, inSettings && "bg-fill text-ink")}>
            <GearIcon />
          </Link>
          {!local && <Link to="/automations" aria-label={runWaits ? "Automations: a run needs approval" : "Automations"} {...tip(runWaits ? "Automations: a run needs approval" : "Automations")}
            className={cx(iconButtonCls, "relative", (inRun || loc.pathname.startsWith("/automations")) && "bg-fill text-ink")}>
            <ClockIcon />
            {runWaits && <span className="absolute top-1 right-1 flex" data-testid="run-waits"><StateDot waiting /></span>}
          </Link>}
        </nav>
      </aside>
      <main className="lit min-h-0 min-w-0 flex-1">
        <Routes>
          <Route path="/" element={<NewSessionPage />} />
          <Route path="/sessions/:id" element={<SessionPage />} />
          <Route path="/sessions/:id/changes" element={<SessionPage />} />
          <Route path="/sessions/:id/files" element={<SessionPage />} />
          <Route path="/sessions/:id/terminal" element={<SessionPage />} />
          <Route path="/sessions/:id/preview" element={<SessionPage />} />
          <Route path="/sessions/:id/plan" element={<SessionPage />} />
          <Route path="/projects" element={<ProjectsPage />} />
          <Route path="/projects/new" element={<NewProjectPage />} />
          <Route path="/projects/:id" element={<ProjectPage />} />
          <Route path="/projects/:id/threads/:thread" element={<ProjectPage />} />
          <Route path="/projects/:id/settings" element={<ProjectSettingsPage />} />
          <Route path="/projects/:id/overview" element={<ProjectPage />} />
          <Route path="/automations" element={<AutomationsPage />} />
          <Route path="/automations/new" element={<AutomationEditor key="new" />} />
          <Route path="/automations/:id" element={<AutomationPage />} />
          <Route path="/automations/:id/edit" element={<AutomationEditor key="edit" />} />
          <Route path="/settings" element={<Navigate to={settingsLink("general")} replace />} />
          <Route path="/settings/:section" element={<SettingsPage />} />
          <Route path="/settings/:section/:item" element={<SettingsPage />} />
          {["environments", "credentials", "secrets", "users", "audit"].map((p) => (
            <Route key={p} path={`/${p}`} element={<Moved section={p} />} />
          ))}
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
      </main>
    </div>
  );
}
