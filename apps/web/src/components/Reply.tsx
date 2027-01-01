import { useEffect, useLayoutEffect, useRef, useState, type ComponentType, type CSSProperties, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { dialogOpen, tip, useCommands } from "../lib/keys";
import { addQuote } from "../lib/quotes";
import { sends, useGrow } from "../phone/field";
import { Button, cx, floatCls, sendCls, SendIcon, textareaCls } from "./ui";

// Selected text of the conversation can be answered: a small field opens next
// to it, and what is written there joins the message box. So several replies
// go out as one message.

type Pick = { text: string; range: Range };
type SheetProps = { title: string; heading?: boolean; onClose: () => void; children: ReactNode };

// The field takes the browser's selection, so the passage is painted instead.
const paint = (r?: Range) => {
  if (!("highlights" in CSS)) return;
  if (r) CSS.highlights.set("reply", new Highlight(r));
  else CSS.highlights.delete("reply");
};

const typing = () => !!document.activeElement?.matches("input, select, textarea, [contenteditable], [contenteditable] *, .xterm *");

// Holds the conversation. sheet: the phone's, which writes the reply there, as
// the keyboard would cover a field beside the text.
export function Selectable({ session, off, sheet: Sheet, className, children }: {
  session: string; off?: boolean; sheet?: ComponentType<SheetProps>; className?: string; children: ReactNode;
}) {
  const root = useRef<HTMLDivElement>(null);
  const float = useRef<HTMLElement>(null);
  const field = useRef<HTMLTextAreaElement>(null);
  const [pick, setPick] = useState<Pick | null>(null);
  const [note, setNote] = useState("");
  const [writing, setWriting] = useState(false); // in the sheet
  // A reply that was begun stays with its passage.
  const begun = useRef(false);
  begun.current = !!note.trim() || writing;

  const close = () => { setPick(null); setNote(""); setWriting(false); };
  const add = () => {
    if (!pick) return;
    addQuote(session, { text: pick.text, note: note.trim() });
    getSelection()?.removeAllRanges();
    close();
    // On a phone that would bring the keyboard back over the conversation.
    if (!matchMedia("(pointer: coarse)").matches) document.querySelector<HTMLElement>("textarea[aria-label=Message]")?.focus();
  };

  useEffect(() => {
    if (off) return;
    let timer = 0, down = false;
    const read = () => {
      if (down || begun.current || dialogOpen() || float.current?.contains(document.activeElement)) return;
      const sel = getSelection();
      const range = sel?.rangeCount && !sel.isCollapsed ? sel.getRangeAt(0) : null;
      const text = range && root.current?.contains(range.commonAncestorContainer) ? sel!.toString().trim() : "";
      setPick(text ? { text, range: range!.cloneRange() } : null);
    };
    // Not while the selection still grows; handles on a phone send no pointer events.
    const soon = () => { clearTimeout(timer); timer = window.setTimeout(read, 120); };
    const press = (e: PointerEvent) => { if (e.pointerType === "mouse") down = true; };
    const release = () => { down = false; soon(); };
    document.addEventListener("selectionchange", soon);
    document.addEventListener("focusout", soon);
    window.addEventListener("pointerdown", press, true);
    window.addEventListener("pointerup", release, true);
    window.addEventListener("pointercancel", release, true);
    return () => {
      clearTimeout(timer);
      document.removeEventListener("selectionchange", soon);
      document.removeEventListener("focusout", soon);
      window.removeEventListener("pointerdown", press, true);
      window.removeEventListener("pointerup", release, true);
      window.removeEventListener("pointercancel", release, true);
    };
  }, [off]);

  useEffect(() => { paint(pick?.range); return () => paint(); }, [pick]);

  // The field does not take the focus, so that the selection can still be
  // copied. Typing goes to it, before the page's shortcuts see the key.
  const beside = !!pick && !Sheet && !off;
  useEffect(() => {
    if (!beside) return;
    const onKey = (e: KeyboardEvent) => {
      if (dialogOpen() || typing() || e.ctrlKey || e.metaKey || e.altKey) return;
      if (e.key === "Escape") { getSelection()?.removeAllRanges(); close(); }
      else if (e.key.length === 1 && e.key !== " ") field.current?.focus({ preventScroll: true });
      else return;
      e.stopPropagation();
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [beside]);
  useCommands(beside ? [{ id: "reply", label: "Reply to the selection", group: "Message", run: () => field.current?.focus({ preventScroll: true }) }] : []);

  // Above the passage, or below it where there is no room, and on a phone,
  // whose own menu is above. It scrolls and moves with the text.
  const [place, setPlace] = useState<CSSProperties>();
  useLayoutEffect(() => {
    const el = float.current, box = root.current, view = box?.parentElement;
    if (!pick || !el || !box || !view) return;
    const r = pick.range.getBoundingClientRect(), v = view.getBoundingClientRect(), b = box.getBoundingClientRect();
    const h = el.offsetHeight, first = pick.range.getClientRects()[0] ?? r;
    const above = !Sheet && r.top - 8 - h > v.top;
    // Its lower edge holds still above the text, its upper one below it.
    const y = above ? Math.min(r.top - 8, v.bottom - 12) : Math.max(v.top + 8, Math.min(r.bottom + 8, v.bottom - h - 12));
    const put = (top: number) => setPlace({
      top: top - box.getBoundingClientRect().top, translate: above ? "0 -100%" : undefined,
      left: Math.max(12, Math.min((Sheet ? r.left : first.left) - b.left, b.width - el.offsetWidth - 12)),
    });
    put(y);
    const from = y - r.top;
    const o = new ResizeObserver(() => {
      const now = pick.range.getBoundingClientRect();
      if (now.height) put(now.top + from); // else its text is gone, and the field stays
    });
    o.observe(box);
    return () => o.disconnect();
  }, [pick, !!Sheet]);
  useGrow(field, 144);

  const text = {
    ref: field, rows: 1, value: note, "aria-label": "Reply to the selected text",
    onChange: (e: { target: HTMLTextAreaElement }) => setNote(e.target.value),
  };
  return (
    <div ref={root} className={cx("relative", className)}>
      {children}
      {beside && (
        <div ref={(e) => { float.current = e; }} role="group" aria-label="Reply" data-testid="reply" style={place}
          className={cx(floatCls, "glass-float absolute z-10 flex w-88 max-w-[calc(100%-1.5rem)] items-end gap-1 p-1.5")}>
          <textarea {...text} placeholder="Reply to this…" className="min-w-0 flex-1 resize-none bg-transparent px-2 py-1 text-prose outline-none"
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing) return;
              if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); add(); }
              else if (e.key === "Escape") { e.preventDefault(); getSelection()?.removeAllRanges(); close(); }
            }} />
          <button type="button" aria-label="Add to message" {...tip("Add to message")} className={sendCls} onMouseDown={(e) => e.preventDefault()} onClick={add}><SendIcon /></button>
        </div>
      )}
      {pick && Sheet && !off && !writing && (
        <button ref={(e) => { float.current = e; }} type="button" style={place} className={cx(floatCls, "glass-float absolute! z-10 h-11 rounded-control! px-4 text-label font-normal select-none")}
          onPointerDown={(e) => e.preventDefault()} onClick={() => setWriting(true)}>Reply</button>
      )}
      {pick && Sheet && writing && createPortal(
        <Sheet title="Reply" heading onClose={close}>
          <div className="space-y-3 px-3">
            <blockquote className="line-clamp-3 border-l-2 border-line pl-3 whitespace-pre-wrap text-ink-soft">{pick.text}</blockquote>
            <textarea {...text} data-autofocus className={cx(textareaCls, "min-h-20 resize-none")} onKeyDown={(e) => { if (sends(e)) { e.preventDefault(); add(); } }} />
            <Button className="w-full" variant="primary" onClick={add}>Add to message</Button>
          </div>
        </Sheet>,
        document.body,
      )}
    </div>
  );
}
