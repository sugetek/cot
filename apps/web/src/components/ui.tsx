import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { Link } from "react-router";
import { createPortal } from "react-dom";
import { ariaKeys, dialogOpen, keyCaps, keyText, shortcuts, tip as tipProps, useShortcut, type ShortcutId } from "../lib/keys";

export function cx(...c: (string | false | null | undefined)[]) {
  return c.filter(Boolean).join(" ");
}

type BtnProps = React.ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: "primary" | "secondary" | "ghost" | "danger";
  size?: "sm" | "md";
  busy?: boolean;
};

export function Button({ variant = "secondary", size = "md", busy, className, children, disabled, ...rest }: BtnProps) {
  const base =
    "inline-flex items-center justify-center gap-1.5 rounded-control text-label whitespace-nowrap transition duration-150 enabled:active:scale-[0.97] disabled:opacity-45";
  const sizes = { sm: "h-7 px-2.5 phone:h-11 phone:px-3.5", md: "h-8 px-3 phone:h-11 phone:px-4" };
  const variants = {
    primary: "bg-action text-on-action enabled:hover:opacity-90",
    secondary: "bg-raised font-medium text-ink shadow-edge enabled:hover:bg-fill",
    ghost: "font-normal text-ink-soft enabled:hover:bg-fill enabled:hover:text-ink",
    danger: "bg-danger-text text-on-ink enabled:hover:opacity-88",
  };
  return (
    <button className={cx(base, sizes[size], variants[variant], className)} disabled={disabled || busy} {...rest}>
      {busy && <Spinner className="size-3.5" />}
      {children}
    </button>
  );
}

// The button that sends a message.
export const sendCls = "grid size-8 phone:size-11 shrink-0 place-items-center rounded-control phone:rounded-tile bg-action text-on-action transition duration-150 enabled:hover:opacity-90 enabled:active:scale-[0.94] disabled:bg-fill disabled:text-ink-soft";

// The same place for Stop: quiet, because nothing needs to be pressed.
export const stopCls = "grid size-8 phone:size-11 shrink-0 place-items-center rounded-control phone:rounded-tile text-ink transition duration-150 enabled:hover:bg-fill enabled:active:scale-[0.94] disabled:opacity-45";

export function SendIcon() {
  return <svg className="size-3.5" viewBox="0 0 14 14" fill="none" aria-hidden><path d="M7 11.5v-9M3.2 6.2 7 2.4l3.8 3.8" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" /></svg>;
}

export function StopIcon() {
  return <svg className="size-3.5" viewBox="0 0 14 14" fill="currentColor" aria-hidden><rect x="2.5" y="2.5" width="9" height="9" rx="1.8" /></svg>;
}

export function Spinner({ className }: { className?: string }) {
  return (
    <svg className={cx("animate-spin", className ?? "size-4")} viewBox="0 0 24 24" fill="none" aria-hidden>
      <circle cx="12" cy="12" r="9" stroke="currentColor" strokeOpacity="0.25" strokeWidth="2.5" />
      <path d="M21 12a9 9 0 0 0-9-9" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" />
    </svg>
  );
}

export function Chevron({ open, className }: { open: boolean; className?: string }) {
  return (
    <svg className={cx("size-3 shrink-0 transition-transform duration-240 ease-slide", open && "rotate-90", className)} viewBox="0 0 12 12" fill="none" aria-hidden>
      <path d="M4.5 2.5 8 6l-3.5 3.5" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

export function CloseIcon() {
  return (
    <svg className="size-3" viewBox="0 0 12 12" fill="none" aria-hidden>
      <path d="m2.5 2.5 7 7m0-7-7 7" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" />
    </svg>
  );
}

// Color means status only: see DESIGN.md.
type Tone = "neutral" | "live" | "busy" | "success" | "warning" | "danger" | "merged";
const tones: Record<string, Tone> = {
  running: "live", starting: "busy", provisioning: "busy", creating: "busy", ok: "success",
  waiting_permission: "warning", error: "danger", unreachable: "danger",
};

export function Badge({ status, tone = tones[status] ?? "neutral", children }: { status: string; tone?: Tone; children?: ReactNode }) {
  const pill = { neutral: "", live: "", busy: "", success: "bg-success-tint text-success-text", warning: "bg-warning-tint text-warning-text", danger: "bg-danger-tint text-danger-text", merged: "bg-merged-tint text-merged-text" }[tone];
  return (
    <span className={cx("inline-flex shrink-0 items-center gap-1.5 rounded-pill px-2.25 py-0.75 text-caption leading-3.5 whitespace-nowrap", pill || "bg-fill text-ink-medium")}>
      {tone !== "neutral" && tone !== "success" && tone !== "merged" && (
        <span className={cx("size-1.25 rounded-full", tone === "live" || tone === "busy" ? "bg-live" : tone === "warning" ? "bg-waiting" : "bg-current", tone === "busy" && "animate-live")} />
      )}
      {children ?? status.charAt(0).toUpperCase() + status.slice(1)}
    </span>
  );
}

// A finished session: a shape of its own, so that it is not mistaken for the
// dot of one that works.
export function DoneMark() {
  return (
    <svg className="size-3 shrink-0 text-success-text" viewBox="0 0 12 12" fill="none" role="img" aria-label="Finished">
      <path d="m2.2 6.4 2.6 2.6 5-6" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

// A session or a run that failed.
export function FailedMark({ label = "Failed" }: { label?: string }) {
  return (
    <svg className="size-3.5 shrink-0 text-danger-text" viewBox="0 0 14 14" fill="none" role="img" aria-label={label}>
      <title>{label}</title>
      <circle cx="7" cy="7" r="5.6" stroke="currentColor" strokeWidth="1.4" />
      <path d="M7 4v3.4M7 9.8v.1" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
    </svg>
  );
}

// Something works, or waits for the user.
export const StateDot = ({ waiting }: { waiting?: boolean }) =>
  <span aria-hidden className={cx("size-2 shrink-0 rounded-full", waiting ? "bg-waiting" : "animate-live bg-live")} />;

// Text with `code` in backticks, as in hints from the server.
export function Inline({ text }: { text: string }) {
  return <>{text.split("`").map((t, i) => (i % 2 ? <code key={i} className="rounded-[4px] bg-fill px-1 py-px font-mono text-code-small text-ink-medium">{t}</code> : t))}</>;
}

// A surface that stands alone on the page.
export function Panel({ className, children, ...rest }: React.HTMLAttributes<HTMLDivElement>) {
  return <div className={cx("min-w-0 rounded-card bg-raised shadow-hairline", className)} {...rest}>{children}</div>;
}

export function Card({ className, children }: { className?: string; children: ReactNode }) {
  return <div className={cx("rounded-tile bg-raised shadow-hairline", className)}>{children}</div>;
}

// The row at the top of the main pane: a session's header, a shell's. It moves
// the Mac app's window, and leaves room for the corner's buttons.
export const barCls = "flex min-h-13 shrink-0 flex-wrap items-center gap-x-3 gap-y-1 py-2 pr-3 pl-4 railless:pl-[84px] edge:pl-[158px]";

// Where the phone layout's bar takes a page's title and its button.
export const PageSlots = createContext<{ title: HTMLElement | null; actions: HTMLElement | null } | null>(null);

// Opens the form for another one of what a page lists. In the phone's bar it
// is a plain plus.
export function NewLink({ to, state, label }: { to: string; state?: unknown; label: string }) {
  return (
    <Link to={to} state={state} aria-label={label} className="inline-flex h-8 items-center justify-center rounded-control bg-action px-3 text-label text-on-action transition-[opacity,background-color] duration-150 hover:opacity-90 phone:size-11 phone:bg-transparent phone:px-0 phone:text-ink-medium phone:active:bg-fill-hover">
      <span className="phone:hidden">{label}</span>
      <svg className="hidden size-5.5 phone:block" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" aria-hidden><path d="M12 5v14M5 12h14" /></svg>
    </Link>
  );
}

// A page other than a session: it scrolls on the canvas.
export function Page({ title, up, subtitle, actions, children }: { title: string; up?: ReactNode; subtitle?: ReactNode; actions?: ReactNode; children: ReactNode }) {
  const bar = useContext(PageSlots);
  if (bar) {
    return (
      <div className="h-full overflow-y-auto px-4 pt-3 pb-8">
        {bar.title && createPortal(title, bar.title)}
        {bar.actions && createPortal(actions, bar.actions)}
        {subtitle && <div className="mb-4 text-ink-soft">{subtitle}</div>}
        {children}
      </div>
    );
  }
  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto max-w-4xl px-7 py-7 railless:pt-14">
        <div data-tauri-drag-region="deep" className="mb-6 flex flex-wrap items-start justify-between gap-4">
          <div className="max-w-2xl min-w-0 flex-1 basis-72">
            {up && <p className="mb-1 text-caption text-ink-soft">{up}</p>}
            <h1 className="text-heading">{title}</h1>
            {subtitle && <p className="mt-1 text-ink-soft">{subtitle}</p>}
          </div>
          {actions}
        </div>
        {children}
      </div>
    </div>
  );
}

export function Field({ label, hint, error, children }: { label: string; hint?: ReactNode; error?: string | false; children: ReactNode }) {
  return (
    <label className="block">
      <span className="mb-1.5 block text-label">{label}</span>
      {children}
      {error ? <span role="alert" className="mt-1.5 block text-caption text-danger-text">{error}</span>
        : hint && <span className="mt-1.5 block text-caption text-ink-soft">{hint}</span>}
    </label>
  );
}

// A switch that stands alone, for a checkbox with role="switch".
export const switchCls = "relative h-5! w-9! shrink-0 cursor-pointer appearance-none rounded-pill bg-switch-off transition-colors duration-150 checked:bg-switch disabled:opacity-60 before:absolute before:top-0.5 before:left-0.5 before:size-4 before:rounded-full before:bg-on-switch before:transition-transform before:duration-150 checked:before:translate-x-4";

// Form fields: filled, without an edge.
export const inputCls = "w-full rounded-control bg-input px-3 py-1.5 phone:min-h-11 text-body text-ink";
export const textareaCls = "block w-full rounded-control bg-input px-3 py-2 text-body text-ink";

// A select.
// As wide as the chosen option, not the longest one.
const pillBase = "h-7 phone:h-11 max-w-48 truncate rounded-control px-2.5 [field-sizing:content] text-ink transition-colors duration-150 enabled:hover:bg-fill disabled:opacity-60";
// Filled, like a form field.
export const pillSelectCls = cx(pillBase, "bg-input text-body");
// Inside a box that has its own edge, such as the composer: text and a chevron.
export const quietSelectCls = cx(pillBase, "bg-transparent text-caption");
export const quietPillCls = "flex h-7 phone:h-11 max-w-full items-center gap-1.5 rounded-control px-2.5 text-caption text-ink transition-colors duration-150 enabled:hover:bg-fill disabled:opacity-60";

// A button that opens a menu of places to work in: like a secondary button,
// or filled, like a form field.
export const placeCls = (inForm?: boolean) => cx("flex h-7.5 phone:h-11 max-w-56 items-center gap-1.5 rounded-control px-2.5 text-label text-ink transition-colors duration-150 enabled:hover:bg-fill aria-expanded:bg-selected", inForm ? "bg-input" : "bg-raised shadow-edge");

export const floatCls = "box box-float text-ink";

// On a phone a floating panel rises from the bottom instead, over a scrim.
export const sheetCls = "phone:fixed! phone:inset-x-0! phone:top-auto! phone:bottom-(--keyboard)! phone:m-0! phone:max-h-[70dvh]! phone:w-full! phone:max-w-none! phone:animate-rise phone:overflow-y-auto! phone:rounded-b-none! phone:p-3! phone:pb-[calc(1.25rem+var(--safe-bottom))]!";
export const PhoneScrim = ({ onClose }: { onClose: () => void }) => <div aria-hidden className="fixed inset-0 z-30 hidden bg-scrim phone:block" onClick={onClose} />;

// A button that opens a floating panel. It closes on Escape, on a click
// elsewhere and when its content calls close(). The arrow keys move between
// its buttons. A field marked data-autofocus gets the focus; without one, and
// opened from the keyboard, the chosen button or else the first.
export function Popover({ button, label, buttonClass, panelClass, tip, disabled, testId, shortcut, children }: {
  button: ReactNode;
  label?: string;
  buttonClass?: string;
  panelClass: string; // position and size
  tip?: string; // the tooltip, with the shortcut's keys
  disabled?: boolean;
  testId?: string;
  shortcut?: ShortcutId; // opens and closes it
  children: (close: () => void) => ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const byKey = useRef(false);
  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => !root.current?.contains(e.target as Node) && setOpen(false);
    // Also when the focus is no longer inside, as when its button got disabled.
    const esc = (e: KeyboardEvent) => e.key === "Escape" && !e.defaultPrevented && !dialogOpen() && (e.preventDefault(), setOpen(false));
    document.addEventListener("mousedown", away);
    document.addEventListener("keydown", esc);
    return () => { document.removeEventListener("mousedown", away); document.removeEventListener("keydown", esc); };
  }, [open]);
  const items = () => [...(panel.current?.querySelectorAll<HTMLElement>("button:not(:disabled), a[href]") ?? [])];
  useEffect(() => {
    if (!open) return;
    const field = panel.current?.querySelector<HTMLElement>("[data-autofocus]");
    if (field) { field.focus(); return; }
    if (!byKey.current) return;
    byKey.current = false;
    (panel.current?.querySelector<HTMLElement>("[aria-checked=true]:not(:disabled)") ?? items()[0])?.focus();
  }, [open]);
  const close = () => { setOpen(false); trigger.current?.focus(); };
  // Its button may sit anywhere in a row that wraps: keep the panel in the window.
  useLayoutEffect(() => {
    const p = panel.current;
    if (!open || !p || getComputedStyle(p).position === "fixed") return;
    const r = p.getBoundingClientRect();
    const by = r.right > innerWidth - 8 ? Math.max(8 - r.left, innerWidth - 8 - r.right) : Math.max(0, 8 - r.left);
    if (by) p.style.translate = `${by}px`;
  }, [open]);
  useShortcut(shortcut ?? "model", () => {
    if (open) close();
    else { byKey.current = true; setOpen(true); }
  }, !!shortcut && !disabled);
  return (
    // Its menu opens inside headers that move the Mac app's window.
    <div ref={root} className="relative min-w-0" data-testid={testId} data-tauri-drag-region="false"
      onKeyDown={(e) => {
        if (!open) return;
        if (e.key === "Escape") { e.preventDefault(); close(); return; }
        const t = e.target as HTMLElement;
        if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(e.key) || t.matches("select, input, textarea")) return;
        const list = items();
        if (!list.length) return;
        e.preventDefault();
        const at = list.indexOf(t);
        const next = e.key === "Home" ? 0 : e.key === "End" ? list.length - 1
          : at < 0 ? (e.key === "ArrowDown" ? 0 : list.length - 1)
          : (at + (e.key === "ArrowDown" ? 1 : list.length - 1)) % list.length;
        list[next].focus();
      }}>
      <button ref={trigger} type="button" aria-label={label} aria-expanded={open} disabled={disabled} className={buttonClass}
        aria-keyshortcuts={shortcut && ariaKeys(shortcut)} {...((tip || shortcut) && !open && tipProps(tip ?? "", shortcut))}
        // e.detail is 0 for Enter and Space.
        onClick={(e) => { byKey.current = e.detail === 0; setOpen(!open); }}>{button}</button>
      {open && <PhoneScrim onClose={close} />}
      {open && <div ref={panel} className={cx(floatCls, "absolute z-30", panelClass, sheetCls)}>{children(close)}</div>}
    </div>
  );
}

// One tooltip for the whole page: controls ask for it with tip() from
// lib/keys, which adds the keys of their shortcut. It shows after a short
// rest of the pointer, at once while another one is shown, and at once for
// keyboard focus. It floats above everything, so no panel cuts it off.
const REST = 500; // ms
const WARM = 400; // ms after one hides, the next shows at once

export function Tooltips() {
  const [at, setAt] = useState<HTMLElement | null>(null);
  const box = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ left: number; top: number } | null>(null);
  useEffect(() => {
    let timer = 0;
    let warmUntil = 0;
    let shown: HTMLElement | null = null;
    const set = (el: HTMLElement | null) => {
      if (shown && !el) warmUntil = performance.now() + WARM;
      shown = el;
      setAt(el);
    };
    const target = (e: Event) => (e.target instanceof Element ? e.target.closest<HTMLElement>("[data-tip]") : null);
    const usable = (el: HTMLElement) => !el.closest("dialog") && !dialogOpen();
    const over = (e: PointerEvent) => {
      if (e.pointerType === "touch") return;
      const el = target(e);
      if (el === shown) return;
      clearTimeout(timer);
      if (!el || !usable(el)) return set(null);
      if (performance.now() < warmUntil || shown) set(el);
      else { set(null); timer = window.setTimeout(() => set(el), REST); }
    };
    const focus = (e: FocusEvent) => {
      const el = target(e);
      clearTimeout(timer);
      // Not for fields, which a click also gives :focus-visible.
      set(el && usable(el) && el.matches(":focus-visible") && !el.matches("input, textarea, select") ? el : null);
    };
    const hide = () => { clearTimeout(timer); set(null); };
    document.addEventListener("pointerover", over);
    document.addEventListener("focusin", focus);
    document.addEventListener("focusout", hide);
    document.addEventListener("pointerdown", hide, true);
    document.addEventListener("keydown", hide, true);
    window.addEventListener("scroll", hide, true);
    window.addEventListener("blur", hide);
    return () => {
      clearTimeout(timer);
      document.removeEventListener("pointerover", over);
      document.removeEventListener("focusin", focus);
      document.removeEventListener("focusout", hide);
      document.removeEventListener("pointerdown", hide, true);
      document.removeEventListener("keydown", hide, true);
      window.removeEventListener("scroll", hide, true);
      window.removeEventListener("blur", hide);
    };
  }, []);
  // Below the control, or above it where there is no room; always inside the window.
  useLayoutEffect(() => {
    if (!at || !box.current) return setPos(null);
    const r = at.getBoundingClientRect();
    const b = box.current.getBoundingClientRect();
    const gap = 6;
    const margin = 8;
    const below = r.bottom + gap + b.height + margin <= innerHeight;
    const left = Math.min(Math.max(margin, r.left + r.width / 2 - b.width / 2), innerWidth - b.width - margin);
    setPos({ left, top: below ? r.bottom + gap : r.top - gap - b.height });
  }, [at]);
  // It may go away under the tooltip, as a panel does that the key closed.
  useEffect(() => {
    if (!at) return;
    const t = setInterval(() => !at.isConnected && setAt(null), 250);
    return () => clearInterval(t);
  }, [at]);
  if (!at) return null;
  const keys = at.dataset.tipKeys as ShortcutId | undefined;
  // A label the control already shows is not repeated: only its keys are.
  const label = at.dataset.tip && at.dataset.tip !== at.innerText.trim() ? at.dataset.tip : "";
  const withKeys = !!keys && !!shortcuts[keys];
  if (!label && !withKeys) return null;
  return createPortal(
    <div ref={box} role="tooltip" aria-hidden
      className={cx(floatCls, "pointer-events-none fixed z-[70] flex max-w-72 items-center gap-2.5 rounded-code! px-2.5 py-1.5 text-caption", !pos && "invisible")}
      style={pos ?? { left: 0, top: 0 }}>
      {label && <span>{label}</span>}
      {withKeys && <span className="shrink-0 tracking-wider whitespace-nowrap text-ink-soft">{keyText(keys)}</span>}
    </div>,
    document.body,
  );
}

// Keys as they are printed on the keyboard.
export function Kbd({ keys, className }: { keys: string; className?: string }) {
  return (
    <span className={cx("inline-flex items-center gap-1", className)}>
      {keyCaps(keys).map((step, i) => (
        <span key={i} className="inline-flex items-center gap-1">
          {i > 0 && <span className="text-caption text-ink-soft">then</span>}
          {step.map((k, j) => <kbd key={j} className="inline-grid h-5 min-w-5 place-items-center rounded-[5px] bg-fill px-1 font-sans text-caption text-ink-medium shadow-hairline">{k}</kbd>)}
        </span>
      ))}
    </span>
  );
}

// A text link or button that stands alone: easy to hit, as high as its text.
export const textLinkCls = "inline-flex min-h-6 items-center underline underline-offset-2 phone:min-h-11";

// To the page above this one.
export const upLinkCls = "inline-flex min-h-6 items-center transition-colors duration-150 hover:text-ink phone:min-h-11";

// The actions of a row, behind "⋯".
export type MenuAction = { label: string; danger?: boolean; disabled?: boolean; run: () => void };
export function RowMenu({ label, items }: { label: string; items: (MenuAction | false | undefined | null)[] }) {
  const list = items.filter((i): i is MenuAction => !!i);
  if (!list.length) return null;
  return (
    <Popover label={label} panelClass="top-full right-0 mt-1 w-52 p-1.5"
      buttonClass="grid size-8 phone:size-11 shrink-0 place-items-center rounded-control text-ink-soft transition-colors duration-150 hover:bg-fill hover:text-ink"
      button={<svg className="size-4" viewBox="0 0 16 16" fill="currentColor" aria-hidden><circle cx="3.5" cy="8" r="1.3" /><circle cx="8" cy="8" r="1.3" /><circle cx="12.5" cy="8" r="1.3" /></svg>}>
      {(close) => list.map((i) => (
        <button key={i.label} type="button" disabled={i.disabled} className={cx(menuItemCls, i.danger && "text-danger-text")} onClick={() => { close(); i.run(); }}>{i.label}</button>
      ))}
    </Popover>
  );
}

// The name of a part of a page. Its button, if the page has several lists.
export function SectionTitle({ id, children, hint, action, className }: { id?: string; children: ReactNode; hint?: ReactNode; action?: ReactNode; className?: string }) {
  return (
    <div className={cx("mb-2", className)}>
      <div className="flex min-h-8 items-center justify-between gap-3"><h2 id={id} className="text-title">{children}</h2>{action}</div>
      {hint && <p className="text-caption text-ink-soft">{hint}</p>}
    </div>
  );
}

export const menuItemCls = "flex phone:min-h-11 w-full items-center gap-2 rounded-code px-2.5 py-1.5 text-left text-body transition-colors duration-150 hover:bg-fill disabled:opacity-45";

// The mark of a menu item that is on or off, which has role="checkbox".
export const CheckBox = ({ on }: { on: boolean }) => (
  <span aria-hidden className={cx("grid size-4 shrink-0 place-items-center rounded-[5px]", on ? "bg-switch text-on-switch" : "shadow-edge")}>
    {on && <svg className="size-2.5" viewBox="0 0 10 10" fill="none"><path d="M1.5 5.3 4 7.8l4.5-5.3" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" /></svg>}
  </span>
);

// Copies a text and says so.
export function useCopy(what: string) {
  const toast = useToast();
  return (text: string) => navigator.clipboard?.writeText(text).then(() => toast(`${what} copied`), () => toast(`Could not copy the ${what.toLowerCase()}`, "error"));
}

export function CopyButton({ text, label = "Copy", className }: { text: () => string; label?: string; className?: string }) {
  const [done, setDone] = useState(false);
  const toast = useToast();
  return (
    <button type="button" aria-label={label} className={cx("inline-flex h-6 items-center rounded-control px-2 text-caption transition phone:h-9 duration-150", className)}
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(text()); // missing on plain http
          setDone(true);
          setTimeout(() => setDone(false), 1500);
        } catch {
          toast(window.isSecureContext ? "The browser did not allow copying." : "Copying needs https or localhost.", "error");
        }
      }}>
      {done ? "Copied" : "Copy"}
    </button>
  );
}

// Something the user should know before going on.
export function Caution({ children, ...rest }: React.HTMLAttributes<HTMLDivElement>) {
  return <div className="rounded-tile bg-warning-tint px-3 py-2 whitespace-pre-line text-warning-text [overflow-wrap:anywhere]" {...rest}>{children}</div>;
}

// A native dialog: it keeps the keyboard inside and the page behind it inert.
// data-autofocus marks what gets the focus, else it is the first field. What
// was typed is not lost by accident: then a click beside it does nothing, and
// closing it asks, unless it is only a line.
export function Modal({ title, onClose, children, wide }: { title: string; onClose: () => void; children: ReactNode; wide?: boolean }) {
  const ref = useRef<HTMLDialogElement>(null);
  const edited = useRef(new Map<Element, string>()); // fields, with what they held
  const [asking, setAsking] = useState(false);
  const changed = () => [...edited.current].filter(([f, was]) => f.isConnected && (f as HTMLInputElement).value !== was).map(([f]) => f);
  const leave = () => {
    const fields = changed();
    if (asking) setAsking(false);
    else if (fields.length > 1 || fields.some((f) => f.matches("textarea"))) setAsking(true);
    else onClose();
  };
  useEffect(() => {
    const d = ref.current!;
    const before = document.activeElement as HTMLElement | null;
    d.showModal();
    (d.querySelector<HTMLElement>("[data-autofocus]") ?? d.querySelector<HTMLElement>("input, textarea, select") ?? d).focus();
    return () => { d.close(); before?.focus(); };
  }, []);
  return (
    <dialog ref={ref} aria-modal="true" aria-label={title} tabIndex={-1}
      className={cx(floatCls, "m-auto max-h-none w-[calc(100%-2rem)] overflow-hidden p-0", wide ? "max-w-4xl" : "max-w-md", "outline-none backdrop:bg-scrim")}
      onFocus={(e) => {
        const f = e.target;
        if (f.matches("textarea, input:not([type=checkbox], [type=radio], [type=file], [type=search])") && !edited.current.has(f)) edited.current.set(f, (f as unknown as HTMLInputElement).value);
      }}
      // Before the browser takes the key: it closes the dialog at the second press.
      onKeyDown={(e) => { if (e.key === "Escape" && !e.defaultPrevented && !e.nativeEvent.isComposing) { e.preventDefault(); leave(); } }}
      // A file picker that is closed sends a cancel of its own.
      onCancel={(e) => { if (e.target === e.currentTarget) { e.preventDefault(); leave(); } }}
      onMouseDown={(e) => {
        if (e.target !== e.currentTarget) return;
        const r = e.currentTarget.getBoundingClientRect(); // its padding is not the backdrop
        if ((e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) && !changed().length) onClose();
      }}>
      {/* The dialog itself does not scroll: its edge would scroll along. */}
      <div className="max-h-[calc(100dvh-2rem)] overflow-y-auto p-5">
        <div className="mb-4 flex items-center justify-between gap-3">
          <h2 className="text-title">{title}</h2>
          <IconButton label="Close" onClick={leave}><CloseIcon /></IconButton>
        </div>
        {asking && (
          <div role="alertdialog" aria-label="Discard your changes?" className="sticky top-0 z-10 mb-4 flex flex-wrap items-center justify-between gap-2 rounded-tile bg-raised px-3 py-2 shadow-edge">
            <span>Discard your changes?</span>
            <span className="flex gap-2">
              <Button size="sm" autoFocus onClick={() => setAsking(false)}>Keep editing</Button>
              <Button size="sm" variant="danger" onClick={onClose}>Discard</Button>
            </span>
          </div>
        )}
        {children}
      </div>
    </dialog>
  );
}

// Asks before something that cannot be undone. An error stays in the dialog.
export function ConfirmModal({ title, children, action, run, onClose }: { title: string; children: ReactNode; action: string; run: () => Promise<unknown>; onClose: () => void }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  return (
    <Modal title={title} onClose={onClose}>
      <div className="space-y-4">
        <p>{children}</p>
        <ErrorText error={error} />
        <div className="flex justify-end gap-2">
          <Button variant="ghost" data-autofocus onClick={onClose}>Cancel</Button>
          <Button variant="danger" busy={busy} onClick={() => { setBusy(true); run().then(onClose, (e) => { setError(e); setBusy(false); }); }}>{action}</Button>
        </div>
      </div>
    </Modal>
  );
}

// Only an icon: its label is its tooltip, unless tip says more.
export function IconButton({ label, tip, keys, className, children, ...rest }: React.ButtonHTMLAttributes<HTMLButtonElement> & { label: string; tip?: string; keys?: ShortcutId }) {
  return (
    <button type="button" aria-label={label} {...tipProps(tip ?? label, keys)} className={cx("grid size-7 phone:size-11 shrink-0 place-items-center rounded-control text-ink-soft transition-colors duration-150 enabled:hover:bg-fill enabled:hover:text-ink disabled:opacity-45", className)} {...rest}>
      {children}
    </button>
  );
}

// The server's codes in front of a message help nobody.
export const errorMessage = (error: unknown) => (error instanceof Error ? error.message : String(error)).replace(/^invalid (request|input): /, "");

export function ErrorText({ error, children }: { error: unknown; children?: ReactNode }) {
  if (!error) return null;
  return (
    <div role="alert" className="rounded-tile bg-danger-tint px-3 py-2 whitespace-pre-wrap text-danger-text [overflow-wrap:anywhere]">
      {errorMessage(error)}
      {children}
    </div>
  );
}

// Something the page needs did not load: what, why, and another try. Errors
// without words of their own are left at what failed.
export function LoadError({ what, error, retry, className }: { what: string; error: unknown; retry?: () => unknown; className?: string }) {
  const [busy, setBusy] = useState(false);
  if (!error) return null;
  const why = errorMessage(error);
  const plain = !/^(internal error|internal server error|failed to fetch|load failed|networkerror.*|bad gateway|service unavailable|unexpected token.*)$/i.test(why);
  return (
    <div role="alert" className={cx("mb-4 flex flex-wrap items-center gap-x-3 gap-y-2 rounded-tile bg-danger-tint px-3 py-2", className)}>
      <p className="min-w-0 flex-1 basis-56 text-danger-text [overflow-wrap:anywhere]">{what} could not be loaded.{plain && ` ${why}`}</p>
      {retry && <Button size="sm" busy={busy} onClick={async () => { setBusy(true); try { await retry(); } finally { setBusy(false); } }}>Try again</Button>}
    </div>
  );
}

// Two-tone: what is the case, then what to do about it.
export function Empty({ title, children, action }: { title: string; children?: ReactNode; action?: ReactNode }) {
  return (
    <div className="max-w-xl py-2">
      <p>{title} <span className="text-ink-soft">{children}</span></p>
      {action && <div className="mt-3">{action}</div>}
    </div>
  );
}

export function timeAgo(ts: string) {
  const d = (Date.now() - new Date(ts).getTime()) / 1000;
  if (d < 60) return "just now";
  if (d < 3600) return `${Math.floor(d / 60)}m ago`;
  if (d < 86400) return `${Math.floor(d / 3600)}h ago`;
  return `${Math.floor(d / 86400)}d ago`;
}

// Toasts
type Toast = { id: number; text: string; kind: "info" | "error" };
const ToastCtx = createContext<(text: string, kind?: Toast["kind"]) => void>(() => {});
export const useToast = () => useContext(ToastCtx);

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<Toast[]>([]);
  const push = useCallback((text: string, kind: Toast["kind"] = "info") => {
    const id = Date.now() + Math.random();
    setToasts((t) => [...t, { id, text, kind }]);
    setTimeout(() => drop(id), kind === "error" ? 7000 : 3500);
  }, []); // eslint-disable-line react-hooks/exhaustive-deps
  const drop = (id: number) => setToasts((t) => t.filter((x) => x.id !== id));
  return (
    <ToastCtx.Provider value={push}>
      {children}
      {/* Under the header, where nothing waits to be pressed. */}
      <div role="status" className="pointer-events-none fixed top-16 right-4 z-[60] flex w-96 max-w-[calc(100vw-2rem)] flex-col gap-2">
        {toasts.map((t) => (
          <div
            key={t.id}
            className={cx(
              "box box-float", "pointer-events-auto flex items-start gap-2 py-2.5 pr-2 pl-4", t.kind === "error" ? "text-danger-text" : "text-ink",
            )}
          >
            <span className="min-w-0 flex-1 py-1 whitespace-pre-wrap [overflow-wrap:anywhere]">{t.text}</span>
            <IconButton label="Dismiss" onClick={() => drop(t.id)}><CloseIcon /></IconButton>
          </div>
        ))}
      </div>
    </ToastCtx.Provider>
  );
}
