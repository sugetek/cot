import { addQuote, same, useQuotes, type Quote } from "../lib/quotes";
import { tip, useCommands } from "../lib/keys";
import { CloseIcon, floatCls, cx } from "./ui";

// Over a file or the terminal while something is selected there.
export function AddToMessage({ session, quote }: { session: string; quote: Quote }) {
  const added = useQuotes(session).some((q) => same(q, quote));
  const add = () => {
    addQuote(session, quote);
    document.querySelector<HTMLElement>("textarea[aria-label=Message]")?.focus();
  };
  useCommands(added ? [] : [{ id: "quote", label: "Add the selection to the message", group: "Message", run: add }]);
  if (added) return null;
  return (
    // The selection stays while it is pressed.
    <button type="button" className={cx(floatCls, "off-machine absolute! top-2 right-3 z-10 h-8 rounded-control! px-3 text-label font-normal")} {...tip(`Sends ${quote.label} along with your message`)}
      onMouseDown={(e) => e.preventDefault()} onClick={add}>Add to message</button>
  );
}

// What goes along, in the message box.
export function Quotes({ quotes, onRemove }: { quotes: Quote[]; onRemove: (at: number) => void }) {
  if (!quotes.length) return null;
  return (
    <ul className="flex w-full flex-wrap gap-1.5 px-2 pt-1 pb-1.5" aria-label="Added lines">
      {quotes.map((q, at) => (
        <li key={at} className="flex h-7 max-w-full min-w-0 items-center rounded-control bg-fill pl-2 phone:h-9" title={q.text}>
          <span className="truncate font-mono text-code-small">{q.label}</span>
          <button type="button" aria-label={`Remove ${q.label}`} onClick={() => onRemove(at)}
            className="grid size-7 shrink-0 place-items-center rounded-control text-ink-soft transition-colors duration-150 hover:text-ink phone:size-9"><CloseIcon /></button>
        </li>
      ))}
    </ul>
  );
}
