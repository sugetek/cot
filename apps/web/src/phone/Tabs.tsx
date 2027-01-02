import type { ReactNode } from "react";
import { Link, useLocation, useNavigate } from "react-router";
import { ProjectIcon } from "../components/Projects";
import { ClockIcon, GearIcon, PromptIcon } from "../components/rows";
import { cx, StateDot } from "../components/ui";
import { useLocal } from "../lib/cloud";
import { projectNeeds, useHasProjects, useProjects } from "../lib/projects";
import { listed, useRunWaits, useSessions } from "../lib/sessions";
import { below } from "./Bar";

// The bar at the bottom of the first screens, one tab for each. What stands
// above the tabs, such as a message box, comes as children.
export function Tabs({ children }: { children?: ReactNode }) {
  const local = useLocal();
  const sessionWaits = listed(useSessions().data ?? []).some((s) => s.status === "waiting_permission");
  const runWaits = useRunWaits();
  const hasProjects = useHasProjects();
  const projectWaits = !!useProjects().data?.some(projectNeeds);
  const cls = "size-5.5";
  return (
    <div className="shrink-0 border-t border-line bg-canvas">
      {children}
      <nav aria-label="Main" className="flex px-3 py-1">
        <Tab to="/" label="Sessions" waits={sessionWaits} icon={<PromptIcon className={cls} />} />
        {!local && <Tab to="/automations" label="Automations" waits={runWaits} icon={<ClockIcon className={cls} />} />}
        {hasProjects && <Tab to="/projects" label="Projects" waits={projectWaits} icon={<ProjectIcon className={cls} />} />}
        <Tab to="/settings" label="Settings" icon={<GearIcon className={cls} />} />
      </nav>
    </div>
  );
}

// The sessions stay below the other tabs in the history, however often one
// switches: the phone's own Back leads there, and from there out of Cot.
function Tab({ to, label, waits, icon }: { to: string; label: string; waits?: boolean; icon: ReactNode }) {
  const nav = useNavigate();
  const { pathname, state } = useLocation();
  const on = pathname === to;
  const home = pathname === "/";
  const overHome = (state as { up?: string } | null)?.up === "/";
  const dot = waits && !on;
  return (
    <Link to={to} replace={!home} state={home || overHome ? below("/").state : null}
      aria-label={dot ? `${label}: needs approval` : label} aria-current={on ? "page" : undefined}
      className="group flex h-12 flex-1 items-center justify-center rounded-control"
      onClick={(e) => { if (on) e.preventDefault(); else if (to === "/" && overHome) { e.preventDefault(); nav(-1); } }}>
      <span className={cx("relative grid h-10 w-16 place-items-center rounded-pill transition-colors duration-150", on ? "bg-selected text-ink" : "text-ink-soft group-active:bg-fill-hover")}>
        {icon}
        {dot && <span className="absolute top-1.5 right-3.5 flex"><StateDot waiting /></span>}
      </span>
    </Link>
  );
}
