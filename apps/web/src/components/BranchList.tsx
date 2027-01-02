import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { BranchIcon } from "./rows";
import { Chevron, cx, floatCls, inputCls, menuItemCls, Spinner } from "./ui";

// The button in a row of a menu that shows the row's branch and opens the list.
export function BranchButton({ name, branch, open, onOpen }: { name: string; branch: string; open: boolean; onOpen: (row: HTMLElement) => void }) {
  return (
    <button type="button" aria-label={`Branch of ${name}: ${branch}`} aria-expanded={open} title={branch} onClick={(e) => onOpen(e.currentTarget)}
      className={cx("flex h-6 max-w-[45%] shrink-0 items-center gap-1 rounded-code px-1.5 text-caption transition-colors duration-150 hover:bg-fill-hover hover:text-ink phone:h-11 phone:px-2.5", open ? "bg-fill-hover text-ink" : "text-ink-soft")}>
      <BranchIcon className="size-3.5 shrink-0" /><span className="truncate">{branch}</span><Chevron open={false} className="rotate-90" />
    </button>
  );
}

// A menu with a second one beside a row of it. On a phone, the second one
// takes the place of the first.
export function WithBranches({ open, children, branches }: { open?: HTMLElement; children: ReactNode; branches: ReactNode }) {
  const root = useRef<HTMLDivElement>(null);
  const side = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const d = side.current, at = root.current;
    if (!d || !at || !open || getComputedStyle(d).position === "static") return;
    const y = open.getBoundingClientRect().top - at.getBoundingClientRect().top;
    d.style.top = `${y - 8}px`;
    const r = d.getBoundingClientRect();
    const x = Math.min(0, innerWidth - 8 - r.right);
    if (x) d.style.translate = `${x}px 0`;
  }, [open]);
  return (
    <div ref={root} className="relative">
      <div className={cx(open && "phone:hidden")}>{children}</div>
      {open && <div ref={side} className={cx(floatCls, "absolute left-full z-10 w-56 p-1.5 phone:static phone:w-full phone:border-0! phone:bg-transparent! phone:p-0! phone:shadow-none!")}>{branches}</div>}
    </div>
  );
}

// The branches to start from. other: also one that is not in the list.
export function BranchList({ name, value, standard, branches, loading, error, other, onPick, onClose }: {
  name: string; value?: string; standard?: string; branches: string[]; loading?: boolean; error?: Error | null; other?: boolean;
  onPick: (branch: string) => void; onClose: () => void;
}) {
  const [q, setQ] = useState("");
  const typed = q.trim();
  const all = standard ? [standard, ...branches.filter((b) => b !== standard)] : branches;
  const hits = all.filter((b) => b.toLowerCase().includes(typed.toLowerCase()));
  const extra = other && typed && !all.includes(typed) ? typed : undefined;
  const pick = (b: string) => { onPick(b); onClose(); };
  const row = (b: string, text: ReactNode, note?: string) => (
    <button key={b} type="button" role="radio" aria-checked={b === value} aria-label={b} className={menuItemCls} onClick={() => pick(b)}>
      <span className="min-w-0 truncate" title={b}>{text}</span>
      {note && <span className="shrink-0 text-caption text-ink-soft">{note}</span>}
      {b === value && <span aria-hidden className="ml-auto">✓</span>}
    </button>
  );
  return (
    <div role="dialog" aria-label={`Branch of ${name}`}
      onKeyDown={(e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); onClose(); } }}>
      <button type="button" className={cx(menuItemCls, "hidden! text-ink-soft phone:flex!")} onClick={onClose}><Chevron open={false} className="rotate-180" />{name}</button>
      <input autoFocus aria-label="Search branches" className={inputCls} placeholder={other && !branches.length && !loading ? "Branch name" : "Search branches"} value={q} spellCheck={false} autoCapitalize="off" autoCorrect="off"
        onChange={(e) => setQ(e.target.value)}
        onKeyDown={(e) => {
          if (e.key !== "Enter") return;
          e.preventDefault();
          const b = all.includes(typed) ? typed : hits.length === 1 ? hits[0] : extra;
          if (typed && b) pick(b);
        }} />
      <div role="radiogroup" aria-label="Branches" className="mt-1 max-h-56 overflow-y-auto phone:max-h-[40vh]">
        {hits.slice(0, 100).map((b) => row(b, b, b === standard ? "default" : undefined))}
        {extra && row(extra, `Use “${extra}”`)}
        {loading && <p className="flex items-center gap-2 px-2.5 py-2 text-ink-soft"><Spinner className="size-3" /> Loading branches…</p>}
        {error && <p className="px-2.5 py-2 text-danger-text">{error.message}</p>}
        {!loading && !error && !hits.length && !extra && <p className="px-2.5 py-2 text-ink-soft">{typed ? "No match." : "No branches."}</p>}
      </div>
    </div>
  );
}
