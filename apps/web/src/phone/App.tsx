import type { ReactNode } from "react";
import { Navigate, Route, Routes, useLocation, useParams } from "react-router";
import { useLocal } from "../lib/cloud";
import { useMe } from "../lib/hooks";
import { AutomationEditor, AutomationsPage } from "../pages/Automations";
import { SettingsPage, settingsLink, settingsSections } from "../pages/Settings";
import { Back, Bar } from "./Bar";
import { Home } from "./Home";
import { usePhoneFrame } from "./layout";
import { SessionScreen } from "./Session";
import { LinkRow } from "./Sheet";

// The phone layout: one screen at a time, each with one bar on top, and
// everything else in sheets from the bottom. It shares its parts, data and
// addresses with the desktop layout, and none of its arrangement.
export function PhoneApp() {
  usePhoneFrame();
  return (
    <div className="lit fixed inset-x-0 top-(--app-top) flex h-(--app-height) flex-col" data-testid="phone">
      <Routes>
        <Route path="/" element={<Home />} />
        <Route path="/sessions/:id" element={<SessionScreen />} />
        {["changes", "files", "terminal", "preview", "plan"].map((p) => <Route key={p} path={`/sessions/:id/${p}`} element={<SessionScreen />} />)}
        <Route path="/automations" element={<Under up="/" label="Sessions"><AutomationsPage /></Under>} />
        <Route path="/automations/:id" element={<Under up="/automations" label="Automations"><AutomationEditor /></Under>} />
        <Route path="/settings" element={<SettingsHome />} />
        <Route path="/settings/:section" element={<Under up="/settings" label="Settings"><SettingsPage /></Under>} />
        <Route path="/settings/:section/:item" element={<SettingsItem />} />
        {["environments", "credentials", "secrets", "users", "audit"].map((p) => <Route key={p} path={`/${p}`} element={<Moved section={p} />} />)}
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </div>
  );
}

// The pages that moved into Settings keep their old addresses, query included.
function Moved({ section }: { section: string }) {
  return <Navigate to={settingsLink(section) + useLocation().search} replace />;
}

// A page with a title of its own: the bar only leads back.
function Under({ up, label, children }: { up: string; label: string; children: ReactNode }) {
  return (
    <>
      <Bar><Back to={up} label={label} /></Bar>
      <main className="min-h-0 flex-1">{children}</main>
    </>
  );
}

const useSections = () => settingsSections(useMe().data?.role === "admin", useLocal());

function SettingsItem() {
  const { section = "" } = useParams();
  return <Under up={settingsLink(section)} label={useSections().find((s) => s.id === section)?.label ?? "Settings"}><SettingsPage /></Under>;
}

function SettingsHome() {
  const sections = useSections();
  return (
    <>
      <Bar>
        <Back to="/" />
        <h1 className="text-title">Settings</h1>
      </Bar>
      <nav aria-label="Settings sections" className="min-h-0 flex-1 overflow-y-auto px-1 py-2">
        {sections.map((s) => <LinkRow key={s.id} to={settingsLink(s.id)} up="/settings" label={s.label} />)}
      </nav>
    </>
  );
}
