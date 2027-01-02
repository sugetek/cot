import { Fragment, useMemo, useState, type ReactNode } from "react";
import { Navigate, Route, Routes, useLocation, useParams } from "react-router";
import { cx, PageSlots } from "../components/ui";
import { useLocal } from "../lib/cloud";
import { useMe } from "../lib/hooks";
import { AutomationEditor, AutomationPage, AutomationsPage } from "../pages/Automations";
import { SettingsPage, settingsLink, settingsSections } from "../pages/Settings";
import { NewProjectPage, ProjectSettingsPage, ProjectsPage } from "../pages/Projects";
import { Back, Bar } from "./Bar";
import { Home } from "./Home";
import { usePhoneFrame } from "./layout";
import { OverviewScreen, ProjectScreen } from "./Project";
import { SessionScreen } from "./Session";
import { LinkRow } from "./Sheet";
import { Tabs } from "./Tabs";

// The phone layout: one screen at a time, each with one bar on top, tabs
// under the first ones, and everything else in sheets from the bottom. It
// shares its parts, data and addresses with the desktop layout, and none of
// its arrangement.
export function PhoneApp() {
  usePhoneFrame();
  return (
    <div className="fixed inset-x-0 top-(--app-top) flex h-(--app-height) flex-col pt-[env(safe-area-inset-top)] pr-[env(safe-area-inset-right)] pb-(--safe-bottom) pl-[env(safe-area-inset-left)]" data-testid="phone">
      {/* Screens laid over another one fill this, not the padding around it. */}
      <div className="relative flex min-h-0 flex-1 flex-col">
        <Routes>
          <Route path="/" element={<Home />} />
          <Route path="/sessions/:id" element={<SessionScreen />} />
          {["changes", "files", "terminal", "preview", "plan"].map((p) => <Route key={p} path={`/sessions/:id/${p}`} element={<SessionScreen />} />)}
          <Route path="/projects" element={<Under><ProjectsPage /></Under>} />
          <Route path="/projects/new" element={<Under up="/projects"><NewProjectPage /></Under>} />
          <Route path="/projects/:id" element={<ProjectScreen />} />
          <Route path="/projects/:id/overview" element={<OverviewScreen />} />
          <Route path="/projects/:id/threads/:thread" element={<FullThread />} />
          <Route path="/projects/:id/settings" element={<ProjectSettings />} />
          <Route path="/automations" element={<Under><AutomationsPage /></Under>} />
          <Route path="/automations/new" element={<Under up="/automations"><AutomationEditor key="new" /></Under>} />
          <Route path="/automations/:id" element={<Under up="/automations"><AutomationPage /></Under>} />
          <Route path="/automations/:id/edit" element={<EditAutomation />} />
          <Route path="/settings" element={<SettingsHome />} />
          <Route path="/settings/:section" element={<Under up="/settings"><SettingsPage /></Under>} />
          <Route path="/settings/:section/:item" element={<SettingsItem />} />
          {["environments", "credentials", "secrets", "users", "audit"].map((p) => <Route key={p} path={`/${p}`} element={<Moved section={p} />} />)}
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
      </div>
    </div>
  );
}

// The pages that moved into Settings keep their old addresses, query included.
function Moved({ section }: { section: string }) {
  return <Navigate to={settingsLink(section) + useLocation().search} replace />;
}

// A page that the layouts share: it puts its title and its button into the bar.
// One with nothing above it is a tab.
function Under({ up, children }: { up?: string; children: ReactNode }) {
  const [title, setTitle] = useState<HTMLElement | null>(null);
  const [actions, setActions] = useState<HTMLElement | null>(null);
  const slots = useMemo(() => ({ title, actions }), [title, actions]);
  return (
    <>
      <Bar className={up ? undefined : "pl-4"}>
        {up && <Back to={up} />}
        <h1 ref={setTitle} className={cx("min-w-0 flex-1 truncate", up ? "text-title" : "text-heading")} />
        <div ref={setActions} className="flex shrink-0 items-center gap-1 pr-1 pl-2" />
      </Bar>
      <main className="min-h-0 flex-1"><PageSlots.Provider value={slots}>{children}</PageSlots.Provider></main>
      {!up && <Tabs />}
    </>
  );
}

const useSections = () => settingsSections(useMe().data?.role === "admin", useLocal());

function SettingsItem() {
  return <Under up={settingsLink(useParams().section!)}><SettingsPage /></Under>;
}

function ProjectSettings() {
  return <Under up={`/projects/${useParams().id}`}><ProjectSettingsPage /></Under>;
}

// Beside its project there is no room for a thread here.
function FullThread() {
  const { id, thread } = useParams();
  return <Navigate to={`/sessions/${thread}`} state={{ up: `/projects/${id}` }} replace />;
}

function EditAutomation() {
  return <Under up={`/automations/${useParams().id}`}><AutomationEditor key="edit" /></Under>;
}

function SettingsHome() {
  const sections = useSections();
  return (
    <>
      <Bar className="pl-4">
        <h1 className="text-heading">Settings</h1>
      </Bar>
      <nav aria-label="Settings sections" className="min-h-0 flex-1 overflow-y-auto px-1 py-2">
        {sections.map((s, i) => (
          <Fragment key={s.id}>
            {s.group && s.group !== sections[i - 1]?.group && <h2 className="px-3 pt-4 pb-1 text-caption font-medium text-ink-soft">{s.group}</h2>}
            <LinkRow to={settingsLink(s.id)} up="/settings" label={s.label} />
          </Fragment>
        ))}
      </nav>
      <Tabs />
    </>
  );
}
