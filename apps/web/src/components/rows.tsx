// A row of the session's details: an icon, then what it is or does.
export const rowCls = "flex min-h-8 w-full items-center gap-2.5 rounded-control px-2 text-left text-body transition-colors duration-150 enabled:hover:bg-fill [a&]:hover:bg-fill disabled:opacity-60";

// The same for a figure, which can have a second line.
export const usageRowCls = "flex min-h-8 items-center gap-2.5 px-2 py-1 text-body";

const icon = { className: "size-4 shrink-0 text-ink-soft", viewBox: "0 0 16 16", fill: "none", stroke: "currentColor", strokeWidth: 1.3, strokeLinecap: "round", strokeLinejoin: "round", "aria-hidden": true } as const;

export function CloudIcon() {
  return <svg {...icon}><path d="M4.5 12.5a2.8 2.8 0 0 1-.3-5.6 4 4 0 0 1 7.7.6 2.5 2.5 0 0 1 0 5z" /></svg>;
}

export function LaptopIcon() {
  return <svg {...icon}><path d="M3.5 3.5h9a.8.8 0 0 1 .8.8v5.9H2.7V4.3a.8.8 0 0 1 .8-.8zM1.3 12.5h13.4" /></svg>;
}

// Whether a session works on this computer or on a server.
export function PlaceIcon({ cloud }: { cloud: boolean }) {
  return <span role="img" aria-label={cloud ? "In the cloud" : "On this computer"} className="flex shrink-0">{cloud ? <CloudIcon /> : <LaptopIcon />}</span>;
}

export function BoxIcon() {
  return <svg {...icon}><path d="M8 1.8 13.5 4.8v6.4L8 14.2 2.5 11.2V4.8z" /><path d="M2.5 4.8 8 7.8l5.5-3M8 7.8v6.4" /></svg>;
}

export function RepoIcon() {
  return <svg {...icon}><path d="M2 4.5a1 1 0 0 1 1-1h3l1.5 1.5H13a1 1 0 0 1 1 1V12a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1z" /></svg>;
}

export function BranchIcon({ className }: { className?: string }) {
  return <svg {...icon} className={className ?? icon.className}><circle cx="4.5" cy="3.5" r="1.5" /><circle cx="4.5" cy="12.5" r="1.5" /><circle cx="11.5" cy="5" r="1.5" /><path d="M4.5 5v6M11.5 6.5c0 2.5-3 2.5-5 3.2-1.2.4-2 .8-2 1.3" /></svg>;
}

export function ForkIcon() {
  return <svg {...icon}><circle cx="4" cy="3.5" r="1.5" /><circle cx="12" cy="3.5" r="1.5" /><circle cx="8" cy="12.5" r="1.5" /><path d="M4 5v1.2c0 1 .8 1.8 1.8 1.8h4.4c1 0 1.8-.8 1.8-1.8V5M8 8v3" /></svg>;
}

export function GaugeIcon() {
  return <svg {...icon}><path d="M3.4 12.5a6 6 0 1 1 9.2 0M8 9l2.5-3" /></svg>;
}

export function DiffIcon() {
  return <svg {...icon}><path d="M4.5 2.5h5l3 3v8h-8z" /><path d="M6.5 7h3M8 5.5v3M6.5 11h3" /></svg>;
}

export function SlidersIcon() {
  return <svg {...icon}><path d="M2 5h5M11 5h3M2 11h3M9 11h5" /><circle cx="9" cy="5" r="1.7" /><circle cx="7" cy="11" r="1.7" /></svg>;
}
