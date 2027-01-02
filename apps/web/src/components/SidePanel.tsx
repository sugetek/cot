import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { cx, IconButton } from "./ui";

// The panel beside the chat. It is flat and takes the full height of the
// window, beside the session's header too; a line, which is also the handle,
// divides it from the chat. Its width is a share of the space, so that it
// suits every window, and is remembered. In full view, and where there is no
// room for both, it takes the space of the header and
// the chat too, and the chat floats over it.

// A panel's width as a share of the space, remembered under key.
function useShare(key: string, initial: number, min: number, max: number) {
  const limit = (pct: number) => Math.min(max, Math.max(min, pct));
  const [width, setWidth] = useState(() => limit(Number(localStorage.getItem(key)) || initial));
  useEffect(() => localStorage.setItem(key, width.toFixed(1)), [key, width]);
  return { width, initial, min, max, change: (to: (pct: number) => number) => setWidth((w) => limit(to(w))) };
}

// The page lays the panel out, so the width lives there.
export function useSidePanelWidth() {
  const share = useShare("cot.side-panel", 50, 25, 75);
  return {
    ...share,
    // A grid column: the share, wide enough for a panel's top row beside the
    // page's panel buttons over it, and leaving 22rem to the chat.
    column: `min(max(calc(var(--panel-buttons, 7rem) + 19rem), ${share.width.toFixed(1)}%), calc(100% - 22rem))`,
  };
}

// The same for a project's thread, beside the project's chat.
export function useThreadWidth() {
  const share = useShare("cot.thread-panel", 35, 20, 70);
  return { ...share, column: `min(max(20rem, ${share.width.toFixed(1)}%), calc(100% - 22rem))` };
}

// The line left of a panel, as its handle. The panel must be a positioned
// child of the grid that it shares.
export function ResizeHandle({ label, width, initial, min, max, change }: { label: string } & ReturnType<typeof useShare>) {
  return (
    <div role="separator" aria-orientation="vertical" aria-label={label} tabIndex={0}
      aria-valuenow={Math.round(width)} aria-valuemin={min} aria-valuemax={max} title="Drag to resize, double-click to reset"
      // Wider than the line, to be easy to grab.
      className="group absolute inset-y-0 -left-1.5 z-10 w-3 cursor-col-resize touch-none"
      onPointerDown={(e) => { if (e.button === 0) { e.preventDefault(); e.currentTarget.setPointerCapture(e.pointerId); } }}
      onPointerMove={(e) => {
        if (!e.currentTarget.hasPointerCapture(e.pointerId)) return;
        const box = e.currentTarget.parentElement!.parentElement!.getBoundingClientRect();
        change(() => ((box.right - e.clientX) / box.width) * 100);
      }}
      onDoubleClick={() => change(() => initial)}
      onKeyDown={(e) => {
        const step = e.key === "ArrowLeft" ? 2 : e.key === "ArrowRight" ? -2 : 0;
        if (step) { e.preventDefault(); change((w) => w + step); }
      }}>
      <span className="absolute top-1/2 left-1/2 h-8 w-0.75 -translate-1/2 rounded-pill bg-ink-soft opacity-0 transition-opacity duration-150 group-hover:opacity-100 group-focus-visible:opacity-100 group-active:opacity-100" />
    </div>
  );
}

// How the page shows its panel. toggle: none where the window leaves no choice.
export const PanelView = createContext<{ full: boolean; toggle?: () => void }>({ full: false });

export function SidePanel({ share, full, className, children }: {
  share: ReturnType<typeof useShare>;
  full: boolean;
  className?: string;
  children: ReactNode;
}) {
  return (
    <section data-side-panel className={cx("relative min-h-0 min-w-0 border-line bg-canvas", full ? "isolate pb-(--chat-space,4rem)" : "border-l", className)}>
      {!full && <ResizeHandle label="Resize side panel" {...share} />}
      {/* Lines its top row up with the header beside it. */}
      <div className="flex h-full flex-col pt-1 *:last:min-h-0 *:last:flex-1">{children}</div>
    </section>
  );
}

// The top row of a panel: its name, then its own controls, then the one for
// the full view. It leaves room on the right for the page's panel buttons, which
// sit over it. In full view it is the top of the window, as a header is.
// On a phone the title is in the top bar already, and the controls go there.
export const PanelSlot = createContext<HTMLElement | null | undefined>(undefined);

export function PanelBar({ title, children }: { title: string; children?: ReactNode }) {
  const slot = useContext(PanelSlot);
  const { full, toggle } = useContext(PanelView);
  if (slot !== undefined) return slot && createPortal(children, slot);
  return (
    <div data-tauri-drag-region={full ? "deep" : undefined} className={cx("flex min-h-11 flex-nowrap items-center gap-1 py-1.5 pr-[calc(var(--panel-buttons,7rem)+1rem)] pl-4 whitespace-nowrap", full && "railless:pl-[84px] edge:pl-[158px]")}>
      <div className="flex min-w-0 flex-1 items-center gap-2">
        <h2 className="min-w-0 truncate text-title">{title}</h2>
        {children}
      </div>
      {toggle && (
        <IconButton label={full ? "Show the chat beside it" : "Full view"} keys="full" aria-pressed={full} className="size-8!" onClick={toggle}>
          <svg className="size-4" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
            <path d={full ? "M13 3 9.500 6.500M9.500 3.500v3h3M3 13l3.500-3.500M3.500 9.500h3v3" : "M9.500 6.500 13 3M10 3h3v3M6.500 9.500 3 13M3 10v3h3"} />
          </svg>
        </IconButton>
      )}
    </div>
  );
}
