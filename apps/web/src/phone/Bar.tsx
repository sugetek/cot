import { useState, type ReactNode } from "react";
import { Link, useLocation, useNavigate } from "react-router";
import { PanelSlot } from "../components/SidePanel";
import { cx } from "../components/ui";

const icon = { className: "size-5.5", viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", strokeWidth: 1.7, strokeLinecap: "round", strokeLinejoin: "round", "aria-hidden": true } as const;

export const BackIcon = () => <svg {...icon}><path d="m14 6-6 6 6 6" /></svg>;
export const SearchIcon = () => <svg {...icon}><circle cx="11" cy="11" r="6" /><path d="m20 20-4.500-4.500" /></svg>;
export const PlusIcon = () => <svg {...icon}><path d="M12 5v14M5 12h14" /></svg>;
export const DownIcon = () => <svg {...icon}><path d="M12 5v14M6 13l6 6 6-6" /></svg>;
export const MoreIcon = () => <svg {...icon} strokeWidth={3}><path d="M5 12h.01M12 12h.01M19 12h.01" /></svg>;

export const iconCls = "grid size-11 shrink-0 place-items-center rounded-control text-ink-medium transition-colors duration-150 active:bg-fill-hover";

// The one bar at the top of every screen. In a narrow window of the Mac app it
// is also the title bar.
export function Bar({ children, className }: { children: ReactNode; className?: string }) {
  return <header data-tauri-drag-region="deep" className={cx("flex h-14 shrink-0 items-center border-b border-line bg-canvas px-1 titlebar:pl-[78px]", className)}>{children}</header>;
}

// Opens a screen below the one at `up`, which Back then returns to.
export const below = (up: string) => ({ state: { up } });

// One level up. Coming from there it goes back in the history, so that the
// phone's own Back does not return here; else, as after a tap on a
// notification, it takes this screen's place.
export function Back({ to, label }: { to: string; label?: string }) {
  const nav = useNavigate();
  const state = useLocation().state as { up?: string } | null;
  return (
    <Link to={to} replace aria-label={label ? undefined : "Back"} className={label ? "flex h-11 items-center gap-0.5 rounded-control pr-3 pl-2 text-title active:bg-fill-hover" : iconCls}
      onClick={(e) => { if (state?.up === to) { e.preventDefault(); nav(-1); } }}>
      <BackIcon />{label}
    </Link>
  );
}

// A project opens from both lists.
export function BackFromProject() {
  const state = useLocation().state as { up?: string } | null;
  return <Back to={state?.up === "/" ? "/" : "/projects"} />;
}

// A screen over a session. The panel in it puts its controls into the bar.
export function Panel({ up, title, sub, children }: { up: string; title: string; sub: string; children: ReactNode }) {
  const [slot, setSlot] = useState<HTMLElement | null>(null);
  return (
    <>
      <Bar>
        <Back to={up} />
        <div className="min-w-0 flex-1">
          <h1 className="truncate text-title">{title}</h1>
          <p className="truncate text-caption text-ink-soft">{sub}</p>
        </div>
        <div ref={setSlot} className="flex shrink-0 items-center gap-1 pl-2 whitespace-nowrap" />
      </Bar>
      <div className="min-h-0 flex-1"><PanelSlot.Provider value={slot}>{children}</PanelSlot.Provider></div>
    </>
  );
}
