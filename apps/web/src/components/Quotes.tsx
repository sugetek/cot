import { useLayoutEffect, useRef, useState, type CSSProperties } from "react";
import { addQuote, isReply, same, useQuotes, type Lines, type Quote } from "../lib/quotes";
import { useCommands } from "../lib/keys";
import { CloseIcon, floatCls, cx } from "./ui";

// Over a file or the terminal while something is selected there.
// at is where the selection ends, in the window: the button stands below it,
// or above its last line where there is no room.
export type PickEnd = { x: number; top: number; bottom: number };
export function AddToMessage({ session, quote, at }: { session: string; quote: Lines; at?: PickEnd | null }) {
  const button = useRef<HTMLButtonElement>(null);
  const [place, setPlace] = useState<CSSProperties>();
  useLayoutEffect(() => {
    const b = button.current, box = b?.offsetParent?.getBoundingClientRect();
    if (!b || !box || !at || at.bottom < box.top || at.top > box.bottom) return setPlace(undefined);
    const top = at.bottom + 6 + b.offsetHeight < box.bottom ? at.bottom + 6 : at.top - 6 - b.offsetHeight;
    setPlace({ top: Math.max(8, top - box.top), left: Math.max(8, Math.min(at.x - box.left, box.width - b.offsetWidth - 12)), right: "auto" });
  }, [at?.x, at?.top, at?.bottom]);
  const added = useQuotes(session).some((q) => same(q, quote));
  const add = () => {
    addQuote(session, quote);
    document.querySelector<HTMLElement>("textarea[aria-label=Message]")?.focus();
  };
  useCommands(added ? [] : [{ id: "quote", label: "Add the selection to the message", group: "Message", run: add }]);
  if (added) return null;
  return (
    // The selection stays while it is pressed.
    <button ref={button} type="button" style={place} className={cx(floatCls, "off-machine absolute! top-2 right-3 z-10 h-8 rounded-control! px-3 text-label font-normal")}
      onMouseDown={(e) => e.preventDefault()} onClick={add}>Add to message</button>
  );
}

export const removeCls = "grid size-7 shrink-0 place-items-center rounded-control text-ink-soft transition-colors duration-150 hover:text-ink phone:size-11";

// What goes along, in the message box.
export function Quotes({ quotes, onRemove }: { quotes: Quote[]; onRemove: (at: number) => void }) {
  if (!quotes.length) return null;
  return (
    <ul className="flex w-full flex-wrap gap-1.5 px-2 pt-1 pb-1.5" aria-label="Added to the message">
      {quotes.map((q, at) => isReply(q) ? (
        <li key={at} className="flex max-w-full min-w-0 items-start rounded-control bg-fill py-1 pl-2.5 @sm/composer:max-w-64" title={[q.text, q.note].filter(Boolean).join("\n\n")}>
          <span className="min-w-0 flex-1 py-0.5">
            <span className="block truncate text-label">{q.note || "Quote"}</span>
            <span className="block truncate text-caption text-ink-soft">{q.text}</span>
          </span>
          <button type="button" aria-label={`Remove reply ${at + 1}`} onClick={() => onRemove(at)} className={removeCls}><CloseIcon /></button>
        </li>
      ) : (
        <li key={at} className="flex h-7 max-w-full min-w-0 items-center rounded-control bg-fill pl-2 phone:h-11" title={q.text}>
          <span className="truncate font-mono text-code-small">{q.label}</span>
          <button type="button" aria-label={`Remove ${q.label}`} onClick={() => onRemove(at)} className={removeCls}><CloseIcon /></button>
        </li>
      ))}
    </ul>
  );
}
