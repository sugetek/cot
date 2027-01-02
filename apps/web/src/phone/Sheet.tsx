import { useEffect, useRef, type ReactNode } from "react";
import { Link } from "react-router";
import { Chevron, cx, floatCls } from "../components/ui";
import { below } from "./Bar";

// Rises from the bottom, where the thumb is: the phone's menu, and its way to
// show more without leaving the screen. Closes on a tap beside it, a pull on
// its handle, Escape, and Back on Android.
export function Sheet({ title, heading, onClose, children }: { title: string; heading?: boolean; onClose: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null);
  const from = useRef<number | null>(null);
  useEffect(() => {
    const d = ref.current!;
    const before = document.activeElement as HTMLElement | null;
    d.showModal();
    (d.querySelector<HTMLElement>("[data-autofocus]") ?? d).focus();
    return () => { d.close(); before?.focus({ preventScroll: true }); };
  }, []);
  const pull = (y: number) => { ref.current!.style.translate = `0 ${Math.max(0, y)}px`; };
  return (
    <dialog ref={ref} aria-modal="true" aria-label={title} tabIndex={-1}
      className={cx(floatCls, "top-auto bottom-(--keyboard) m-0 w-full max-w-none animate-rise overflow-hidden rounded-b-none! p-0 outline-none backdrop:bg-scrim")}
      // A file picker that is closed sends a cancel of its own.
      onCancel={(e) => { if (e.target === e.currentTarget) { e.preventDefault(); onClose(); } }}
      onClick={(e) => { if (e.target === e.currentTarget && e.clientY < e.currentTarget.getBoundingClientRect().top) onClose(); }}>
      <div className="flex max-h-[calc(var(--app-height)-1.5rem)] flex-col">
        <div className="shrink-0 cursor-grab touch-none" data-testid="sheet-handle"
          onPointerDown={(e) => { from.current = e.clientY; e.currentTarget.setPointerCapture(e.pointerId); }}
          onPointerMove={(e) => { if (from.current !== null) pull(e.clientY - from.current); }}
          onPointerUp={(e) => { const by = e.clientY - (from.current ?? e.clientY); from.current = null; if (by > 60) onClose(); else pull(0); }}
          onPointerCancel={() => { from.current = null; pull(0); }}>
          <div className="mx-auto mt-2.5 mb-2 h-1 w-9 rounded-pill bg-edge" />
          {heading && <h2 className="px-5 pt-1 pb-2 text-title">{title}</h2>}
        </div>
        <div className="min-h-0 overflow-y-auto overscroll-contain pr-[calc(0.5rem+env(safe-area-inset-right))] pb-[calc(1rem+var(--safe-bottom))] pl-[calc(0.5rem+env(safe-area-inset-left))]">{children}</div>
      </div>
    </dialog>
  );
}

const rowCls = "relative flex min-h-12 w-full items-center gap-4 rounded-control px-3 text-left text-prose transition-colors duration-150 enabled:active:bg-fill-hover [a&]:active:bg-fill-hover disabled:opacity-45";

function Body({ label, note, more }: { label: ReactNode; note?: ReactNode; more?: boolean }) {
  return (
    <>
      <span className="min-w-0 shrink-0 max-w-[75%] truncate">{label}</span>
      <span className="ml-auto flex min-w-0 items-center gap-1.5 text-body text-ink-soft"><span className="truncate">{note}</span>{more && <Chevron open={false} />}</span>
    </>
  );
}

export function Row({ label, note, more, danger, disabled, onClick }: { label: string; note?: ReactNode; more?: boolean; danger?: boolean; disabled?: boolean; onClick: () => void }) {
  return <button type="button" aria-label={label} disabled={disabled} className={cx(rowCls, danger && "text-danger-text")} onClick={onClick}><Body label={label} note={note} more={more} /></button>;
}

// Opens a screen below the one at `up`.
export function LinkRow({ to, up, label, note, replace }: { to: string; up: string; label: string; note?: ReactNode; replace?: boolean }) {
  return <Link to={to} {...below(up)} replace={replace} aria-label={label} className={rowCls}><Body label={label} note={note} more /></Link>;
}

// The phone's own picker, opened from anywhere in the row.
export function SelectRow({ label, value, options, disabled, onChange }: {
  label: string; value?: string; options: { value: string; name: string; short?: string; disabled?: boolean }[]; disabled?: boolean; onChange: (v: string) => void;
}) {
  const now = options.find((o) => o.value === value);
  return (
    <label className={cx(rowCls, "has-[select:focus-visible]:outline-1", disabled && "opacity-45")}>
      <Body label={label} note={now?.short ?? now?.name ?? value} more />
      <select aria-label={label} disabled={disabled} value={value} onChange={(e) => onChange(e.target.value)} className="absolute inset-0 size-full opacity-0">
        {!now && value !== undefined && <option value={value}>{value}</option>}
        {options.map((o) => <option key={o.value} value={o.value} disabled={o.disabled}>{o.name}</option>)}
      </select>
    </label>
  );
}

export const Divider = () => <hr className="mx-3 my-1.5 border-line" />;
